# RFC 6071 - IP Security (IPsec) and Internet Key Exchange (IKE) Document Roadmap

No entry in the public support list. Every requirement listed for RFC 6071, the tests linked to it, and their recorded reviews. This summary is excluded from automatic compliance checks.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 0 | of 8 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 8 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 8 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 8 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 0 | 0 of 0 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 8 | of 8 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 8 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 8 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 8 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 8 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 8 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level), not checked | 8 | of 20 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements listed in this summary. This RFC is excluded from automatic checks (foundation), so these requirements are not checked. The counts above show what the summary records. |

The 9 counts marked as a part above are the whole of the 8 mandatory requirements: they add up to 8. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Mandatory requirements (MUST level), not checked | outlined | outlined, with no colored edge: it is the total the other cards are counted against, not a measure, and a larger one is neither good news nor bad |

## At a glance

| Field | Value |
|---|---|
| Public row | No entry in the public support list |
| Automatic checks | Excluded (foundation) |
| Requirements | 20 |
| Mandatory requirements (MUST level), not checked | 8 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 8 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 0 |
| Tests linked to requirements | 0 |
| Recorded audit verdicts | 0 |
| Fault test records | 0 |
| Summary | `standards/rfc/short/rfc6071.md` |
| Requirement table | `standards/rfc/requirements/rfc6071.md` |
| RFC text | `standards/rfc/full/rfc6071.txt` |

## Automatic checks

Excluded from automatic checks (foundation, the document defines, registers or describes, and obliges no implementer, so there is no implementation anywhere for a gate to hold): An informational roadmap over the IPsec and IKE document set. It defines no behaviour of its own.

## Published support status

No entry in the public support list, so its summary declares `| Support | - |` and docs/features/rfc-status.md carries no row for RFC 6071.

## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 0 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 8 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level), not checked** | **8** | every mandatory requirement appears in exactly one group above |

**Annotated (including scoped evidence) (8):** [`RFC6071-5.1-1`](#rfc6071-5.1-1), [`RFC6071-5.1-2`](#rfc6071-5.1-2), [`RFC6071-5.3-1`](#rfc6071-5.3-1), [`RFC6071-5.4-1`](#rfc6071-5.4-1), [`RFC6071-5.5-1`](#rfc6071-5.5-1), [`RFC6071-5.1-3`](#rfc6071-5.1-3), [`RFC6071-5.5-2`](#rfc6071-5.5-2), [`RFC6071-5.1-4`](#rfc6071-5.1-4)

## Figures

- **MUST bar**: Not built 8
- **Overview bar**: Not assessed 12, Not built 8

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 8 |
| MUST rows kept (the MUST bar) | 8 |
| Ze verified | 0 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 8 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 12 |
| SHOULD verified | 0 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 12 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc6071.json](../../../../../data/rfc/rfc6071.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC6071-5.1-1` | Requirement levels for ESP-NULL: IKEv1 - N/A IKEv2 - N/A ESP-v2 - MUST [RFC4835] ESP-v3 - MUST [RFC4835] (§5.2.1, IPsec-v3) | MUST | 5.2.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** a restated level this summary cannot prove. RFC 6071 is a roadmap and holds no obligation of its own; the row restates RFC 4835's ESP level for ESP-NULL, which RFC 8221 replaced and which is judged in standards/rfc/short/rfc8221.md. ze offers ENCR_NULL for integrity-only ESP (internal/component/ike/crypto/transform.go, refused without integrity in internal/component/ike/crypto/proposal.go), and no test is tied to this row |
| `RFC6071-5.1-2` | Requirement levels for AES-CBC with 128-bit keys: IKEv1 - SHOULD [RFC4109] IKEv2 - SHOULD+ [RFC4307] ESP-v2 - MUST [RFC4835] ESP-v3 - MUST [RFC4835] (§5.2.3, IPsec-v3) | MUST | 5.2.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** a restated level this summary cannot prove. RFC 6071 is a roadmap and holds no obligation of its own; the row restates RFC 4835's ESP level for AES-CBC with 128-bit keys, which RFC 8221 replaced and which is judged in standards/rfc/short/rfc8221.md. ze offers ENCR_AES_CBC for ESP (internal/component/ike/crypto/proposal.go), and no test is tied to this row |
| `RFC6071-5.3-1` | Requirement levels for HMAC-SHA-1: IKEv1 - MUST [RFC4109] IKEv2 - MUST [RFC4307] IPsec-v2 - MUST [RFC4835] IPsec-v3 - MUST [RFC4835] (§5.3.1, IPsec-v3 and IKEv2) | MUST | 5.3.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** a restated level this summary cannot prove. RFC 6071 is a roadmap and holds no obligation of its own; the row restates the RFC 4109, RFC 4307 and RFC 4835 levels for HMAC-SHA-1, which RFC 8247 (MUST-) and RFC 8221 replaced and which are judged in standards/rfc/short/rfc8247.md and standards/rfc/short/rfc8221.md. ze offers AUTH_HMAC_SHA1_96 (internal/component/ike/crypto/transform.go), implements no IKEv1, and no test is tied to this row |
| `RFC6071-5.4-1` | Requirement levels for PRF-HMAC-SHA1: IKEv1 - MUST [RFC4109] IKEv2 - MUST [RFC4307] (§5.5, IKEv2) | MUST | 5.5 | **positive:** no positive test. **negative:** no negative test. **{gap}:** a restated level this summary cannot prove, and unmet for IKEv2. RFC 6071 is a roadmap; the row restates RFC 4307's MUST for PRF-HMAC-SHA1, which RFC 8247 keeps as MUST- and which standards/rfc/short/rfc8247.md records as a gap (RFC8247-2.2-2): ze's PRF registry (internal/component/ike/crypto/transform.go) holds only the HMAC-SHA2 PRFs, and ze implements no IKEv1 |
| `RFC6071-5.5-1` | Requirement levels for DH MODP group 2: IKEv1 - MUST [RFC4109] IKEv2 - MUST- [RFC4307] (§5.7, IKEv1, deprecated) | MUST | 5.7 | **positive:** no positive test. **negative:** no negative test. **{gap}:** unmet. RFC 6071 is a roadmap; the row restates RFC 4109's IKEv1 MUST for the 1024-bit MODP group, and ze implements no IKEv1 at all, only IKEv2 (internal/component/ike/engine), so nothing here meets it |
| `RFC6071-5.1-3` | Requirement levels for 3DES-CBC: IKEv1 - MUST [RFC4109] IKEv2 - MUST- [RFC4307] ESP-v2 - MUST [RFC4835] ESP-v3 - MUST- [RFC4835] (§5.2.2, MUST- / deprecated but mandatory) | MUST | 5.2.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** a restated level this summary cannot prove. RFC 6071 is a roadmap and holds no obligation of its own; the row restates RFC 4307's IKEv2 level for 3DES-CBC, which RFC 8247 lowered to MAY and which is judged in standards/rfc/short/rfc8247.md. ze offers ENCR_3DES (internal/component/ike/crypto/transform.go, key preparation in internal/component/ike/crypto/keys.go::prepare3DESKey), implements no IKEv1, and no test is tied to this row |
| `RFC6071-5.5-2` | Requirement levels for DH MODP group 2: IKEv1 - MUST [RFC4109] IKEv2 - MUST- [RFC4307] (§5.7, MUST- / deprecated but mandatory) | MUST | 5.7 | **positive:** no positive test. **negative:** no negative test. **{gap}:** unmet against the restated level. RFC 6071 is a roadmap; the row restates RFC 4307's IKEv2 MUST- for the 1024-bit MODP group, which RFC 8247 lowered to SHOULD NOT. ze's DH registry (internal/component/ike/crypto/transform.go) offers DH_MODP_2048, DH_ECP_256 and DH_ECP_384 and no group 2, and ze implements no IKEv1 |
| `RFC6071-5.1-4` | Requirement levels for 3DES-CBC: IKEv1 - MUST [RFC4109] IKEv2 - MUST- [RFC4307] ESP-v2 - MUST [RFC4835] ESP-v3 - MUST- [RFC4835] (§5.2.2, MUST- / deprecated but mandatory) | MUST | 5.2.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** a restated level this summary cannot prove. RFC 6071 is a roadmap and holds no obligation of its own; the row restates RFC 4835's ESP level for 3DES-CBC, which RFC 8221 lowered to SHOULD NOT and which is judged in standards/rfc/short/rfc8221.md. ze offers 3DES for ESP Child SAs, which the kernel interop runs against strongSwan (internal/le/test/deployment/vpnproof.go), and no test is tied to this row |
| `RFC6071-5.1-5` | Requirement levels for AES-CTR: IKEv1 - undefined (no IANA #) IKEv2 - optional [RFC5930] ESP-v2 - SHOULD [RFC4835] ESP-v3 - SHOULD [RFC4835] (§5.2.4, IPsec-v3) | SHOULD | 5.2.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC6071-5.3-2` | Requirement levels for AES-XCBC-MAC: IKEv1 - undefined (no RFC) IKEv2 - optional IPsec-v2 - SHOULD+ [RFC4835] IPsec-v3 - SHOULD+ [RFC4835] (§5.3.2, SHOULD+ for IPsec-v3) | SHOULD | 5.3.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC6071-5.1-6` | Requirement levels for AES-CBC with 128-bit keys: IKEv1 - SHOULD [RFC4109] IKEv2 - SHOULD+ [RFC4307] ESP-v2 - MUST [RFC4835] ESP-v3 - MUST [RFC4835] (§5.2.3, SHOULD+ for IKEv2) | SHOULD | 5.2.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC6071-5.4-2` | Requirement levels for AES-XCBC-PRF: IKEv1 - undefined (no RFC) IKEv2 - SHOULD+ [RFC4307] (§5.5.1, SHOULD+ for IKEv2) | SHOULD | 5.5.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC6071-5.5-3` | Requirement levels for DH MODP group 14: IKEv1 - SHOULD [RFC4109] IKEv2 - SHOULD+ [RFC4307] (§5.7.1, SHOULD+ for IKEv2) | SHOULD | 5.7.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC6071-5.5-4` | Requirement levels for DH MODP group 14: IKEv1 - SHOULD [RFC4109] IKEv2 - SHOULD+ [RFC4307] (§5.7.1, SHOULD for IKEv1) | SHOULD | 5.7.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC6071-Key-1` | o AH [RFC4302] is mandatory to implement (MUST) in IPsec-v2, optional (MAY) in IPsec-v3 (§2.2.1, IPsec-v3) | MAY | 2.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC6071-5.3-3` | Requirement levels for HMAC-MD5: IKEv1 - MAY [RFC4109] IKEv2 - optional [RFC4307] IPsec-v2 - MAY [RFC4835] IPsec-v3 - MAY [RFC4835] (§5.3.4, MAY for IPsec-v3) | MAY | 5.3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC6071-5.2-1` | Requirement levels for AES-GCM: IKEv1 - N/A IKEv2 - optional ESP-v2 - N/A ESP-v3 - optional [RFC4835] (§5.4.2) | MAY | 5.4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC6071-5.2-2` | Requirement levels for AES-CCM: IKEv1 - N/A IKEv2 - optional ESP-v2 - N/A ESP-v3 - optional [RFC4835] (§5.4.1) | MAY | 5.4.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC6071-5.5-5` | Requirement levels for DH EC groups 19-21: IKEv1 - optional [RFC4109] IKEv2 - optional (§5.7.2) | MAY | 5.7.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC6071-5.3-4` | Requirement levels for HMAC-SHA-256, HMAC-SHA-384, HMAC-SHA-512: IKEv1 - optional IKEv2 - optional IPsec-v2 - optional IPsec-v3 - optional (§5.3.3) | MAY | 5.3.3 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC6071-5.1-1`](#rfc6071-5.1-1) Requirement levels for ESP-NULL: IKEv1 - N/A IKEv2 - N/A ESP-v2 - MUST [RFC4835] ESP-v3 - MUST [RFC4835] (§5.2.1, IPsec-v3) | {gap}, no test | a restated level this summary cannot prove. RFC 6071 is a roadmap and holds no obligation of its own; the row restates RFC 4835's ESP level for ESP-NULL, which RFC 8221 replaced and which is judged in standards/rfc/short/rfc8221.md. ze offers ENCR_NULL for integrity-only ESP (internal/component/ike/crypto/transform.go, refused without integrity in internal/component/ike/crypto/proposal.go), and no test is tied to this row |
| [`RFC6071-5.1-2`](#rfc6071-5.1-2) Requirement levels for AES-CBC with 128-bit keys: IKEv1 - SHOULD [RFC4109] IKEv2 - SHOULD+ [RFC4307] ESP-v2 - MUST [RFC4835] ESP-v3 - MUST [RFC4835] (§5.2.3, IPsec-v3) | {gap}, no test | a restated level this summary cannot prove. RFC 6071 is a roadmap and holds no obligation of its own; the row restates RFC 4835's ESP level for AES-CBC with 128-bit keys, which RFC 8221 replaced and which is judged in standards/rfc/short/rfc8221.md. ze offers ENCR_AES_CBC for ESP (internal/component/ike/crypto/proposal.go), and no test is tied to this row |
| [`RFC6071-5.3-1`](#rfc6071-5.3-1) Requirement levels for HMAC-SHA-1: IKEv1 - MUST [RFC4109] IKEv2 - MUST [RFC4307] IPsec-v2 - MUST [RFC4835] IPsec-v3 - MUST [RFC4835] (§5.3.1, IPsec-v3 and IKEv2) | {gap}, no test | a restated level this summary cannot prove. RFC 6071 is a roadmap and holds no obligation of its own; the row restates the RFC 4109, RFC 4307 and RFC 4835 levels for HMAC-SHA-1, which RFC 8247 (MUST-) and RFC 8221 replaced and which are judged in standards/rfc/short/rfc8247.md and standards/rfc/short/rfc8221.md. ze offers AUTH_HMAC_SHA1_96 (internal/component/ike/crypto/transform.go), implements no IKEv1, and no test is tied to this row |
| [`RFC6071-5.4-1`](#rfc6071-5.4-1) Requirement levels for PRF-HMAC-SHA1: IKEv1 - MUST [RFC4109] IKEv2 - MUST [RFC4307] (§5.5, IKEv2) | {gap}, no test | a restated level this summary cannot prove, and unmet for IKEv2. RFC 6071 is a roadmap; the row restates RFC 4307's MUST for PRF-HMAC-SHA1, which RFC 8247 keeps as MUST- and which standards/rfc/short/rfc8247.md records as a gap (RFC8247-2.2-2): ze's PRF registry (internal/component/ike/crypto/transform.go) holds only the HMAC-SHA2 PRFs, and ze implements no IKEv1 |
| [`RFC6071-5.5-1`](#rfc6071-5.5-1) Requirement levels for DH MODP group 2: IKEv1 - MUST [RFC4109] IKEv2 - MUST- [RFC4307] (§5.7, IKEv1, deprecated) | {gap}, no test | unmet. RFC 6071 is a roadmap; the row restates RFC 4109's IKEv1 MUST for the 1024-bit MODP group, and ze implements no IKEv1 at all, only IKEv2 (internal/component/ike/engine), so nothing here meets it |
| [`RFC6071-5.1-3`](#rfc6071-5.1-3) Requirement levels for 3DES-CBC: IKEv1 - MUST [RFC4109] IKEv2 - MUST- [RFC4307] ESP-v2 - MUST [RFC4835] ESP-v3 - MUST- [RFC4835] (§5.2.2, MUST- / deprecated but mandatory) | {gap}, no test | a restated level this summary cannot prove. RFC 6071 is a roadmap and holds no obligation of its own; the row restates RFC 4307's IKEv2 level for 3DES-CBC, which RFC 8247 lowered to MAY and which is judged in standards/rfc/short/rfc8247.md. ze offers ENCR_3DES (internal/component/ike/crypto/transform.go, key preparation in internal/component/ike/crypto/keys.go::prepare3DESKey), implements no IKEv1, and no test is tied to this row |
| [`RFC6071-5.5-2`](#rfc6071-5.5-2) Requirement levels for DH MODP group 2: IKEv1 - MUST [RFC4109] IKEv2 - MUST- [RFC4307] (§5.7, MUST- / deprecated but mandatory) | {gap}, no test | unmet against the restated level. RFC 6071 is a roadmap; the row restates RFC 4307's IKEv2 MUST- for the 1024-bit MODP group, which RFC 8247 lowered to SHOULD NOT. ze's DH registry (internal/component/ike/crypto/transform.go) offers DH_MODP_2048, DH_ECP_256 and DH_ECP_384 and no group 2, and ze implements no IKEv1 |
| [`RFC6071-5.1-4`](#rfc6071-5.1-4) Requirement levels for 3DES-CBC: IKEv1 - MUST [RFC4109] IKEv2 - MUST- [RFC4307] ESP-v2 - MUST [RFC4835] ESP-v3 - MUST- [RFC4835] (§5.2.2, MUST- / deprecated but mandatory) | {gap}, no test | a restated level this summary cannot prove. RFC 6071 is a roadmap and holds no obligation of its own; the row restates RFC 4835's ESP level for 3DES-CBC, which RFC 8221 lowered to SHOULD NOT and which is judged in standards/rfc/short/rfc8221.md. ze offers 3DES for ESP Child SAs, which the kernel interop runs against strongSwan (internal/le/test/deployment/vpnproof.go), and no test is tied to this row |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC6071-5.1-1`](#rfc6071-5.1-1)

Requirement levels for ESP-NULL: IKEv1 - N/A IKEv2 - N/A ESP-v2 - MUST [RFC4835] ESP-v3 - MUST [RFC4835] (§5.2.1, IPsec-v3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6071-5.1-1, so there is no linked test.

### [`RFC6071-5.1-2`](#rfc6071-5.1-2)

Requirement levels for AES-CBC with 128-bit keys: IKEv1 - SHOULD [RFC4109] IKEv2 - SHOULD+ [RFC4307] ESP-v2 - MUST [RFC4835] ESP-v3 - MUST [RFC4835] (§5.2.3, IPsec-v3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6071-5.1-2, so there is no linked test.

### [`RFC6071-5.3-1`](#rfc6071-5.3-1)

Requirement levels for HMAC-SHA-1: IKEv1 - MUST [RFC4109] IKEv2 - MUST [RFC4307] IPsec-v2 - MUST [RFC4835] IPsec-v3 - MUST [RFC4835] (§5.3.1, IPsec-v3 and IKEv2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6071-5.3-1, so there is no linked test.

### [`RFC6071-5.4-1`](#rfc6071-5.4-1)

Requirement levels for PRF-HMAC-SHA1: IKEv1 - MUST [RFC4109] IKEv2 - MUST [RFC4307] (§5.5, IKEv2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6071-5.4-1, so there is no linked test.

### [`RFC6071-5.5-1`](#rfc6071-5.5-1)

Requirement levels for DH MODP group 2: IKEv1 - MUST [RFC4109] IKEv2 - MUST- [RFC4307] (§5.7, IKEv1, deprecated)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6071-5.5-1, so there is no linked test.

### [`RFC6071-5.1-3`](#rfc6071-5.1-3)

Requirement levels for 3DES-CBC: IKEv1 - MUST [RFC4109] IKEv2 - MUST- [RFC4307] ESP-v2 - MUST [RFC4835] ESP-v3 - MUST- [RFC4835] (§5.2.2, MUST- / deprecated but mandatory)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6071-5.1-3, so there is no linked test.

### [`RFC6071-5.5-2`](#rfc6071-5.5-2)

Requirement levels for DH MODP group 2: IKEv1 - MUST [RFC4109] IKEv2 - MUST- [RFC4307] (§5.7, MUST- / deprecated but mandatory)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6071-5.5-2, so there is no linked test.

### [`RFC6071-5.1-4`](#rfc6071-5.1-4)

Requirement levels for 3DES-CBC: IKEv1 - MUST [RFC4109] IKEv2 - MUST- [RFC4307] ESP-v2 - MUST [RFC4835] ESP-v3 - MUST- [RFC4835] (§5.2.2, MUST- / deprecated but mandatory)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6071-5.1-4, so there is no linked test.

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-21 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc6071.txt |
| Source fingerprint | a844625658606a3d |
| Record | standards/rfc/extraction/rfc6071.json |
| Mapped sentences | 6 |
| Declined as scope | 13 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | reviewed | not stated |
| `1` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `2.1` | not stated | 0 | reviewed | not stated |
| `2.2` | not stated | 0 | reviewed | not stated |
| `2.2.1` | not stated | 2 | reviewed | not stated |
| `2.3` | not stated | 0 | reviewed | not stated |
| `2.3.1` | not stated | 0 | reviewed | not stated |
| `2.4` | not stated | 0 | reviewed | not stated |
| `3` | not stated | 0 | reviewed | not stated |
| `3.1` | not stated | 0 | reviewed | not stated |
| `3.1.1` | not stated | 0 | reviewed | not stated |
| `3.1.1.1` | not stated | 0 | reviewed | not stated |
| `3.1.1.2` | not stated | 0 | reviewed | not stated |
| `3.1.1.3` | not stated | 0 | reviewed | not stated |
| `3.1.2` | not stated | 0 | reviewed | not stated |
| `3.1.2.1` | not stated | 0 | reviewed | not stated |
| `3.1.2.2` | not stated | 0 | reviewed | not stated |
| `3.1.2.3` | not stated | 0 | reviewed | not stated |
| `3.2` | not stated | 0 | reviewed | not stated |
| `3.2.1` | not stated | 0 | reviewed | not stated |
| `3.2.2` | not stated | 0 | reviewed | not stated |
| `3.2.3` | not stated | 0 | reviewed | not stated |
| `3.2.4` | not stated | 0 | reviewed | not stated |
| `3.2.5` | not stated | 0 | reviewed | not stated |
| `3.2.6` | not stated | 0 | reviewed | not stated |
| `3.2.7` | not stated | 0 | reviewed | not stated |
| `3.2.8` | not stated | 0 | reviewed | not stated |
| `3.3` | not stated | 0 | reviewed | not stated |
| `3.3.1` | not stated | 0 | reviewed | not stated |
| `3.3.2` | not stated | 0 | reviewed | not stated |
| `3.3.3` | not stated | 0 | reviewed | not stated |
| `3.3.4` | not stated | 0 | reviewed | not stated |
| `4` | not stated | 0 | reviewed | not stated |
| `4.1` | not stated | 0 | reviewed | not stated |
| `4.1.1` | not stated | 0 | reviewed | not stated |
| `4.1.1.1` | not stated | 0 | reviewed | not stated |
| `4.1.1.2` | not stated | 0 | reviewed | not stated |
| `4.1.1.3` | not stated | 0 | reviewed | not stated |
| `4.1.1.4` | not stated | 0 | reviewed | not stated |
| `4.1.2` | not stated | 0 | reviewed | not stated |
| `4.1.2.1` | not stated | 0 | reviewed | not stated |
| `4.1.2.2` | not stated | 0 | reviewed | not stated |
| `4.1.2.3` | not stated | 0 | reviewed | not stated |
| `4.2` | not stated | 0 | reviewed | not stated |
| `4.2.1` | not stated | 0 | reviewed | not stated |
| `4.2.1.1` | not stated | 0 | reviewed | not stated |
| `4.2.1.2` | not stated | 0 | reviewed | not stated |
| `4.2.1.3` | not stated | 0 | reviewed | not stated |
| `4.2.1.4` | not stated | 0 | reviewed | not stated |
| `4.2.2` | not stated | 0 | reviewed | not stated |
| `4.2.2.1` | not stated | 0 | reviewed | not stated |
| `4.2.2.2` | not stated | 0 | reviewed | not stated |
| `4.2.2.3` | not stated | 0 | reviewed | not stated |
| `4.2.3` | not stated | 0 | reviewed | not stated |
| `4.2.3.1` | not stated | 0 | reviewed | not stated |
| `4.2.4` | not stated | 0 | reviewed | not stated |
| `4.2.4.1` | not stated | 0 | reviewed | not stated |
| `4.2.4.2` | not stated | 0 | reviewed | not stated |
| `4.2.4.3` | not stated | 0 | reviewed | not stated |
| `4.2.4.4` | not stated | 0 | reviewed | not stated |
| `4.2.4.5` | not stated | 0 | reviewed | not stated |
| `4.2.4.6` | not stated | 0 | reviewed | not stated |
| `5` | not stated | 1 | reviewed | not stated |
| `5.1` | not stated | 1 | reviewed | not stated |
| `5.1.1` | not stated | 0 | reviewed | not stated |
| `5.1.2` | not stated | 0 | reviewed | not stated |
| `5.1.3` | not stated | 0 | reviewed | not stated |
| `5.2` | not stated | 0 | reviewed | not stated |
| `5.2.1` | not stated | 1 | reviewed | not stated |
| `5.2.2` | not stated | 1 | reviewed | not stated |
| `5.2.3` | not stated | 2 | reviewed | not stated |
| `5.2.4` | not stated | 1 | reviewed | not stated |
| `5.2.5` | not stated | 0 | reviewed | not stated |
| `5.2.6` | not stated | 1 | reviewed | not stated |
| `5.2.7` | not stated | 0 | reviewed | not stated |
| `5.2.8` | not stated | 0 | reviewed | not stated |
| `5.3` | not stated | 0 | reviewed | not stated |
| `5.3.1` | not stated | 1 | reviewed | not stated |
| `5.3.2` | not stated | 0 | reviewed | not stated |
| `5.3.3` | not stated | 0 | reviewed | not stated |
| `5.3.4` | not stated | 0 | reviewed | not stated |
| `5.3.5` | not stated | 0 | reviewed | not stated |
| `5.3.6` | not stated | 0 | reviewed | not stated |
| `5.3.7` | not stated | 0 | reviewed | not stated |
| `5.4` | not stated | 0 | reviewed | not stated |
| `5.4.1` | not stated | 2 | reviewed | not stated |
| `5.4.2` | not stated | 2 | reviewed | not stated |
| `5.4.3` | not stated | 0 | reviewed | not stated |
| `5.4.4` | not stated | 0 | reviewed | not stated |
| `5.5` | not stated | 1 | reviewed | not stated |
| `5.5.1` | not stated | 0 | reviewed | not stated |
| `5.5.2` | not stated | 0 | reviewed | not stated |
| `5.6` | not stated | 0 | reviewed | not stated |
| `5.6.1` | not stated | 0 | reviewed | not stated |
| `5.6.2` | not stated | 0 | reviewed | not stated |
| `5.7` | not stated | 1 | reviewed | not stated |
| `5.7.1` | not stated | 0 | reviewed | not stated |
| `5.7.2` | not stated | 0 | reviewed | not stated |
| `5.7.3` | not stated | 0 | reviewed | not stated |
| `5.7.4` | not stated | 0 | reviewed | not stated |
| `6` | not stated | 0 | reviewed | not stated |
| `6.1` | not stated | 0 | reviewed | not stated |
| `6.2` | not stated | 0 | reviewed | not stated |
| `6.3` | not stated | 0 | reviewed | not stated |
| `6.4` | not stated | 0 | reviewed | not stated |
| `6.5` | not stated | 0 | reviewed | not stated |
| `7` | not stated | 0 | reviewed | not stated |
| `7.1` | not stated | 0 | reviewed | not stated |
| `7.1.1` | not stated | 0 | reviewed | not stated |
| `7.1.2` | not stated | 0 | reviewed | not stated |
| `7.2` | not stated | 0 | reviewed | not stated |
| `7.2.1` | not stated | 0 | reviewed | not stated |
| `7.3` | not stated | 0 | reviewed | not stated |
| `7.3.1` | not stated | 0 | reviewed | not stated |
| `7.4` | not stated | 0 | reviewed | not stated |
| `7.4.1` | not stated | 0 | reviewed | not stated |
| `7.4.2` | not stated | 0 | reviewed | not stated |
| `7.4.3` | not stated | 0 | reviewed | not stated |
| `7.5` | not stated | 0 | reviewed | not stated |
| `7.5.1` | not stated | 0 | reviewed | not stated |
| `7.5.2` | not stated | 0 | reviewed | not stated |
| `7.6` | not stated | 0 | reviewed | not stated |
| `7.6.1` | not stated | 0 | reviewed | not stated |
| `7.6.2` | not stated | 0 | reviewed | not stated |
| `7.7` | not stated | 0 | reviewed | not stated |
| `7.7.1` | not stated | 0 | reviewed | not stated |
| `8` | not stated | 0 | reviewed | not stated |
| `8.1` | not stated | 0 | reviewed | not stated |
| `8.1.1` | not stated | 0 | reviewed | not stated |
| `8.1.2` | not stated | 0 | reviewed | not stated |
| `8.1.3` | not stated | 0 | reviewed | not stated |
| `8.1.4` | not stated | 0 | reviewed | not stated |
| `8.1.5` | not stated | 0 | reviewed | not stated |
| `8.1.6` | not stated | 0 | reviewed | not stated |
| `8.1.7` | not stated | 0 | reviewed | not stated |
| `8.1.8` | not stated | 0 | reviewed | not stated |
| `8.2` | not stated | 0 | reviewed | not stated |
| `8.2.1` | not stated | 0 | reviewed | not stated |
| `8.3` | not stated | 0 | reviewed | not stated |
| `8.3.1` | not stated | 0 | reviewed | not stated |
| `8.3.2` | not stated | 0 | reviewed | not stated |
| `8.3.3` | not stated | 0 | reviewed | not stated |
| `8.3.4` | not stated | 0 | reviewed | not stated |
| `8.4` | not stated | 0 | reviewed | not stated |
| `8.4.1` | not stated | 0 | reviewed | not stated |
| `8.5` | not stated | 0 | reviewed | not stated |
| `8.5.1` | not stated | 0 | reviewed | not stated |
| `8.5.2` | not stated | 0 | reviewed | not stated |
| `8.5.3` | not stated | 0 | reviewed | not stated |
| `8.5.4` | not stated | 0 | reviewed | not stated |
| `8.5.5` | not stated | 0 | reviewed | not stated |
| `8.6` | not stated | 0 | reviewed | not stated |
| `8.6.1` | not stated | 0 | reviewed | not stated |
| `8.7` | not stated | 0 | reviewed | not stated |
| `8.7.1` | not stated | 0 | reviewed | not stated |
| `8.7.2` | not stated | 0 | reviewed | not stated |
| `8.8` | not stated | 0 | reviewed | not stated |
| `8.8.1` | not stated | 0 | reviewed | not stated |
| `8.9` | not stated | 0 | reviewed | not stated |
| `8.9.1` | not stated | 0 | reviewed | not stated |
| `8.10` | not stated | 0 | reviewed | not stated |
| `8.10.1` | not stated | 0 | reviewed | not stated |
| `9` | not stated | 0 | reviewed | not stated |
| `9.1` | not stated | 0 | reviewed | not stated |
| `9.1.1` | not stated | 0 | reviewed | not stated |
| `9.2` | not stated | 0 | reviewed | not stated |
| `9.2.1` | not stated | 0 | reviewed | not stated |
| `9.3` | not stated | 0 | reviewed | not stated |
| `9.3.1` | not stated | 0 | reviewed | not stated |
| `10` | not stated | 0 | reviewed | not stated |
| `11` | not stated | 0 | reviewed | not stated |
| `12` | not stated | 0 | reviewed | not stated |
| `12.1` | not stated | 0 | reviewed | not stated |
| `A` | not stated | 2 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `2.2.1:1` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | RFC 6071 is a roadmap document. The bullet reports what the IPsec architecture documents require of AH: the "(MUST)" belongs to IPsec-v2 (RFC 2401 with RFC 4302), which this bullet cites, and the "(MAY)" to IPsec-v3 (RFC 4301). RFC 6071 states no obligation of its own here. | o AH [RFC4302] is mandatory to implement (MUST) in IPsec-v2, optional (MAY) in IPsec-v3 |
| `2.2.1:2` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | A bullet in the IPsec-v2 to IPsec-v3 difference list, restating what RFC 2406 and RFC 4303 require of ESP NULL authentication. Section 1 states the roadmap's own standing: "This document does not define requirement levels; it simply restates those found in the IKE and IPsec RFCs." | o NULL authentication, mandatory (MUST) in ESP-v2, is optional (MAY) in ESP-v3 |
| `5:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | A description of the vocabulary this roadmap uses to print requirement levels. The keywords name the classification terms, not an obligation on an implementation. | For each RFC that describes a cryptographic algorithm, this roadmap will classify its requirement level for each protocol, as either MUST, SHOULD, or MAY [RFC2119]; SHOULD+, SHOULD-, or MUST- [RFC4835]; optional; undefined; or N/A (not applicable). |
| `5.1:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | A description of another system: it says that RFC 4835 and RFC 4307 each classify algorithms as MUST, SHOULD, MAY and SHOULD NOT. The keywords name those documents' vocabulary. | IPsec-v3 and IKEv2 each have an RFC that specifies their mandatory- to-implement (MUST), recommended (SHOULD), optional (MAY), and deprecated (SHOULD NOT) algorithms. |
| `5.2.3:1` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | The AES-CBC key-size obligation belongs to RFC 3602, the document Section 5.2.3 catalogues. Section 1: "This document does not define requirement levels; it simply restates those found in the IKE and IPsec RFCs." | If AES-CBC is implemented, 128-bit keys are MUST; the other sizes are MAY. |
| `5.2.4:1` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | The AES-CTR key-size obligation belongs to RFC 3686, the document Section 5.2.4 catalogues. Section 1: "This document does not define requirement levels; it simply restates those found in the IKE and IPsec RFCs." | If AES-CTR is implemented, 128-bit keys are MUST; 192- and 256-byte keys are MAY. |
| `5.2.6:1` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | The Camellia-CBC key-size obligation belongs to RFC 4312, the document Section 5.2.6 catalogues. Section 1: "This document does not define requirement levels; it simply restates those found in the IKE and IPsec RFCs." | If Camellia-CBC is implemented, 128-bit keys are MUST; the other sizes are MAY. |
| `5.4.1:1` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | The AES-CCM key-size obligation belongs to RFC 4309, the document Section 5.4.1 catalogues. Section 1: "This document does not define requirement levels; it simply restates those found in the IKE and IPsec RFCs." | If AES-CCM is implemented, 128-bit keys are MUST; the other sizes are MAY. |
| `5.4.1:2` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | The AES-CCM ICV-size obligation belongs to RFC 4309, the document Section 5.4.1 catalogues. Section 1: "This document does not define requirement levels; it simply restates those found in the IKE and IPsec RFCs." | ICV sizes of 64 and 128 bits are MUST; 96 bits is MAY. |
| `5.4.2:1` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | The AES-GCM key-size obligation belongs to RFC 4106, the document Section 5.4.2 catalogues. Section 1: "This document does not define requirement levels; it simply restates those found in the IKE and IPsec RFCs." | If AES-GCM is implemented, 128-bit keys are MUST; the other sizes are MAY. |
| `5.4.2:2` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | The AES-GCM ICV-size obligation belongs to RFC 4106, the document Section 5.4.2 catalogues. Section 1: "This document does not define requirement levels; it simply restates those found in the IKE and IPsec RFCs." | An ICV size of 128 bits is a MUST; 64 and 96 bits are MAY. |
| `A:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Appendix A is a reference table that reprints the requirement levels Section 5 already catalogues. Section 1: "This document does not define requirement levels; it simply restates those found in the IKE and IPsec RFCs." | +--------------------------+----------------------------------------+ \| ALGORITHM \| REQUIREMENT LEVEL \| \| \| IKEv1 IKEv2 IPsec-v2 IPsec-v3 \| +--------------------------+----------------------------------------+ \|Encryption Algorithms: \| \|--------------------- \| \| ESP-NULL \| N/A N/A MUST MUST \| \| \| \| \| 3DES-CBC \| MUST MUST- MUST MUST- \| \| \| \| \| Blowfish/CAST/IDEA/RC5 \| optional optional optional optional \| \| \| \| \| AES-CBC 128-bit key \| SHOULD SHOULD+ MUST MUST \| \| \| \| \| AES-CBC 192/256-bit key \| optional optional optional optional \| \| \| \| \| AES-CTR \| undefined optional SHOULD SHOULD \| \| \| \| \| Camellia-CBC \| optional optional optional optional \| \| \| \| \| Camellia-CTR \| undefined undefined undefined optional \| \| \| \| \| SEED-CBC \| undefined undefined optional undefined\| \| \| \| \|Integrity-Protection Algorithms: \| \|------------------------------ \| \| HMAC-SHA-1 \| MUST MUST MUST MUST \| \| \| \| \| AES-XCBC-MAC \| undefined optional SHOULD+ SHOULD+ \| \| \| \| \| HMAC-SHA-256/384/512 \| optional optional optional optional \| \| \| \| \| AES-GMAC \| N/A N/A undefined optional \| \| \| \| \| HMAC-MD5 \| MAY optional MAY MAY \| \| \| \| \| AES-CMAC \| undefined optional undefined optional \| \| \| \| \| HMAC-RIPEMD \| undefined undefined optional undefined\| +--------------------------+----------------------------------------+ Table 1: Algorithm Requirement Levels (continued) |
| `A:2` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Appendix A is a reference table that reprints the requirement levels Section 5 already catalogues. Section 1: "This document does not define requirement levels; it simply restates those found in the IKE and IPsec RFCs." | +--------------------------+----------------------------------------+ \| ALGORITHM \| REQUIREMENT LEVEL \| \| \| IKEv1 IKEv2 IPsec-v2 IPsec-v3 \| +--------------------------+----------------------------------------+ \|Combined Mode Algorithms: \| \|------------------------ \| \| AES-CCM \| N/A optional N/A optional \| \| \| \| \| AES-GCM \| N/A optional N/A optional \| \| \| \| \| AES-GMAC \| N/A N/A undefined optional \| \| \| \| \| Camellia-CCM \| N/A undefined N/A optional \| \| \| \| \|Pseudorandom Functions: \| \|----------------------- \| \| PRF-HMAC-SHA1 \| MUST MUST \| \| \| \| \| PRF-HMAC-SHA-256/384/512 \| optional optional \| \| \| \| \| AES-XCBC-PRF \| undefined SHOULD+ \| \| \| \| \| AES-CMAC-PRF \| undefined optional \| \| \| \| \|Diffie-Hellman Algorithms: \| \|------------------------- \| \| DH MODP grp 1 \| MAY optional \| \| \| \| \| DH MODP grp 2 \| MUST MUST- \| \| \| \| \| DH MODP grp 5 \| optional optional \| \| \| \| \| DH MODP grp 14 \| SHOULD SHOULD+ \| \| \| \| \| DH MODP grp 15-18 \| optional optional \| \| \| \| \| DH MODP grp 22-24 \| optional optional \| \| \| \| \| DH EC grp 3-4 \| MAY undefined \| \| \| \| \| DH EC grp 19-21 \| optional optional \| \| \| \| \| DH EC grp 25-26 \| optional optional \| +--------------------------+----------------------------------------+ Authors' Addresses |

## Superseded

No document obsoletes RFC 6071, so its obligations are stated where they were written.
