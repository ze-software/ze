# DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02 - BGP Flow-Spec Extended Community for Traffic Redirect to IP Next Hop

BGP FlowSpec redirect/mirror to IP next-hop (0x0800). Every requirement listed for DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 2 | of 3 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 3 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 3 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 3 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 6 | 6 of 6 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 1 | of 3 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Audit verdicts | 3 | of 3 mandatory requirements reviewed | 1 weak, wrong or unimplemented, 0 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 3 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 3 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 3 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 3 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 3 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 3 | of 7 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 3 mandatory requirements: they add up to 3. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | BGP FlowSpec redirect/mirror to IP next-hop (0x0800) |
| Automatic checks | Included |
| Requirements | 7 |
| Mandatory requirements (MUST level) | 3 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 1 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 6 |
| Tests linked to requirements | 6 |
| Recorded audit verdicts | 3 |
| Fault test records | 6 |
| Summary | `standards/rfc/short/draft-simpson-idr-flowspec-redirect-02.md` |
| Requirement table | `standards/rfc/requirements/draft-simpson-idr-flowspec-redirect-02.md` |
| RFC text | `standards/rfc/drafts/draft-simpson-idr-flowspec-redirect-02.txt` |

## Automatic checks

Included in automatic checks: Section 3 defines the 0x0800 Flow-spec redirect/mirror to IP next-hop extended community, its default EBGP next-hop-origin validation check, and the per-EBGP-session disable switch. Ze implements 0x0800 encoding and detection (`FlowSpecActionKeyword`, `FlowSpecRedirectsToNextHop` in `internal/core/bgp/attribute/flowspec_action.go`), opt-in MP_REACH_NLRI next-hop carriage (`session { flowspec-redirect-next-hop true; }`), the default EBGP origin-AS check (`flowSpecRedirectRefused` in `internal/component/bgp/plugins/rib/rib_flowspec_redirect.go`) with action stripping and next-hop zeroing on refusal, and the per-session disable switch (`parseFlowSpecRedirectConfig`, `flowspec-redirect-check` in `internal/component/bgp/plugins/rib/yang/ze-rib.yang`). Dataplane packet redirection and mirroring (3-1) is not implemented in `flowspec-firewall` and is recorded as a `{gap}`.

## Published support status

**Area:** BGP FlowSpec redirect/mirror to IP next-hop (0x0800)

**Test verification:** 2 of 3 MUST proven

**Evidence:** functional 2

**Unmet:** DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-1


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 2 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 1 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **3** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (2):** [`DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-2`](#draft-simpson-idr-flowspec-redirect-02-3-2), [`DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-3`](#draft-simpson-idr-flowspec-redirect-02-3-3)

**Annotated (including scoped evidence) (1):** [`DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-1`](#draft-simpson-idr-flowspec-redirect-02-3-1)

## Figures

- **MUST bar**: Ze verified 2, Not built 1
- **Overview bar**: Ze MUST verified 2, Not assessed 4, Not built 1

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 3 |
| MUST rows kept (the MUST bar) | 3 |
| Ze verified | 2 |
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
| SHOULD / MAY rows | 4 |
| SHOULD verified | 0 |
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

Source: [data/rfc/draft-simpson-idr-flowspec-redirect-02.json](../../../../../data/rfc/draft-simpson-idr-flowspec-redirect-02.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-1` | More specifically: if an IPv4 [or IPv6] packet with destination address D that is normally forwarded to a next-hop A matches a filter entry of the type described above it MUST instead be redirected (C=0) or mirrored (C=1) to next-hop B, where B is found by FIB lookup of the IPv4 [or IPv6] address contained in the MP_REACH_NLRI next-hop field (i.e. a longest-prefix-match lookup). (§3) | MUST | 3 - Redirect to IP Extended Community | **positive:** no positive test. **negative:** no negative test. **{gap}:** Ze installs no dataplane packet redirection or mirroring rule for the 0x0800 redirect-to-IP extended community; internal/plugins/flowspec-firewall/translate.go::parseExtendedCommunities lowers only rate-limit, traffic-action, mark, and discard into firewall actions and does not translate 0x0800 into FIB-resolved redirect or mirror forwarding |
| `DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-2` | BGP speakers that support the redirect-to-IP extended community MUST also, by default, enforce the following check when receiving a flow-spec route from an EBGP peer: . If the flow-spec route has an IP next-hop X and includes a redirect-to-IP extended community, then the BGP speaker SHOULD discard the redirect-to-ip extended community (and not propagate it further with the flow-spec route) if the last AS in the AS_PATH or AS4_PATH attribute of the longest prefix match for X does not match the AS of the EBGP peer. (§3) | MUST | 3 - Redirect to IP Extended Community | **positive:** `unit/verify` [`TestDraftSimpsonFlowSpecRedirectEBGPCheckAllowsPeerOrigin`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/draft_simpson_idr_flowspec_redirect_02_test.go#L42). **negative:** `unit/verify` [`TestDraftSimpsonFlowSpecRedirectEBGPCheckRefusesOtherOrigin`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/draft_simpson_idr_flowspec_redirect_02_test.go#L126). **negative:** `functional/verify` [`flowspec-redirect-check-refused.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/flowspec-redirect-check-refused.ci#L1) |
| `DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-3` | It MUST be possible to disable this additional validation check on a per-EBGP session basis. (§3) | MUST | 3 - Redirect to IP Extended Community | **positive:** `unit/verify` [`TestDraftSimpsonFlowSpecRedirectPerSessionDisable`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/draft_simpson_idr_flowspec_redirect_02_test.go#L213). **negative:** `unit/verify` [`TestDraftSimpsonFlowSpecRedirectPerSessionDisableRejectsInvalidAndIsolatesPeers`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/draft_simpson_idr_flowspec_redirect_02_test.go#L272). **positive:** `functional/verify` [`flowspec-redirect-check-disabled.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/flowspec-redirect-check-disabled.ci#L1) |
| `DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-4` | When a flow-spec route with this community is advertised to an EBGP peer the next-hop address in the MP_REACH_NLRI SHOULD be reset to an address of the advertising router by default, per normal BGP procedures. (§3) | SHOULD | 3 - Redirect to IP Extended Community | **positive:** no positive test. **negative:** no negative test |
| `DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-5` | The validation check described in [RFC 5575] and revised in [VALIDATE] SHOULD be applied by default to received flow-spec routes with the redirect-to-IP extended community, as it is to all types of flow-spec routes. (§3) | SHOULD | 3 - Redirect to IP Extended Community | **positive:** no positive test. **negative:** no negative test |
| `DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-6` | This means that a flow-spec route with a destination prefix subcomponent SHOULD NOT be accepted from an EBGP peer unless that peer also advertised the best path for the matching unicast route. (§3) | SHOULD NOT | 3 - Redirect to IP Extended Community | **positive:** no positive test. **negative:** no negative test |
| `DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-7` | Alternatively, the advertising router MAY be configured to keep the next-hop unchanged, if it is known that the destination AS has a valid route to the next-hop address. (§3) | MAY | 3 - Redirect to IP Extended Community | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-1`](#draft-simpson-idr-flowspec-redirect-02-3-1) More specifically: if an IPv4 [or IPv6] packet with destination address D that is normally forwarded to a next-hop A matches a filter entry of the type described above it MUST instead be redirected (C=0) or mirrored (C=1) to next-hop B, where B is found by FIB lookup of the IPv4 [or IPv6] address contained in the MP_REACH_NLRI next-hop field (i.e. a longest-prefix-match lookup). (§3) | {gap}, no test | Ze installs no dataplane packet redirection or mirroring rule for the 0x0800 redirect-to-IP extended community; internal/plugins/flowspec-firewall/translate.go::parseExtendedCommunities lowers only rate-limit, traffic-action, mark, and discard into firewall actions and does not translate 0x0800 into FIB-resolved redirect or mirror forwarding |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-1`](#draft-simpson-idr-flowspec-redirect-02-3-1)

More specifically: if an IPv4 [or IPv6] packet with destination address D that is normally forwarded to a next-hop A matches a filter entry of the type described above it MUST instead be redirected (C=0) or mirrored (C=1) to next-hop B, where B is found by FIB lookup of the IPv4 [or IPv6] address contained in the MP_REACH_NLRI next-hop field (i.e. a longest-prefix-match lookup). (§3)

Audit verdict: unimplemented (no code path enforces the requirement), fresh. Independent audit against draft-simpson-idr-flowspec-redirect-02 Section 3 ('if an IPv4 [or IPv6] packet with destination address D that is normally forwarded to a next-hop A matches a filter entry of the type described above it MUST instead be redirected (C=0) or mirrored (C=1) to next-hop B, where B is found by FIB lookup of the IPv4 [or IPv6] address contained in the MP_REACH_NLRI next-hop field'). Verified against internal/plugins/flowspec-firewall/translate.go::parseExtendedCommunities and internal/component/bgp/plugins/rib/rib_flowspec_validation.go::emitFlowSpecChanges: FlowSpecChange does not carry the MP_REACH_NLRI next hop, and parseExtendedCommunities translates only rate-limit, traffic-action, mark, and discard into firewall actions without lowering 0x0800 into FIB-resolved dataplane redirect or mirror forwarding. The {gap} annotation accurately discloses the missing dataplane behavior and names the real producing boundary. Source-level judgment only.

No test carries DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-1, so there is no linked test.

### [`DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-2`](#draft-simpson-idr-flowspec-redirect-02-3-2)

BGP speakers that support the redirect-to-IP extended community MUST also, by default, enforce the following check when receiving a flow-spec route from an EBGP peer: . If the flow-spec route has an IP next-hop X and includes a redirect-to-IP extended community, then the BGP speaker SHOULD discard the redirect-to-ip extended community (and not propagate it further with the flow-spec route) if the last AS in the AS_PATH or AS4_PATH attribute of the longest prefix match for X does not match the AS of the EBGP peer. (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent audit against draft-simpson-idr-flowspec-redirect-02 Section 3 ('BGP speakers that support the redirect-to-IP extended community MUST also, by default, enforce the following check when receiving a flow-spec route from an EBGP peer: If the flow-spec route has an IP next-hop X and includes a redirect-to-IP extended community, then the BGP speaker SHOULD discard the redirect-to-ip extended community (and not propagate it further with the flow-spec route) if the last AS in the AS_PATH or AS4_PATH attribute of the longest prefix match for X does not match the AS of the EBGP peer.'). Verified producers (rib_flowspec_redirect.go::flowSpecRedirectRefused, stripFlowSpecRedirect, flowSpecRedirectChecked, rib_flowspec_validation.go::reconcileFlowSpecs, reactor/forward_validation.go::flowSpecRuleBatch, reactor/forward_next_hop.go::discardRedirectAction) and all three tagged tests. Positive TestDraftSimpsonFlowSpecRedirectEBGPCheckAllowsPeerOrigin asserts empty config defaults to enabled (base=true, flowSpecRedirectChecked=true) and flowSpecRedirectRefused returns false when the longest matching unicast prefix for X originates in the peer AS (/24 peer match and /32 peer match beating /24 other AS). Negative TestDraftSimpsonFlowSpecRedirectEBGPCheckRefusesOtherOrigin asserts flowSpecRedirectRefused returns true for other-AS /24, other-AS /32 beating peer /24, missing covering route, and lastAS==0 (AS_SET/empty path), and asserts stripFlowSpecRedirect removes both C=0 and C=1 0x0800 communities while preserving sibling rate-limit. Negative test/plugin/flowspec-redirect-check-refused.ci exercises the live daemon EBGP default path with an RFC 8955/9117-valid FlowSpec rule (isolating the redirect check from base FlowSpec validation) whose next hop 192.0.2.77 resolves to 192.0.2.0/24 originated by AS 65009 != peer AS 65002, asserting exact wire propagation without 0x0800 and with MP_REACH next-hop length 0 plus an explicit reject pattern for 0x0800. Q1-Q4 satisfied; polarity pairs intact. Source-level judgment only.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDraftSimpsonFlowSpecRedirectEBGPCheckRefusesOtherOrigin`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/draft_simpson_idr_flowspec_redirect_02_test.go#L126) | unit/verify | revert, verified |
| negative | [`flowspec-redirect-check-refused.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/flowspec-redirect-check-refused.ci#L1) | functional/verify | revert, verified |
| positive | [`TestDraftSimpsonFlowSpecRedirectEBGPCheckAllowsPeerOrigin`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/draft_simpson_idr_flowspec_redirect_02_test.go#L42) | unit/verify | revert, verified |

### [`DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-3`](#draft-simpson-idr-flowspec-redirect-02-3-3)

It MUST be possible to disable this additional validation check on a per-EBGP session basis. (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent audit against draft-simpson-idr-flowspec-redirect-02 Section 3 ('It MUST be possible to disable this additional validation check on a per-EBGP session basis.'). Verified producers (rib/yang/ze-rib.yang flowspec-redirect-check-fields, rib_flowspec_redirect.go::parseFlowSpecRedirectConfig, flowSpecRedirectLevel, flowSpecRedirectChecked, config_tx.go, rib_flowspec_validation.go::reconcileFlowSpecs) and all three tagged tests. Positive TestDraftSimpsonFlowSpecRedirectPerSessionDisable proves setting flowspec-redirect-check enabled false on one peer overrides a group-level enabled true while leaving a sibling EBGP peer in the same group checked. Negative TestDraftSimpsonFlowSpecRedirectPerSessionDisableRejectsInvalidAndIsolatesPeers proves flowSpecRedirectLevel rejects non-boolean values ('maybe', 42, 'yes') with an error rather than silently disabling validation and proves disabling one peer leaves another EBGP session enabled. Positive test/plugin/flowspec-redirect-check-disabled.ci runs the identical live EBGP exchange as flowspec-redirect-check-refused.ci with flowspec-redirect-check { enabled false } on the source peer (and flowspec-redirect-next-hop true on the receiver) and asserts exact wire hex on the receiver carrying MP_REACH next hop 192.0.2.77 (04 C000024D) and EXT_COMMUNITY 0x0800 (C01008 0800000000000000), proving the per-session disable switch reaches the RIB check in the running daemon. Q1-Q4 satisfied; polarity pairs intact. Source-level judgment only.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDraftSimpsonFlowSpecRedirectPerSessionDisableRejectsInvalidAndIsolatesPeers`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/draft_simpson_idr_flowspec_redirect_02_test.go#L272) | unit/verify | revert, verified |
| positive | [`TestDraftSimpsonFlowSpecRedirectPerSessionDisable`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/draft_simpson_idr_flowspec_redirect_02_test.go#L213) | unit/verify | revert, verified |
| positive | [`flowspec-redirect-check-disabled.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/flowspec-redirect-check-disabled.ci#L1) | functional/verify | revert, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | spec-bgp-one-off-defects-3-tests-and-interop Wave A agent |
| Signed off | 2026-12-06 |
| Register | rfc2119 |
| Source | standards/rfc/drafts/draft-simpson-idr-flowspec-redirect-02.txt |
| Source fingerprint | 700917a70b1b8adc |
| Record | standards/rfc/extraction/draft-simpson-idr-flowspec-redirect-02.json |
| Mapped sentences | 3 |
| Declined as scope | 0 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | skipped (front-matter) | Title block, Status of this Memo, Copyright Notice, Abstract, and Table of Contents. Contains no capitalized RFC 2119 obligations. |
| `1` | Introduction | 0 | reviewed | Introduction. Background on FlowSpec redirect-to-VRF and motivation for redirect-to-IP; imposes no obligations. |
| `2` | Terminology | 0 | reviewed | Terminology. Standard RFC 2119 keywords boilerplate; excluded by boilerplate filter and imposes no protocol obligations. |
| `3` | Redirect to IP Extended Community | 3 | reviewed | Redirect to IP Extended Community. All three capitalized MUST sites (3:1 dataplane redirect/mirror, 3:2 default EBGP next-hop-origin check, 3:3 per-EBGP-session disable switch) are mapped 1-to-1 to DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-1 through -3-3. |
| `4` | Security Considerations | 0 | reviewed | Security Considerations. Describes DDoS amplification risk across AS boundaries and references Section 3 validation; imposes no new MUST-level obligations. |
| `5` | IANA Considerations | 0 | skipped (iana) | IANA Considerations. Requests reference update for BGP Extended Communities Type 0x0800; binds IANA, not a BGP speaker. |
| `6` | not stated | 0 | skipped (references) | References (6.1 Normative References and 6.2 Informative References). |
| `7` | Acknowledgments and Authors' Addresses | 0 | skipped (acknowledgements) | Acknowledgments and Authors' Addresses. |

### Excluded sentences

The review of DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02 excluded no sentences: every sentence identified as an obligation is linked to a requirement.

## Superseded

No document obsoletes DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02, so its obligations are stated where they were written.
