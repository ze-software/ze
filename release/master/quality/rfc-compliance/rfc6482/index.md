# RFC 6482 - A Profile for Route Origin Authorizations (ROAs)

No entry in the public support list. Every requirement listed for RFC 6482, the tests linked to it, and their recorded reviews. This summary is excluded from automatic compliance checks.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 0 | of 9 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 9 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 9 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 9 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 0 | 0 of 0 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 9 | of 9 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 9 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 9 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 9 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 9 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 9 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level), not checked | 9 | of 10 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements listed in this summary. This RFC is excluded from automatic checks (third-party), so these requirements are not checked. The counts above show what the summary records. |

The 9 counts marked as a part above are the whole of the 9 mandatory requirements: they add up to 9. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Automatic checks | Excluded (third-party) |
| Requirements | 10 |
| Mandatory requirements (MUST level), not checked | 9 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 9 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 0 |
| Tests linked to requirements | 0 |
| Recorded audit verdicts | 0 |
| Fault test records | 0 |
| Summary | `standards/rfc/short/rfc6482.md` |
| Requirement table | `standards/rfc/requirements/rfc6482.md` |
| RFC text | `standards/rfc/full/rfc6482.txt` |

## Automatic checks

Excluded from automatic checks (third-party, a layer under or beside Ze performs the document and Ze holds no Go code for it, so the reason beside this kind names the component that does): The RPKI cache validates the CMS-signed ROA object. Ze consumes an already-validated payload over the RTR protocol, internal/component/bgp/plugins/rpki/rtr_pdu.go.

## Published support status

No entry in the public support list, so its summary declares `| Support | - |` and docs/features/rfc-status.md carries no row for RFC 6482.

## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 0 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 9 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level), not checked** | **9** | every mandatory requirement appears in exactly one group above |

**Annotated (including scoped evidence) (9):** [`RFC6482-3.1-1`](#rfc6482-3.1-1), [`RFC6482-2-1`](#rfc6482-2-1), [`RFC6482-3.3-1`](#rfc6482-3.3-1), [`RFC6482-3.3-2`](#rfc6482-3.3-2), [`RFC6482-4-1`](#rfc6482-4-1), [`RFC6482-4-2`](#rfc6482-4-2), [`RFC6482-4-3`](#rfc6482-4-3), [`RFC6482-5-1`](#rfc6482-5-1), [`RFC6482-5-2`](#rfc6482-5-2)

## Figures

- **MUST bar**: Not built 9
- **Overview bar**: Not assessed 1, Not built 9

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 9 |
| MUST rows kept (the MUST bar) | 9 |
| Ze verified | 0 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 9 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 1 |
| SHOULD verified | 0 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 1 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc6482.json](../../../../../data/rfc/rfc6482.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC6482-3.1-1` | The version number of the RouteOriginAttestation MUST be 0. (Section 3.1) | MUST | 3.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze reads no RouteOriginAttestation version. ze never parses or builds the CMS-signed ROA object: it consumes Validated ROA Payloads from an RPKI cache over RTR (internal/component/bgp/plugins/rpki/rtr_pdu.go), and the cache the operator runs performs this as the relying party (the summary's Implementation is third-party). No owner decision declines relying-party validation in ze, so the row is a gap and stays outside Ze's count |
| `RFC6482-2-1` | This OID MUST appear both within the eContentType in the encapContentInfo object as well as the content-type signed attribute in the signerInfo object (see [RFC6488]). (Section 2) | MUST | 2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze checks no eContentType or content-type signed attribute. ze never parses or builds the CMS-signed ROA object: it consumes Validated ROA Payloads from an RPKI cache over RTR (internal/component/bgp/plugins/rpki/rtr_pdu.go), and the cache the operator runs performs this as the relying party (the summary's Implementation is third-party). No owner decision declines relying-party validation in ze, so the row is a gap and stays outside Ze's count |
| `RFC6482-3.3-1` | This specification only supports IPv4 and IPv6. Therefore, addressFamily MUST be either 0001 or 0002. (Section 3.3) | MUST | 3.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze reads no ROA addressFamily: an RTR Prefix PDU names its family by PDU type. ze never parses or builds the CMS-signed ROA object: it consumes Validated ROA Payloads from an RPKI cache over RTR (internal/component/bgp/plugins/rpki/rtr_pdu.go), and the cache the operator runs performs this as the relying party (the summary's Implementation is third-party). No owner decision declines relying-party validation in ze, so the row is a gap and stays outside Ze's count |
| `RFC6482-3.3-2` | If present, the maxLength MUST be an integer greater than or equal to the length of the accompanying prefix, and less than or equal to the length (in bits) of an IP address in the address family (32 for IPv4 and 128 for IPv6). (Section 3.3) | MUST | 3.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze reads no ROA maxLength: internal/component/bgp/plugins/rpki/rtr_pdu.go checks the maxLength of an RTR Prefix PDU under RFC 8210, a different object. ze never parses or builds the CMS-signed ROA object: it consumes Validated ROA Payloads from an RPKI cache over RTR (internal/component/bgp/plugins/rpki/rtr_pdu.go), and the cache the operator runs performs this as the relying party (the summary's Implementation is third-party). No owner decision declines relying-party validation in ze, so the row is a gap and stays outside Ze's count |
| `RFC6482-4-1` | Before a relying party can use a ROA to validate a routing announcement, the relying party MUST first validate the ROA. (Section 4) | MUST | 4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze validates no ROA before using the payload derived from it. ze never parses or builds the CMS-signed ROA object: it consumes Validated ROA Payloads from an RPKI cache over RTR (internal/component/bgp/plugins/rpki/rtr_pdu.go), and the cache the operator runs performs this as the relying party (the summary's Implementation is third-party). No owner decision declines relying-party validation in ze, so the row is a gap and stays outside Ze's count |
| `RFC6482-4-2` | To validate a ROA, the relying party MUST perform all the validation checks specified in [RFC6488] as well as the following additional ROA-specific validation step. (Section 4) | MUST | 4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze performs none of the RFC 6488 checks or the ROA-specific step. ze never parses or builds the CMS-signed ROA object: it consumes Validated ROA Payloads from an RPKI cache over RTR (internal/component/bgp/plugins/rpki/rtr_pdu.go), and the cache the operator runs performs this as the relying party (the summary's Implementation is third-party). No owner decision declines relying-party validation in ze, so the row is a gap and stays outside Ze's count |
| `RFC6482-4-3` | To validate a ROA, the relying party MUST perform all the validation checks specified in [RFC6488] as well as the following additional ROA-specific validation step. o The IP address delegation extension [RFC3779] is present in the end-entity (EE) certificate (contained within the ROA), and each IP address prefix(es) in the ROA is contained within the set of IP addresses specified by the EE certificate's IP address delegation extension. (Section 4) | MUST | 4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze holds no EE certificate and checks no prefix against an IP address delegation extension. ze never parses or builds the CMS-signed ROA object: it consumes Validated ROA Payloads from an RPKI cache over RTR (internal/component/bgp/plugins/rpki/rtr_pdu.go), and the cache the operator runs performs this as the relying party (the summary's Implementation is third-party). No owner decision declines relying-party validation in ze, so the row is a gap and stays outside Ze's count |
| `RFC6482-5-1` | Thus, the integrity of a ROA MUST be established. (Section 5) | MUST | 5 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze establishes no ROA integrity. ze never parses or builds the CMS-signed ROA object: it consumes Validated ROA Payloads from an RPKI cache over RTR (internal/component/bgp/plugins/rpki/rtr_pdu.go), and the cache the operator runs performs this as the relying party (the summary's Implementation is third-party). No owner decision declines relying-party validation in ze, so the row is a gap and stays outside Ze's count |
| `RFC6482-5-2` | Specifically, one MUST verify the signature on the ROA using an X.509 certificate issued under this PKI, and check that the prefix(es) in the ROA match those in the certificate's address space extension. (Section 5) | MUST | 5 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze verifies no ROA signature and matches no prefix against a certificate's address space extension. ze never parses or builds the CMS-signed ROA object: it consumes Validated ROA Payloads from an RPKI cache over RTR (internal/component/bgp/plugins/rpki/rtr_pdu.go), and the cache the operator runs performs this as the relying party (the summary's Implementation is third-party). No owner decision declines relying-party validation in ze, so the row is a gap and stays outside Ze's count |
| `RFC6482-3.3-3` | Additionally, a ROA MAY contain two ROAIPAddress elements, where the IP address prefix is identical in both cases. However, this is NOT RECOMMENDED as, in such a case, the ROAIPAddress with the shorter maxLength grants no additional privileges to the indicated AS and thus can be omitted without changing the meaning of the ROA. (Section 3.3) | NOT RECOMMENDED | 3.3 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC6482-3.1-1`](#rfc6482-3.1-1) The version number of the RouteOriginAttestation MUST be 0. (Section 3.1) | {gap}, no test | ze reads no RouteOriginAttestation version. ze never parses or builds the CMS-signed ROA object: it consumes Validated ROA Payloads from an RPKI cache over RTR (internal/component/bgp/plugins/rpki/rtr_pdu.go), and the cache the operator runs performs this as the relying party (the summary's Implementation is third-party). No owner decision declines relying-party validation in ze, so the row is a gap and stays outside Ze's count |
| [`RFC6482-2-1`](#rfc6482-2-1) This OID MUST appear both within the eContentType in the encapContentInfo object as well as the content-type signed attribute in the signerInfo object (see [RFC6488]). (Section 2) | {gap}, no test | ze checks no eContentType or content-type signed attribute. ze never parses or builds the CMS-signed ROA object: it consumes Validated ROA Payloads from an RPKI cache over RTR (internal/component/bgp/plugins/rpki/rtr_pdu.go), and the cache the operator runs performs this as the relying party (the summary's Implementation is third-party). No owner decision declines relying-party validation in ze, so the row is a gap and stays outside Ze's count |
| [`RFC6482-3.3-1`](#rfc6482-3.3-1) This specification only supports IPv4 and IPv6. Therefore, addressFamily MUST be either 0001 or 0002. (Section 3.3) | {gap}, no test | ze reads no ROA addressFamily: an RTR Prefix PDU names its family by PDU type. ze never parses or builds the CMS-signed ROA object: it consumes Validated ROA Payloads from an RPKI cache over RTR (internal/component/bgp/plugins/rpki/rtr_pdu.go), and the cache the operator runs performs this as the relying party (the summary's Implementation is third-party). No owner decision declines relying-party validation in ze, so the row is a gap and stays outside Ze's count |
| [`RFC6482-3.3-2`](#rfc6482-3.3-2) If present, the maxLength MUST be an integer greater than or equal to the length of the accompanying prefix, and less than or equal to the length (in bits) of an IP address in the address family (32 for IPv4 and 128 for IPv6). (Section 3.3) | {gap}, no test | ze reads no ROA maxLength: internal/component/bgp/plugins/rpki/rtr_pdu.go checks the maxLength of an RTR Prefix PDU under RFC 8210, a different object. ze never parses or builds the CMS-signed ROA object: it consumes Validated ROA Payloads from an RPKI cache over RTR (internal/component/bgp/plugins/rpki/rtr_pdu.go), and the cache the operator runs performs this as the relying party (the summary's Implementation is third-party). No owner decision declines relying-party validation in ze, so the row is a gap and stays outside Ze's count |
| [`RFC6482-4-1`](#rfc6482-4-1) Before a relying party can use a ROA to validate a routing announcement, the relying party MUST first validate the ROA. (Section 4) | {gap}, no test | ze validates no ROA before using the payload derived from it. ze never parses or builds the CMS-signed ROA object: it consumes Validated ROA Payloads from an RPKI cache over RTR (internal/component/bgp/plugins/rpki/rtr_pdu.go), and the cache the operator runs performs this as the relying party (the summary's Implementation is third-party). No owner decision declines relying-party validation in ze, so the row is a gap and stays outside Ze's count |
| [`RFC6482-4-2`](#rfc6482-4-2) To validate a ROA, the relying party MUST perform all the validation checks specified in [RFC6488] as well as the following additional ROA-specific validation step. (Section 4) | {gap}, no test | ze performs none of the RFC 6488 checks or the ROA-specific step. ze never parses or builds the CMS-signed ROA object: it consumes Validated ROA Payloads from an RPKI cache over RTR (internal/component/bgp/plugins/rpki/rtr_pdu.go), and the cache the operator runs performs this as the relying party (the summary's Implementation is third-party). No owner decision declines relying-party validation in ze, so the row is a gap and stays outside Ze's count |
| [`RFC6482-4-3`](#rfc6482-4-3) To validate a ROA, the relying party MUST perform all the validation checks specified in [RFC6488] as well as the following additional ROA-specific validation step. o The IP address delegation extension [RFC3779] is present in the end-entity (EE) certificate (contained within the ROA), and each IP address prefix(es) in the ROA is contained within the set of IP addresses specified by the EE certificate's IP address delegation extension. (Section 4) | {gap}, no test | ze holds no EE certificate and checks no prefix against an IP address delegation extension. ze never parses or builds the CMS-signed ROA object: it consumes Validated ROA Payloads from an RPKI cache over RTR (internal/component/bgp/plugins/rpki/rtr_pdu.go), and the cache the operator runs performs this as the relying party (the summary's Implementation is third-party). No owner decision declines relying-party validation in ze, so the row is a gap and stays outside Ze's count |
| [`RFC6482-5-1`](#rfc6482-5-1) Thus, the integrity of a ROA MUST be established. (Section 5) | {gap}, no test | ze establishes no ROA integrity. ze never parses or builds the CMS-signed ROA object: it consumes Validated ROA Payloads from an RPKI cache over RTR (internal/component/bgp/plugins/rpki/rtr_pdu.go), and the cache the operator runs performs this as the relying party (the summary's Implementation is third-party). No owner decision declines relying-party validation in ze, so the row is a gap and stays outside Ze's count |
| [`RFC6482-5-2`](#rfc6482-5-2) Specifically, one MUST verify the signature on the ROA using an X.509 certificate issued under this PKI, and check that the prefix(es) in the ROA match those in the certificate's address space extension. (Section 5) | {gap}, no test | ze verifies no ROA signature and matches no prefix against a certificate's address space extension. ze never parses or builds the CMS-signed ROA object: it consumes Validated ROA Payloads from an RPKI cache over RTR (internal/component/bgp/plugins/rpki/rtr_pdu.go), and the cache the operator runs performs this as the relying party (the summary's Implementation is third-party). No owner decision declines relying-party validation in ze, so the row is a gap and stays outside Ze's count |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC6482-3.1-1`](#rfc6482-3.1-1)

The version number of the RouteOriginAttestation MUST be 0. (Section 3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6482-3.1-1, so there is no linked test.

### [`RFC6482-2-1`](#rfc6482-2-1)

This OID MUST appear both within the eContentType in the encapContentInfo object as well as the content-type signed attribute in the signerInfo object (see [RFC6488]). (Section 2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6482-2-1, so there is no linked test.

### [`RFC6482-3.3-1`](#rfc6482-3.3-1)

This specification only supports IPv4 and IPv6. Therefore, addressFamily MUST be either 0001 or 0002. (Section 3.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6482-3.3-1, so there is no linked test.

### [`RFC6482-3.3-2`](#rfc6482-3.3-2)

If present, the maxLength MUST be an integer greater than or equal to the length of the accompanying prefix, and less than or equal to the length (in bits) of an IP address in the address family (32 for IPv4 and 128 for IPv6). (Section 3.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6482-3.3-2, so there is no linked test.

### [`RFC6482-4-1`](#rfc6482-4-1)

Before a relying party can use a ROA to validate a routing announcement, the relying party MUST first validate the ROA. (Section 4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6482-4-1, so there is no linked test.

### [`RFC6482-4-2`](#rfc6482-4-2)

To validate a ROA, the relying party MUST perform all the validation checks specified in [RFC6488] as well as the following additional ROA-specific validation step. (Section 4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6482-4-2, so there is no linked test.

### [`RFC6482-4-3`](#rfc6482-4-3)

To validate a ROA, the relying party MUST perform all the validation checks specified in [RFC6488] as well as the following additional ROA-specific validation step. o The IP address delegation extension [RFC3779] is present in the end-entity (EE) certificate (contained within the ROA), and each IP address prefix(es) in the ROA is contained within the set of IP addresses specified by the EE certificate's IP address delegation extension. (Section 4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6482-4-3, so there is no linked test.

### [`RFC6482-5-1`](#rfc6482-5-1)

Thus, the integrity of a ROA MUST be established. (Section 5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6482-5-1, so there is no linked test.

### [`RFC6482-5-2`](#rfc6482-5-2)

Specifically, one MUST verify the signature on the ROA using an X.509 certificate issued under this PKI, and check that the prefix(es) in the ROA match those in the certificate's address space extension. (Section 5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6482-5-2, so there is no linked test.

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-27 |
| Register | prose |
| Source | standards/rfc/full/rfc6482.txt |
| Source fingerprint | 035b0b690b67aecd |
| Record | standards/rfc/extraction/rfc6482.json |
| Mapped sentences | 8 |
| Declined as scope | 2 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 1 | reviewed | not stated |
| `1` | not stated | 1 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 1 | reviewed | not stated |
| `3` | not stated | 0 | reviewed | not stated |
| `3.1` | not stated | 1 | reviewed | not stated |
| `3.2` | not stated | 0 | reviewed | not stated |
| `3.3` | not stated | 2 | reviewed | not stated |
| `4` | not stated | 2 | reviewed | not stated |
| `5` | not stated | 2 | reviewed | not stated |
| `6` | not stated | 0 | reviewed | not stated |
| `7` | not stated | 0 | reviewed | not stated |
| `8` | not stated | 0 | reviewed | not stated |
| `8.1` | not stated | 0 | reviewed | not stated |
| `8.2` | not stated | 0 | reviewed | not stated |
| `A` | Appendix A | 0 | reviewed | Appendix A. Until 2026-09-27 the heading reader did not read this appendix's heading, so its text was read as part of the section before it. It carries no site, so no decision moved. |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `front:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | IETF Trust Legal Provisions boilerplate on the status page. The lowercase 'must include Simplified BSD License text' governs reuse of the document's code components, not ROA behaviour. | Code Components extracted from this document must include Simplified BSD License text as described in Section 4.e of the Trust Legal Provisions and are provided without warranty as described in the Simplified BSD License. |
| `1:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Item 3 of the Introduction's list of what this document specifies. It describes the document's own contents; the obligation itself is Section 4's 'the relying party MUST perform all the validation checks specified in [RFC6488] as well as the following additional ROA-specific validation step', which site 4:2 maps. | An additional step required to validate ROAs (in addition to the validation steps specified in [RFC6488]). |

## Superseded

RFC 6482 is obsoleted by RFC 9582.

| Requirement | Disposition | Now stated at | Reason |
|---|---|---|---|
| [`RFC6482-3.1-1`](#rfc6482-3.1-1) The version number of the RouteOriginAttestation MUST be 0. (Section 3.1) | restated | RFC9582-4.1-1 | RFC 9582 Section 4.1 keeps the obligation unchanged |
| [`RFC6482-2-1`](#rfc6482-2-1) This OID MUST appear both within the eContentType in the encapContentInfo object as well as the content-type signed attribute in the signerInfo object (see [RFC6488]). (Section 2) | restated | RFC9582-3-1 | RFC 9582 Section 3 keeps the obligation and the OID unchanged |
| [`RFC6482-3.3-1`](#rfc6482-3.3-1) This specification only supports IPv4 and IPv6. Therefore, addressFamily MUST be either 0001 or 0002. (Section 3.3) | restated | RFC9582-4.3.1-1 | RFC 9582 Section 4.3.1 keeps the obligation unchanged |
| [`RFC6482-3.3-2`](#rfc6482-3.3-2) If present, the maxLength MUST be an integer greater than or equal to the length of the accompanying prefix, and less than or equal to the length (in bits) of an IP address in the address family (32 for IPv4 and 128 for IPv6). (Section 3.3) | restated | RFC9582-4.3.2.2-1 | RFC 9582 Section 4.3.2.2 keeps the same lower and upper bounds |
| [`RFC6482-4-1`](#rfc6482-4-1) Before a relying party can use a ROA to validate a routing announcement, the relying party MUST first validate the ROA. (Section 4) | restated | RFC9582-5-1 | RFC 9582 Section 5 keeps the obligation unchanged |
| [`RFC6482-4-2`](#rfc6482-4-2) To validate a ROA, the relying party MUST perform all the validation checks specified in [RFC6488] as well as the following additional ROA-specific validation step. (Section 4) | restated | RFC9582-5-2 | RFC 9582 Section 5 keeps the RFC 6488 checks and lists four ROA-specific steps where RFC 6482 has one |
| [`RFC6482-4-3`](#rfc6482-4-3) To validate a ROA, the relying party MUST perform all the validation checks specified in [RFC6488] as well as the following additional ROA-specific validation step. o The IP address delegation extension [RFC3779] is present in the end-entity (EE) certificate (contained within the ROA), and each IP address prefix(es) in the ROA is contained within the set of IP addresses specified by the EE certificate's IP address delegation extension. (Section 4) | restated | RFC9582-5-6 | RFC 9582 Section 5 keeps the step, for every IP address prefix in the ROA payload |
| [`RFC6482-5-1`](#rfc6482-5-1) Thus, the integrity of a ROA MUST be established. (Section 5) | restated | RFC9582-6-1 | RFC 9582 Section 6 keeps the obligation unchanged |
| [`RFC6482-5-2`](#rfc6482-5-2) Specifically, one MUST verify the signature on the ROA using an X.509 certificate issued under this PKI, and check that the prefix(es) in the ROA match those in the certificate's address space extension. (Section 5) | restated | RFC9582-6-2 | RFC 9582 Section 6 keeps the signature check and words the prefix check as containment in the certificate's IP address delegation extension, where RFC 6482 says match |
| [`RFC6482-3.3-3`](#rfc6482-3.3-3) Additionally, a ROA MAY contain two ROAIPAddress elements, where the IP address prefix is identical in both cases. However, this is NOT RECOMMENDED as, in such a case, the ROAIPAddress with the shorter maxLength grants no additional privileges to the indicated AS and thus can be omitted without changing the meaning of the ROA. (Section 3.3) | restated | RFC9582-4.3.2.3-1 | RFC 9582 Section 4.3.2.3 keeps the recommendation unchanged |
