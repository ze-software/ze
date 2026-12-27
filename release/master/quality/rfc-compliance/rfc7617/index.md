# RFC 7617 - The 'Basic' HTTP Authentication Scheme

HTTP Basic authentication: config archive uploads and the metrics exporter. Every requirement listed for RFC 7617, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 5 | of 6 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 1 | of 6 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 6 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 6 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 0 | of 6 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Tests shown to detect a fault | 15 | 15 of 15 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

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
| Public row | HTTP Basic authentication: config archive uploads and the metrics exporter |
| Automatic checks | Included |
| Requirements | 11 |
| Mandatory requirements (MUST level) | 6 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 15 |
| Tests linked to requirements | 15 |
| Recorded audit verdicts | 0 |
| Fault test records | 15 |
| Summary | `standards/rfc/short/rfc7617.md` |
| Requirement table | `standards/rfc/requirements/rfc7617.md` |
| RFC text | `standards/rfc/full/rfc7617.txt` |

## Automatic checks

Included in automatic checks: The Basic HTTP authentication scheme. Ze plays both roles: a client, the config archive uploader (`internal/component/config/archive/archive.go` `ToHTTP`, sending `Request.SetBasicAuth` from the `system archive <name> username` and `password` leaves validated by `archive-username` and `archive-password` in `internal/component/config/validators_archive.go`), the appliance push (`internal/appliance/cmd_push.go`, user `gokrazy`) and the container registry client (`internal/plugins/container/registry/auth.go` `answerChallenge`, which answers a Basic challenge with `client.go` `Credentials.basic`); and a server, the Prometheus metrics exporter (`internal/component/telemetry/exporter/server.go` `basicAuthMiddleware`). Every MUST-level row is classified. The two client credential rules, no control character in the user-id or password (`RFC7617-2-4`) and no colon in the user-id (`RFC7617-2-5`), are enforced at config verify by `ArchiveUsernameValidator` and `ArchivePasswordValidator` (`internal/component/config/validators_archive.go`) and proven by tagged unit tests (`internal/component/config/rfc7617_archive_credentials_test.go`) and `test/parse/cli-config-archive-invalid-refused.ci`. The challenge rows (`RFC7617-2-1`, `RFC7617-2-3`) and the server character-support rows (`RFC7617-2.1-1`, `RFC7617-2.1-2`) are met by the code named in their sections below with tagged tests in `internal/component/telemetry/exporter/rfc7617_basic_auth_test.go` and `internal/plugins/container/registry/rfc7617_challenge_test.go`.

## Published support status

**Area:** HTTP Basic authentication: config archive uploads and the metrics exporter

**Test verification:** 6 of 6 MUST proven

**Evidence:** functional 2, unit 4

**Unmet:** -


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 5 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 1 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **6** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (5):** [`RFC7617-2-3`](#rfc7617-2-3), [`RFC7617-2-4`](#rfc7617-2-4), [`RFC7617-2-5`](#rfc7617-2-5), [`RFC7617-2.1-1`](#rfc7617-2.1-1), [`RFC7617-2.1-2`](#rfc7617-2.1-2)

**Annotated (including scoped evidence) (1):** [`RFC7617-2-1`](#rfc7617-2-1)

## Figures

- **MUST bar**: Ze verified 6
- **Overview bar**: Ze MUST verified 6, Not assessed 5

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | complete |
| MUST rows | 6 |
| MUST rows kept (the MUST bar) | 6 |
| Ze verified | 6 |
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
| SHOULD / MAY rows | 5 |
| SHOULD verified | 0 |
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

Source: [data/rfc/rfc7617.json](../../../../../data/rfc/rfc7617.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC7617-2-1` | The authentication parameter 'realm' is REQUIRED ([RFC7235], Section 2.2). (§2) | REQUIRED | 2 | **positive:** `unit/verify` [`TestRFC7617BasicChallengeIncludesRequiredRealm`](https://github.com/ze-software/ze/blob/main/internal/component/telemetry/exporter/rfc7617_basic_auth_test.go#L24). **negative:** no negative test. **{single-polarity}:** Ze's HTTP Basic server (internal/component/telemetry/exporter/server.go::basicAuthMiddleware and basicAuthChallenge) always emits the required realm parameter in every 401 Basic challenge, defaulting empty Realm config to "ze prometheus"; no client input exists on the server side to reject a missing realm parameter |
| `RFC7617-2-3` | unknown parameters MUST be ignored by recipients (§2) | MUST | 2 | **positive:** `unit/verify` [`TestRFC7617BasicChallengeIgnoresUnknownParameters`](https://github.com/ze-software/ze/blob/main/internal/plugins/container/registry/rfc7617_challenge_test.go#L15). **negative:** `unit/verify` [`TestRFC7617BasicChallengeIgnoresUnknownParameters`](https://github.com/ze-software/ze/blob/main/internal/plugins/container/registry/rfc7617_challenge_test.go#L16) |
| `RFC7617-2-4` | The user-id and password MUST NOT contain any control characters (see "CTL" in Appendix B.1 of [RFC5234]). (§2) | MUST NOT | 2 | **positive:** `unit/verify` [`TestValidateArchivePassword`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7617_archive_credentials_test.go#L133). **positive:** `unit/verify` [`TestValidateArchiveUsername`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7617_archive_credentials_test.go#L36). **negative:** `unit/verify` [`TestValidateArchivePassword`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7617_archive_credentials_test.go#L136). **negative:** `unit/verify` [`TestValidateArchiveUsername`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7617_archive_credentials_test.go#L39). **negative:** `functional/verify` [`cli-config-archive-invalid-refused.ci`](https://github.com/ze-software/ze/blob/main/test/parse/cli-config-archive-invalid-refused.ci#L31) |
| `RFC7617-2-5` | Furthermore, a user-id containing a colon character is invalid, as the first colon in a user-pass string separates user-id and password from one another; text after the first colon is part of the password. (§2) | MUST | 2 | **positive:** `unit/verify` [`TestValidateArchiveUsername`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7617_archive_credentials_test.go#L30). **negative:** `unit/verify` [`TestValidateArchiveUsername`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7617_archive_credentials_test.go#L33). **negative:** `functional/verify` [`cli-config-archive-invalid-refused.ci`](https://github.com/ze-software/ze/blob/main/test/parse/cli-config-archive-invalid-refused.ci#L35) |
| `RFC7617-2.1-1` | For the user-id, recipients MUST support all characters defined in the "UsernameCasePreserved" profile defined in Section 3.3 of [RFC7613], with the exception of the colon (":") character. (§2.1) | MUST | 2.1 | **positive:** `unit/verify` [`TestRFC7617BasicUserIDUsernameCasePreserved`](https://github.com/ze-software/ze/blob/main/internal/component/telemetry/exporter/rfc7617_basic_auth_test.go#L82). **negative:** `unit/verify` [`TestRFC7617BasicUserIDUsernameCasePreserved`](https://github.com/ze-software/ze/blob/main/internal/component/telemetry/exporter/rfc7617_basic_auth_test.go#L83) |
| `RFC7617-2.1-2` | For the password, recipients MUST support all characters defined in the "OpaqueString" profile defined in Section 4.2 of [RFC7613]. (§2.1) | MUST | 2.1 | **positive:** `unit/verify` [`TestRFC7617BasicPasswordOpaqueString`](https://github.com/ze-software/ze/blob/main/internal/component/telemetry/exporter/rfc7617_basic_auth_test.go#L169). **negative:** `unit/verify` [`TestRFC7617BasicPasswordOpaqueString`](https://github.com/ze-software/ze/blob/main/internal/component/telemetry/exporter/rfc7617_basic_auth_test.go#L170) |
| `RFC7617-2.2-1` | A client SHOULD assume that resources identified by URIs with a prefix-match of the authentication scope are also within the protection space specified by the realm value of that authenticated request. (§2.2) | SHOULD | 2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7617-4-1` | Because Basic authentication involves the cleartext transmission of passwords, it SHOULD NOT be used (without enhancements such as HTTPS [RFC2818]) to protect sensitive or valuable information. (§4) | SHOULD NOT | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC7617-2-2` | The authentication parameter 'charset' is OPTIONAL (see Section 2.1). (§2) | OPTIONAL | 2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7617-2.2-2` | A client MAY preemptively send the corresponding Authorization header field with requests for resources in that space without receipt of another challenge from the server. (§2.2) | MAY | 2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7617-2.2-3` | when a client sends a request to a proxy, it MAY reuse a user-id and password (§2.2) | MAY | 2.2 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

RFC 7617 lists no missing behavior, and every mandatory requirement included in automatic checks has a linked test.

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC7617-2-1`](#rfc7617-2-1)

The authentication parameter 'realm' is REQUIRED ([RFC7235], Section 2.2). (§2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC7617BasicChallengeIncludesRequiredRealm`](https://github.com/ze-software/ze/blob/main/internal/component/telemetry/exporter/rfc7617_basic_auth_test.go#L24) | unit/verify | revert, verified |

### [`RFC7617-2-3`](#rfc7617-2-3)

unknown parameters MUST be ignored by recipients (§2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7617BasicChallengeIgnoresUnknownParameters`](https://github.com/ze-software/ze/blob/main/internal/plugins/container/registry/rfc7617_challenge_test.go#L16) | unit/verify | revert, verified |
| positive | [`TestRFC7617BasicChallengeIgnoresUnknownParameters`](https://github.com/ze-software/ze/blob/main/internal/plugins/container/registry/rfc7617_challenge_test.go#L15) | unit/verify | revert, verified |

### [`RFC7617-2-4`](#rfc7617-2-4)

The user-id and password MUST NOT contain any control characters (see "CTL" in Appendix B.1 of [RFC5234]). (§2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestValidateArchivePassword`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7617_archive_credentials_test.go#L136) | unit/verify | mutant, verified |
| negative | [`TestValidateArchiveUsername`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7617_archive_credentials_test.go#L39) | unit/verify | mutant, verified |
| negative | [`cli-config-archive-invalid-refused.ci`](https://github.com/ze-software/ze/blob/main/test/parse/cli-config-archive-invalid-refused.ci#L31) | functional/verify | mutant, verified |
| positive | [`TestValidateArchivePassword`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7617_archive_credentials_test.go#L133) | unit/verify | mutant, verified |
| positive | [`TestValidateArchiveUsername`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7617_archive_credentials_test.go#L36) | unit/verify | mutant, verified |

### [`RFC7617-2-5`](#rfc7617-2-5)

Furthermore, a user-id containing a colon character is invalid, as the first colon in a user-pass string separates user-id and password from one another; text after the first colon is part of the password. (§2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestValidateArchiveUsername`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7617_archive_credentials_test.go#L33) | unit/verify | mutant, verified |
| negative | [`cli-config-archive-invalid-refused.ci`](https://github.com/ze-software/ze/blob/main/test/parse/cli-config-archive-invalid-refused.ci#L35) | functional/verify | mutant, verified |
| positive | [`TestValidateArchiveUsername`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7617_archive_credentials_test.go#L30) | unit/verify | mutant, verified |

### [`RFC7617-2.1-1`](#rfc7617-2.1-1)

For the user-id, recipients MUST support all characters defined in the "UsernameCasePreserved" profile defined in Section 3.3 of [RFC7613], with the exception of the colon (":") character. (§2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7617BasicUserIDUsernameCasePreserved`](https://github.com/ze-software/ze/blob/main/internal/component/telemetry/exporter/rfc7617_basic_auth_test.go#L83) | unit/verify | revert, verified |
| positive | [`TestRFC7617BasicUserIDUsernameCasePreserved`](https://github.com/ze-software/ze/blob/main/internal/component/telemetry/exporter/rfc7617_basic_auth_test.go#L82) | unit/verify | revert, verified |

### [`RFC7617-2.1-2`](#rfc7617-2.1-2)

For the password, recipients MUST support all characters defined in the "OpaqueString" profile defined in Section 4.2 of [RFC7613]. (§2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7617BasicPasswordOpaqueString`](https://github.com/ze-software/ze/blob/main/internal/component/telemetry/exporter/rfc7617_basic_auth_test.go#L170) | unit/verify | revert, verified |
| positive | [`TestRFC7617BasicPasswordOpaqueString`](https://github.com/ze-software/ze/blob/main/internal/component/telemetry/exporter/rfc7617_basic_auth_test.go#L169) | unit/verify | revert, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-11-29 |
| Register | prose |
| Source | standards/rfc/full/rfc7617.txt |
| Source fingerprint | 3db2eb2779c6bc61 |
| Record | standards/rfc/extraction/rfc7617.json |
| Mapped sentences | 5 |
| Declined as scope | 2 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 1 | reviewed | not stated |
| `1` | not stated | 0 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 4 | reviewed | not stated |
| `2.1` | not stated | 2 | reviewed | not stated |
| `2.2` | not stated | 0 | reviewed | not stated |
| `3` | not stated | 0 | reviewed | not stated |
| `4` | not stated | 0 | reviewed | not stated |
| `5` | not stated | 0 | skipped (iana) | IANA Considerations: the registry entry for the Basic scheme was updated to reference this document; no implementer obligation. |
| `6` | References heading only | 0 | skipped (references) | References heading only. |
| `6.1` | Normative References: citations only | 0 | skipped (references) | Normative References: citations only. |
| `6.2` | Informative References: citations only | 0 | skipped (references) | Informative References: citations only. |
| `A` | not stated | 0 | reviewed | not stated |
| `B` | not stated | 0 | reviewed | not stated |
| `B.1` | not stated | 0 | reviewed | not stated |
| `B.2` | not stated | 0 | reviewed | not stated |
| `B.3` | not stated | 0 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `front:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Boilerplate: the sentence is part of the Copyright Notice and constrains reuse of code taken from the document, not the behavior of a Basic authentication client or server. | Code Components extracted from this document must include Simplified BSD License text as described in Section 4.e of the Trust Legal Provisions and are provided without warranty as described in the Simplified BSD License. |
| `2:3` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Quotation: "Required" is part of the name of the 407 (Proxy Authentication Required) status code, and the sentence states what a proxy can do, with no RFC 2119 keyword. | A proxy can respond with a similar challenge using the 407 (Proxy Authentication Required) status code ([RFC7235], Section 3.2) and the Proxy-Authenticate header field ([RFC7235], Section 4.3). |

## Superseded

No document obsoletes RFC 7617, so its obligations are stated where they were written.
