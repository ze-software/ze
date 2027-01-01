# RFC 3579 - RADIUS (Remote Authentication Dial In User Service) Support For Extensible Authentication Protocol (EAP)

RADIUS/EAP. Every requirement listed for RFC 3579, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 17 | of 31 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 31 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 31 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 31 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 46 | 46 of 48 tests linked to requirements, 0 with no fault record, 2 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 14 | of 31 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Audit verdicts | 18 | of 31 mandatory requirements reviewed | 2 weak, wrong or unimplemented, 0 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 31 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 31 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 31 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 31 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 31 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 31 | of 61 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 31 mandatory requirements: they add up to 31. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | RADIUS/EAP |
| Automatic checks | Included |
| Requirements | 61 |
| Mandatory requirements (MUST level) | 31 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 14 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 48 |
| Tests linked to requirements | 48 |
| Recorded audit verdicts | 18 |
| Fault test records | 48 |
| Summary | `standards/rfc/short/rfc3579.md` |
| Requirement table | `standards/rfc/requirements/rfc3579.md` |
| RFC text | `standards/rfc/full/rfc3579.txt` |

## Automatic checks

Included in automatic checks: RADIUS/EAP, ze in the NAS (RADIUS client) role: 31 MUST-level requirements. Ze runs the conversation this document describes, for operator login. `internal/component/radius/dict.go` declares EAP-Message at 79, `encodeRequest` (`internal/component/radius/client.go`) puts a Message-Authenticator first in every Access-Request and signs it with `SignMessageAuthenticator` (`internal/component/radius/packet.go`), and the EAP login loop in `internal/component/radius/authenticator_eap.go` answers each Access-Challenge instead of rejecting it. The obligations addressed to the RADIUS authentication server, to a RADIUS proxy and to a security server are excluded in `standards/rfc/extraction/rfc3579.json` as `binds-another-role`: ze binds an ephemeral UDP socket in `NewClient` and `(*Client).readLoop` dispatches a datagram only against a waiter `(*Client).Exchange` registered for its own outstanding request, so no Access-Request receive path exists anywhere in the tree.

## Published support status

**Area:** RADIUS/EAP

**Test verification:** 17 of 31 MUST proven

**Evidence:** unit 17

**Unmet:** RFC3579-1-2, RFC3579-1.2-2, RFC3579-2.1-2, RFC3579-2.2-2, RFC3579-2.6.3-3, RFC3579-2.6.5-1, RFC3579-4.2-1, RFC3579-4.2-2, RFC3579-4.2-3, RFC3579-4.3.4-1, RFC3579-4.3.6-1, RFC3579-4.3.6-3, RFC3579-4.3.6-4, RFC3579-4.3.6-5


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 17 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 14 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **31** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (17):** [`RFC3579-1-1`](#rfc3579-1-1), [`RFC3579-1.2-1`](#rfc3579-1.2-1), [`RFC3579-2.1-1`](#rfc3579-2.1-1), [`RFC3579-2.1-3`](#rfc3579-2.1-3), [`RFC3579-2.2-1`](#rfc3579-2.2-1), [`RFC3579-2.6.3-1`](#rfc3579-2.6.3-1), [`RFC3579-2.6.3-2`](#rfc3579-2.6.3-2), [`RFC3579-2.6.4-1`](#rfc3579-2.6.4-1), [`RFC3579-3-1`](#rfc3579-3-1), [`RFC3579-3.1-1`](#rfc3579-3.1-1), [`RFC3579-3.1-2`](#rfc3579-3.1-2), [`RFC3579-3.1-3`](#rfc3579-3.1-3), [`RFC3579-3.1-4`](#rfc3579-3.1-4), [`RFC3579-3.2-1`](#rfc3579-3.2-1), [`RFC3579-3.3-1`](#rfc3579-3.3-1), [`RFC3579-3.3-2`](#rfc3579-3.3-2), [`RFC3579-4.3.6-2`](#rfc3579-4.3.6-2)

**Annotated (including scoped evidence) (14):** [`RFC3579-1-2`](#rfc3579-1-2), [`RFC3579-1.2-2`](#rfc3579-1.2-2), [`RFC3579-2.1-2`](#rfc3579-2.1-2), [`RFC3579-2.2-2`](#rfc3579-2.2-2), [`RFC3579-2.6.3-3`](#rfc3579-2.6.3-3), [`RFC3579-2.6.5-1`](#rfc3579-2.6.5-1), [`RFC3579-4.2-1`](#rfc3579-4.2-1), [`RFC3579-4.2-2`](#rfc3579-4.2-2), [`RFC3579-4.2-3`](#rfc3579-4.2-3), [`RFC3579-4.3.4-1`](#rfc3579-4.3.4-1), [`RFC3579-4.3.6-1`](#rfc3579-4.3.6-1), [`RFC3579-4.3.6-3`](#rfc3579-4.3.6-3), [`RFC3579-4.3.6-4`](#rfc3579-4.3.6-4), [`RFC3579-4.3.6-5`](#rfc3579-4.3.6-5)

## Figures

- **MUST bar**: Ze verified 17, Not built 14
- **Overview bar**: Ze MUST verified 17, SHOULD verified 2, Not assessed 28, Not built 14

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 31 |
| MUST rows kept (the MUST bar) | 31 |
| Ze verified | 17 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 14 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 30 |
| SHOULD verified | 2 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 28 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc3579.json](../../../../../data/rfc/rfc3579.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC3579-1-1` | This implies that a NAS that is unable to offer EAP service MUST NOT implement the RADIUS attributes for EAP. (§1) | MUST NOT | 1 - Introduction | **positive:** `unit/verify` [`TestRFC2869DictionaryCoversTheServicesZeOffers`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc2869_unoffered_service_attributes_test.go#L110). **positive:** `unit/verify` [`TestRFC3579EAPAttributesServeALiveEAPMethod`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L558). **negative:** `unit/verify` [`TestRFC2869DictionaryDeclaresNoAttributeForAnUnofferedService`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc2869_unoffered_service_attributes_test.go#L150). **negative:** `unit/verify` [`TestRFC3579SubscriberNASRefusesEAPMessage`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_proxy_state_opaque_test.go#L105) |
| `RFC3579-1-2` | A NAS MUST treat a RADIUS Access-Accept requesting an unavailable service as an Access-Reject instead. (§1) | MUST | 1 - Introduction | **positive:** no positive test. **negative:** no negative test. **{gap}:** `(*radiusAuthenticator).result` rejects an Access-Accept whose Service-Type is not Login-User (`AcceptedServiceType`, internal/component/radius/attr.go), which is the RFC 2865 form of this rule and covers the EAP path too, because authenticateEAPWith returns through that same function. What stays untested is this document's own form of the rule, an Accept concluding an EAP conversation ze could not run: `parseAuthMethod` refuses an unknown auth-method at config load, so ze only ever runs a method it offers and the branch has no input |
| `RFC3579-1.2-1` | This is interpreted to be a human readable string of characters, and MUST NOT affect operation of the protocol. (§1.2) | MUST NOT | 1.2 - Terminology | **positive:** `unit/verify` [`TestRadiusAdminEapNotificationIsAnsweredAndLogged`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L367). **negative:** `unit/verify` [`TestRadiusAdminEapNotificationDoesNotSteerTheLogin`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L404) |
| `RFC3579-1.2-2` | The message encoding MUST follow the UTF-8 transformation format [RFC2279]. (§1.2) | MUST | 1.2 - Terminology | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze now DECODES a displayable message -- `(*PeerSession).notificationResponse` (internal/core/eap/peer.go) carries the Type-2 Request's text out and `processEAPMessage` (internal/component/radius/authenticator_eap.go) logs it -- and encodes none. This sentence binds whoever encodes the message, and ze writes no Reply-Message and sends no Notification Request, so nothing here chooses an encoding to assert |
| `RFC3579-2.1-1` | Reception of a RADIUS Access-Reject packet MUST result in the NAS denying access to the authenticating peer. (§2.1, restated later in §2.1) | MUST | 2.1 - Protocol Overview | **positive:** `unit/verify` [`TestRadiusAdminEapAccessRejectDeniesAccess`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L438). **negative:** `unit/verify` [`TestRadiusAdminEapAccessRejectDeniesEvenCarryingEAPSuccess`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L463) |
| `RFC3579-2.1-2` | The NAS MUST NOT "manufacture" a Success or Failure packet as the result of a timeout. (§2.1) | MUST NOT | 2.1 - Protocol Overview | **positive:** no positive test. **negative:** no negative test. **{gap}:** every EAP packet ze puts on the RADIUS wire came out of `(*eap.PeerSession).Process` (internal/core/eap/peer.go), and when no server answers in time the RADIUS client returns an error that ends the EAP login loop (internal/component/radius/authenticator_eap.go), so no branch manufactures a Success or Failure. The behaviour holds and no test tags it |
| `RFC3579-2.1-3` | In order to permit non-EAP aware RADIUS proxies to forward the Access-Request packet, if the NAS initially sends an EAP-Request/Identity message to the peer, the NAS MUST copy the contents of the Type-Data field of the EAP-Response/Identity received from the peer into the User-Name attribute and MUST include the Type-Data field of the EAP-Response/Identity in the User-Name attribute in every subsequent Access-Request. (§2.1) | MUST | 2.1 - Protocol Overview | **positive:** `unit/verify` [`TestRadiusAdminEapUserNameIsThePeerIdentity`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L76). **negative:** `unit/verify` [`TestRadiusAdminEapUserNameRidesEverySubsequentRequest`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L111) |
| `RFC3579-2.2-1` | While acting as a pass-through, the NAS MUST validate the EAP header fields (Code, Identifier, Length) prior to forwarding an EAP packet to or from the RADIUS server. (§2.2) | MUST | 2.2 - Invalid Packets | **positive:** `unit/verify` [`TestRFC3579NASForwardsTheCurrentIdentifierBothWays`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_eap_header_fields_test.go#L36). **positive:** `unit/verify` [`TestRadiusAdminEapReadsTheServerEAPHeaderFields`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L154). **negative:** `unit/verify` [`TestRFC3579NASRefusesANonRequestCodeInAChallenge`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_eap_header_fields_test.go#L82). **negative:** `unit/verify` [`TestRFC3579NASRefusesAResponseOffTheCurrentIdentifier`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_eap_header_fields_test.go#L112). **negative:** `unit/verify` [`TestRadiusAdminEapRefusesAMalformedServerEAPHeader`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L192) |
| `RFC3579-2.2-2` | If so, a new EAP-Response packet, if available, MUST be sent to the RADIUS server within an Access-Request, and the EAP-Message attribute(s) included within the Access-Challenge are silently discarded. (§2.2) | MUST | 2.2 - Invalid Packets | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze reads no Error-Cause attribute, so an Access-Challenge carrying 202 is answered like any other. The MUST is conditional -- "If so" refers to additional EAP-Response packets received matching the current Identifier -- and ze holds no such queue: it is its own peer, and `(*eap.PeerSession).Process` (internal/core/eap/peer.go) returns exactly one Response per Request. So the antecedent never holds and there is no second Response to send |
| `RFC3579-2.6.3-1` | The NAS MUST make its access control decision based solely on the RADIUS Packet Type (Access-Accept/Access-Reject). (§2.6.3) | MUST | 2.6.3 - Conflicting Messages | **positive:** `unit/verify` [`TestRadiusAdminEapDecisionFollowsTheRadiusCode`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L621). **negative:** `unit/verify` [`TestRadiusAdminEapAcceptWithEapFailureStillAuthorizes`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L899) |
| `RFC3579-2.6.3-2` | The access control decision MUST NOT be based on the contents of the EAP packet encapsulated in one or more EAP-Message attributes, if present. (§2.6.3) | MUST NOT | 2.6.3 - Conflicting Messages | **positive:** `unit/verify` [`TestRadiusAdminEapAcceptWithEapFailureStillAuthorizes`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L903). **negative:** `unit/verify` [`TestRadiusAdminEapDecisionFollowsTheRadiusCode`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L624) |
| `RFC3579-2.6.3-3` | Since the responsibility for avoiding conflicts lies with the RADIUS server, the NAS MUST NOT "manufacture" EAP packets in order to correct contradictory messages that it receives. (§2.6.3) | MUST NOT | 2.6.3 - Conflicting Messages | **positive:** no positive test. **negative:** no negative test. **{gap}:** the EAP login loop (internal/component/radius/authenticator_eap.go) sends only what `(*eap.PeerSession).Process` returned, and on a contradictory reply it logs the peer's objection and drops it rather than correcting it. The behaviour holds and no test tags it |
| `RFC3579-2.6.4-1` | In order to ensure the correct processing of RADIUS packets, the NAS MUST first process the attributes, including the EAP-Message attribute(s), prior to processing the Accept/Reject indication. (§2.6.4) | MUST | 2.6.4 - Priority | **positive:** `unit/verify` [`TestRadiusAdminEapProcessesTheEAPMessageBeforeTheCode`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L232). **negative:** `unit/verify` [`TestRadiusAdminEapProcessesAnUnparseableEAPMessageBeforeTheCode`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L262) |
| `RFC3579-2.6.5-1` | Reply-Message attribute(s) MUST NOT be included in any RADIUS message containing an EAP-Message attribute. (§2.6.5) | MUST NOT | 2.6.5 - Displayable Messages | **positive:** no positive test. **negative:** no negative test. **{gap}:** `eapCredential` (internal/component/radius/authenticator_eap.go) builds the EAP-Message run and the server's State; the Access-Request builder every admin login shares (internal/component/radius/authenticator.go) adds Service-Type, NAS-Identifier, User-Name, NAS-IP-Address and NAS-Port-Id; `encodeRequest` (internal/component/radius/client.go) adds the Message-Authenticator. None is Reply-Message, and no test tags the exclusion |
| `RFC3579-3-1` | either NAS-Identifier, NAS-IP-Address or NAS-IPv6-Address attributes MUST be included. (§3) | MUST | 3 - Attributes | **positive:** `unit/verify` [`TestRadiusAdminEapAccessRequestNamesTheNAS`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L294). **positive:** `unit/verify` [`TestRadiusAdminEapNamesTheNASWithoutASourceAddress`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L335). **negative:** `unit/verify` [`TestRadiusAdminEapWithNoNASIdentityIsNotSent`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L588) |
| `RFC3579-3.1-1` | If multiple EAP-Message attributes are contained within an Access-Request or Access-Challenge packet, they MUST be in order and they MUST be consecutive attributes in the Access-Request or Access-Challenge packet. (§3.1) | MUST | 3.1 - EAP-Message | **positive:** `unit/verify` [`TestEAPMessageConcatenatesOnTheWayIn`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_eap_test.go#L135). **positive:** `unit/verify` [`TestEAPMessageSplitsAtTheAttributeLimit`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_eap_test.go#L51). **negative:** `unit/verify` [`TestEAPMessageKeepsTheRunConsecutive`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_eap_test.go#L95) |
| `RFC3579-3.1-2` | Multiple EAP packets MUST NOT be encoded within EAP-Message attributes contained within a single Access-Challenge, Access-Accept, Access-Reject or Access-Request packet. (§3.1) | MUST NOT | 3.1 - EAP-Message | **positive:** `unit/verify` [`TestRadiusAdminEapOneEAPPacketPerRadiusPacket`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L583). **negative:** `unit/verify` [`TestEAPMessageRefusesASecondRun`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_eap_test.go#L166) |
| `RFC3579-3.1-3` | Therefore the Message-Authenticator attribute MUST be used to protect all Access-Request, Access-Challenge, Access-Accept, and Access-Reject packets containing an EAP-Message attribute. (§3.1, restated §3.2, §3.3 Note 1 and §4.3.2) | MUST | 3.1 - EAP-Message | **positive:** `unit/verify` [`TestRadiusAdminEapAccessRequestIsSignedAndCarriesEAPMessage`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L402). **negative:** `unit/verify` [`TestEAPRequestWithoutMessageAuthenticatorIsSigned`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L767) |
| `RFC3579-3.1-4` | A NAS supporting the EAP-Message attribute MUST calculate the correct value of the Message-Authenticator and MUST silently discard the packet if it does not match the value sent. (§3.1, restated for any RADIUS client receiving an Access-Accept, Access-Reject or Access-Challenge at §3.2) | MUST | 3.1 - EAP-Message | **positive:** `unit/verify` [`TestRadiusAdminEapVerifiedChallengeIsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L934). **negative:** `unit/verify` [`TestRadiusAdminEapDiscardsUnauthenticatedChallenge`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L511) |
| `RFC3579-3.2-1` | When present in an Access-Request packet, Message-Authenticator is an HMAC-MD5 [RFC2104] hash of the entire Access-Request packet, including Type, ID, Length and Authenticator, using the shared secret as the key, as follows. Message-Authenticator = HMAC-MD5 (Type, Identifier, Length, Request Authenticator, Attributes) When the message integrity check is calculated the signature string should be considered to be sixteen octets of zero. (§3.2) | MUST | 3.2 - Message-Authenticator | **positive:** `unit/verify` [`TestSignMessageAuthenticatorMatchesRFC3579`](https://github.com/ze-software/ze/blob/main/internal/component/radius/packet_test.go#L439). **negative:** `unit/verify` [`TestSignMessageAuthenticatorZeroesTheSignatureField`](https://github.com/ze-software/ze/blob/main/internal/component/radius/packet_test.go#L473) |
| `RFC3579-3.3-1` | The EAP-Message and Message-Authenticator attributes specified in this document MUST NOT be present in an Accounting-Request. (§3.3) | MUST NOT | 3.3 - Table of Attributes | **positive:** `unit/verify` [`TestAccountingRequestRefusesEAPAttributes`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L726). **negative:** `unit/verify` [`TestAccountingRequestRefusesEAPAttributes`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L723) |
| `RFC3579-3.3-2` | An Access-Request that contains either a User-Password or CHAP-Password or ARAP-Password or one or more EAP-Message attributes MUST NOT contain more than one type of those four attributes. (§3.3 Note 1) | MUST NOT | 3.3 - Table of Attributes | **positive:** `unit/verify` [`TestRFC3579EachCredentialTypeAloneEncodes`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L1043). **positive:** `unit/verify` [`TestRadiusAdminEapAccessRequestIsSignedAndCarriesEAPMessage`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L406). **negative:** `unit/verify` [`TestAccessRequestRefusesTwoCredentialTypes`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L977). **negative:** `unit/verify` [`TestRFC3579ARAPBesideEAPIsRefusedAtExchange`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_credential_types_test.go#L25) |
| `RFC3579-4.2-1` | Where RADIUS is run over IPsec ESP with a non-null transform, the secret shared between the NAS and the RADIUS server MAY NOT be configured. In this case, a shared secret of zero length MUST be assumed. (§4.2) | MUST | 4.2 - Security Protocol | **positive:** no positive test. **negative:** no negative test. **{gap}:** `ExtractConfig` (internal/component/radius/config.go) and `(*Client).exchange` (internal/component/radius/client.go) refuse an empty secret, so the zero-length case cannot be configured, even when an IPsec peer covers the RADIUS traffic |
| `RFC3579-4.2-2` | When IPsec ESP is used with RADIUS, per-packet authentication, integrity and replay protection MUST be used. 3DES-CBC MUST be supported as an encryption transform (§4.2) | MUST | 4.2 - Security Protocol | **positive:** no positive test. **negative:** no negative test. **{gap}:** Ze's IPsec supports 3DES-CBC for ESP and an operator can select RADIUS traffic with a traffic selector (internal/component/ike/ipsec/yang/ze-ipsec-conf.yang). The RADIUS client does not require or check such an SA, and no test covers RADIUS over IPsec |
| `RFC3579-4.2-3` | HMAC-SHA1-96 MUST be supported as an authentication transform. (§4.2) | MUST | 4.2 - Security Protocol | **positive:** no positive test. **negative:** no negative test. **{gap}:** Ze's IPsec supports HMAC-SHA1-96 for ESP (`sha1`, internal/component/ike/crypto/transform.go). No test ties it to RADIUS traffic |
| `RFC3579-4.3.4-1` | Where RADIUS shared secrets are configured, the RADIUS shared secret used by a NAS supporting EAP MUST NOT be reused by a NAS utilizing the User-Password attribute, since improper shared secret hygiene could lead to compromise of hidden attributes. (§4.3.4) | MUST NOT | 4.3.4 - Known Plaintext Attacks | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze holds both the admin backend's secret and the subscriber backend's secret and compares neither, so a configuration reusing one secret across an EAP NAS and a PAP NAS is accepted in silence |
| `RFC3579-4.3.6-1` | Should the NAS not be able to negotiate EAP, or should the EAP-Request sent by the NAS be of a different EAP type than what is expected, the authenticating peer MUST disconnect. (§4.3.6) | MUST | 4.3.6 - Negotiation Attacks | **positive:** no positive test. **negative:** no negative test. **{gap}:** `(*eap.PeerSession).Process` (internal/core/eap/peer.go) NAKs toward its one configured method rather than answering a Request of another type, and a server that keeps challenging with another type ends the exchange with an error, which ends the RADIUS attempt; the AAA chain then tries the next login method. No test reads that ending as this section's disconnect |
| `RFC3579-4.3.6-2` | An authenticating peer expecting EAP to be negotiated for a session MUST NOT negotiate a weaker method, such as CHAP or PAP. (§4.3.6) | MUST NOT | 4.3.6 - Negotiation Attacks | **positive:** `unit/verify` [`TestRadiusAdminEapNeverSendsAPasswordCredential`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L491). **negative:** `unit/verify` [`TestRadiusAdminEapDoesNotDowngradeAfterARejection`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L523) |
| `RFC3579-4.3.6-3` | In such cases, if any peers of the NAS MUST do EAP, then the NAS MUST attempt to negotiate EAP for every session. (§4.3.6) | MUST | 4.3.6 - Negotiation Attacks | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze's PPP NAS offers PAP, CHAP-MD5 and MS-CHAPv2 and never EAP (`internal/component/l2tp/ppp`), so it cannot attempt to negotiate EAP for any session |
| `RFC3579-4.3.6-4` | The authenticating peer MUST refuse to renegotiate authentication, even if the renegotiation is from CHAP to EAP. (§4.3.6, restated in the same section for an EAP-capable peer) | MUST | 4.3.6 - Negotiation Attacks | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze's admin login has no renegotiation path, and its PPP NAS never negotiates EAP, so nothing refuses a renegotiation. The PPPoE client (PAP and CHAP-MD5 only) returns to LCP as RFC 1661 Section 3.4 requires and authenticates again |
| `RFC3579-4.3.6-5` | If EAP is negotiated but is not supported by the RADIUS proxy or server, then the server or proxy MUST respond with an Access-Reject. In these cases, a PPP NAS MUST send an LCP-Terminate and disconnect the peer. (§4.3.6) | MUST | 4.3.6 - Negotiation Attacks | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze's PPP NAS never negotiates EAP, so the branch that would send LCP-Terminate on an EAP-incapable server does not exist |
| `RFC3579-1.2-3` | The implementation SHOULD provide the capability of logging the error, including the contents of the silently discarded packet, and SHOULD record the event in a statistics counter. (§1.2) | SHOULD | 1.2 - Terminology | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-2.1-4` | Once EAP has been negotiated, the NAS SHOULD send an initial EAP-Request message to the authenticating peer. (§2.1) | SHOULD | 2.1 - Protocol Overview | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-2.1-7` | After a suitable number of timeouts have elapsed, the NAS SHOULD instead end the EAP conversation. (§2.1) | SHOULD | 2.1 - Protocol Overview | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-2.1-8` | Where the initial EAP-Request sent by the NAS is for an authentication Type (4 or greater), the peer MAY respond with a Nak indicating that it would prefer another authentication method that is not implemented locally. In this case, the NAS SHOULD send Access-Request encapsulating the received EAP-Response/Nak. (§2.1) | SHOULD | 2.1 - Protocol Overview | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-2.1-9` | If the NAS initially sends an EAP-Request for an authentication method, and the peer identity cannot be determined from the EAP-Response, then the User-Name attribute SHOULD be determined by another means. (§2.1) | SHOULD | 2.1 - Protocol Overview | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-2.1-11` | Since this technique can result in a large number of uncompleted RADIUS conversations, in situations where EAP unaware peers are common, or where peer support for EAP cannot be determined on initial contact (e.g. [IEEE8021X] Supplicants not initiating the conversation with an EAPOL-Start) it SHOULD NOT be employed by default. (§2.1) | SHOULD NOT | 2.1 - Protocol Overview | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-2.1-12` | The Calling-Station-Id SHOULD be included in the User-Name attribute. (§2.1) | SHOULD | 2.1 - Protocol Overview | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-2.2-3` | A NAS compliant with this specification, on receiving an Access-Challenge with an Error-Cause attribute of value 202 (decimal) SHOULD discard the EAP-Response packet most recently transmitted to the RADIUS server and check whether additional EAP-Response packets have been received matching the current Identifier value. (§2.2) | SHOULD | 2.2 - Invalid Packets | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-2.6.5-2` | To avoid these problems, a NAS receiving a Reply-Message attribute from the RADIUS server SHOULD silently discard the attribute, rather than attempting to translate it to an EAP Notification Request. (§2.6.5) | SHOULD | 2.6.5 - Displayable Messages | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-3-2` | The NAS-Port or NAS-Port-Id attributes SHOULD be included by the NAS in Access-Request packets (§3) | SHOULD | 3 - Attributes | **positive:** `unit/verify` [`TestRadiusAdminEapAccessRequestNamesThePort`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L625). **positive:** `unit/verify` [`TestRadiusAdminPapAccessRequestNamesThePort`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L664). **negative:** `unit/verify` [`TestRadiusAdminEapAccessRequestNamesThePort`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L629). **positive:** `functional/verify` [`aaa-radius-admin.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/aaa-radius-admin.ci#L5) |
| `RFC3579-3.1-5` | When RADIUS is used to enable EAP authentication, Access-Request, Access-Challenge, Access-Accept, and Access-Reject packets SHOULD contain one or more EAP-Message attributes. (§3.1) | SHOULD | 3.1 - EAP-Message | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-3.1-6` | Access-Challenge, Access-Accept, or Access-Reject packets including EAP-Message attribute(s) without a Message-Authenticator attribute SHOULD be silently discarded by the NAS. (§3.1) | SHOULD | 3.1 - EAP-Message | **positive:** no positive test. **negative:** `unit/verify` [`TestRadiusDiscardsEAPAnswerWithoutMessageAuthenticator`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_client_test.go#L78) |
| `RFC3579-3.3-3` | If it does not contain any of those four attributes, it SHOULD contain a Message-Authenticator. (§3.3 Note 1) | SHOULD | 3.3 - Table of Attributes | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-4.2-4` | To address the security vulnerabilities of RADIUS/EAP, implementations of this specification SHOULD support IPsec [RFC2401] along with IKE [RFC2409] for key management. IPsec ESP [RFC2406] with non-null transform SHOULD be supported, and IPsec ESP with a non-null encryption transform and authentication support SHOULD be used to provide per-packet confidentiality, authentication, integrity and replay protection. (§4.2) | SHOULD | 4.2 - Security Protocol | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-4.2-5` | AES-CBC SHOULD be supported. AES-CBC SHOULD be offered as a preferred encryption transform if supported. (§4.2) | SHOULD | 4.2 - Security Protocol | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-4.2-6` | DES-CBC SHOULD NOT be used as the encryption transform. (§4.2) | SHOULD NOT | 4.2 - Security Protocol | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-4.2-7` | IKE SHOULD be used for key management. (§4.2) | SHOULD | 4.2 - Security Protocol | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-4.2-8` | Similarly, before enabling a host to act as a RADIUS server, the RADIUS client SHOULD check whether the host is authorized for that role. (§4.2) | SHOULD | 4.2 - Security Protocol | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-4.2-9` | Where RADIUS clients may obtain their IP address dynamically (such as an Access Point supporting DHCP), IKE Main Mode with pre-shared keys [RFC2409] SHOULD NOT be used, since this requires use of a group pre-shared key; instead, Aggressive Mode SHOULD be used. (§4.2) | SHOULD NOT | 4.2 - Security Protocol | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-4.2-10` | Where RADIUS clients may obtain their IP address dynamically (such as an Access Point supporting DHCP), IKE Main Mode with pre-shared keys [RFC2409] SHOULD NOT be used, since this requires use of a group pre-shared key; instead, Aggressive Mode SHOULD be used. (§4.2) | SHOULD | 4.2 - Security Protocol | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-4.2-11` | With certificate authentication, Main Mode SHOULD be used. (§4.2) | SHOULD | 4.2 - Security Protocol | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-4.2-12` | As a result, the ID_FQDN identity payload SHOULD be employed in situations where Aggressive mode is utilized along with pre-shared keys and IP addresses are dynamically assigned. (§4.2) | SHOULD | 4.2 - Security Protocol | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-4.3.2-1` | As a result, the Message-Authenticator attribute SHOULD be used in Access-Request packets that do not have a User-Password attribute, in order to establish the identity of the NAS sending the request. (§4.3.2) | SHOULD | 4.3.2 - Spoofing and Hijacking | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-2-1` | A NAS MAY authenticate local peers while at the same time acting as a pass-through for non-local peers and authentication methods it does not implement locally. (§2) | MAY | 2 - RADIUS Support for EAP | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-2.1-5` | A NAS MAY be configured to initiate with a default authentication method. (§2.1) | MAY | 2.1 - Protocol Overview | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-2.1-6` | Alternatively, the NAS MAY act as a pass-through, encapsulating the EAP-Response within EAP-Message attribute(s) sent to the RADIUS server within a RADIUS Access-Request packet. (§2.1) | MAY | 2.1 - Protocol Overview | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-2.1-10` | Rather than sending an initial EAP-Request packet to the authenticating peer, on detecting the presence of the peer, the NAS MAY send an Access-Request packet to the RADIUS server containing an EAP-Message attribute signifying EAP-Start. (§2.1) | MAY | 2.1 - Protocol Overview | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-2.1-13` | The NAS MAY determine from the Response that it should proceed with local authentication. (§2.1) | MAY | 2.1 - Protocol Overview | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-3.2-2` | This attribute MAY be used to authenticate and integrity-protect Access-Requests in order to prevent spoofing. It MAY be used in any Access-Request. (§3.2) | MAY | 3.2 - Message-Authenticator | **positive:** no positive test. **negative:** no negative test |
| `RFC3579-4.2-13` | Where RADIUS client addresses are statically assigned, either Aggressive Mode or Main Mode MAY be used. (§4.2) | MAY | 4.2 - Security Protocol | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC3579-1-2`](#rfc3579-1-2) A NAS MUST treat a RADIUS Access-Accept requesting an unavailable service as an Access-Reject instead. (§1) | {gap}, no test | `(*radiusAuthenticator).result` rejects an Access-Accept whose Service-Type is not Login-User (`AcceptedServiceType`, internal/component/radius/attr.go), which is the RFC 2865 form of this rule and covers the EAP path too, because authenticateEAPWith returns through that same function. What stays untested is this document's own form of the rule, an Accept concluding an EAP conversation ze could not run: `parseAuthMethod` refuses an unknown auth-method at config load, so ze only ever runs a method it offers and the branch has no input |
| [`RFC3579-1.2-2`](#rfc3579-1.2-2) The message encoding MUST follow the UTF-8 transformation format [RFC2279]. (§1.2) | {gap}, no test | ze now DECODES a displayable message -- `(*PeerSession).notificationResponse` (internal/core/eap/peer.go) carries the Type-2 Request's text out and `processEAPMessage` (internal/component/radius/authenticator_eap.go) logs it -- and encodes none. This sentence binds whoever encodes the message, and ze writes no Reply-Message and sends no Notification Request, so nothing here chooses an encoding to assert |
| [`RFC3579-2.1-2`](#rfc3579-2.1-2) The NAS MUST NOT "manufacture" a Success or Failure packet as the result of a timeout. (§2.1) | {gap}, no test | every EAP packet ze puts on the RADIUS wire came out of `(*eap.PeerSession).Process` (internal/core/eap/peer.go), and when no server answers in time the RADIUS client returns an error that ends the EAP login loop (internal/component/radius/authenticator_eap.go), so no branch manufactures a Success or Failure. The behaviour holds and no test tags it |
| [`RFC3579-2.2-2`](#rfc3579-2.2-2) If so, a new EAP-Response packet, if available, MUST be sent to the RADIUS server within an Access-Request, and the EAP-Message attribute(s) included within the Access-Challenge are silently discarded. (§2.2) | {gap}, no test | ze reads no Error-Cause attribute, so an Access-Challenge carrying 202 is answered like any other. The MUST is conditional -- "If so" refers to additional EAP-Response packets received matching the current Identifier -- and ze holds no such queue: it is its own peer, and `(*eap.PeerSession).Process` (internal/core/eap/peer.go) returns exactly one Response per Request. So the antecedent never holds and there is no second Response to send |
| [`RFC3579-2.6.3-3`](#rfc3579-2.6.3-3) Since the responsibility for avoiding conflicts lies with the RADIUS server, the NAS MUST NOT "manufacture" EAP packets in order to correct contradictory messages that it receives. (§2.6.3) | {gap}, no test | the EAP login loop (internal/component/radius/authenticator_eap.go) sends only what `(*eap.PeerSession).Process` returned, and on a contradictory reply it logs the peer's objection and drops it rather than correcting it. The behaviour holds and no test tags it |
| [`RFC3579-2.6.5-1`](#rfc3579-2.6.5-1) Reply-Message attribute(s) MUST NOT be included in any RADIUS message containing an EAP-Message attribute. (§2.6.5) | {gap}, no test | `eapCredential` (internal/component/radius/authenticator_eap.go) builds the EAP-Message run and the server's State; the Access-Request builder every admin login shares (internal/component/radius/authenticator.go) adds Service-Type, NAS-Identifier, User-Name, NAS-IP-Address and NAS-Port-Id; `encodeRequest` (internal/component/radius/client.go) adds the Message-Authenticator. None is Reply-Message, and no test tags the exclusion |
| [`RFC3579-4.2-1`](#rfc3579-4.2-1) Where RADIUS is run over IPsec ESP with a non-null transform, the secret shared between the NAS and the RADIUS server MAY NOT be configured. In this case, a shared secret of zero length MUST be assumed. (§4.2) | {gap}, no test | `ExtractConfig` (internal/component/radius/config.go) and `(*Client).exchange` (internal/component/radius/client.go) refuse an empty secret, so the zero-length case cannot be configured, even when an IPsec peer covers the RADIUS traffic |
| [`RFC3579-4.2-2`](#rfc3579-4.2-2) When IPsec ESP is used with RADIUS, per-packet authentication, integrity and replay protection MUST be used. 3DES-CBC MUST be supported as an encryption transform (§4.2) | {gap}, no test | Ze's IPsec supports 3DES-CBC for ESP and an operator can select RADIUS traffic with a traffic selector (internal/component/ike/ipsec/yang/ze-ipsec-conf.yang). The RADIUS client does not require or check such an SA, and no test covers RADIUS over IPsec |
| [`RFC3579-4.2-3`](#rfc3579-4.2-3) HMAC-SHA1-96 MUST be supported as an authentication transform. (§4.2) | {gap}, no test | Ze's IPsec supports HMAC-SHA1-96 for ESP (`sha1`, internal/component/ike/crypto/transform.go). No test ties it to RADIUS traffic |
| [`RFC3579-4.3.4-1`](#rfc3579-4.3.4-1) Where RADIUS shared secrets are configured, the RADIUS shared secret used by a NAS supporting EAP MUST NOT be reused by a NAS utilizing the User-Password attribute, since improper shared secret hygiene could lead to compromise of hidden attributes. (§4.3.4) | {gap}, no test | ze holds both the admin backend's secret and the subscriber backend's secret and compares neither, so a configuration reusing one secret across an EAP NAS and a PAP NAS is accepted in silence |
| [`RFC3579-4.3.6-1`](#rfc3579-4.3.6-1) Should the NAS not be able to negotiate EAP, or should the EAP-Request sent by the NAS be of a different EAP type than what is expected, the authenticating peer MUST disconnect. (§4.3.6) | {gap}, no test | `(*eap.PeerSession).Process` (internal/core/eap/peer.go) NAKs toward its one configured method rather than answering a Request of another type, and a server that keeps challenging with another type ends the exchange with an error, which ends the RADIUS attempt; the AAA chain then tries the next login method. No test reads that ending as this section's disconnect |
| [`RFC3579-4.3.6-3`](#rfc3579-4.3.6-3) In such cases, if any peers of the NAS MUST do EAP, then the NAS MUST attempt to negotiate EAP for every session. (§4.3.6) | {gap}, no test | ze's PPP NAS offers PAP, CHAP-MD5 and MS-CHAPv2 and never EAP (`internal/component/l2tp/ppp`), so it cannot attempt to negotiate EAP for any session |
| [`RFC3579-4.3.6-4`](#rfc3579-4.3.6-4) The authenticating peer MUST refuse to renegotiate authentication, even if the renegotiation is from CHAP to EAP. (§4.3.6, restated in the same section for an EAP-capable peer) | {gap}, no test | ze's admin login has no renegotiation path, and its PPP NAS never negotiates EAP, so nothing refuses a renegotiation. The PPPoE client (PAP and CHAP-MD5 only) returns to LCP as RFC 1661 Section 3.4 requires and authenticates again |
| [`RFC3579-4.3.6-5`](#rfc3579-4.3.6-5) If EAP is negotiated but is not supported by the RADIUS proxy or server, then the server or proxy MUST respond with an Access-Reject. In these cases, a PPP NAS MUST send an LCP-Terminate and disconnect the peer. (§4.3.6) | {gap}, no test | ze's PPP NAS never negotiates EAP, so the branch that would send LCP-Terminate on an EAP-incapable server does not exist |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC3579-1-1`](#rfc3579-1-1)

This implies that a NAS that is unable to offer EAP service MUST NOT implement the RADIUS attributes for EAP. (§1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-23 by reading, no mutant run by the auditor. TestRFC3579EAPAttributesServeALiveEAPMethod completes an eap-mschapv2 login with EAP-Message on every request, so keeping the attribute after the service is gone goes red. TestRFC3579SubscriberNASRefusesEAPMessage sends EAP-Message to the subscriber NAS, which offers no EAP, and requires a NAK with Error-Cause 401, no event and no teardown for CoA and Disconnect; adding the attribute to either supported set goes red. Limits: TestRFC2869DictionaryDeclaresNoAttributeForAnUnofferedService lists only ARAP types, so it cannot fail for EAP and is no evidence for this row; TestRFC2869DictionaryCoversTheServicesZeOffers checks a declaration only. Commit 2140d2b7f8 also makes the subscriber login refuse an Accept with an empty EAP-Message; that is the Section 5 length rule of RFC 2865, not EAP service.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3579SubscriberNASRefusesEAPMessage`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_proxy_state_opaque_test.go#L105) | unit/verify | mutant, verified |
| negative | [`TestRFC2869DictionaryDeclaresNoAttributeForAnUnofferedService`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc2869_unoffered_service_attributes_test.go#L150) | unit/verify | no-break without a fault test (declaration-only), so fault detection has not been verified, verified |
| positive | [`TestRFC2869DictionaryCoversTheServicesZeOffers`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc2869_unoffered_service_attributes_test.go#L110) | unit/verify | no-break without a fault test (declaration-only), so fault detection has not been verified, verified |
| positive | [`TestRFC3579EAPAttributesServeALiveEAPMethod`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L558) | unit/verify | mutant, verified |

### [`RFC3579-1-2`](#rfc3579-1-2)

A NAS MUST treat a RADIUS Access-Accept requesting an unavailable service as an Access-Reject instead. (§1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC3579-1-2, so there is no linked test.

### [`RFC3579-1.2-1`](#rfc3579-1.2-1)

This is interpreted to be a human readable string of characters, and MUST NOT affect operation of the protocol. (§1.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. negative compares verdict, profiles and source with and without a Notification carrying text; positive shows the message is delivered (logged, Notification Response sent) and not acted on

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRadiusAdminEapNotificationDoesNotSteerTheLogin`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L404) | unit/verify | mutant, verified |
| positive | [`TestRadiusAdminEapNotificationIsAnsweredAndLogged`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L367) | unit/verify | mutant, verified |

### [`RFC3579-1.2-2`](#rfc3579-1.2-2)

The message encoding MUST follow the UTF-8 transformation format [RFC2279]. (§1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC3579-1.2-2, so there is no linked test.

### [`RFC3579-2.1-1`](#rfc3579-2.1-1)

Reception of a RADIUS Access-Reject packet MUST result in the NAS denying access to the authenticating peer. (§2.1, restated later in §2.1)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), fresh. Re-judged 2026-12-23 by reading, no mutant run by the auditor. Both tagged tests are masked by the no-profile rule. The Access-Reject they receive has no Filter-Id (reply is nil, and the mock adds reply attributes only to a concluded code) and no default-profile is set. If result() handled CodeAccessReject like CodeAccessAccept, mapProfiles would return none and the login would still end in ErrAuthRejected, not authenticated, with no profiles: every assertion holds. The same masks a NAS that follows the EAP-Success in the negative test. They do go red if a Reject becomes an infrastructure error or returns success directly. The code complies: the CodeAccessReject branch denies. TestRadiusAdminEapDecisionFollowsTheRadiusCode, tagged 2.6.3 only, sends a Reject with Filter-Id and is not masked. Repair: set DefaultProfiles in both tests, so that a Reject treated as an Accept would log in.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRadiusAdminEapAccessRejectDeniesEvenCarryingEAPSuccess`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L463) | unit/verify | mutant, verified |
| positive | [`TestRadiusAdminEapAccessRejectDeniesAccess`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L438) | unit/verify | mutant, verified |

### [`RFC3579-2.1-2`](#rfc3579-2.1-2)

The NAS MUST NOT "manufacture" a Success or Failure packet as the result of a timeout. (§2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC3579-2.1-2, so there is no linked test.

### [`RFC3579-2.1-3`](#rfc3579-2.1-3)

In order to permit non-EAP aware RADIUS proxies to forward the Access-Request packet, if the NAS initially sends an EAP-Request/Identity message to the peer, the NAS MUST copy the contents of the Type-Data field of the EAP-Response/Identity received from the peer into the User-Name attribute and MUST include the Type-Data field of the EAP-Response/Identity in the User-Name attribute in every subsequent Access-Request. (§2.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-23 by reading, no mutant run by the auditor; only a claim comment moved (exchange is now request). The positive decodes the first Access-Request off the wire and compares User-Name with the Type-Data of the EAP-Response/Identity it carries, octet for octet, so a missing or different User-Name goes red. The negative requires more than one request, checks that each later one carries a method Response and no identity, and that its User-Name is still the first one, so a loop that names the user on the first request alone goes red. Both clauses of the sentence are covered. The peer returns the typed name unchanged here, so a producer that copied the login name instead of the Type-Data would send the same octets and is not told apart.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRadiusAdminEapUserNameRidesEverySubsequentRequest`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L111) | unit/verify | mutant, verified |
| positive | [`TestRadiusAdminEapUserNameIsThePeerIdentity`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L76) | unit/verify | mutant, verified |

### [`RFC3579-2.2-1`](#rfc3579-2.2-1)

While acting as a pass-through, the NAS MUST validate the EAP header fields (Code, Identifier, Length) prior to forwarding an EAP packet to or from the RADIUS server. (§2.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judge 2026-09-30 (cont 5). The prior weak (Code and Identifier unproven) is closed and was a real defect: an Access-Challenge carrying EAP Code 0 was handed to the peer and answered. Fix in processEAPMessage pins Code 1 for an Access-Challenge only (Accept/Reject may carry Success/Failure), and new checkEAPResponseHeader requires Code 2 and the current Request's Identifier before forwarding; RFC 3579 Section 2.2 quotes above both, text checked. Length: the existing corruptEAPFrom pair. Code, server side: negative TestRFC3579NASRefusesANonRequestCodeInAChallenge rewrites only the Code octet (0,2,3,4,5,255) and asserts the infrastructure error naming the server's EAP header, not ErrAuthRejected, and exactly one Access-Request (nothing forwarded). Code+Identifier, peer side: positive TestRFC3579NASForwardsTheCurrentIdentifierBothWays pairs every Challenge's Request with the next Access-Request's Response (Code 2, same Identifier) over a full EAP-MSCHAPv2 login and the check admits a matching pair; negative TestRFC3579NASRefusesAResponseOffTheCurrentIdentifier drives checkEAPResponseHeader directly (Identifier 6/8 vs 7, Code 1, Code 4), since the in-process peer echoes the Identifier and cannot be driven off it. Ze ends the login on a mismatched Response rather than silently discarding it; with an in-process peer no other Response can arrive, so nothing is forwarded either way. Valid EAP-TLS/MSCHAPv2 flows stay green (race run 2026-09-30). All units recorded red.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3579NASRefusesANonRequestCodeInAChallenge`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_eap_header_fields_test.go#L82) | unit/verify | mutant, verified |
| negative | [`TestRFC3579NASRefusesAResponseOffTheCurrentIdentifier`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_eap_header_fields_test.go#L112) | unit/verify | mutant, verified |
| negative | [`TestRadiusAdminEapRefusesAMalformedServerEAPHeader`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L192) | unit/verify | mutant, verified |
| positive | [`TestRFC3579NASForwardsTheCurrentIdentifierBothWays`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_eap_header_fields_test.go#L36) | unit/verify | mutant, verified |
| positive | [`TestRadiusAdminEapReadsTheServerEAPHeaderFields`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L154) | unit/verify | mutant, verified |

### [`RFC3579-2.2-2`](#rfc3579-2.2-2)

If so, a new EAP-Response packet, if available, MUST be sent to the RADIUS server within an Access-Request, and the EAP-Message attribute(s) included within the Access-Challenge are silently discarded. (§2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC3579-2.2-2, so there is no linked test.

### [`RFC3579-2.6.3-1`](#rfc3579-2.6.3-1)

The NAS MUST make its access control decision based solely on the RADIUS Packet Type (Access-Accept/Access-Reject). (§2.6.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-23 by reading, no mutant run by the auditor. TestRadiusAdminEapDecisionFollowsTheRadiusCode completes EAP-MD5, then sends an Access-Reject with EAP-Success, a valid Filter-Id and Service-Type, and requires ErrAuthRejected; a decision taken from EAP would log in, so the no-profile rule does not mask it. TestRadiusAdminEapAcceptWithEapFailureStillAuthorizes sends an Access-Accept with EAP-Failure at the identity round, where the peer returns ErrEAPFailure, and requires a login with profile admin; returning eapErr goes red. The new 'followed' flag in authenticateEAPWith only controls the mismatch warning. The new refusal of a wrong attribute length is the separate duty of RFC 2865 Section 5 and reads no EAP content. Commit 2140d2b7f8 changed comments only in these units.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRadiusAdminEapAcceptWithEapFailureStillAuthorizes`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L899) | unit/verify | mutant, verified |
| positive | [`TestRadiusAdminEapDecisionFollowsTheRadiusCode`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L621) | unit/verify | mutant, verified |

### [`RFC3579-2.6.3-2`](#rfc3579-2.6.3-2)

The access control decision MUST NOT be based on the contents of the EAP packet encapsulated in one or more EAP-Message attributes, if present. (§2.6.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-23 by reading, no mutant run by the auditor. Same two tests as 2.6.3-1, read as the prohibition. EAP-Failure inside an Access-Accept must still log in with profile admin, and EAP-Success inside an Access-Reject that also carries a usable Filter-Id must still be refused, so EAP content deciding in either direction goes red. The two fixtures contradict the packet code in opposite directions, so they are a real pair. result() switches on resp.Code and never reads the encapsulated packet. The attribute length check added by 2140d2b7f8 refuses an empty EAP-Message by its length, which RFC 2865 Section 5 requires, and does not read the EAP packet.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRadiusAdminEapDecisionFollowsTheRadiusCode`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L624) | unit/verify | mutant, verified |
| positive | [`TestRadiusAdminEapAcceptWithEapFailureStillAuthorizes`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L903) | unit/verify | mutant, verified |

### [`RFC3579-2.6.3-3`](#rfc3579-2.6.3-3)

Since the responsibility for avoiding conflicts lies with the RADIUS server, the NAS MUST NOT "manufacture" EAP packets in order to correct contradictory messages that it receives. (§2.6.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC3579-2.6.3-3, so there is no linked test.

### [`RFC3579-2.6.4-1`](#rfc3579-2.6.4-1)

In order to ensure the correct processing of RADIUS packets, the NAS MUST first process the attributes, including the EAP-Message attribute(s), prior to processing the Accept/Reject indication. (§2.6.4)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), fresh. Re-judged 2026-12-23 by reading, no mutant run by the auditor. The clause is an order: attributes first, then the Accept/Reject indication. Both tests assert that the login succeeds and that the log contains the notification text or the EAP decode error. They prove that a concluding EAP-Message is processed, and go red for a loop that returns on resp.Code without reading it. They do not prove the order: code that called result() first, then processEAPMessage, then returned that verdict would write the same lines and stay green, although the claims and failure messages say 'before'. The code complies: authenticateEAPWith calls processEAPMessage before it reads resp.Code. Repair: in both tests, assert that the notification or decode error appears in the log before 'RADIUS admin auth accepted', which result() writes.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRadiusAdminEapProcessesAnUnparseableEAPMessageBeforeTheCode`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L262) | unit/verify | mutant, verified |
| positive | [`TestRadiusAdminEapProcessesTheEAPMessageBeforeTheCode`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L232) | unit/verify | mutant, verified |

### [`RFC3579-2.6.5-1`](#rfc3579-2.6.5-1)

Reply-Message attribute(s) MUST NOT be included in any RADIUS message containing an EAP-Message attribute. (§2.6.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC3579-2.6.5-1, so there is no linked test.

### [`RFC3579-3-1`](#rfc3579-3-1)

either NAS-Identifier, NAS-IP-Address or NAS-IPv6-Address attributes MUST be included. (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-24 after commit be76d27791 moved NAS-IP-Address binding from ExtractedConfig.SourceAddress to per-server Server.SourceAddress (client.go::packetForServer) and updated TestRadiusAdminEapAccessRequestNamesTheNAS to bind 127.0.0.1 via Server.SourceAddress. RFC 3579 Section 3: "either NAS-Identifier, NAS-IP-Address or NAS-IPv6-Address attributes MUST be included." Positives read every Access-Request of a multi-round EAP-MSCHAPv2 exchange off the loopback wire: TestRadiusAdminEapAccessRequestNamesTheNAS pins both NAS-Identifier and NAS-IP-Address (127.0.0.1) on every packet; TestRadiusAdminEapNamesTheNASWithoutASourceAddress pins absent NAS-IP-Address and present NAS-Identifier on every packet when Server.SourceAddress is unset. Negative TestRadiusAdminEapWithNoNASIdentityIsNotSent constructs an authenticator with empty nasID and no source address and asserts Authenticate fails naming "no NAS identity" with zero packets received. Caveats noted: (1) hasConcreteIPv4Server in authenticator.go checks whether any configured server has a concrete IPv4 source rather than the selected target server (latent bug if a direct caller ever passes empty nasID with mixed auto and concrete servers; unreachable via aaa.go, which always sets nasID to hostname or "radius"); (2) TestRadiusAdminEapNamesTheNASWithoutASourceAddress leaves SourceAddress unset rather than explicit "auto" (source_per_server_test.go checks auto untagged); (3) existing discrimination records for this ID are panic reverts on radiusAuthenticator.request rather than targeted assertion breaks.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRadiusAdminEapWithNoNASIdentityIsNotSent`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L588) | unit/verify | mutant, verified |
| positive | [`TestRadiusAdminEapAccessRequestNamesTheNAS`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L294) | unit/verify | mutant, verified |
| positive | [`TestRadiusAdminEapNamesTheNASWithoutASourceAddress`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L335) | unit/verify | mutant, verified |

### [`RFC3579-3.1-1`](#rfc3579-3.1-1)

If multiple EAP-Message attributes are contained within an Access-Request or Access-Challenge packet, they MUST be in order and they MUST be consecutive attributes in the Access-Request or Access-Challenge packet. (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-10-28 after BlastRADIUS moved the Message-Authenticator out of eapCredential into encodeRequest (insertMessageAuthenticatorFirst, placed before every other attribute, so it can never land inside the run). TestEAPMessageKeepsTheRunConsecutive: eapMessageValues requires each EAP-Message index to be first+count (red on any interleaving), three values for 600 octets, State the only other attribute and after the run. Split at 253 in order (join reproduces the packet) and receive-side concatenation around foreign attributes unchanged. Discrimination record re-taken on appendEAPMessage.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPMessageKeepsTheRunConsecutive`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_eap_test.go#L95) | unit/verify | mutant, verified |
| positive | [`TestEAPMessageConcatenatesOnTheWayIn`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_eap_test.go#L135) | unit/verify | mutant, verified |
| positive | [`TestEAPMessageSplitsAtTheAttributeLimit`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_eap_test.go#L51) | unit/verify | mutant, verified |

### [`RFC3579-3.1-2`](#rfc3579-3.1-2)

Multiple EAP packets MUST NOT be encoded within EAP-Message attributes contained within a single Access-Challenge, Access-Accept, Access-Reject or Access-Request packet. (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. every sent Access-Request's EAP Length equals the whole run's octets, so a second packet riding along goes red; decoder refuses two separated runs in an Access-Challenge

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPMessageRefusesASecondRun`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_eap_test.go#L166) | unit/verify | mutant, verified |
| positive | [`TestRadiusAdminEapOneEAPPacketPerRadiusPacket`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L583) | unit/verify | mutant, verified |

### [`RFC3579-3.1-3`](#rfc3579-3.1-3)

Therefore the Message-Authenticator attribute MUST be used to protect all Access-Request, Access-Challenge, Access-Accept, and Access-Reject packets containing an EAP-Message attribute. (§3.1, restated §3.2, §3.3 Note 1 and §4.3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-10-28; negative renamed TestEAPRequestWithoutMessageAuthenticatorIsSigned. Forbidden: an EAP-bearing Access-Request on the wire without Message-Authenticator. encodeRequest now inserts it itself: the test builds an EAP request with none and requires it at offset HeaderLen+2 with a non-zero HMAC (red if insertMessageAuthenticatorFirst is skipped; revert recorded), and refuses a caller-supplied second one. Positive TestRadiusAdminEapAccessRequestIsSignedAndCarriesEAPMessage has the mock server verify the HMAC. Ze sends only Access-Requests, so the Challenge/Accept/Reject clauses bind the server; Ze's receive side discards an unsigned EAP answer (RFC3579 3.1 verdict path).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPRequestWithoutMessageAuthenticatorIsSigned`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L767) | unit/verify | mutant, verified |
| positive | [`TestRadiusAdminEapAccessRequestIsSignedAndCarriesEAPMessage`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L402) | unit/verify | mutant, verified |

### [`RFC3579-3.1-4`](#rfc3579-3.1-4)

A NAS supporting the EAP-Message attribute MUST calculate the correct value of the Message-Authenticator and MUST silently discard the packet if it does not match the value sent. (§3.1, restated for any RADIUS client receiving an Access-Accept, Access-Reject or Access-Challenge at §3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged by reading because the helper buildSignedReply changed; no break was observed. It now corrupts the Message-Authenticator before it computes the Response Authenticator, so the forged reply passes VerifyResponseAuth and only verifyResponseMessageAuthenticator can discard it. Before, the Response Authenticator was wrong too and was judged first, so the earlier enforced verdict rested on a negative that did not isolate this rule. In TestRadiusAdminEapDiscardsUnauthenticatedChallenge the first challenge is honest and the forged reply is the concluding Access-Accept, not a challenge as the test name says. If it were accepted, the login would end as ErrAuthRejected, because it carries no Filter-Id, and the NotErrorIs assertion goes red; the request count shows the retransmission. Positive: a verified challenge is answered with a different second request and the login succeeds. Limit: no forged Access-Challenge or Access-Reject is driven here; one code path judges all three codes.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRadiusAdminEapDiscardsUnauthenticatedChallenge`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L511) | unit/verify | mutant, verified |
| positive | [`TestRadiusAdminEapVerifiedChallengeIsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L934) | unit/verify | mutant, verified |

### [`RFC3579-3.2-1`](#rfc3579-3.2-1)

When present in an Access-Request packet, Message-Authenticator is an HMAC-MD5 [RFC2104] hash of the entire Access-Request packet, including Type, ID, Length and Authenticator, using the shared secret as the key, as follows. Message-Authenticator = HMAC-MD5 (Type, Identifier, Length, Request Authenticator, Attributes) When the message integrity check is calculated the signature string should be considered to be sixteen octets of zero. (§3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. SignMessageAuthenticator matches an openssl HMAC-MD5 vector over the Access-Request, and a 0xff placeholder yields the same digest, so the field hashes as sixteen zero octets

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSignMessageAuthenticatorZeroesTheSignatureField`](https://github.com/ze-software/ze/blob/main/internal/component/radius/packet_test.go#L473) | unit/verify | mutant, verified |
| positive | [`TestSignMessageAuthenticatorMatchesRFC3579`](https://github.com/ze-software/ze/blob/main/internal/component/radius/packet_test.go#L439) | unit/verify | mutant, verified |

### [`RFC3579-3.3-1`](#rfc3579-3.3-1)

The EAP-Message and Message-Authenticator attributes specified in this document MUST NOT be present in an Accounting-Request. (§3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. encodeRequest refuses an Accounting-Request carrying EAP-Message or Message-Authenticator, and the control without either encodes

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestAccountingRequestRefusesEAPAttributes`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L723) | unit/verify | mutant, verified |
| positive | [`TestAccountingRequestRefusesEAPAttributes`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L726) | unit/verify | mutant, verified |

### [`RFC3579-3.3-2`](#rfc3579-3.3-2)

An Access-Request that contains either a User-Password or CHAP-Password or ARAP-Password or one or more EAP-Message attributes MUST NOT contain more than one type of those four attributes. (§3.3 Note 1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-10-28 after BlastRADIUS: the two encodeRequest tests no longer pass a Message-Authenticator placeholder because encodeRequest adds one to every Access-Request. TestAccessRequestRefusesTwoCredentialTypes still drives all six pairs of User-Password, CHAP-Password, ARAP-Password, EAP-Message and requires an error naming both types and zero octets; TestRFC3579EachCredentialTypeAloneEncodes encodes each alone, so the refusal is the pair's; TestRFC3579ARAPBesideEAPIsRefusedAtExchange shows no datagram reaches the server. Producer client.go oneCredentialType via encodeRequest.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestAccessRequestRefusesTwoCredentialTypes`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L977) | unit/verify | mutant, verified |
| negative | [`TestRFC3579ARAPBesideEAPIsRefusedAtExchange`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_credential_types_test.go#L25) | unit/verify | mutant, verified |
| positive | [`TestRFC3579EachCredentialTypeAloneEncodes`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L1043) | unit/verify | mutant, verified |
| positive | [`TestRadiusAdminEapAccessRequestIsSignedAndCarriesEAPMessage`](https://github.com/ze-software/ze/blob/main/internal/component/radius/authenticator_eap_test.go#L406) | unit/verify | mutant, verified |

### [`RFC3579-4.2-1`](#rfc3579-4.2-1)

Where RADIUS is run over IPsec ESP with a non-null transform, the secret shared between the NAS and the RADIUS server MAY NOT be configured. In this case, a shared secret of zero length MUST be assumed. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC3579-4.2-1, so there is no linked test.

### [`RFC3579-4.2-2`](#rfc3579-4.2-2)

When IPsec ESP is used with RADIUS, per-packet authentication, integrity and replay protection MUST be used. 3DES-CBC MUST be supported as an encryption transform (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC3579-4.2-2, so there is no linked test.

### [`RFC3579-4.2-3`](#rfc3579-4.2-3)

HMAC-SHA1-96 MUST be supported as an authentication transform. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC3579-4.2-3, so there is no linked test.

### [`RFC3579-4.3.4-1`](#rfc3579-4.3.4-1)

Where RADIUS shared secrets are configured, the RADIUS shared secret used by a NAS supporting EAP MUST NOT be reused by a NAS utilizing the User-Password attribute, since improper shared secret hygiene could lead to compromise of hidden attributes. (§4.3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC3579-4.3.4-1, so there is no linked test.

### [`RFC3579-4.3.6-1`](#rfc3579-4.3.6-1)

Should the NAS not be able to negotiate EAP, or should the EAP-Request sent by the NAS be of a different EAP type than what is expected, the authenticating peer MUST disconnect. (§4.3.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC3579-4.3.6-1, so there is no linked test.

### [`RFC3579-4.3.6-2`](#rfc3579-4.3.6-2)

An authenticating peer expecting EAP to be negotiated for a session MUST NOT negotiate a weaker method, such as CHAP or PAP. (§4.3.6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-23 by reading, no mutant run by the auditor. TestRadiusAdminEapNeverSendsAPasswordCredential requires EAP-Message and neither User-Password nor CHAP-Password on every request of a successful eap-mschapv2 login. TestRadiusAdminEapDoesNotDowngradeAfterARejection requires the same on every request the server received after an Access-Reject, which is also what Section 4.3.6 makes a server without EAP answer, so a PAP or CHAP retry is captured and goes red. AuthenticateWith returns the result of authenticateEAPWith with no fallback. Limit: a retry with a weaker method after an EAP error that is not a rejection, such as a server offering another EAP type, has no tagged case; by reading there is no such retry in the RADIUS client. The next AAA method after such an error is recorded under the gap RFC3579-4.3.6-1.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRadiusAdminEapDoesNotDowngradeAfterARejection`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L523) | unit/verify | mutant, verified |
| positive | [`TestRadiusAdminEapNeverSendsAPasswordCredential`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L491) | unit/verify | mutant, verified |

### [`RFC3579-4.3.6-3`](#rfc3579-4.3.6-3)

In such cases, if any peers of the NAS MUST do EAP, then the NAS MUST attempt to negotiate EAP for every session. (§4.3.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC3579-4.3.6-3, so there is no linked test.

### [`RFC3579-4.3.6-4`](#rfc3579-4.3.6-4)

The authenticating peer MUST refuse to renegotiate authentication, even if the renegotiation is from CHAP to EAP. (§4.3.6, restated in the same section for an EAP-capable peer)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC3579-4.3.6-4, so there is no linked test.

### [`RFC3579-4.3.6-5`](#rfc3579-4.3.6-5)

If EAP is negotiated but is not supported by the RADIUS proxy or server, then the server or proxy MUST respond with an Access-Reject. In these cases, a PPP NAS MUST send an LCP-Terminate and disconnect the peer. (§4.3.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC3579-4.3.6-5, so there is no linked test.

### [`RFC3579-3-2`](#rfc3579-3-2)

The NAS-Port or NAS-Port-Id attributes SHOULD be included by the NAS in Access-Request packets (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-23 by reading, no mutant run by the auditor. RFC 3579 Section 3: "The NAS-Port or NAS-Port-Id attributes SHOULD be included by the NAS in Access-Request packets". (*radiusAuthenticator).request, named exchange until now, appends NAS-Port-Id from AuthRequest.Service for PAP, CHAP and EAP. The test bodies and the .ci are unchanged; two tag claims and the code now name request. TestRadiusAdminEapAccessRequestNamesThePort reads every Access-Request of an ssh and a web EAP login off the wire and compares the text, so a dropped append or a fixed port goes red; the PAP test does the same for ssh, and aaa-radius-admin.ci shows the mock server reading nas-port-id=ssh from a real SSH login. The four login services that reach RADIUS each pass a name: ssh, web, gnmi and looking-glass. The negative (no channel, no attribute) tests RFC 2865 Section 5 more than this SHOULD; its value is catching a fixed port. Outside this verdict: checkServer (silent_server.go) sends a PAP Access-Request with neither attribute to a server that is down; it carries no EAP-Message, so this document's scope does not reach it, and no test covers it. The recorded breaks replace the whole function body, so they fail the login and do not isolate the attribute.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRadiusAdminEapAccessRequestNamesThePort`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L629) | unit/verify | mutant, verified |
| positive | [`TestRadiusAdminEapAccessRequestNamesThePort`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L625) | unit/verify | mutant, verified |
| positive | [`TestRadiusAdminPapAccessRequestNamesThePort`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_nas_obligations_test.go#L664) | unit/verify | mutant, verified |
| positive | [`aaa-radius-admin.ci`](https://github.com/ze-software/ze/blob/main/test/plugin/aaa-radius-admin.ci#L5) | functional/verify | revert, verified |

### [`RFC3579-3.1-6`](#rfc3579-3.1-6)

Access-Challenge, Access-Accept, or Access-Reject packets including EAP-Message attribute(s) without a Message-Authenticator attribute SHOULD be silently discarded by the NAS. (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRadiusDiscardsEAPAnswerWithoutMessageAuthenticator`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc3579_client_test.go#L78) | unit/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-27 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc3579.txt |
| Source fingerprint | af4e5a944b99ad93 |
| Record | standards/rfc/extraction/rfc3579.json |
| Mapped sentences | 30 |
| Declined as scope | 26 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | skipped (front-matter) | Title block, Status of this Memo, copyright notice, Abstract and table of contents. The Abstract says what the memo adds to RADIUS and binds no speaker. |
| `1` | Introduction | 3 | reviewed | Introduction. States what RADIUS and EAP are, and carries the RFC 2865 rule that a NAS must not implement the attributes for a service it cannot offer, in its EAP form. |
| `1.1` | Specification of Requirements | 0 | reviewed | Specification of Requirements. The RFC 2119 key-words paragraph. No obligation of its own. |
| `1.2` | Terminology | 2 | reviewed | Terminology. Defines authenticator, peer, authentication server, silently discard, displayable message, NAS, service and session. Two of those definitions carry obligations, sites 1.2:1 and 1.2:2; 'silently discard' carries two SHOULDs captured as RFC3579-1.2-3. |
| `2` | RADIUS Support for EAP | 0 | reviewed | RADIUS Support for EAP. Says why the pass-through architecture exists and that a NAS may mix local authentication with pass-through, which is the MAY captured as RFC3579-2-1. |
| `2.1` | Protocol Overview | 8 | reviewed | Protocol Overview. The conversation itself: who sends the first EAP-Request, how the NAS encapsulates a Response, what ends the conversation, EAP-Start, and the User-Name copying rule that lets a non-EAP-aware proxy forward the request. |
| `2.2` | Invalid Packets | 3 | reviewed | Invalid Packets. The NAS header validation, the Error-Cause 202 branch, and the RADIUS server's fatal and non-fatal error handling. The DoS advice at the end is written as 'it is advisable' and 'is recommended' in lower case, and binds nobody. |
| `2.3` | Retransmission | 0 | reviewed | Retransmission. Describes how Session-Timeout in an Access-Challenge sets the EAP retransmission timer for that one EAP-Request. Indicative prose, no obligation. |
| `2.4` | Fragmentation | 1 | reviewed | Fragmentation. One obligation, on the RADIUS server, not to exceed a Framed-MTU the NAS supplied. The NAS half is written as 'may be included'. |
| `2.5` | Alternative Uses | 1 | reviewed | Alternative Uses. RADIUS-encapsulated EAP between a RADIUS server and a security server. One obligation, on the RADIUS server. |
| `2.6` | Usage Guidelines | 0 | reviewed | Usage Guidelines. A heading over 2.6.1 to 2.6.5 with no body text of its own. |
| `2.6.1` | Identifier Space | 1 | reviewed | Identifier Space. One obligation, on RADIUS server implementations, to keep the EAP Identifier spaces of distinct sessions apart. |
| `2.6.2` | Role Reversal | 1 | reviewed | Role Reversal. Says role reversal is not supported, with the obligation on the RADIUS server to reject an Access-Request encapsulating an EAP-Request, and a SHOULD on the same actor about the Nak it includes. |
| `2.6.3` | Conflicting Messages | 3 | reviewed | Conflicting Messages. Three NAS obligations, all captured, plus the SHOULD list of combinations a RADIUS server is told not to send. |
| `2.6.4` | Priority | 1 | reviewed | Priority. One NAS obligation about the order in which attributes and the Accept/Reject indication are processed. |
| `2.6.5` | Displayable Messages | 2 | reviewed | Displayable Messages. The RADIUS server's encapsulation obligation, the exclusion of Reply-Message from any EAP-bearing message, and the NAS SHOULD to discard a Reply-Message rather than translate it. |
| `3` | Attributes | 2 | reviewed | Attributes. The NAS identification attributes an Access-Request carries, and the RADIUS server's obligation to echo User-Name. |
| `3.1` | EAP-Message | 6 | reviewed | EAP-Message. The attribute format, the ordering and single-EAP-packet rules, the Message-Authenticator protection rule, and the calculate-and-discard obligations on each of the two roles. |
| `3.2` | Message-Authenticator | 3 | reviewed | Message-Authenticator. The attribute format and the HMAC-MD5 construction. The construction itself is written without an RFC 2119 keyword, so the site scan does not see it, and it is declared here as an unsourced id: 'MUST calculate the correct value' at sites 3.1:4 and 3.1:6 has no meaning without the formula this section states. The response-side paragraph, 'For Access-Challenge, Access-Accept, and Access-Reject packets, the Message-Authenticator is calculated as follows' through 'The Message-Authenticator is calculated and inserted in the packet before the Response Authenticator is calculated.', binds whoever writes those three packets, the RADIUS server: ze writes none of them (the admin and L2TP paths only send Access-Requests, and the CoA listener's reply, (*coaListener).sendResponse in internal/component/l2tp/plugins/authradius/coa.go, carries no Message-Authenticator). The client's side of that formula, recomputing it over a received reply with the Request Authenticator in place, is RFC3579-3.1-4. The narrowing audit of 2026-09-28 called the ordering sentence dropped from RFC3579-3.2-1; it is recorded here and not added to that row, because no Ze producer performs it. |
| `3.3` | Table of Attributes | 4 | reviewed | Table of Attributes. One obligation in the body, that neither attribute appears in an Accounting-Request. The table rows, its three notes and its legend follow in this section: Note 1 carries two obligations and the legend carries none. |
| `4` | Security Considerations | 0 | reviewed | Security Considerations. A heading over 4.1 to 4.3 with no body text of its own. |
| `4.1` | Security Requirements | 0 | reviewed | Security Requirements. The ten-item threat list and the statement that confidentiality, data origin authentication, integrity and replay protection are needed. Written in indicative prose with no keyword. |
| `4.2` | Security Protocol | 4 | reviewed | Security Protocol. The IPsec profile for RADIUS: the transforms that must be supported, the zero-length shared secret where ESP with a non-null transform carries the traffic, and the IKE mode and identity payload advice. |
| `4.3` | Security Issues | 0 | reviewed | Security Issues. A heading and the list of the ten vulnerabilities 4.3.1 to 4.3.10 expand. |
| `4.3.1` | Privacy Issues | 0 | reviewed | Privacy Issues. One SHOULD, to protect RADIUS with IPsec ESP, restating Section 4.2's advice. |
| `4.3.2` | Spoofing and Hijacking | 1 | reviewed | Spoofing and Hijacking. The SHOULD to use Message-Authenticator in an Access-Request with no User-Password, captured as RFC3579-4.3.2-1, and the restatement of the Section 3.1 protection rule. |
| `4.3.3` | Dictionary Attacks | 0 | reviewed | Dictionary Attacks. Quotes RFC 2865's shared-secret advice and recommends IPsec ESP. The quoted SHOULD belongs to RFC 2865. |
| `4.3.4` | Known Plaintext Attacks | 1 | reviewed | Known Plaintext Attacks. Explains the User-Password keystream reuse problem and states one obligation, that an EAP NAS's shared secret is not reused by a NAS using User-Password. |
| `4.3.5` | Replay Attacks | 0 | reviewed | Replay Attacks. Describes what RADIUS does and does not give for replay protection. Indicative prose, no obligation. |
| `4.3.6` | Negotiation Attacks | 8 | reviewed | Negotiation Attacks. The downgrade rules: what the authenticating peer must do when EAP was expected, what the NAS must attempt, and what the RADIUS server or proxy must answer. |
| `4.3.7` | Impersonation | 1 | reviewed | Impersonation. Quotes RFC 2865 Section 3 on choosing the shared secret by source address, and states SHOULDs on RADIUS proxies. Ze is neither the RADIUS server nor a proxy. |
| `4.3.8` | Man in the Middle Attacks | 0 | reviewed | Man in the Middle Attacks. One SHOULD, that EAP methods incorporate their own per-packet integrity protection. That obligation is on the EAP method, which RFC 3748 and the method's own RFC govern. |
| `4.3.9` | Separation of Authenticator and Authentication Server | 0 | reviewed | Separation of Authenticator and Authentication Server. Explains what mutual authentication means when the two are on different hosts, and that the MSK must reach the authenticator. The key transport mechanism is stated to be out of scope for this document. |
| `4.3.10` | Multiple Databases | 0 | reviewed | Multiple Databases. Recommends consolidating the security server's and the RADIUS server's user stores. No obligation, and the actor is the deployment. |
| `5` | IANA Considerations | 0 | skipped (iana) | IANA Considerations. 'This specification does not create any new registries, or define any new RADIUS attributes or values.' |
| `6` | References | 0 | skipped (references) | References. A heading over 6.1 and 6.2. |
| `6.1` | not stated | 0 | skipped (references) | Normative References: RFC 1321, 2104, 2119, 2279, 2284, 2401, 2406, 2409, 2486, 2865, 2988, 3162, 3280 and 3576. |
| `6.2` | not stated | 0 | skipped (references) | Informative References, and the non-RFC citations IEEE802, IEEE8021X, MD5Attack, Masters and NASREQ. |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `1:1` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | The sentence opens 'As noted in [RFC2865]' and restates RFC 2865 Section 1.1. The obligation belongs to RFC 2865, whose summary carries it as RFC2865-1.1-1. | As noted in [RFC2865], a Network Access Server (NAS) that does not implement a given service MUST NOT implement the RADIUS attributes for that service. |
| `2.1:1` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS authentication server. Ze never acts as one: NewClient (internal/component/radius/client.go) binds an ephemeral UDP socket with no service port, and (*Client).readLoop dispatches a datagram only against a waiter that (*Client).Exchange registered for one of ze's own outstanding requests, so no Access-Request receive path exists in the tree. If ze ran a RADIUS server the listener would live beside that producer. The sentence names 'a RADIUS server compliant with this specification and wishing to authenticate with EAP' as the actor. | On receiving a valid Access-Request packet containing EAP-Message attribute(s), a RADIUS server compliant with this specification and wishing to authenticate with EAP MUST respond with an Access-Challenge packet containing EAP-Message attribute(s). |
| `2.1:2` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS authentication server. Ze never acts as one: NewClient (internal/component/radius/client.go) binds an ephemeral UDP socket with no service port, and (*Client).readLoop dispatches a datagram only against a waiter that (*Client).Exchange registered for one of ze's own outstanding requests, so no Access-Request receive path exists in the tree. If ze ran a RADIUS server the listener would live beside that producer. The actor is the RADIUS server that does not support EAP. | If the RADIUS server does not support EAP or does not wish to authenticate with EAP, it MUST respond with an Access-Reject. |
| `2.1:6` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS authentication server. Ze never acts as one: NewClient (internal/component/radius/client.go) binds an ephemeral UDP socket with no service port, and (*Client).readLoop dispatches a datagram only against a waiter that (*Client).Exchange registered for one of ze's own outstanding requests, so no Access-Request receive path exists in the tree. If ze ran a RADIUS server the listener would live beside that producer. The actor is 'the local RADIUS server' deciding a realm from the peer identity. | If the realm is determined based on the peer identity, the local RADIUS server MUST respond with a RADIUS Access-Challenge including an EAP-Message attribute encapsulating an EAP-Request/Identity packet. |
| `2.1:7` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS authentication server. Ze never acts as one: NewClient (internal/component/radius/client.go) binds an ephemeral UDP socket with no service port, and (*Client).readLoop dispatches a datagram only against a waiter that (*Client).Exchange registered for one of ze's own outstanding requests, so no Access-Request receive path exists in the tree. If ze ran a RADIUS server the listener would live beside that producer. The Access-Reject is sent by the RADIUS server that does not support the EAP-Message attribute. The NAS half of the same paragraph, denying access on that reject, is site 2.1:8. | If an Access-Request is sent to a RADIUS server which does not support the EAP-Message attribute, then an Access-Reject MUST be sent in response. |
| `2.1:8` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Restates site 2.1:3, 'Reception of a RADIUS Access-Reject packet MUST result in the NAS denying access to the authenticating peer', for the particular reject an EAP-incapable server sends. It adds no obligation RFC3579-2.1-1 does not already carry. | On receiving an Access-Reject, the NAS MUST deny access to the authenticating peer. |
| `2.2:2` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS authentication server. Ze never acts as one: NewClient (internal/component/radius/client.go) binds an ephemeral UDP socket with no service port, and (*Client).readLoop dispatches a datagram only against a waiter that (*Client).Exchange registered for one of ze's own outstanding requests, so no Access-Request receive path exists in the tree. If ze ran a RADIUS server the listener would live beside that producer. The actor is 'A RADIUS server determining that a fatal error has occurred'. | A RADIUS server determining that a fatal error has occurred MUST send an Access-Reject containing an EAP-Message attribute encapsulating EAP-Failure. |
| `2.4:1` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS authentication server. Ze never acts as one: NewClient (internal/component/radius/client.go) binds an ephemeral UDP socket with no service port, and (*Client).readLoop dispatches a datagram only against a waiter that (*Client).Exchange registered for one of ze's own outstanding requests, so no Access-Request receive path exists in the tree. If ze ran a RADIUS server the listener would live beside that producer. The actor is 'A RADIUS server having received a Framed-MTU attribute'. The NAS half of Section 2.4, supplying Framed-MTU, is written as 'may be included' and states no obligation. | A RADIUS server having received a Framed-MTU attribute in an Access-Request packet MUST NOT send any subsequent packet in this EAP conversation containing EAP-Message attributes whose values, when concatenated, exceed the length specified by the Framed-MTU value, taking the link type (specified by the NAS-Port-Type attribute) into account. |
| `2.5:1` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS authentication server. Ze never acts as one: NewClient (internal/component/radius/client.go) binds an ephemeral UDP socket with no service port, and (*Client).readLoop dispatches a datagram only against a waiter that (*Client).Exchange registered for one of ze's own outstanding requests, so no Access-Request receive path exists in the tree. If ze ran a RADIUS server the listener would live beside that producer. Section 2.5 describes a RADIUS server talking to a security server, and the actor is the RADIUS server adding the missing Access-Accept attributes. | This means that the RADIUS server MUST add these attributes prior to sending an Access-Accept message to the NAS. |
| `2.6.1:1` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS authentication server. Ze never acts as one: NewClient (internal/component/radius/client.go) binds an ephemeral UDP socket with no service port, and (*Client).readLoop dispatches a datagram only against a waiter that (*Client).Exchange registered for one of ze's own outstanding requests, so no Access-Request receive path exists in the tree. If ze ran a RADIUS server the listener would live beside that producer. The actor is 'RADIUS server implementations' keeping EAP Identifier spaces apart per session. | RADIUS server implementations MUST be able to distinguish between EAP packets with the same Identifier existing within distinct sessions, originating on the same NAS. |
| `2.6.2:1` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS authentication server. Ze never acts as one: NewClient (internal/component/radius/client.go) binds an ephemeral UDP socket with no service port, and (*Client).readLoop dispatches a datagram only against a waiter that (*Client).Exchange registered for one of ze's own outstanding requests, so no Access-Request receive path exists in the tree. If ze ran a RADIUS server the listener would live beside that producer. The actor is the RADIUS server refusing a role-reversed Access-Request that encapsulates an EAP-Request. | A RADIUS server MUST respond to an Access-Request encapsulating an EAP-Request with an Access-Reject. |
| `2.6.5:1` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS authentication server. Ze never acts as one: NewClient (internal/component/radius/client.go) binds an ephemeral UDP socket with no service port, and (*Client).readLoop dispatches a datagram only against a waiter that (*Client).Exchange registered for one of ze's own outstanding requests, so no Access-Request receive path exists in the tree. If ze ran a RADIUS server the listener would live beside that producer. The actor is the RADIUS server sending a displayable message to a NAS. | When sending a displayable message to a NAS during an EAP conversation, the RADIUS server MUST encapsulate displayable messages within EAP-Message/EAP-Request/Notification attribute(s). |
| `3:2` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS authentication server. Ze never acts as one: NewClient (internal/component/radius/client.go) binds an ephemeral UDP socket with no service port, and (*Client).readLoop dispatches a datagram only against a waiter that (*Client).Exchange registered for one of ze's own outstanding requests, so no Access-Request receive path exists in the tree. If ze ran a RADIUS server the listener would live beside that producer. The actor is the RADIUS server echoing User-Name into its Access-Accept. | In order to permit forwarding of the Access-Reply by EAP-unaware proxies, if a User-Name attribute was included in an Access-Request, the RADIUS server MUST include the User-Name attribute in subsequent Access-Accept packets. |
| `3.1:4` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS authentication server. Ze never acts as one: NewClient (internal/component/radius/client.go) binds an ephemeral UDP socket with no service port, and (*Client).readLoop dispatches a datagram only against a waiter that (*Client).Exchange registered for one of ze's own outstanding requests, so no Access-Request receive path exists in the tree. If ze ran a RADIUS server the listener would live beside that producer. The actor is 'A RADIUS server supporting the EAP-Message attribute'. The NAS form of the same check is site 3.1:6. | A RADIUS server supporting the EAP-Message attribute MUST calculate the correct value of the Message-Authenticator and MUST silently discard the packet if it does not match the value sent. |
| `3.1:5` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS authentication server. Ze never acts as one: NewClient (internal/component/radius/client.go) binds an ephemeral UDP socket with no service port, and (*Client).readLoop dispatches a datagram only against a waiter that (*Client).Exchange registered for one of ze's own outstanding requests, so no Access-Request receive path exists in the tree. If ze ran a RADIUS server the listener would live beside that producer. The actor is 'A RADIUS server not supporting the EAP-Message attribute'. | A RADIUS server not supporting the EAP-Message attribute MUST return an Access-Reject if it receives an Access-Request containing an EAP-Message attribute. |
| `3.2:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Restates site 3.1:3 from the Message-Authenticator side: the attribute is mandatory in any of the four packet types that includes an EAP-Message. It adds no obligation RFC3579-3.1-3 does not already carry. | It MUST be used in any Access-Request, Access-Accept, Access-Reject or Access-Challenge that includes an EAP-Message attribute. |
| `3.2:2` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS authentication server. Ze never acts as one: NewClient (internal/component/radius/client.go) binds an ephemeral UDP socket with no service port, and (*Client).readLoop dispatches a datagram only against a waiter that (*Client).Exchange registered for one of ze's own outstanding requests, so no Access-Request receive path exists in the tree. If ze ran a RADIUS server the listener would live beside that producer. The actor is 'A RADIUS server receiving an Access-Request with a Message-Authenticator attribute present'. | A RADIUS server receiving an Access-Request with a Message-Authenticator attribute present MUST calculate the correct value of the Message-Authenticator and silently discard the packet if it does not match the value sent. |
| `3.2:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Restates site 3.1:6 for a RADIUS client rather than for a NAS supporting EAP-Message: recompute the Message-Authenticator of a received Access-Accept, Access-Reject or Access-Challenge and silently discard on a mismatch. One behaviour, one code path in ze (verifyResponseMessageAuthenticator), so it maps to the same requirement. | A RADIUS client receiving an Access-Accept, Access-Reject or Access-Challenge with a Message-Authenticator attribute present MUST calculate the correct value of the Message-Authenticator and silently discard the packet if it does not match the value sent. |
| `3.3:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Note 1 restates site 3.1:3, 'If any packet type contains an EAP-Message attribute it MUST also contain a Message-Authenticator'. It adds no obligation RFC3579-3.1-3 does not already carry. | If any packet type contains an EAP-Message attribute it MUST also contain a Message-Authenticator. |
| `3.3:4` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | The legend of the Section 3.3 table, defining what the cells 0, 0+, 0-1, 1 and 1+ mean. The keywords describe the notation, not a speaker's behaviour; the obligations the table expresses are carried by Note 1 and by the attribute sections. | 0 This attribute MUST NOT be present. 0+ Zero or more instances of this attribute MAY be present. 0-1 Zero or one instance of this attribute MAY be present. 1 Exactly one instance of this attribute MUST be present. 1+ One or more of these attributes MUST be present. |
| `4.2:2` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS authentication server. Ze never acts as one: NewClient (internal/component/radius/client.go) binds an ephemeral UDP socket with no service port, and (*Client).readLoop dispatches a datagram only against a waiter that (*Client).Exchange registered for one of ze's own outstanding requests, so no Access-Request receive path exists in the tree. If ze ran a RADIUS server the listener would live beside that producer. The actor is 'a RADIUS server that cannot know whether incoming traffic is IPsec-protected'. The client-side half of the same paragraph is site 4.2:1. | However, a RADIUS server that cannot know whether incoming traffic is IPsec-protected MUST be configured with a non-null RADIUS shared secret. |
| `4.3.2:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The Security Issues restatement of site 3.1:3, 'the Message-Authenticator attribute MUST be used in all RADIUS packets containing an EAP-Message attribute'. It adds no obligation RFC3579-3.1-3 does not already carry. | To provide stronger security, the Message-Authenticator attribute MUST be used in all RADIUS packets containing an EAP-Message attribute. |
| `4.3.6:4` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS authentication server. Ze never acts as one: NewClient (internal/component/radius/client.go) binds an ephemeral UDP socket with no service port, and (*Client).readLoop dispatches a datagram only against a waiter that (*Client).Exchange registered for one of ze's own outstanding requests, so no Access-Request receive path exists in the tree. If ze ran a RADIUS server the listener would live beside that producer. The actor is the RADIUS server answering a CHAP Access-Request where EAP is required. | However, if CHAP has been negotiated but EAP is required, the RADIUS server MUST respond with an Access-Reject, rather than an Access-Challenge/EAP-Message/EAP-Request packet. |
| `4.3.6:6` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS authentication server. Ze never acts as one: NewClient (internal/component/radius/client.go) binds an ephemeral UDP socket with no service port, and (*Client).readLoop dispatches a datagram only against a waiter that (*Client).Exchange registered for one of ze's own outstanding requests, so no Access-Request receive path exists in the tree. If ze ran a RADIUS server the listener would live beside that producer. The actor is 'the server or proxy' that does not support EAP. Ze is neither a RADIUS server nor a RADIUS proxy: it forwards no other party's RADIUS packet. | If EAP is negotiated but is not supported by the RADIUS proxy or server, then the server or proxy MUST respond with an Access-Reject. |
| `4.3.6:8` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Restates site 4.3.6:5 one paragraph later, for an EAP-capable peer rather than for the peer generally. It adds no obligation RFC3579-4.3.6-4 does not already carry. | An EAP-capable authenticating peer MUST refuse to renegotiate the authentication protocol if EAP had initially been negotiated. |
| `4.3.7:1` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | The sentence is the body of a block quotation introduced by '[RFC2865] Section 3 states:'. The obligation belongs to RFC 2865, whose summary is rfc/short/rfc2865.md, and it binds the RADIUS server in any case. | A RADIUS server MUST use the source IP address of the RADIUS UDP packet to decide which shared secret to use, so that RADIUS requests can be proxied. |

## Superseded

No document obsoletes RFC 3579, so its obligations are stated where they were written.
