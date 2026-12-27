# RFC 8247 - Algorithm Implementation Requirements and Usage Guidance for the Internet Key Exchange Protocol Version 2 (IKEv2)

IKEv2 algorithms. Every requirement listed for RFC 8247, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 17 | of 20 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 20 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 20 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 20 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 38 | 38 of 38 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 3 | of 20 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 20 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 20 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 20 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 20 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 20 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 20 | of 26 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 20 mandatory requirements: they add up to 20. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Audit verdicts | warn | RED on the first weak, wrong or unimplemented verdict, amber while a verdict is no longer current or a mandatory requirement is unreviewed, green when every one is judged sound and current |
| Mandatory requirements (MUST level) | outlined | outlined, with no colored edge: it is the total the other cards are counted against, not a measure, and a larger one is neither good news nor bad |

## At a glance

| Field | Value |
|---|---|
| Public row | IKEv2 algorithms |
| Automatic checks | Included |
| Requirements | 26 |
| Mandatory requirements (MUST level) | 20 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 3 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 38 |
| Tests linked to requirements | 38 |
| Recorded audit verdicts | 1 |
| Fault test records | 38 |
| Summary | `standards/rfc/short/rfc8247.md` |
| Requirement table | `standards/rfc/requirements/rfc8247.md` |
| RFC text | `standards/rfc/full/rfc8247.txt` |

## Automatic checks

Included in automatic checks: IKEv2 algorithm requirements: twenty MUST-level rows, every one classified. Three are {gap}: PRF_HMAC_SHA1 (RFC8247-2.2-2) and AUTH_HMAC_SHA1_96 (RFC8247-2.3-2) are MUST- and the IKE SA registries in internal/component/ike/crypto/transform.go admit neither, and RSASSA-PSS (RFC8247-3.2-2) is absent from internal/component/ike/engine/auth.go hashFromAlgID. The others are met by those registries and by auth.go and owe tagged tests. The groups 23 and 24 check is conditional on groups ze does not offer (feature-out-of-scope in the extraction).

## Published support status

**Area:** IKEv2 algorithms

**Test verification:** 17 of 20 MUST proven

**Evidence:** unit 17

**Unmet:** RFC8247-2.2-2, RFC8247-2.3-2, RFC8247-3.2-2


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 17 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 3 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **20** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (17):** [`RFC8247-2.1-1`](#rfc8247-2.1-1), [`RFC8247-2.1-2`](#rfc8247-2.1-2), [`RFC8247-2.1-3`](#rfc8247-2.1-3), [`RFC8247-2.1-4`](#rfc8247-2.1-4), [`RFC8247-2.2-1`](#rfc8247-2.2-1), [`RFC8247-2.2-3`](#rfc8247-2.2-3), [`RFC8247-2.3-1`](#rfc8247-2.3-1), [`RFC8247-2.3-3`](#rfc8247-2.3-3), [`RFC8247-2.3-4`](#rfc8247-2.3-4), [`RFC8247-2.4-1`](#rfc8247-2.4-1), [`RFC8247-2.4-2`](#rfc8247-2.4-2), [`RFC8247-2.4-3`](#rfc8247-2.4-3), [`RFC8247-3.1-1`](#rfc8247-3.1-1), [`RFC8247-3.1-2`](#rfc8247-3.1-2), [`RFC8247-3.1.1-1`](#rfc8247-3.1.1-1), [`RFC8247-3.2-1`](#rfc8247-3.2-1), [`RFC8247-3.2-3`](#rfc8247-3.2-3)

**Annotated (including scoped evidence) (3):** [`RFC8247-2.2-2`](#rfc8247-2.2-2), [`RFC8247-2.3-2`](#rfc8247-2.3-2), [`RFC8247-3.2-2`](#rfc8247-3.2-2)

## Figures

- **MUST bar**: Ze verified 17, Not built 3
- **Overview bar**: Ze MUST verified 17, SHOULD verified 1, Not assessed 5, Not built 3

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 20 |
| MUST rows kept (the MUST bar) | 20 |
| Ze verified | 17 |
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
| SHOULD / MAY rows | 6 |
| SHOULD verified | 1 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 5 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc8247.json](../../../../../data/rfc/rfc8247.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC8247-2.1-1` | Algorithms that are not AEAD MUST be used in conjunction with one of the integrity algorithms in Section 2.3. (§2.1) | MUST | 2.1 | **positive:** `unit/verify` [`TestRFC8247NonAEADCipherNeedsIntegrity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L72). **negative:** `unit/verify` [`TestRFC8247NonAEADCipherNeedsIntegrity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L65) |
| `RFC8247-2.1-2` | ENCR_AES_CBC is raised from SHOULD+ for 128-bit keys and MAY for 256-bit keys in [RFC4307] to MUST. (§2.1) | MUST | 2.1 | **positive:** `unit/verify` [`TestRFC8247AESCBCKeysTheIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc8247_aes_cbc_sk_test.go#L82). **negative:** `unit/verify` [`TestRFC8247AESCBCKeysTheIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc8247_aes_cbc_sk_test.go#L146) |
| `RFC8247-2.1-3` | It provides no meaningful security whatsoever and, therefore, MUST NOT be implemented. (§2.1) | MUST NOT | 2.1 | **positive:** `unit/verify` [`TestRFC8247IKERefusesENCRDESAndENCRNULL`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L127). **negative:** `unit/verify` [`TestRFC8247IKERefusesENCRDESAndENCRNULL`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L111) |
| `RFC8247-2.1-4` | This was fixed and this document now lists ENCR_NULL as MUST NOT. (§2.1) | MUST NOT | 2.1 | **positive:** `unit/verify` [`TestRFC8247IKERefusesENCRDESAndENCRNULL`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L129). **negative:** `unit/verify` [`TestRFC8247IKERefusesENCRDESAndENCRNULL`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L119) |
| `RFC8247-2.2-1` | PRF_HMAC_SHA2_256 MUST be implemented in order to replace SHA1 and PRF_HMAC_SHA1. (§2.2) | MUST | 2.2 | **positive:** `unit/verify` [`TestRFC8247PRFHMACSHA2256`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L141). **negative:** `unit/verify` [`TestRFC8247PRFHMACSHA2256`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L169) |
| `RFC8247-2.2-2` | PRF_HMAC_SHA1 has been downgraded from MUST in RFC 4307 to MUST-, as cryptographic attacks against SHA1 are increasing, resulting in an industry-wide trend to deprecate its usage. (§2.2) | MUST | 2.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** MUST- means the same as MUST (Section 1.1), and ze's IKE PRF registry holds HMAC-SHA2-256, 384 and 512 only; internal/component/ike/crypto/transform.go prfRegistry |
| `RFC8247-2.2-3` | PRF_HMAC_MD5 has been downgraded from MAY in RFC 4307 to MUST NOT. (§2.2) | MUST NOT | 2.2 | **positive:** `unit/verify` [`TestRFC8247IKERefusesPRFHMACMD5`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L205). **negative:** `unit/verify` [`TestRFC8247IKERefusesPRFHMACMD5`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L186) |
| `RFC8247-2.3-1` | AUTH_HMAC_SHA2_256_128 MUST be implemented in order to replace AUTH_HMAC_SHA1_96. (§2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestRFC8247IntegrityHMACSHA2256128`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L218). **negative:** `unit/verify` [`TestRFC8247IntegrityHMACSHA2256128`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L246) |
| `RFC8247-2.3-2` | AUTH_HMAC_SHA1_96 has been downgraded from MUST in RFC 4307 to MUST- as cryptographic attacks against SHA1 are increasing, resulting in an industry-wide trend to deprecate its usage. (§2.3) | MUST | 2.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** MUST- means the same as MUST (Section 1.1), and AUTH_HMAC_SHA1_96 sits in the ESP-only registry, so an IKE SA can neither offer nor accept it; internal/component/ike/crypto/transform.go espOnlyIntegrityRegistry |
| `RFC8247-2.3-3` | These have been downgraded to MUST NOT. (§2.3) | MUST NOT | 2.3 | **positive:** `unit/verify` [`TestRFC8247IKERefusesDESMACAndMD5Integrity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L296). **negative:** `unit/verify` [`TestRFC8247IKERefusesDESMACAndMD5Integrity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L287) |
| `RFC8247-2.3-4` | AUTH_HMAC_MD5_96 is also demoted to MUST NOT. (§2.3) | MUST NOT | 2.3 | **positive:** `unit/verify` [`TestRFC8247IKERefusesDESMACAndMD5Integrity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L298). **negative:** `unit/verify` [`TestRFC8247IKERefusesDESMACAndMD5Integrity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L292) |
| `RFC8247-2.4-1` | Group 14 or the 2048-bit MODP Group is raised from SHOULD+ in RFC 4307 to MUST as a replacement for the 1024-bit MODP Group. (§2.4) | MUST | 2.4 | **positive:** `unit/verify` [`TestRFC8247DHGroup14`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L310). **negative:** `unit/verify` [`TestRFC8247DHGroup14`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L352) |
| `RFC8247-2.4-2` | It has, therefore, been downgraded to MUST NOT. (§2.4) | MUST NOT | 2.4 | **positive:** `unit/verify` [`TestRFC8247IKERefusesDHGroups1And22`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L390). **negative:** `unit/verify` [`TestRFC8247IKERefusesDHGroups1And22`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L382) |
| `RFC8247-2.4-3` | This has resulted in group 22 to be demoted to MUST NOT. (§2.4) | MUST NOT | 2.4 | **positive:** `unit/verify` [`TestRFC8247IKERefusesDHGroups1And22`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L392). **negative:** `unit/verify` [`TestRFC8247IKERefusesDHGroups1And22`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L386) |
| `RFC8247-3.1-1` | RSA Digital Signature is widely deployed and, therefore, kept for interoperability. (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC8247LegacyRSAVerifiesSHA1`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc8247_legacy_auth_test.go#L246). **positive:** `unit/verify` [`TestRFC8247LegacySignatureWithoutNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc8247_legacy_auth_test.go#L71). **negative:** `unit/verify` [`TestRFC8247LegacyRSAVerifiesSHA1`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc8247_legacy_auth_test.go#L247). **negative:** `unit/verify` [`TestRFC8247LegacySignatureWithoutNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc8247_legacy_auth_test.go#L72) |
| `RFC8247-3.1-2` | Shared Key Message Integrity Code is widely deployed and mandatory to implement in the IKEv2 in RFC 7296. The status remains MUST. (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC8247SharedKeyAuth`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ike_auth_algorithms_test.go#L39). **negative:** `unit/verify` [`TestRFC8247SharedKeyAuth`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ike_auth_algorithms_test.go#L56) |
| `RFC8247-3.1.1-1` | IKEv2 [RFC7296] mandates support for the RSA keys of the bit size 1024 or 2048 (§3.1.1) | MUST | 3.1.1 | **positive:** `unit/verify` [`TestRFC8247RSAKeySizes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ike_auth_algorithms_test.go#L78). **negative:** `unit/verify` [`TestRFC8247RSAKeySizes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ike_auth_algorithms_test.go#L88) |
| `RFC8247-3.2-1` | When a Digital Signature authentication method is implemented, the following recommendations are applied for hash functions: (§3.2) | MUST | 3.2 | **positive:** `unit/verify` [`TestRFC8247SignatureHashes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ike_auth_algorithms_test.go#L125). **negative:** `unit/verify` [`TestRFC8247SignatureHashes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ike_auth_algorithms_test.go#L133) |
| `RFC8247-3.2-2` | When the Digital Signature authentication method is used with RSA signature algorithm, RSASSA-PSS MUST be supported and RSASSA- PKCS1-v1.5 MAY be supported. (§3.2) | MUST | 3.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze recognises only the sha256WithRSAEncryption, sha384WithRSAEncryption and sha512WithRSAEncryption identifiers and verifies with rsa.VerifyPKCS1v15, so no RSASSA-PSS signature is produced or accepted; internal/component/ike/engine/auth.go hashFromAlgID |
| `RFC8247-3.2-3` | These recommendations are applied only if the Digital Signature authentication method is implemented. (§3.2) | MUST NOT | 3.2 | **positive:** `unit/verify` [`TestRFC8247SignatureHashes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ike_auth_algorithms_test.go#L169). **negative:** `unit/verify` [`TestRFC8247SignatureHashes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ike_auth_algorithms_test.go#L140) |
| `RFC8247-2.4-6` | Group 2 or the 1024-bit MODP Group has been downgraded from MUST- in RFC 4307 to SHOULD NOT. (§2.4) | SHOULD NOT | 2.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC8247-2.4-7` | Groups 23 and 24 have been demoted to SHOULD NOT and are expected to be further downgraded in the near future to MUST NOT. (§2.4) | SHOULD NOT | 2.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC8247-3.1-3` | They are currently at SHOULD NOT and are expected to be downgraded to MUST NOT in the future. (§3.1) | SHOULD NOT | 3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8247-3.1-4` | Digital Signature [RFC7427] is expected to be promoted as it provides hash function, signature format, and algorithm agility.  Its current status is SHOULD. (§3.1) | SHOULD | 3.1 | **positive:** `unit/verify` [`TestRFC7427DigitalSignatureMethodIsUsed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_method_test.go#L33). **negative:** `unit/verify` [`TestRFC7427DigitalSignatureMethodIsUsed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_method_test.go#L34) |
| `RFC8247-3.1.1-2` | Since these signatures only have value in real time and need no future protection, smaller keys were kept at SHOULD NOT instead of MUST NOT. (§3.1.1) | SHOULD NOT | 3.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8247-2.1-5` | ENCR_3DES has been downgraded from RFC 4307 MUST- to MAY. (§2.1) | MAY | 2.1 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC8247-2.2-2`](#rfc8247-2.2-2) PRF_HMAC_SHA1 has been downgraded from MUST in RFC 4307 to MUST-, as cryptographic attacks against SHA1 are increasing, resulting in an industry-wide trend to deprecate its usage. (§2.2) | {gap}, no test | MUST- means the same as MUST (Section 1.1), and ze's IKE PRF registry holds HMAC-SHA2-256, 384 and 512 only; internal/component/ike/crypto/transform.go prfRegistry |
| [`RFC8247-2.3-2`](#rfc8247-2.3-2) AUTH_HMAC_SHA1_96 has been downgraded from MUST in RFC 4307 to MUST- as cryptographic attacks against SHA1 are increasing, resulting in an industry-wide trend to deprecate its usage. (§2.3) | {gap}, no test | MUST- means the same as MUST (Section 1.1), and AUTH_HMAC_SHA1_96 sits in the ESP-only registry, so an IKE SA can neither offer nor accept it; internal/component/ike/crypto/transform.go espOnlyIntegrityRegistry |
| [`RFC8247-3.2-2`](#rfc8247-3.2-2) When the Digital Signature authentication method is used with RSA signature algorithm, RSASSA-PSS MUST be supported and RSASSA- PKCS1-v1.5 MAY be supported. (§3.2) | {gap}, no test | ze recognises only the sha256WithRSAEncryption, sha384WithRSAEncryption and sha512WithRSAEncryption identifiers and verifies with rsa.VerifyPKCS1v15, so no RSASSA-PSS signature is produced or accepted; internal/component/ike/engine/auth.go hashFromAlgID |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC8247-2.1-1`](#rfc8247-2.1-1)

Algorithms that are not AEAD MUST be used in conjunction with one of the integrity algorithms in Section 2.3. (§2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8247NonAEADCipherNeedsIntegrity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L65) | unit/verify | revert, verified |
| positive | [`TestRFC8247NonAEADCipherNeedsIntegrity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L72) | unit/verify | revert, verified |

### [`RFC8247-2.1-2`](#rfc8247-2.1-2)

ENCR_AES_CBC is raised from SHOULD+ for 128-bit keys and MAY for 256-bit keys in [RFC4307] to MUST. (§2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8247AESCBCKeysTheIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc8247_aes_cbc_sk_test.go#L146) | unit/verify | mutant, verified |
| positive | [`TestRFC8247AESCBCKeysTheIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc8247_aes_cbc_sk_test.go#L82) | unit/verify | revert, verified |

### [`RFC8247-2.1-3`](#rfc8247-2.1-3)

It provides no meaningful security whatsoever and, therefore, MUST NOT be implemented. (§2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8247IKERefusesENCRDESAndENCRNULL`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L111) | unit/verify | revert, verified |
| positive | [`TestRFC8247IKERefusesENCRDESAndENCRNULL`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L127) | unit/verify | revert, verified |

### [`RFC8247-2.1-4`](#rfc8247-2.1-4)

This was fixed and this document now lists ENCR_NULL as MUST NOT. (§2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8247IKERefusesENCRDESAndENCRNULL`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L119) | unit/verify | revert, verified |
| positive | [`TestRFC8247IKERefusesENCRDESAndENCRNULL`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L129) | unit/verify | revert, verified |

### [`RFC8247-2.2-1`](#rfc8247-2.2-1)

PRF_HMAC_SHA2_256 MUST be implemented in order to replace SHA1 and PRF_HMAC_SHA1. (§2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8247PRFHMACSHA2256`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L169) | unit/verify | revert, verified |
| positive | [`TestRFC8247PRFHMACSHA2256`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L141) | unit/verify | revert, verified |

### [`RFC8247-2.2-2`](#rfc8247-2.2-2)

PRF_HMAC_SHA1 has been downgraded from MUST in RFC 4307 to MUST-, as cryptographic attacks against SHA1 are increasing, resulting in an industry-wide trend to deprecate its usage. (§2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8247-2.2-2, so there is no linked test.

### [`RFC8247-2.2-3`](#rfc8247-2.2-3)

PRF_HMAC_MD5 has been downgraded from MAY in RFC 4307 to MUST NOT. (§2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8247IKERefusesPRFHMACMD5`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L186) | unit/verify | revert, verified |
| positive | [`TestRFC8247IKERefusesPRFHMACMD5`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L205) | unit/verify | revert, verified |

### [`RFC8247-2.3-1`](#rfc8247-2.3-1)

AUTH_HMAC_SHA2_256_128 MUST be implemented in order to replace AUTH_HMAC_SHA1_96. (§2.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8247IntegrityHMACSHA2256128`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L246) | unit/verify | revert, verified |
| positive | [`TestRFC8247IntegrityHMACSHA2256128`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L218) | unit/verify | revert, verified |

### [`RFC8247-2.3-2`](#rfc8247-2.3-2)

AUTH_HMAC_SHA1_96 has been downgraded from MUST in RFC 4307 to MUST- as cryptographic attacks against SHA1 are increasing, resulting in an industry-wide trend to deprecate its usage. (§2.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8247-2.3-2, so there is no linked test.

### [`RFC8247-2.3-3`](#rfc8247-2.3-3)

These have been downgraded to MUST NOT. (§2.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8247IKERefusesDESMACAndMD5Integrity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L287) | unit/verify | revert, verified |
| positive | [`TestRFC8247IKERefusesDESMACAndMD5Integrity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L296) | unit/verify | revert, verified |

### [`RFC8247-2.3-4`](#rfc8247-2.3-4)

AUTH_HMAC_MD5_96 is also demoted to MUST NOT. (§2.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8247IKERefusesDESMACAndMD5Integrity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L292) | unit/verify | revert, verified |
| positive | [`TestRFC8247IKERefusesDESMACAndMD5Integrity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L298) | unit/verify | revert, verified |

### [`RFC8247-2.4-1`](#rfc8247-2.4-1)

Group 14 or the 2048-bit MODP Group is raised from SHOULD+ in RFC 4307 to MUST as a replacement for the 1024-bit MODP Group. (§2.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8247DHGroup14`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L352) | unit/verify | revert, verified |
| positive | [`TestRFC8247DHGroup14`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L310) | unit/verify | revert, verified |

### [`RFC8247-2.4-2`](#rfc8247-2.4-2)

It has, therefore, been downgraded to MUST NOT. (§2.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8247IKERefusesDHGroups1And22`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L382) | unit/verify | revert, verified |
| positive | [`TestRFC8247IKERefusesDHGroups1And22`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L390) | unit/verify | revert, verified |

### [`RFC8247-2.4-3`](#rfc8247-2.4-3)

This has resulted in group 22 to be demoted to MUST NOT. (§2.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8247IKERefusesDHGroups1And22`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L386) | unit/verify | revert, verified |
| positive | [`TestRFC8247IKERefusesDHGroups1And22`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc8247_ike_algorithms_test.go#L392) | unit/verify | revert, verified |

### [`RFC8247-3.1-1`](#rfc8247-3.1-1)

RSA Digital Signature is widely deployed and, therefore, kept for interoperability. (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged after TestRFC8247LegacyRSAVerifiesSHA1 moved to verifyRemoteAuth. RFC 8247 Section 3.1 keeps RSA Digital Signature (method 1) at MUST; RFC 7296 Section 3.8 defines it as RSASSA-PKCS1-v1_5 with SHA-1 as the SHOULD default. Send side: TestRFC8247LegacySignatureWithoutNotify drives computeX509Auth with no notify and an RSA key and requires method 1, the bare modulus-length signature, accepted by verifyLegacyRSAAuth and by rsa.VerifyPKCS1v15 with crypto.SHA1 over the signed octets, so a wrong method, a DER prefix, a SHA-2 hash or the wrong octets go red. Receive side: TestRFC8247LegacyRSAVerifiesSHA1 hands verifyRemoteAuth a method 1 AUTH over the remote party's signed octets (computeSignedOctets with !IsInitiator) and requires SHA-1 and SHA-256 signatures to verify and a SHA-1 signature over other octets to fail with errSignatureFailed, so deleting the method 1 case of verifyRemoteAuth's switch or an accept-all verifier goes red; the earlier dispatch gap is closed. Remaining note: of the send-side negatives, 'notify received yields 14' is RFC7427-3-5's obligation and 'fails over other octets' is a property of rsa.VerifyPKCS1v15; the receive-side negative is the discriminating one. Untagged support: interop scenarios x509-legacy-rsa-signature and x509-legacy-rsa-signature-ze-responder against strongSwan with RFC 7427 disabled.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8247LegacyRSAVerifiesSHA1`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc8247_legacy_auth_test.go#L247) | unit/verify | revert, verified |
| negative | [`TestRFC8247LegacySignatureWithoutNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc8247_legacy_auth_test.go#L72) | unit/verify | revert, verified |
| positive | [`TestRFC8247LegacyRSAVerifiesSHA1`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc8247_legacy_auth_test.go#L246) | unit/verify | revert, verified |
| positive | [`TestRFC8247LegacySignatureWithoutNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc8247_legacy_auth_test.go#L71) | unit/verify | revert, verified |

### [`RFC8247-3.1-2`](#rfc8247-3.1-2)

Shared Key Message Integrity Code is widely deployed and mandatory to implement in the IKEv2 in RFC 7296. The status remains MUST. (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8247SharedKeyAuth`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ike_auth_algorithms_test.go#L56) | unit/verify | revert, verified |
| positive | [`TestRFC8247SharedKeyAuth`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ike_auth_algorithms_test.go#L39) | unit/verify | revert, verified |

### [`RFC8247-3.1.1-1`](#rfc8247-3.1.1-1)

IKEv2 [RFC7296] mandates support for the RSA keys of the bit size 1024 or 2048 (§3.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8247RSAKeySizes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ike_auth_algorithms_test.go#L88) | unit/verify | revert, verified |
| positive | [`TestRFC8247RSAKeySizes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ike_auth_algorithms_test.go#L78) | unit/verify | revert, verified |

### [`RFC8247-3.2-1`](#rfc8247-3.2-1)

When a Digital Signature authentication method is implemented, the following recommendations are applied for hash functions: (§3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8247SignatureHashes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ike_auth_algorithms_test.go#L133) | unit/verify | revert, verified |
| positive | [`TestRFC8247SignatureHashes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ike_auth_algorithms_test.go#L125) | unit/verify | revert, verified |

### [`RFC8247-3.2-2`](#rfc8247-3.2-2)

When the Digital Signature authentication method is used with RSA signature algorithm, RSASSA-PSS MUST be supported and RSASSA- PKCS1-v1.5 MAY be supported. (§3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8247-3.2-2, so there is no linked test.

### [`RFC8247-3.2-3`](#rfc8247-3.2-3)

These recommendations are applied only if the Digital Signature authentication method is implemented. (§3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8247SignatureHashes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ike_auth_algorithms_test.go#L140) | unit/verify | revert, verified |
| positive | [`TestRFC8247SignatureHashes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ike_auth_algorithms_test.go#L169) | unit/verify | revert, verified |

### [`RFC8247-3.1-4`](#rfc8247-3.1-4)

Digital Signature [RFC7427] is expected to be promoted as it provides hash function, signature format, and algorithm agility.  Its current status is SHOULD. (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7427DigitalSignatureMethodIsUsed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_method_test.go#L34) | unit/verify | revert, verified |
| positive | [`TestRFC7427DigitalSignatureMethodIsUsed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7427_method_test.go#L33) | unit/verify | revert, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | RFCContinuation (session ses_e640edc6effeAAkQ560zO43PMs) |
| Signed off | 2026-11-04 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc8247.txt |
| Source fingerprint | 1faf9eb5ca639556 |
| Record | standards/rfc/extraction/rfc8247.json |
| Mapped sentences | 20 |
| Declined as scope | 21 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | title, status and table of contents | 0 | skipped (front-matter) | title, status and table of contents |
| `1` | not stated | 0 | reviewed | not stated |
| `1.1` | not stated | 5 | reviewed | not stated |
| `1.2` | not stated | 0 | reviewed | not stated |
| `1.3` | not stated | 2 | reviewed | not stated |
| `1.4` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `2.1` | not stated | 6 | reviewed | not stated |
| `2.2` | not stated | 4 | reviewed | not stated |
| `2.3` | not stated | 5 | reviewed | not stated |
| `2.4` | not stated | 8 | reviewed | not stated |
| `2.5` | not stated | 1 | reviewed | not stated |
| `3` | not stated | 0 | reviewed | not stated |
| `3.1` | not stated | 3 | reviewed | RFC8247-3.1-4 is read from the Digital Signature paragraph of Section 3.1: "Digital Signature [RFC7427] is expected to be promoted as it provides hash function, signature format, and algorithm agility.  Its current status is SHOULD." The rfc2119 inventory derives MUST-level sites, so this SHOULD-only paragraph has no derived site locator; the existing section-level unsourced-ids mechanism preserves the optional row's source association without inventing one. |
| `3.1.1` | not stated | 2 | reviewed | not stated |
| `3.2` | not stated | 4 | reviewed | not stated |
| `4` | not stated | 0 | reviewed | not stated |
| `5` | not stated | 1 | reviewed | not stated |
| `6` | IANA considerations | 0 | skipped (iana) | IANA considerations |
| `7` | references | 0 | skipped (references) | references |
| `7.1` | normative references | 0 | skipped (references) | normative references |
| `7.2` | informative references | 0 | skipped (references) | informative references |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `1.1:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | defines the requirement levels this document uses (Section 1.1) or states the authors' expectation for future revisions (Section 1.3); it obliges no implementer | When used in the tables in this document, these terms indicate that the listed algorithm MUST, MUST NOT, SHOULD, SHOULD NOT, or MAY be implemented as part of an IKEv2 implementation. |
| `1.1:2` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | defines the requirement levels this document uses (Section 1.1) or states the authors' expectation for future revisions (Section 1.3); it obliges no implementer | However, it is likely that an algorithm marked as SHOULD+ will be promoted at some future time to be a MUST. |
| `1.1:3` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | defines the requirement levels this document uses (Section 1.1) or states the authors' expectation for future revisions (Section 1.3); it obliges no implementer | MUST- This term means the same as MUST. |
| `1.1:4` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | defines the requirement levels this document uses (Section 1.1) or states the authors' expectation for future revisions (Section 1.3); it obliges no implementer | However, it is expected at some point that this algorithm will no longer be a MUST in a future document. |
| `1.1:5` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | defines the requirement levels this document uses (Section 1.1) or states the authors' expectation for future revisions (Section 1.3); it obliges no implementer | Although its status will be determined at a later time, it is reasonable to expect that if a future revision of a document alters the status of a MUST- algorithm, it will remain at least a SHOULD or a SHOULD- level. |
| `1.3:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | defines the requirement levels this document uses (Section 1.1) or states the authors' expectation for future revisions (Section 1.3); it obliges no implementer | Unless there are strong security reasons, an algorithm is expected to be downgraded from MUST to MUST- or SHOULD, instead of MUST NOT. |
| `1.3:2` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | defines the requirement levels this document uses (Section 1.1) or states the authors' expectation for future revisions (Section 1.3); it obliges no implementer | Similarly, an algorithm that has not been mentioned as mandatory-to- implement is expected to be introduced with a SHOULD instead of a MUST. |
| `2.1:3` | `advisory-in-context` (never bound Ze): the sentence advises on applying a rule stated elsewhere and adds no obligation of its own | the enclosing construction is "ENCR_3DES has been downgraded from RFC 4307 MUST- to MAY": the capitalised MUST names the level the algorithm held in the obsoleted RFC or the level it may reach later; the grade the sentence assigns today is advisory | ENCR_3DES has been downgraded from RFC 4307 MUST- to MAY. |
| `2.1:5` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | restates the ENCR_NULL MUST NOT that the next sentence of Section 2.1 grades | ENCR_NULL was incorrectly specified as MAY in RFC 4307, even when [RFC7296], Section 5 clearly states that it MUST NOT be used. |
| `2.2:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | the Section 2.2 table; each graded row is captured by the prose sentences that follow it | +-------------------+----------+---------+ \| Name \| Status \| Comment \| +-------------------+----------+---------+ \| PRF_HMAC_SHA2_256 \| MUST \| \| \| PRF_HMAC_SHA2_512 \| SHOULD+ \| \| \| PRF_HMAC_SHA1 \| MUST- \| \| \| PRF_AES128_XCBC \| SHOULD \| (IoT) \| \| PRF_HMAC_MD5 \| MUST NOT \| \| +-------------------+----------+---------+ |
| `2.3:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | the Section 2.3 table; each graded row is captured by the prose sentences that follow it | +------------------------+----------+---------+ \| Name \| Status \| Comment \| +------------------------+----------+---------+ \| AUTH_HMAC_SHA2_256_128 \| MUST \| \| \| AUTH_HMAC_SHA2_512_256 \| SHOULD \| \| \| AUTH_HMAC_SHA1_96 \| MUST- \| \| \| AUTH_AES_XCBC_96 \| SHOULD \| (IoT) \| \| AUTH_HMAC_MD5_96 \| MUST NOT \| \| \| AUTH_DES_MAC \| MUST NOT \| \| \| AUTH_KPDK_MD5 \| MUST NOT \| \| +------------------------+----------+---------+ |
| `2.4:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | the Section 2.4 table; each graded group is captured by the prose sentences that follow it | This differs from attacks that need to be executed during the authentication that must be performed online and in near real time. +--------+---------------------------------------------+------------+ \| Number \| Description \| Status \| +--------+---------------------------------------------+------------+ \| 14 \| 2048-bit MODP Group \| MUST \| \| 19 \| 256-bit random ECP group \| SHOULD \| \| 5 \| 1536-bit MODP Group \| SHOULD NOT \| \| 2 \| 1024-bit MODP Group \| SHOULD NOT \| \| 1 \| 768-bit MODP Group \| MUST NOT \| \| 22 \| 1024-bit MODP Group with 160-bit Prime \| MUST NOT \| \| \| Order Subgroup \| \| \| 23 \| 2048-bit MODP Group with 224-bit Prime \| SHOULD NOT \| \| \| Order Subgroup \| \| \| 24 \| 2048-bit MODP Group with 256-bit Prime \| SHOULD NOT \| \| \| Order Subgroup \| \| +--------+---------------------------------------------+------------+ |
| `2.4:3` | `advisory-in-context` (never bound Ze): the sentence advises on applying a rule stated elsewhere and adds no obligation of its own | the enclosing construction is "downgraded from MUST- in RFC 4307 to SHOULD NOT": the capitalised MUST names the level the algorithm held in the obsoleted RFC or the level it may reach later; the grade the sentence assigns today is advisory | Group 2 or the 1024-bit MODP Group has been downgraded from MUST- in RFC 4307 to SHOULD NOT. |
| `2.4:4` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | predicts a future downgrade of group 2 and grades nothing today | It is expected in the near future to be downgraded to MUST NOT. |
| `2.4:7` | `advisory-in-context` (never bound Ze): the sentence advises on applying a rule stated elsewhere and adds no obligation of its own | the enclosing construction is "Groups 23 and 24 have been demoted to SHOULD NOT": the capitalised MUST names the level the algorithm held in the obsoleted RFC or the level it may reach later; the grade the sentence assigns today is advisory | Groups 23 and 24 have been demoted to SHOULD NOT and are expected to be further downgraded in the near future to MUST NOT. |
| `2.4:8` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | "Groups 23 and 24 have been demoted to SHOULD NOT": the RFC 6989 small-subgroup check is owed only when those groups are used, and ze offers neither (internal/component/ike/crypto/transform.go dhGroupRegistry holds 14, 19 and 20). The absent groups are disclosed on docs/features/rfc-status.md through the Support remaining row of rfc/short/rfc8247.md | Since groups 23 and 24 have small subgroups, the checks specified in the first bullet point of Section 2.2 of "Additional Diffie-Hellman Tests for the Internet Key Exchange Protocol Version 2 (IKEv2)" [RFC6989] MUST be done when these groups are used. |
| `2.5:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | the Section 2.5 change summary restates the levels graded in Sections 2.1 to 2.4 | +---------------------+--------------------------+------------+ \| Algorithm \| RFC 4307 \| RFC 8247 \| +---------------------+--------------------------+------------+ \| ENCR_3DES \| MUST- \| MAY \| \| ENCR_NULL \| MUST NOT (per [Err1937]) \| MUST NOT \| \| ENCR_AES_CBC \| SHOULD+ \| MUST \| \| ENCR_AES_CTR \| SHOULD \| MAY(*) \| \| PRF_HMAC_MD5 \| MAY \| MUST NOT \| \| PRF_HMAC_SHA1 \| MUST \| MUST- \| \| PRF_AES128_XCBC \| SHOULD+ \| SHOULD \| \| AUTH_HMAC_MD5_96 \| MAY \| MUST NOT \| \| AUTH_HMAC_SHA1_96 \| MUST \| MUST- \| \| AUTH_AES_XCBC_96 \| SHOULD+ \| SHOULD \| \| Group 2 (1024-bit) \| MUST- \| SHOULD NOT \| \| Group 14 (2048-bit) \| SHOULD+ \| MUST \| +---------------------+--------------------------+------------+ |
| `3.1:3` | `advisory-in-context` (never bound Ze): the sentence advises on applying a rule stated elsewhere and adds no obligation of its own | the enclosing construction is "They are currently at SHOULD NOT": the capitalised MUST names the level the algorithm held in the obsoleted RFC or the level it may reach later; the grade the sentence assigns today is advisory | They are currently at SHOULD NOT and are expected to be downgraded to MUST NOT in the future. |
| `3.1.1:2` | `advisory-in-context` (never bound Ze): the sentence advises on applying a rule stated elsewhere and adds no obligation of its own | the enclosing construction is "smaller keys were kept at SHOULD NOT instead of MUST NOT": the capitalised MUST names the level the algorithm held in the obsoleted RFC or the level it may reach later; the grade the sentence assigns today is advisory | Since these signatures only have value in real time and need no future protection, smaller keys were kept at SHOULD NOT instead of MUST NOT. |
| `3.2:4` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | the footnote to the Section 3.2 table restates its MUST NOT rows for the SHA-1 based algorithms | (*) Empty or Default parameters means it is using SHA1, which is at the MUST NOT level. |
| `5:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Security Considerations describe the algorithms graded MUST or SHOULD in quotation; no obligation is stated | The algorithms identified in this document as "MUST implement" or "SHOULD implement" are not known to be broken at the current time, and cryptographic research so far leads us to believe that they will likely remain secure into the foreseeable future. |

## Superseded

No document obsoletes RFC 8247, so its obligations are stated where they were written.
