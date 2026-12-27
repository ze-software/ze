# RFC 2918 - Route Refresh Capability for BGP-4

Route Refresh. Every requirement listed for RFC 2918, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 5 | of 6 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 6 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 6 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Declared gap or no test | 0 | of 6 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Tests shown to detect a fault | 20 | 20 of 31 tests linked to requirements, 11 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Partial test coverage | 1 | of 6 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Audit verdicts | 7 | of 6 mandatory requirements reviewed | 1 weak, wrong or unimplemented, 5 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 6 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 6 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 6 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 6 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 6 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 6 | of 11 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 6 mandatory requirements: they add up to 6. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | Route Refresh |
| Automatic checks | Included |
| Requirements | 11 |
| Mandatory requirements (MUST level) | 6 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 31 |
| Tests linked to requirements | 31 |
| Recorded audit verdicts | 7 |
| Fault test records | 20 |
| Summary | `standards/rfc/short/rfc2918.md` |
| Requirement table | `standards/rfc/requirements/rfc2918.md` |
| RFC text | `standards/rfc/full/rfc2918.txt` |

## Automatic checks

Included in automatic checks: BGP Route Refresh: six MUST-level requirements, each bound to positive and negative tests. Five are met, and 4-3 is met except in two cases, described below. 2-1 (capability code 2, length 0) in internal/core/bgp/capability and internal/component/bgp/reactor; 3-1 (message type 5) in internal/component/bgp/message; 3-2 (4-octet AFI, Reserved, SAFI body, length checked on receive) in internal/component/bgp/message and internal/component/bgp/reactor; 4-1 (send only to a peer that advertised the capability) in internal/component/bgp/reactor, through sendRouteRefresh and SoftClearPeer; 4-2 (ignore a refresh for a family this speaker did not advertise) in internal/component/bgp/reactor; 4-3 (re-advertise the Adj-RIB-Out under the outbound policy) in internal/component/bgp/plugins/rib, internal/component/bgp/reactor and test/plugin/refresh-config-static.ci. The cases 4-3 leaves open: a replay refuses, and logs, a route whose export input was not recorded or cannot be read back, or which was forwarded from a received route that its sent record does not name (ribOutEntry.stampReplayInput), so the route is left out and the rest is sent, except on a peer bgp-rib serves as selecting owner, where RIBManager.replayConfiguredSent stops at that configured route and retries, and the later configured routes and the EoRR are not sent; and on a session with Graceful Restart and Enhanced Route Refresh, a request from a peer with rib from disable that arrives before Ze has sent its own End-of-RIB for the family is never answered (Reactor.ResendDirectAndConfiguredForPeer). A request from such a peer when Ze did not advertise capability 2 is also ignored, and that is not a gap: Section 4 lets a peer send the request only after it received the capability. The recorded audit verdict of 4-3 is weak: its tagged tests do not cover an attribute-modifying export policy or the withdrawal of a denied held route.

## Published support status

**Area:** Route Refresh

**Test verification:** 5 of 6 MUST proven

**Evidence:** unit 5

**Unmet:** RFC2918-4-3


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 5 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 1 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 1 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **6** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (5):** [`RFC2918-2-1`](#rfc2918-2-1), [`RFC2918-3-1`](#rfc2918-3-1), [`RFC2918-3-2`](#rfc2918-3-2), [`RFC2918-4-1`](#rfc2918-4-1), [`RFC2918-4-2`](#rfc2918-4-2)

**Annotated (including scoped evidence) (1):** [`RFC2918-4-3`](#rfc2918-4-3)

**Partial test coverage (subset of annotated; zero whole-requirement credit) (1):** [`RFC2918-4-3`](#rfc2918-4-3)

## Figures

- **MUST bar**: Ze verified 5, Not built 1
- **Overview bar**: Ze MUST verified 5, SHOULD verified 1, Tests awaiting verification 1, Not assessed 3, Not built 1

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 6 |
| MUST rows kept (the MUST bar) | 6 |
| Ze verified | 5 |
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
| SHOULD / MAY rows | 5 |
| SHOULD verified | 1 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 1 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 3 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc2918.json](../../../../../data/rfc/rfc2918.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC2918-2-1` | This capability is advertised using the Capability code 2 and Capability length 0. (§2) | MUST | 2 - Route Refresh Capability | **positive:** `unit/verify` [`TestCapabilityWriteTo`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L705). **positive:** `unit/verify` [`TestRFC2918RouteRefreshCapabilityOctetsInSentOpen`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/reactor_b_open_caps_test.go#L90). **negative:** `unit/verify` [`TestOpenRejectsMalformedKnownCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_handlers_test.go#L196) |
| `RFC2918-3-1` | The ROUTE-REFRESH message is a new BGP message type defined as follows: Type: 5 - ROUTE-REFRESH (§3) | MUST | 3 - Route-REFRESH Message | **positive:** `unit/verify` [`TestRouteRefreshType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/routerefresh_test.go#L16). **negative:** `unit/verify` [`TestParseHeaderAllTypes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L39) |
| `RFC2918-3-2` | Message Format: One <AFI, SAFI> encoded as 0 7 15 23 31 +-------+-------+-------+-------+ \| AFI \| Res. \| SAFI \| +-------+-------+-------+-------+ (§3) | MUST | 3 - Route-REFRESH Message | **positive:** `unit/verify` [`TestRouteRefreshPack`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/routerefresh_test.go#L31). **negative:** `unit/verify` [`TestHandleRouteRefresh_InvalidLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_handlers_test.go#L473). **negative:** `unit/verify` [`TestRouteRefreshUnpackShort`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/routerefresh_test.go#L75) |
| `RFC2918-4-1` | A BGP speaker may send a ROUTE-REFRESH message to its peer only if it has received the Route Refresh Capability from its peer. (§4) | MUST | 4 - Operation | **positive:** `unit/verify` [`TestRFC2918SendRouteRefreshToCapablePeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_reactor_route_refresh_test.go#L94). **positive:** `unit/verify` [`TestRFC2918SoftClearPeerSendsRefreshToCapablePeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_reactor_route_refresh_test.go#L158). **negative:** `unit/verify` [`TestRFC2918SendRouteRefreshSkipsPeerWithoutCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_reactor_route_refresh_test.go#L115). **negative:** `unit/verify` [`TestRFC2918SoftClearPeerSkipsPeerWithoutCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_reactor_route_refresh_test.go#L173) |
| `RFC2918-4-2` | If a BGP speaker receives from its peer a ROUTE-REFRESH message with the <AFI, SAFI> that the speaker didn't advertise to the peer at the session establishment time via capability advertisement, the speaker shall ignore such a message. (S4) | MUST | 4 - Operation | **positive:** `unit/verify` [`TestHandleRouteRefresh_NonNegotiatedFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_handlers_test.go#L560). **positive:** `unit/verify` [`TestRFC2918RouteRefreshForAnUnadvertisedFamilyIsIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_unadvertised_family_test.go#L40). **negative:** `unit/verify` [`TestRFC2918RouteRefreshForAnUnadvertisedFamilyIsIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_unadvertised_family_test.go#L41). **negative:** `unit/verify` [`TestRouteRefreshValidLengthDelivered`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2453) |
| `RFC2918-4-3` | Otherwise, the BGP speaker shall re- advertise to that peer the Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its outbound route filtering policy. (S4) | MUST | 4 - Operation | **positive:** `unit/verify` [`TestHandleRefresh_InternalState`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rib_test.go#L1039). **positive:** `unit/verify` [`TestRFC2918ConfigStaticRetainedForRefresh`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc2918_config_static_test.go#L19). **positive:** `unit/verify` [`TestRFC2918ReactorReAdvertisesAdjRIBOutOnRefreshForRIBFromDisablePeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_rib_from_disable_test.go#L36). **positive:** `unit/verify` [`TestRFC2918RefreshIsAnsweredOnWhatZeAdvertised`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_refresh_scope_test.go#L78). **positive:** `unit/verify` [`TestRFC2918RefreshRunsCurrentExportPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_replay_feedback_test.go#L69). **positive:** `unit/verify` [`TestRefreshSentFeedbackRetainsReplayOrigin`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_replay_feedback_test.go#L32). **negative:** `unit/verify` [`TestHandleRefresh_PeerNotUp`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rib_test.go#L1132). **negative:** `unit/verify` [`TestRFC2918RefreshDoesNotSendToDownPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc2918_config_static_test.go#L92). **negative:** `unit/verify` [`TestRFC2918RefreshRunsCurrentExportPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_replay_feedback_test.go#L70). **positive:** `functional/verify` [`refresh-config-static.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/refresh-config-static.ci#L10). **{partial}:** tested "re- advertise to that peer the Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its outbound route filtering policy."; gap "Otherwise"; the split is by case, not by clause: one request that Section 4 does not let ze ignore gets no answer. When ze advertises Graceful Restart, Enhanced Route Refresh is negotiated and the peer has rib from disable, a request that arrives before ze has sent its own End-of-RIB for the family is refused its BoRR, so internal/component/bgp/reactor/reactor_rib_refresh.go::Reactor.ResendDirectAndConfiguredForPeer returns before it sends any route, and nothing answers the request later. A replay can also leave out a route. ribOutEntry.stampReplayInput (internal/component/bgp/plugins/rib/rib_replay_input.go) refuses, and logs, a route whose export input was not recorded (sent as a raw UPDATE, or an input the engine or bgp-rib could not parse or store), whose recorded input cannot be read back, or which was forwarded from a received route that its sent record does not name. On a peer bgp-rib does not serve as selecting owner, the route is skipped and the rest is sent. On a peer it serves, RIBManager.replayConfiguredSent (internal/component/bgp/plugins/rib/rib_selected_refresh_configured.go) stops at that configured route and retries, so the later configured routes and the EoRR are not sent. A second unanswered request is not a gap: Session.handleRouteRefresh ignores a request from a peer with rib from disable when ze did not advertise the Route Refresh Capability. Section 4 does not let that peer ask: "A BGP speaker may send a ROUTE-REFRESH message to its peer only if it has received the Route Refresh Capability from its peer." Section 2 says what the peer was not told: "By advertising the Route Refresh Capability to a peer, a BGP speaker conveys to the peer that the speaker is capable of receiving and properly handling the ROUTE-REFRESH message (as defined in Section 3) from the peer.". **Partial test coverage:** Tests and fault test records cover only the part marked Tested; they do not verify the whole requirement. weak (the tests pass over code that does not enforce the requirement), stale-requirement. Independent re-judgment against RFC 2918 Section 4 (standards/rfc/full/rfc2918.txt: 'Otherwise, the BGP speaker shall re- advertise to that peer the Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its outbound route filtering policy.') after commit 2389f7a306 changed Session.handleRouteRefresh's gate from 'negotiated.EnhancedRouteRefresh && rr.Subtype != Normal' to 'rr.Subtype != Normal', relying on processValidatedMessage handing it the body normalizeReceivedRouteRefresh made (third octet 0 for a peer that did not send capability 70). handleRouteRefresh has one production caller (session_read.go processValidatedMessage), and config_capabilities.go advertises EnhancedRouteRefresh together with RouteRefresh, so on every reachable configuration the rib-from-disable answer fires for exactly the requests it fired for before: a normal request from any peer, never a BoRR/EoRR from a capability-70 peer. All ten tagged entries are byte-identical. The prior weaknesses all still stand: no tagged test feeds a RIB-retained export input through an attribute-modifying export policy (such as AS_PATH prepend) across a refresh, none asserts explicit withdrawal of a held Adj-RIB-Out route that the current outbound policy now denies, none covers the direct non-selected local-origin configured-refresh path on bgp-rib, and TestRFC2918ReactorReAdvertisesAdjRIBOutOnRefreshForRIBFromDisablePeer uses a zero-rule policy.FinalAccept policy while its negative exercises an unnegotiated family (RFC2918-4-2), not outbound policy. Verdict remains weak. |
| `RFC2918-4-4` | A BGP speaker that is willing to receive the ROUTE-REFRESH message from its peer should advertise the Route Refresh Capability to the peer using BGP Capabilities advertisement [BGP-CAP]. (§4) | SHOULD | 4 - Operation | **positive:** no positive test. **negative:** no negative test |
| `RFC2918-4-5` | The <AFI, SAFI> carried in such a message should be one of the <AFI, SAFI> that the peer has advertised to the speaker at the session establishment time via capability advertisement. (§4) | SHOULD | 4 - Operation | **positive:** `unit/verify` [`TestRFC2918RefreshNamesOnlyAFamilyThePeerAdvertised`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_refresh_scope_test.go#L116). **negative:** `unit/verify` [`TestRFC2918RefreshNamesOnlyAFamilyThePeerAdvertised`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_refresh_scope_test.go#L117) |
| `RFC2918-3-3` | Res. - Reserved (8 bit) field. Should be set to 0 by the sender (§3) | SHOULD | 3 - Route-REFRESH Message | **positive:** no positive test. **negative:** no negative test |
| `RFC2918-4-6` | A BGP speaker may send a ROUTE-REFRESH message to its peer (§4) | MAY | 4 - Operation | **positive:** no positive test. **negative:** no negative test |
| `RFC2918-3-4` | Should be set to 0 by the sender and ignored by the receiver. (§3) | SHOULD | 3 - Route-REFRESH Message | **positive:** `unit/verify` [`TestRFC2918ReservedOctetIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_reserved_field_test.go#L113). **positive:** `unit/verify` [`TestRFC2918SentRequestReservedOctetIsZero`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_reactor_b_test.go#L24). **negative:** `unit/verify` [`TestRFC2918ReservedOctetDoesNotExemptTheMessage`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_reserved_field_test.go#L185) |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC2918-4-3`](#rfc2918-4-3) Otherwise, the BGP speaker shall re- advertise to that peer the Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its outbound route filtering policy. (S4) | {partial}, Partial test coverage | tested "re- advertise to that peer the Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its outbound route filtering policy."; gap "Otherwise"; the split is by case, not by clause: one request that Section 4 does not let ze ignore gets no answer. When ze advertises Graceful Restart, Enhanced Route Refresh is negotiated and the peer has rib from disable, a request that arrives before ze has sent its own End-of-RIB for the family is refused its BoRR, so internal/component/bgp/reactor/reactor_rib_refresh.go::Reactor.ResendDirectAndConfiguredForPeer returns before it sends any route, and nothing answers the request later. A replay can also leave out a route. ribOutEntry.stampReplayInput (internal/component/bgp/plugins/rib/rib_replay_input.go) refuses, and logs, a route whose export input was not recorded (sent as a raw UPDATE, or an input the engine or bgp-rib could not parse or store), whose recorded input cannot be read back, or which was forwarded from a received route that its sent record does not name. On a peer bgp-rib does not serve as selecting owner, the route is skipped and the rest is sent. On a peer it serves, RIBManager.replayConfiguredSent (internal/component/bgp/plugins/rib/rib_selected_refresh_configured.go) stops at that configured route and retries, so the later configured routes and the EoRR are not sent. A second unanswered request is not a gap: Session.handleRouteRefresh ignores a request from a peer with rib from disable when ze did not advertise the Route Refresh Capability. Section 4 does not let that peer ask: "A BGP speaker may send a ROUTE-REFRESH message to its peer only if it has received the Route Refresh Capability from its peer." Section 2 says what the peer was not told: "By advertising the Route Refresh Capability to a peer, a BGP speaker conveys to the peer that the speaker is capable of receiving and properly handling the ROUTE-REFRESH message (as defined in Section 3) from the peer." |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC2918-2-1`](#rfc2918-2-1)

This capability is advertised using the Capability code 2 and Capability length 0. (§2)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/core/bgp/capability/capability_test.go::TestCapabilityWriteTo moved. Forbidden: advertising Route Refresh with a code other than 2 or a length other than 0. TestRFC2918RouteRefreshCapabilityOctetsInSentOpen walks the octets sendOpen writes and asserts exactly one TLV with code 2 and an empty value, and none when not configured; red on another code, a payload, or a duplicate. Negative TestOpenRejectsMalformedKnownCapability: a received code 2 with length 1 (a violation of this definition by the peer) is refused with OPEN Message Error before negotiation. TestCapabilityWriteTo remains a self-consistency check only.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOpenRejectsMalformedKnownCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_handlers_test.go#L196) | unit/verify | not verified |
| positive | [`TestRFC2918RouteRefreshCapabilityOctetsInSentOpen`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/reactor_b_open_caps_test.go#L90) | unit/verify | revert, verified |
| positive | [`TestCapabilityWriteTo`](https://github.com/ze-software/ze/blob/main/internal/core/bgp/capability/capability_test.go#L705) | unit/verify | not verified |

### [`RFC2918-3-1`](#rfc2918-3-1)

The ROUTE-REFRESH message is a new BGP message type defined as follows: Type: 5 - ROUTE-REFRESH (§3)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/component/bgp/message/header_test.go::TestParseHeaderAllTypes moved. Forbidden: a ROUTE-REFRESH carrying a type other than 5. TestRouteRefreshType asserts r.Type() == msgtype.MessageType(5), red if the send-side type changes. TestParseHeaderAllTypes asserts header type byte 5 decodes to TypeROUTEREFRESH and bytes 1..4 decode to the other types, red if the receive mapping moves.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestParseHeaderAllTypes`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/header_test.go#L39) | unit/verify | revert, verified |
| positive | [`TestRouteRefreshType`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/routerefresh_test.go#L16) | unit/verify | revert, verified |

### [`RFC2918-3-2`](#rfc2918-3-2)

Message Format: One <AFI, SAFI> encoded as 0 7 15 23 31 +-------+-------+-------+-------+ | AFI | Res. | SAFI | +-------+-------+-------+-------+ (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: a body other than one <AFI, SAFI> in 32 bits (AFI 16, Res 8, SAFI 8). TestRouteRefreshPack asserts Len(data) == HeaderLen+4 and each of the four body bytes, red on a wrong size or layout. TestHandleRouteRefresh_InvalidLength asserts ErrInvalidMessage for 3-, 5- and 0-byte bodies, and TestRouteRefreshUnpackShort asserts ErrShortRead for 3 bytes, red if a body of another length is accepted. Independent companion-fixture rejudgment against RFC 2918 Section 3's exact AFI(16), Reserved(8), SAFI(8) format, all three tagged units and current handler producer. The repaired handler fixture now establishes the session and confirms Enhanced Route Refresh negotiation before presenting the same independent 3-, 5- and zero-byte bodies. Each still must return ErrInvalidMessage with the exact invalid-length diagnostic; its assertions and malformed input isolation are unchanged. The independent pack carrier still asserts exactly four body bytes in the required layout, and the short decoder carrier still rejects three bytes. The state precondition avoids an earlier FSM rejection masking the length rule. All existing entries and the enforced verdict remain.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRouteRefreshUnpackShort`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/routerefresh_test.go#L75) | unit/verify | not verified |
| negative | [`TestHandleRouteRefresh_InvalidLength`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_handlers_test.go#L473) | unit/verify | mutant, verified |
| positive | [`TestRouteRefreshPack`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/message/routerefresh_test.go#L31) | unit/verify | not verified |

### [`RFC2918-4-1`](#rfc2918-4-1)

A BGP speaker may send a ROUTE-REFRESH message to its peer only if it has received the Route Refresh Capability from its peer. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: sending ROUTE-REFRESH to a peer that did not advertise the capability. TestRFC2918SendRouteRefreshSkipsPeerWithoutCapability (both subtests) and TestRFC2918SoftClearPeerSkipsPeerWithoutCapability assert require.Empty(conn.written()) and RefreshSent == 0, red if either send entry skips the gate. The positives assert the message reaches the wire for a capable peer.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2918SendRouteRefreshSkipsPeerWithoutCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_reactor_route_refresh_test.go#L115) | unit/verify | not verified |
| negative | [`TestRFC2918SoftClearPeerSkipsPeerWithoutCapability`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_reactor_route_refresh_test.go#L173) | unit/verify | revert, verified |
| positive | [`TestRFC2918SendRouteRefreshToCapablePeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_reactor_route_refresh_test.go#L94) | unit/verify | not verified |
| positive | [`TestRFC2918SoftClearPeerSendsRefreshToCapablePeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_reactor_route_refresh_test.go#L158) | unit/verify | revert, verified |

### [`RFC2918-4-2`](#rfc2918-4-2)

If a BGP speaker receives from its peer a ROUTE-REFRESH message with the <AFI, SAFI> that the speaker didn't advertise to the peer at the session establishment time via capability advertisement, the speaker shall ignore such a message. (S4)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/reactor/session_handlers.go::Session.handleRouteRefresh moved. Independent re-judgment against RFC 2918 Section 4 (standards/rfc/full/rfc2918.txt: 'If a BGP speaker receives from its peer a ROUTE-REFRESH message with the <AFI, SAFI> that the speaker didn't advertise to the peer at the session establishment time via capability advertisement, the speaker shall ignore such a message.') after commit 2389f7a306 changed Session.handleRouteRefresh's subtype gate to 'rr.Subtype != RouteRefreshNormal' with no capability test, and processValidatedMessage (session_read.go) began calling normalizeReceivedRouteRefresh and applyReceivedRefreshMarker. Re-read Session.handleRouteRefresh, Session.screenRouteRefresh, Session.routeRefreshFamilyUnadvertised and processValidatedMessage: screenRouteRefresh still runs first on the read path and returns ignore for an unnegotiated family before normalization, the received-set marker, delivery to onMessageReceived and handleRouteRefresh; handleRouteRefresh screens again before its rib-from-disable answer. All four tagged entries are byte-identical: TestRFC2918RouteRefreshForAnUnadvertisedFamilyIsIgnored drives ReadAndProcess over net.Pipe on an IPv4-only session and asserts zero deliveries, no reply bytes before a 200 ms deadline and Established for IPv6/unicast (positive), and exactly one byte-identical delivery for advertised IPv4/unicast (negative); TestHandleRouteRefresh_NonNegotiatedFamily is a supplementary no-error check; TestRouteRefreshValidLengthDelivered corroborates the advertised-family delivery. The gate change sits downstream of the family screen, so the proof is unchanged. Verdict remains enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2918RouteRefreshForAnUnadvertisedFamilyIsIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_unadvertised_family_test.go#L41) | unit/verify | revert, verified |
| negative | [`TestRouteRefreshValidLengthDelivered`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_test.go#L2453) | unit/verify | not verified |
| positive | [`TestRFC2918RouteRefreshForAnUnadvertisedFamilyIsIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_unadvertised_family_test.go#L40) | unit/verify | revert, verified |
| positive | [`TestHandleRouteRefresh_NonNegotiatedFamily`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/session_handlers_test.go#L560) | unit/verify | mutant, verified |

### [`RFC2918-4-3`](#rfc2918-4-3)

Otherwise, the BGP speaker shall re- advertise to that peer the Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its outbound route filtering policy. (S4)

Records cover only part of this requirement: tested "re- advertise to that peer the Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its outbound route filtering policy."; gap "Otherwise"; the split is by case, not by clause: one request that Section 4 does not let ze ignore gets no answer. When ze advertises Graceful Restart, Enhanced Route Refresh is negotiated and the peer has rib from disable, a request that arrives before ze has sent its own End-of-RIB for the family is refused its BoRR, so internal/component/bgp/reactor/reactor_rib_refresh.go::Reactor.ResendDirectAndConfiguredForPeer returns before it sends any route, and nothing answers the request later. A replay can also leave out a route. ribOutEntry.stampReplayInput (internal/component/bgp/plugins/rib/rib_replay_input.go) refuses, and logs, a route whose export input was not recorded (sent as a raw UPDATE, or an input the engine or bgp-rib could not parse or store), whose recorded input cannot be read back, or which was forwarded from a received route that its sent record does not name. On a peer bgp-rib does not serve as selecting owner, the route is skipped and the rest is sent. On a peer it serves, RIBManager.replayConfiguredSent (internal/component/bgp/plugins/rib/rib_selected_refresh_configured.go) stops at that configured route and retries, so the later configured routes and the EoRR are not sent. A second unanswered request is not a gap: Session.handleRouteRefresh ignores a request from a peer with rib from disable when ze did not advertise the Route Refresh Capability. Section 4 does not let that peer ask: "A BGP speaker may send a ROUTE-REFRESH message to its peer only if it has received the Route Refresh Capability from its peer." Section 2 says what the peer was not told: "By advertising the Route Refresh Capability to a peer, a BGP speaker conveys to the peer that the speaker is capable of receiving and properly handling the ROUTE-REFRESH message (as defined in Section 3) from the peer."; they do not verify the whole requirement.

Audit verdict: weak (the tests pass over code that does not enforce the requirement), stale-requirement. Independent re-judgment against RFC 2918 Section 4 (standards/rfc/full/rfc2918.txt: 'Otherwise, the BGP speaker shall re- advertise to that peer the Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its outbound route filtering policy.') after commit 2389f7a306 changed Session.handleRouteRefresh's gate from 'negotiated.EnhancedRouteRefresh && rr.Subtype != Normal' to 'rr.Subtype != Normal', relying on processValidatedMessage handing it the body normalizeReceivedRouteRefresh made (third octet 0 for a peer that did not send capability 70). handleRouteRefresh has one production caller (session_read.go processValidatedMessage), and config_capabilities.go advertises EnhancedRouteRefresh together with RouteRefresh, so on every reachable configuration the rib-from-disable answer fires for exactly the requests it fired for before: a normal request from any peer, never a BoRR/EoRR from a capability-70 peer. All ten tagged entries are byte-identical. The prior weaknesses all still stand: no tagged test feeds a RIB-retained export input through an attribute-modifying export policy (such as AS_PATH prepend) across a refresh, none asserts explicit withdrawal of a held Adj-RIB-Out route that the current outbound policy now denies, none covers the direct non-selected local-origin configured-refresh path on bgp-rib, and TestRFC2918ReactorReAdvertisesAdjRIBOutOnRefreshForRIBFromDisablePeer uses a zero-rule policy.FinalAccept policy while its negative exercises an unnegotiated family (RFC2918-4-2), not outbound policy. Verdict remains weak.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2918RefreshDoesNotSendToDownPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc2918_config_static_test.go#L92) | unit/verify | revert, verified |
| negative | [`TestHandleRefresh_PeerNotUp`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rib_test.go#L1132) | unit/verify | revert, verified |
| negative | [`TestRFC2918RefreshRunsCurrentExportPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_replay_feedback_test.go#L70) | unit/verify | mutant, verified |
| positive | [`TestRFC2918ConfigStaticRetainedForRefresh`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc2918_config_static_test.go#L19) | unit/verify | mutant, verified |
| positive | [`TestHandleRefresh_InternalState`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rib_test.go#L1039) | unit/verify | mutant, verified |
| positive | [`TestRFC2918RefreshIsAnsweredOnWhatZeAdvertised`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_refresh_scope_test.go#L78) | unit/verify | not verified |
| positive | [`TestRFC2918RefreshRunsCurrentExportPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_replay_feedback_test.go#L69) | unit/verify | mutant, verified |
| positive | [`TestRefreshSentFeedbackRetainsReplayOrigin`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_replay_feedback_test.go#L32) | unit/verify | mutant, verified |
| positive | [`TestRFC2918ReactorReAdvertisesAdjRIBOutOnRefreshForRIBFromDisablePeer`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_rib_from_disable_test.go#L36) | unit/verify | mutant, verified |
| positive | [`refresh-config-static.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/refresh-config-static.ci#L10) | functional/verify | revert, verified |

### [`RFC2918-4-5`](#rfc2918-4-5)

The <AFI, SAFI> carried in such a message should be one of the <AFI, SAFI> that the peer has advertised to the speaker at the session establishment time via capability advertisement. (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2918RefreshNamesOnlyAFamilyThePeerAdvertised`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_refresh_scope_test.go#L117) | unit/verify | not verified |
| positive | [`TestRFC2918RefreshNamesOnlyAFamilyThePeerAdvertised`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_refresh_scope_test.go#L116) | unit/verify | not verified |

### [`RFC2918-3-4`](#rfc2918-3-4)

Should be set to 0 by the sender and ignored by the receiver. (§3)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/bgp/reactor/selected_refresh_eor.go::Session.normalizeReceivedRouteRefresh, internal/component/bgp/reactor/session_handlers.go::Session.handleRouteRefresh moved. Independent re-judgment against RFC 2918 Section 3 (standards/rfc/full/rfc2918.txt: 'Res. - Reserved (8 bit) field. Should be set to 0 by the sender and ignored by the receiver.') after commit 2389f7a306 moved the receive-side decision out of Session.handleRouteRefresh: processValidatedMessage now calls Session.normalizeReceivedRouteRefresh once, after screenRouteRefresh, so every reader (the received route set, onMessageReceived and the import observation, handleRouteRefresh) reads one 4-octet body whose third octet is 0 for a peer that did not send capability 70; handleRouteRefresh tests no capability itself. Re-read the working-tree TestRFC2918ReservedOctetIgnoredOnReceive: its expectation changed from the raw body to 00 01 00 01, which still proves the octet is ignored and is stronger (no consumer can read it), and it still asserts for 0x00, 0x01, 0x02, 0xAA and 0xFF exactly one onMessageReceived, one onRefreshRecv, no NOTIFICATION before a 200 ms deadline and Established; the discrimination record for this unit breaks normalizeReceivedRouteRefresh. TestRFC2918ReservedOctetDoesNotExemptTheMessage (5-octet body, Reserved 0xAA, refused with ErrInvalidMessage before any callback) and the sender test TestRFC2918SentRequestReservedOctetIsZero (exact body 00 01 00 01 from sendRouteRefresh and SoftClearPeer) are unchanged. Residual, not a weakness: onRefreshRecv fires before handleRouteRefresh's subtype gate and no tagged test drives a rib-from-disable peer with a non-zero Reserved octet, so a change that handed handleRouteRefresh an un-normalized copy while delivery kept the normalized one would escape; the code passes one reassigned body variable to both. Verdict remains enforced.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2918ReservedOctetDoesNotExemptTheMessage`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_reserved_field_test.go#L185) | unit/verify | not verified |
| positive | [`TestRFC2918SentRequestReservedOctetIsZero`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_reactor_b_test.go#L24) | unit/verify | revert, verified |
| positive | [`TestRFC2918ReservedOctetIgnoredOnReceive`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/reactor/rfc2918_reserved_field_test.go#L113) | unit/verify | revert, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | ze-work agent, spec-fixit-rfc-drain-quota-never-armed WP-1 |
| Signed off | 2026-08-31 |
| Register | prose |
| Source | standards/rfc/full/rfc2918.txt |
| Source fingerprint | 705e36a852d934fb |
| Record | standards/rfc/extraction/rfc2918.json |
| Mapped sentences | 2 |
| Declined as scope | 3 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | skipped (front-matter) | Title block, Status of this Memo, Copyright Notice and Abstract. The Abstract says what the document defines, a capability and a message that let one speaker ask another to re-advertise its Adj-RIB-Out, and it binds no speaker. |
| `1` | Introduction | 2 | reviewed | Introduction. States the problem: BGP-4 has no way to ask a peer to re-advertise its Adj-RIB-Out, so the common answer is soft-reconfiguration, which keeps an unmodified copy of every route from the peer. Both of its sites describe that problem in indicative prose and are excluded below. The document's own rules start at section 2. |
| `2` | Route Refresh Capability | 0 | reviewed | Route Refresh Capability. Fixes the capability code at 2 and the capability length at 0, and says what advertising the capability conveys to the peer. Every sentence is indicative ('This capability is advertised using the Capability code 2 and Capability length 0'), so no site derives here and the one requirement the section carries is listed unsourced. |
| `3` | Route-REFRESH Message | 0 | reviewed | Route-REFRESH Message. Fixes the message type at 5 and the message body at one 4-byte <AFI, SAFI>, and states the Reserved field's handling. The type line and the field diagram carry no modal at all, and the Reserved field's 'Should be set to 0 by the sender and ignored by the receiver' is not sited here by either scan, so all four requirements read from this section are listed unsourced. |
| `4` | Operation | 2 | reviewed | Operation. The only section that binds a speaker on the wire. Its two sites are the two 'shall' sentences of the receive path and are mapped to RFC2918-4-2 and RFC2918-4-3. The four other requirements read from this section come from its 'may ... only if', 'should advertise' and 'should be one of' sentences, which no scan sites, and are listed unsourced. |
| `5` | Security Considerations | 0 | reviewed | Security Considerations. One sentence: this extension to BGP does not change the underlying security issues. It directs no countermeasure at a speaker. |
| `6` | Acknowledgments | 0 | skipped (acknowledgements) | Acknowledgments. Names IDRP as the source of the Route Refresh concept and thanks four reviewers. |
| `7` | References: RFC 1771, RFC 2858, RFC 2842 | 0 | skipped (references) | References: RFC 1771, RFC 2858, RFC 2842. |
| `8` | Author's Address | 0 | reviewed | Author's Address. Postal address and e-mail for the author. No obligation. |
| `9` | Full Copyright Statement | 1 | reviewed | Full Copyright Statement. The Internet Society boilerplate governing copying and translation of the document. Its one site is a condition on republishing the text and is excluded below. |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `1:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | A description of the problem, in the Introduction, written in indicative prose. The 'must' states what necessarily follows from a policy change, that the prefixes have to be available again to be re-examined, and it is the motivation for the document rather than a rule the document adds. It names no message, field or timer for a speaker to get right. | When the inbound routing policy for a peer changes, all prefixes from that peer must be somehow made available and then re- examined against the new policy. |
| `1:2` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | A description of another approach, in the Introduction. The subject is soft-reconfiguration, which the sentence before it defines as storing an unmodified copy of all routes from the peer. 'Are required' reports the cost of that approach, which is what motivates this document; it directs nobody. | Additional memory and CPU are required to maintain these routes. |
| `9:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Internet Society copyright boilerplate that the site scanner did not strip. Its 'must' governs the copyright procedures to be followed when the document text is republished or translated, and it binds a publisher of the document rather than an implementation of the protocol the document specifies. | However, this document itself may not be modified in any way, such as by removing the copyright notice or references to the Internet Society or other Internet organizations, except as needed for the purpose of developing Internet standards in which case the procedures for copyrights defined in the Internet Standards process must be followed, or as required to translate it into languages other than English. |

## Superseded

No document obsoletes RFC 2918, so its obligations are stated where they were written.
