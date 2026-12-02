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
| Tests shown to detect a fault | 11 | 11 of 11 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test, its stated claim, and the relevant code are checked against the saved record for changes; the deliberate fault is not run again. Having both positive and negative tests verifies a requirement only after both tests have been shown to detect a fault |
| Audit verdicts | 4 | of 4 mandatory requirements reviewed | 0 weak, wrong or unimplemented, 0 no longer current. Each is named below under its own requirement id |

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
| Audit verdicts | ok | RED on the first weak, wrong or unimplemented verdict, amber while a verdict is no longer current or a mandatory requirement is unreviewed, green when every one is judged sound and current |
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

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. Behavior provided by the operating system or a library is OS verified when a test checks it using the settings Ze installs and has also been shown to detect a deliberate fault; until then, it is an OS testing gap. Tests awaiting verification counts requirements a tagged test covers that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc8893.json](../../../data/rfc/rfc8893.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC8893-1-1` | A validating BGP speaker MUST apply Route Origin Validation policy semantics (see Section 2 of [RFC6811] and Section 4 of [RFC8481]) after applying any egress configuration and policy. (§1) | MUST | 1 | **positive:** `unit/verify` [`TestRFC8893EgressValidationAppliesAfterEgressConfigAndPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L150). **positive:** `unit/verify` [`TestRPKIPluginPublishesOriginValidatorSeam`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rpki/rfc8893_policy_seam_test.go#L16). **negative:** `unit/verify` [`TestRFC8893EgressValidationRejectsRouteInvalidAfterEgressConfigAndPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L310) |
| `RFC8893-1-2` | Any AS_PATH modifications resulting in effective origin AS change MUST be taken into account. (§1) | MUST | 1 | **positive:** `unit/verify` [`TestRFC8893ASPathModificationsChangingEffectiveOriginAS`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L423). **negative:** `unit/verify` [`TestRFC8893ASPathModificationToUnauthorizedOriginIsRejected`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L545) |
| `RFC8893-3-1` | BGP implementations supporting RPKI-based origin validation MUST provide the same policy configuration primitives for decisions based on the validation state available for use in ingress, redistribution, and egress policies. (§3) | MUST | 3 | **positive:** `unit/verify` [`TestRFC8893RedistributePolicyFiltersByRPKIValidationState`](https://github.com/ze-software/ze/blob/main/internal/plugins/redistribute/rfc8893_redistribute_validation_test.go#L24). **positive:** `unit/verify` [`TestRFC8893SamePolicyPrimitiveAcrossIngressRedistributionAndEgress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L619). **negative:** `unit/verify` [`TestRFC8893RedistributeInactiveValidatorRefusesValidMatch`](https://github.com/ze-software/ze/blob/main/internal/plugins/redistribute/rfc8893_redistribute_validation_test.go#L113). **negative:** `unit/verify` [`TestRFC8893ValidationStatePrimitiveRefusesInvalidConfigAndInactiveValidator`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L689) |
| `RFC8893-3-2` | When applied to egress policy, validation state MUST be determined using the effective origin AS of the route as it will (or would) be announced to the peer. (§3) | MUST | 3 | **positive:** `unit/verify` [`TestRFC8893EgressValidationUsesEffectiveAnnouncedOriginAS`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L754). **negative:** `unit/verify` [`TestRFC8893EgressValidationDoesNotUseStaleReceivedOriginAS`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L840) |
| `RFC8893-4-1` | It SHOULD be possible to specify a selective origin validation policy to be applied after any existing non-validating outbound policies. (§4) | SHOULD | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC8893-4-2` | An implementation SHOULD be able to list announcements that were not sent to a peer, e.g., because they were marked Invalid, as long as the router still has them in memory. (§4) | SHOULD | 4 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

RFC 8893 lists no missing behavior, and every mandatory requirement included in automatic checks has a linked test.

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior.

### [`RFC8893-1-1`](#rfc8893-1-1)

A validating BGP speaker MUST apply Route Origin Validation policy semantics (see Section 2 of [RFC6811] and Section 4 of [RFC8481]) after applying any egress configuration and policy. (§1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment after BGP export-chain next-hop unification (cabc8c511e / c2d7117d05). Verified RFC 8893 Section 1 ('A validating BGP speaker MUST apply Route Origin Validation policy semantics (see Section 2 of [RFC6811] and Section 4 of [RFC8481]) after applying any egress configuration and policy.'), all six cited producers, and all three tagged tests. In cabc8c511e, runPostEgressRPKIValidation and runEgressPolicyChainASN4 gained export-chain NextHopIntent/rawOverride propagation while preserving strict post-egress RPKI validation ordering after non-validating egress policy and final judges; captureOriginatedFacts retained ASOverride/SecondaryAS population alongside precomputeNextHop; live-forward tests in rfc8893_egress_validation_test.go replaced NextHopMode=NextHopUnchanged with BuiltinNextHopUnchanged in the export chain. Q1: verifies bgp-rpki validateOriginForPolicy RFC 6811/8481 semantics and fail-closed inactive behavior, export-chain ordering (remove-private-as before rpki-validation-state even when listed after), live forward with as-override, multi-prefix partial drop, runStaleChain(judgeAll=true), traceLibraryChain, SessionFacts/captureOriginatedFacts, and rejection of routes turned Invalid post-egress or with covered AS_SET. Q2: running RPKI validation before egress policy/config or losing post-policy rewrites fails accept/reject and wire assertions. Q3: BuiltinNextHopUnchanged preserves unchanged next hop without touching AS_PATH or RPKI ordering. Q4: covers live forward, export chain, stale readvertise, dry-run, originated facts, and validator seam. Re-read RFC 8893 Section 1 and the three tagged tests at current committed source. The cache seam verifies Valid, Invalid, NotFound, maxLength, AS 0, AS_SET and inactive behavior. The reactor test deliberately lists the validator before the AS-path editor, then requires the exact rewritten path, its converse denial, the valid subset of a multi-prefix update, and both verdicts on stale replay and policy dry-run. The live eBGP controls give opposite export verdicts when AS override flips the validity of the outgoing origin. The shared live function is now runEgressPolicyChainASN4ForPeer. Its Peer owner and the stale chain's owner feed diagnostics. The live and stale paths still defer RPKI until after the non-validating egress changes and final judges, and runPostEgressRPKIValidation reads the resulting body. Both peer facts retain ASOverride and SecondaryAS, and the dry-run traces the same ordering. Existing producer-disable discrimination proves those boundaries are reached. The contrary inputs and exact outputs in the tagged cases distinguish the required ordering.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8893EgressValidationRejectsRouteInvalidAfterEgressConfigAndPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L310) | unit/verify | revert, verified |
| positive | [`TestRPKIPluginPublishesOriginValidatorSeam`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rpki/rfc8893_policy_seam_test.go#L16) | unit/verify | revert, verified |
| positive | [`TestRFC8893EgressValidationAppliesAfterEgressConfigAndPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L150) | unit/verify | revert, verified |

### [`RFC8893-1-2`](#rfc8893-1-2)

Any AS_PATH modifications resulting in effective origin AS change MUST be taken into account. (§1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment after BGP export-chain next-hop unification (cabc8c511e / c2d7117d05). Verified RFC 8893 Section 1 ('Any AS_PATH modifications resulting in effective origin AS change MUST be taken into account.'), policyview/rpki_origin.go (EffectiveOriginAS), peer_forward_facts.go (buildForwardFacts), peer_settings.go (SessionFacts), and both tagged tests. PeerSettings removed NextHopMode/NextHopAddress, buildForwardFacts switched to export-chain next-hop precomputation while keeping ASOverride and SecondaryAS propagation intact, and live-forward subtests in rfc8893_egress_validation_test.go replaced NextHopMode=NextHopUnchanged with BuiltinNextHopUnchanged. Q1: positive covers all five effective-origin-changing mechanisms (remove-private-as strip to empty -> LocalAS, remove-private-as peer-as replacement -> PeerAS, live-forwarded as-override -> LocalAS, RFC 7705 SecondaryAS on empty AS_PATH, and external raw AS_PATH rewrite); negative verifies live-forwarded as-override and RFC 7705 SecondaryAS flipping to unauthorized origins reject while transit-only as-override preserves rightmost Valid origin. Q2: ignoring any of the five AS_PATH modifications or miscomputing origin AS fails exact accept/reject and socket-output assertions. Q3: VRPs authorize only the expected post-modification origin (or only the stale origin on negative) and BuiltinNextHopUnchanged does not alter AS_PATH. Q4: covers every egress AS_PATH modification mechanism in Ze.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8893ASPathModificationToUnauthorizedOriginIsRejected`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L545) | unit/verify | revert, verified |
| positive | [`TestRFC8893ASPathModificationsChangingEffectiveOriginAS`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L423) | unit/verify | revert, verified |

### [`RFC8893-3-1`](#rfc8893-3-1)

BGP implementations supporting RPKI-based origin validation MUST provide the same policy configuration primitives for decisions based on the validation state available for use in ingress, redistribution, and egress policies. (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment against RFC 8893 Section 3 ("BGP implementations supporting RPKI-based origin validation MUST provide the same policy configuration primitives for decisions based on the validation state available for use in ingress, redistribution, and egress policies."). Re-read rfc/full/rfc8893.txt and diffs since d103bf2cda in rfc8893_egress_validation_test.go (no cited producer in policychain, policy, rib/policy, or redistribute changed). Test changes were strictly passing &session by pointer and removing the constant FinalAccept argument from compileRFC8893ExportChain. All four tagged units still prove the identical rpki-validation-state primitive across bgp import, redistribute import, and bgp export plus invalid-config and inactive-validator rejection. Verdict unchanged: enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8893ValidationStatePrimitiveRefusesInvalidConfigAndInactiveValidator`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L689) | unit/verify | revert, verified |
| negative | [`TestRFC8893RedistributeInactiveValidatorRefusesValidMatch`](https://github.com/ze-software/ze/blob/main/internal/plugins/redistribute/rfc8893_redistribute_validation_test.go#L113) | unit/verify | revert, verified |
| positive | [`TestRFC8893SamePolicyPrimitiveAcrossIngressRedistributionAndEgress`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L619) | unit/verify | revert, verified |
| positive | [`TestRFC8893RedistributePolicyFiltersByRPKIValidationState`](https://github.com/ze-software/ze/blob/main/internal/plugins/redistribute/rfc8893_redistribute_validation_test.go#L24) | unit/verify | revert, verified |

### [`RFC8893-3-2`](#rfc8893-3-2)

When applied to egress policy, validation state MUST be determined using the effective origin AS of the route as it will (or would) be announced to the peer. (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment after BGP export-chain next-hop unification (cabc8c511e / c2d7117d05). Verified RFC 8893 Section 3 ('When applied to egress policy, validation state MUST be determined using the effective origin AS of the route as it will (or would) be announced to the peer.'), all four cited producers, and both tagged tests. Export-chain next-hop unification propagated NextHopIntent across runPostEgressRPKIValidation and runEgressPolicyChainASN4 and replaced NextHopMode=NextHopUnchanged with BuiltinNextHopUnchanged in the live-forward tests without altering effective-origin computation or assertions. Q1: positive asserts the exact wire AS_PATH ([65000, 65001, 65000]) on live forward with as-override AND that the validator query's originAS equals the exact rightmost wire AS (65000), plus 2-octet AS_PATH + AS4_PATH 4-octet origin reconstruction (4200000100); negative asserts live forward rejects when stale received origin 65002 is authorized but effective announced origin 65000 is not, verifies validator never queried stale 65002 and did query 65000, and verifies withdrawals pass unblocked. Q2: querying the received origin AS or failing 2-octet/AS4_PATH reconstruction fails exact wire-AS, query-log, and accept/reject assertions. Q3: distinct VRPs for stale vs effective origin and explicit validator query recording isolate effective-origin selection. Q4: covers live wire announced origin, 2-octet AS4_PATH reconstruction, stale-origin refusal, and withdrawal passthrough. Re-read RFC 8893 Section 3 and both tagged tests at current committed source. The live positive compares the actual AS_PATH [65000, 65001, 65000] with the origin AS queried for the exact advertised prefix. The two-octet body case requires the reconstructed four-octet origin 4200000100. The live negative authorizes only the stale received AS, then requires zero output after the socket fence and verifies each query used the effective outgoing AS. A withdrawal-only update still passes. The current production entry point is runEgressPolicyChainASN4ForPeer. Supplying the Peer owner supports diagnostics without changing the post-egress validation input. The final validator uses the rewritten body and the captured AS override settings. EffectiveOriginAS still uses the export-specific path, including AS4_PATH reconstruction. The existing producer-disable proofs establish that the tests reach the origin boundary. The exact wire, query and verdict assertions distinguish use of a stale origin.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8893EgressValidationDoesNotUseStaleReceivedOriginAS`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L840) | unit/verify | revert, verified |
| positive | [`TestRFC8893EgressValidationUsesEffectiveAnnouncedOriginAS`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc8893_egress_validation_test.go#L754) | unit/verify | revert, verified |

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
