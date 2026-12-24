# RFC 9234 - Route Leak Prevention and Detection Using Roles in UPDATE and OPEN Messages

BGP Role and OTC. Every requirement listed for RFC 9234, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 14 | of 19 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 2 | of 19 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 19 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 19 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 55 | 55 of 87 tests linked to requirements, 29 with no fault record, 0 with a recorded reason for having no fault test and 3 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test, its stated claim, and the relevant code are checked against the saved record for changes; the deliberate fault is not run again. Having both positive and negative tests verifies a requirement only after both tests have been shown to detect a fault, unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 2 | of 19 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Audit verdicts | 17 | of 19 mandatory requirements reviewed | 3 weak, wrong or unimplemented, 11 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 19 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 1 | of 19 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 19 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 19 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 19 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 19 | of 24 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 19 mandatory requirements: they add up to 19. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | BGP Role and OTC |
| Automatic checks | Included |
| Requirements | 24 |
| Mandatory requirements (MUST level) | 19 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 2 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 92 |
| Tests linked to requirements | 87 |
| Recorded audit verdicts | 17 |
| Fault test records | 58 |
| Summary | `standards/rfc/short/rfc9234.md` |
| Requirement table | `standards/rfc/requirements/rfc9234.md` |
| RFC text | `standards/rfc/full/rfc9234.txt` |

## Automatic checks

Included in automatic checks: BGP Open Policy / Roles + Only-To-Customer OTC attribute (RFC 9234): role plugin. 14 MET (Role capability advertise, Table-2 pair correspondence + code-2/subcode-11 Role Mismatch, OTC ingress leak rules for Customer/RS-Client/Peer, ingress/egress stamping, Internet-facing boundary private-OTC rejection, no-propagate-upstream, preserve-unchanged, unicast-only, Gao-Rexford prohibition, malformed-OTC treat-as-withdraw) + 2 single-polarity positive (one Role capability per peer, OTC procedures non-overridable) + 2 gaps (no AS Confederation for 5-7 and 5-8) + 1 not-applicable (6-1 binds an operator's Complex peering configuration)

## Published support status

**Area:** BGP Role and OTC

**Test verification:** 16 of 19 MUST proven

**Evidence:** interop 1, functional 8, unit 7

**Unmet:** RFC9234-5-7, RFC9234-5-8


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 14 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 5 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **19** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (14):** [`RFC9234-4.1-1`](#rfc9234-4.1-1), [`RFC9234-4.2-1`](#rfc9234-4.2-1), [`RFC9234-4.2-2`](#rfc9234-4.2-2), [`RFC9234-4.2-3`](#rfc9234-4.2-3), [`RFC9234-5-1`](#rfc9234-5-1), [`RFC9234-5-2`](#rfc9234-5-2), [`RFC9234-5-3`](#rfc9234-5-3), [`RFC9234-5-4`](#rfc9234-5-4), [`RFC9234-5-5`](#rfc9234-5-5), [`RFC9234-5-6`](#rfc9234-5-6), [`RFC9234-5-9`](#rfc9234-5-9), [`RFC9234-5-10`](#rfc9234-5-10), [`RFC9234-3.1-1`](#rfc9234-3.1-1), [`RFC9234-5-12`](#rfc9234-5-12)

**Annotated (including scoped evidence) (5):** [`RFC9234-4.1-2`](#rfc9234-4.1-2), [`RFC9234-5-7`](#rfc9234-5-7), [`RFC9234-5-8`](#rfc9234-5-8), [`RFC9234-5-11`](#rfc9234-5-11), [`RFC9234-6-1`](#rfc9234-6-1)

## Figures

- **MUST bar**: Ze verified 16, Not built 2
- **Overview bar**: Ze MUST verified 16, SHOULD verified 1, Not owed 1, Not assessed 4, Not built 2

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 19 |
| MUST rows kept (the MUST bar) | 18 |
| Ze verified | 16 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 2 |
| MUST rows not owed | 1 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 1 |
| SHOULD / MAY rows | 5 |
| SHOULD verified | 1 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 4 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc9234.json](../../../../../data/rfc/rfc9234.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC9234-4.1-1` | If the BGP Role is locally configured, the eBGP speaker MUST advertise the BGP Role Capability in the BGP OPEN message. (S4.1) | MUST | 4.1 - BGP Role Capability | **positive:** `unit/verify` [`TestExtractRoleCapabilities_ParseBGPConfig`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_config_test.go#L288). **negative:** `unit/verify` [`TestExtractRoleCapabilities_ParseBGPConfig`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_config_test.go#L289). **positive:** `functional/verify` [`dynamic-peer-gets-group-role-capability.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/dynamic-peer-gets-group-role-capability.ci#L21) |
| `RFC9234-4.1-2` | An eBGP speaker MUST NOT advertise multiple versions of the BGP Role Capability. (S4.1) | MUST NOT | 4.1 - BGP Role Capability | **positive:** `unit/verify` [`TestExtractRoleCapabilities_ParseBGPConfig`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_config_test.go#L290). **negative:** no negative test. **positive:** `functional/verify` [`dynamic-peer-gets-group-role-capability.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/dynamic-peer-gets-group-role-capability.ci#L24). **{single-polarity}:** parseRoleContainer (internal/component/bgp/plugins/role/config.go:66) reads a single import role per peer and extractRoleCapabilities (config.go:213) emits exactly one CapabilityDecl per peer, so no code path can advertise multiple Role capabilities and only the exactly-one assertion is constructible |
| `RFC9234-4.2-1` | If the BGP Role Capability is advertised, and one is also received from the peer, the Roles MUST correspond to the relationships in Table 2. (S4.2) | MUST | 4.2 - Role Correctness | **positive:** `unit/verify` [`TestValidateOpenRolePair_ValidPairs`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_validate_test.go#L21). **negative:** `unit/verify` [`TestValidateOpenRolePairRunsForADynamicGroupMember`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_dynamic_group_test.go#L123). **negative:** `unit/verify` [`TestValidateOpenRolePair_InvalidPairs`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_validate_test.go#L65) |
| `RFC9234-4.2-2` | If the Roles do not correspond, the BGP speaker MUST reject the connection using the Role Mismatch Notification (code 2, subcode 11). (S4.2) | MUST | 4.2 - Role Correctness | **positive:** `unit/verify` [`TestAskOpenValidatorsLeavesASilentPluginPending`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/server/rfc9234_validate_test.go#L276). **positive:** `unit/verify` [`TestBroadcastValidateOpenRefusesAnUnansweredPerPeerPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/server/rfc9234_validate_test.go#L232). **positive:** `unit/verify` [`TestOpenRefusedWhileValidatorDown`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/server/rfc9234_validate_test.go#L320). **positive:** `unit/verify` [`TestValidateOpenRolePairRunsForADynamicGroupMember`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_dynamic_group_test.go#L124). **positive:** `unit/verify` [`TestValidateOpenRolePair_InvalidPairs`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_validate_test.go#L66). **negative:** `unit/verify` [`TestBroadcastValidateOpenAcceptsAPeerWithNoPerPeerPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/server/rfc9234_validate_test.go#L259). **negative:** `unit/verify` [`TestValidateOpenRolePair_ValidPairs`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_validate_test.go#L22). **positive:** `functional/verify` [`role-mismatch-notification.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-mismatch-notification.ci#L4). **negative:** `functional/verify` [`peer-open-role-complement.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/peer-open-role-complement.ci#L4) |
| `RFC9234-4.2-3` | If multiple BGP Role Capabilities are received and not all of them have the same value, then the BGP speaker MUST reject the connection using the Role Mismatch Notification (code 2, subcode 11). (§4.2) | MUST | 4.2 - Role Correctness | **positive:** `unit/verify` [`TestValidateOpenRolePair_MultipleDifferentRoles`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_validate_test.go#L166). **negative:** `unit/verify` [`TestValidateOpenRolePair_MultipleSameRoles`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_validate_test.go#L196). **positive:** `functional/verify` [`role-multiple-roles-notification.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-multiple-roles-notification.ci#L4). **negative:** `functional/verify` [`role-multiple-same-roles.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-multiple-same-roles.ci#L4) |
| `RFC9234-5-1` | If a route with the OTC Attribute is received from a Customer or an RS-Client, then it is a route leak and MUST be considered ineligible (see Section 3). (S5) | MUST | 5 - BGP Only to Customer (OTC) Attribute | **positive:** `unit/verify` [`TestCheckOTCIngress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L247). **positive:** `unit/verify` [`TestOTCIngressGateRunsForADynamicGroupMember`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_dynamic_group_test.go#L81). **positive:** `unit/verify` [`TestRFC9234MixedUpdateLeakFromCustomer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_mixed_update_test.go#L108). **negative:** `unit/verify` [`TestCheckOTCIngress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L257). **positive:** `functional/verify` [`role-otc-mixed-update-leak.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-otc-mixed-update-leak.ci#L8) |
| `RFC9234-5-2` | If a route with the OTC Attribute is received from a Peer (i.e., remote AS with a Peer Role) and the Attribute has a value that is not equal to the remote (i.e., Peer's) AS number, then it is a route leak and MUST be considered ineligible. (§5) | MUST | 5 - BGP Only to Customer (OTC) Attribute | **positive:** `unit/verify` [`TestOTCIngressFilter`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L417). **positive:** `unit/verify` [`TestRFC9234MixedUpdateLeakFromPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_mixed_update_test.go#L134). **negative:** `unit/verify` [`TestOTCIngressFilter`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L408) |
| `RFC9234-5-3` | If a route is received from a Provider, a Peer, or an RS and the OTC Attribute is not present, then it MUST be added with a value equal to the AS number of the remote AS. (§5) | MUST | 5 - BGP Only to Customer (OTC) Attribute | **positive:** `unit/verify` [`TestOTCIngressFilter`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L395). **positive:** `unit/verify` [`TestRFC9234MixedUpdateStampFromProvider`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_mixed_update_test.go#L193). **negative:** `unit/verify` [`TestCheckOTCIngress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L242). **negative:** `unit/verify` [`TestOTCIngressNoStampOnMPUnreachOnly`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L2019). **negative:** `unit/verify` [`TestOTCIngressNoStampOnPureWithdrawal`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1990) |
| `RFC9234-5-4` | If a route is to be advertised to a Customer, a Peer, or an RS- Client (when the sender is an RS), and the OTC Attribute is not present, then when advertising the route, an OTC Attribute MUST be added with a value equal to the AS number of the local AS. (§5) | MUST | 5 - BGP Only to Customer (OTC) Attribute | **positive:** `unit/verify` [`TestOTCEgressStampMod`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L930). **positive:** `unit/verify` [`TestOTCEgressStampsMixedWithdrawAndAnnounce`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1957). **positive:** `unit/verify` [`TestOTCEgressStampsToCustomerWhenSourceHasNoRoleConfig`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1096). **positive:** `unit/verify` [`TestRFC9234OTCStampedToEveryDownstreamDestination`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_procedures_test.go#L53). **negative:** `unit/verify` [`TestOTCEgressNoStampOnMPUnreachOnly`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1916). **negative:** `unit/verify` [`TestOTCEgressNoStampOnPureWithdrawal`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1895). **negative:** `unit/verify` [`TestOTCEgressNoStampProvider`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L970). **negative:** `unit/verify` [`TestRFC9234OTCNotStampedOutsideTheDownstreamScope`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_procedures_test.go#L72). **positive:** `functional/verify` [`role-otc-fwd-withdraw.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-otc-fwd-withdraw.ci#L8). **positive:** `functional/verify` [`role-otc-rs-client-dest-stamp-forked.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-otc-rs-client-dest-stamp-forked.ci#L24). **positive:** `functional/verify` [`role-otc-rs-client-dest-stamp.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-otc-rs-client-dest-stamp.ci#L12). **positive:** `functional/verify` [`role-otc-rs-withdraw-eor.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-otc-rs-withdraw-eor.ci#L14). **negative:** `functional/verify` [`role-otc-fwd-withdraw.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-otc-fwd-withdraw.ci#L11). **negative:** `functional/verify` [`role-otc-rs-withdraw-eor.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-otc-rs-withdraw-eor.ci#L17). **positive:** `interop/nightly` [`checkOTCWithdrawal`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L930). **negative:** `interop/nightly` [`checkOTCWithdrawal`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L931) |
| `RFC9234-5-5` | If a route already contains the OTC Attribute, it MUST NOT be propagated to Providers, Peers, or RSes. (S5) | MUST NOT | 5 - BGP Only to Customer (OTC) Attribute | **positive:** `unit/verify` [`TestOTCEgressWireBytesCheck`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1755). **positive:** `unit/verify` [`TestRFC9234MixedUpdateOTCNotSentToProvider`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_mixed_update_test.go#L220). **negative:** `unit/verify` [`TestOTCEgressWireBytesCheck`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1756) |
| `RFC9234-5-6` | Once the OTC Attribute has been set, it MUST be preserved unchanged (this also applies to an AS Confederation). (S5) | MUST | 5 - BGP Only to Customer (OTC) Attribute | **positive:** `unit/verify` [`TestOTCAttrModHandlerExistingPreserved`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1539). **positive:** `unit/verify` [`TestOTCEgressExistingOTCNotRewrittenToLocalASN`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1352). **negative:** `unit/verify` [`TestOTCAttrModHandlerNewAttr`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1518) |
| `RFC9234-5-7` | If an OTC Attribute is added on egress from the AS Confederation, its value MUST equal the AS Confederation Identifier. (S5) | MUST | 5 - BGP Only to Customer (OTC) Attribute | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze implements no AS Confederation and no owner decision declines it: no confederation-identifier or member-AS leaf exists in the BGP YANG, and the egress OTC stamp (internal/component/bgp/plugins/role/otc.go) uses only the destination's local AS, so no confederation egress stamps the Confederation Identifier |
| `RFC9234-5-8` | Also, on egress from the AS Confederation, an UPDATE MUST NOT contain an OTC Attribute with a value corresponding to any Member-AS Number other than the AS Confederation Identifier. (S5) | MUST NOT | 5 - BGP Only to Customer (OTC) Attribute | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze implements no AS Confederation and no owner decision declines it: with no member-AS or confederation-identifier configuration, internal/component/bgp/plugins/role/otc.go has no confederation egress boundary at which to strip a Member-AS OTC value |
| `RFC9234-5-9` | On egress from the Internet- facing AS, the OTC Attribute MUST NOT contain a value other than the Internet-facing ASN. (S5) | MUST NOT | 5 - BGP Only to Customer (OTC) Attribute | **positive:** `unit/verify` [`TestOTCEgressStampLocalASN`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1307). **positive:** `unit/verify` [`TestPrivateOTCBoundaryPreservesOtherSessions`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_private_otc_test.go#L53). **positive:** `unit/verify` [`TestPublicOTCBoundaryStillStampsUnmarkedRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_private_otc_test.go#L113). **negative:** `unit/verify` [`TestRFC9234PrivateOTCDoesNotLeavePublicEgress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_private_otc_test.go#L20) |
| `RFC9234-5-10` | The described ingress and egress procedures are applicable only for the address families AFI 1 (IPv4) and AFI 2 (IPv6) with SAFI 1 (unicast) in both cases and MUST NOT be applied to other address families by default. (S5) | MUST NOT | 5 - BGP Only to Customer (OTC) Attribute | **positive:** `unit/verify` [`TestIsPayloadUnicastMPUnreachFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L2051). **positive:** `unit/verify` [`TestOTCEgressNonUnicastWithdrawalNotProcessed`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L2094). **positive:** `unit/verify` [`TestOTCEgressUnicastOnly`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1383). **positive:** `unit/verify` [`TestOTCNonUnicastWithdrawalSkipsOTCProcedures`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L2134). **positive:** `unit/verify` [`TestRFC9234MixedUpdateLeakSparesVPN`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_mixed_update_test.go#L151). **negative:** `unit/verify` [`TestOTCEgressStampMod`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L931). **positive:** `functional/verify` [`role-otc-mixed-update-leak.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-otc-mixed-update-leak.ci#L13) |
| `RFC9234-5-11` | The operator MUST NOT have the ability to modify the procedures defined in this section. (S5) | MUST NOT | 5 - BGP Only to Customer (OTC) Attribute | **positive:** `unit/verify` [`TestOTCEgressWireBytesCheck`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1757). **positive:** `unit/verify` [`TestRFC9234OTCProceduresSurviveOperatorSettings`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_procedures_test.go#L92). **negative:** no negative test. **positive:** `functional/verify` [`role-member-inactive-refused.ci`](https://github.com/ze-software/ze/blob/main/test/parse/role-member-inactive-refused.ci#L9). **positive:** `functional/verify` [`role-member-named-refused.ci`](https://github.com/ze-software/ze/blob/main/test/parse/role-member-named-refused.ci#L9). **{single-polarity}:** checkOTCIngress (internal/component/bgp/plugins/role/otc.go:164) and OTCEgressFilter (otc.go:384) take no operator override, peerRoleConfig (config.go:17) exposes no disable flag, and the wire-bytes OTC suppression at otc.go:384 runs before and independent of the export policy, so the procedures cannot be switched off by configuration and a modifiable negative is not constructible |
| `RFC9234-6-1` | Roles MUST NOT be configured on an eBGP session with a Complex peering relationship. (S6) | MUST NOT | 6 - Additional Considerations | **positive:** no positive test. **negative:** no negative test. **{not-applicable}:** "Roles MUST NOT be configured on an eBGP session with a Complex peering relationship."; binds an operator; this obligation binds the operator's peering-relationship configuration, which Ze cannot observe: internal/component/bgp/plugins/role/config.go::parseRoleContainer reads the configured role per peer, and docs/guide/bgp-role.md and the ze-role YANG description instruct operators to omit BGP Roles on Complex peering sessions |
| `RFC9234-3.1-1` | Customer: MAY propagate any route learned from a Customer, or that is locally originated, to a Provider. All other routes MUST NOT be propagated. Route Server (RS): MAY propagate any available route to a Route Server Client (RS-Client). Route Server Client (RS-Client): MAY propagate any route learned from a Customer, or that is locally originated, to an RS. All other routes MUST NOT be propagated. Peer: MAY propagate any route learned from a Customer, or that is locally originated, to a Peer. All other routes MUST NOT be propagated. (§3.1) | MUST NOT | 3.1 - Peering Relationships | **positive:** `unit/verify` [`TestOTCEgressFilter`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L578). **positive:** `unit/verify` [`TestOTCEgressSuppressProviderLearnedWithoutMeta`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1041). **negative:** `unit/verify` [`TestOTCEgressFilter`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L588) |
| `RFC9234-5-12` | The OTC Attribute is considered malformed if the length value is not 4. An UPDATE message with a malformed OTC Attribute SHALL be handled using the approach of "treat-as-withdraw" [RFC7606]. (§5) | SHALL | 5 - BGP Only to Customer (OTC) Attribute | **positive:** `unit/verify` [`TestOTCIngressMalformedTreatAsWithdraw`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1810). **positive:** `unit/verify` [`TestRFC9234OTCLengthNotFourIsTreatAsWithdraw`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc9234_otc_length_test.go#L74). **positive:** `unit/verify` [`TestRFC9234OTCOfAnyLengthButFourIsTreatedAsWithdraw`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_malformed_test.go#L36). **negative:** `unit/verify` [`TestCheckOTCIngress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L258). **negative:** `unit/verify` [`TestRFC9234OTCLengthFourIsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc9234_otc_length_test.go#L99). **negative:** `unit/verify` [`TestRFC9234OTCOfLengthFourIsNotTreatedAsWithdraw`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_malformed_test.go#L56). **positive:** `functional/verify` [`otc-malformed-without-role-withdraws.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/otc-malformed-without-role-withdraws.ci#L9). **positive:** `functional/verify` [`role-otc-malformed-treat-as-withdraw.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-otc-malformed-treat-as-withdraw.ci#L7). **negative:** `functional/verify` [`otc-malformed-without-role-withdraws.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/otc-malformed-without-role-withdraws.ci#L13). **negative:** `functional/verify` [`role-otc-malformed-treat-as-withdraw.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-otc-malformed-treat-as-withdraw.ci#L11) |
| `RFC9234-4-1` | One of the Roles described below SHOULD be configured at the local AS for each eBGP session (see definitions in Section 3) based on the local AS's knowledge of its Role. (§4) | SHOULD | 4 - BGP Role | **positive:** no positive test. **negative:** no negative test |
| `RFC9234-4.2-4` | For backward compatibility, if the BGP Role Capability is sent but one is not received, the BGP Speaker SHOULD ignore the absence of the BGP Role Capability and proceed with session establishment. (§4.2) | SHOULD | 4.2 - Role Correctness | **positive:** no positive test. **negative:** no negative test |
| `RFC9234-6-2` | If multiple eBGP sessions can segregate the Complex peering relationship into eBGP sessions with normal peering relationships, BGP Roles SHOULD be used on each of the resulting eBGP sessions. (§6) | SHOULD | 6 - Additional Considerations | **positive:** no positive test. **negative:** no negative test |
| `RFC9234-4.2-5` | An operator may choose to apply a "strict mode" in which the receipt of a BGP Role Capability from the remote AS is required. When operating in the "strict mode", if the BGP Role Capability is sent but one is not received, the connection is rejected using the Role Mismatch Notification (code 2, subcode 11). (§4.2) | MAY | 4.2 - Role Correctness | **positive:** `unit/verify` [`TestValidateOpenStrictModeRefusesADynamicGroupMemberWithNoRole`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_dynamic_group_test.go#L176). **negative:** `unit/verify` [`TestValidateOpenRolePair_NoPeerRole_NoStrict`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_validate_test.go#L112). **positive:** `functional/verify` [`role-strict-enforcement.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-strict-enforcement.ci#L4) |
| `RFC9234-5-13` | The BGP Role negotiation and OTC-Attribute-based procedures specified in this document are NOT RECOMMENDED to be used between autonomous systems in an AS Confederation [RFC5065]. (§5) | NOT RECOMMENDED | 5 - BGP Only to Customer (OTC) Attribute | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC9234-5-7`](#rfc9234-5-7) If an OTC Attribute is added on egress from the AS Confederation, its value MUST equal the AS Confederation Identifier. (S5) | {gap}, no test | ze implements no AS Confederation and no owner decision declines it: no confederation-identifier or member-AS leaf exists in the BGP YANG, and the egress OTC stamp (internal/component/bgp/plugins/role/otc.go) uses only the destination's local AS, so no confederation egress stamps the Confederation Identifier |
| [`RFC9234-5-8`](#rfc9234-5-8) Also, on egress from the AS Confederation, an UPDATE MUST NOT contain an OTC Attribute with a value corresponding to any Member-AS Number other than the AS Confederation Identifier. (S5) | {gap}, no test | ze implements no AS Confederation and no owner decision declines it: with no member-AS or confederation-identifier configuration, internal/component/bgp/plugins/role/otc.go has no confederation egress boundary at which to strip a Member-AS OTC value |
| [`RFC9234-6-1`](#rfc9234-6-1) Roles MUST NOT be configured on an eBGP session with a Complex peering relationship. (S6) | no test | no test carries this requirement id; annotated {not-applicable}: "Roles MUST NOT be configured on an eBGP session with a Complex peering relationship."; binds an operator; this obligation binds the operator's peering-relationship configuration, which Ze cannot observe: internal/component/bgp/plugins/role/config.go::parseRoleContainer reads the configured role per peer, and docs/guide/bgp-role.md and the ze-role YANG description instruct operators to omit BGP Roles on Complex peering sessions |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC9234-4.1-1`](#rfc9234-4.1-1)

If the BGP Role is locally configured, the eBGP speaker MUST advertise the BGP Role Capability in the BGP OPEN message. (S4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged independently against RFC 9234 Section 4.1: "If the BGP Role is locally configured, the eBGP speaker MUST advertise the BGP Role Capability in the BGP OPEN message." TestExtractRoleCapabilities_ParseBGPConfig asserts one code-9 hex declaration and its selector for every role value 00 through 04, and no declaration for absent, empty or invalid roles. dynamic-peer-gets-group-role-capability.ci drives a real dynamic group with local Role RS, compares the entire OPEN including lengths and exactly one 090101 TLV, then requires End-of-RIB, dynamic-peer creation and establishment. Missing, wrong-valued or duplicate Role emission changes that exact wire assertion. The current path is extractRoleCapabilities through GetCapabilitiesForSelectors and Peer.pluginCapabilitySnapshot to buildOpenFromSnapshot; the snapshot preserves both the selected declaration and the capabilities derived from it. The local-role configuration and wire assertions are unchanged by this work. This replaces the obsolete current-producer references in the prior note and makes no new runtime or discrimination claim.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestExtractRoleCapabilities_ParseBGPConfig`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_config_test.go#L289) | unit/verify | revert, verified |
| positive | [`TestExtractRoleCapabilities_ParseBGPConfig`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_config_test.go#L288) | unit/verify | revert, verified |
| positive | [`dynamic-peer-gets-group-role-capability.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/dynamic-peer-gets-group-role-capability.ci#L21) | functional/verify | revert, verified |

### [`RFC9234-4.1-2`](#rfc9234-4.1-2)

An eBGP speaker MUST NOT advertise multiple versions of the BGP Role Capability. (S4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged independently against RFC 9234 Section 4.1: "An eBGP speaker MUST NOT advertise multiple versions of the BGP Role Capability." The single-polarity annotation remains supported by parseRoleContainer reading one scalar import role, extractRoleCapabilities emitting one declaration per selected peer, and GetCapabilitiesForSelectors selecting one injected capability per code across peer, address, group and global selectors. TestExtractRoleCapabilities_ParseBGPConfig requires exactly one capability and one selector for each configured role. dynamic-peer-gets-group-role-capability.ci compares the complete OPEN and all enclosing lengths with one 090101 TLV, so duplicate wire emission cannot pass as a substring match. Peer.pluginCapabilitySnapshot derives the encoded capabilities from that one selector snapshot, and buildOpenFromSnapshot packs them. The test inputs, tags and wire assertions are unchanged. This replaces the obsolete current-producer references in the prior note and makes no new runtime or discrimination claim.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestExtractRoleCapabilities_ParseBGPConfig`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_config_test.go#L290) | unit/verify | not verified |
| positive | [`dynamic-peer-gets-group-role-capability.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/dynamic-peer-gets-group-role-capability.ci#L24) | functional/verify | revert, verified |

### [`RFC9234-4.2-1`](#rfc9234-4.2-1)

If the BGP Role Capability is advertised, and one is also received from the peer, the Roles MUST correspond to the relationships in Table 2. (S4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. non-compliant: accepting a pair outside Table 2. TestValidateOpenRolePair_InvalidPairs assert.False(output.Accept) over customer/customer, provider/provider, rs/rs, rsclient/rsclient, provider/rs, customer/peer, and TestValidateOpenRolePairRunsForADynamicGroupMember asserts RS/RS refused; positive TestValidateOpenRolePair_ValidPairs assert.True over all five Table 2 pairs

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestValidateOpenRolePairRunsForADynamicGroupMember`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_dynamic_group_test.go#L123) | unit/verify | not verified |
| negative | [`TestValidateOpenRolePair_InvalidPairs`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_validate_test.go#L65) | unit/verify | revert, verified |
| positive | [`TestValidateOpenRolePair_ValidPairs`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_validate_test.go#L21) | unit/verify | revert, verified |

### [`RFC9234-4.2-2`](#rfc9234-4.2-2)

If the Roles do not correspond, the BGP speaker MUST reject the connection using the Role Mismatch Notification (code 2, subcode 11). (S4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged against RFC 9234 Section 4.2 ('If the Roles do not correspond, the BGP speaker MUST reject the connection using the Role Mismatch Notification (code 2, subcode 11).') after commit 571440bec9 removed the always-empty group string parameter from test helper broadcastValidateOpen (which still passes "" verbatim to broadcastStampedValidateOpen) and updated its calls in TestBroadcastValidateOpenRefusesAnUnansweredPerPeerPolicy, TestBroadcastValidateOpenAcceptsAPeerWithNoPerPeerPolicy, and TestOpenRefusedWhileValidatorDown (pure unparam lint fix). Read standards/rfc/full/rfc9234.txt Section 4.2, standards/rfc/short/rfc9234.md, validate.go, validate_helpers_test.go, and rfc9234_validate_test.go. Zero assertions or behaviors changed: wire tests (role-mismatch-notification.ci, peer-open-role-complement.ci), unit role-pair tests (TestValidateOpenRolePair_InvalidPairs, TestValidateOpenRolePair_ValidPairs, TestValidateOpenRolePairRunsForADynamicGroupMember), and fail-closed server validator tests all continue to enforce RFC 9234 Section 4.2 in both polarities.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestValidateOpenRolePair_ValidPairs`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_validate_test.go#L22) | unit/verify | not verified |
| negative | [`TestBroadcastValidateOpenAcceptsAPeerWithNoPerPeerPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/server/rfc9234_validate_test.go#L259) | unit/verify | not verified |
| negative | [`peer-open-role-complement.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/peer-open-role-complement.ci#L4) | functional/verify | revert, verified |
| positive | [`TestValidateOpenRolePairRunsForADynamicGroupMember`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_dynamic_group_test.go#L124) | unit/verify | not verified |
| positive | [`TestValidateOpenRolePair_InvalidPairs`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_validate_test.go#L66) | unit/verify | not verified |
| positive | [`TestAskOpenValidatorsLeavesASilentPluginPending`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/server/rfc9234_validate_test.go#L276) | unit/verify | not verified |
| positive | [`TestBroadcastValidateOpenRefusesAnUnansweredPerPeerPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/server/rfc9234_validate_test.go#L232) | unit/verify | not verified |
| positive | [`TestOpenRefusedWhileValidatorDown`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/server/rfc9234_validate_test.go#L320) | unit/verify | revert, verified |
| positive | [`role-mismatch-notification.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-mismatch-notification.ci#L4) | functional/verify | mutant, verified |

### [`RFC9234-4.2-3`](#rfc9234-4.2-3)

If multiple BGP Role Capabilities are received and not all of them have the same value, then the BGP speaker MUST reject the connection using the Role Mismatch Notification (code 2, subcode 11). (§4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-02 by an independent auditor who authored none of the bgp-role changes. RFC 9234 Section 4.2: "If multiple BGP Role Capabilities are received and not all of them have the same value, then the BGP speaker MUST reject the connection using the Role Mismatch Notification (code 2, subcode 11)." The only change to the file-scoped .ci units it judged (655d07b59b, 3459b6e390) deletes the `policy { reject-asn NO-TRANSIT { indirect [ 3356 ] } }` block, its four comment lines, and `filters [ inactive:NO-TRANSIT ];` from each bound import and export chain, leaving `final accept;`. That filter was deactivated and never ran; it existed only because the config then required a role's bound chain to name a transit-refusing filter, and 655d07b59b made that check a filter the bgp-role plugin inserts itself. Every OPEN capability option, every action=send and every expect/reject line (the exact NOTIFICATION or UPDATE hex) is byte-identical, so each case still isolates the same condition and asserts the same exact outcome. The discrimination records on these .ci carriers (validateOpenRolePair) were re-taken over the changed units in this session. Verdict unchanged: enforced. Earlier judgement follows. Rejudged 2026-10-31 by an auditor who authored none of the change. The only change to test/plugin/role-multiple-roles-notification.ci and role-multiple-same-roles.ci since the last stamp is cabb706c11 moving the policy block from inside bgp {} to the top-level policy root, the same lines re-indented; every action, expect, reject and option line is byte-identical, so the carriers drive the same inputs and assert the same outcomes. Verdict unchanged. RFC 9234 Section 4.2: "If multiple BGP Role Capabilities are received and not all of them have the same value, then the BGP speaker MUST reject the connection using the Role Mismatch Notification (code 2, subcode 11)." The complementary sentence is: "If an eBGP speaker receives multiple but identical BGP Role Capabilities with the same value in each, then the speaker considers them to be a single BGP Role Capability and proceeds [RFC5492]." Producer role/validate.go::validateOpenRolePair compares values, not just the count; server askOpenValidators and session runOpenValidator consume the refusal. role-multiple-roles-notification.ci sends Customer then Peer against Provider, requires exact NOTIFICATION 2/11 and no EoR; Customer alone corresponds, isolating the second differing value. role-multiple-same-roles.ci sends Customer twice, requires EoR and rejects 03020B. TestValidateOpenRolePair_MultipleDifferentRoles pins false, 2/11 and the multiple reason; MultipleSameRoles pins true. Rejudged independently against RFC source and every tagged carrier on 2026-10-22. Functional judgments use the corresponding test/draft/plugin files, not the unpromoted old-syntax live files. Their inactive NO-TRANSIT import/export policies explicitly end in accept; reactor runEgressPolicyChain applies that final only after mandatory in-process OTC, and OPEN validation is independent. This is a source judgment, not a new runtime or discrimination result; parent owns promotion and native freshness before stamping.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestValidateOpenRolePair_MultipleSameRoles`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_validate_test.go#L196) | unit/verify | not verified |
| negative | [`role-multiple-same-roles.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-multiple-same-roles.ci#L4) | functional/verify | revert, verified |
| positive | [`TestValidateOpenRolePair_MultipleDifferentRoles`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_validate_test.go#L166) | unit/verify | not verified |
| positive | [`role-multiple-roles-notification.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-multiple-roles-notification.ci#L4) | functional/verify | mutant, verified |

### [`RFC9234-5-1`](#rfc9234-5-1)

If a route with the OTC Attribute is received from a Customer or an RS-Client, then it is a route leak and MUST be considered ineligible (see Section 3). (S5)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/plugins/role/rfc9234_otc_mixed_update_test.go::TestRFC9234MixedUpdateLeakFromCustomer, test/plugin/role-otc-mixed-update-leak.ci moved. Re-judged 2026-11-02 by an independent auditor who authored none of db53ccc34d. RFC 9234 Section 5 (row text): "If a route with the OTC Attribute is received from a Customer or an RS-Client, then it is a route leak and MUST be considered ineligible (see Section 3)." db53ccc34d deleted OTCIngressFilter, which had no non-test caller since the ingress hook removal, and moved its test call sites onto the live bgp-role:otc-ingress filter answer through evaluateRoleFilter (otcIngressAnswer, answerOTC, answerMeta). Every input payload and source role is unchanged; an old reject maps to the FilterWithdraw verdict, an old accept-unmodified to a non-withdraw verdict with no otc set, and an old stamp to FilterModify with the otc set at the expected ASN. The tests now judge the decision the shipped filter returns rather than a dead wrapper, so for the decision this row binds they are stronger than before. The engine's application of a withdraw or modify verdict is the shared filter-chain mechanism, proven by reactor TestWithdrawVerdictReactorRails and TestBuildWithdrawalPayload_IPv4, which carry no tag for this row. Verdict unchanged: enforced. Earlier judgement follows. non-compliant: OTC route from Customer or RS-Client accepted. TestCheckOTCIngress reject_customer_with_otc and reject_rs_client_with_otc assert otcRejectLeak; TestOTCIngressGateRunsForADynamicGroupMember asserts accept=false for an RS-Client member; negative accept_provider_has_otc/accept_rs_has_otc assert otcAccept

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCheckOTCIngress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L257) | unit/verify | revert, verified |
| positive | [`TestOTCIngressGateRunsForADynamicGroupMember`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_dynamic_group_test.go#L81) | unit/verify | not verified |
| positive | [`TestRFC9234MixedUpdateLeakFromCustomer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_mixed_update_test.go#L108) | unit/verify | mutant, verified |
| positive | [`TestCheckOTCIngress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L247) | unit/verify | revert, verified |
| positive | [`role-otc-mixed-update-leak.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-otc-mixed-update-leak.ci#L8) | functional/verify | not verified |

### [`RFC9234-5-2`](#rfc9234-5-2)

If a route with the OTC Attribute is received from a Peer (i.e., remote AS with a Peer Role) and the Attribute has a value that is not equal to the remote (i.e., Peer's) AS number, then it is a route leak and MUST be considered ineligible. (§5)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/plugins/role/rfc9234_otc_mixed_update_test.go::TestRFC9234MixedUpdateLeakFromPeer, internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCIngressFilter, internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCIngressFilter#2 moved. Rejudged 2026-12-24 against RFC 9234 Section 5, ingress rule 2. The test change is only the cleanup of testRun. Forbidden: a route from a Peer whose OTC is not the Peer's AS kept eligible. Red, by reading: TestOTCIngressFilter reject_peer_otc_mismatch (OTC 65099, Peer AS 65003, answer must be FilterWithdraw) when checkOTCIngress loses the comparison; no other rule withdraws that input. accept_peer_otc_matches (OTC 65003) is red when a matching OTC is judged a leak, or when the route is stamped. That negative asserts not-withdraw and not a precise accept, so a FilterReject answer would pass it; evaluateOTCIngress returns no reject today. Not proved here: the engine's application of the withdraw answer, which reactor TestWithdrawVerdictReactorRails covers with no tag for this row.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOTCIngressFilter`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L408) | unit/verify | revert, verified |
| positive | [`TestRFC9234MixedUpdateLeakFromPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_mixed_update_test.go#L134) | unit/verify | mutant, verified |
| positive | [`TestOTCIngressFilter`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L417) | unit/verify | revert, unit-changed (the tagged unit's behavior changed since the red was observed) |

### [`RFC9234-5-3`](#rfc9234-5-3)

If a route is received from a Provider, a Peer, or an RS and the OTC Attribute is not present, then it MUST be added with a value equal to the AS number of the remote AS. (§5)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/plugins/role/rfc9234_otc_mixed_update_test.go::TestRFC9234MixedUpdateStampFromProvider, internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCIngressFilter moved. Rejudged 2026-12-24 against RFC 9234 Section 5, ingress rule 3. The test changes are only the cleanup of testRun. Forbidden: a route with no OTC from a Provider, a Peer or an RS left with none, or given another AS. Red, by reading: TestOTCIngressFilter stamp_from_provider, which wants FilterModify with otc 65002, the remote AS, in the answer of the filter; TestCheckOTCIngress stamp_from_provider, stamp_from_peer and stamp_from_rs when checkOTCIngress drops one of the three roles or returns another AS. Negatives: no stamp for a Customer or an RS-Client, nor for a withdrawal in either encoding (payloadAdvertisesNLRI). Peer and RS are proved at checkOTCIngress alone, not through the filter, and the positive tag claims the Provider only. Not proved: the stamp of a route in MP_REACH_NLRI, so IPv6, and the write of the otc set into the route, which policychain TestOwnerAttributeNumberSets covers with no tag for this row.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCheckOTCIngress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L242) | unit/verify | revert, verified |
| negative | [`TestOTCIngressNoStampOnMPUnreachOnly`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L2019) | unit/verify | not verified |
| negative | [`TestOTCIngressNoStampOnPureWithdrawal`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1990) | unit/verify | not verified |
| positive | [`TestRFC9234MixedUpdateStampFromProvider`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_mixed_update_test.go#L193) | unit/verify | mutant, verified |
| positive | [`TestOTCIngressFilter`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L395) | unit/verify | revert, unit-changed (the tagged unit's behavior changed since the red was observed) |

### [`RFC9234-5-4`](#rfc9234-5-4)

If a route is to be advertised to a Customer, a Peer, or an RS- Client (when the sender is an RS), and the OTC Attribute is not present, then when advertising the route, an OTC Attribute MUST be added with a value equal to the AS number of the local AS. (§5)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/component/bgp/plugins/role/rfc9234_otc_procedures_test.go::TestRFC9234OTCNotStampedOutsideTheDownstreamScope, internal/component/bgp/plugins/role/rfc9234_otc_procedures_test.go::TestRFC9234OTCStampedToEveryDownstreamDestination, internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCEgressNoStampOnMPUnreachOnly, internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCEgressNoStampOnPureWithdrawal, internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCEgressNoStampProvider, internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCEgressStampMod, internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCEgressStampsMixedWithdrawAndAnnounce, internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCEgressStampsToCustomerWhenSourceHasNoRoleConfig moved. Rejudged 2026-12-24 against RFC 9234 Section 5, egress rule 1. The Go test changes are only the cleanup of testRun; the .ci files and the interop checker are unchanged. Forbidden: a route with no OTC sent to a Customer, a Peer or an RS-Client without one, or with a value other than the local AS. Red, by reading: TestRFC9234OTCStampedToEveryDownstreamDestination when OTCEgressFilter drops one of the three roles or uses another AS; TestOTCEgressStampMod, TestOTCEgressStampsMixedWithdrawAndAnnounce, and the test of a source with no role config, which counts one operation and does not read its value. On the wire, exact bytes with OTC 65000 to a Customer and an RS-Client, in the daemon and forked, and FRR reads OTC 65001 in the interop scenario. Negatives: no stamp to a Provider or an RS, with NLRI and LocalAS set so that only the role decides, none over an OTC present, none on a withdrawal or an End-of-RIB. Not proved: a route in MP_REACH_NLRI, so IPv6, and a Peer on the wire.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9234OTCNotStampedOutsideTheDownstreamScope`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_procedures_test.go#L72) | unit/verify | mutant, verified |
| negative | [`TestOTCEgressNoStampOnMPUnreachOnly`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1916) | unit/verify | mutant, verified |
| negative | [`TestOTCEgressNoStampOnPureWithdrawal`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1895) | unit/verify | mutant, verified |
| negative | [`TestOTCEgressNoStampProvider`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L970) | unit/verify | mutant, verified |
| negative | [`checkOTCWithdrawal`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L931) | interop/nightly | not verified |
| negative | [`role-otc-fwd-withdraw.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-otc-fwd-withdraw.ci#L11) | functional/verify | not verified |
| negative | [`role-otc-rs-withdraw-eor.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-otc-rs-withdraw-eor.ci#L17) | functional/verify | not verified |
| positive | [`TestRFC9234OTCStampedToEveryDownstreamDestination`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_procedures_test.go#L53) | unit/verify | mutant, verified |
| positive | [`TestOTCEgressStampMod`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L930) | unit/verify | mutant, verified |
| positive | [`TestOTCEgressStampsMixedWithdrawAndAnnounce`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1957) | unit/verify | mutant, verified |
| positive | [`TestOTCEgressStampsToCustomerWhenSourceHasNoRoleConfig`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1096) | unit/verify | mutant, verified |
| positive | [`checkOTCWithdrawal`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_rfc.go#L930) | interop/nightly | mutant, verified |
| positive | [`role-otc-fwd-withdraw.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-otc-fwd-withdraw.ci#L8) | functional/verify | not verified |
| positive | [`role-otc-rs-client-dest-stamp-forked.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-otc-rs-client-dest-stamp-forked.ci#L24) | functional/verify | not verified |
| positive | [`role-otc-rs-client-dest-stamp.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-otc-rs-client-dest-stamp.ci#L12) | functional/verify | not verified |
| positive | [`role-otc-rs-withdraw-eor.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-otc-rs-withdraw-eor.ci#L14) | functional/verify | not verified |

### [`RFC9234-5-5`](#rfc9234-5-5)

If a route already contains the OTC Attribute, it MUST NOT be propagated to Providers, Peers, or RSes. (S5)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/plugins/role/rfc9234_otc_mixed_update_test.go::TestRFC9234MixedUpdateOTCNotSentToProvider, internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCEgressWireBytesCheck, internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCEgressWireBytesCheck#2 moved. Rejudged 2026-12-24 against RFC 9234 Section 5, egress rule 2. The test change is only the cleanup of testRun. Forbidden: a route with OTC sent to a Provider, a Peer or an RS. Red, by reading: TestOTCEgressWireBytesCheck, three exact refusals, when checkOTCEgress drops one of the three roles. The source has no role config and no metadata and the destination has no LocalAS, so the source-role rule, the export set and the Private Use boundary cannot give the refusal. The negatives, OTC to a Customer and no OTC to a Provider, are accepted, and are red on a refusal that ignores the role or the OTC. Not proved here: the withdrawal of an earlier version the destination holds, which ForwardUpdate sends on a policy reject.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOTCEgressWireBytesCheck`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1756) | unit/verify | mutant, verified |
| positive | [`TestRFC9234MixedUpdateOTCNotSentToProvider`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_mixed_update_test.go#L220) | unit/verify | mutant, verified |
| positive | [`TestOTCEgressWireBytesCheck`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1755) | unit/verify | mutant, verified |

### [`RFC9234-5-6`](#rfc9234-5-6)

Once the OTC Attribute has been set, it MUST be preserved unchanged (this also applies to an AS Confederation). (S5)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCAttrModHandlerExistingPreserved, internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCAttrModHandlerNewAttr, internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCEgressExistingOTCNotRewrittenToLocalASN moved. Rejudged 2026-12-24 against RFC 9234 Section 5. The change of TestOTCEgressExistingOTCNotRewrittenToLocalASN is only the cleanup of testRun. Forbidden: a set OTC changed or removed by Ze. Red, by reading: that test (OTC 64496, NLRI, to a Customer, local AS 64497, no operation may be queued) when OTCEgressFilter loses the !hasOTC condition; TestOTCAttrModHandlerExistingPreserved (source 65001, set of 65000, 65001 emitted) when otcAttrModHandler does not keep the source. The negative TestOTCAttrModHandlerNewAttr shows that a set does create an OTC where none exists. The handler test compares the length and the value, not the flags octet. The producer change in otcAttrModHandler is the route of a report, not the KeepAll. Not proved by a tag of this row: a refused suppression (TestOTCSuppressRefusedAndPreserved) and the bytes on the wire. The confederation clause has no code to test, because Ze has no confederation (RFC9234-5-7, 5-8).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOTCAttrModHandlerNewAttr`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1518) | unit/verify | not verified |
| positive | [`TestOTCAttrModHandlerExistingPreserved`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1539) | unit/verify | not verified |
| positive | [`TestOTCEgressExistingOTCNotRewrittenToLocalASN`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1352) | unit/verify | mutant, verified |

### [`RFC9234-5-7`](#rfc9234-5-7)

If an OTC Attribute is added on egress from the AS Confederation, its value MUST equal the AS Confederation Identifier. (S5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9234-5-7, so there is no linked test.

### [`RFC9234-5-8`](#rfc9234-5-8)

Also, on egress from the AS Confederation, an UPDATE MUST NOT contain an OTC Attribute with a value corresponding to any Member-AS Number other than the AS Confederation Identifier. (S5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9234-5-8, so there is no linked test.

### [`RFC9234-5-9`](#rfc9234-5-9)

On egress from the Internet- facing AS, the OTC Attribute MUST NOT contain a value other than the Internet-facing ASN. (S5)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCEgressStampLocalASN moved. Rejudged 2026-12-24 against RFC 9234 Section 5. The change of TestOTCEgressStampLocalASN is only the cleanup of testRun. The sentence is about private AS numbers behind an Internet-facing AS, and stands beside the duty to keep a set OTC unchanged, so Ze refuses the route and does not rewrite it. Red, by reading: the negative TestRFC9234PrivateOTCDoesNotLeavePublicEgress, on both transports and at the four ends of the RFC 6996 ranges, when privateOTCLeavesPublicAS admits one or a rewrite is queued; TestPublicOTCBoundaryStillStampsUnmarkedRoutes when the stamp is not 64497; TestPrivateOTCBoundaryPreservesOtherSessions on a refusal of the local OTC, a public upstream OTC, a private or internal session, or a withdrawal; TestOTCEgressStampLocalASN when the stamp takes the source or destination AS. The last uses 64999, itself a Private Use number, so it proves the choice of LocalAS and not the public boundary. The check runs only where a role activates the egress member.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9234PrivateOTCDoesNotLeavePublicEgress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_private_otc_test.go#L20) | unit/verify | revert, verified |
| positive | [`TestOTCEgressStampLocalASN`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1307) | unit/verify | revert, verified |
| positive | [`TestPrivateOTCBoundaryPreservesOtherSessions`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_private_otc_test.go#L53) | unit/verify | revert, verified |
| positive | [`TestPublicOTCBoundaryStillStampsUnmarkedRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_private_otc_test.go#L113) | unit/verify | revert, verified |

### [`RFC9234-5-10`](#rfc9234-5-10)

The described ingress and egress procedures are applicable only for the address families AFI 1 (IPv4) and AFI 2 (IPv6) with SAFI 1 (unicast) in both cases and MUST NOT be applied to other address families by default. (S5)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), stale-unit: internal/component/bgp/plugins/role/rfc9234_otc_mixed_update_test.go::TestRFC9234MixedUpdateLeakSparesVPN, internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCEgressUnicastOnly, test/plugin/role-otc-mixed-update-leak.ci moved. Rejudged 2026-12-24 against RFC 9234 Section 5. The test changes are only the cleanup of testRun; the weakness is older. TestOTCEgressUnicastOnly claims that no OTC is applied to a multicast route, but its destination has no LocalAS, so OTCEgressFilter queues no stamp even with the family gate removed, and the route is accepted either way. Its record breaks the return value, which proves the accept and not the claim. Survivor, by reading: isPayloadUnicast taking SAFI 2 in MP_REACH_NLRI as unicast leaves every tagged test green, and a multicast route to a Customer is then stamped. TestOTCEgressNonUnicastWithdrawalNotProcessed cannot fail on its no-stamp claim either: a withdrawal is never stamped. What is proved: TestOTCNonUnicastWithdrawalSkipsOTCProcedures, for VPNv4 on egress and EVPN on ingress, TestIsPayloadUnicastMPUnreachFamily, for withdrawals and VPNv4 in MP_REACH, and the negative TestOTCEgressStampMod, that IPv4 unicast is stamped. The code complies by reading, and the untagged TestIsPayloadUnicast and role-otc-unicast-scope.ci cover the survivor. To close: LocalAS 65000 on the destination of TestOTCEgressUnicastOnly, with a record that breaks the gate.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOTCEgressStampMod`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L931) | unit/verify | mutant, verified |
| positive | [`TestRFC9234MixedUpdateLeakSparesVPN`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_mixed_update_test.go#L151) | unit/verify | mutant, verified |
| positive | [`TestIsPayloadUnicastMPUnreachFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L2051) | unit/verify | not verified |
| positive | [`TestOTCEgressNonUnicastWithdrawalNotProcessed`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L2094) | unit/verify | mutant, verified |
| positive | [`TestOTCEgressUnicastOnly`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1383) | unit/verify | mutant, verified |
| positive | [`TestOTCNonUnicastWithdrawalSkipsOTCProcedures`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L2134) | unit/verify | mutant, verified |
| positive | [`role-otc-mixed-update-leak.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-otc-mixed-update-leak.ci#L13) | functional/verify | not verified |

### [`RFC9234-5-11`](#rfc9234-5-11)

The operator MUST NOT have the ability to modify the procedures defined in this section. (S5)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), stale-unit: internal/component/bgp/plugins/role/rfc9234_otc_procedures_test.go::TestRFC9234OTCProceduresSurviveOperatorSettings, internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCEgressWireBytesCheck, test/parse/role-member-inactive-refused.ci, test/parse/role-member-named-refused.ci moved. Rejudged 2026-12-24 against RFC 9234 Section 5. The test changes are only the cleanup of testRun; the weakness is older. Proved: with strict set and an export set of all roles, TestRFC9234OTCProceduresSurviveOperatorSettings still wants the ingress stamp, the ingress withdraw, the egress refusal and the egress stamp, and is red when one of them obeys those settings. TestOTCEgressWireBytesCheck proves that the refusal needs no role config of the source, and no more; its claim says that operator config cannot disable the procedure. Not proved: the way an operator would modify the procedures, a filter list that names or deactivates bgp-role:otc-ingress or bgp-role:otc-egress. Survivor, by reading: Required set to false in otcInsertions leaves both tagged tests green, because they call the filters directly. The code refuses such a list, and test/parse/role-member-inactive-refused.ci, role-member-named-refused.ci and TestOTCExportInsertionReachesRolelessDestination check it, but none has a tag for this row. To close: tag those tests with a record, and cut the two claims to what they set (role transit-asns is not set either).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC9234OTCProceduresSurviveOperatorSettings`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_procedures_test.go#L92) | unit/verify | mutant, verified |
| positive | [`TestOTCEgressWireBytesCheck`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1757) | unit/verify | mutant, verified |
| positive | [`role-member-inactive-refused.ci`](https://github.com/ze-software/ze/blob/main/test/parse/role-member-inactive-refused.ci#L9) | functional/verify | mutant, verified |
| positive | [`role-member-named-refused.ci`](https://github.com/ze-software/ze/blob/main/test/parse/role-member-named-refused.ci#L9) | functional/verify | not verified |

### [`RFC9234-6-1`](#rfc9234-6-1)

Roles MUST NOT be configured on an eBGP session with a Complex peering relationship. (S6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9234-6-1, so there is no linked test.

### [`RFC9234-3.1-1`](#rfc9234-3.1-1)

Customer: MAY propagate any route learned from a Customer, or that is locally originated, to a Provider. All other routes MUST NOT be propagated. Route Server (RS): MAY propagate any available route to a Route Server Client (RS-Client). Route Server Client (RS-Client): MAY propagate any route learned from a Customer, or that is locally originated, to an RS. All other routes MUST NOT be propagated. Peer: MAY propagate any route learned from a Customer, or that is locally originated, to a Peer. All other routes MUST NOT be propagated. (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCEgressFilter, internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCEgressFilter#2, internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCEgressFilter#3, internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCEgressFilter#4, internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCEgressFilter#5, internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCEgressFilter#6, internal/component/bgp/plugins/role/rfc9234_otc_test.go::TestOTCEgressFilter#7 moved. Rejudged 2026-12-24 against RFC 9234 Section 3.1. The test change is only the cleanup of the learned roles, now a field of testRun. Forbidden: a route that came from a Provider, a Peer, an RS or an RS-Client sent to a Provider, a Peer or an RS. Red, by reading: TestOTCEgressFilter when OTCEgressFilter drops one of the four source roles (customer to a Provider, peer to a Peer and an RS, rs-client to a Provider, rs to all three) or one of the three destination roles. These payloads carry no OTC and the source has no role config, so neither the OTC rule nor an export set can withhold the route. TestOTCEgressSuppressProviderLearnedWithoutMeta is red when resolveSrcRole loses the config fallback. Negatives: a Customer route to a Provider, and an RS-Client route to a Customer and an RS-Client, are accepted. One negative claim calls the prohibition scoped to Provider/Peer/RS-learned routes; it also covers an RS-Client, as the later tags say. Not judged: a source with no role config, whose relationship Ze does not know and which it does not withhold.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOTCEgressFilter`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L588) | unit/verify | mutant, claim-changed (the tag's claim was reworded, and a red observed against the old sentence proves nothing about the new one) |
| positive | [`TestOTCEgressFilter`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L578) | unit/verify | mutant, verified |
| positive | [`TestOTCEgressSuppressProviderLearnedWithoutMeta`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1041) | unit/verify | mutant, verified |

### [`RFC9234-5-12`](#rfc9234-5-12)

The OTC Attribute is considered malformed if the length value is not 4. An UPDATE message with a malformed OTC Attribute SHALL be handled using the approach of "treat-as-withdraw" [RFC7606]. (§5)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), stale-unit: internal/component/bgp/message/rfc9234_otc_length_test.go::TestRFC9234OTCLengthFourIsAccepted, internal/component/bgp/message/rfc9234_otc_length_test.go::TestRFC9234OTCLengthNotFourIsTreatAsWithdraw, internal/component/bgp/plugins/role/rfc9234_otc_malformed_test.go::TestRFC9234OTCOfLengthFourIsNotTreatedAsWithdraw, test/plugin/otc-malformed-without-role-withdraws.ci, test/plugin/otc-malformed-without-role-withdraws.ci#2 moved. Rejudged 2026-12-24 against RFC 9234 Section 5: 'An UPDATE message with a malformed OTC Attribute SHALL be handled using the approach of treat-as-withdraw'. The sentence names no role. Every tagged test uses a peer with a role, and the code obeys only there: otcInsertions puts otc-ingress on role peers alone, decideOTCIngress returns before findOTC when the peer has no role config, and attrValidators in message/rfc7606.go has no entry for code 35, though the flags of OTC are judged on every session. So a unicast UPDATE with an OTC of another length from a peer with no role is accepted, and no tagged test shows it. On egress findOTC reports it as absent, so checkOTCEgress does not withhold it from a Provider. Proved for a role peer: lengths 0, 3, 5 and 8 answer FilterWithdraw with no set, length 4 does not, and role-otc-malformed-treat-as-withdraw.ci shows the exact withdrawal and the kept announcement on the wire. To close: judge the length on every session, as the flags are, with a tagged test of a peer with no role. The earlier enforced verdicts did not consider that peer.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC9234OTCLengthFourIsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc9234_otc_length_test.go#L99) | unit/verify | mutant, verified |
| negative | [`TestRFC9234OTCOfLengthFourIsNotTreatedAsWithdraw`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_malformed_test.go#L56) | unit/verify | revert, verified |
| negative | [`TestCheckOTCIngress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L258) | unit/verify | not verified |
| negative | [`otc-malformed-without-role-withdraws.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/otc-malformed-without-role-withdraws.ci#L13) | functional/verify | mutant, verified |
| negative | [`role-otc-malformed-treat-as-withdraw.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-otc-malformed-treat-as-withdraw.ci#L11) | functional/verify | mutant, verified |
| positive | [`TestRFC9234OTCLengthNotFourIsTreatAsWithdraw`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/rfc9234_otc_length_test.go#L74) | unit/verify | mutant, verified |
| positive | [`TestRFC9234OTCOfAnyLengthButFourIsTreatedAsWithdraw`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_malformed_test.go#L36) | unit/verify | mutant, verified |
| positive | [`TestOTCIngressMalformedTreatAsWithdraw`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_otc_test.go#L1810) | unit/verify | mutant, verified |
| positive | [`otc-malformed-without-role-withdraws.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/otc-malformed-without-role-withdraws.ci#L9) | functional/verify | not verified |
| positive | [`role-otc-malformed-treat-as-withdraw.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-otc-malformed-treat-as-withdraw.ci#L7) | functional/verify | mutant, verified |

### [`RFC9234-4.2-5`](#rfc9234-4.2-5)

An operator may choose to apply a "strict mode" in which the receipt of a BGP Role Capability from the remote AS is required. When operating in the "strict mode", if the BGP Role Capability is sent but one is not received, the connection is rejected using the Role Mismatch Notification (code 2, subcode 11). (§4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-02 by an independent auditor who authored none of the bgp-role changes. RFC 9234 Section 4.2: "When operating in the "strict mode", if the BGP Role Capability is sent but one is not received, the connection is rejected using the Role Mismatch Notification (code 2, subcode 11)." The only change to the file-scoped .ci units it judged (655d07b59b, 3459b6e390) deletes the `policy { reject-asn NO-TRANSIT { indirect [ 3356 ] } }` block, its four comment lines, and `filters [ inactive:NO-TRANSIT ];` from each bound import and export chain, leaving `final accept;`. That filter was deactivated and never ran; it existed only because the config then required a role's bound chain to name a transit-refusing filter, and 655d07b59b made that check a filter the bgp-role plugin inserts itself. Every OPEN capability option, every action=send and every expect/reject line (the exact NOTIFICATION or UPDATE hex) is byte-identical, so each case still isolates the same condition and asserts the same exact outcome. The discrimination records on these .ci carriers (validateOpenRolePair) were re-taken over the changed units in this session. Verdict unchanged: enforced. Earlier judgement follows. Rejudged 2026-10-31 by an auditor who authored none of the change. The only change to test/plugin/role-strict-enforcement.ci since the last stamp is cabb706c11 moving the policy block from inside bgp {} to the top-level policy root, the same lines re-indented; every action, expect, reject and option line is byte-identical, so the carriers drive the same inputs and assert the same outcomes. Verdict unchanged. RFC 9234 Section 4.2: "An operator may choose to apply a "strict mode" in which the receipt of a BGP Role Capability from the remote AS is required." "When operating in the "strict mode", if the BGP Role Capability is sent but one is not received, the connection is rejected using the Role Mismatch Notification (code 2, subcode 11)." role/validate.go::validateOpenRolePair branches on cfg.strict when peerRoles is empty. role-strict-enforcement.ci configures customer and strict true, drops capability 9 from the remote OPEN and requires exact NOTIFICATION 2/11. TestValidateOpenStrictModeRefusesADynamicGroupMemberWithNoRole checks strict refusal with 2/11 and acceptance of the corresponding group member; TestValidateOpenRolePair_NoPeerRole_NoStrict accepts a missing remote role with strict false. The adjacent backward-compatibility sentence says SHOULD ignore absence, not MUST; the negative pins the chosen non-strict behavior without upgrading that SHOULD. The functional fixture remains ASN 1/1 as before; it is supplemented by the role/group unit controls, not described as an eBGP wire fixture. Rejudged independently against RFC source and every tagged carrier on 2026-10-22. Functional judgments use the corresponding test/draft/plugin files, not the unpromoted old-syntax live files. Their inactive NO-TRANSIT import/export policies explicitly end in accept; reactor runEgressPolicyChain applies that final only after mandatory in-process OTC, and OPEN validation is independent. This is a source judgment, not a new runtime or discrimination result; parent owns promotion and native freshness before stamping.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestValidateOpenRolePair_NoPeerRole_NoStrict`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_validate_test.go#L112) | unit/verify | revert, verified |
| positive | [`TestValidateOpenStrictModeRefusesADynamicGroupMemberWithNoRole`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/role/rfc9234_dynamic_group_test.go#L176) | unit/verify | not verified |
| positive | [`role-strict-enforcement.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/role-strict-enforcement.ci#L4) | functional/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | ze-work agent, spec-rfcgate-6 phase 3, rfc9234 |
| Signed off | 2026-08-31 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc9234.txt |
| Source fingerprint | 34079d5254c6a473 |
| Record | standards/rfc/extraction/rfc9234.json |
| Mapped sentences | 19 |
| Declined as scope | 2 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | skipped (front-matter) | Title block, Status of This Memo, Copyright Notice, Abstract and Table of Contents. The Abstract restates section 1 and directs no speaker. |
| `1` | Introduction | 0 | reviewed | Introduction. Indicative prose: what a route leak is, with RFC 7908 named for the taxonomy, why configuration-based prevention is unchecked, and what this document adds. Its one modal, "An eBGP speaker may require the use of this capability and confirmation of the BGP Role with a neighbor for the BGP OPEN to succeed", is lowercase, so under this document's own section 2 it carries no RFC 2119 level; it previews the strict mode that section 4.2 states and that rfc/short/rfc9234.md carries as RFC9234-4.2-5. |
| `2` | Requirements Language | 0 | reviewed | Requirements Language. The BCP 14 key-words paragraph, which states that the key words bind only when they appear in all capitals. It tells a reader how to read the other sections and binds no speaker, which is why the derivation excludes it from the site inventory. |
| `3` | Terminology | 0 | reviewed | Terminology. Defines "local AS" and "remote AS", and imports RFC 4271's meaning for "route is ineligible" ("ineligible to be installed in Loc-RIB and will be excluded from the next phase of route selection"). Definitions, no directive. That imported meaning is what the ingress leak rejection owes: checkOTCIngress (internal/component/bgp/plugins/role/otc.go) answers otcRejectLeak rather than dropping the session. |
| `3.1` | Peering Relationships | 3 | reviewed | Peering Relationships. Five role bullets giving the Gao-Rexford propagation rules. Three identical sentences, "All other routes MUST NOT be propagated.", close the Customer, the RS-Client and the Peer bullet; rfc/short/rfc9234.md states one row, RFC9234-3.1-1, whose text covers all three roles, so the first site maps it and the two later ones are duplicates of it. The Provider and RS bullets, and every "MAY propagate" clause, are permissions rather than obligations. "A BGP speaker may apply policy to reduce what is announced", "Violation of the route propagation rules listed above may result in route leaks" and the closing pointer to section 5 are lowercase and indicative. |
| `4` | BGP Role | 0 | reviewed | BGP Role. No capitalised MUST-level site. Its one directive is the SHOULD to configure a Role at the local AS for each eBGP session, with the Complex peering exception, carried as the unsourced id below. The five allowed Role definitions are terminology, and "BGP Roles are mutually confirmed using the BGP Role Capability" is a pointer to sections 4.1 and 4.2. |
| `4.1` | BGP Role Capability | 2 | reviewed | BGP Role Capability. Capability Code 9, Length 1 and Table 1's role values 0 through 4 with 5-255 unassigned are value assignments, stated indicatively, and are carried by the Wire Formats and Constants tables of rfc/short/rfc9234.md rather than by a requirement row. Two capitalised sites, mapped below to RFC9234-4.1-1 and RFC9234-4.1-2. The closing sentence, "The error handling when multiple BGP Role Capabilities are received is described in Section 4.2", is a pointer. |
| `4.2` | Role Correctness | 3 | reviewed | Role Correctness. Three capitalised sites, mapped below to RFC9234-4.2-1 through RFC9234-4.2-3, plus Table 2's allowed pairs, which the sites reference rather than state. Three sentences the site scan cannot see: the backward-compatibility SHOULD to ignore a missing Role Capability and proceed (unsourced id below); the "strict mode" paragraph, written indicatively ("the connection is rejected using the Role Mismatch Notification") and carried as the MAY row RFC9234-4.2-5, whose local behaviour is the strict leaf defaulting to false in internal/component/bgp/plugins/role/yang/ze-role.yang; and "If an eBGP speaker receives multiple but identical BGP Role Capabilities with the same value in each, then the speaker considers them to be a single BGP Role Capability and proceeds [RFC5492]", which states no RFC 2119 level and defers the merge to RFC 5492, so it adds no obligation of this document. |
| `5` | BGP Only to Customer (OTC) Attribute | 12 | reviewed | BGP Only to Customer (OTC) Attribute. The document's main normative section: twelve capitalised MUST-level sites, all mapped below. Its remaining sentences are definition ("an optional transitive Path Attribute of the UPDATE message with Attribute Type Code 35 and a length of 4 octets", and "The OTC Attribute is considered malformed if the length value is not 4", which supplies the condition site 5:6 acts on), rationale (the leak prevention and detection paragraphs, and the early-adopter paragraph observing that the OTC value is the same whether the remote AS or the local AS sets it), and the NOT RECOMMENDED sentence about AS Confederations, which is the unsourced id below. Two lead-ins scope the sites rather than add a requirement: "The following ingress procedure applies to the processing of the OTC Attribute on route receipt" and "The following egress procedure applies to the processing of the OTC Attribute on route advertisement". Both are indicative, and both are why payloadAdvertisesNLRI (internal/component/bgp/plugins/role/otc.go) gates the two stamping rules on the UPDATE carrying reachable NLRI: an UPDATE that only withdraws, and an End-of-RIB marker, are neither a route received nor a route advertised. |
| `6` | Additional Considerations | 1 | reviewed | Additional Considerations. One capitalised site, mapped below to RFC9234-6-1. Its one further directive is the SHOULD to use Roles on each session once a Complex relationship is segregated, the unsourced id below. The rest is commentary: per-prefix policy as an alternative with no in-band check, the effect of an incorrect Role or OTC value, AS migration under RFC 7705 where a router sets OTC to the ASN it currently represents, and a pointer to RFC 7606 section 6 for the negative impacts of treat-as-withdraw. |
| `7` | IANA Considerations | 0 | skipped (iana) | IANA Considerations. Records Capability Code 9, the new "BGP Role Value" subregistry with Table 3, OPEN Message Error subcode 11 "Role Mismatch", the deprecation of subcodes 8-10, and Path Attribute code 35. Binds IANA, not a speaker. |
| `8` | Security Considerations | 0 | reviewed | Security Considerations. States that the RFC 4271 and RFC 4272 considerations apply, describes what a misconfigured Role does to prefix propagation, discourages strict mode as a default in lowercase ("Implementations with such default behavior are strongly discouraged"), and describes OTC removal by an on-path attacker and OTC addition by a Customer as threats BGPsec does not cover. No capitalised keyword and no countermeasure directed at a speaker. The discouraged default is met: the strict leaf defaults to false (internal/component/bgp/plugins/role/yang/ze-role.yang). |
| `9` | References | 0 | skipped (references) | References. The heading only; its entries are in 9.1 and 9.2. |
| `9.1` | not stated | 0 | skipped (references) | Normative References: RFC 2119, RFC 4271, RFC 5065, RFC 5492, RFC 7606, RFC 7908, RFC 8126, RFC 8174. |
| `9.2` | not stated | 0 | skipped (references) | Informative References: GAO-REXFORD, RFC 4272, RFC 7705, RFC 7938, RFC 8205. The Acknowledgments, Contributors and Authors' Addresses blocks that close the document fall in this section's body and state no obligation. |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `3.1:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The same sentence closing the RS-Client bullet. It restates for the RS-Client Role the prohibition RFC9234-3.1-1 already carries for all three Roles, and site 3.1:1 maps that id. OTCEgressFilter (internal/component/bgp/plugins/role/otc.go) enforces all three in one expression: a destination resolving to Provider, Peer or RS is refused a route whose source resolves to Customer, Peer or RS-Client. | All other routes MUST NOT be propagated. |
| `3.1:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The same sentence closing the Peer bullet. It restates for the Peer Role the prohibition RFC9234-3.1-1 already carries for all three Roles, and site 3.1:1 maps that id. | All other routes MUST NOT be propagated. |

## Superseded

No document obsoletes RFC 9234, so its obligations are stated where they were written.
