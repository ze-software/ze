# RFC 5176 - Dynamic Authorization Extensions to Remote Authentication Dial In User Service (RADIUS)

RADIUS CoA and Disconnect Message. Every requirement listed for RFC 5176, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 29 | of 30 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 1 | of 30 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 30 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 30 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 0 | of 30 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Tests shown to detect a fault | 97 | 97 of 103 tests linked to requirements, 6 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 30 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 30 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 30 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 30 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 30 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 30 | of 31 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 30 mandatory requirements: they add up to 30. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | RADIUS CoA and Disconnect Message |
| Automatic checks | Included |
| Requirements | 31 |
| Mandatory requirements (MUST level) | 30 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 103 |
| Tests linked to requirements | 103 |
| Recorded audit verdicts | 29 |
| Fault test records | 97 |
| Summary | `standards/rfc/short/rfc5176.md` |
| Requirement table | `standards/rfc/requirements/rfc5176.md` |
| RFC text | `standards/rfc/full/rfc5176.txt` |

## Automatic checks

Included in automatic checks: RADIUS Dynamic Authorization Extensions (CoA/Disconnect): five MUST-level requirements, all met by ze's Dynamic Authorization Server (internal/component/l2tp/plugins/authradius/coa.go, wired at register.go). 3.5-1 (verify Request Authenticator before processing), 3.5-2 (silently discard invalid authenticators), 3.3-1 (require at least one session-identification attribute), and 3.5-4 (Request Authenticator = MD5 over the RFC 2865 fields) each carry positive+negative tags on the CoA listener and packet tests. 3.5-3 (Response Authenticator per RFC 2865) is {single-polarity: positive}: ze only emits responses, so there is no inbound Response Authenticator to reject.

## Published support status

**Area:** RADIUS CoA and Disconnect Message

**Test verification:** 30 of 30 MUST proven

**Evidence:** unit 30

**Unmet:** -


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 29 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 1 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **30** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (29):** [`RFC5176-3.5-1`](#rfc5176-3.5-1), [`RFC5176-3.3-1`](#rfc5176-3.3-1), [`RFC5176-3.5-4`](#rfc5176-3.5-4), [`RFC5176-2.3-1`](#rfc5176-2.3-1), [`RFC5176-2.3-2`](#rfc5176-2.3-2), [`RFC5176-2.3-3`](#rfc5176-2.3-3), [`RFC5176-2.3-4`](#rfc5176-2.3-4), [`RFC5176-2.3-5`](#rfc5176-2.3-5), [`RFC5176-2.3-6`](#rfc5176-2.3-6), [`RFC5176-2.3-7`](#rfc5176-2.3-7), [`RFC5176-3.1-1`](#rfc5176-3.1-1), [`RFC5176-3.2-1`](#rfc5176-3.2-1), [`RFC5176-3.3-2`](#rfc5176-3.3-2), [`RFC5176-3.4-1`](#rfc5176-3.4-1), [`RFC5176-3.4-2`](#rfc5176-3.4-2), [`RFC5176-3.4-3`](#rfc5176-3.4-3), [`RFC5176-3.5-5`](#rfc5176-3.5-5), [`RFC5176-3.6-1`](#rfc5176-3.6-1), [`RFC5176-6.1-1`](#rfc5176-6.1-1), [`RFC5176-6.3-1`](#rfc5176-6.3-1), [`RFC5176-2.2-1`](#rfc5176-2.2-1), [`RFC5176-3-1`](#rfc5176-3-1), [`RFC5176-3.3-3`](#rfc5176-3.3-3), [`RFC5176-3.5-6`](#rfc5176-3.5-6), [`RFC5176-3.5-7`](#rfc5176-3.5-7), [`RFC5176-3.5-8`](#rfc5176-3.5-8), [`RFC5176-3.5-9`](#rfc5176-3.5-9), [`RFC5176-3.6-2`](#rfc5176-3.6-2), [`RFC5176-6.3-2`](#rfc5176-6.3-2)

**Annotated (including scoped evidence) (1):** [`RFC5176-3.5-3`](#rfc5176-3.5-3)

## Figures

- **MUST bar**: Ze verified 30
- **Overview bar**: Ze MUST verified 30, SHOULD verified 1

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | complete |
| MUST rows | 30 |
| MUST rows kept (the MUST bar) | 30 |
| Ze verified | 30 |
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
| SHOULD / MAY rows | 1 |
| SHOULD verified | 1 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 0 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc5176.json](../../../../../data/rfc/rfc5176.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC5176-3.5-1` | This value is used to authenticate packets between the Dynamic Authorization Client and the Dynamic Authorization Server. (§2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestCoAListenerUnknownSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_listener_test.go#L398). **negative:** `unit/verify` [`TestCoAListenerInvalidAuth`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_listener_test.go#L313) |
| `RFC5176-3.3-1` | The combination of NAS and session identification attributes included in a CoA-Request or Disconnect-Request packet MUST match at least one session in order for a Request to be successful; otherwise a Disconnect-NAK or CoA-NAK MUST be sent. (§3) | MUST | 3 | **positive:** `unit/verify` [`TestCoAIssuedAccountingIdentitySelectsL2TPSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_account_identity_test.go#L108). **positive:** `unit/verify` [`TestCoAWalkSelectsL2TPSessionWithoutAcctSessionID`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_selection_test.go#L27). **positive:** `unit/verify` [`TestDisconnectReplayReturnsCachedResponse`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_listener_test.go#L461). **positive:** `unit/verify` [`TestRFC5176UnmatchedIdentificationIsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_branches_test.go#L125). **negative:** `unit/verify` [`TestCoAOldAccountingIdentityCannotSelectNewIncarnation`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_account_identity_test.go#L38). **negative:** `unit/verify` [`TestCoARegisteredSubscriberAllSelectorsMustMatch`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_owner_apply_test.go#L189). **negative:** `unit/verify` [`TestDisconnectOldAccountingIdentityCannotTerminateNewIncarnation`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_account_identity_test.go#L62). **negative:** `unit/verify` [`TestRFC5176MatchedIdentificationSucceeds`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_branches_test.go#L148). **negative:** `unit/verify` [`TestRFC5176NoSessionIdNotActedOn`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_test.go#L25) |
| `RFC5176-3.5-3` | The Authenticator field in a Response packet (e.g., Disconnect-ACK, Disconnect-NAK, CoA-ACK, or CoA-NAK) is called the Response Authenticator, and contains a one-way MD5 hash calculated over a stream of octets consisting of the Code, Identifier, Length, the Request Authenticator field from the packet being replied to, and the response attributes if any, followed by the shared secret. The resulting 16-octet MD5 hash value is stored in the Authenticator field of the Response packet. (§2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestRFC5176ResponseAuthenticator`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_test.go#L68). **positive:** `unit/verify` [`TestRFC5176ResponseAuthenticatorMatchesAnIndependentMD5`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_branches_test.go#L211). **negative:** no negative test. **{single-polarity}:** the NAS only emits CoA/Disconnect responses and never receives one, so there is no inbound Response Authenticator to reject; correctness is proven by verifying the emitted authenticator against radius.ResponseAuthenticator (internal/component/radius/packet.go:145) |
| `RFC5176-3.5-4` | The Authenticator field MUST be calculated in the same way as is specified for an Accounting-Request in [RFC2866]. (§2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestRFC5176CoARequestAuthenticatorMatchesTheFormula`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc2865_response_auth_test.go#L183). **positive:** `unit/verify` [`TestVerifyCoARequestAuth`](https://github.com/ze-software/ze/blob/main/internal/component/radius/packet_test.go#L353). **negative:** `unit/verify` [`TestRFC5176CoARequestAuthenticatorCoversEveryNamedField`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc2865_response_auth_test.go#L218). **negative:** `unit/verify` [`TestVerifyCoARequestAuth`](https://github.com/ze-software/ze/blob/main/internal/component/radius/packet_test.go#L359) |
| `RFC5176-2.3-1` | Packets received with an invalid Code field MUST be silently discarded. (§2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestRFC5176InvalidCodeDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L157). **negative:** `unit/verify` [`TestRFC5176InvalidCodeDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L160) |
| `RFC5176-2.3-2` | A Dynamic Authorization Server implementing this specification MUST be capable of detecting a duplicate request if it has the same source IP address, source UDP port, and Identifier within a short span of time. (§2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestRFC5176DuplicateIsSameSourcePortAndIdentifier`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L232). **positive:** `unit/verify` [`TestRFC5176DuplicateRequestAnsweredFromCache`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L179). **negative:** `unit/verify` [`TestRFC5176DifferentSourcePortIsNotADuplicate`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L263). **negative:** `unit/verify` [`TestRFC5176DuplicateRequestAnsweredFromCache`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L183). **negative:** `unit/verify` [`TestRFC5176SameTripleNewAuthenticatorIsProcessedAfresh`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L296) |
| `RFC5176-2.3-3` | Octets outside the range of the Length field MUST be treated as padding and ignored on reception. If the packet is shorter than the Length field indicates, it MUST be silently discarded. (§2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestRFC5176LengthFieldGovernsTheOctetsRead`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L357). **negative:** `unit/verify` [`TestRFC5176LengthFieldGovernsTheOctetsRead`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L359) |
| `RFC5176-2.3-4` | The Dynamic Authorization Server MUST use the source IP address of the RADIUS UDP packet to decide which shared secret to use (§2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestRFC5176SharedSecretChosenBySourceAddress`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L410). **negative:** `unit/verify` [`TestRFC5176SharedSecretChosenBySourceAddress`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L413) |
| `RFC5176-2.3-5` | In CoA-Request and Disconnect-Request packets, all attributes MUST be treated as mandatory. If one or more authorization changes specified in a CoA-Request cannot be carried out, the NAS MUST send a CoA-NAK. A NAS MUST respond to a CoA-Request containing one or more unsupported attributes or Attribute values with a CoA-NAK; an Error-Cause Attribute with value 401 (Unsupported Attribute) or 407 (Invalid Attribute Value) MAY be included. A NAS MUST respond to a Disconnect-Request containing one or more unsupported attributes or Attribute values with a Disconnect-NAK; an Error-Cause Attribute with value 401 (Unsupported Attribute) or 407 (Invalid Attribute Value) MAY be included. (§2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestCoAImplementedIdentificationStillApplies`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_identification_test.go#L88). **positive:** `unit/verify` [`TestRFC5176CoAWithAnUnsupportedAttributeValueIsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_branches_test.go#L311). **positive:** `unit/verify` [`TestRFC5176CoAWithOneUnsupportedValueBesideSupportedOnesIsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_values_test.go#L60). **positive:** `unit/verify` [`TestRFC5176DisconnectWithAnUnsupportedValueIsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_values_test.go#L94). **positive:** `unit/verify` [`TestRFC5176UnsupportedAttributeNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L450). **negative:** `unit/verify` [`TestCoAUnappliedAnswersNAK`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_pppoe_coa_test.go#L31). **negative:** `unit/verify` [`TestDynamicAuthorizationRefusesUnimplementedIdentification`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_identification_test.go#L17). **negative:** `unit/verify` [`TestRFC5176RequestWhoseEveryValueIsSupportedIsACKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_values_test.go#L121). **negative:** `unit/verify` [`TestRFC5176UnsupportedAttributeNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L454) |
| `RFC5176-2.3-6` | State changes resulting from a CoA-Request MUST be atomic: if the CoA-Request is successful for all matching sessions, the NAS MUST send a CoA-ACK in reply, and all requested authorization changes MUST be made. If the CoA-Request is unsuccessful for any matching sessions, the NAS MUST send a CoA-NAK in reply, and the requested authorization changes MUST NOT be made for any of the matching sessions. Similarly, a state change MUST NOT occur as a result of a Disconnect-Request that is unsuccessful with respect to any of the matching sessions; a NAS MUST send a Disconnect-NAK in reply if any of the matching sessions cannot be successfully terminated. (§2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestCoAMatchesIssuedAcctSessionID`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_pppoe_coa_test.go#L194). **positive:** `unit/verify` [`TestCoAMixedOwnersApplyBeforeACK`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_atomic_owners_test.go#L94). **positive:** `unit/verify` [`TestRFC5176ChangeThatCannotBeCarriedOutIsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L488). **positive:** `unit/verify` [`TestRFC5176CoANAKMakesNoPartialChange`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_branches_test.go#L251). **positive:** `unit/verify` [`TestRFC5176DisconnectThatCannotTerminateIsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_branches_test.go#L271). **positive:** `unit/verify` [`TestRFC5176SubscriberCoAThatCannotBeCarriedOutWholeMakesNoChange`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_values_test.go#L187). **negative:** `unit/verify` [`TestCoAMixedOwnerFailureRestoresBothControls`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_atomic_owners_test.go#L66). **negative:** `unit/verify` [`TestCoAUnappliedAnswersNAK`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_pppoe_coa_test.go#L35). **negative:** `unit/verify` [`TestPPPoEDisconnectUnremovableAnswersNAK`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_pppoe_coa_test.go#L141). **negative:** `unit/verify` [`TestRFC5176ChangeThatCannotBeCarriedOutIsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L491). **negative:** `unit/verify` [`TestRFC5176DisconnectThatTerminatesIsACKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_branches_test.go#L292). **negative:** `unit/verify` [`TestRFC5176RequestWhoseEveryValueIsSupportedIsACKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_values_test.go#L125) |
| `RFC5176-2.3-7` | A NAS that does not support dynamic authorization changes applying to multiple sessions MUST send a CoA-NAK or Disconnect-NAK in reply; an Error-Cause Attribute with value 508 (Multiple Session Selection Unsupported) SHOULD be included. (§2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestRFC5176CoAMatchingSeveralSessionsIsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_branches_test.go#L89). **positive:** `unit/verify` [`TestRFC5176MultipleMatchingSessionsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L521). **negative:** `unit/verify` [`TestRFC5176CoAMatchingOneSessionIsACKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_branches_test.go#L105). **negative:** `unit/verify` [`TestRFC5176MultipleMatchingSessionsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L524) |
| `RFC5176-3.1-1` | If there are any Proxy-State attributes in a Disconnect-Request or CoA-Request received from the Dynamic Authorization Client, the Dynamic Authorization Server MUST include those Proxy-State attributes in its response to the Dynamic Authorization Client. A forwarding proxy or NAS MUST NOT modify existing Proxy-State, State, or Class attributes present in the packet. The forwarding proxy or NAS MUST treat any Proxy-State attributes already in the packet as opaque data. Its operation MUST NOT depend on the content of Proxy-State attributes added by previous proxies. (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC5176ProxyStateReturnedUnmodified`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L559). **positive:** `unit/verify` [`TestRFC5176StateAndClassUnmodifiedProxyStateOpaque`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_proxy_state_opaque_test.go#L37). **negative:** `unit/verify` [`TestRFC5176ProxyStateContentIsNeverRead`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_proxy_state_opaque_test.go#L144). **negative:** `unit/verify` [`TestRFC5176ProxyStateReturnedUnmodified`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L561) |
| `RFC5176-3.2-1` | A NAS MUST respond to a CoA-Request including a Service-Type Attribute with value "Authorize Only" with a CoA-NAK; a CoA-ACK MUST NOT be sent. If the NAS does not support a Service-Type value of "Authorize Only", then it MUST respond with a CoA-NAK; an Error-Cause Attribute with a value of 405 (Unsupported Service) SHOULD be included. (§3.2) | MUST | 3.2 | **positive:** `unit/verify` [`TestRFC5176ServiceTypeNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L593). **negative:** `unit/verify` [`TestRFC5176ServiceTypeNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L596) |
| `RFC5176-3.3-2` | The State Attribute is available to be sent by the Dynamic Authorization Client to the NAS in a CoA-Request packet and MUST be sent unmodified from the NAS to the Dynamic Authorization Client in a subsequent ACK or NAK packet. (§3.3) | MUST | 3.3 | **positive:** `unit/verify` [`TestRFC5176StateReturnedUnmodified`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L623). **positive:** `unit/verify` [`TestRFC5176StateReturnedUnmodifiedInANAK`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_branches_test.go#L172). **negative:** `unit/verify` [`TestRFC5176NAKForARequestWithoutStateCarriesNone`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_branches_test.go#L195). **negative:** `unit/verify` [`TestRFC5176StateReturnedUnmodified`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L625) |
| `RFC5176-3.4-1` | When the HMAC-MD5 message integrity check is calculated the Request Authenticator field and Message-Authenticator Attribute MUST each be considered to be sixteen octets of zero. (§3.4) | MUST | 3.4 | **positive:** `unit/verify` [`authradius/TestRFC5176MessageAuthenticatorZeroesBothFields`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L652). **positive:** `unit/verify` [`radius/TestRFC5176MessageAuthenticatorZeroesBothFields`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc5176_message_authenticator_test.go#L126). **negative:** `unit/verify` [`TestRFC5176MessageAuthenticatorRefusesEveryOtherStream`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc5176_message_authenticator_test.go#L148). **negative:** `unit/verify` [`authradius/TestRFC5176MessageAuthenticatorZeroesBothFields`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L656) |
| `RFC5176-3.4-2` | The Message-Authenticator Attribute is calculated and inserted in the packet before the Request Authenticator is calculated. (§3.4) | MUST | 3.4 | **positive:** `unit/verify` [`TestRFC5176RequestAuthenticatorCoversTheSignedMessageAuthenticator`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc5176_message_authenticator_test.go#L218). **negative:** `unit/verify` [`TestRFC5176RequestAuthenticatorRefusesTheInvertedOrder`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc5176_message_authenticator_test.go#L239) |
| `RFC5176-3.4-3` | A Dynamic Authorization Server receiving a CoA-Request or Disconnect-Request with a Message-Authenticator Attribute present MUST calculate the correct value of the Message-Authenticator and silently discard the packet if it does not match the value sent (§3.4) | MUST | 3.4 | **positive:** `unit/verify` [`TestRFC5176ListenerAcceptsConformantMessageAuthenticator`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_message_authenticator_test.go#L26). **negative:** `unit/verify` [`TestRFC5176ListenerDiscardsWrongMessageAuthenticator`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_message_authenticator_test.go#L52). **negative:** `unit/verify` [`TestRFC5176WrongMessageAuthenticatorDiscardedWhenNotRequired`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_message_authenticator_optional_test.go#L74) |
| `RFC5176-3.4-4` | The Message-Authenticator Attribute MAY be used to authenticate and integrity-protect CoA-Request, CoA-ACK, CoA-NAK, Disconnect-Request, Disconnect-ACK, and Disconnect-NAK packets in order to prevent spoofing. (§3.4) | MAY | 3.4 | **positive:** `unit/verify` [`TestRFC5176MessageAuthenticatorAbsentIsAcceptedByDefault`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_message_authenticator_optional_test.go#L26). **negative:** `unit/verify` [`TestCoAListenerMissingMessageAuthenticatorDroppedWhenRequired`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_listener_test.go#L368) |
| `RFC5176-3.5-5` | Values 200-299 represent successful completion, so that these values may only be sent within CoA-ACK or Disconnect-ACK packets and MUST NOT be sent within a CoA-NAK or Disconnect-NAK packet. Values 400-499 represent fatal errors committed by the Dynamic Authorization Client, so that they MAY be sent within CoA-NAK or Disconnect-NAK packets, and MUST NOT be sent within CoA-ACK or Disconnect-ACK packets. Values 500-599 represent fatal errors occurring on a Dynamic Authorization Server, so that they MAY be sent within CoA-NAK and Disconnect-NAK packets, and MUST NOT be sent within CoA-ACK or Disconnect-ACK packets. (§3.5) | MUST | 3.5 | **positive:** `unit/verify` [`TestRFC5176ErrorCausePlacement`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L695). **negative:** `unit/verify` [`TestRFC5176ErrorCausePlacement`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L699) |
| `RFC5176-3.6-1` | Where NAS or session identification attributes are included in Disconnect-Request or CoA-Request packets, they are used for identification purposes only. These attributes MUST NOT be used for purposes other than identification (e.g., within CoA-Request packets to request authorization changes). (§3.6) | MUST | 3.6 | **positive:** `unit/verify` [`TestRFC5176IdentificationAttributesIdentifyOnly`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L834). **negative:** `unit/verify` [`TestRFC5176IdentificationAttributesIdentifyOnly`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L837) |
| `RFC5176-6.1-1` | A Dynamic Authorization Server MUST silently discard Disconnect- Request or CoA-Request packets from untrusted sources. (§6.1) | MUST | 6.1 | **positive:** `unit/verify` [`TestCoASourceFilterDiscardsWhenNoServerResolved`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_test.go#L121). **positive:** `unit/verify` [`TestRFC5176UntrustedSourceDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L881). **negative:** `unit/verify` [`TestCoASourceFilterAnswersAConfiguredClient`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_test.go#L175). **negative:** `unit/verify` [`TestRFC5176UntrustedSourceDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L884) |
| `RFC5176-6.3-1` | When the Event-Timestamp Attribute is present, both the Dynamic Authorization Server and the Dynamic Authorization Client MUST check that the Event-Timestamp Attribute is current within an acceptable time window. If the Event-Timestamp Attribute is not current, then the packet MUST be silently discarded. (§6.3) | MUST | 6.3 | **positive:** `unit/verify` [`TestRFC5176StaleEventTimestampDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L940). **negative:** `unit/verify` [`TestRFC5176StaleEventTimestampDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L944) |
| `RFC5176-2.2-1` | A NAS MUST respond to a CoA-Request including a Service-Type Attribute with an unsupported value with a CoA-NAK; an Error-Cause Attribute with value "Unsupported Service" SHOULD be included. (§2.2) | MUST | 2.2 | **positive:** `unit/verify` [`TestRFC5176UnsupportedServiceTypeValueIsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L195). **negative:** `unit/verify` [`TestRFC5176CoAWithoutServiceTypeIsACKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L222) |
| `RFC5176-3-1` | If other attributes are included in a Disconnect- Request, implementations MUST send a Disconnect-NAK; an Error-Cause Attribute with value "Unsupported Attribute" MAY be included. (§3, "other attributes" are attributes other than NAS and session identification attributes; the §3.6 Disconnect table also admits Reply-Message, Class, Acct-Terminate-Cause and, per its Note 2, EAP-Message in a Disconnect-Request, so they are not "other attributes", and §3.6 Note 7 lets a Vendor-Specific Attribute identify a session) | MUST | 3 | **positive:** `unit/verify` [`TestRFC5176DisconnectWithANonIdentificationAttributeIsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L245). **negative:** `unit/verify` [`TestRFC5176DisconnectAdmitsTheSection36TableAttributes`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L312). **negative:** `unit/verify` [`TestRFC5176DisconnectCarryingOnlyIdentificationIsACKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L290) |
| `RFC5176-3.3-3` | In either usage, the Dynamic Authorization Server MUST NOT interpret the Attribute locally. (§3.3, "the Attribute" is the State Attribute, in a CoA-Request and in a Termination-Action re-authorization) | MUST NOT | 3.3 | **positive:** `unit/verify` [`TestRFC5176StateNeverChangesTheOutcome`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L356). **negative:** `unit/verify` [`TestRFC5176StateIsNeverReadAsAChangeOrAnIdentity`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L409) |
| `RFC5176-3.5-6` | This value is only sent within a Disconnect-ACK and MUST NOT be sent within a CoA-ACK, Disconnect-NAK, or CoA-NAK. (§3.5, "This value" is Error-Cause 201, Residual Session Context Removed) | MUST NOT | 3.5 | **positive:** `unit/verify` [`TestRFC5176ResidualSessionCauseOnlyInADisconnectACK`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L444). **negative:** `unit/verify` [`TestRFC5176ResidualSessionCauseInARequestNeverReachesANAK`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L452) |
| `RFC5176-3.5-7` | "Invalid EAP Packet (Ignored)" is a non-fatal error that MUST NOT be sent by implementations of this specification. (§3.5, Error-Cause 202) | MUST NOT | 3.5 | **positive:** `unit/verify` [`TestRFC5176InvalidEAPPacketCauseNeverSent`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L460). **negative:** `unit/verify` [`TestRFC5176InvalidEAPPacketCauseNeverSentForAnEAPRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L467) |
| `RFC5176-3.5-8` | "Request Not Routable" is a fatal error that MAY be sent by a proxy and MUST NOT be sent by a NAS. (§3.5, Error-Cause 502) | MUST NOT | 3.5 | **positive:** `unit/verify` [`TestRFC5176RequestNotRoutableCauseNeverSent`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L486). **negative:** `unit/verify` [`TestRFC5176RequestNotRoutableCauseNeverSentForAForeignSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L493) |
| `RFC5176-3.5-9` | It MUST NOT be sent within a CoA-ACK, CoA-NAK, or Disconnect-ACK, only within a Disconnect-NAK. (§3.5, "It" is Error-Cause 504, Session Context Not Removable) | MUST NOT | 3.5 | **positive:** `unit/verify` [`TestRFC5176SessionNotRemovableOnlyInADisconnectNAK`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L511). **negative:** `unit/verify` [`TestRFC5176SessionNotRemovableNeverInACoANAK`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L529) |
| `RFC5176-3.6-2` | However, the same Attribute MUST NOT be used for both purposes simultaneously. (§3.6 Note 7, "the same Attribute" is a Vendor-Specific Attribute, the purposes session identification and authorization change) | MUST NOT | 3.6 | **positive:** `unit/verify` [`TestRFC5176VendorSpecificIsAChangeOnly`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L545). **negative:** `unit/verify` [`TestRFC5176VendorSpecificIsNeverAnIdentity`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L578) |
| `RFC5176-6.3-2` | The time window used for duplicate detection MUST be the same as the window used to detect a stale Event-Timestamp Attribute. (§6.3) | MUST | 6.3 | **positive:** `unit/verify` [`TestRFC5176DuplicateAndTimestampWindowsBothHoldInside`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L646). **negative:** `unit/verify` [`TestRFC5176DuplicateAndTimestampWindowsBothEndOutside`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L681) |

## Gaps and untested MUSTs

RFC 5176 lists no missing behavior, and every mandatory requirement included in automatic checks has a linked test.

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC5176-3.5-1`](#rfc5176-3.5-1)

This value is used to authenticate packets between the Dynamic Authorization Client and the Dynamic Authorization Server. (§2.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judge 2026-09-29, re-judged after the RFC5176-3.5-2 tags were dropped from the doc comments; the test bodies are unchanged. (a) forbidden: acting on a request whose Authenticator does not authenticate it. (b) TestCoAListenerInvalidAuth fails if a zero-authenticator CoA-Request gets any response; TestCoAListenerUnknownSession asserts a correctly signed request is processed (CoA-NAK 503).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCoAListenerInvalidAuth`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_listener_test.go#L313) | unit/verify | mutant, verified |
| positive | [`TestCoAListenerUnknownSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_listener_test.go#L398) | unit/verify | mutant, verified |

### [`RFC5176-3.3-1`](#rfc5176-3.3-1)

The combination of NAS and session identification attributes included in a CoA-Request or Disconnect-Request packet MUST match at least one session in order for a Request to be successful; otherwise a Disconnect-NAK or CoA-NAK MUST be sent. (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment after e4ecb98678 (registry holds the issued Acct-Session-Id, currentSessionIDs deleted) against RFC 5176 Section 3 ('The combination of NAS and session identification attributes included in a CoA-Request or Disconnect-Request packet MUST match at least one session in order for a Request to be successful; otherwise a Disconnect-NAK or CoA-NAK MUST be sent.') and HEAD coa.go findSubscriberSession, findSessions, oneSession. R-19 rewrite: TestCoAIssuedAccountingIdentitySelectsL2TPSession (was TestCoALiveAccountingOwnerIdentitySurvivesRegistryMiss) seeds the issued id through Registry.SetAcctSessionID and keeps its CoA-ACK, User-Name and NAS-Port narrowing and installed 20M download rate assertions, now over the registry route. New positive TestCoAWalkSelectsL2TPSessionWithoutAcctSessionID proves the findSessions walk still selects an L2TP session named by User-Name and NAS-Port alone (CoA-ACK plus installed 20M). The negatives keep exact NAK 503 with unchanged rate directions and zero teardowns: old complete accounting id on a reused tuple (CoA and Disconnect), conflicting selectors beside an exact registry hit, no session identification. MatchedIdentificationSucceeds, UnmatchedIdentificationIsNAKed and DisconnectReplayReturnsCachedResponse are unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCoAOldAccountingIdentityCannotSelectNewIncarnation`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_account_identity_test.go#L38) | unit/verify | mutant, verified |
| negative | [`TestDisconnectOldAccountingIdentityCannotTerminateNewIncarnation`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_account_identity_test.go#L62) | unit/verify | mutant, verified |
| negative | [`TestRFC5176MatchedIdentificationSucceeds`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_branches_test.go#L148) | unit/verify | mutant, verified |
| negative | [`TestRFC5176NoSessionIdNotActedOn`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_test.go#L25) | unit/verify | mutant, verified |
| negative | [`TestCoARegisteredSubscriberAllSelectorsMustMatch`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_owner_apply_test.go#L189) | unit/verify | mutant, verified |
| positive | [`TestCoAIssuedAccountingIdentitySelectsL2TPSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_account_identity_test.go#L108) | unit/verify | mutant, verified |
| positive | [`TestRFC5176UnmatchedIdentificationIsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_branches_test.go#L125) | unit/verify | mutant, verified |
| positive | [`TestDisconnectReplayReturnsCachedResponse`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_listener_test.go#L461) | unit/verify | mutant, verified |
| positive | [`TestCoAWalkSelectsL2TPSessionWithoutAcctSessionID`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_selection_test.go#L27) | unit/verify | mutant, verified |

### [`RFC5176-3.5-3`](#rfc5176-3.5-3)

The Authenticator field in a Response packet (e.g., Disconnect-ACK, Disconnect-NAK, CoA-ACK, or CoA-NAK) is called the Response Authenticator, and contains a one-way MD5 hash calculated over a stream of octets consisting of the Code, Identifier, Length, the Request Authenticator field from the packet being replied to, and the response attributes if any, followed by the shared secret. The resulting 16-octet MD5 hash value is stored in the Authenticator field of the Response packet. (§2.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment against RFC 5176 Section 2.3 and HEAD code (coa.go sendResponse, packet.go ResponseAuthenticator). TestRFC5176ResponseAuthenticatorMatchesAnIndependentMD5 reads raw CoA-ACK, CoA-NAK, Disconnect-NAK and Disconnect-ACK datagrams off the UDP socket, pins each response code, and compares bytes 4..19 against an independent MD5 over Code, Identifier, Length, sent Request Authenticator, response attributes and secret. TestRFC5176ResponseAuthenticator verifies Disconnect-NAK via radius.VerifyResponseAuth. The {single-polarity: positive} annotation holds: Ze is a NAS that only emits CoA/Disconnect responses.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC5176ResponseAuthenticatorMatchesAnIndependentMD5`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_branches_test.go#L211) | unit/verify | mutant, verified |
| positive | [`TestRFC5176ResponseAuthenticator`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_test.go#L68) | unit/verify | mutant, verified |

### [`RFC5176-3.5-4`](#rfc5176-3.5-4)

The Authenticator field MUST be calculated in the same way as is specified for an Accounting-Request in [RFC2866]. (§2.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. (a) forbidden: a Request Authenticator not computed as RFC 2866 specifies (MD5 over Code+Identifier+Length+16 zero octets+attributes+secret). (b) TestRFC5176CoARequestAuthenticatorMatchesTheFormula compares AccountingRequestAuth with an independent MD5 in the test over non-zero wire octets; TestRFC5176CoARequestAuthenticatorCoversEveryNamedField refuses changed Code, Identifier, attribute and secret; packet_test.go refuses a corrupted byte.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestVerifyCoARequestAuth`](https://github.com/ze-software/ze/blob/main/internal/component/radius/packet_test.go#L359) | unit/verify | not verified |
| negative | [`TestRFC5176CoARequestAuthenticatorCoversEveryNamedField`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc2865_response_auth_test.go#L218) | unit/verify | mutant, verified |
| positive | [`TestVerifyCoARequestAuth`](https://github.com/ze-software/ze/blob/main/internal/component/radius/packet_test.go#L353) | unit/verify | not verified |
| positive | [`TestRFC5176CoARequestAuthenticatorMatchesTheFormula`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc2865_response_auth_test.go#L183) | unit/verify | mutant, verified |

### [`RFC5176-2.3-1`](#rfc5176-2.3-1)

Packets received with an invalid Code field MUST be silently discarded. (§2.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. (a) forbidden: answering or acting on a packet whose Code is not CoA-Request or Disconnect-Request. (b) TestRFC5176InvalidCodeDiscarded: sendRawCoAPacketExpectNoResponse for a correctly signed Code 44 packet; the CoA-Request with the same attributes is answered. One invalid value exercises the whitelist in handlePacket.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176InvalidCodeDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L160) | unit/verify | mutant, verified |
| positive | [`TestRFC5176InvalidCodeDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L157) | unit/verify | mutant, verified |

### [`RFC5176-2.3-2`](#rfc5176-2.3-2)

A Dynamic Authorization Server implementing this specification MUST be capable of detecting a duplicate request if it has the same source IP address, source UDP port, and Identifier within a short span of time. (§2.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment against RFC 5176 Section 2.3 and HEAD code (coa.go replayKey, cachedReplay, rememberReplay). TestRFC5176DuplicateRequestAnsweredFromCache and TestRFC5176DuplicateIsSameSourcePortAndIdentifier send identical Disconnect-Requests on one client socket and assert identical cached response octets and one teardown, while a new Identifier on the same socket runs afresh (two teardowns). TestRFC5176DifferentSourcePortIsNotADuplicate proves a second source port runs afresh (two teardowns), and TestRFC5176SameTripleNewAuthenticatorIsProcessedAfresh proves a new Request Authenticator on the same triple runs afresh and replaces the entry while a stale discarded copy preserves it.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176DifferentSourcePortIsNotADuplicate`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L263) | unit/verify | mutant, verified |
| negative | [`TestRFC5176DuplicateRequestAnsweredFromCache`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L183) | unit/verify | mutant, verified |
| negative | [`TestRFC5176SameTripleNewAuthenticatorIsProcessedAfresh`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L296) | unit/verify | mutant, verified |
| positive | [`TestRFC5176DuplicateIsSameSourcePortAndIdentifier`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L232) | unit/verify | mutant, verified |
| positive | [`TestRFC5176DuplicateRequestAnsweredFromCache`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L179) | unit/verify | mutant, verified |

### [`RFC5176-2.3-3`](#rfc5176-2.3-3)

Octets outside the range of the Length field MUST be treated as padding and ignored on reception. If the packet is shorter than the Length field indicates, it MUST be silently discarded. (§2.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-audit against RFC 5176 Section 2.3 and working-tree TestRFC5176LengthFieldGovernsTheOctetsRead. Positive half appends 8 trailing zero octets past Length and asserts Disconnect-ACK plus teardowns == 1 (reading past Length fails auth and decode). Negative half now isolates pktLen > len(data): alongside the truncated copy, it sends a well-formed N-byte Disconnect-Request (fresh Identifier 2, complete TLVs, current Event-Timestamp, header Length set to N+4) with both Message-Authenticator and Request Authenticator computed over the N arrived octets, asserting silent discard and teardowns remaining 1. An implementation clamping pktLen to len(data) across VerifyCoARequestAuth, Decode and VerifyCoAMessageAuthenticator would accept and ACK the packet and increment teardowns.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176LengthFieldGovernsTheOctetsRead`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L359) | unit/verify | mutant, verified |
| positive | [`TestRFC5176LengthFieldGovernsTheOctetsRead`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L357) | unit/verify | mutant, verified |

### [`RFC5176-2.3-4`](#rfc5176-2.3-4)

The Dynamic Authorization Server MUST use the source IP address of the RADIUS UDP packet to decide which shared secret to use (§2.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176SharedSecretChosenBySourceAddress`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L413) | unit/verify | mutant, verified |
| positive | [`TestRFC5176SharedSecretChosenBySourceAddress`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L410) | unit/verify | mutant, verified |

### [`RFC5176-2.3-5`](#rfc5176-2.3-5)

In CoA-Request and Disconnect-Request packets, all attributes MUST be treated as mandatory. If one or more authorization changes specified in a CoA-Request cannot be carried out, the NAS MUST send a CoA-NAK. A NAS MUST respond to a CoA-Request containing one or more unsupported attributes or Attribute values with a CoA-NAK; an Error-Cause Attribute with value 401 (Unsupported Attribute) or 407 (Invalid Attribute Value) MAY be included. A NAS MUST respond to a Disconnect-Request containing one or more unsupported attributes or Attribute values with a Disconnect-NAK; an Error-Cause Attribute with value 401 (Unsupported Attribute) or 407 (Invalid Attribute Value) MAY be included. (§2.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged after e4ecb98678 and Phase 8 against RFC 5176 Section 2.3 Attributes ('If one or more authorization changes specified in a CoA-Request cannot be carried out, the NAS MUST send a CoA-NAK. A NAS MUST respond to a CoA-Request containing one or more unsupported attributes or Attribute values with a CoA-NAK ... A NAS MUST respond to a Disconnect-Request containing one or more unsupported attributes or Attribute values with a Disconnect-NAK'). TestRFC5176RequestWhoseEveryValueIsSupportedIsACKed was strengthened: it now asserts exactly two events, the subscriber rate change (10M, naming the session) and the subscriber CoS change (gold, l2tp-ppp0, naming the session), where it counted three. New PPPoE negative TestCoAUnappliedAnswersNAK drives the real shaper owner over a PPPoE registry session named by its issued id: a rate change the backend refuses is answered exact CoA-NAK 506 (the clause the L2TP-only tags left unproven for PPPoE, D-3). The other units keep exact NAK 401/407, zero events and zero teardowns for unsupported attribute types and values, and the eleven unimplemented identification attributes.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176RequestWhoseEveryValueIsSupportedIsACKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_values_test.go#L121) | unit/verify | mutant, verified |
| negative | [`TestDynamicAuthorizationRefusesUnimplementedIdentification`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_identification_test.go#L17) | unit/verify | mutant, verified |
| negative | [`TestCoAUnappliedAnswersNAK`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_pppoe_coa_test.go#L31) | unit/verify | mutant, verified |
| negative | [`TestRFC5176UnsupportedAttributeNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L454) | unit/verify | mutant, verified |
| positive | [`TestRFC5176CoAWithAnUnsupportedAttributeValueIsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_branches_test.go#L311) | unit/verify | mutant, verified |
| positive | [`TestRFC5176CoAWithOneUnsupportedValueBesideSupportedOnesIsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_values_test.go#L60) | unit/verify | mutant, verified |
| positive | [`TestRFC5176DisconnectWithAnUnsupportedValueIsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_values_test.go#L94) | unit/verify | mutant, verified |
| positive | [`TestCoAImplementedIdentificationStillApplies`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_identification_test.go#L88) | unit/verify | mutant, verified |
| positive | [`TestRFC5176UnsupportedAttributeNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L450) | unit/verify | mutant, verified |

### [`RFC5176-2.3-6`](#rfc5176-2.3-6)

State changes resulting from a CoA-Request MUST be atomic: if the CoA-Request is successful for all matching sessions, the NAS MUST send a CoA-ACK in reply, and all requested authorization changes MUST be made. If the CoA-Request is unsuccessful for any matching sessions, the NAS MUST send a CoA-NAK in reply, and the requested authorization changes MUST NOT be made for any of the matching sessions. Similarly, a state change MUST NOT occur as a result of a Disconnect-Request that is unsuccessful with respect to any of the matching sessions; a NAS MUST send a Disconnect-NAK in reply if any of the matching sessions cannot be successfully terminated. (§2.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged after e4ecb98678 and Phase 8 against RFC 5176 Section 2.3 Attributes ('if the CoA-Request is successful for all matching sessions, the NAS MUST send a CoA-ACK in reply, and all requested authorization changes MUST be made. If the CoA-Request is unsuccessful for any matching sessions, the NAS MUST send a CoA-NAK in reply, and the requested authorization changes MUST NOT be made ... a NAS MUST send a Disconnect-NAK in reply if any of the matching sessions cannot be successfully terminated.'). The fixtures now record the issued id with SetAcctSessionID and emit subscriber events; TestRFC5176RequestWhoseEveryValueIsSupportedIsACKed asserts the two exact subscriber events. New PPPoE proofs: TestCoAUnappliedAnswersNAK (negative) asserts that after the CoA-NAK the PPPoE interface carries its prior 10000000 bit/s again and no rate-change event was emitted, so the requested change was not made; TestPPPoEDisconnectUnremovableAnswersNAK (negative) asserts Disconnect-NAK 504 after one DisconnectHandler call that failed, with the session still registered; TestCoAMatchesIssuedAcctSessionID (positive) asserts CoA-ACK with the requested 30M installed on the PPPoE interface only, and Disconnect-ACK only after the PPPoE DisconnectHandler ended the session once with Admin Reset and it left the registry. The L2TP atomic-owner, partial-change and termination units are unchanged in their assertions.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCoAMixedOwnerFailureRestoresBothControls`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_atomic_owners_test.go#L66) | unit/verify | mutant, verified |
| negative | [`TestRFC5176DisconnectThatTerminatesIsACKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_branches_test.go#L292) | unit/verify | mutant, verified |
| negative | [`TestRFC5176RequestWhoseEveryValueIsSupportedIsACKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_values_test.go#L125) | unit/verify | mutant, verified |
| negative | [`TestCoAUnappliedAnswersNAK`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_pppoe_coa_test.go#L35) | unit/verify | mutant, verified |
| negative | [`TestPPPoEDisconnectUnremovableAnswersNAK`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_pppoe_coa_test.go#L141) | unit/verify | mutant, verified |
| negative | [`TestRFC5176ChangeThatCannotBeCarriedOutIsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L491) | unit/verify | mutant, verified |
| positive | [`TestCoAMixedOwnersApplyBeforeACK`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_atomic_owners_test.go#L94) | unit/verify | mutant, verified |
| positive | [`TestRFC5176CoANAKMakesNoPartialChange`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_branches_test.go#L251) | unit/verify | mutant, verified |
| positive | [`TestRFC5176DisconnectThatCannotTerminateIsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_branches_test.go#L271) | unit/verify | mutant, verified |
| positive | [`TestRFC5176SubscriberCoAThatCannotBeCarriedOutWholeMakesNoChange`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_values_test.go#L187) | unit/verify | mutant, verified |
| positive | [`TestCoAMatchesIssuedAcctSessionID`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_pppoe_coa_test.go#L194) | unit/verify | mutant, verified |
| positive | [`TestRFC5176ChangeThatCannotBeCarriedOutIsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L488) | unit/verify | mutant, verified |

### [`RFC5176-2.3-7`](#rfc5176-2.3-7)

A NAS that does not support dynamic authorization changes applying to multiple sessions MUST send a CoA-NAK or Disconnect-NAK in reply; an Error-Cause Attribute with value 508 (Multiple Session Selection Unsupported) SHOULD be included. (§2.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment against RFC 5176 Section 2.3 and HEAD code (coa.go oneSession). TestRFC5176CoAMatchingSeveralSessionsIsNAKed and TestRFC5176MultipleMatchingSessionsNAKed drive both CoA-Request and Disconnect-Request matching two alice sessions, asserting CoA-NAK/Disconnect-NAK with Error-Cause 508 and zero bus events or teardowns. TestRFC5176CoAMatchingOneSessionIsACKed and the negative half of TestRFC5176MultipleMatchingSessionsNAKed narrow the same requests with NAS-Port 21 to one session and assert ACK with one event/teardown.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176CoAMatchingOneSessionIsACKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_branches_test.go#L105) | unit/verify | mutant, verified |
| negative | [`TestRFC5176MultipleMatchingSessionsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L524) | unit/verify | mutant, verified |
| positive | [`TestRFC5176CoAMatchingSeveralSessionsIsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_branches_test.go#L89) | unit/verify | mutant, verified |
| positive | [`TestRFC5176MultipleMatchingSessionsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L521) | unit/verify | mutant, verified |

### [`RFC5176-3.1-1`](#rfc5176-3.1-1)

If there are any Proxy-State attributes in a Disconnect-Request or CoA-Request received from the Dynamic Authorization Client, the Dynamic Authorization Server MUST include those Proxy-State attributes in its response to the Dynamic Authorization Client. A forwarding proxy or NAS MUST NOT modify existing Proxy-State, State, or Class attributes present in the packet. The forwarding proxy or NAS MUST treat any Proxy-State attributes already in the packet as opaque data. Its operation MUST NOT depend on the content of Proxy-State attributes added by previous proxies. (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment against RFC 5176 Section 3.1 and HEAD code (coa.go sendResponse). TestRFC5176ProxyStateReturnedUnmodified verifies two Proxy-State attributes return unmodified in arrival order on Disconnect and none are invented when absent. TestRFC5176StateAndClassUnmodifiedProxyStateOpaque verifies CoA-ACK echoes State and an attribute-shaped Proxy-State byte-equal, Disconnect-ACK echoes a 253-byte all-values Proxy-State and 0xaa byte-equal with identical outcomes and two teardowns, and Class is never returned altered. TestRFC5176ProxyStateContentIsNeverRead verifies a Proxy-State encoding a live Acct-Session-Id TLV beside an unknown session produces the identical Disconnect-NAK and Error-Cause with zero teardowns.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176ProxyStateContentIsNeverRead`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_proxy_state_opaque_test.go#L144) | unit/verify | mutant, verified |
| negative | [`TestRFC5176ProxyStateReturnedUnmodified`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L561) | unit/verify | mutant, verified |
| positive | [`TestRFC5176StateAndClassUnmodifiedProxyStateOpaque`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_proxy_state_opaque_test.go#L37) | unit/verify | mutant, verified |
| positive | [`TestRFC5176ProxyStateReturnedUnmodified`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L559) | unit/verify | mutant, verified |

### [`RFC5176-3.2-1`](#rfc5176-3.2-1)

A NAS MUST respond to a CoA-Request including a Service-Type Attribute with value "Authorize Only" with a CoA-NAK; a CoA-ACK MUST NOT be sent. If the NAS does not support a Service-Type value of "Authorize Only", then it MUST respond with a CoA-NAK; an Error-Cause Attribute with a value of 405 (Unsupported Service) SHOULD be included. (§3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment against RFC 5176 Section 3.2 and HEAD code (coa.go answerRequest). TestRFC5176ServiceTypeNAKed sends a valid CoA-Request with Service-Type 17 (Authorize Only) and asserts CoA-NAK (not CoA-ACK), Error-Cause 405 and zero bus events, then sends the identical request without Service-Type and asserts CoA-ACK. Covers both the MUST-NAK/MUST-NOT-ACK rule and the SHOULD 405 for a NAS that declines optional Authorize Only.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176ServiceTypeNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L596) | unit/verify | mutant, verified |
| positive | [`TestRFC5176ServiceTypeNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L593) | unit/verify | mutant, verified |

### [`RFC5176-3.3-2`](#rfc5176-3.3-2)

The State Attribute is available to be sent by the Dynamic Authorization Client to the NAS in a CoA-Request packet and MUST be sent unmodified from the NAS to the Dynamic Authorization Client in a subsequent ACK or NAK packet. (§3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment against RFC 5176 Section 3.3 and HEAD code (coa.go sendResponse). TestRFC5176StateReturnedUnmodified exercises a CoA-ACK path (though without asserting resp.Code == CodeCoAACK) and asserts State returns byte-equal and absent State produces none. TestRFC5176StateReturnedUnmodifiedInANAK explicitly asserts CoA-NAK on both 506 (nil bus) and 503 (unknown session) with embedded-zero State returned byte-equal, and TestRFC5176NAKForARequestWithoutStateCarriesNone asserts CoA-NAK with no State when absent. Breaking State echoing on ACK or NAK fails these tests.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176NAKForARequestWithoutStateCarriesNone`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_branches_test.go#L195) | unit/verify | mutant, verified |
| negative | [`TestRFC5176StateReturnedUnmodified`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L625) | unit/verify | mutant, verified |
| positive | [`TestRFC5176StateReturnedUnmodifiedInANAK`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_branches_test.go#L172) | unit/verify | mutant, verified |
| positive | [`TestRFC5176StateReturnedUnmodified`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L623) | unit/verify | mutant, verified |

### [`RFC5176-3.4-1`](#rfc5176-3.4-1)

When the HMAC-MD5 message integrity check is calculated the Request Authenticator field and Message-Authenticator Attribute MUST each be considered to be sixteen octets of zero. (§3.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged by reading; no break was observed. The zeroing rule is held by the positives and the direct cases: both positive tests sign from the RFC recipe with a non-zero Request Authenticator on the wire, so a verifier that hashes either field as it stands refuses them, and TestRFC5176MessageAuthenticatorRefusesEveryOtherStream feeds VerifyCoAMessageAuthenticator the inverted order, an attribute left at 0x77, a changed attribute, another secret and a zero value. The listener negative in authradius now signs the Request Authenticator again after writing the wrong Message-Authenticator, so it passes VerifyCoARequestAuth and only the Message-Authenticator check can discard it; before, the Request Authenticator check dropped it first. Limit: that second signature also replaces the authenticator the wrong value was hashed over, so a verifier that skips the zeroing refuses this packet too. The listener negative proves the silent discard on a mismatch, not the zeroing by itself.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`authradius/TestRFC5176MessageAuthenticatorZeroesBothFields`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L656) | unit/verify | mutant, verified |
| negative | [`TestRFC5176MessageAuthenticatorRefusesEveryOtherStream`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc5176_message_authenticator_test.go#L148) | unit/verify | mutant, verified |
| positive | [`authradius/TestRFC5176MessageAuthenticatorZeroesBothFields`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L652) | unit/verify | mutant, verified |
| positive | [`radius/TestRFC5176MessageAuthenticatorZeroesBothFields`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc5176_message_authenticator_test.go#L126) | unit/verify | mutant, verified |

### [`RFC5176-3.4-2`](#rfc5176-3.4-2)

The Message-Authenticator Attribute is calculated and inserted in the packet before the Request Authenticator is calculated. (§3.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. (a) forbidden: a Request Authenticator computed over a zeroed Message-Authenticator, i.e. the attribute not inserted first. (b) TestRFC5176RequestAuthenticatorRefusesTheInvertedOrder refuses the inverted order and a Message-Authenticator changed after signing; TestRFC5176RequestAuthenticatorCoversTheSignedMessageAuthenticator accepts the conformant order with a non-zero attribute.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176RequestAuthenticatorRefusesTheInvertedOrder`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc5176_message_authenticator_test.go#L239) | unit/verify | mutant, verified |
| positive | [`TestRFC5176RequestAuthenticatorCoversTheSignedMessageAuthenticator`](https://github.com/ze-software/ze/blob/main/internal/component/radius/rfc5176_message_authenticator_test.go#L218) | unit/verify | mutant, verified |

### [`RFC5176-3.4-3`](#rfc5176-3.4-3)

A Dynamic Authorization Server receiving a CoA-Request or Disconnect-Request with a Message-Authenticator Attribute present MUST calculate the correct value of the Message-Authenticator and silently discard the packet if it does not match the value sent (§3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176WrongMessageAuthenticatorDiscardedWhenNotRequired`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_message_authenticator_optional_test.go#L74) | unit/verify | not verified |
| negative | [`TestRFC5176ListenerDiscardsWrongMessageAuthenticator`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_message_authenticator_test.go#L52) | unit/verify | mutant, verified |
| positive | [`TestRFC5176ListenerAcceptsConformantMessageAuthenticator`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_message_authenticator_test.go#L26) | unit/verify | mutant, verified |

### [`RFC5176-3.4-4`](#rfc5176-3.4-4)

The Message-Authenticator Attribute MAY be used to authenticate and integrity-protect CoA-Request, CoA-ACK, CoA-NAK, Disconnect-Request, Disconnect-ACK, and Disconnect-NAK packets in order to prevent spoofing. (§3.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment against RFC 5176 Section 3.4 and HEAD code (coa.go admitRequest). TestRFC5176MessageAuthenticatorAbsentIsAcceptedByDefault sends a valid Disconnect-Request omitting Message-Authenticator under the default config (CoARequireMessageAuthenticator false) and asserts Disconnect-ACK and one teardown. TestCoAListenerMissingMessageAuthenticatorDroppedWhenRequired enables CoARequireMessageAuthenticator and asserts an otherwise valid unsigned-MA CoA-Request gets no response. Mandatory verification when present is separately tested by 3.4-3.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCoAListenerMissingMessageAuthenticatorDroppedWhenRequired`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_listener_test.go#L368) | unit/verify | mutant, verified |
| positive | [`TestRFC5176MessageAuthenticatorAbsentIsAcceptedByDefault`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_message_authenticator_optional_test.go#L26) | unit/verify | not verified |

### [`RFC5176-3.5-5`](#rfc5176-3.5-5)

Values 200-299 represent successful completion, so that these values may only be sent within CoA-ACK or Disconnect-ACK packets and MUST NOT be sent within a CoA-NAK or Disconnect-NAK packet. Values 400-499 represent fatal errors committed by the Dynamic Authorization Client, so that they MAY be sent within CoA-NAK or Disconnect-NAK packets, and MUST NOT be sent within CoA-ACK or Disconnect-ACK packets. Values 500-599 represent fatal errors occurring on a Dynamic Authorization Server, so that they MAY be sent within CoA-NAK and Disconnect-NAK packets, and MUST NOT be sent within CoA-ACK or Disconnect-ACK packets. (§3.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment against RFC 5176 Section 3.5 and HEAD code (coa.go sendResponse and all callers). TestRFC5176ErrorCausePlacement pins exact response codes across five refusal paths (four CoA-NAK and one Disconnect-NAK), asserting each NAK carries an Error-Cause in 400-599 (never 200-299), and across both CoA-ACK and Disconnect-ACK, asserting no Error-Cause is present (never 400-599), and requires all three reply classes observed.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176ErrorCausePlacement`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L699) | unit/verify | mutant, verified |
| positive | [`TestRFC5176ErrorCausePlacement`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L695) | unit/verify | mutant, verified |

### [`RFC5176-3.6-1`](#rfc5176-3.6-1)

Where NAS or session identification attributes are included in Disconnect-Request or CoA-Request packets, they are used for identification purposes only. These attributes MUST NOT be used for purposes other than identification (e.g., within CoA-Request packets to request authorization changes). (§3.6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged after e4ecb98678 against RFC 5176 Section 3.6 ('Where NAS or session identification attributes are included in Disconnect-Request or CoA-Request packets, they are used for identification purposes only. These attributes MUST NOT be used for purposes other than identification'). TestRFC5176IdentificationAttributesIdentifyOnly changed only the payload it reads, from the retired l2tpevents rate-change payload to subevents.SessionRateChangePayload, and compares the session by its canonical subscriber ID string where it compared session number 20: still CoA-ACK with exactly one 10M rate event naming session 20 when Filter-Id accompanies User-Name, NAS-Port and Acct-Session-Id, and CoA-NAK 401 with no further event when the same three selectors arrive without an authorization attribute.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176IdentificationAttributesIdentifyOnly`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L837) | unit/verify | mutant, verified |
| positive | [`TestRFC5176IdentificationAttributesIdentifyOnly`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L834) | unit/verify | mutant, verified |

### [`RFC5176-6.1-1`](#rfc5176-6.1-1)

A Dynamic Authorization Server MUST silently discard Disconnect- Request or CoA-Request packets from untrusted sources. (§6.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment against RFC 5176 Section 6.1 and HEAD code (coa.go admitRequest, isAllowedSource). TestCoASourceFilterDiscardsWhenNoServerResolved and TestCoASourceFilterAnswersAConfiguredClient prove an empty allowlist silently discards an otherwise valid CoA-Request while a configured loopback allowlist processes it (CoA-NAK). TestRFC5176UntrustedSourceDiscarded proves an otherwise valid Disconnect-Request for a live session is silently discarded with zero teardowns under both a non-matching allowlist (192.0.2.1) and an empty allowlist, while a loopback-trusting listener answers Disconnect-ACK.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCoASourceFilterAnswersAConfiguredClient`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_test.go#L175) | unit/verify | not verified |
| negative | [`TestRFC5176UntrustedSourceDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L884) | unit/verify | mutant, verified |
| positive | [`TestCoASourceFilterDiscardsWhenNoServerResolved`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_coa_test.go#L121) | unit/verify | not verified |
| positive | [`TestRFC5176UntrustedSourceDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L881) | unit/verify | mutant, verified |

### [`RFC5176-6.3-1`](#rfc5176-6.3-1)

When the Event-Timestamp Attribute is present, both the Dynamic Authorization Server and the Dynamic Authorization Client MUST check that the Event-Timestamp Attribute is current within an acceptable time window. If the Event-Timestamp Attribute is not current, then the packet MUST be silently discarded. (§6.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment against RFC 5176 Section 6.3 and HEAD code (coa.go answerRequest, eventTimestampState). TestRFC5176StaleEventTimestampDiscarded sends an otherwise valid Disconnect-Request with Event-Timestamp two replay windows in the past and asserts silent discard (no response) and zero teardowns, then sends the same request with a current Event-Timestamp and asserts Disconnect-ACK. Note: future-dated timestamps (checked by ts.After in eventTimestampState) are not exercised.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176StaleEventTimestampDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L944) | unit/verify | mutant, verified |
| positive | [`TestRFC5176StaleEventTimestampDiscarded`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_walk_test.go#L940) | unit/verify | mutant, verified |

### [`RFC5176-2.2-1`](#rfc5176-2.2-1)

A NAS MUST respond to a CoA-Request including a Service-Type Attribute with an unsupported value with a CoA-NAK; an Error-Cause Attribute with value "Unsupported Service" SHOULD be included. (§2.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment against RFC 5176 Section 2.2 and HEAD code (coa.go answerRequest). TestRFC5176UnsupportedServiceTypeValueIsNAKed sends Service-Type 1, 2, 6 and 8 in valid CoA-Requests over UDP and asserts CoA-NAK, Error-Cause strictly [405] and zero bus events. TestRFC5176CoAWithoutServiceTypeIsACKed sends the identical request without Service-Type and asserts CoA-ACK, no Error-Cause and one rate-change event. Both MUST (CoA-NAK) and SHOULD (405) are isolated and fail if Service-Type refusal breaks.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176CoAWithoutServiceTypeIsACKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L222) | unit/verify | mutant, verified |
| positive | [`TestRFC5176UnsupportedServiceTypeValueIsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L195) | unit/verify | mutant, verified |

### [`RFC5176-3-1`](#rfc5176-3-1)

If other attributes are included in a Disconnect- Request, implementations MUST send a Disconnect-NAK; an Error-Cause Attribute with value "Unsupported Attribute" MAY be included. (§3, "other attributes" are attributes other than NAS and session identification attributes; the §3.6 Disconnect table also admits Reply-Message, Class, Acct-Terminate-Cause and, per its Note 2, EAP-Message in a Disconnect-Request, so they are not "other attributes", and §3.6 Note 7 lets a Vendor-Specific Attribute identify a session)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment against RFC 5176 Section 3 and the Section 3.6 Disconnect table at HEAD (coa.go unsupportedAttr, disconnectSupportedAttrs). TestRFC5176DisconnectWithANonIdentificationAttributeIsNAKed sends Filter-Id, Framed-MTU, Session-Timeout, Idle-Timeout, Service-Type and State beside valid session identification and asserts Disconnect-NAK, Error-Cause [401] and zero teardowns. TestRFC5176DisconnectCarryingOnlyIdentificationIsACKed confirms ACK and one teardown with implemented identification selectors alone, and TestRFC5176DisconnectAdmitsTheSection36TableAttributes confirms ACK, no Error-Cause and one teardown each for Reply-Message, Class and Acct-Terminate-Cause individually and together.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176DisconnectAdmitsTheSection36TableAttributes`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L312) | unit/verify | mutant, verified |
| negative | [`TestRFC5176DisconnectCarryingOnlyIdentificationIsACKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L290) | unit/verify | mutant, verified |
| positive | [`TestRFC5176DisconnectWithANonIdentificationAttributeIsNAKed`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L245) | unit/verify | mutant, verified |

### [`RFC5176-3.3-3`](#rfc5176-3.3-3)

In either usage, the Dynamic Authorization Server MUST NOT interpret the Attribute locally. (§3.3, "the Attribute" is the State Attribute, in a CoA-Request and in a Termination-Action re-authorization)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged against RFC 5176 Section 3.3 ('In either usage, the Dynamic Authorization Server MUST NOT interpret the Attribute locally.') after commit e4ecb98678 moved TestRFC5176StateNeverChangesTheOutcome to subscriber events. The positive now asserts *subevents.SessionRateChangePayload, the type coa.go applySubscriberCoA and the L2TP path emit, and compares its SessionID with the fixture's fixed canonical subscriber ID for tunnel 10 session 20 (oneSessionSubscriberID reads the fixture, never the event) where it compared the uint16 20 before: the same single-session discrimination. Every State case (none, rate-shaped, another session's id, a Filter-Id TLV) must still give CoA-ACK, exactly one 10 Mbit/s change and the State echoed byte for byte. The negative TestRFC5176StateIsNeverReadAsAChangeOrAnIdentity is unchanged: rate-shaped State with no authorization attribute gets CoA-NAK 401, a session-shaped State beside an unknown Acct-Session-Id gets CoA-NAK 503, zero changes, State echoed. Termination-Action is refused with 401, so the second usage is unreachable.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176StateIsNeverReadAsAChangeOrAnIdentity`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L409) | unit/verify | mutant, verified |
| positive | [`TestRFC5176StateNeverChangesTheOutcome`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L356) | unit/verify | mutant, verified |

### [`RFC5176-3.5-6`](#rfc5176-3.5-6)

This value is only sent within a Disconnect-ACK and MUST NOT be sent within a CoA-ACK, Disconnect-NAK, or CoA-NAK. (§3.5, "This value" is Error-Cause 201, Residual Session Context Removed)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judge 2026-09-30 (access cont 10, independent). + TestRFC5176ResidualSessionCauseOnlyInADisconnectACK: coaResponsePaths drives 15 response paths (both ACKs, NAK 401/404/405/407/503/504/506/508 for CoA and Disconnect), asserts each exact code+cause, requires all four response codes seen, and fails on 201 outside a Disconnect-ACK. - TestRFC5176ResidualSessionCauseInARequestNeverReachesANAK (R1(b)): requests carrying Error-Cause 201 and a Proxy-State holding a 201 TLV -> NAK with only [401], Proxy-State whole, no teardown. Records observed red.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176ResidualSessionCauseInARequestNeverReachesANAK`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L452) | unit/verify | mutant, verified |
| positive | [`TestRFC5176ResidualSessionCauseOnlyInADisconnectACK`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L444) | unit/verify | mutant, verified |

### [`RFC5176-3.5-7`](#rfc5176-3.5-7)

"Invalid EAP Packet (Ignored)" is a non-fatal error that MUST NOT be sent by implementations of this specification. (§3.5, Error-Cause 202)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment against RFC 5176 Section 3.5 and HEAD code (coa.go). TestRFC5176InvalidEAPPacketCauseNeverSent drives all 15 coaResponsePaths covering all four response codes, verifies exact code and Error-Cause per path, and forbids Error-Cause 202 everywhere. TestRFC5176InvalidEAPPacketCauseNeverSentForAnEAPRequest injects Error-Cause 202 into CoA and Disconnect (plus Proxy-State TLV) asserting [401] only and intact Proxy-State, and sends a malformed EAP-Message in Disconnect asserting Error-Cause [401], never 202.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176InvalidEAPPacketCauseNeverSentForAnEAPRequest`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L467) | unit/verify | mutant, verified |
| positive | [`TestRFC5176InvalidEAPPacketCauseNeverSent`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L460) | unit/verify | mutant, verified |

### [`RFC5176-3.5-8`](#rfc5176-3.5-8)

"Request Not Routable" is a fatal error that MAY be sent by a proxy and MUST NOT be sent by a NAS. (§3.5, Error-Cause 502)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment against RFC 5176 Section 3.5 and HEAD code (coa.go). TestRFC5176RequestNotRoutableCauseNeverSent drives all 15 coaResponsePaths (including unknown sessions) across all four response codes, verifies exact code and Error-Cause per path, and forbids proxy-only Error-Cause 502 everywhere. TestRFC5176RequestNotRoutableCauseNeverSentForAForeignSession proves injected 502 in CoA and Disconnect is never echoed ([401] only) and a foreign-realm Disconnect carrying unsupported NAS-Identifier answers [401], never 502.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176RequestNotRoutableCauseNeverSentForAForeignSession`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L493) | unit/verify | mutant, verified |
| positive | [`TestRFC5176RequestNotRoutableCauseNeverSent`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L486) | unit/verify | mutant, verified |

### [`RFC5176-3.5-9`](#rfc5176-3.5-9)

It MUST NOT be sent within a CoA-ACK, CoA-NAK, or Disconnect-ACK, only within a Disconnect-NAK. (§3.5, "It" is Error-Cause 504, Session Context Not Removable)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment against RFC 5176 Section 3.5 and HEAD code (coa.go handleDisconnect, handleCoA). TestRFC5176SessionNotRemovableOnlyInADisconnectNAK drives all 15 coaResponsePaths, confirms the refused-teardown Disconnect path runs and answers Disconnect-NAK [504], and forbids 504 in every CoA-ACK, CoA-NAK and Disconnect-ACK. TestRFC5176SessionNotRemovableNeverInACoANAK proves injected 504 is never echoed ([401] only) and an undeliverable CoA gets CoA-NAK 506, never 504.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176SessionNotRemovableNeverInACoANAK`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L529) | unit/verify | mutant, verified |
| positive | [`TestRFC5176SessionNotRemovableOnlyInADisconnectNAK`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L511) | unit/verify | mutant, verified |

### [`RFC5176-3.6-2`](#rfc5176-3.6-2)

However, the same Attribute MUST NOT be used for both purposes simultaneously. (§3.6 Note 7, "the same Attribute" is a Vendor-Specific Attribute, the purposes session identification and authorization change)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged against RFC 5176 Section 3.6 Note 7 ('However, the same Attribute MUST NOT be used for both purposes simultaneously.') after commit e4ecb98678 moved TestRFC5176VendorSpecificIsAChangeOnly to subscriber events. The positive asserts the MikroTik Rate-Limit VSA beside Acct-Session-Id 10-20-1 gives CoA-ACK and exactly one *subevents.SessionRateChangePayload at 10 Mbit/s whose SessionID equals the fixture's fixed subscriber ID for session 20, replacing the uint16 20 comparison with the same single-session discrimination. The negative TestRFC5176VendorSpecificIsNeverAnIdentity is unchanged: the VSA alone or beside an unknown Acct-Session-Id gets CoA-NAK 503, in a Disconnect-Request it gets Disconnect-NAK 401, with zero changes and zero teardowns, so the VSA is never read as identification.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176VendorSpecificIsNeverAnIdentity`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L578) | unit/verify | mutant, verified |
| positive | [`TestRFC5176VendorSpecificIsAChangeOnly`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L545) | unit/verify | mutant, verified |

### [`RFC5176-6.3-2`](#rfc5176-6.3-2)

The time window used for duplicate detection MUST be the same as the window used to detect a stale Event-Timestamp Attribute. (§6.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent re-judgment against RFC 5176 Section 6.3 and HEAD code (coa.go coaReplayWindow, pruneReplayLocked, eventTimestampState). TestRFC5176DuplicateAndTimestampWindowsBothHoldInside confirms at coaReplayWindow-10s that a same-socket duplicate gets cached octets with one teardown and an Event-Timestamp of that age gets Disconnect-ACK. TestRFC5176DuplicateAndTimestampWindowsBothEndOutside confirms at coaReplayWindow+10s that a same-socket duplicate runs afresh (two teardowns) and an Event-Timestamp of that age is silently discarded (still two teardowns).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5176DuplicateAndTimestampWindowsBothEndOutside`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L681) | unit/verify | mutant, verified |
| positive | [`TestRFC5176DuplicateAndTimestampWindowsBothHoldInside`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/plugins/authradius/rfc5176_section_rows_test.go#L646) | unit/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | ze-implement agent, spec-rfcgate-6-supported-extraction-signoff, RFC 5176 conformance package |
| Signed off | 2026-09-01 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc5176.txt |
| Source fingerprint | 4852faf09c5bbdd6 |
| Record | standards/rfc/extraction/rfc5176.json |
| Mapped sentences | 44 |
| Declined as scope | 28 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | Title, status, copyright and table of contents | 0 | skipped (front-matter) | Title, status, copyright and table of contents. |
| `1` | not stated | 0 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `1.2` | not stated | 0 | reviewed | not stated |
| `1.3` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `2.1` | not stated | 0 | reviewed | not stated |
| `2.2` | not stated | 1 | reviewed | not stated |
| `2.3` | not stated | 19 | reviewed | not stated |
| `3` | not stated | 4 | reviewed | not stated |
| `3.1` | not stated | 11 | reviewed | not stated |
| `3.2` | not stated | 7 | reviewed | not stated |
| `3.3` | not stated | 9 | reviewed | not stated |
| `3.4` | not stated | 4 | reviewed | not stated |
| `3.5` | not stated | 7 | reviewed | not stated |
| `3.6` | not stated | 3 | reviewed | not stated |
| `4` | not stated | 1 | reviewed | not stated |
| `5` | not stated | 0 | skipped (iana) | IANA Considerations: it allocates Error-Cause values 407 and 508 and binds IANA, not an implementation. |
| `6` | not stated | 0 | reviewed | not stated |
| `6.1` | not stated | 2 | reviewed | not stated |
| `6.2` | not stated | 0 | reviewed | not stated |
| `6.3` | not stated | 4 | reviewed | not stated |
| `7` | not stated | 0 | reviewed | not stated |
| `8` | Reference list | 0 | skipped (references) | Reference list. |
| `8.1` | Normative references | 0 | skipped (references) | Normative references. |
| `8.2` | Informative references | 0 | skipped (references) | Informative references. |
| `9` | Acknowledgments | 0 | skipped (acknowledgements) | Acknowledgments. |
| `A` | not stated | 0 | skipped (appendix-non-normative) | Appendix A, Changes from RFC 3576: a change log against the obsoleted document. |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `2.3:4` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Identifier management by the sender. Binds the Dynamic Authorization Client, the entity originating CoA-Request and Disconnect-Request packets (RFC 5176 Section 1.3). ze originates neither: coaListener (internal/component/l2tp/plugins/authradius/coa.go) is the only site in the tree that names radius.CodeCoARequest or radius.CodeDisconnectRequest, and it only receives them | The Identifier field MUST be changed whenever the content of the Attributes field changes, or whenever a valid reply has been received for a previous request. |
| `2.3:5` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Identifier reuse on retransmission by the sender. Binds the Dynamic Authorization Client, the entity originating CoA-Request and Disconnect-Request packets (RFC 5176 Section 1.3). ze originates neither: coaListener (internal/component/l2tp/plugins/authradius/coa.go) is the only site in the tree that names radius.CodeCoARequest or radius.CodeDisconnectRequest, and it only receives them | For retransmissions where the contents are identical, the Identifier MUST remain unchanged. |
| `2.3:6` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Retransmission by the sender. Binds the Dynamic Authorization Client, the entity originating CoA-Request and Disconnect-Request packets (RFC 5176 Section 1.3). ze originates neither: coaListener (internal/component/l2tp/plugins/authradius/coa.go) is the only site in the tree that names radius.CodeCoARequest or radius.CodeDisconnectRequest, and it only receives them | If the Dynamic Authorization Client is retransmitting a Disconnect-Request or CoA-Request to the same Dynamic Authorization Server as before, and the attributes haven't changed, the same Request Authenticator, Identifier, and source port MUST be used. |
| `2.3:7` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Authenticator and Identifier choice by the sender. Binds the Dynamic Authorization Client, the entity originating CoA-Request and Disconnect-Request packets (RFC 5176 Section 1.3). ze originates neither: coaListener (internal/component/l2tp/plugins/authradius/coa.go) is the only site in the tree that names radius.CodeCoARequest or radius.CodeDisconnectRequest, and it only receives them | If any attributes have changed, a new Authenticator and Identifier MUST be used. |
| `2.3:8` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Failover to a secondary DAS by the sender. Binds the Dynamic Authorization Client, the entity originating CoA-Request and Disconnect-Request packets (RFC 5176 Section 1.3). ze originates neither: coaListener (internal/component/l2tp/plugins/authradius/coa.go) is the only site in the tree that names radius.CodeCoARequest or radius.CodeDisconnectRequest, and it only receives them | Since this represents a new request, a new Request Authenticator and Identifier MUST be used. |
| `3:3` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | What a Disconnect-Request MUST contain, an obligation on the composer. Binds the Dynamic Authorization Client, the entity originating CoA-Request and Disconnect-Request packets (RFC 5176 Section 1.3). ze originates neither: coaListener (internal/component/l2tp/plugins/authradius/coa.go) is the only site in the tree that names radius.CodeCoARequest or radius.CodeDisconnectRequest, and it only receives them. The receive-side counterpart is site 3:4, which binds ze and maps to RFC5176-2.3-5 | A Disconnect-Request MUST contain only NAS and session identification attributes. |
| `3.1:5` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS forwarding proxy. ze forwards no CoA or Disconnect packet: coaListener.handlePacket (internal/component/l2tp/plugins/authradius/coa.go) dispatches to handleCoA or handleDisconnect and both answer locally, and no other file in the tree emits a code in the 40-45 range | The forwarding proxy MUST NOT modify any other Proxy-State attributes that were in the packet; it may choose not to forward them, but it MUST NOT change their contents. |
| `3.1:6` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS forwarding proxy. ze forwards no CoA or Disconnect packet: coaListener.handlePacket (internal/component/l2tp/plugins/authradius/coa.go) dispatches to handleCoA or handleDisconnect and both answer locally, and no other file in the tree emits a code in the 40-45 range | If the forwarding proxy omits the Proxy-State attributes in the request, it MUST attach them to the response before sending it. |
| `3.1:7` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS forwarding proxy. ze forwards no CoA or Disconnect packet: coaListener.handlePacket (internal/component/l2tp/plugins/authradius/coa.go) dispatches to handleCoA or handleDisconnect and both answer locally, and no other file in the tree emits a code in the 40-45 range | When the proxy forwards a Disconnect-Request or CoA-Request, it MAY add a Proxy-State Attribute, but it MUST NOT add more than one. |
| `3.1:8` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS forwarding proxy. ze forwards no CoA or Disconnect packet: coaListener.handlePacket (internal/component/l2tp/plugins/authradius/coa.go) dispatches to handleCoA or handleDisconnect and both answer locally, and no other file in the tree emits a code in the 40-45 range | If a Proxy-State Attribute is added to a packet when forwarding the packet, the Proxy-State Attribute MUST be added after any existing Proxy-State attributes. |
| `3.1:9` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS forwarding proxy. ze forwards no CoA or Disconnect packet: coaListener.handlePacket (internal/component/l2tp/plugins/authradius/coa.go) dispatches to handleCoA or handleDisconnect and both answer locally, and no other file in the tree emits a code in the 40-45 range | The forwarding proxy MUST NOT change the order of any attributes of the same type, including Proxy-State. |
| `3.1:10` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS forwarding proxy. ze forwards no CoA or Disconnect packet: coaListener.handlePacket (internal/component/l2tp/plugins/authradius/coa.go) dispatches to handleCoA or handleDisconnect and both answer locally, and no other file in the tree emits a code in the 40-45 range | When the proxy receives a response to a CoA-Request or Disconnect- Request, it MUST remove its own Proxy-State Attribute (the last Proxy-State in the packet) before forwarding the response. |
| `3.1:11` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the RADIUS forwarding proxy. ze forwards no CoA or Disconnect packet: coaListener.handlePacket (internal/component/l2tp/plugins/authradius/coa.go) dispatches to handleCoA or handleDisconnect and both answer locally, and no other file in the tree emits a code in the 40-45 range | Since Disconnect and CoA responses are authenticated on the entire packet contents, the stripping of the Proxy-State Attribute invalidates the integrity check, so the proxy MUST recompute it. |
| `3.2:1` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | What a Disconnect-Request MUST NOT contain, an obligation on the composer. Binds the Dynamic Authorization Client, the entity originating CoA-Request and Disconnect-Request packets (RFC 5176 Section 1.3). ze originates neither: coaListener (internal/component/l2tp/plugins/authradius/coa.go) is the only site in the tree that names radius.CodeCoARequest or radius.CodeDisconnectRequest, and it only receives them. The receive side is disconnectSupportedAttrs (internal/component/l2tp/plugins/authradius/coa.go), which omits Service-Type so such a request is answered with a Disconnect-NAK under RFC5176-2.3-5 | A Service-Type Attribute MUST NOT be included within a Disconnect-Request. |
| `3.2:4` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | What an Authorize Only CoA-Request MUST contain, an obligation on the composer. Binds the Dynamic Authorization Client, the entity originating CoA-Request and Disconnect-Request packets (RFC 5176 Section 1.3). ze originates neither: coaListener (internal/component/l2tp/plugins/authradius/coa.go) is the only site in the tree that names radius.CodeCoARequest or radius.CodeDisconnectRequest, and it only receives them. The receive-side counterpart is site 3.2:5, which maps to RFC5176-3.2-1 | A CoA-Request containing a Service-Type Attribute with value "Authorize Only" MUST in addition contain only NAS or session identification attributes, as well as a State Attribute. |
| `3.2:6` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | RFC 5176 Section 3.2: "Support for a CoA-Request including a Service-Type Attribute with value \\"Authorize Only\\" is OPTIONAL on the NAS and Dynamic Authorization Client." The owner declined the feature on 2026-08-31, and handlePacket (internal/component/l2tp/plugins/authradius/coa.go) shows it: every CoA-Request carrying a Service-Type is answered with a CoA-NAK and Error-Cause 405 before any authorization change is read, so no Authorize Only exchange ever starts. The absent feature is disclosed in the RFC 5176 row of docs/features/rfc-status.md | If a CoA-Request packet including a Service-Type value of "Authorize Only" is successfully processed, the NAS MUST respond with a CoA-NAK containing a Service-Type Attribute with value "Authorize Only", and an Error-Cause Attribute with value 507 (Request Initiated). |
| `3.2:7` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | RFC 5176 Section 3.2: "Support for a CoA-Request including a Service-Type Attribute with value \\"Authorize Only\\" is OPTIONAL on the NAS and Dynamic Authorization Client." The owner declined the feature on 2026-08-31, and handlePacket (internal/component/l2tp/plugins/authradius/coa.go) shows it: every CoA-Request carrying a Service-Type is answered with a CoA-NAK and Error-Cause 405 before any authorization change is read, so no Authorize Only exchange ever starts. The absent feature is disclosed in the RFC 5176 row of docs/features/rfc-status.md | The NAS then MUST send an Access-Request to the RADIUS server including a Service-Type Attribute with value "Authorize Only", along with a State Attribute. |
| `3.3:2` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | Block-quoted RFC 2865 Section 5.44, introduced by "[RFC2865], Section 5.44 states:". The obligation is RFC 2865's and is carried by rfc/short/rfc2865.md | An Access-Request MUST contain either a User-Password or a CHAP-Password or State. |
| `3.3:3` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | The second sentence of the same block quote of RFC 2865 Section 5.44. The obligation is RFC 2865's | An Access-Request MUST NOT contain both a User-Password and a CHAP-Password. |
| `3.3:4` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | RFC 5176 Section 3.2: "Support for a CoA-Request including a Service-Type Attribute with value \\"Authorize Only\\" is OPTIONAL on the NAS and Dynamic Authorization Client." The owner declined the feature on 2026-08-31, and handlePacket (internal/component/l2tp/plugins/authradius/coa.go) shows it: every CoA-Request carrying a Service-Type is answered with a CoA-NAK and Error-Cause 405 before any authorization change is read, so no Authorize Only exchange ever starts. The absent feature is disclosed in the RFC 5176 row of docs/features/rfc-status.md. ze sends no Access-Request carrying Service-Type Authorize Only | In order to satisfy the requirements of [RFC2865], Section 5.44, an Access-Request with Service-Type Attribute with value "Authorize Only" MUST contain a State Attribute. |
| `3.3:5` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | RFC 5176 Section 3.2: "Support for a CoA-Request including a Service-Type Attribute with value \\"Authorize Only\\" is OPTIONAL on the NAS and Dynamic Authorization Client." The owner declined the feature on 2026-08-31, and handlePacket (internal/component/l2tp/plugins/authradius/coa.go) shows it: every CoA-Request carrying a Service-Type is answered with a CoA-NAK and Error-Cause 405 before any authorization change is read, so no Authorize Only exchange ever starts. The absent feature is disclosed in the RFC 5176 row of docs/features/rfc-status.md. Its first clause binds the Dynamic Authorization Client, the entity originating CoA-Request and Disconnect-Request packets (RFC 5176 Section 1.3). ze originates neither: coaListener (internal/component/l2tp/plugins/authradius/coa.go) is the only site in the tree that names radius.CodeCoARequest or radius.CodeDisconnectRequest, and it only receives them, and its second is conditioned on "the resulting Access-Request, if any", which ze never sends | In order to provide a State Attribute to the NAS, a Dynamic Authorization Client sending a CoA-Request with a Service-Type Attribute with a value of "Authorize Only" MUST include a State Attribute, and the NAS MUST send the State Attribute unmodified to the RADIUS server in the resulting Access-Request, if any. |
| `3.3:7` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | RFC 2865 Section 5.29 makes the feature optional: "If the Value is set to RADIUS-Request, upon termination of the specified service the NAS MAY send a new Access-Request to the RADIUS server, including the State attribute if any." ze performs no Termination-Action: the three non-test Access-Request producers in the tree are buildAuthAttrs (internal/component/l2tp/plugins/authradius/handler.go), (*radiusAuthenticator).Authenticate (internal/component/radius/authenticator.go) and the two doctor probes, and each builds an Access-Request at authentication time only. No code names attribute 29. The absent feature is disclosed in the RFC 5176 row of docs/features/rfc-status.md | If the NAS performs the Termination-Action by sending a new Access- Request upon termination of the current session, it MUST include the State Attribute unchanged in that Access-Request. |
| `3.3:9` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | A packet-shape rule on the CoA-Request the sender builds; RFC 5176 Section 3.6 states the same bound as the 0-1 column for State. Binds the Dynamic Authorization Client, the entity originating CoA-Request and Disconnect-Request packets (RFC 5176 Section 1.3). ze originates neither: coaListener (internal/component/l2tp/plugins/authradius/coa.go) is the only site in the tree that names radius.CodeCoARequest or radius.CodeDisconnectRequest, and it only receives them | A CoA-Request packet MUST have only zero or one State Attribute. |
| `3.4:2` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Verification of a CoA/Disconnect-ACK or -NAK, a packet ze emits and never receives. Binds the Dynamic Authorization Client, the entity originating CoA-Request and Disconnect-Request packets (RFC 5176 Section 1.3). ze originates neither: coaListener (internal/component/l2tp/plugins/authradius/coa.go) is the only site in the tree that names radius.CodeCoARequest or radius.CodeDisconnectRequest, and it only receives them | A Dynamic Authorization Client receiving a CoA/Disconnect-ACK or CoA/Disconnect-NAK with a Message-Authenticator Attribute present MUST calculate the correct value of the Message-Authenticator and silently discard the packet if it does not match the value sent. |
| `3.4:4` | `advisory-in-context` (never bound Ze): the sentence advises on applying a rule stated elsewhere and adds no obligation of its own | The response-direction Message-Authenticator, whose enclosing construction is RFC 5176 Section 3.4: "The Message-Authenticator Attribute MAY be used to authenticate and integrity-protect CoA-Request, CoA-ACK, CoA-NAK, Disconnect-Request, Disconnect-ACK, and Disconnect-NAK packets in order to prevent spoofing." coaListener.sendResponse (internal/component/l2tp/plugins/authradius/coa.go) includes no Message-Authenticator in a CoA-ACK, CoA-NAK, Disconnect-ACK or Disconnect-NAK, which the MAY permits, so the computation rule has no packet to govern | When the HMAC-MD5 message integrity check is calculated, the Message-Authenticator Attribute MUST be considered to be sixteen octets of zero. |
| `3.6:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | The legend of the Section 3.6 table of attributes. The keywords define what the 0, 0+, 0-1 and 1 columns MEAN; they state no obligation on an implementation. The obligations the table expresses are its rows | 0 This attribute MUST NOT be present in packet. 0+ Zero or more instances of this attribute MAY be present in packet. 0-1 Zero or one instance of this attribute MAY be present in packet. 1 Exactly one instance of this attribute MUST be present in packet. |
| `4:1` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | The Diameter-considerations restatement of Section 3.2's rule on what a Disconnect-Request may carry. Binds the Dynamic Authorization Client, the entity originating CoA-Request and Disconnect-Request packets (RFC 5176 Section 1.3). ze originates neither: coaListener (internal/component/l2tp/plugins/authradius/coa.go) is the only site in the tree that names radius.CodeCoARequest or radius.CodeDisconnectRequest, and it only receives them | As a result, as noted in Section 3.2, the Service-Type Attribute MUST NOT be used within a Disconnect-Request. |
| `6.1:2` | `advisory-in-context` (never bound Ze): the sentence advises on applying a rule stated elsewhere and adds no obligation of its own | The else-branch of an optional check. Its enclosing construction is RFC 5176 Section 6.1: "In situations where the Dynamic Authorization Client is co-resident with a RADIUS authentication or accounting server, a proxy MAY perform a \\"reverse path forwarding\\" (RPF) check to verify that a Disconnect-Request or CoA-Request originates from an authorized Dynamic Authorization Client." ze performs no RPF check and maintains no realm routing table, which the same section says makes an RPF check impossible for a NAS | If the source address of the Disconnect-Request or CoA-Request is within this set, then the CoA-Request or Disconnect-Request is forwarded; otherwise it MUST be silently discarded. |

## Superseded

No document obsoletes RFC 5176, so its obligations are stated where they were written.
