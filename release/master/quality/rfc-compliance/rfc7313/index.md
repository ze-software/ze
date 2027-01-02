# RFC 7313 - Enhanced Route Refresh Capability for BGP-4

Enhanced Route Refresh. Every requirement listed for RFC 7313, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 8 | of 11 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 11 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 11 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Declared gap or no test | 0 | of 11 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Tests shown to detect a fault | 58 | 58 of 71 tests linked to requirements, 13 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Partial test coverage | 3 | of 11 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Audit verdicts | 10 | of 11 mandatory requirements reviewed | 3 weak, wrong or unimplemented, 0 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 11 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 11 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 11 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 11 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 11 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 11 | of 19 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 11 mandatory requirements: they add up to 11. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

A color names what the measure MEANS, not how well Ze scores on it. Green is a good outcome at any value, red is a bad one, and neither a population nor a scope count is an outcome, so both take no color. The number under the label is what says how far Ze has got. An outlined card with no colored edge, under Totals, is a total the other cards are counted against, not a measure.

| Card | Tone here | Why that color |
|---|---|---|
| Out of scope | neutral | no color: an obligation that never bound Ze is neither an achievement nor a failure, and counting it either way would be a claim |
| Tested both ways | ok | green at every value: a test pair is the outcome this gate exists to produce, and the count under the label is what says how far Ze has got |
| One polarity plus reason | ok | green at every value: where no counter-case exists, one polarity IS the complete answer, and a recorded reason is what the gate demands beside it |
| One polarity, unexcused | ok | green at zero, RED above it: one test direction is missing without a recorded reason |
| Partial test coverage | bad | green at zero, RED above it: testing one clause does not verify the whole requirement |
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
| Public row | Enhanced Route Refresh |
| Automatic checks | Included |
| Requirements | 19 |
| Mandatory requirements (MUST level) | 11 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 71 |
| Tests linked to requirements | 71 |
| Recorded audit verdicts | 10 |
| Fault test records | 58 |
| Summary | `standards/rfc/short/rfc7313.md` |
| Requirement table | `standards/rfc/requirements/rfc7313.md` |
| RFC text | `standards/rfc/full/rfc7313.txt` |

## Automatic checks

Included in automatic checks: Enhanced Route Refresh Capability for BGP-4: the eleven MUST-level requirements are implemented in internal/component/bgp for a session with route-refresh set to enable or require (code 70 is not advertised otherwise), with these open defects: bgp-adj-rib-in keeps a route an EoRR purged and replays it (4-4, 4-5), and a bgp-rib whose process was started again does not know every route sent before on a running session, so its EoRR can be missing or can leave without those routes (4-2). When a BoRR cannot be sent, no route and no EoRR of that refresh follows it (RIBManager.openRefresh in internal/component/bgp/plugins/rib/rib_refresh_offers.go). A refresh asked for before Ze's own EoR is kept and answered whole after it: 4-2 (EoRR follows the last re-advertised route), 4-3 (Message Subtype selects normal/BoRR/EoRR handling), 4-4 (received BoRR marks all routes of <AFI, SAFI> from that peer stale in bgp-rib, and in the BGP session's received route set behind routes-received, Session.applyReceivedRefreshMarker and prefixCounts.markStale in internal/component/bgp/reactor/session_prefix_set.go), 4-5 (received EoRR immediately purges remaining stale routes of <AFI, SAFI> from that peer and reconciles best-path/Loc-RIB, and drops the session's stale set, prefixCounts.purgeStale), both only from a peer that sent capability 70: Session.normalizeReceivedRouteRefresh decides the subtype once, in processValidatedMessage, before the set, the delivered event and the import observation read it, and TestRFC7313RxNonEnhancedPeerReservedOctetsMoveNoSet proves the two negatives, 4-6 (Graceful-Restart EoR gate blocks BoRR emission before EoR for <AFI, SAFI>), 4-7 (received BoRR from a Graceful-Restart peer is ignored and logged before EoR for <AFI, SAFI>), 4-1 (answer to a peer's normal route refresh request starts with BoRR, and a peer that did not send capability 70 gets the routes with no BoRR), 4-13 (locally initiated outbound refresh via clear bgp rib out, request bgp reset peer-group soft out and request bgp rib refresh-selected on IPv6 link-scope condition flips brackets Adj-RIB-Out re-advertisement with BoRR and EoRR), 5-1 (invalid-length BoRR/EoRR sends NOTIFICATION 7/1), and 5-3 (unknown Message Subtype ignored, session stays Established) carry positive+negative proofs, which for 4-4 and 4-5 cover the tested part their {partial} annotation names; 5-2 (the NOTIFICATION 7/1 carries the complete message, cut only at the largest message the peer accepts) carries positive+negative proofs too.

## Published support status

**Area:** Enhanced Route Refresh

**Test verification:** 8 of 11 MUST proven

**Evidence:** functional 2, unit 6

**Unmet:** RFC7313-4-2, RFC7313-4-4, RFC7313-4-5


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 8 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 3 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 3 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **11** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (8):** [`RFC7313-4-13`](#rfc7313-4-13), [`RFC7313-4-1`](#rfc7313-4-1), [`RFC7313-4-3`](#rfc7313-4-3), [`RFC7313-5-1`](#rfc7313-5-1), [`RFC7313-5-2`](#rfc7313-5-2), [`RFC7313-5-3`](#rfc7313-5-3), [`RFC7313-4-6`](#rfc7313-4-6), [`RFC7313-4-7`](#rfc7313-4-7)

**Annotated (including scoped evidence) (3):** [`RFC7313-4-2`](#rfc7313-4-2), [`RFC7313-4-4`](#rfc7313-4-4), [`RFC7313-4-5`](#rfc7313-4-5)

**Partial test coverage (subset of annotated; zero whole-requirement credit) (3):** [`RFC7313-4-2`](#rfc7313-4-2), [`RFC7313-4-4`](#rfc7313-4-4), [`RFC7313-4-5`](#rfc7313-4-5)

## Figures

- **MUST bar**: Ze verified 8, Not built 3
- **Overview bar**: Ze MUST verified 8, Not assessed 8, Not built 3

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 11 |
| MUST rows kept (the MUST bar) | 11 |
| Ze verified | 8 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 3 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 8 |
| SHOULD verified | 0 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 8 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc7313.json](../../../../../data/rfc/rfc7313.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC7313-4-13` | Before the speaker starts a route refresh that is either initiated locally (§4) | MUST | 4 - Operation | **positive:** `unit/verify` [`TestRFC7313LocallyInitiatedRouteRefreshSendsBoRRBeforeRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_borr_eorr_and_local_refresh_test.go#L265). **positive:** `unit/verify` [`TestRFC7313ReactorBracketsRefreshWithBoRRAndEoRRForRIBFromDisablePeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_rib_from_disable_test.go#L94). **positive:** `unit/verify` [`TestRFC7313RefreshBeforeEndOfRIBIsAnsweredAfterIt`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_before_end_of_rib_test.go#L135). **negative:** `unit/verify` [`TestRFC7313LocallyInitiatedRouteRefreshSendsBoRRBeforeRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_borr_eorr_and_local_refresh_test.go#L266). **negative:** `unit/verify` [`TestRFC7313ReactorBracketsRefreshWithBoRRAndEoRRForRIBFromDisablePeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_rib_from_disable_test.go#L95). **negative:** `unit/verify` [`TestRefreshFailsWhenMarkerDoesNotLeave`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_marker_refused_test.go#L32) |
| `RFC7313-4-1` | or in response to a "normal route refresh request" from the peer, the speaker MUST send a BoRR message. (§4) | MUST | 4 - Operation | **positive:** `unit/verify` [`TestRFC7313BoRRRoutesEoRRInOneSequence`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_sequence_test.go#L146). **positive:** `unit/verify` [`TestRFC7313ReactorBracketsRefreshWithBoRRAndEoRRForRIBFromDisablePeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_rib_from_disable_test.go#L92). **positive:** `unit/verify` [`TestRFC7313RefreshBeforeEndOfRIBIsAnsweredAfterIt`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_before_end_of_rib_test.go#L134). **positive:** `unit/verify` [`TestRFC7313RefreshBracketsReadvertisementWithBoRRAndEoRR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_test.go#L64). **positive:** `unit/verify` [`TestRouteRefreshSubtypes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/routerefresh_test.go#L139). **negative:** `unit/verify` [`TestRFC7313RequestFromPeerWithoutCapabilityGetsNoBoRR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_request_without_capability_test.go#L35). **negative:** `unit/verify` [`TestRefreshFailsWhenMarkerDoesNotLeave`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_marker_refused_test.go#L31). **positive:** `functional/verify` [`refresh-on-peer-rib-does-not-feed.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/refresh-on-peer-rib-does-not-feed.ci#L16) |
| `RFC7313-4-2` | After the speaker completes the re-advertisement of the entire Adj-RIB-Out to the peer, it MUST send an EoRR message. (§4) | MUST | 4 - Operation | **positive:** `unit/verify` [`TestExcludingOwnerResendRetriesOwedPrefix`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_rib_source_readvertise_test.go#L340). **positive:** `unit/verify` [`TestRFC2545SelectedRefreshOnFlip`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/reactor_readvertise_selected_test.go#L704). **positive:** `unit/verify` [`TestRFC7313BoRRRoutesEoRRInOneSequence`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_sequence_test.go#L149). **positive:** `unit/verify` [`TestRFC7313EoRRFollowsTheRoutesItCloses`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_refresh_order_test.go#L79). **positive:** `unit/verify` [`TestRFC7313ReactorBracketsRefreshWithBoRRAndEoRRForRIBFromDisablePeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_rib_from_disable_test.go#L93). **positive:** `unit/verify` [`TestRFC7313RefreshBracketsReadvertisementWithBoRRAndEoRR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_test.go#L66). **positive:** `unit/verify` [`TestRefreshEndWaitsForOwedPrefix`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_unsettled_test.go#L332). **positive:** `unit/verify` [`TestRefreshWithoutFilterAnswerSendsNoEoRR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_unsettled_test.go#L454). **positive:** `unit/verify` [`TestRouteRefreshSubtypes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/routerefresh_test.go#L142). **negative:** `unit/verify` [`TestExcludingOwnerResendGoesOnAfterFailure`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_rib_source_readvertise_test.go#L409). **negative:** `unit/verify` [`TestExcludingOwnerResendRetriesOwedPrefix`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_rib_source_readvertise_test.go#L341). **negative:** `unit/verify` [`TestRFC7313EoRRFollowsTheRoutesItCloses`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_refresh_order_test.go#L81). **negative:** `unit/verify` [`TestRefreshEndWaitsForOwedPrefix`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_unsettled_test.go#L333). **negative:** `unit/verify` [`TestRefreshWithoutFilterAnswerSendsNoEoRR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_unsettled_test.go#L455). **positive:** `functional/verify` [`refresh-on-peer-rib-does-not-feed.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/refresh-on-peer-rib-does-not-feed.ci#L17). **{partial}:** tested "it MUST send an EoRR message"; gap "After the speaker completes the re-advertisement of the entire Adj-RIB-Out to the peer"; the split is by case, not by clause: after its process is started again, bgp-rib joins the running sessions and does not learn which configured and direct routes Ze sent before, so internal/component/bgp/plugins/rib/rib_selected_refresh.go::selectedDispatch.refreshStep cannot tell whether the re-advertisement is complete. While bgp-rib has applied no sent event of the session as late as the UPDATE that the BoRR names, a refresh ends without an EoRR and none is owed, also toward a neighbor that was sent every route again. Once it has applied one, the EoRR leaves although those configured and direct routes were not sent again, and the neighbor removes them. plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-client-copies-out-of-step.md, G-7, owns it. **Partial test coverage:** Tests and fault test records cover only the part marked Tested; they do not verify the whole requirement. partial (the tests enforce only the declared tested scope; the whole requirement remains unmet), fresh. Independent re-judgement 2026-12-31 of the uncommitted working tree, by reading; no test was run. RFC 7313 Section 4. Tested "it MUST send an EoRR message"; Gap "After the speaker completes the re-advertisement of the entire Adj-RIB-Out to the peer"; producer internal/component/bgp/plugins/rib/rib_selected_refresh.go::selectedDispatch.refreshStep. The gap is still there. attachReplacedProcess tells a restarted bgp-rib nothing of the configured and direct routes sent before. While no late enough sent event is applied, endUnrecordedRefresh sends no EoRR and owes none on such a session; after one, refreshStep sends the EoRR without those routes. plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-client-copies-out-of-step.md owns it as G-7, and is a skeleton with no fix written. What changed is text: finishRefresh, resendExcludedFamily, endUnrecordedRefresh and handleRouteRefresh pass the network instance to the command that a log line or an error names. The conditions for the EoRR are the same, and refreshAnswerError wraps the error, so errors.Is still finds errRefreshUnanswered. The tagged tests are unchanged and prove Tested: one EoRR, last, on both bgp-rib rails, the selecting owner, the reactor and the wire, and none while a route is owed, unanswered or refused. Every tag has a mutant record. The late sent event has only untagged tests (rib_refresh_sent_order_test.go). |
| `RFC7313-4-3` | In processing a ROUTE-REFRESH message from a peer, the BGP speaker MUST examine the "message subtype" field of the message and take the appropriate actions. (§4) | MUST | 4 - Operation | **positive:** `unit/verify` [`TestHandleRouteRefreshBoRR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2533). **positive:** `unit/verify` [`TestHandleRouteRefreshEoRR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2566). **positive:** `unit/verify` [`TestRFC7313SubtypeZeroStartsTheRefresh`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_subtype_action_test.go#L62). **negative:** `unit/verify` [`TestHandleRouteRefreshUnknown`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2601). **negative:** `unit/verify` [`TestHandleRouteRefresh_UnknownSubtype`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_handlers_test.go#L503). **negative:** `unit/verify` [`TestRFC7313PeerMarkersStartNoRefresh`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_subtype_action_test.go#L70) |
| `RFC7313-4-4` | When a BGP speaker receives a BoRR message from a peer, it MUST mark all the routes with the given Address Family Identifier and Subsequent Address Family Identifier, <AFI, SAFI> [RFC2918], from that peer as stale. (§4) | MUST | 4 - Operation | **positive:** `unit/verify` [`TestRFC7313BoRRMarksStaleAndEoRRPurgesRemainingStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_borr_eorr_and_local_refresh_test.go#L63). **negative:** `unit/verify` [`TestRFC7313BoRRMarksStaleAndEoRRPurgesRemainingStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_borr_eorr_and_local_refresh_test.go#L64). **negative:** `unit/verify` [`TestRFC7313RxNonEnhancedPeerReservedOctetNotBoRR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_gr_eor_gate_test.go#L179). **negative:** `unit/verify` [`TestRFC7313RxNonEnhancedPeerReservedOctetsMoveNoSet`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_received_set_test.go#L380). **{partial}:** tested "it MUST mark"; gap "all the routes with the given Address Family Identifier and Subsequent Address Family Identifier"; the split is by store, not by clause: bgp-rib and the session's received route set mark the family stale, and the tests prove those two; bgp-adj-rib-in holds its own copy of the peer's routes and marks none of them, because internal/component/bgp/plugins/adj_rib_in/rib.go::AdjRIBInManager.dispatch and the structured event handler beside it treat a BoRR as an event that does not change Adj-RIB-In. **Partial test coverage:** Tests and fault test records cover only the part marked Tested; they do not verify the whole requirement. partial (the tests enforce only the declared tested scope; the whole requirement remains unmet), fresh. Partial audit against RFC 7313 Section 4: Tested "it MUST mark" (bgp-rib and the session's received route set mark the family stale); Gap "all the routes with the given Address Family Identifier and Subsequent Address Family Identifier" (bgp-adj-rib-in holds its own copy of the peer's routes and marks none of them because internal/component/bgp/plugins/adj_rib_in/rib.go::AdjRIBInManager.dispatch and adjRIBHost.handleStructuredEvents treat EventKindBoRR as no-op). Within the Tested scope, all four audit questions pass: (1) TestRFC7313BoRRMarksStaleAndEoRRPurgesRemainingStale asserts RFC §4 stale marking on both structured and JSON rails (and identical-attribute re-advertisement clearing stale) and TestRFC7313RxNonEnhancedPeerReservedOctetsMoveNoSet proves Session.ReadAndProcess -> normalizeReceivedRouteRefresh -> applyReceivedRefreshMarker moves the session's received route set to stale; (2) exact StaleLevel and stale-set cardinality assertions would fail on non-compliance, backed by mutant records against handleBoRRForPeer and normalizeReceivedRouteRefresh; (3) clean isolated routes and 4-octet frames avoid confounding rules; (4) covers stale marking and Cap-70 scoping for bgp-rib and the session set, with distinct positive (BoRR with Cap 70) and negative (wrong family, wrong peer, subtype 0, and non-Cap-70 reserved octet in TestRFC7313RxNonEnhancedPeerReservedOctetNotBoRR and TestRFC7313RxNonEnhancedPeerReservedOctetsMoveNoSet) polarities. |
| `RFC7313-4-5` | When a BGP speaker receives an EoRR message from a peer, it MUST immediately remove any routes from the peer that are still marked as stale for that <AFI, SAFI>. (§4) | MUST | 4 - Operation | **positive:** `unit/verify` [`TestRFC7313BoRRMarksStaleAndEoRRPurgesRemainingStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_borr_eorr_and_local_refresh_test.go#L65). **negative:** `unit/verify` [`TestRFC7313BoRRMarksStaleAndEoRRPurgesRemainingStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_borr_eorr_and_local_refresh_test.go#L66). **negative:** `unit/verify` [`TestRFC7313RxNonEnhancedPeerReservedOctetsMoveNoSet`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_received_set_test.go#L381). **{partial}:** tested "it MUST immediately remove"; gap "any routes from the peer that are still marked as stale for that <AFI, SAFI>"; the split is by store, not by clause: bgp-rib and the session's received route set remove the stale routes, and the tests prove those two; bgp-adj-rib-in keeps them, because internal/component/bgp/plugins/adj_rib_in/rib.go::AdjRIBInManager.dispatch and the structured event handler beside it ignore an EoRR, and AdjRIBInManager.walkReplayRoutesLocked then replays such a route to a bgp-rs or bgp-rr client that connects later. **Partial test coverage:** Tests and fault test records cover only the part marked Tested; they do not verify the whole requirement. partial (the tests enforce only the declared tested scope; the whole requirement remains unmet), fresh. Independent re-judgement 2027-01-02 after 5708888273, by reading; no test was run. Tested "it MUST immediately remove"; Gap "any routes from the peer that are still marked as stale for that <AFI, SAFI>"; the split is by store. The gap stands with the new store: Producer internal/component/bgp/plugins/adj_rib_in/rib.go::AdjRIBInManager.dispatch and adjRIBHost.handleStructuredEvents still name EoRR among the events that do not change Adj-RIB-In, and walkReplayRoutesLocked, which was walkReplayRoutes, replays such a route because nothing in its standing says that a BoRR left it stale. Tested holds: the tagged tests, handleEoRRForPeer, normalizeReceivedRouteRefresh and applyReceivedRefreshMarker are the ones judged before. TestRFC7313BoRRMarksStaleAndEoRRPurgesRemainingStale requires, for structured and JSON events, that the EoRR removes the two stale routes from bgp-rib at once, withdraws one from the Loc-RIB and moves the other to the backup, and keeps the re-sent route, the stale routes of another family and of another peer, and everything when no BoRR came first. TestRFC7313RxNonEnhancedPeerReservedOctetsMoveNoSet requires that the session's received set falls from 2 to 0 on an EoRR of a peer with capability 70, and stays at 2 without it. Judged again on 2027-01-02 after the row's reason was corrected to name walkReplayRoutesLocked: the corrected reason is what the code does, and the quoted requirement, Tested and Gap are the same. |
| `RFC7313-5-1` | If the length, excluding the fixed-size message header, of the received ROUTE-REFRESH message with Message Subtype 1 and 2 is not 4, then the BGP speaker MUST send a NOTIFICATION message with the Error Code of "ROUTE-REFRESH Message Error" and the subcode of "Invalid Message Length". (§5) | MUST | 5 - Error Handling | **positive:** `unit/verify` [`TestRouteRefreshBadLengthByMessageSubtype`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_error_scope_test.go#L208). **positive:** `unit/verify` [`TestRouteRefreshInvalidLengthNotDelivered`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2384). **negative:** `unit/verify` [`TestRouteRefreshBadLengthByMessageSubtype`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_error_scope_test.go#L215). **negative:** `unit/verify` [`TestRouteRefreshBadLengthWithoutCapability70`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_error_scope_test.go#L117). **negative:** `unit/verify` [`TestRouteRefreshUnknownSubtypeIsIgnoredWhateverItsLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_error_scope_test.go#L275). **negative:** `unit/verify` [`TestRouteRefreshValidLengthDelivered`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2462). **negative:** `unit/verify` [`TestRouteRefreshWellFormedWithoutCapability70DrawsNoNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_error_scope_test.go#L176) |
| `RFC7313-5-2` | The Data field of the NOTIFICATION message MUST contain the complete ROUTE-REFRESH message (§5) | MUST | 5 - Error Handling | **positive:** `unit/verify` [`TestRouteRefreshBadLengthByMessageSubtype`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_error_scope_test.go#L210). **positive:** `unit/verify` [`TestRouteRefreshInvalidLengthNotDelivered`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2387). **negative:** `unit/verify` [`TestRouteRefreshBadLengthByMessageSubtype`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_error_scope_test.go#L212) |
| `RFC7313-5-3` | When the BGP speaker receives a ROUTE-REFRESH message with a "Message Subtype" field other than 0, 1, or 2, it MUST ignore the received ROUTE-REFRESH message. (§5) | MUST | 5 - Error Handling | **positive:** `unit/verify` [`TestHandleRouteRefreshReserved`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2632). **positive:** `unit/verify` [`TestHandleRouteRefreshUnknown`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2599). **positive:** `unit/verify` [`TestRouteRefreshUnknownSubtypeIsIgnoredWhateverItsLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_error_scope_test.go#L273). **positive:** `unit/verify` [`TestRouteRefreshUnknownSubtypeNeverDelivered`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_reactor_b_test.go#L25). **negative:** `unit/verify` [`TestHandleRouteRefreshBoRR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2536). **negative:** `unit/verify` [`TestRouteRefreshUnknownSubtypeNeverDelivered`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_reactor_b_test.go#L26) |
| `RFC7313-4-6` | For a BGP speaker that supports the BGP Graceful Restart, it MUST NOT send a BoRR for an <AFI, SAFI> to a neighbor before it sends the EoR for the <AFI, SAFI> to the neighbor. (§4) | MUST NOT | 4 - Operation | **positive:** `unit/verify` [`TestRFC7313RIBFromDisableRefreshWaitsForEndOfRIB`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_rib_from_disable_before_eor_test.go#L80). **positive:** `unit/verify` [`TestRFC7313RefreshBeforeEndOfRIBIsAnsweredAfterIt`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_before_end_of_rib_test.go#L132). **positive:** `unit/verify` [`TestRFC7313RefreshBeforePeerUpIsAnsweredAfterEndOfRIB`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_before_peer_up_test.go#L54). **positive:** `unit/verify` [`TestRFC7313RefreshBeforePeerUpWithoutSelectingOwner`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_before_peer_up_test.go#L134). **positive:** `unit/verify` [`TestRFC7313TxBoRRBlockedBeforeEoRWhenGRSupported`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_gr_eor_gate_test.go#L41). **negative:** `unit/verify` [`TestRFC7313RIBFromDisableRefreshWaitsForEndOfRIB`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_rib_from_disable_before_eor_test.go#L81). **negative:** `unit/verify` [`TestRFC7313RefreshBeforeEndOfRIBIsAnsweredAfterIt`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_before_end_of_rib_test.go#L133). **negative:** `unit/verify` [`TestRFC7313TxBoRRBlockedBeforeEoRWhenGRSupported`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_gr_eor_gate_test.go#L42). **positive:** `functional/verify` [`gr-refresh-during-update-delay-forked.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/gr-refresh-during-update-delay-forked.ci#L11). **positive:** `functional/verify` [`gr-refresh-during-update-delay.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/gr-refresh-during-update-delay.ci#L12). **positive:** `functional/verify` [`refresh-before-end-of-rib.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/refresh-before-end-of-rib.ci#L14) |
| `RFC7313-4-7` | A BGP speaker that has received the Graceful Restart Capability from its neighbor MUST ignore any BoRRs for an <AFI, SAFI> from the neighbor before the speaker receives the EoR for the given <AFI, SAFI> from the neighbor. (§4) | MUST | 4 - Operation | **positive:** `unit/verify` [`TestRFC7313RxBoRRIgnoredBeforeEoRFromGRPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_gr_eor_gate_test.go#L258). **negative:** `unit/verify` [`TestRFC7313RxBoRRIgnoredBeforeEoRFromGRPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_gr_eor_gate_test.go#L259) |
| `RFC7313-4-8` | A BGP speaker that supports the message subtypes for the ROUTE- REFRESH message and the related procedures SHOULD advertise the "Enhanced Route Refresh Capability". (§4) | SHOULD | 4 - Operation | **positive:** no positive test. **negative:** no negative test |
| `RFC7313-5-4` | When the BGP speaker receives a ROUTE-REFRESH message with a "Message Subtype" field other than 0, 1, or 2, it MUST ignore the received ROUTE-REFRESH message. It SHOULD log an error for further analysis. (§5) | SHOULD | 5 - Error Handling | **positive:** no positive test. **negative:** no negative test |
| `RFC7313-4-9` | A BGP speaker that has received the Graceful Restart Capability from its neighbor MUST ignore any BoRRs for an <AFI, SAFI> from the neighbor before the speaker receives the EoR for the given <AFI, SAFI> from the neighbor. The BGP speaker SHOULD log an error of the condition for further analysis. (§4) | SHOULD | 4 - Operation | **positive:** no positive test. **negative:** no negative test |
| `RFC7313-4-10` | A BGP speaker MAY ignore any EoRR message received without a prior receipt of an associated BoRR message. (§4) | MAY | 4 - Operation | **positive:** no positive test. **negative:** no negative test |
| `RFC7313-4-11` | When a BGP speaker receives an EoRR message from a peer, it MUST immediately remove any routes from the peer that are still marked as stale for that <AFI, SAFI>. Such purged routes MAY be logged for future analysis. (§4) | MAY | 4 - Operation | **positive:** no positive test. **negative:** no negative test |
| `RFC7313-4-12` | An implementation MAY impose a locally configurable upper bound on how long it would retain any stale routes. (§4) | MAY | 4 - Operation | **positive:** no positive test. **negative:** no negative test |
| `RFC7313-4-14` | A BGP speaker MAY ignore any EoRR message received without a prior receipt of an associated BoRR message. Such messages MAY be logged for future analysis. (§4) | MAY | 4 - Operation | **positive:** no positive test. **negative:** no negative test |
| `RFC7313-4-15` | Once the upper bound is reached, the implementation MAY remove any routes from the peer that are still marked as stale for that <AFI, SAFI> without waiting for an EoRR message. (§4) | MAY | 4 - Operation | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC7313-4-2`](#rfc7313-4-2) After the speaker completes the re-advertisement of the entire Adj-RIB-Out to the peer, it MUST send an EoRR message. (§4) | {partial}, Partial test coverage | tested "it MUST send an EoRR message"; gap "After the speaker completes the re-advertisement of the entire Adj-RIB-Out to the peer"; the split is by case, not by clause: after its process is started again, bgp-rib joins the running sessions and does not learn which configured and direct routes Ze sent before, so internal/component/bgp/plugins/rib/rib_selected_refresh.go::selectedDispatch.refreshStep cannot tell whether the re-advertisement is complete. While bgp-rib has applied no sent event of the session as late as the UPDATE that the BoRR names, a refresh ends without an EoRR and none is owed, also toward a neighbor that was sent every route again. Once it has applied one, the EoRR leaves although those configured and direct routes were not sent again, and the neighbor removes them. plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-client-copies-out-of-step.md, G-7, owns it |
| [`RFC7313-4-4`](#rfc7313-4-4) When a BGP speaker receives a BoRR message from a peer, it MUST mark all the routes with the given Address Family Identifier and Subsequent Address Family Identifier, <AFI, SAFI> [RFC2918], from that peer as stale. (§4) | {partial}, Partial test coverage | tested "it MUST mark"; gap "all the routes with the given Address Family Identifier and Subsequent Address Family Identifier"; the split is by store, not by clause: bgp-rib and the session's received route set mark the family stale, and the tests prove those two; bgp-adj-rib-in holds its own copy of the peer's routes and marks none of them, because internal/component/bgp/plugins/adj_rib_in/rib.go::AdjRIBInManager.dispatch and the structured event handler beside it treat a BoRR as an event that does not change Adj-RIB-In |
| [`RFC7313-4-5`](#rfc7313-4-5) When a BGP speaker receives an EoRR message from a peer, it MUST immediately remove any routes from the peer that are still marked as stale for that <AFI, SAFI>. (§4) | {partial}, Partial test coverage | tested "it MUST immediately remove"; gap "any routes from the peer that are still marked as stale for that <AFI, SAFI>"; the split is by store, not by clause: bgp-rib and the session's received route set remove the stale routes, and the tests prove those two; bgp-adj-rib-in keeps them, because internal/component/bgp/plugins/adj_rib_in/rib.go::AdjRIBInManager.dispatch and the structured event handler beside it ignore an EoRR, and AdjRIBInManager.walkReplayRoutesLocked then replays such a route to a bgp-rs or bgp-rr client that connects later |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC7313-4-13`](#rfc7313-4-13)

Before the speaker starts a route refresh that is either initiated locally (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment against RFC 7313 Section 4 (locally initiated route refresh MUST send BoRR before re-advertising Adj-RIB-Out routes, scoped to peers that advertised capability 70). All four tagged units pass the four audit questions: TestRFC7313LocallyInitiatedRouteRefreshSendsBoRRBeforeRoutes proves clear bgp rib out emits [BoRR, routes, EoRR] once on both legacy SENT-backed (resendFamiliesBracketed) and ordinary (selectedDispatch.requestLocalRefresh) destinations with no duplicate legacy dispatch, and proves negatives (non-matching selector, empty ipv4/multicast family, down peer) emit nothing; TestRFC7313RefreshBeforeEndOfRIBIsAnsweredAfterIt proves postponed clear bgp rib out and peer-group soft reset start with BoRR once EoR is sent; TestRefreshFailsWhenMarkerDoesNotLeave proves a refused BoRR on clear bgp rib out or peer-group soft reset sends zero routes and zero EoRR and reports failure; TestRFC7313ReactorBracketsRefreshWithBoRRAndEoRRForRIBFromDisablePeer proves ResendRIBFromDisabledPeers emits [borr, route, eorr] to an Enhanced RR peer and [route] with no BoRR/EoRR to a peer without capability 70. Backed by 6 mutant discrimination records. Verdict remains enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7313LocallyInitiatedRouteRefreshSendsBoRRBeforeRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_borr_eorr_and_local_refresh_test.go#L266) | unit/verify | mutant, verified |
| negative | [`TestRefreshFailsWhenMarkerDoesNotLeave`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_marker_refused_test.go#L32) | unit/verify | mutant, verified |
| negative | [`TestRFC7313ReactorBracketsRefreshWithBoRRAndEoRRForRIBFromDisablePeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_rib_from_disable_test.go#L95) | unit/verify | mutant, verified |
| positive | [`TestRFC7313LocallyInitiatedRouteRefreshSendsBoRRBeforeRoutes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_borr_eorr_and_local_refresh_test.go#L265) | unit/verify | mutant, verified |
| positive | [`TestRFC7313RefreshBeforeEndOfRIBIsAnsweredAfterIt`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_before_end_of_rib_test.go#L135) | unit/verify | mutant, verified |
| positive | [`TestRFC7313ReactorBracketsRefreshWithBoRRAndEoRRForRIBFromDisablePeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_rib_from_disable_test.go#L94) | unit/verify | mutant, verified |

### [`RFC7313-4-1`](#rfc7313-4-1)

or in response to a "normal route refresh request" from the peer, the speaker MUST send a BoRR message. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2026-12-31 of the uncommitted working tree, by reading; no test was run. RFC 7313 Section 4: a BoRR before the answer to a normal route refresh request, for a peer that sent capability 70. In the cited code beginRefresh now gives logRefreshFailure the network instance, and handleRouteRefresh adds repair text to a logged error. openRefresh and sendEngineRefreshMarker still ask for the BoRR first, and no route follows a refused one. TestRFC7313BoRRRoutesEoRRInOneSequence requires the BoRR first on both event rails, the rib-from-disable test and refresh-on-peer-rib-does-not-feed.ci read the order on the wire, a refused BoRR lets no route and no EoRR leave, and a peer without capability 70 gets the route alone. Every tag has a mutant record. Limits: no tag of this row drives refreshStep of the selecting owner; TestRFC2545SelectedRefreshOnFlip, tagged for RFC7313-4-2, requires one BoRR there.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRefreshFailsWhenMarkerDoesNotLeave`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_marker_refused_test.go#L31) | unit/verify | mutant, verified |
| negative | [`TestRFC7313RequestFromPeerWithoutCapabilityGetsNoBoRR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_request_without_capability_test.go#L35) | unit/verify | mutant, verified |
| positive | [`TestRouteRefreshSubtypes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/routerefresh_test.go#L139) | unit/verify | mutant, verified |
| positive | [`TestRFC7313RefreshBeforeEndOfRIBIsAnsweredAfterIt`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_before_end_of_rib_test.go#L134) | unit/verify | mutant, verified |
| positive | [`TestRFC7313BoRRRoutesEoRRInOneSequence`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_sequence_test.go#L146) | unit/verify | mutant, verified |
| positive | [`TestRFC7313RefreshBracketsReadvertisementWithBoRRAndEoRR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_test.go#L64) | unit/verify | mutant, verified |
| positive | [`TestRFC7313ReactorBracketsRefreshWithBoRRAndEoRRForRIBFromDisablePeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_rib_from_disable_test.go#L92) | unit/verify | mutant, verified |
| positive | [`refresh-on-peer-rib-does-not-feed.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/refresh-on-peer-rib-does-not-feed.ci#L16) | functional/verify | mutant, verified |

### [`RFC7313-4-2`](#rfc7313-4-2)

After the speaker completes the re-advertisement of the entire Adj-RIB-Out to the peer, it MUST send an EoRR message. (§4)

Records cover only part of this requirement: tested "it MUST send an EoRR message"; gap "After the speaker completes the re-advertisement of the entire Adj-RIB-Out to the peer"; the split is by case, not by clause: after its process is started again, bgp-rib joins the running sessions and does not learn which configured and direct routes Ze sent before, so internal/component/bgp/plugins/rib/rib_selected_refresh.go::selectedDispatch.refreshStep cannot tell whether the re-advertisement is complete. While bgp-rib has applied no sent event of the session as late as the UPDATE that the BoRR names, a refresh ends without an EoRR and none is owed, also toward a neighbor that was sent every route again. Once it has applied one, the EoRR leaves although those configured and direct routes were not sent again, and the neighbor removes them. plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-client-copies-out-of-step.md, G-7, owns it; they do not verify the whole requirement.

Audit verdict: partial (the tests enforce only the declared tested scope; the whole requirement remains unmet), fresh. Independent re-judgement 2026-12-31 of the uncommitted working tree, by reading; no test was run. RFC 7313 Section 4. Tested "it MUST send an EoRR message"; Gap "After the speaker completes the re-advertisement of the entire Adj-RIB-Out to the peer"; producer internal/component/bgp/plugins/rib/rib_selected_refresh.go::selectedDispatch.refreshStep. The gap is still there. attachReplacedProcess tells a restarted bgp-rib nothing of the configured and direct routes sent before. While no late enough sent event is applied, endUnrecordedRefresh sends no EoRR and owes none on such a session; after one, refreshStep sends the EoRR without those routes. plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-client-copies-out-of-step.md owns it as G-7, and is a skeleton with no fix written. What changed is text: finishRefresh, resendExcludedFamily, endUnrecordedRefresh and handleRouteRefresh pass the network instance to the command that a log line or an error names. The conditions for the EoRR are the same, and refreshAnswerError wraps the error, so errors.Is still finds errRefreshUnanswered. The tagged tests are unchanged and prove Tested: one EoRR, last, on both bgp-rib rails, the selecting owner, the reactor and the wire, and none while a route is owed, unanswered or refused. Every tag has a mutant record. The late sent event has only untagged tests (rib_refresh_sent_order_test.go).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRefreshEndWaitsForOwedPrefix`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_unsettled_test.go#L333) | unit/verify | mutant, verified |
| negative | [`TestRefreshWithoutFilterAnswerSendsNoEoRR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_unsettled_test.go#L455) | unit/verify | mutant, verified |
| negative | [`TestExcludingOwnerResendGoesOnAfterFailure`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_rib_source_readvertise_test.go#L409) | unit/verify | mutant, verified |
| negative | [`TestExcludingOwnerResendRetriesOwedPrefix`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_rib_source_readvertise_test.go#L341) | unit/verify | mutant, verified |
| negative | [`TestRFC7313EoRRFollowsTheRoutesItCloses`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_refresh_order_test.go#L81) | unit/verify | mutant, verified |
| positive | [`TestRouteRefreshSubtypes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/routerefresh_test.go#L142) | unit/verify | mutant, verified |
| positive | [`TestRefreshEndWaitsForOwedPrefix`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_unsettled_test.go#L332) | unit/verify | mutant, verified |
| positive | [`TestRefreshWithoutFilterAnswerSendsNoEoRR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_unsettled_test.go#L454) | unit/verify | mutant, verified |
| positive | [`TestExcludingOwnerResendRetriesOwedPrefix`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_rib_source_readvertise_test.go#L340) | unit/verify | mutant, verified |
| positive | [`TestRFC7313BoRRRoutesEoRRInOneSequence`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_sequence_test.go#L149) | unit/verify | mutant, verified |
| positive | [`TestRFC7313RefreshBracketsReadvertisementWithBoRRAndEoRR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_test.go#L66) | unit/verify | mutant, verified |
| positive | [`TestRFC2545SelectedRefreshOnFlip`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/reactor_readvertise_selected_test.go#L704) | unit/verify | mutant, verified |
| positive | [`TestRFC7313ReactorBracketsRefreshWithBoRRAndEoRRForRIBFromDisablePeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_rib_from_disable_test.go#L93) | unit/verify | mutant, verified |
| positive | [`TestRFC7313EoRRFollowsTheRoutesItCloses`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_refresh_order_test.go#L79) | unit/verify | mutant, verified |
| positive | [`refresh-on-peer-rib-does-not-feed.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/refresh-on-peer-rib-does-not-feed.ci#L17) | functional/verify | mutant, verified |

### [`RFC7313-4-3`](#rfc7313-4-3)

In processing a ROUTE-REFRESH message from a peer, the BGP speaker MUST examine the "message subtype" field of the message and take the appropriate actions. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. The differentiated action is now asserted on the RIB, which takes it. TestRFC7313SubtypeZeroStartsTheRefresh: body 00 01 00 01 on handleRefreshStructured and event kind refresh on dispatch each yield exactly BoRR, the two IPv4 routes of the Adj-RIB-Out, EoRR (requireBracketedReadvertisement, IPv6 route excluded). TestRFC7313PeerMarkersStartNoRefresh: the same up peer and Adj-RIB-Out with subtype 1 or 2 (both rails) emits nothing. Judge break (overlay, rib_structured.go: subtype != 0 widened to subtype > 2) turned the new negative red and the positive green. Revert records on handleRefreshStructured both polarities. The HEAD reactor tags (NoError/Established for every subtype) remain supplementary and unrecorded. The BoRR/EoRR stale handling itself stays the {gap} rows 4-4/4-5. Independent companion-fixture rejudgment against RFC 7313 Sections 3.2, 4 and 5, every one of the six tagged entries and their assertion-producing helpers. The repaired handler fixture is Established with Enhanced Route Refresh negotiated before subtype 3, 100 and 255 inputs; the narrowed tag correctly asserts only the observed NoError behavior. It cannot by itself establish consumer-action suppression. The row's stronger subtype-action pair remains unchanged: a normal subtype 0 yields exactly the requested family's two routes bracketed by BoRR then EoRR, while peer markers 1 and 2 yield no fresh route-refresh sequence, on both DirectBridge and JSON event rails. The existing reactor marker/unknown units remain supplementary. The exact six-entry population, enforced verdict and existing separate stale-route handling gap qualifications remain unchanged; no new runtime or stale-route conformance is inferred from fixture maintenance.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7313PeerMarkersStartNoRefresh`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_subtype_action_test.go#L70) | unit/verify | mutant, verified |
| negative | [`TestHandleRouteRefresh_UnknownSubtype`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_handlers_test.go#L503) | unit/verify | mutant, verified |
| negative | [`TestHandleRouteRefreshUnknown`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2601) | unit/verify | not verified |
| positive | [`TestRFC7313SubtypeZeroStartsTheRefresh`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_subtype_action_test.go#L62) | unit/verify | mutant, verified |
| positive | [`TestHandleRouteRefreshBoRR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2533) | unit/verify | not verified |
| positive | [`TestHandleRouteRefreshEoRR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2566) | unit/verify | not verified |

### [`RFC7313-4-4`](#rfc7313-4-4)

When a BGP speaker receives a BoRR message from a peer, it MUST mark all the routes with the given Address Family Identifier and Subsequent Address Family Identifier, <AFI, SAFI> [RFC2918], from that peer as stale. (§4)

Records cover only part of this requirement: tested "it MUST mark"; gap "all the routes with the given Address Family Identifier and Subsequent Address Family Identifier"; the split is by store, not by clause: bgp-rib and the session's received route set mark the family stale, and the tests prove those two; bgp-adj-rib-in holds its own copy of the peer's routes and marks none of them, because internal/component/bgp/plugins/adj_rib_in/rib.go::AdjRIBInManager.dispatch and the structured event handler beside it treat a BoRR as an event that does not change Adj-RIB-In; they do not verify the whole requirement.

Audit verdict: partial (the tests enforce only the declared tested scope; the whole requirement remains unmet), fresh. Partial audit against RFC 7313 Section 4: Tested "it MUST mark" (bgp-rib and the session's received route set mark the family stale); Gap "all the routes with the given Address Family Identifier and Subsequent Address Family Identifier" (bgp-adj-rib-in holds its own copy of the peer's routes and marks none of them because internal/component/bgp/plugins/adj_rib_in/rib.go::AdjRIBInManager.dispatch and adjRIBHost.handleStructuredEvents treat EventKindBoRR as no-op). Within the Tested scope, all four audit questions pass: (1) TestRFC7313BoRRMarksStaleAndEoRRPurgesRemainingStale asserts RFC §4 stale marking on both structured and JSON rails (and identical-attribute re-advertisement clearing stale) and TestRFC7313RxNonEnhancedPeerReservedOctetsMoveNoSet proves Session.ReadAndProcess -> normalizeReceivedRouteRefresh -> applyReceivedRefreshMarker moves the session's received route set to stale; (2) exact StaleLevel and stale-set cardinality assertions would fail on non-compliance, backed by mutant records against handleBoRRForPeer and normalizeReceivedRouteRefresh; (3) clean isolated routes and 4-octet frames avoid confounding rules; (4) covers stale marking and Cap-70 scoping for bgp-rib and the session set, with distinct positive (BoRR with Cap 70) and negative (wrong family, wrong peer, subtype 0, and non-Cap-70 reserved octet in TestRFC7313RxNonEnhancedPeerReservedOctetNotBoRR and TestRFC7313RxNonEnhancedPeerReservedOctetsMoveNoSet) polarities.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7313BoRRMarksStaleAndEoRRPurgesRemainingStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_borr_eorr_and_local_refresh_test.go#L64) | unit/verify | mutant, verified |
| negative | [`TestRFC7313RxNonEnhancedPeerReservedOctetNotBoRR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_gr_eor_gate_test.go#L179) | unit/verify | mutant, verified |
| negative | [`TestRFC7313RxNonEnhancedPeerReservedOctetsMoveNoSet`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_received_set_test.go#L380) | unit/verify | mutant, verified |
| positive | [`TestRFC7313BoRRMarksStaleAndEoRRPurgesRemainingStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_borr_eorr_and_local_refresh_test.go#L63) | unit/verify | mutant, verified |

### [`RFC7313-4-5`](#rfc7313-4-5)

When a BGP speaker receives an EoRR message from a peer, it MUST immediately remove any routes from the peer that are still marked as stale for that <AFI, SAFI>. (§4)

Records cover only part of this requirement: tested "it MUST immediately remove"; gap "any routes from the peer that are still marked as stale for that <AFI, SAFI>"; the split is by store, not by clause: bgp-rib and the session's received route set remove the stale routes, and the tests prove those two; bgp-adj-rib-in keeps them, because internal/component/bgp/plugins/adj_rib_in/rib.go::AdjRIBInManager.dispatch and the structured event handler beside it ignore an EoRR, and AdjRIBInManager.walkReplayRoutesLocked then replays such a route to a bgp-rs or bgp-rr client that connects later; they do not verify the whole requirement.

Audit verdict: partial (the tests enforce only the declared tested scope; the whole requirement remains unmet), fresh. Independent re-judgement 2027-01-02 after 5708888273, by reading; no test was run. Tested "it MUST immediately remove"; Gap "any routes from the peer that are still marked as stale for that <AFI, SAFI>"; the split is by store. The gap stands with the new store: Producer internal/component/bgp/plugins/adj_rib_in/rib.go::AdjRIBInManager.dispatch and adjRIBHost.handleStructuredEvents still name EoRR among the events that do not change Adj-RIB-In, and walkReplayRoutesLocked, which was walkReplayRoutes, replays such a route because nothing in its standing says that a BoRR left it stale. Tested holds: the tagged tests, handleEoRRForPeer, normalizeReceivedRouteRefresh and applyReceivedRefreshMarker are the ones judged before. TestRFC7313BoRRMarksStaleAndEoRRPurgesRemainingStale requires, for structured and JSON events, that the EoRR removes the two stale routes from bgp-rib at once, withdraws one from the Loc-RIB and moves the other to the backup, and keeps the re-sent route, the stale routes of another family and of another peer, and everything when no BoRR came first. TestRFC7313RxNonEnhancedPeerReservedOctetsMoveNoSet requires that the session's received set falls from 2 to 0 on an EoRR of a peer with capability 70, and stays at 2 without it. Judged again on 2027-01-02 after the row's reason was corrected to name walkReplayRoutesLocked: the corrected reason is what the code does, and the quoted requirement, Tested and Gap are the same.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7313BoRRMarksStaleAndEoRRPurgesRemainingStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_borr_eorr_and_local_refresh_test.go#L66) | unit/verify | mutant, verified |
| negative | [`TestRFC7313RxNonEnhancedPeerReservedOctetsMoveNoSet`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_received_set_test.go#L381) | unit/verify | mutant, verified |
| positive | [`TestRFC7313BoRRMarksStaleAndEoRRPurgesRemainingStale`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_borr_eorr_and_local_refresh_test.go#L65) | unit/verify | mutant, verified |

### [`RFC7313-5-1`](#rfc7313-5-1)

If the length, excluding the fixed-size message header, of the received ROUTE-REFRESH message with Message Subtype 1 and 2 is not 4, then the BGP speaker MUST send a NOTIFICATION message with the Error Code of "ROUTE-REFRESH Message Error" and the subcode of "Invalid Message Length". (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent rejudgment 2027-01-02 by reading the tree, no test and no break run by the auditor. RFC 7313 Section 5: 'If the length, excluding the fixed-size message header, of the received ROUTE-REFRESH message with Message Subtype 1 and 2 is not 4, then the BGP speaker MUST send a NOTIFICATION message with the Error Code of "ROUTE-REFRESH Message Error" and the subcode of "Invalid Message Length".' The section applies only when the peer sent capability 70. TestRouteRefreshBadLengthWithoutCapability70 changed in comments alone: a tag for RFC4271-6.7-1 and a corrected pointer. Its RFC7313-5-1 tag is not new; the discrimination record for it is, and it breaks the right line, the capability test in validateRouteRefreshLength, so a body with subtype octet 1 would then draw code 7. One path carries the duty: both readers and the second inbound connection reach screenRouteRefresh, and validateRouteRefreshLength alone chooses the answer. The positives read the exact bytes on the connection for both subtypes, too short and too long, with no delivery. The negatives take away each condition: no capability 70, subtype 0, an unknown subtype, and a length of 4. Limit: the two positive tests have no discrimination record.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRouteRefreshBadLengthByMessageSubtype`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_error_scope_test.go#L215) | unit/verify | not verified |
| negative | [`TestRouteRefreshBadLengthWithoutCapability70`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_error_scope_test.go#L117) | unit/verify | mutant, verified |
| negative | [`TestRouteRefreshUnknownSubtypeIsIgnoredWhateverItsLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_error_scope_test.go#L275) | unit/verify | mutant, verified |
| negative | [`TestRouteRefreshWellFormedWithoutCapability70DrawsNoNotification`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_error_scope_test.go#L176) | unit/verify | not verified |
| negative | [`TestRouteRefreshValidLengthDelivered`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2462) | unit/verify | not verified |
| positive | [`TestRouteRefreshBadLengthByMessageSubtype`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_error_scope_test.go#L208) | unit/verify | not verified |
| positive | [`TestRouteRefreshInvalidLengthNotDelivered`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2384) | unit/verify | not verified |

### [`RFC7313-5-2`](#rfc7313-5-2)

The Data field of the NOTIFICATION message MUST contain the complete ROUTE-REFRESH message (§5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRouteRefreshBadLengthByMessageSubtype`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_error_scope_test.go#L212) | unit/verify | not verified |
| positive | [`TestRouteRefreshBadLengthByMessageSubtype`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_error_scope_test.go#L210) | unit/verify | mutant, verified |
| positive | [`TestRouteRefreshInvalidLengthNotDelivered`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2387) | unit/verify | not verified |

### [`RFC7313-5-3`](#rfc7313-5-3)

When the BGP speaker receives a ROUTE-REFRESH message with a "Message Subtype" field other than 0, 1, or 2, it MUST ignore the received ROUTE-REFRESH message. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: acting on a ROUTE-REFRESH whose subtype is not 0, 1 or 2. Defect fixed at the producer: screenRouteRefresh now calls routeRefreshSubtypeUnknown (peer sent capability 70), so the read path drops the message before onMessageReceived. TestRouteRefreshUnknownSubtypeNeverDelivered asserts 0 onMessageReceived and 0 onRefreshRecv, no NOTIFICATION and Established for 4-octet subtypes 3/5/42/255; negative: subtypes 0/1/2 through the same exchange are delivered once each. TestRouteRefreshUnknownSubtypeIsIgnoredWhateverItsLength extends this to wrong-length unknown subtypes (0 deliveries, no NOTIFICATION). The session_test.go units prove only no teardown.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRouteRefreshUnknownSubtypeNeverDelivered`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_reactor_b_test.go#L26) | unit/verify | mutant, verified |
| negative | [`TestHandleRouteRefreshBoRR`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2536) | unit/verify | not verified |
| positive | [`TestRouteRefreshUnknownSubtypeIsIgnoredWhateverItsLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_error_scope_test.go#L273) | unit/verify | mutant, verified |
| positive | [`TestRouteRefreshUnknownSubtypeNeverDelivered`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_reactor_b_test.go#L25) | unit/verify | mutant, verified |
| positive | [`TestHandleRouteRefreshReserved`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2632) | unit/verify | not verified |
| positive | [`TestHandleRouteRefreshUnknown`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2599) | unit/verify | not verified |

### [`RFC7313-4-6`](#rfc7313-4-6)

For a BGP speaker that supports the BGP Graceful Restart, it MUST NOT send a BoRR for an <AFI, SAFI> to a neighbor before it sends the EoR for the <AFI, SAFI> to the neighbor. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgement 2026-12-31 of the working tree, by reading; no test was run. RFC 7313 Section 4: a speaker that supports graceful restart sends no BoRR for a family before the End-of-RIB of that family. sendBoundMarker now also answers an UPDATE ID, and TestRFC7313TxBoRRBlockedBeforeEoRWhenGRSupported only drops that value; every assertion is as before. checkBoRRAllowedHeld still decides under the write lock ahead of each BoRR. The test proves the refusal on SendBoRR, SendRawMessage, SelectRefresh and sendBoundMarker, that an IPv6 End-of-RIB does not open IPv4, and that the BoRR leaves after the End-of-RIB or without graceful restart. The refresh that Ze now sends by itself when a late event comes passes the same check. The rib-from-disable test proves it for the answer of the reactor, and the .ci tests read the order on the wire. The bgp-rib unit tests answer from a stand-in for the refusal, so they prove the postponement alone. The two records of the changed test are stale.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7313RefreshBeforeEndOfRIBIsAnsweredAfterIt`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_before_end_of_rib_test.go#L133) | unit/verify | mutant, verified |
| negative | [`TestRFC7313TxBoRRBlockedBeforeEoRWhenGRSupported`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_gr_eor_gate_test.go#L42) | unit/verify | mutant, verified |
| negative | [`TestRFC7313RIBFromDisableRefreshWaitsForEndOfRIB`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_rib_from_disable_before_eor_test.go#L81) | unit/verify | mutant, verified |
| positive | [`TestRFC7313RefreshBeforeEndOfRIBIsAnsweredAfterIt`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_before_end_of_rib_test.go#L132) | unit/verify | mutant, verified |
| positive | [`TestRFC7313RefreshBeforePeerUpIsAnsweredAfterEndOfRIB`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_before_peer_up_test.go#L54) | unit/verify | mutant, verified |
| positive | [`TestRFC7313RefreshBeforePeerUpWithoutSelectingOwner`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc7313_refresh_before_peer_up_test.go#L134) | unit/verify | mutant, verified |
| positive | [`TestRFC7313TxBoRRBlockedBeforeEoRWhenGRSupported`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_gr_eor_gate_test.go#L41) | unit/verify | mutant, verified |
| positive | [`TestRFC7313RIBFromDisableRefreshWaitsForEndOfRIB`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_rib_from_disable_before_eor_test.go#L80) | unit/verify | mutant, verified |
| positive | [`gr-refresh-during-update-delay-forked.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/gr-refresh-during-update-delay-forked.ci#L11) | functional/verify | mutant, verified |
| positive | [`gr-refresh-during-update-delay.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/gr-refresh-during-update-delay.ci#L12) | functional/verify | mutant, verified |
| positive | [`refresh-before-end-of-rib.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/refresh-before-end-of-rib.ci#L14) | functional/verify | revert, verified |

### [`RFC7313-4-7`](#rfc7313-4-7)

A BGP speaker that has received the Graceful Restart Capability from its neighbor MUST ignore any BoRRs for an <AFI, SAFI> from the neighbor before the speaker receives the EoR for the given <AFI, SAFI> from the neighbor. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. RFC 7313 Section 4 requires a speaker that received the Graceful Restart Capability from its neighbor to ignore any BoRR for an <AFI, SAFI> before receiving the EoR for that <AFI, SAFI>. Session.processValidatedMessage (internal/component/bgp/reactor/session_read.go:618-643, also reached by session_coalesce.go) records per-family received EoR in Session.recordReceivedEOR and gates BoRR via Session.routeRefreshBoRRBeforeEOR (selected_refresh_eor.go:48-95) on PeerAdvertised(CodeGracefulRestart) and PeerAdvertised(CodeEnhancedRouteRefresh) before plugin delivery, logging codeDoctorBGPBoRRBeforeEOR. TestRFC7313RxBoRRIgnoredBeforeEoRFromGRPeer (rfc7313_gr_eor_gate_test.go) feeds real wire frames through Session.ReadAndProcess: positive proves IPv4 BoRR is ignored before IPv4 EoR even after IPv6 EoR (per-<AFI, SAFI> scoping), sends no NOTIFICATION, and keeps the session Established (without requiring local GR); negative proves IPv4 BoRR is delivered once IPv4 EoR arrives and is delivered immediately before EoR from a non-GR peer.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7313RxBoRRIgnoredBeforeEoRFromGRPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_gr_eor_gate_test.go#L259) | unit/verify | mutant, verified |
| positive | [`TestRFC7313RxBoRRIgnoredBeforeEoRFromGRPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc7313_gr_eor_gate_test.go#L258) | unit/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | ze-work agent, spec-rfcgate-6 phase 5, rfc7313 |
| Signed off | 2026-08-31 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc7313.txt |
| Source fingerprint | 963962f4ec722372 |
| Record | standards/rfc/extraction/rfc7313.json |
| Mapped sentences | 10 |
| Declined as scope | 0 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | skipped (front-matter) | Title block, Status of This Memo, Copyright Notice, Abstract and Table of Contents. The Abstract restates section 1 and states no obligation. |
| `1` | Introduction | 0 | reviewed | Introduction. Indicative prose: why consistency validation is needed, what the document enhances, and that it updates RFC 2918 by redefining the ROUTE-REFRESH Reserved field. No sentence directs a speaker. |
| `2` | Requirements Language | 0 | reviewed | Requirements Language. The RFC 2119 key-words paragraph, which also states that the key words bind only when they appear in all upper case. It tells a reader how to read the other sections and binds no speaker, which is why the derivation excludes it from the site inventory. |
| `3` | Protocol Extensions | 0 | reviewed | Protocol Extensions. One sentence naming what sections 3.1 and 3.2 define: the Enhanced Route Refresh Capability and the ROUTE-REFRESH message subtypes. No directive. |
| `3.1` | Enhanced Route Refresh Capability | 0 | reviewed | Enhanced Route Refresh Capability. Value assignment: Capability Code 70, Capability Length zero, and what advertising it conveys. Stated indicatively, so under this document's own section 2 it carries no RFC 2119 level. The obligation to advertise it is the SHOULD in section 4 (RFC7313-4-8); the wire values are carried by the Wire Formats and Constants tables of standards/rfc/short/rfc7313.md. |
| `3.2` | Subtypes for ROUTE-REFRESH Message | 0 | reviewed | Subtypes for ROUTE-REFRESH Message. Value assignment for subtypes 0, 1, 2 and 255, with the remaining values reserved for future use. A registry table, not a directive: the obligation to USE and to check each value is in sections 4 and 5. |
| `4` | Operation | 7 | reviewed | Operation. The document's main normative section: seven capitalised MUST-level sites, all mapped below to RFC7313-4-1 through RFC7313-4-7. Its remaining directives are the SHOULD to advertise the capability, the SHOULD to log an ignored early BoRR, and five MAYs (log purged routes, ignore an unsolicited EoRR, log it, bound stale-route retention, remove stale routes when the bound is reached); those are captured as the unsourced ids below. Two sentences the site scan cannot see are scoping, not obligations: "The following procedures are applicable only if a BGP speaker has received the 'Enhanced Route Refresh Capability' from a peer" conditions RFC7313-4-1 through RFC7313-4-7 rather than adding a requirement, and the "entire Adj-RIB-Out" paragraph defines a term used by RFC7313-4-2. Both are indicative, so section 2 gives them no normative meaning. |
| `5` | Error Handling | 3 | reviewed | Error Handling. Assigns NOTIFICATION Error Code 7 ("ROUTE-REFRESH Message Error") and subcode 1 ("Invalid Message Length") as value definitions, then states three capitalised MUSTs, mapped below to RFC7313-5-1 through RFC7313-5-3. Its one SHOULD (log an error on an unknown subtype) is the unsourced id below. As in section 4, the applicability sentence conditions the three MUSTs on having received the capability from the peer and is indicative. |
| `6` | IANA Considerations | 0 | skipped (iana) | IANA Considerations. Records Capability Code 70, the new "BGP Route Refresh Subcodes" registry, the rename of "BGP Error Codes", error code 7 and the "BGP ROUTE-REFRESH Message Error subcodes" registry. Binds IANA, not a speaker. |
| `7` | Security Considerations | 0 | reviewed | Security Considerations. States that RFC 4272 does not cover Route-Refresh and that this document does not significantly change the underlying security issues. No countermeasure is directed at a speaker. |
| `8` | Acknowledgements | 0 | skipped (acknowledgements) | Acknowledgements. |
| `9` | not stated | 0 | skipped (references) | Normative References: RFC 2119, RFC 2918, RFC 4271, RFC 4272, RFC 4724, RFC 5291, RFC 5492. |

### Excluded sentences

The review of RFC 7313 excluded no sentences: every sentence identified as an obligation is linked to a requirement.

## Superseded

No document obsoletes RFC 7313, so its obligations are stated where they were written.
