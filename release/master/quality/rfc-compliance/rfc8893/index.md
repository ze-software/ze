# RFC 8893 - Resource Public Key Infrastructure (RPKI) Origin Validation for BGP Export

RPKI origin validation on export. Every requirement listed for RFC 8893, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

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
| Tests shown to detect a fault | 11 | 11 of 11 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 4 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 4 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 4 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 4 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 4 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 4 | of 6 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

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
| Public row | RPKI origin validation on export |
| Automatic checks | Included |
| Requirements | 6 |
| Mandatory requirements (MUST level) | 4 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 11 |
| Tests linked to requirements | 11 |
| Recorded audit verdicts | 4 |
| Fault test records | 11 |
| Summary | `standards/rfc/short/rfc8893.md` |
| Requirement table | `standards/rfc/requirements/rfc8893.md` |
| RFC text | `standards/rfc/full/rfc8893.txt` |

## Automatic checks

Included in automatic checks: Four MUST-level requirements, all recorded as `{gap}`. Ze performs RPKI origin validation on received routes only: the rpki plugin validates the origin AS of a route as received (internal/component/bgp/plugins/rpki/rpki.go::handleStructuredUpdate, rpkiOriginASFromASPath) and the reactor applies the decision before export (internal/component/bgp/reactor/forward_validation.go). No export or redistribution policy can read a validation state, and no validation runs on the effective origin AS after egress modification. RFC8893-1-1 and RFC8893-1-2 bind validation after egress policy; RFC8893-3-1 binds the same policy primitives on ingress, redistribution and egress; RFC8893-3-2 binds the effective origin AS on egress. The two SHOULDs of Section 4 are not gated. The walk is recorded in standards/rfc/extraction/rfc8893.json at register rfc2119, all four sites mapped. Enrolled 2026-10-26.

## Published support status

**Area:** RPKI origin validation on export

**Test verification:** 4 of 4 MUST proven

**Evidence:** unit 4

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

**Positive and negative tests (4):** [`RFC8893-1-1`](#rfc8893-1-1), [`RFC8893-1-2`](#rfc8893-1-2), [`RFC8893-3-1`](#rfc8893-3-1), [`RFC8893-3-2`](#rfc8893-3-2)

## Figures

- **MUST bar**: Ze verified 4
- **Overview bar**: Ze MUST verified 4, Not assessed 2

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

Source: [data/rfc/rfc8893.json](../../../../../data/rfc/rfc8893.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC8893-1-1` | A validating BGP speaker MUST apply Route Origin Validation policy semantics (see Section 2 of [RFC6811] and Section 4 of [RFC8481]) after applying any egress configuration and policy. (§1) | MUST | 1 | **positive:** `unit/verify` [`TestRFC8893EgressValidationAppliesAfterEgressConfigAndPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L179). **positive:** `unit/verify` [`TestRPKIPluginPublishesOriginValidatorSeam`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rpki/rfc8893_policy_seam_test.go#L16). **negative:** `unit/verify` [`TestRFC8893EgressValidationRejectsRouteInvalidAfterEgressConfigAndPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L339) |
| `RFC8893-1-2` | Any AS_PATH modifications resulting in effective origin AS change MUST be taken into account. (§1) | MUST | 1 | **positive:** `unit/verify` [`TestRFC8893ASPathModificationsChangingEffectiveOriginAS`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L452). **negative:** `unit/verify` [`TestRFC8893ASPathModificationToUnauthorizedOriginIsRejected`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L574) |
| `RFC8893-3-1` | BGP implementations supporting RPKI-based origin validation MUST provide the same policy configuration primitives for decisions based on the validation state available for use in ingress, redistribution, and egress policies. (§3) | MUST | 3 | **positive:** `unit/verify` [`TestRFC8893RedistributePolicyFiltersByRPKIValidationState`](https://github.com/ze-software/ze/blob/main/internal/plugins/redistribute/rfc8893_redistribute_validation_test.go#L24). **positive:** `unit/verify` [`TestRFC8893SamePolicyPrimitiveAcrossIngressRedistributionAndEgress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L648). **negative:** `unit/verify` [`TestRFC8893RedistributeInactiveValidatorRefusesValidMatch`](https://github.com/ze-software/ze/blob/main/internal/plugins/redistribute/rfc8893_redistribute_validation_test.go#L117). **negative:** `unit/verify` [`TestRFC8893ValidationStatePrimitiveRefusesInvalidConfigAndInactiveValidator`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L711) |
| `RFC8893-3-2` | When applied to egress policy, validation state MUST be determined using the effective origin AS of the route as it will (or would) be announced to the peer. (§3) | MUST | 3 | **positive:** `unit/verify` [`TestRFC8893EgressValidationUsesEffectiveAnnouncedOriginAS`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L786). **negative:** `unit/verify` [`TestRFC8893EgressValidationDoesNotUseStaleReceivedOriginAS`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L872) |
| `RFC8893-4-1` | It SHOULD be possible to specify a selective origin validation policy to be applied after any existing non-validating outbound policies. (§4) | SHOULD | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC8893-4-2` | An implementation SHOULD be able to list announcements that were not sent to a peer, e.g., because they were marked Invalid, as long as the router still has them in memory. (§4) | SHOULD | 4 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

RFC 8893 lists no missing behavior, and every mandatory requirement included in automatic checks has a linked test.

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC8893-1-1`](#rfc8893-1-1)

A validating BGP speaker MUST apply Route Origin Validation policy semantics (see Section 2 of [RFC6811] and Section 4 of [RFC8481]) after applying any egress configuration and policy. (§1)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/reactor/filter_ordered.go::Reactor.runEgressPolicyChainASN4ForPeer moved. Independent re-audit against RFC 8893 Section 1 ('A validating BGP speaker MUST apply Route Origin Validation policy semantics (see Section 2 of [RFC6811] and Section 4 of [RFC8481]) after applying any egress configuration and policy') after unified policy statements (policy.StatementFilterType) and multi-prefix split-group support landed in filter_library.go, filter_ordered.go, policy_dryrun_library.go, and rfc8893_egress_validation_test.go. runPostEgressRPKIValidation preserves Pass-2 post-egress ordering (extending it across split groups via runPostPassAcrossGroups), runEgressPolicyChainASN4ForPeer and runStaleChainWithMeta still skip RPKI validation during Pass 1 and invoke runPostEgressRPKIValidation strictly after non-validating egress policy and final judges, and traceLibraryChain delegates to traceLibraryChainWithGroups with the identical ordering. Both rfc8893_egress_validation_test.go tests migrated drop-invalid from retired MatchFilterType to StatementFilterType (rfc8893DropInvalidConfig) while preserving all exact assertions across export chain ordering, live as-override forwarding, multi-prefix partial drop, stale readvertise, dry-run trace order, SessionFacts/captureOriginatedFacts, and AS_SET OriginNone rejection; TestRPKIPluginPublishesOriginValidatorSeam is unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8893EgressValidationRejectsRouteInvalidAfterEgressConfigAndPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L339) | unit/verify | revert, verified |
| positive | [`TestRPKIPluginPublishesOriginValidatorSeam`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rpki/rfc8893_policy_seam_test.go#L16) | unit/verify | revert, verified |
| positive | [`TestRFC8893EgressValidationAppliesAfterEgressConfigAndPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L179) | unit/verify | revert, verified |

### [`RFC8893-1-2`](#rfc8893-1-2)

Any AS_PATH modifications resulting in effective origin AS change MUST be taken into account. (§1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-audit against RFC 8893 Section 1 ('Any AS_PATH modifications resulting in effective origin AS change MUST be taken into account.'), standards/rfc/short/rfc8893.md, both tagged units in internal/component/bgp/reactor/rfc8893_egress_validation_test.go, and the three cited producers (View.EffectiveOriginAS, Peer.buildForwardFacts, PeerSettings.SessionFacts). Peer.buildForwardFacts changed only its unrelated rsRelaySendName field (ffa1e7aa58) and peer_settings.go changed only busgraph type qualifiers (c8bc62b2ec); ASOverride and RFC 7705 SecondaryAS propagation into PeerFilterInfo and EffectiveOriginAS is unchanged. TestRFC8893ASPathModificationsChangingEffectiveOriginAS (positive) proves egress RPKI validation reflects all five effective-origin-changing mechanisms (remove-private-as strip to empty -> LocalAS, remove-private-as peer-as replacement -> PeerAS, live-forwarded as-override -> LocalAS, RFC 7705 SecondaryAS on empty AS_PATH, and external raw AS_PATH rewrite), while TestRFC8893ASPathModificationToUnauthorizedOriginIsRejected (negative) proves modifications yielding an unauthorized origin AS are rejected and transit-only as-override preserves a Valid origin.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8893ASPathModificationToUnauthorizedOriginIsRejected`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L574) | unit/verify | revert, verified |
| positive | [`TestRFC8893ASPathModificationsChangingEffectiveOriginAS`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L452) | unit/verify | revert, verified |

### [`RFC8893-3-1`](#rfc8893-3-1)

BGP implementations supporting RPKI-based origin validation MUST provide the same policy configuration primitives for decisions based on the validation state available for use in ingress, redistribution, and egress policies. (§3)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/policychain/match_rpki.go::compileBGPRPKIValidationState, internal/component/bgp/reactor/rfc8893_egress_validation_test.go::TestRFC8893SamePolicyPrimitiveAcrossIngressRedistributionAndEgress, internal/component/bgp/reactor/rfc8893_egress_validation_test.go::TestRFC8893ValidationStatePrimitiveRefusesInvalidConfigAndInactiveValidator, internal/component/policy/match_route.go::ParseRPKIValidationStates, internal/component/policy/match_route.go::compileRouteRPKIValidationState, internal/core/rib/policy/rpki.go::SetLocalOriginAS, internal/plugins/redistribute/redistribute.go::applyBatchOriginAS, internal/plugins/redistribute/redistribute.go::redistRoute, internal/plugins/redistribute/rfc8893_redistribute_validation_test.go::TestRFC8893RedistributeInactiveValidatorRefusesValidMatch, internal/plugins/redistribute/rfc8893_redistribute_validation_test.go::TestRFC8893RedistributePolicyFiltersByRPKIValidationState moved. Independent re-judgment 2026-12-20 against RFC 8893 Section 3 ("BGP implementations supporting RPKI-based origin validation MUST provide the same policy configuration primitives for decisions based on the validation state available for use in ingress, redistribution, and egress policies"). ParseRPKIValidationStates changed since a530c29fcf only by an `enumeration: yang` comment naming its YANG leaf; the accepted states and refusals are unchanged. The four tagged tests are unchanged and compile the same rpki-validation-state statement across BGP import, redistribute import and BGP export.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8893ValidationStatePrimitiveRefusesInvalidConfigAndInactiveValidator`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L711) | unit/verify | revert, verified |
| negative | [`TestRFC8893RedistributeInactiveValidatorRefusesValidMatch`](https://github.com/ze-software/ze/blob/main/internal/plugins/redistribute/rfc8893_redistribute_validation_test.go#L117) | unit/verify | revert, verified |
| positive | [`TestRFC8893SamePolicyPrimitiveAcrossIngressRedistributionAndEgress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L648) | unit/verify | revert, verified |
| positive | [`TestRFC8893RedistributePolicyFiltersByRPKIValidationState`](https://github.com/ze-software/ze/blob/main/internal/plugins/redistribute/rfc8893_redistribute_validation_test.go#L24) | unit/verify | revert, verified |

### [`RFC8893-3-2`](#rfc8893-3-2)

When applied to egress policy, validation state MUST be determined using the effective origin AS of the route as it will (or would) be announced to the peer. (§3)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/reactor/filter_ordered.go::Reactor.runEgressPolicyChainASN4ForPeer, internal/component/bgp/reactor/peer_forward_facts.go::Peer.buildForwardFacts moved. Independent re-audit against RFC 8893 Section 3 ('When applied to egress policy, validation state MUST be determined using the effective origin AS of the route as it will (or would) be announced to the peer') after unified policy statements migrated only-valid to StatementFilterType (rfc8893OnlyValidConfig) and filter_library.go/filter_ordered.go added split-group support while preserving post-egress RPKI validation over the rewritten outgoing body and EffectiveOriginAS. Positive TestRFC8893EgressValidationUsesEffectiveAnnouncedOriginAS still asserts exact wire AS_PATH [65000, 65001, 65000] on live forward with as-override matching the validator's queried originAS (65000), plus 2-octet AS_PATH + AS4_PATH 4-octet origin reconstruction (4200000100); negative TestRFC8893EgressValidationDoesNotUseStaleReceivedOriginAS still proves rejection when only stale received origin 65002 is authorized, verifies the validator queried 65000 and never 65002, and verifies withdrawal-only UPDATEs pass unblocked.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8893EgressValidationDoesNotUseStaleReceivedOriginAS`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L872) | unit/verify | revert, verified |
| positive | [`TestRFC8893EgressValidationUsesEffectiveAnnouncedOriginAS`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L786) | unit/verify | revert, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude (spec-rfc-profile-declared-membership phase 1) |
| Signed off | 2026-10-26 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc8893.txt |
| Source fingerprint | 8ceba4ba1710413c |
| Record | standards/rfc/extraction/rfc8893.json |
| Mapped sentences | 4 |
| Declined as scope | 0 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | Title page, abstract, status, copyright and contents | 0 | skipped (front-matter) | Title page, abstract, status, copyright and contents |
| `1` | not stated | 2 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `3` | not stated | 2 | reviewed | not stated |
| `4` | not stated | 0 | reviewed | not stated |
| `5` | not stated | 0 | reviewed | not stated |
| `6` | No IANA actions | 0 | skipped (iana) | No IANA actions |
| `7` | References | 0 | skipped (references) | References |
| `7.1` | Normative references | 0 | skipped (references) | Normative references |
| `7.2` | Informative references | 0 | skipped (references) | Informative references |

### Excluded sentences

The review of RFC 8893 excluded no sentences: every sentence identified as an obligation is linked to a requirement.

## Superseded

No document obsoletes RFC 8893, so its obligations are stated where they were written.
