# RFC 7427 - Signature Authentication in the Internet Key Exchange Version 2 (IKEv2)

No entry in the public support list. Every requirement listed for RFC 7427, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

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
| Mandatory requirements (MUST level) | 4 | of 7 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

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
| Public row | No entry in the public support list |
| Automatic checks | Included |
| Requirements | 7 |
| Mandatory requirements (MUST level) | 4 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 11 |
| Tests linked to requirements | 11 |
| Recorded audit verdicts | 3 |
| Fault test records | 11 |
| Summary | `standards/rfc/short/rfc7427.md` |
| Requirement table | `standards/rfc/requirements/rfc7427.md` |
| RFC text | `standards/rfc/full/rfc7427.txt` |

## Automatic checks

Included in automatic checks: Signature Authentication in IKEv2: four MUST-level requirements. RFC7427-3-4 (Section 3 permits the Digital Signature method only once a SIGNATURE_HASH_ALGORITHMS notify has been sent and received by each peer) is tested both polarities: computeX509Auth (internal/component/ike/engine/auth.go) emits no method 14 while sa.RemoteHashAlgos is nil (no notify received), signing with the key's legacy method 1, 9, 10 or 11 instead (auth_legacy.go, RFC 8247 Section 3.1), and emits method 14 once one arrived (TestRFC7427DigitalSignatureNeedsTheNotify, TestAuthX509UsesMethod14), while PSK auth uses method 2 (TestAuthPSKCompute), and ze always sends the notify (buildSignatureHashAlgosNotify). RFC7427-4-1 (Section 4: the signer picks one algorithm the other peer sent) is tested both polarities over selectSignatureAlgorithm and computeX509Auth (TestRFC7427SignatureAlgorithmIsOneThePeerSent, TestRFC7427AuthRefusesAnAlgorithmThePeerDidNotSend). RFC7427-3-1 (ANSI X9.62 hash truncation) binds Ze as signer and verifier, and Go crypto/ecdsa (ecdsa.SignASN1, ecdsa.VerifyASN1) performs the truncation on the full digest Ze hands it: TestRFC7427ECDSAHashTruncationIsX962 has verifyRemoteAuth accept a P-256 peer's ecdsa-with-SHA384 signature over the leftmost 256 bits of the digest and refuse one over the rightmost 256. No MUST gap remains gated. docs/features/rfc-status.md carries no RFC 7427 row, which its grandfathering permits and which no change here alters.

## Published support status

No entry in the public support list, so its summary declares `| Support | - |` and docs/features/rfc-status.md carries no row for RFC 7427.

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

**Positive and negative tests (4):** [`RFC7427-4-1`](#rfc7427-4-1), [`RFC7427-3-4`](#rfc7427-3-4), [`RFC7427-3-5`](#rfc7427-3-5), [`RFC7427-3-1`](#rfc7427-3-1)

## Figures

- **MUST bar**: Ze verified 4
- **Overview bar**: Ze MUST verified 4, Not assessed 3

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
| SHOULD / MAY rows | 3 |
| SHOULD verified | 0 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 3 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc7427.json](../../../../../data/rfc/rfc7427.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC7427-4-1` | When calculating the digital signature, a peer MUST pick one algorithm sent by the other peer. (§4) | MUST | 4 | **positive:** `unit/verify` [`TestRFC7427SignatureAlgorithmIsOneThePeerSent`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_sighash_test.go#L140). **negative:** `unit/verify` [`TestRFC7427AuthRefusesAnAlgorithmThePeerDidNotSend`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_sighash_test.go#L203). **negative:** `unit/verify` [`TestRFC7427SignatureAlgorithmIsOneThePeerSent`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_sighash_test.go#L145) |
| `RFC7427-3-4` | the peer is only allowed to use this authentication method if the Notify payload of type SIGNATURE_HASH_ALGORITHMS has been sent and received by each peer. (§3) | MUST | 3 | **positive:** `unit/verify` [`TestAuthX509UsesMethod14`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_auth_test.go#L73). **positive:** `unit/verify` [`TestRFC7427DigitalSignatureNeedsTheNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_sighash_test.go#L90). **positive:** `unit/verify` [`TestRFC7427IKESAInitSendsTheSignatureHashAlgorithmsNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_notify_sent_test.go#L54). **negative:** `unit/verify` [`TestRFC7427DigitalSignatureNeedsTheNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_sighash_test.go#L96) |
| `RFC7427-3-5` | If both ends send and receive SIGNATURE_HASH_ALGORITHMS Notify payloads, and signature authentication is to be used, then the authentication method specified in this Authentication payload MUST be used. (§3) | MUST | 3 | **positive:** `unit/verify` [`TestRFC7427DigitalSignatureMethodIsUsed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_method_test.go#L31). **negative:** `unit/verify` [`TestRFC7427DigitalSignatureMethodIsUsed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_method_test.go#L32) |
| `RFC7427-3-1` | For hash truncation, the method specified in ANSI X9.62:2005 [X9.62] MUST be used. (§3) | MUST | 3 | **positive:** `unit/verify` [`TestRFC7427ECDSAHashTruncationIsX962`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_truncation_test.go#L52). **negative:** `unit/verify` [`TestRFC7427ECDSAHashTruncationIsX962`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_truncation_test.go#L57) |
| `RFC7427-4-2` | The supported hash algorithms that can be used for the signature algorithms are indicated with a Notify payload of type SIGNATURE_HASH_ALGORITHMS sent inside the IKE_SA_INIT exchange. This notification also implicitly indicates support of the new "Digital Signature" algorithm method, as well as the list of hash functions supported by the sending peer. Both ends send their list of supported hash algorithms. (§4) | SHOULD | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC7427-3-2` | When encoding the ASN.1, implementations SHOULD use the preferred format called for by the algorithm specification. If the algorithm specification says "preferredPresent", then the parameters object needs to be present, although it will be NULL if no parameters are specified. If the algorithm specification says "preferredAbsent", then the entire optional parameters object is missing. (§3) | SHOULD | 3 | **positive:** no positive test. **negative:** no negative test |
| `RFC7427-3-3` | This length field allows simple implementations to know the length of the ASN.1 object without the need to parse it, so they can use it as a binary blob to be compared against known signature algorithm ASN.1 objects. (§3) | MAY | 3 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

RFC 7427 lists no missing behavior, and every mandatory requirement included in automatic checks has a linked test.

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC7427-4-1`](#rfc7427-4-1)

When calculating the digital signature, a peer MUST pick one algorithm sent by the other peer. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: signing with a hash algorithm the peer did not list in its SIGNATURE_HASH_ALGORITHMS notify. TestRFC7427SignatureAlgorithmIsOneThePeerSent asserts selectSignatureAlgorithm returns errNoMutualHashAlgo for every list lacking a usable algorithm (SHA-1 alone, SHA2-384 alone for P-256, SHA2-256 alone for P-384, nil) and that the chosen identifier equals the one the peer sent; TestRFC7427AuthRefusesAnAlgorithmThePeerDidNotSend asserts computeX509Auth returns errNoMutualHashAlgo for a P-384 key against {2} and an RSA key against {1}. Both polarities. Residual: no computeX509Auth-level positive reads the AlgorithmIdentifier in AuthData, so the wiring from select to the encoded payload is proven only through the refusal path.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7427AuthRefusesAnAlgorithmThePeerDidNotSend`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_sighash_test.go#L203) | unit/verify | revert, verified |
| negative | [`TestRFC7427SignatureAlgorithmIsOneThePeerSent`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_sighash_test.go#L145) | unit/verify | revert, verified |
| positive | [`TestRFC7427SignatureAlgorithmIsOneThePeerSent`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_sighash_test.go#L140) | unit/verify | revert, verified |

### [`RFC7427-3-4`](#rfc7427-3-4)

the peer is only allowed to use this authentication method if the Notify payload of type SIGNATURE_HASH_ALGORITHMS has been sent and received by each peer. (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-08 (independent auditor) after 987f0e052b (Ed25519, RFC 8420). TestRFC7427IKESAInitSendsTheSignatureHashAlgorithmsNotify now expects Identity (5) in the list besides SHA2-256/384/512; it still requires exactly one SIGNATURE_HASH_ALGORITHMS notify in Ze's real request and response. computeX509Auth still checks sa.RemoteHashAlgos == nil before any key type, so an Ed25519 key cannot use method 14 without the received notify either. Records are current. Prior judgement: Re-judged after the no-notify branch changed from a refusal to a legacy signature. RFC 7427 Section 3 grants method 14 only once the notify was sent and received by each peer. Received half: TestRFC7427DigitalSignatureNeedsTheNotify drives computeX509Auth with RemoteHashAlgos nil and fails on method 14 (and pins the P-256 key's method 9), then sets a received list and requires method 14, so a computeX509Auth that ignored the notify goes red on one branch or the other. Sent half: TestRFC7427IKESAInitSendsTheSignatureHashAlgorithmsNotify parses Ze's real IKE_SA_INIT request and responder reply, each carrying exactly one notify listing 2,3,4. TestAuthX509UsesMethod14 positive, PSK uses method 2. The recorded discrimination breaks are whole-body panics, which prove only that each unit reaches its producer; the branch discrimination above is read from the assertions. Untagged support: TestParseHashAlgoNotifyShort keeps nil meaning no notify received.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7427DigitalSignatureNeedsTheNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_sighash_test.go#L96) | unit/verify | revert, verified |
| positive | [`TestAuthX509UsesMethod14`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_auth_test.go#L73) | unit/verify | revert, verified |
| positive | [`TestRFC7427IKESAInitSendsTheSignatureHashAlgorithmsNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_notify_sent_test.go#L54) | unit/verify | revert, verified |
| positive | [`TestRFC7427DigitalSignatureNeedsTheNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_sighash_test.go#L90) | unit/verify | revert, verified |

### [`RFC7427-3-5`](#rfc7427-3-5)

If both ends send and receive SIGNATURE_HASH_ALGORITHMS Notify payloads, and signature authentication is to be used, then the authentication method specified in this Authentication payload MUST be used. (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-08 (independent auditor) after ef582a7040, which only added RFC8247-3.1-4 tag comments to TestRFC7427DigitalSignatureMethodIsUsed; its body is unchanged. Records are current. Prior judgement: Re-judged after the test dropped its no-notify case and gained key types. With RemoteHashAlgos set, TestRFC7427DigitalSignatureMethodIsUsed drives computeX509Auth for RSA-2048 and ECDSA on P-256, P-384 and P-521, every key type that now has a legacy method in auth_legacy.go and auth_ecdsa.go, and fails on any of methods 1, 3, 9, 10, 11 and on anything other than 14 with non-empty data, so a legacy branch leaking past the notify goes red for each key. Dropping the no-notify case is right: RFC 7427 Section 3 conditions this sentence on both ends having sent the notify, and that case belongs to RFC7427-3-4. Finding: the negative tag is entailed by the positive's == 14 assertion over the same inputs, so the pair is one assertion in two hats; it still discriminates because the requirement is a signer obligation whose only violation is Ze's own output. Untested edge: a received notify with an empty list must not fall back to a legacy method (parseHashAlgoNotify answers []uint16{}, pinned untagged by TestParseHashAlgoNotifyShort, never through computeX509Auth). Recorded discrimination breaks are whole-body panics only.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7427DigitalSignatureMethodIsUsed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_method_test.go#L32) | unit/verify | revert, verified |
| positive | [`TestRFC7427DigitalSignatureMethodIsUsed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_method_test.go#L31) | unit/verify | revert, verified |

### [`RFC7427-3-1`](#rfc7427-3-1)

For hash truncation, the method specified in ANSI X9.62:2005 [X9.62] MUST be used. (§3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7427ECDSAHashTruncationIsX962`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_truncation_test.go#L57) | unit/verify | revert, verified |
| positive | [`TestRFC7427ECDSAHashTruncationIsX962`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_truncation_test.go#L52) | unit/verify | revert, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-21 |
| Register | prose |
| Source | standards/rfc/full/rfc7427.txt |
| Source fingerprint | afec1d0d40ee2a25 |
| Record | standards/rfc/extraction/rfc7427.json |
| Mapped sentences | 3 |
| Declined as scope | 9 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 1 | reviewed | not stated |
| `1` | not stated | 1 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `3` | not stated | 2 | reviewed | not stated |
| `4` | not stated | 1 | reviewed | not stated |
| `5` | not stated | 0 | reviewed | not stated |
| `6` | not stated | 0 | reviewed | not stated |
| `7` | not stated | 0 | reviewed | not stated |
| `8` | not stated | 0 | reviewed | not stated |
| `8.1` | not stated | 0 | reviewed | not stated |
| `8.2` | not stated | 0 | reviewed | not stated |
| `A` | not stated | 1 | reviewed | not stated |
| `A.1` | not stated | 0 | reviewed | not stated |
| `A.1.1` | not stated | 1 | reviewed | not stated |
| `A.1.2` | not stated | 1 | reviewed | not stated |
| `A.1.3` | not stated | 1 | reviewed | not stated |
| `A.1.4` | not stated | 1 | reviewed | not stated |
| `A.2` | not stated | 0 | reviewed | not stated |
| `A.2.1` | not stated | 0 | reviewed | not stated |
| `A.2.2` | not stated | 0 | reviewed | not stated |
| `A.3` | not stated | 0 | reviewed | not stated |
| `A.3.1` | not stated | 0 | reviewed | not stated |
| `A.3.2` | not stated | 0 | reviewed | not stated |
| `A.3.3` | not stated | 0 | reviewed | not stated |
| `A.3.4` | not stated | 0 | reviewed | not stated |
| `A.4` | not stated | 1 | reviewed | not stated |
| `A.4.1` | not stated | 1 | reviewed | not stated |
| `A.4.2` | not stated | 0 | reviewed | not stated |
| `A.4.3` | not stated | 0 | reviewed | not stated |
| `B` | not stated | 0 | reviewed | not stated |
| `B.1` | not stated | 0 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `front:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | RFC boilerplate: the Trust Legal Provisions notice about Simplified BSD License text in extracted code components. It is a licence term, not a protocol requirement. | Code Components extracted from this document must include Simplified BSD License text as described in Section 4.e of the Trust Legal Provisions and are provided without warranty as described in the Simplified BSD License. |
| `1:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Introduction motivation: it states why fixed per-algorithm AUTH method numbers do not scale ('will cause the number of required authentication methods to become unmanageable'), and imposes nothing. | The combination of new ECDSA groups and hash functions will cause the number of required authentication methods to become unmanageable. |
| `A:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Appendix A opens 'This section is not normative, and these values should only be used as examples.', so this sentence sets precedence rather than an obligation of its own: where the example differs from the algorithm's own specification, that specification governs (the same point Section 3 makes with SHOULD, RFC7427-3-2). | If the ASN.1 object listed in Appendix A and the ASN.1 object specified by the algorithm differ, then the algorithm specification must be used. |
| `A.1.1:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Appendix A opens 'This section is not normative, and these values should only be used as examples.', so the lowercase 'must be NULL' describes the sha1WithRSAEncryption AlgorithmIdentifier encoding that [RFC3279]/[RFC4055] define, reproduced here as an example. | Parameters are required, and they must be NULL. |
| `A.1.2:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Appendix A opens 'This section is not normative, and these values should only be used as examples.', so the lowercase 'must be NULL' describes the sha256WithRSAEncryption AlgorithmIdentifier encoding that [RFC3279]/[RFC4055] define, reproduced here as an example. | Parameters are required, and they must be NULL. |
| `A.1.3:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Appendix A opens 'This section is not normative, and these values should only be used as examples.', so the lowercase 'must be NULL' describes the sha384WithRSAEncryption AlgorithmIdentifier encoding that [RFC3279]/[RFC4055] define, reproduced here as an example. | Parameters are required, and they must be NULL. |
| `A.1.4:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Appendix A opens 'This section is not normative, and these values should only be used as examples.', so the lowercase 'must be NULL' describes the sha512WithRSAEncryption AlgorithmIdentifier encoding that [RFC3279]/[RFC4055] define, reproduced here as an example. | Parameters are required, and they must be NULL. |
| `A.4:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Appendix A opens 'This section is not normative, and these values should only be used as examples.', so the sentence describes how RSASSA-PSS encodes its identifier and parameters, as [RFC3447] Section 8.1 defines it. | With RSASSA-PSS, the algorithm object identifier must always be id-RSASSA-PSS, and the hash function and padding parameters are conveyed in the parameters (which are not optional in this case). |
| `A.4.1:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Appendix A opens 'This section is not normative, and these values should only be used as examples.', so the sentence describes the ASN.1 encoding of the RSASSA-PSS default parameter set in this example. | Parameters are empty, but the ASN.1 part of the sequence must be present. |

## Superseded

No document obsoletes RFC 7427, so its obligations are stated where they were written.
