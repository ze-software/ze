# RFC 7950 - The YANG 1.1 Data Modeling Language

YANG 1.1 data modeling. Every requirement listed for RFC 7950, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 35 | of 91 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 1 | of 91 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 91 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Tests shown to detect a fault | 154 | 154 of 160 tests linked to requirements, 6 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Partial test coverage | 5 | of 91 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 50 | of 91 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Audit verdicts | 40 | of 91 mandatory requirements reviewed | 15 weak, wrong or unimplemented, 1 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 91 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 91 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 91 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 91 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 91 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 91 | of 91 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 91 mandatory requirements: they add up to 91. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

A color names what the measure MEANS, not how well Ze scores on it. Green is a good outcome at any value, red is a bad one, and neither a population nor a scope count is an outcome, so both take no color. The number under the label is what says how far Ze has got. An outlined card with no colored edge, under Totals, is a total the other cards are counted against, not a measure.

| Card | Tone here | Why that color |
|---|---|---|
| Out of scope | neutral | no color: an obligation that never bound Ze is neither an achievement nor a failure, and counting it either way would be a claim |
| Tested both ways | ok | green at every value: a test pair is the outcome this gate exists to produce, and the count under the label is what says how far Ze has got |
| One polarity plus reason | ok | green at every value: where no counter-case exists, one polarity IS the complete answer, and a recorded reason is what the gate demands beside it |
| One polarity, unexcused | ok | green at zero, RED above it: one test direction is missing without a recorded reason |
| Partial test coverage | bad | green at zero, RED above it: testing one clause does not verify the whole requirement |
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
| Public row | YANG 1.1 data modeling |
| Automatic checks | Included |
| Requirements | 91 |
| Mandatory requirements (MUST level) | 91 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 50 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 160 |
| Tests linked to requirements | 160 |
| Recorded audit verdicts | 40 |
| Fault test records | 154 |
| Summary | `standards/rfc/short/rfc7950.md` |
| Requirement table | `standards/rfc/requirements/rfc7950.md` |
| RFC text | `standards/rfc/full/rfc7950.txt` |

## Automatic checks

Included in automatic checks: The YANG 1.1 Data Modeling Language (ze config validator). The extraction walk of 2026-09-21 read all 227 MUST sites and rewrote this ledger: it added 67 MUST rows the checklist did not carry, covering module and submodule structure, identifier and prefix scoping, typedef and leaf definition rules, list keys and unique constraints, choice, grouping, augment, identity, feature, deviation, status and when rules, the Section 8.1 validity conditions and the Section 8.3 enforcement windows, the built-in type restrictions of Section 9, the module update rules of Section 11 and the YANG 1/1.1 coexistence rules of Section 12. On 2026-09-21 twelve of the added rows gained positive and negative tags (seven at the loader boundary in internal/component/config/yang/rfc7950_loader_test.go, decimal64 and default validation in the validator and the schema builder), one is single-polarity, and the forty-eight left carry {gap} rows naming their specs. Of the nine rows that stood before the walk, four are met with positive+negative tags in internal/component/config: 8.3.1-1 (a value violating a range, length, or pattern restriction is an error), 9.6-1 (an enum value must be one of the defined enums), 9.12-1 (a union value must match at least one member type), and 7.6.5-1 (a missing mandatory node is an error). Five more are gaps: 7.5.3-1 (no must statement is evaluated, and a plugin's own module may carry one), 9.2.4-1 (no check that a derived range is equally or more limiting), 9.4.5-1 (every pattern is checked in turn, but no module carries two and no test proves the AND), x-1 (ze's models declare no yang-version and nothing refuses a 1.1 construct without it), and x-2 (no repository check compares enumerations across revisions). The walk excluded 32 sites as the NETCONF protocol binding, the XML encoding and the YIN syntax, none of which ze uses: ze serves its YANG-modeled config over gNMI and its own CLI, and no Go file in internal/ references NETCONF except a port-name table. Three further sites delegate module-name and namespace assignment to the IANA procedure of the earlier YANG specification they cite.

## Published support status

**Area:** YANG 1.1 data modeling

**Test verification:** 36 of 91 MUST proven

**Evidence:** functional 1, unit 35

**Unmet:** RFC7950-11-1, RFC7950-11-2, RFC7950-11-3, RFC7950-12-1, RFC7950-5.1-1, RFC7950-5.3-1, RFC7950-5.5-1, RFC7950-5.6.5-1, RFC7950-6.2.1-1, RFC7950-6.3.1-1, RFC7950-6.4-1, RFC7950-6.4-2, RFC7950-7.1.4-1, RFC7950-7.12-1, RFC7950-7.14.2-1, RFC7950-7.14.3-1, RFC7950-7.15-1, RFC7950-7.16-1, RFC7950-7.17-1, RFC7950-7.18.2-1, RFC7950-7.20.1-1, RFC7950-7.20.2-1, RFC7950-7.20.3-1, RFC7950-7.20.3.2-1, RFC7950-7.21.2-1, RFC7950-7.21.5-1, RFC7950-7.21.5-2, RFC7950-7.3-1, RFC7950-7.5.3-1, RFC7950-7.6.1-4, RFC7950-7.6.5-1, RFC7950-7.7-1, RFC7950-7.7.2-1, RFC7950-7.8.2-1, RFC7950-7.8.3-1, RFC7950-7.9.2-1, RFC7950-7.9.3-1, RFC7950-7.9.4-1, RFC7950-8.1-1, RFC7950-8.1-2, RFC7950-8.1-4, RFC7950-8.3.1-2, RFC7950-8.3.2-1, RFC7950-8.3.3-2, RFC7950-9.10.2-1, RFC7950-9.12-2, RFC7950-9.2.4-1, RFC7950-9.2.4-2, RFC7950-9.4.5-1, RFC7950-9.6.4-1, RFC7950-9.7-1, RFC7950-9.7.4-1, RFC7950-9.7.4.2-1, RFC7950-x-1, RFC7950-x-2


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 35 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 56 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 5 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **91** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (35):** [`RFC7950-9.6-1`](#rfc7950-9.6-1), [`RFC7950-9.12-1`](#rfc7950-9.12-1), [`RFC7950-7.6.5-2`](#rfc7950-7.6.5-2), [`RFC7950-7.6.5-3`](#rfc7950-7.6.5-3), [`RFC7950-6.1.3-1`](#rfc7950-6.1.3-1), [`RFC7950-6.5-1`](#rfc7950-6.5-1), [`RFC7950-7.3.4-1`](#rfc7950-7.3.4-1), [`RFC7950-7.6.1-1`](#rfc7950-7.6.1-1), [`RFC7950-7.6.1-2`](#rfc7950-7.6.1-2), [`RFC7950-7.6.1-3`](#rfc7950-7.6.1-3), [`RFC7950-7.6.3-1`](#rfc7950-7.6.3-1), [`RFC7950-7.6.4-2`](#rfc7950-7.6.4-2), [`RFC7950-7.7.4-1`](#rfc7950-7.7.4-1), [`RFC7950-7.7.5-1`](#rfc7950-7.7.5-1), [`RFC7950-7.19-1`](#rfc7950-7.19-1), [`RFC7950-8.1-3`](#rfc7950-8.1-3), [`RFC7950-8.3-1`](#rfc7950-8.3-1), [`RFC7950-8.3.3-1`](#rfc7950-8.3.3-1), [`RFC7950-9.1-1`](#rfc7950-9.1-1), [`RFC7950-9.3.1-1`](#rfc7950-9.3.1-1), [`RFC7950-9.3.4-1`](#rfc7950-9.3.4-1), [`RFC7950-9.4.4-1`](#rfc7950-9.4.4-1), [`RFC7950-9.5.1-1`](#rfc7950-9.5.1-1), [`RFC7950-9.6.4-2`](#rfc7950-9.6.4-2), [`RFC7950-9.6.4.2-1`](#rfc7950-9.6.4.2-1), [`RFC7950-9.9-1`](#rfc7950-9.9-1), [`RFC7950-9.9.2-1`](#rfc7950-9.9.2-1), [`RFC7950-9.9.3-1`](#rfc7950-9.9.3-1), [`RFC7950-9.10.3-1`](#rfc7950-9.10.3-1), [`RFC7950-9.13-1`](#rfc7950-9.13-1), [`RFC7950-7.2.2-1`](#rfc7950-7.2.2-1), [`RFC7950-7.3.2-1`](#rfc7950-7.3.2-1), [`RFC7950-7.9.2-2`](#rfc7950-7.9.2-2), [`RFC7950-9.1-2`](#rfc7950-9.1-2), [`RFC7950-9.4.4-2`](#rfc7950-9.4.4-2)

**Annotated (including scoped evidence) (56):** [`RFC7950-7.6.5-1`](#rfc7950-7.6.5-1), [`RFC7950-7.5.3-1`](#rfc7950-7.5.3-1), [`RFC7950-9.2.4-1`](#rfc7950-9.2.4-1), [`RFC7950-9.4.5-1`](#rfc7950-9.4.5-1), [`RFC7950-x-1`](#rfc7950-x-1), [`RFC7950-x-2`](#rfc7950-x-2), [`RFC7950-5.1-1`](#rfc7950-5.1-1), [`RFC7950-5.3-1`](#rfc7950-5.3-1), [`RFC7950-5.5-1`](#rfc7950-5.5-1), [`RFC7950-5.6.5-1`](#rfc7950-5.6.5-1), [`RFC7950-6.2-1`](#rfc7950-6.2-1), [`RFC7950-6.2.1-1`](#rfc7950-6.2.1-1), [`RFC7950-6.3.1-1`](#rfc7950-6.3.1-1), [`RFC7950-6.4-1`](#rfc7950-6.4-1), [`RFC7950-6.4-2`](#rfc7950-6.4-2), [`RFC7950-7.1.4-1`](#rfc7950-7.1.4-1), [`RFC7950-7.3-1`](#rfc7950-7.3-1), [`RFC7950-7.6.1-4`](#rfc7950-7.6.1-4), [`RFC7950-7.7-1`](#rfc7950-7.7-1), [`RFC7950-7.7.2-1`](#rfc7950-7.7.2-1), [`RFC7950-7.8.2-1`](#rfc7950-7.8.2-1), [`RFC7950-7.8.3-1`](#rfc7950-7.8.3-1), [`RFC7950-7.9.2-1`](#rfc7950-7.9.2-1), [`RFC7950-7.9.3-1`](#rfc7950-7.9.3-1), [`RFC7950-7.9.4-1`](#rfc7950-7.9.4-1), [`RFC7950-7.12-1`](#rfc7950-7.12-1), [`RFC7950-7.14.2-1`](#rfc7950-7.14.2-1), [`RFC7950-7.14.3-1`](#rfc7950-7.14.3-1), [`RFC7950-7.15-1`](#rfc7950-7.15-1), [`RFC7950-7.16-1`](#rfc7950-7.16-1), [`RFC7950-7.17-1`](#rfc7950-7.17-1), [`RFC7950-7.18.2-1`](#rfc7950-7.18.2-1), [`RFC7950-7.20.1-1`](#rfc7950-7.20.1-1), [`RFC7950-7.20.2-1`](#rfc7950-7.20.2-1), [`RFC7950-7.20.3-1`](#rfc7950-7.20.3-1), [`RFC7950-7.20.3.2-1`](#rfc7950-7.20.3.2-1), [`RFC7950-7.21.2-1`](#rfc7950-7.21.2-1), [`RFC7950-7.21.5-1`](#rfc7950-7.21.5-1), [`RFC7950-8.1-1`](#rfc7950-8.1-1), [`RFC7950-8.1-4`](#rfc7950-8.1-4), [`RFC7950-8.1-2`](#rfc7950-8.1-2), [`RFC7950-8.3.1-2`](#rfc7950-8.3.1-2), [`RFC7950-8.3.2-1`](#rfc7950-8.3.2-1), [`RFC7950-8.3.3-2`](#rfc7950-8.3.3-2), [`RFC7950-9.2.4-2`](#rfc7950-9.2.4-2), [`RFC7950-9.6.4-1`](#rfc7950-9.6.4-1), [`RFC7950-9.7-1`](#rfc7950-9.7-1), [`RFC7950-9.7.4-1`](#rfc7950-9.7.4-1), [`RFC7950-9.7.4.2-1`](#rfc7950-9.7.4.2-1), [`RFC7950-9.10.2-1`](#rfc7950-9.10.2-1), [`RFC7950-9.12-2`](#rfc7950-9.12-2), [`RFC7950-11-1`](#rfc7950-11-1), [`RFC7950-11-2`](#rfc7950-11-2), [`RFC7950-11-3`](#rfc7950-11-3), [`RFC7950-7.21.5-2`](#rfc7950-7.21.5-2), [`RFC7950-12-1`](#rfc7950-12-1)

**Partial test coverage (subset of annotated; zero whole-requirement credit) (5):** [`RFC7950-7.6.5-1`](#rfc7950-7.6.5-1), [`RFC7950-7.9.4-1`](#rfc7950-7.9.4-1), [`RFC7950-7.20.3.2-1`](#rfc7950-7.20.3.2-1), [`RFC7950-8.1-2`](#rfc7950-8.1-2), [`RFC7950-9.10.2-1`](#rfc7950-9.10.2-1)

## Figures

- **MUST bar**: Ze verified 36, Not built 55
- **Overview bar**: Ze MUST verified 36, Not built 55

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 91 |
| MUST rows kept (the MUST bar) | 91 |
| Ze verified | 36 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 55 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 0 |
| SHOULD verified | 0 |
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

Source: [data/rfc/rfc7950.json](../../../../../data/rfc/rfc7950.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC7950-9.6-1` | The enumeration built-in type represents values from a set of assigned names. (§9.6) | MUST | 9.6 | **positive:** `unit/verify` [`TestISISAuthAlgorithmEnumAcceptsAll`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_isis_auth_algorithm_enum_test.go#L64). **positive:** `unit/verify` [`TestRadiusAuthMethodEnum`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_radius_auth_method_enum_test.go#L53). **positive:** `unit/verify` [`TestValidateTree_AddPathDirectionEnum`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L616). **positive:** `unit/verify` [`TestValidateTree_FamilyModeEnum`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L550). **negative:** `unit/verify` [`TestISISAuthAlgorithmEnumAcceptsAll`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_isis_auth_algorithm_enum_test.go#L81). **negative:** `unit/verify` [`TestRadiusAuthMethodEnum`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_radius_auth_method_enum_test.go#L64). **negative:** `unit/verify` [`TestValidateTree_AddPathDirectionEnum`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L617). **negative:** `unit/verify` [`TestValidateTree_FamilyModeEnum`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L551) |
| `RFC7950-9.12-1` | The union built-in type represents a value that corresponds to one of its member types. (§9.12) | MUST | 9.12 | **positive:** `unit/verify` [`TestRFC7950UnionAcceptsEveryMemberType`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_union_test.go#L32). **positive:** `unit/verify` [`TestValidateTree_ValidConfig`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L44). **negative:** `unit/verify` [`TestValidateTree_UnionViolation`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L364) |
| `RFC7950-7.6.5-1` | If "mandatory" is "true", the behavior of the constraint depends on the type of the leaf's closest ancestor node in the schema tree that is not a non-presence container (see Section 7.5.1): o If no such ancestor exists in the schema tree, the leaf MUST exist. (§7.6.5) | MUST | 7.6.5 | **positive:** `unit/verify` [`TestRFC7950MandatoryRefusesBGPConfig`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_mandatory_bgp_test.go#L32). **positive:** `unit/verify` [`TestRFC7950MandatoryWithNoQualifyingAncestor`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_mandatory_test.go#L70). **positive:** `unit/verify` [`TestValidator_MandatoryField`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L940). **negative:** `unit/verify` [`TestRFC7950MandatoryRefusesBGPConfig`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_mandatory_bgp_test.go#L31). **negative:** `unit/verify` [`TestRFC7950MandatoryWithNoQualifyingAncestor`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_mandatory_test.go#L69). **negative:** `unit/verify` [`TestValidateTree_MandatoryMissing`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L336). **negative:** `unit/verify` [`TestValidator_MandatoryField`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L941). **{partial}:** tested "the leaf MUST exist"; gap "If no such ancestor exists in the schema tree"; internal/component/config/validate_sections.go::ValidateCustomSections is the boundary: Tested covers a mandatory leaf whose ancestors are all non-presence containers, required whenever its top-level section is present in the config (bgp/router-id, bgp/session/asn/local, once the bgp section holds a peer or a group); Gap is the same leaf when the whole top-level section is absent, which Ze does not require, because its top-level sections are non-presence containers that stand for an enabled feature and requiring their leaves would refuse every config that omits bgp; owner-approved deviation, OWNER RULING 6 of 2026-10-12 (Thomas, "Like FRR/libyang (Recommended)"): mandatory leaves are checked only in sections present in the config, as libyang's LYD_VALIDATE_PRESENT ("Validate only modules whose data actually exist") does when FRR sets it in nb_candidate_validate_yang (lib/northbound.c) and yang_parse_data (lib/yang.c); Gap also holds bgp/router-id and bgp/session/asn/local absent at the bgp level while every BGP session carries the value itself or from its group, which bgpMandatoryFailures counts as present through EverySessionCarries: a second owner-approved deviation, ruling of 2026-10-12 (Thomas, "yes enforce", spec AC-2); that ruling binds only once a session exists: a bgp section with no peer and no group is accepted and does nothing, so EverySessionCarries counts both leaves as present there (Thomas, 2026-10-16, spec AC-2 RULING 7); a deviation is never counted conformant; plan/release/fixes/spec-config-yang-when-unique-choice.md. **Partial test coverage:** Tests and fault test records cover only the part marked Tested; they do not verify the whole requirement. partial (the tests enforce only the declared tested scope; the whole requirement remains unmet), fresh. Re-judged 2026-12-30 (independent auditor, authored none of the change). Re-read RFC 7950 Section 7.6.5, all seven tagged covers, and all cited producers at HEAD. Tested "the leaf MUST exist". Gap "If no such ancestor exists in the schema tree". Producer internal/component/config/validate_sections.go::ValidateCustomSections. Since the prior audit, validateCustomSectionsSchema added network to validatedSections and skips ErrTypeMissing under isInstanceBGPMandatoryPath so bgpMandatoryFailures owns named-instance BGP mandatory checks without duplicates, and bgpMandatoryFailures now iterates BGPBlocks(tree) across top-level bgp and named network instances (requiring an explicit router-id on each named instance bgp block while keeping top-level bgp identical via ValidateTreeAllModules and EverySessionCarries). ValidateCustomSections and EverySessionCarries are unchanged. Tested scope holds: all four audit questions pass within Tested across TestRFC7950MandatoryWithNoQualifyingAncestor, TestRFC7950MandatoryRefusesBGPConfig, TestValidator_MandatoryField, and TestValidateTree_MandatoryMissing, asserting exact missing paths and set-command fixes in both polarities with verified mutant discrimination records. Gap stands: an absent top-level section is skipped (sectionData returns written=false and BGPBlocks yields no top-level block), and EverySessionCarries still excuses top-level bgp/router-id and bgp/session/asn/local when every session carries them or when bgp holds no peer and no group. Partial stands and earns zero whole-requirement credit. |
| `RFC7950-7.6.5-2` | Otherwise, if this ancestor is a case node, the leaf MUST exist if any node from the case exists in the data tree. (§7.6.5) | MUST | 7.6.5 | **positive:** `unit/verify` [`TestRFC7950MandatoryNotRequiredForAbsentCase`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_mandatory_case_test.go#L111). **negative:** `unit/verify` [`TestRFC7950MandatoryRequiredWhenCaseExists`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_mandatory_case_test.go#L69). **negative:** `functional/verify` [`iface-tunnel-invalid-gre-no-remote.ci`](https://github.com/ze-software/ze/blob/main/test/parse/iface-tunnel-invalid-gre-no-remote.ci#L16) |
| `RFC7950-7.6.5-3` | Otherwise, the leaf MUST exist if the ancestor node exists in the data tree. (§7.6.5) | MUST | 7.6.5 | **positive:** `unit/verify` [`TestRFC7950MandatoryOutsideValidatedSections`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_mandatory_sections_test.go#L34). **positive:** `unit/verify` [`TestRFC7950MandatoryRequiredWhenAncestorExists`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_mandatory_test.go#L105). **negative:** `unit/verify` [`TestRFC7950MandatoryOutsideValidatedSections`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_mandatory_sections_test.go#L33). **negative:** `unit/verify` [`TestRFC7950MandatoryRequiredWhenAncestorExists`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_mandatory_test.go#L104) |
| `RFC7950-7.5.3-1` | All such constraints MUST evaluate to "true" for the data to be valid. (§7.5.3) | MUST | 7.5.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze evaluates no must statement: goyang parses it and evaluates no XPath, and ze checks cross-field constraints with Go ze:validate functions (internal/component/config/yang/validator_registry.go) instead; ze's own modules carry none, but a plugin may register a YANG module of its own (SetSchema in pkg/plugin) and nothing refuses or enforces a must statement in it; full YANG coverage runs after the first release |
| `RFC7950-9.2.4-1` | If a range restriction is applied to a type that is already range-restricted, the new restriction MUST be equally limiting or more limiting, i.e., raising the lower bounds, reducing the upper bounds, removing explicit values or ranges, or splitting ranges into multiple ranges with intermediate gaps. (§9.2.4) | MUST | 9.2.4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** goyang resolves derived types while it processes a module (internal/component/config/yang/loader.go) and ze adds no check that a derived range is equally or more limiting, so a module that widens a range loads, and a plugin may register a YANG module of its own (SetSchema in pkg/plugin); no test is tagged to this row |
| `RFC7950-9.4.5-1` | If the type has multiple "pattern" statements, the expressions are ANDed together, i.e., all such expressions have to match. (§9.4.5) | MUST | 9.4.5 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the validator checks every pattern of a type in turn (the pattern loop in internal/component/config/yang/validator.go), but no ze module carries a type with two patterns and no test tagged to this row proves that a value must match all of them |
| `RFC7950-x-1` | The "yang-version" statement specifies which version of the YANG language was used in developing the module. The statement's argument is a string. It MUST contain the value "1.1" for YANG modules defined based on this specification. (§7.1.2) | MUST | 7.1.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze's YANG modules declare no yang-version statement, so goyang reads them as YANG 1.0, and nothing refuses a module that uses a YANG 1.1 construct without declaring “1.1”; ze offers no yang-version declaration, owned with the other unsupported statements, each disclosed by its own annotation, which the derived ledger lists under Unmet, and full YANG coverage runs after the first release |
| `RFC7950-x-2` | An "enumeration" type may have new enums added, provided the old enums's values do not change. (§11) | MUST | 11 | **positive:** no positive test. **negative:** no negative test. **{gap}:** no repository check compares a module's enumerations across revisions, so nothing stops a revision changing an existing enum's value; ze pins the values that matter with explicit value statements (role.yang, ze-types.yang) by convention only; the authoring checks are plan/post-release/engineering/spec-config-yang-authoring-checks.md |
| `RFC7950-5.1-1` | Within a server, all module names MUST be unique. A module uses the "include" statement to list all its submodules. A module, or submodule belonging to that module, can reference definitions in the module and all submodules included by the module. A module or submodule uses the "import" statement to reference external modules. Statements in the module or submodule can reference definitions in the external module using the prefix specified in the "import" statement. For backward compatibility with YANG version 1, a submodule MAY use the "include" statement to reference other submodules within its module, but this is not necessary in YANG version 1.1. A submodule can reference any definition in the module it belongs to and in all submodules included by the module. A submodule MUST NOT include different revisions of other submodules than the revisions that its module includes. A module or submodule MUST NOT include submodules from other modules, and a submodule MUST NOT import its own module. The "import" and "include" statements are used to make definitions available from other modules: o For a module or submodule to reference definitions in an external module, the external module MUST be imported. o A module MUST include all its submodules. o A module, or submodule belonging to that module, MAY reference definitions in the module and all submodules included by the module. There MUST NOT be any circular chains of imports. For example, if module "a" imports module "b", "b" cannot import "a". When a definition in an external module is referenced, a locally defined prefix MUST be used, followed by a colon (":") and then the external identifier. (§5.1) | MUST | 5.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| `RFC7950-5.3-1` | Namespace URIs MUST be chosen so they cannot collide with standard or other enterprise namespaces -- for example, by using the enterprise or organization name in the namespace. (Section 5.3) | MUST | 5.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** no repository check reads the namespace or the revision history of the embedded modules; plan/post-release/engineering/spec-config-yang-authoring-checks.md |
| `RFC7950-5.5-1` | Scoped definitions MUST NOT shadow definitions at a higher scope. (§5.5) | MUST | 5.5 | **positive:** no positive test. **negative:** no negative test. **{gap}:** goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| `RFC7950-5.6.5-1` | A server MUST NOT implement more than one revision of a module. If a server implements a module A that imports a module B, and A uses any node from B in an "augment" or "path" statement that the server supports, then the server MUST implement a revision of module B that has these nodes defined. (§5.6.5) | MUST | 5.6.5 | **positive:** no positive test. **negative:** no negative test. **{gap}:** goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| `RFC7950-6.1.3-1` | The backslash MUST NOT be followed by any other character. (§6.1.3) | MUST | 6.1.3 | **positive:** `unit/verify` [`TestRFC7950ModuleLoadAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L117). **negative:** `unit/verify` [`TestRFC7950ModuleLoadRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L67) |
| `RFC7950-6.2-1` | Implementations MUST support identifiers up to 64 characters in length and MAY support longer identifiers. (§6.2) | MUST | 6.2 | **positive:** `unit/verify` [`TestRFC7950ModuleLoadAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L119). **negative:** no negative test. **{single-polarity}:** the RFC binds an implementation to accept an identifier of up to 64 characters and MAY accept longer, so no identifier length exists that Ze must refuse |
| `RFC7950-6.2.1-1` | All identifiers defined in a namespace MUST be unique. o All module and submodule names share the same global module identifier namespace. o All extension names defined in a module and its submodules share the same extension identifier namespace. o All feature names defined in a module and its submodules share the same feature identifier namespace. o All identity names defined in a module and its submodules share the same identity identifier namespace. o All derived type names defined within a parent node or at the top level of the module or its submodules share the same type identifier namespace. This namespace is scoped to all descendant nodes of the parent node or module. This means that any descendant node may use that typedef, and it MUST NOT define a typedef with the same name. o All grouping names defined within a parent node or at the top level of the module or its submodules share the same grouping identifier namespace. This namespace is scoped to all descendant nodes of the parent node or module. This means that any descendant node may use that grouping, and it MUST NOT define a grouping with the same name. (§6.2.1) | MUST | 6.2.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| `RFC7950-6.3.1-1` | When an imported extension is used, the extension's keyword MUST be qualified using the prefix with which the extension's module was imported. If an extension is used in the module where it is defined, the extension's keyword MUST be qualified with the prefix of this module. The processing of extensions depends on whether support for those extensions is claimed for a given YANG parser or the tool set in which it is embedded. An unsupported extension appearing in a YANG module as an unknown-statement (see Section 14) MAY be ignored in its entirety. Any supported extension MUST be processed in accordance with the specification governing that extension. (§6.3.1) | MUST | 6.3.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| `RFC7950-6.4-1` | An implementation is not required to implement an XPath interpreter but MUST ensure that the requirements encoded in the data model are enforced. (Section 6.4) | MUST | 6.4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** walkTree evaluates no when, unique or choice; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| `RFC7950-6.4-2` | The XPath expressions MUST be syntactically correct, and all prefixes used MUST be present in the XPath context (see Section 6.4.1). (§6.4) | MUST | 6.4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** walkTree evaluates no when, unique or choice; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| `RFC7950-6.5-1` | References to identifiers defined in external modules MUST be qualified with appropriate prefixes, and references to identifiers defined in the current module and its submodules MAY use a prefix. (§6.5) | MUST | 6.5 | **positive:** `unit/verify` [`TestRFC7950ModuleLoadAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L124). **negative:** `unit/verify` [`TestRFC7950ModuleLoadRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L70) |
| `RFC7950-7.1.4-1` | If there is a conflict, i.e., two different modules that both have defined the same prefix are imported, at least one of them MUST be imported with a different prefix. All prefixes, including the prefix for the module itself, MUST be unique within the module or submodule. (§7.1.4) | MUST | 7.1.4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| `RFC7950-7.3-1` | The "typedef" statement's argument is an identifier that is the name of the type to be defined and MUST be followed by a block of substatements that holds detailed typedef information. The name of the type MUST NOT be one of the YANG built-in types. If the typedef is defined at the top level of a YANG module or submodule, the name of the type to be defined MUST be unique within the module. (§7.3) | MUST | 7.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| `RFC7950-7.3.4-1` | The value of the "default" statement MUST be valid according to the type specified in the "type" statement. If the base type has a default value and the new derived type does not specify a new default value, the base type's default value is also the default value of the new derived type. If the type's default value is not valid according to the new restrictions specified in a derived type or leaf definition, the derived type or leaf definition MUST specify a new default value compatible with the restrictions. (§7.3.4) | MUST | 7.3.4 | **positive:** `unit/verify` [`TestRFC7950DefaultValidForType`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_test.go#L33). **positive:** `unit/verify` [`TestRFC7950DerivedTypeInheritsOrReplacesTheDefault`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_clauses_test.go#L41). **negative:** `unit/verify` [`TestRFC7950DefaultInvalidForType`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_test.go#L48). **negative:** `unit/verify` [`TestRFC7950DerivedTypeMustReplaceAnInvalidatedDefault`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_clauses_test.go#L60) |
| `RFC7950-7.6.1-1` | The usage of the default value depends on the leaf's closest ancestor node in the schema tree that is not a non-presence container (see Section 7.5.1): o If no such ancestor exists in the schema tree, the default value MUST be used. (§7.6.1) | MUST | 7.6.1 | **positive:** `unit/verify` [`TestApplyDefaults_NonPresenceContainer`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_schema_defaults_test.go#L38). **positive:** `unit/verify` [`TestRFC7950LeafDefaultUsedWhenAbsent`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_leaf_default_test.go#L14). **negative:** `unit/verify` [`TestRFC7950LeafDefaultNotUsedWhenSet`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_leaf_default_test.go#L42) |
| `RFC7950-7.6.1-2` | Otherwise, if this ancestor is a case node, the default value MUST be used if any node from the case exists in the data tree or the case node is the choice's default case, and if no nodes from any other case exist in the data tree. (§7.6.1) | MUST | 7.6.1 | **positive:** `unit/verify` [`TestRFC7950CaseDefaultsFollowTheCaseInEffect`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_case_defaults_test.go#L69). **negative:** `unit/verify` [`TestRFC7950CaseDefaultsIgnoredOutsideTheCaseInEffect`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_case_defaults_test.go#L111) |
| `RFC7950-7.6.1-3` | Otherwise, the default value MUST be used if the ancestor node exists in the data tree. (§7.6.1) | MUST | 7.6.1 | **positive:** `unit/verify` [`TestRFC7950LeafDefaultFollowsItsAncestor`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_leaf_default_test.go#L69). **negative:** `unit/verify` [`TestRFC7950LeafDefaultFollowsItsAncestor`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_leaf_default_test.go#L70) |
| `RFC7950-7.6.1-4` | In these cases, the default value is said to be in use. Note that if the leaf or any of its ancestors has a "when" condition or "if-feature" expression that evaluates to "false", then the default value is not in use. When the default value is in use, the server MUST operationally behave as if the leaf was present in the data tree with the default value as its value. (§7.6.1) | MUST | 7.6.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** no when is evaluated and Ze has no if-feature, so a default whose "when" is false stays in use; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| `RFC7950-7.6.3-1` | The "type" statement, which MUST be present, takes as an argument the name of an existing built-in or derived type. (Section 7.6.3) | MUST | 7.6.3 | **positive:** `unit/verify` [`TestRFC7950LeafTypeMustNameAnExistingType`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_clauses_test.go#L40). **positive:** `unit/verify` [`TestRFC7950ModuleLoadAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L131). **negative:** `unit/verify` [`TestRFC7950LeafTypeMustNameAnExistingType`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_clauses_test.go#L39). **negative:** `unit/verify` [`TestRFC7950ModuleLoadRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L76) |
| `RFC7950-7.6.4-2` | The value of the "default" statement MUST be valid according to the type specified in the leaf's "type" statement. The "default" statement MUST NOT be present on nodes where "mandatory" is "true". The definition of the default value MUST NOT be marked with an "if-feature" statement. (§7.6.4) | MUST | 7.6.4 | **positive:** `unit/verify` [`TestRFC7950DefaultNotAnIfFeatureEnum`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_clauses_test.go#L76). **positive:** `unit/verify` [`TestRFC7950DefaultNotAnIfFeatureMemberBitOrTypedef`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_clauses_test.go#L94). **positive:** `unit/verify` [`TestRFC7950DefaultValidForType`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_test.go#L34). **negative:** `unit/verify` [`TestRFC7950DefaultInvalidForType`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_test.go#L49). **negative:** `unit/verify` [`TestRFC7950DefaultNotAnIfFeatureEnum`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_clauses_test.go#L75). **negative:** `unit/verify` [`TestRFC7950DefaultNotAnIfFeatureMemberBitOrTypedef`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_clauses_test.go#L93) |
| `RFC7950-7.7-1` | In configuration data, the values in a leaf-list MUST be unique. The definitions of the default values MUST NOT be marked with an "if-feature" statement. Conceptually, the values in the data tree MUST be in the canonical form (see Section 9.1). (§7.7) | MUST | 7.7 | **positive:** no positive test. **negative:** no negative test. **{gap}:** yangToList tolerates a keyless config list and leaf-lists are neither deduplicated nor defaulted; plan/release/fixes/spec-config-yang-list-key-leaf-list.md |
| `RFC7950-7.7.2-1` | The usage of the default values depends on the leaf-list's closest ancestor node in the schema tree that is not a non-presence container (see Section 7.5.1): o If no such ancestor exists in the schema tree, the default values MUST be used. o Otherwise, if this ancestor is a case node, the default values MUST be used if any node from the case exists in the data tree or the case node is the choice's default case, and if no nodes from any other case exist in the data tree. o Otherwise, the default values MUST be used if the ancestor node exists in the data tree. In these cases, the default values are said to be in use. Note that if the leaf-list or any of its ancestors has a "when" condition or "if-feature" expression that evaluates to "false", then the default values are not in use. When the default values are in use, the server MUST operationally behave as if the leaf-list was present in the data tree with the default values as its values. (§7.7.2) | MUST | 7.7.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the schema build checks a leaf-list's default statements against its type but stores none on the leaf-list node, so no default value is ever in use; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| `RFC7950-7.7.4-1` | The value of the "default" statement MUST be valid according to the type specified in the leaf-list's "type" statement. The "default" statement MUST NOT be present on nodes where "min-elements" has a value greater than or equal to one. (§7.7.4) | MUST | 7.7.4 | **positive:** `unit/verify` [`TestRFC7950DefaultValidForType`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_test.go#L35). **negative:** `unit/verify` [`TestRFC7950DefaultInvalidForType`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_test.go#L50) |
| `RFC7950-7.7.5-1` | A valid leaf-list or list MUST have at least min-elements entries. (Section 7.7.5) | MUST | 7.7.5 | **positive:** `unit/verify` [`TestRFC7950MinElementsMet`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_test.go#L48). **negative:** `unit/verify` [`TestRFC7950MinElementsViolated`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_test.go#L67) |
| `RFC7950-7.8.2-1` | The "key" statement, which MUST be present if the list represents configuration and MAY be present otherwise, takes as an argument a string that specifies a space-separated list of one or more leaf identifiers of this list. A leaf identifier MUST NOT appear more than once in the key. Each such leaf identifier MUST refer to a child leaf of the list. The leafs can be defined directly in substatements to the list or in groupings used in the list. The combined values of all the leafs specified in the key are used to uniquely identify a list entry. All key leafs MUST be given values when a list entry is created. Thus, any default values in the key leafs or their types are ignored. Any "mandatory" statements in the key leafs are ignored. A leaf that is part of the key can be of any built-in or derived type. All key leafs in a list MUST have the same value for their "config" as the list itself. (§7.8.2) | MUST | 7.8.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** yangToList builds a configuration list that declares no key, and list update in ze-bgp-conf.yang is one; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| `RFC7950-7.8.3-1` | The "unique" statement is used to put constraints on valid list entries. It takes as an argument a string that contains a space- separated list of schema node identifiers, which MUST be given in the descendant form (see the rule "descendant-schema-nodeid" in Section 14). Each such schema node identifier MUST refer to a leaf. If one of the referenced leafs represents configuration data, then all of the referenced leafs MUST represent configuration data. The "unique" constraint specifies that the combined values of all the leaf instances specified in the argument string, including leafs with default values, MUST be unique within all list entry instances in which all referenced leafs exist or have default values. (§7.8.3) | MUST | 7.8.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** walkTree evaluates no when, unique or choice; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| `RFC7950-7.9.2-1` | The identifiers of all these child nodes MUST be unique within all cases in a choice. (§7.9.2) | MUST | 7.9.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| `RFC7950-7.9.3-1` | The "default" statement MUST NOT be present on choices where "mandatory" is "true". The default case is only important when considering the "default" statements of nodes under the cases (i.e., default values of leafs and leaf-lists, and default cases of nested choices). The default values and nested default cases under the default case are used if none of the nodes under any of the cases are present. There MUST NOT be any mandatory nodes (Section 3) directly under the default case. (§7.9.3) | MUST | 7.9.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| `RFC7950-7.9.4-1` | If "mandatory" is "true", at least one node from exactly one of the choice's case branches MUST exist. (Section 7.9.4) | MUST | 7.9.4 | **positive:** `unit/verify` [`TestMandatoryChoiceSatisfiedByACaseNode`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_mandatory_test.go#L151). **negative:** `unit/verify` [`TestMandatoryChoiceSatisfiedByACaseNode`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_mandatory_test.go#L150). **{partial}:** tested "at least one node from"; gap "exactly one of the choice's case branches"; internal/component/config/yang/validator_mandatory.go::mandatoryPresent is the boundary: Tested covers a mandatory choice reported missing when no data node of any of its cases exists, and satisfied by a node of one case, nested choices included; Gap is data holding nodes from two cases of one choice, which mandatoryPresent accepts at the first case node it finds, and no other check compares the cases; plan/release/fixes/spec-config-yang-when-unique-choice.md. **Partial test coverage:** Tests and fault test records cover only the part marked Tested; they do not verify the whole requirement. partial (the tests enforce only the declared tested scope; the whole requirement remains unmet), fresh. Rejudged against RFC 7950 Section 7.9.4. Tested "at least one node from". Gap "exactly one of the choice's case branches". Producer internal/component/config/yang/validator_mandatory.go::mandatoryPresent. TestMandatoryChoiceSatisfiedByACaseNode identifies the absent choice at wrap/kind and independently supplies a concrete nested-case leaf as a positive control. Its additional empty non-presence container case is less discriminating than the concrete leaf. The C3 reverts reach mandatoryPresent. The compiled check still asks whether any branch has data, and its following per-case mandatory walk does not refuse multiple populated branches. The declared exclusivity gap remains open and the row earns no whole-requirement credit. |
| `RFC7950-7.12-1` | A grouping MUST NOT reference itself, neither directly nor indirectly through a chain of other groupings. If the grouping is defined at the top level of a YANG module or submodule, the grouping's identifier MUST be unique within the module. (§7.12) | MUST | 7.12 | **positive:** no positive test. **negative:** no negative test. **{gap}:** goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| `RFC7950-7.14.2-1` | If a leaf in the input tree has a "mandatory" statement with the value "true", the leaf MUST be present in an RPC invocation. If a leaf in the input tree has a default value, the server MUST use this value in the same cases as those described in Section 7.6.1. In these cases, the server MUST operationally behave as if the leaf was present in the RPC invocation with the default value as its value. If a leaf-list in the input tree has one or more default values, the server MUST use these values in the same cases as those described in Section 7.7.2. In these cases, the server MUST operationally behave as if the leaf-list was present in the RPC invocation with the default values as its values. Since the input tree is not part of any datastore, all "config" statements for nodes in the input tree are ignored. If any node has a "when" statement that would evaluate to "false", then this node MUST NOT be present in the input tree. (§7.14.2) | MUST | 7.14.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** no invocation or reply path reads mandatory or default on rpc input and output; plan/release/fixes/spec-config-yang-rpc-mandatory-defaults.md |
| `RFC7950-7.14.3-1` | If a leaf in the output tree has a "mandatory" statement with the value "true", the leaf MUST be present in an RPC reply. If a leaf in the output tree has a default value, the client MUST use this value in the same cases as those described in Section 7.6.1. In these cases, the client MUST operationally behave as if the leaf was present in the RPC reply with the default value as its value. If a leaf-list in the output tree has one or more default values, the client MUST use these values in the same cases as those described in Section 7.7.2. In these cases, the client MUST operationally behave as if the leaf-list was present in the RPC reply with the default values as its values. Since the output tree is not part of any datastore, all "config" statements for nodes in the output tree are ignored. If any node has a "when" statement that would evaluate to "false", then this node MUST NOT be present in the output tree. (§7.14.3) | MUST | 7.14.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** no invocation or reply path reads mandatory or default on rpc input and output; plan/release/fixes/spec-config-yang-rpc-mandatory-defaults.md |
| `RFC7950-7.15-1` | An action MUST NOT be defined within an rpc, another action, or a notification, i.e., an action node MUST NOT have an rpc, action, or a notification node as one of its ancestors in the schema tree. For example, this means that it is an error if a grouping that contains an action somewhere in its node hierarchy is used in a notification definition. An action MUST NOT have any ancestor node that is a list node without a "key" statement. (§7.15) | MUST | 7.15 | **positive:** no positive test. **negative:** no negative test. **{gap}:** goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| `RFC7950-7.16-1` | A notification MUST NOT be defined within an rpc, action, or another notification, i.e., a notification node MUST NOT have an rpc, action, or a notification node as one of its ancestors in the schema tree. For example, this means that it is an error if a grouping that contains a notification somewhere in its node hierarchy is used in an rpc definition. A notification MUST NOT have any ancestor node that is a list node without a "key" statement. Since a notification cannot be defined in a "case" statement, it is an error if a grouping that contains a notification at the top of its node hierarchy is used in a case definition. If a leaf in the notification tree has a "mandatory" statement with the value "true", the leaf MUST be present in a notification instance. If a leaf in the notification tree has a default value, the client MUST use this value in the same cases as those described in Section 7.6.1. In these cases, the client MUST operationally behave as if the leaf was present in the notification instance with the default value as its value. If a leaf-list in the notification tree has one or more default values, the client MUST use these values in the same cases as those described in Section 7.7.2. In these cases, the client MUST operationally behave as if the leaf-list was present in the notification instance with the default values as its values. (§7.16) | MUST | 7.16 | **positive:** no positive test. **negative:** no negative test. **{gap}:** goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| `RFC7950-7.17-1` | The target node MUST be either a container, list, choice, case, input, output, or notification node. It is augmented with the nodes defined in the substatements that follow the "augment" statement. The argument string is a schema node identifier (see Section 6.5). If the "augment" statement is on the top level in a module or submodule, the absolute form (defined by the rule "absolute-schema-nodeid" in Section 14) of a schema node identifier MUST be used. If the "augment" statement is a substatement to the "uses" statement, the descendant form (defined by the rule "descendant-schema-nodeid" in Section 14) MUST be used. If the target node is a container, list, case, input, output, or notification node, the "container", "leaf", "list", "leaf-list", "uses", and "choice" statements can be used within the "augment" statement. If the target node is a container or list node, the "action" and "notification" statements can be used within the "augment" statement. If the target node is a choice node, the "case" statement or a shorthand "case" statement (see Section 7.9.2) can be used within the "augment" statement. The "augment" statement MUST NOT add multiple nodes with the same name from the same module to the target node. If the augmentation adds mandatory nodes (see Section 3) that represent configuration to a target node in another module, the augmentation MUST be made conditional with a "when" statement. (§7.17) | MUST | 7.17 | **positive:** no positive test. **negative:** no negative test. **{gap}:** goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| `RFC7950-7.18.2-1` | If a prefix is present on the base name, it refers to an identity defined in the module that was imported with that prefix, or the local module if the prefix matches the local module's prefix. Otherwise, an identity with the matching name MUST be defined in the current module or an included submodule. An identity MUST NOT reference itself, neither directly nor indirectly through a chain of other identities. (§7.18.2) | MUST | 7.18.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| `RFC7950-7.19-1` | Syntactically, the substatements MUST be YANG statements, including extensions defined using "extension" statements. YANG statements in extensions MUST follow the syntactical rules in Section 14. (§7.19) | MUST | 7.19 | **positive:** `unit/verify` [`TestRFC7950ExtensionSubstatementCardinality`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_extension_grammar_test.go#L44). **positive:** `unit/verify` [`TestRFC7950ExtensionSubstatementContextForms`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_extension_grammar_test.go#L88). **positive:** `unit/verify` [`TestRFC7950ExtensionSubstatementRequiredStatementsAndBlocks`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_extension_grammar_test.go#L63). **positive:** `unit/verify` [`TestRFC7950ExtensionSubstatementURIAndPathArguments`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_extension_grammar_test.go#L22). **positive:** `unit/verify` [`TestRFC7950ExtensionUsageSubstatementsAreYANGStatements`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L36). **positive:** `unit/verify` [`TestRFC7950ModuleLoadAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L139). **negative:** `unit/verify` [`TestRFC7950ExtensionSubstatementCardinality`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_extension_grammar_test.go#L43). **negative:** `unit/verify` [`TestRFC7950ExtensionSubstatementContextForms`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_extension_grammar_test.go#L87). **negative:** `unit/verify` [`TestRFC7950ExtensionSubstatementRequiredStatementsAndBlocks`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_extension_grammar_test.go#L62). **negative:** `unit/verify` [`TestRFC7950ExtensionSubstatementURIAndPathArguments`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_extension_grammar_test.go#L21). **negative:** `unit/verify` [`TestRFC7950ExtensionUsageSubstatementsAreYANGStatements`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L35). **negative:** `unit/verify` [`TestRFC7950ModuleLoadRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L83) |
| `RFC7950-7.20.1-1` | A feature MUST NOT reference itself, neither directly nor indirectly through a chain of other features. In order for a server to support a feature that is dependent on any other features (i.e., the feature has one or more "if-feature" substatements), the server MUST also support all the dependent features. (§7.20.1) | MUST | 7.20.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** Ze evaluates no if-feature and declares no feature; plan/spec-config-yang-if-feature.md |
| `RFC7950-7.20.2-1` | If a prefix is present on a feature name in the boolean expression, the prefixed name refers to a feature defined in the module that was imported with that prefix, or the local module if the prefix matches the local module's prefix. Otherwise, a feature with the matching name MUST be defined in the current module or an included submodule. A leaf that is a list key MUST NOT have any "if-feature" statements. (§7.20.2) | MUST | 7.20.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** Ze evaluates no if-feature and declares no feature; plan/spec-config-yang-if-feature.md |
| `RFC7950-7.20.3-1` | This means that deviations MUST never be part of a published standard, since they are the mechanism for learning how implementations vary from the standards. Server deviations are strongly discouraged and MUST only be used as a last resort. Telling the application how a server fails to follow a standard is no substitute for implementing the standard correctly. A server that deviates from a module is not fully compliant with the module. However, in some cases, a particular device may not have the hardware or software ability to support parts of a standard module. When this occurs, the server makes a choice to either treat attempts to configure unsupported parts of the module as an error that is reported back to the unsuspecting application or ignore those incoming requests. Neither choice is acceptable. Instead, YANG allows servers to document portions of a base module that are not supported, or that are supported but with different syntax, by using the "deviation" statement. After applying all deviations announced by a server, in any order, the resulting data model MUST still be valid. (§7.20.3) | MUST | 7.20.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** Loader.Resolve calls goyang Modules.Process and Entry.ApplyDeviate, so deviations are applied; complete schema validity after every supported deviation ordering is not established; plan/post-release/features/spec-config-yang-deviation.md |
| `RFC7950-7.20.3.2-1` | The argument "add" adds properties to the target node. The properties to add are identified by substatements to the "deviate" statement. If a property can only appear once, the property MUST NOT exist in the target node. The argument "replace" replaces properties of the target node. The properties to replace are identified by substatements to the "deviate" statement. The properties to replace MUST exist in the target node. The argument "delete" deletes properties from the target node. The properties to delete are identified by substatements to the "delete" statement. The substatement's keyword MUST match a corresponding keyword in the target node, and the argument's string MUST be equal to the corresponding keyword's argument string in the target node. (§7.20.3.2) | MUST | 7.20.3.2 | **positive:** `unit/verify` [`TestLoaderDeviateAddMissingSingletonProperty`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_uses_deviation_test.go#L211). **negative:** `unit/verify` [`TestLoaderDeviateAddExistingSingletonProperty`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_uses_deviation_test.go#L192). **{partial}:** tested "If a property can only appear once, the property MUST NOT exist in the target node."; gap "The properties to replace MUST exist in the target node."; vendor/github.com/openconfig/goyang/pkg/yang/entry.go::Entry.ApplyDeviate is the boundary reached by Loader.Resolve: the tagged tests exercise add of built-in singleton config, mandatory, units, leaf default and list bounds, with explicit false, empty, zero and unbounded values. The remaining replace-presence and delete keyword/value matching clauses, and extension-defined deviations, are not claimed; plan/post-release/features/spec-config-yang-deviation.md. **Partial test coverage:** Tests and fault test records cover only the part marked Tested; they do not verify the whole requirement. partial (the tests enforce only the declared tested scope; the whole requirement remains unmet), fresh. Tested: "If a property can only appear once, the property MUST NOT exist in the target node." Gap: "The properties to replace MUST exist in the target node." Producer: vendor/github.com/openconfig/goyang/pkg/yang/entry.go::Entry.ApplyDeviate. The tagged negative test requires Loader.Resolve to refuse an explicitly present built-in config, mandatory, units, leaf default, min-elements or max-elements property, including explicit false, empty, zero and unbounded values. The tagged positive test requires acceptance of the corresponding absent property and its exact specified effective value. The hand-written negative break bypasses only checkDeviationAdd while retaining assignments; its config, mandatory, units and bound cases must fail on erroneous acceptance, while the separate existing-default guard may still refuse defaults. The hand-written positive break omits deviation application and must fail on the exact missing effective values. Neither break adds a parsing error or a test-only failure. This is bounded singleton-add evidence, not whole-row enforcement: replace-presence, delete keyword/value matching, extension-defined deviations and complete deviation-order validity remain unmet or unproven. |
| `RFC7950-7.21.2-1` | If a definition is "current", it MUST NOT reference a "deprecated" or "obsolete" definition within the same module. If a definition is "deprecated", it MUST NOT reference an "obsolete" definition within the same module. (§7.21.2) | MUST | 7.21.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| `RFC7950-7.21.5-1` | A leaf that is a list key MUST NOT have a "when" statement. If a key leaf is defined in a grouping that is used in a list, the "uses" statement MUST NOT have a "when" statement. (§7.21.5) | MUST | 7.21.5 | **positive:** no positive test. **negative:** no negative test. **{gap}:** walkTree evaluates no when, unique or choice; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| `RFC7950-8.1-1` | These constraints are enforced in different ways, depending on what type of data the statement defines. o If the constraint is defined on configuration data, it MUST be true in a valid configuration data tree. o If the constraint is defined on state data, it MUST be true in a valid state data tree. o If the constraint is defined on notification content, it MUST be true in any notification data tree. o If the constraint is defined on RPC or action input parameters, it MUST be true in an invocation of the RPC or action operation. o If the constraint is defined on RPC or action output parameters, it MUST be true in the RPC or action reply. (§8.1) | MUST | 8.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** walkTree evaluates no when, unique or choice; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| `RFC7950-8.1-3` | All leaf data values MUST match the type constraints for the leaf, including those defined in the type's "range", "length", and "pattern" properties. (§8.1) | MUST | 8.1 | **positive:** `unit/verify` [`TestValidator_HoldTimeRange`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L897). **positive:** `unit/verify` [`TestValidator_ValidatePattern`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L848). **negative:** `unit/verify` [`TestValidateTree_LengthViolation`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L415). **negative:** `unit/verify` [`TestValidateTree_PatternViolation`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L314). **negative:** `unit/verify` [`TestValidateTree_RangeViolation`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L173). **negative:** `unit/verify` [`TestValidator_HoldTimeRange`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L898). **negative:** `unit/verify` [`TestValidator_ValidatePattern`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L849) |
| `RFC7950-8.1-4` | All key leafs MUST be present for all list entries. o Nodes MUST be present for at most one case branch in all choices. o There MUST be no nodes tagged with "if-feature" present if the "if-feature" expression evaluates to "false" in the server. o There MUST be no nodes tagged with "when" present if the "when" condition evaluates to "false" in the data tree. The following properties are true in a valid data tree: o All "must" constraints MUST evaluate to "true". o All referential integrity constraints defined via the "path" statement MUST be satisfied. o All "unique" constraints on lists MUST be satisfied. o The "mandatory" constraint is enforced for leafs and choices, unless the node or any of its ancestors has a "when" condition or "if-feature" expression that evaluates to "false". (§8.1) | MUST | 8.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** walkTree evaluates no when, unique or choice; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| `RFC7950-8.1-2` | The running configuration datastore MUST always be valid. (Section 8.1) | MUST | 8.1 | **positive:** `unit/verify` [`TestRFC7950ReloadInstallsAValidConfig`](https://github.com/ze-software/ze/blob/main/cmd/ze/hub/rfc7950_reload_validation_test.go#L76). **positive:** `unit/verify` [`TestRFC7950RunningDatastoreAcceptsAValidConfig`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_datastore_test.go#L37). **positive:** `unit/verify` [`TestRFC7950StartRunsAValidConfigWhole`](https://github.com/ze-software/ze/blob/main/internal/component/config/archive/rfc7950_start_path_test.go#L97). **negative:** `unit/verify` [`TestRFC7950ReloadRefusesAConstraintViolation`](https://github.com/ze-software/ze/blob/main/cmd/ze/hub/rfc7950_reload_validation_test.go#L94). **negative:** `unit/verify` [`TestRFC7950RunningDatastoreRefusesAViolationAfterParse`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_datastore_test.go#L81). **negative:** `unit/verify` [`TestRFC7950StartLeavesOutARefusedServiceBlock`](https://github.com/ze-software/ze/blob/main/internal/component/config/archive/rfc7950_start_path_test.go#L122). **negative:** `unit/verify` [`TestRFC7950StartRefusesAValueWithNoService`](https://github.com/ze-software/ze/blob/main/internal/component/config/archive/rfc7950_start_path_test.go#L152). **{partial}:** tested "running configuration datastore"; gap "always"; the split is by case, not by clause. A start leaves out or refuses, and a reload refuses, a value that a ze:validate rule refuses in a section the walk visits. Four cases stay unmet. First, internal/component/config/service_blocks.go::excludeInvalidServiceBlocks keeps a refused closed block in the tree, so a start runs it. Second, the walk drops a cardinality or ze:validate failure under bgp and under each section that validatedSections leaves out (plan/release/fixes/spec-validation-walks-every-schema-section.md). Third, the walk evaluates no when, no unique and no exclusivity of a choice (plan/release/fixes/spec-config-yang-when-unique-choice.md). Fourth, internal/component/config/config_path_override.go::ApplyConfigPathOverrides writes a value of the environment or the command line into the tree after the walk, and checks a scalar leaf against its YANG type alone. **Partial test coverage:** Tests and fault test records cover only the part marked Tested; they do not verify the whole requirement. partial (the tests enforce only the declared tested scope; the whole requirement remains unmet), fresh. Independent rejudgment 2027-01-02 by reading the tree, no test and no break run by the auditor. RFC 7950 Section 8.1: 'The running configuration datastore MUST always be valid.' Tested: "running configuration datastore". Gap: "always", split by case. Producer: internal/component/config/service_blocks.go::excludeInvalidServiceBlocks, which decides what a start does with each refusal. Tested holds on both routes into the running configuration. Start, through ReadConfigForStart, the loader runYANGConfig calls: a valid text runs whole and equals the tree of the parser alone; an archive entry that a ze:validate rule refuses is left out, reported with its cause, and the strict loader accepts the rest; a refused value that no registered block owns ends the start with no configuration. Reload, through diskConfigLoaders and doReload: a valid text reaches the reactor, and a refused one leaves the earlier valid tree there. The records break the decision to leave a block out, the refusal of the start, the strict refusal of a reload and of LoadConfig, and the installed map. Unmet, as the annotation says and as the code shows: a refused closed block stays in the tree that a start runs, which TestRFC7950StartKeepsARefusedClosedBlock reads and rightly does not tag; bgpMandatoryFailures and mandatoryFailures keep a missing node alone, so a cardinality or ze:validate failure under bgp and the unlisted sections is dropped; no walk evaluates when, unique or the exclusivity of a choice. The fourth case of the annotation was read and not run: ApplyConfigPathOverrides writes a ze.<config-path> value of the environment or the command line into the tree after the walk, at a start (cmd/ze/hub/main.go::runYANGConfig) and at a reload (loadConfig). A scalar leaf is checked there against its YANG type alone (validateConfigPathValue), so neither its ze:validate rule nor a reference from or to it is checked again. TestRFC7950RunningDatastoreAcceptsAValidConfig was reported red at HEAD because its test binary lacked an interface backend; that does not carry this verdict, because the start and the reload each have a positive of their own. |
| `RFC7950-8.3-1` | For configuration data, there are three windows when constraints MUST be enforced: o during parsing of RPC payloads o during processing of the <edit-config> operation o during validation (§8.3) | MUST | 8.3 | **positive:** `unit/verify` [`TestRFC7950RunningDatastoreAcceptsAValidConfig`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_datastore_test.go#L38). **positive:** `unit/verify` [`TestRFC7950WebCommitWritesAValidEdit`](https://github.com/ze-software/ze/blob/main/cmd/ze/hub/rfc7950_web_commit_validation_test.go#L58). **negative:** `unit/verify` [`TestRFC7950RunningDatastoreRefusesAViolationAfterParse`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_datastore_test.go#L82). **negative:** `unit/verify` [`TestRFC7950RunningDatastoreRefusesAViolationAtParse`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_datastore_test.go#L57). **negative:** `unit/verify` [`TestRFC7950WebCommitRefusesAConstraintViolation`](https://github.com/ze-software/ze/blob/main/cmd/ze/hub/rfc7950_web_commit_validation_test.go#L86) |
| `RFC7950-8.3.1-2` | If data for more than one case branch of a choice is present, the server MUST reply with a "bad-element" <error-tag> in the <rpc-error>. o If data for a node tagged with "if-feature" is present and the "if-feature" expression evaluates to "false" in the server, the server MUST reply with an "unknown-element" <error-tag> in the <rpc-error>. o If data for a node tagged with "when" is present and the "when" condition evaluates to "false", the server MUST reply with an "unknown-element" <error-tag> in the <rpc-error>. (§8.3.1) | MUST | 8.3.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** walkTree evaluates no when, unique or choice; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| `RFC7950-8.3.2-1` | During this processing, the following errors MUST be detected: o Delete requests for non-existent data. o Create requests for existent data. o Insert requests with "before" or "after" parameters that do not exist. o Modification requests for nodes tagged with "when", and the "when" condition evaluates to "false". In this case, the server MUST reply with an "unknown-element" <error-tag> in the <rpc-error>. (§8.3.2) | MUST | 8.3.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** walkTree evaluates no when, unique or choice; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| `RFC7950-8.3.3-1` | When datastore processing is complete, the final contents MUST obey all validation constraints. (§8.3.3) | MUST | 8.3.3 | **positive:** `unit/verify` [`TestRFC7950RunningDatastoreAcceptsAValidConfig`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_datastore_test.go#L39). **negative:** `unit/verify` [`TestRFC7950RunningDatastoreRefusesAViolationAfterParse`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_datastore_test.go#L83) |
| `RFC7950-8.3.3-2` | If the datastore is "running" or "startup", these constraints MUST be enforced at the end of the <edit-config> or <copy-config> operation. (§8.3.3) | MUST | 8.3.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** LoadConfig (the <copy-config> window), the web editor commit (internal/component/cli/editor_commit.go validateStagedTree, through config/cli.ValidateContent) and the SSH editor commit (internal/component/cli/validator.go sectionErrors) all run ValidateCustomSections, which refuses a type or ze:validate violation in the sections validatedSections lists, a missing mandatory leaf in every top-level section present in the config, and, through the whole-tree reference walk (Validator.ValidateReferences, the SSH editor commit included for the bgp section), a leafref or instance-identifier naming no instance, but none of them evaluates when, unique or choice exclusivity, and Ze's modules declare unique (ze-iface-conf), so the end of the operation does not enforce these constraints; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| `RFC7950-9.1-1` | Implementations MUST support all lexical representations specified in this document. (§9.1) | MUST | 9.1 | **positive:** `unit/verify` [`TestRFC7950BinaryAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_lexical_test.go#L51). **positive:** `unit/verify` [`TestRFC7950BitsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_lexical_test.go#L78). **positive:** `unit/verify` [`TestRFC7950Decimal64Accepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_decimal64_test.go#L42). **positive:** `unit/verify` [`TestRFC7950InstanceIdentifierLeafListPredicate`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_walk_test.go#L438). **positive:** `unit/verify` [`TestRFC7950IntegerModuleDefaultHexAndOctal`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_integer_default_test.go#L39). **positive:** `unit/verify` [`TestRFC7950IntegerSignedLexicalForms`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_integer_test.go#L15). **positive:** `unit/verify` [`TestRFC7950ReferenceTypesLoad`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L77). **positive:** `unit/verify` [`TestRFC7950UnionDefaultLeafrefMember`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_walk_test.go#L157). **negative:** `unit/verify` [`TestRFC7950BinaryRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_lexical_test.go#L65). **negative:** `unit/verify` [`TestRFC7950BitsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_lexical_test.go#L91). **negative:** `unit/verify` [`TestRFC7950Decimal64Refused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_decimal64_test.go#L57). **negative:** `unit/verify` [`TestRFC7950InstanceIdentifierLeafListPredicateAbsent`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_walk_test.go#L450). **negative:** `unit/verify` [`TestRFC7950IntegerModuleDefaultMalformedNotation`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_integer_default_test.go#L88). **negative:** `unit/verify` [`TestRFC7950LeafrefLexical`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L146) |
| `RFC7950-9.2.4-2` | If multiple values or ranges are given, they all MUST be disjoint and MUST be in ascending order. If a range restriction is applied to a type that is already range-restricted, the new restriction MUST be equally limiting or more limiting, i.e., raising the lower bounds, reducing the upper bounds, removing explicit values or ranges, or splitting ranges into multiple ranges with intermediate gaps. Each explicit value and range boundary value given in the range expression MUST match the type being restricted or be one of the special values "min" or "max". (§9.2.4) | MUST | 9.2.4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| `RFC7950-9.3.1-1` | A decimal64 value is lexically represented as an optional sign ("+" or "-"), followed by a sequence of decimal digits, optionally followed by a period ('.') as a decimal indicator and a sequence of decimal digits. (§9.3.1) | MUST | 9.3.1 | **positive:** `unit/verify` [`TestRFC7950Decimal64Accepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_decimal64_test.go#L43). **negative:** `unit/verify` [`TestRFC7950Decimal64Refused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_decimal64_test.go#L58) |
| `RFC7950-9.3.4-1` | The "fraction-digits" statement, which is a substatement to the "type" statement, MUST be present if the type is "decimal64". (Section 9.3.4) | MUST | 9.3.4 | **positive:** `unit/verify` [`TestRFC7950ModuleLoadAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L142). **negative:** `unit/verify` [`TestRFC7950ModuleLoadRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L88) |
| `RFC7950-9.4.4-1` | Length-restricting values MUST NOT be negative. If multiple values or ranges are given, they all MUST be disjoint and MUST be in ascending order. (§9.4.4) | MUST | 9.4.4 | **positive:** `unit/verify` [`TestRFC7950LengthMinMaxAreTheRestrictedTypeBounds`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L59). **positive:** `unit/verify` [`TestRFC7950LengthPartsDisjointAndAscending`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L74). **positive:** `unit/verify` [`TestRFC7950ModuleLoadAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L144). **negative:** `unit/verify` [`TestRFC7950LengthMinMaxAreTheRestrictedTypeBounds`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L58). **negative:** `unit/verify` [`TestRFC7950LengthPartsDisjointAndAscending`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L73). **negative:** `unit/verify` [`TestRFC7950ModuleLoadRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L91) |
| `RFC7950-9.5.1-1` | The lexical representation of a boolean value is a string with a value of "true" or "false". These values MUST be in lowercase. (§9.5.1) | MUST | 9.5.1 | **positive:** `unit/verify` [`TestRFC7950BooleanLowercaseAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_test.go#L93). **negative:** `unit/verify` [`TestRFC7950BooleanNotLowercaseRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_test.go#L104) |
| `RFC7950-9.6.4-1` | The "enum" statement, which is a substatement to the "type" statement, MUST be present if the type is "enumeration". It is repeatedly used to specify each assigned name of an enumeration type. It takes as an argument a string that is the assigned name. The string MUST NOT be zero-length and MUST NOT have any leading or trailing whitespace characters (any Unicode character with the "White_Space" property). The use of Unicode control codes SHOULD be avoided. The statement is optionally followed by a block of substatements that holds detailed enum information. All assigned names in an enumeration MUST be unique. (§9.6.4) | MUST | 9.6.4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| `RFC7950-9.6.4-2` | When an existing enumeration type is restricted, the set of assigned names in the new type MUST be a subset of the base type's set of assigned names. The value of such an assigned name MUST NOT be changed. (§9.6.4) | MUST | 9.6.4 | **positive:** `unit/verify` [`TestRFC7950EnumRestrictionKeepsTheBaseValue`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L14). **negative:** `unit/verify` [`TestRFC7950EnumRestrictionKeepsTheBaseValue`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L13) |
| `RFC7950-9.6.4.2-1` | This integer value MUST be in the range -2147483648 to 2147483647, and it MUST be unique within the enumeration type. If a value is not specified, then one will be automatically assigned. If the "enum" substatement is the first one defined, the assigned value is zero (0); otherwise, the assigned value is one greater than the current highest enum value (i.e., the highest enum value, implicit or explicit, prior to the current "enum" substatement in the parent "type" statement). Note that the presence of an "if-feature" statement in an "enum" statement does not affect the automatically assigned value. If the current highest value is equal to 2147483647, then an enum value MUST be specified for "enum" substatements following the one with the current highest value. When an existing enumeration type is restricted, the "value" statement MUST either have the same value as in the base type or not be present, in which case the value is the same as in the base type. (§9.6.4.2) | MUST | 9.6.4.2 | **positive:** `unit/verify` [`TestRFC7950EnumImplicitValueFollowsTheHighest`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_enum_value_test.go#L29). **positive:** `unit/verify` [`TestRFC7950EnumRestrictionKeepsTheBaseValue`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L12). **positive:** `unit/verify` [`TestRFC7950EnumValueRangeAndUniqueness`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_enum_value_test.go#L62). **positive:** `unit/verify` [`TestRFC7950EnumValueWithinInt32`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_clauses_test.go#L108). **positive:** `unit/verify` [`TestRFC7950ModuleLoadAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L148). **negative:** `unit/verify` [`TestRFC7950EnumImplicitValueFollowsTheHighest`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_enum_value_test.go#L28). **negative:** `unit/verify` [`TestRFC7950EnumRestrictionKeepsTheBaseValue`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L11). **negative:** `unit/verify` [`TestRFC7950EnumValueRangeAndUniqueness`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_enum_value_test.go#L61). **negative:** `unit/verify` [`TestRFC7950EnumValueWithinInt32`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_clauses_test.go#L107). **negative:** `unit/verify` [`TestRFC7950ModuleLoadRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L95) |
| `RFC7950-9.7-1` | When an existing bits type is restricted, the set of assigned names in the new type MUST be a subset of the base type's set of assigned names. The bit position of such an assigned name MUST NOT be changed. (§9.7) | MUST | 9.7 | **positive:** no positive test. **negative:** no negative test. **{gap}:** Ze checks a bits value's names (validateBits, internal/component/config/yang/validator_lexical.go) but adds no check of its own on a bits type's bit statements, and goyang builds a restricted bits type's bits afresh from the restricting statements (types.go, (*Type).resolve: NewBitfield) without comparing them with the base type; plan/post-release/features/spec-config-yang-type-bits.md |
| `RFC7950-9.7.4-1` | The "bit" statement, which is a substatement to the "type" statement, MUST be present if the type is "bits". It is repeatedly used to specify each assigned named bit of a bits type. It takes as an argument a string that is the assigned name of the bit. It is followed by a block of substatements that holds detailed bit information. The assigned name follows the same syntax rules as an identifier (see Section 6.2). All assigned names in a bits type MUST be unique. (§9.7.4) | MUST | 9.7.4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** Ze checks a bits value's names (validateBits, internal/component/config/yang/validator_lexical.go) but adds no check of its own on a bits type's bit statements; goyang refuses a repeated bit name when it resolves the type (EnumType.Set: "field %s already assigned"), and no Ze test proves that refusal or the presence of a bit statement; plan/post-release/features/spec-config-yang-type-bits.md |
| `RFC7950-9.7.4.2-1` | The position value MUST be in the range 0 to 4294967295, and it MUST be unique within the bits type. If a bit position is not specified, then one will be automatically assigned. If the "bit" substatement is the first one defined, the assigned value is zero (0); otherwise, the assigned value is one greater than the current highest bit position (i.e., the highest bit position, implicit or explicit, prior to the current "bit" substatement in the parent "type" statement). Note that the presence of an "if-feature" statement in a "bit" statement does not affect the automatically assigned position. If the current highest bit position value is equal to 4294967295, then a position value MUST be specified for "bit" substatements following the one with the current highest position value. When an existing bits type is restricted, the "position" statement MUST either have the same value as in the base type or not be present, in which case the value is the same as in the base type. (§9.7.4.2) | MUST | 9.7.4.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** Ze checks a bits value's names (validateBits, internal/component/config/yang/validator_lexical.go) but adds no check of its own on a bits type's bit statements; goyang refuses a position outside 0 to 4294967295 (NewBitfield bounds, EnumType.Set) but accepts a position assigned twice, because a bitfield is built non-unique (NewBitfield), and never compares a restricted type's positions with the base type; plan/post-release/features/spec-config-yang-type-bits.md |
| `RFC7950-9.9-1` | If the "require-instance" property (Section 9.9.3) is "true", there MUST exist a node in the data tree, or a node with a default value in use (see Sections 7.6.1 and 7.7.2), of the referred schema tree leaf or leaf-list node with the same value as the leafref value in a valid data tree. If the referring node represents configuration data and the "require-instance" property (Section 9.9.3) is "true", the referred node MUST also represent configuration. There MUST NOT be any circular chains of leafrefs. If the leaf that the leafref refers to is conditional based on one or more features (see Section 7.20.2), then the leaf with the leafref type MUST also be conditional based on at least the same set of features. (§9.9) | MUST | 9.9 | **positive:** `unit/verify` [`TestRFC7950LeafrefDefaultInUse`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_walk_test.go#L64). **positive:** `unit/verify` [`TestRFC7950LeafrefPredicateCanonicalValue`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_canonical_test.go#L98). **positive:** `unit/verify` [`TestRFC7950LeafrefValueAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L85). **negative:** `unit/verify` [`TestRFC7950LeafrefConfigAndLoop`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L190). **negative:** `unit/verify` [`TestRFC7950LeafrefDefaultNotInUse`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_walk_test.go#L77). **negative:** `unit/verify` [`TestRFC7950LeafrefInstanceRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L100). **negative:** `unit/verify` [`TestRFC7950LeafrefUnionLoop`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_walk_test.go#L183) |
| `RFC7950-9.9.2-1` | The "path" statement, which is a substatement to the "type" statement, MUST be present if the type is "leafref". It takes as an argument a string that MUST refer to a leaf or leaf-list node. The syntax for a path argument is a subset of the XPath abbreviated syntax. Predicates are used only for constraining the values for the key nodes for list entries. Each predicate consists of exactly one equality test per key, and multiple adjacent predicates MAY be present if a list has multiple keys. The syntax is formally defined by the rule "path-arg" in Section 14. The predicates are only used when more than one key reference is needed to uniquely identify a leaf instance. This occurs if a list has multiple keys or a reference to a leaf other than the key in a list is needed. In these cases, multiple leafrefs are typically specified, and predicates are used to tie them together. The "path" expression evaluates to a node set consisting of zero, one, or more nodes. If the "require-instance" property is "true", this node set MUST be non-empty. (§9.9.2) | MUST | 9.9.2 | **positive:** `unit/verify` [`TestRFC7950LeafrefPathAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L179). **negative:** `unit/verify` [`TestRFC7950LeafrefPathRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L161) |
| `RFC7950-9.9.3-1` | If "require-instance" is "true", it means that the instance being referred to MUST exist for the data to be valid. (Section 9.9.3) | MUST | 9.9.3 | **positive:** `unit/verify` [`TestRFC7950LeafrefRequireInstance`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L112). **negative:** `unit/verify` [`TestRFC7950LeafrefRequireInstanceMissing`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L122) |
| `RFC7950-9.10.2-1` | The "base" statement, which is a substatement to the "type" statement, MUST be present at least once if the type is "identityref". The argument is the name of an identity, as defined by an "identity" statement. If a prefix is present on the identity name, it refers to an identity defined in the module that was imported with that prefix. Otherwise, an identity with the matching name MUST be defined in the current module or an included submodule. (§9.10.2) | MUST | 9.10.2 | **positive:** `unit/verify` [`TestRFC7950IdentityrefAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L205). **negative:** `unit/verify` [`TestRFC7950IdentityrefRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L216). **{partial}:** tested "If a prefix is present on the identity name, it refers to an identity defined in the module that was imported with that prefix"; gap "MUST be present at least once"; internal/component/config/yang/compiled_identity_validation.go::Validator.validateIdentityref is the boundary: Tested covers an identityref with one base, prefixed by an imported module's prefix or local, resolved by goyang (which refuses an identityref with no base or a base it cannot resolve), whose value must name an identity derived from it; Gap is a type naming the base statement more than once, because goyang keeps one base statement per identityref type (Type.IdentityBase holds one value), so the values derived from every base are not computed; plan/post-release/features/spec-config-yang-reference-types.md. **Partial test coverage:** Tests and fault test records cover only the part marked Tested; they do not verify the whole requirement. not reviewed: no reviewer has checked whether these tests enforce the requirement |
| `RFC7950-9.10.3-1` | Otherwise, an identity with the matching name MUST be defined in the current module or one of its submodules. (Section 9.10.3) | MUST | 9.10.3 | **positive:** `unit/verify` [`TestRFC7950IdentityrefOtherModule`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L228). **negative:** `unit/verify` [`TestRFC7950IdentityrefPrefixRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L134) |
| `RFC7950-9.12-2` | When the type is "union", the "type" statement (Section 7.4) MUST be present. (Section 9.12) | MUST | 9.12 | **positive:** no positive test. **negative:** no negative test. **{gap}:** goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| `RFC7950-9.13-1` | For identifying list entries with keys, each predicate consists of one equality test per key, and each key MUST have a corresponding predicate. If a key is of type "empty", it is represented as a zero-length string (""). If the leaf with the instance-identifier type represents configuration data and the "require-instance" property (Section 9.9.3) is "true", the node it refers to MUST also represent configuration. Such a leaf puts a constraint on valid data. All such leaf nodes MUST reference existing nodes or leaf or leaf-list nodes with their default value in use (see Sections 7.6.1 and 7.7.2) for the data to be valid. (§9.13) | MUST | 9.13 | **positive:** `unit/verify` [`TestRFC7950InstanceIdentifierCanonicalValue`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_canonical_test.go#L73). **positive:** `unit/verify` [`TestRFC7950InstanceIdentifierDefaultInUse`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_walk_test.go#L88). **positive:** `unit/verify` [`TestRFC7950InstanceIdentifierExists`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L278). **negative:** `unit/verify` [`TestRFC7950InstanceIdentifierKeys`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L267) |
| `RFC7950-11-1` | For any published change, a new "revision" statement (Section 7.1.9) MUST be included in front of the existing "revision" statements. If there are no existing "revision" statements, then one MUST be added to identify the new revision. Furthermore, any necessary changes MUST be applied to any metadata statements, including the "organization" and "contact" statements (Sections 7.1.7 and 7.1.8). Note that definitions contained in a module are available to be imported by any other module and are referenced in "import" statements via the module name. Thus, a module name MUST NOT be changed. Furthermore, the "namespace" statement MUST NOT be changed, since all XML elements are qualified by the namespace. Obsolete definitions MUST NOT be removed from published modules, since their identifiers may still be referenced by other modules. (§11) | MUST | 11 | **positive:** no positive test. **negative:** no negative test. **{gap}:** no repository check reads the namespace or the revision history of the embedded modules; plan/post-release/engineering/spec-config-yang-authoring-checks.md |
| `RFC7950-11-2` | Otherwise, if the semantics of any previous definition are changed (i.e., if a non-editorial change is made to any definition other than those specifically allowed above), then this MUST be achieved by a new definition with a new identifier. (§11) | MUST | 11 | **positive:** no positive test. **negative:** no negative test. **{gap}:** no repository check reads the namespace or the revision history of the embedded modules; plan/post-release/engineering/spec-config-yang-authoring-checks.md |
| `RFC7950-11-3` | In statements that have any data definition statements as substatements, those data definition substatements MUST NOT be reordered. (§11) | MUST NOT | 11 | **positive:** no positive test. **negative:** no negative test. **{gap}:** no repository check reads the namespace or the revision history of the embedded modules; plan/post-release/engineering/spec-config-yang-authoring-checks.md |
| `RFC7950-7.2.2-1` | A submodule MUST only be included by either the module to which it belongs or another submodule that belongs to that module. (§7.2.2) | MUST | 7.2.2 | **positive:** `unit/verify` [`TestRFC7950SubmoduleIncludedOnlyByItsModule`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L104). **negative:** `unit/verify` [`TestRFC7950SubmoduleIncludedOnlyByItsModule`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L103) |
| `RFC7950-7.3.2-1` | The "type" statement, which MUST be present, defines the base type from which this type is derived. (§7.3.2) | MUST | 7.3.2 | **positive:** `unit/verify` [`TestRFC7950TypedefTypeMustBePresent`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_clauses_test.go#L55). **negative:** `unit/verify` [`TestRFC7950TypedefTypeMustBePresent`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_clauses_test.go#L54) |
| `RFC7950-7.9.2-2` | The case identifier MUST be unique within a choice. (§7.9.2) | MUST | 7.9.2 | **positive:** `unit/verify` [`TestRFC7950CaseIdentifierUniqueWithinAChoice`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_clauses_test.go#L79). **negative:** `unit/verify` [`TestRFC7950CaseIdentifierUniqueWithinAChoice`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_clauses_test.go#L78) |
| `RFC7950-7.21.5-2` | If the XPath expression references any node that also has associated "when" statements, those "when" expressions MUST be evaluated first. There MUST NOT be any circular dependencies among "when" expressions. (§7.21.5) | MUST | 7.21.5 | **positive:** no positive test. **negative:** no negative test. **{gap}:** walkTree evaluates no when, unique or choice; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| `RFC7950-9.1-2` | If the data type does not have a canonical form, the format of the value MUST match the data type's lexical representation, but the exact format is implementation dependent. (§9.1) | MUST | 9.1 | **positive:** `unit/verify` [`TestRFC7950InstanceIdentifierLexical`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L249). **negative:** `unit/verify` [`TestRFC7950IdentityrefFormat`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L289). **negative:** `unit/verify` [`TestRFC7950InstanceIdentifierKeyPrefix`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_walk_test.go#L127) |
| `RFC7950-9.4.4-2` | If a length restriction is applied to a type that is already length-restricted, the new restriction MUST be equally limiting or more limiting, i.e., raising the lower bounds, reducing the upper bounds, removing explicit length values or ranges, or splitting ranges into multiple ranges with intermediate gaps. (§9.4.4) | MUST | 9.4.4 | **positive:** `unit/verify` [`TestRFC7950LengthRestrictionMustNotWiden`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_clauses_test.go#L95). **negative:** `unit/verify` [`TestRFC7950LengthRestrictionMustNotWiden`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_clauses_test.go#L94) |
| `RFC7950-12-1` | A YANG version 1.1 module MUST NOT include a YANG version 1 submodule, and a YANG version 1 module MUST NOT include a YANG version 1.1 submodule. A YANG version 1 module or submodule MUST NOT import a YANG version 1.1 module by revision. (§12) | MUST NOT | 12 | **positive:** no positive test. **negative:** no negative test. **{gap}:** no Ze module declares yang-version and none is a submodule; plan/spec-config-yang-version-submodule.md |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC7950-7.6.5-1`](#rfc7950-7.6.5-1) If "mandatory" is "true", the behavior of the constraint depends on the type of the leaf's closest ancestor node in the schema tree that is not a non-presence container (see Section 7.5.1): o If no such ancestor exists in the schema tree, the leaf MUST exist. (§7.6.5) | {partial}, Partial test coverage | tested "the leaf MUST exist"; gap "If no such ancestor exists in the schema tree"; internal/component/config/validate_sections.go::ValidateCustomSections is the boundary: Tested covers a mandatory leaf whose ancestors are all non-presence containers, required whenever its top-level section is present in the config (bgp/router-id, bgp/session/asn/local, once the bgp section holds a peer or a group); Gap is the same leaf when the whole top-level section is absent, which Ze does not require, because its top-level sections are non-presence containers that stand for an enabled feature and requiring their leaves would refuse every config that omits bgp; owner-approved deviation, OWNER RULING 6 of 2026-10-12 (Thomas, "Like FRR/libyang (Recommended)"): mandatory leaves are checked only in sections present in the config, as libyang's LYD_VALIDATE_PRESENT ("Validate only modules whose data actually exist") does when FRR sets it in nb_candidate_validate_yang (lib/northbound.c) and yang_parse_data (lib/yang.c); Gap also holds bgp/router-id and bgp/session/asn/local absent at the bgp level while every BGP session carries the value itself or from its group, which bgpMandatoryFailures counts as present through EverySessionCarries: a second owner-approved deviation, ruling of 2026-10-12 (Thomas, "yes enforce", spec AC-2); that ruling binds only once a session exists: a bgp section with no peer and no group is accepted and does nothing, so EverySessionCarries counts both leaves as present there (Thomas, 2026-10-16, spec AC-2 RULING 7); a deviation is never counted conformant; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| [`RFC7950-7.5.3-1`](#rfc7950-7.5.3-1) All such constraints MUST evaluate to "true" for the data to be valid. (§7.5.3) | {gap}, no test | ze evaluates no must statement: goyang parses it and evaluates no XPath, and ze checks cross-field constraints with Go ze:validate functions (internal/component/config/yang/validator_registry.go) instead; ze's own modules carry none, but a plugin may register a YANG module of its own (SetSchema in pkg/plugin) and nothing refuses or enforces a must statement in it; full YANG coverage runs after the first release |
| [`RFC7950-9.2.4-1`](#rfc7950-9.2.4-1) If a range restriction is applied to a type that is already range-restricted, the new restriction MUST be equally limiting or more limiting, i.e., raising the lower bounds, reducing the upper bounds, removing explicit values or ranges, or splitting ranges into multiple ranges with intermediate gaps. (§9.2.4) | {gap}, no test | goyang resolves derived types while it processes a module (internal/component/config/yang/loader.go) and ze adds no check that a derived range is equally or more limiting, so a module that widens a range loads, and a plugin may register a YANG module of its own (SetSchema in pkg/plugin); no test is tagged to this row |
| [`RFC7950-9.4.5-1`](#rfc7950-9.4.5-1) If the type has multiple "pattern" statements, the expressions are ANDed together, i.e., all such expressions have to match. (§9.4.5) | {gap}, no test | the validator checks every pattern of a type in turn (the pattern loop in internal/component/config/yang/validator.go), but no ze module carries a type with two patterns and no test tagged to this row proves that a value must match all of them |
| [`RFC7950-x-1`](#rfc7950-x-1) The "yang-version" statement specifies which version of the YANG language was used in developing the module. The statement's argument is a string. It MUST contain the value "1.1" for YANG modules defined based on this specification. (§7.1.2) | {gap}, no test | ze's YANG modules declare no yang-version statement, so goyang reads them as YANG 1.0, and nothing refuses a module that uses a YANG 1.1 construct without declaring “1.1”; ze offers no yang-version declaration, owned with the other unsupported statements, each disclosed by its own annotation, which the derived ledger lists under Unmet, and full YANG coverage runs after the first release |
| [`RFC7950-x-2`](#rfc7950-x-2) An "enumeration" type may have new enums added, provided the old enums's values do not change. (§11) | {gap}, no test | no repository check compares a module's enumerations across revisions, so nothing stops a revision changing an existing enum's value; ze pins the values that matter with explicit value statements (role.yang, ze-types.yang) by convention only; the authoring checks are plan/post-release/engineering/spec-config-yang-authoring-checks.md |
| [`RFC7950-5.1-1`](#rfc7950-5.1-1) Within a server, all module names MUST be unique. A module uses the "include" statement to list all its submodules. A module, or submodule belonging to that module, can reference definitions in the module and all submodules included by the module. A module or submodule uses the "import" statement to reference external modules. Statements in the module or submodule can reference definitions in the external module using the prefix specified in the "import" statement. For backward compatibility with YANG version 1, a submodule MAY use the "include" statement to reference other submodules within its module, but this is not necessary in YANG version 1.1. A submodule can reference any definition in the module it belongs to and in all submodules included by the module. A submodule MUST NOT include different revisions of other submodules than the revisions that its module includes. A module or submodule MUST NOT include submodules from other modules, and a submodule MUST NOT import its own module. The "import" and "include" statements are used to make definitions available from other modules: o For a module or submodule to reference definitions in an external module, the external module MUST be imported. o A module MUST include all its submodules. o A module, or submodule belonging to that module, MAY reference definitions in the module and all submodules included by the module. There MUST NOT be any circular chains of imports. For example, if module "a" imports module "b", "b" cannot import "a". When a definition in an external module is referenced, a locally defined prefix MUST be used, followed by a colon (":") and then the external identifier. (§5.1) | {gap}, no test | goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| [`RFC7950-5.3-1`](#rfc7950-5.3-1) Namespace URIs MUST be chosen so they cannot collide with standard or other enterprise namespaces -- for example, by using the enterprise or organization name in the namespace. (Section 5.3) | {gap}, no test | no repository check reads the namespace or the revision history of the embedded modules; plan/post-release/engineering/spec-config-yang-authoring-checks.md |
| [`RFC7950-5.5-1`](#rfc7950-5.5-1) Scoped definitions MUST NOT shadow definitions at a higher scope. (§5.5) | {gap}, no test | goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| [`RFC7950-5.6.5-1`](#rfc7950-5.6.5-1) A server MUST NOT implement more than one revision of a module. If a server implements a module A that imports a module B, and A uses any node from B in an "augment" or "path" statement that the server supports, then the server MUST implement a revision of module B that has these nodes defined. (§5.6.5) | {gap}, no test | goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| [`RFC7950-6.2.1-1`](#rfc7950-6.2.1-1) All identifiers defined in a namespace MUST be unique. o All module and submodule names share the same global module identifier namespace. o All extension names defined in a module and its submodules share the same extension identifier namespace. o All feature names defined in a module and its submodules share the same feature identifier namespace. o All identity names defined in a module and its submodules share the same identity identifier namespace. o All derived type names defined within a parent node or at the top level of the module or its submodules share the same type identifier namespace. This namespace is scoped to all descendant nodes of the parent node or module. This means that any descendant node may use that typedef, and it MUST NOT define a typedef with the same name. o All grouping names defined within a parent node or at the top level of the module or its submodules share the same grouping identifier namespace. This namespace is scoped to all descendant nodes of the parent node or module. This means that any descendant node may use that grouping, and it MUST NOT define a grouping with the same name. (§6.2.1) | {gap}, no test | goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| [`RFC7950-6.3.1-1`](#rfc7950-6.3.1-1) When an imported extension is used, the extension's keyword MUST be qualified using the prefix with which the extension's module was imported. If an extension is used in the module where it is defined, the extension's keyword MUST be qualified with the prefix of this module. The processing of extensions depends on whether support for those extensions is claimed for a given YANG parser or the tool set in which it is embedded. An unsupported extension appearing in a YANG module as an unknown-statement (see Section 14) MAY be ignored in its entirety. Any supported extension MUST be processed in accordance with the specification governing that extension. (§6.3.1) | {gap}, no test | goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| [`RFC7950-6.4-1`](#rfc7950-6.4-1) An implementation is not required to implement an XPath interpreter but MUST ensure that the requirements encoded in the data model are enforced. (Section 6.4) | {gap}, no test | walkTree evaluates no when, unique or choice; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| [`RFC7950-6.4-2`](#rfc7950-6.4-2) The XPath expressions MUST be syntactically correct, and all prefixes used MUST be present in the XPath context (see Section 6.4.1). (§6.4) | {gap}, no test | walkTree evaluates no when, unique or choice; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| [`RFC7950-7.1.4-1`](#rfc7950-7.1.4-1) If there is a conflict, i.e., two different modules that both have defined the same prefix are imported, at least one of them MUST be imported with a different prefix. All prefixes, including the prefix for the module itself, MUST be unique within the module or submodule. (§7.1.4) | {gap}, no test | goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| [`RFC7950-7.3-1`](#rfc7950-7.3-1) The "typedef" statement's argument is an identifier that is the name of the type to be defined and MUST be followed by a block of substatements that holds detailed typedef information. The name of the type MUST NOT be one of the YANG built-in types. If the typedef is defined at the top level of a YANG module or submodule, the name of the type to be defined MUST be unique within the module. (§7.3) | {gap}, no test | goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| [`RFC7950-7.6.1-4`](#rfc7950-7.6.1-4) In these cases, the default value is said to be in use. Note that if the leaf or any of its ancestors has a "when" condition or "if-feature" expression that evaluates to "false", then the default value is not in use. When the default value is in use, the server MUST operationally behave as if the leaf was present in the data tree with the default value as its value. (§7.6.1) | {gap}, no test | no when is evaluated and Ze has no if-feature, so a default whose "when" is false stays in use; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| [`RFC7950-7.7-1`](#rfc7950-7.7-1) In configuration data, the values in a leaf-list MUST be unique. The definitions of the default values MUST NOT be marked with an "if-feature" statement. Conceptually, the values in the data tree MUST be in the canonical form (see Section 9.1). (§7.7) | {gap}, no test | yangToList tolerates a keyless config list and leaf-lists are neither deduplicated nor defaulted; plan/release/fixes/spec-config-yang-list-key-leaf-list.md |
| [`RFC7950-7.7.2-1`](#rfc7950-7.7.2-1) The usage of the default values depends on the leaf-list's closest ancestor node in the schema tree that is not a non-presence container (see Section 7.5.1): o If no such ancestor exists in the schema tree, the default values MUST be used. o Otherwise, if this ancestor is a case node, the default values MUST be used if any node from the case exists in the data tree or the case node is the choice's default case, and if no nodes from any other case exist in the data tree. o Otherwise, the default values MUST be used if the ancestor node exists in the data tree. In these cases, the default values are said to be in use. Note that if the leaf-list or any of its ancestors has a "when" condition or "if-feature" expression that evaluates to "false", then the default values are not in use. When the default values are in use, the server MUST operationally behave as if the leaf-list was present in the data tree with the default values as its values. (§7.7.2) | {gap}, no test | the schema build checks a leaf-list's default statements against its type but stores none on the leaf-list node, so no default value is ever in use; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| [`RFC7950-7.8.2-1`](#rfc7950-7.8.2-1) The "key" statement, which MUST be present if the list represents configuration and MAY be present otherwise, takes as an argument a string that specifies a space-separated list of one or more leaf identifiers of this list. A leaf identifier MUST NOT appear more than once in the key. Each such leaf identifier MUST refer to a child leaf of the list. The leafs can be defined directly in substatements to the list or in groupings used in the list. The combined values of all the leafs specified in the key are used to uniquely identify a list entry. All key leafs MUST be given values when a list entry is created. Thus, any default values in the key leafs or their types are ignored. Any "mandatory" statements in the key leafs are ignored. A leaf that is part of the key can be of any built-in or derived type. All key leafs in a list MUST have the same value for their "config" as the list itself. (§7.8.2) | {gap}, no test | yangToList builds a configuration list that declares no key, and list update in ze-bgp-conf.yang is one; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| [`RFC7950-7.8.3-1`](#rfc7950-7.8.3-1) The "unique" statement is used to put constraints on valid list entries. It takes as an argument a string that contains a space- separated list of schema node identifiers, which MUST be given in the descendant form (see the rule "descendant-schema-nodeid" in Section 14). Each such schema node identifier MUST refer to a leaf. If one of the referenced leafs represents configuration data, then all of the referenced leafs MUST represent configuration data. The "unique" constraint specifies that the combined values of all the leaf instances specified in the argument string, including leafs with default values, MUST be unique within all list entry instances in which all referenced leafs exist or have default values. (§7.8.3) | {gap}, no test | walkTree evaluates no when, unique or choice; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| [`RFC7950-7.9.2-1`](#rfc7950-7.9.2-1) The identifiers of all these child nodes MUST be unique within all cases in a choice. (§7.9.2) | {gap}, no test | goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| [`RFC7950-7.9.3-1`](#rfc7950-7.9.3-1) The "default" statement MUST NOT be present on choices where "mandatory" is "true". The default case is only important when considering the "default" statements of nodes under the cases (i.e., default values of leafs and leaf-lists, and default cases of nested choices). The default values and nested default cases under the default case are used if none of the nodes under any of the cases are present. There MUST NOT be any mandatory nodes (Section 3) directly under the default case. (§7.9.3) | {gap}, no test | goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| [`RFC7950-7.9.4-1`](#rfc7950-7.9.4-1) If "mandatory" is "true", at least one node from exactly one of the choice's case branches MUST exist. (Section 7.9.4) | {partial}, Partial test coverage | tested "at least one node from"; gap "exactly one of the choice's case branches"; internal/component/config/yang/validator_mandatory.go::mandatoryPresent is the boundary: Tested covers a mandatory choice reported missing when no data node of any of its cases exists, and satisfied by a node of one case, nested choices included; Gap is data holding nodes from two cases of one choice, which mandatoryPresent accepts at the first case node it finds, and no other check compares the cases; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| [`RFC7950-7.12-1`](#rfc7950-7.12-1) A grouping MUST NOT reference itself, neither directly nor indirectly through a chain of other groupings. If the grouping is defined at the top level of a YANG module or submodule, the grouping's identifier MUST be unique within the module. (§7.12) | {gap}, no test | goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| [`RFC7950-7.14.2-1`](#rfc7950-7.14.2-1) If a leaf in the input tree has a "mandatory" statement with the value "true", the leaf MUST be present in an RPC invocation. If a leaf in the input tree has a default value, the server MUST use this value in the same cases as those described in Section 7.6.1. In these cases, the server MUST operationally behave as if the leaf was present in the RPC invocation with the default value as its value. If a leaf-list in the input tree has one or more default values, the server MUST use these values in the same cases as those described in Section 7.7.2. In these cases, the server MUST operationally behave as if the leaf-list was present in the RPC invocation with the default values as its values. Since the input tree is not part of any datastore, all "config" statements for nodes in the input tree are ignored. If any node has a "when" statement that would evaluate to "false", then this node MUST NOT be present in the input tree. (§7.14.2) | {gap}, no test | no invocation or reply path reads mandatory or default on rpc input and output; plan/release/fixes/spec-config-yang-rpc-mandatory-defaults.md |
| [`RFC7950-7.14.3-1`](#rfc7950-7.14.3-1) If a leaf in the output tree has a "mandatory" statement with the value "true", the leaf MUST be present in an RPC reply. If a leaf in the output tree has a default value, the client MUST use this value in the same cases as those described in Section 7.6.1. In these cases, the client MUST operationally behave as if the leaf was present in the RPC reply with the default value as its value. If a leaf-list in the output tree has one or more default values, the client MUST use these values in the same cases as those described in Section 7.7.2. In these cases, the client MUST operationally behave as if the leaf-list was present in the RPC reply with the default values as its values. Since the output tree is not part of any datastore, all "config" statements for nodes in the output tree are ignored. If any node has a "when" statement that would evaluate to "false", then this node MUST NOT be present in the output tree. (§7.14.3) | {gap}, no test | no invocation or reply path reads mandatory or default on rpc input and output; plan/release/fixes/spec-config-yang-rpc-mandatory-defaults.md |
| [`RFC7950-7.15-1`](#rfc7950-7.15-1) An action MUST NOT be defined within an rpc, another action, or a notification, i.e., an action node MUST NOT have an rpc, action, or a notification node as one of its ancestors in the schema tree. For example, this means that it is an error if a grouping that contains an action somewhere in its node hierarchy is used in a notification definition. An action MUST NOT have any ancestor node that is a list node without a "key" statement. (§7.15) | {gap}, no test | goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| [`RFC7950-7.16-1`](#rfc7950-7.16-1) A notification MUST NOT be defined within an rpc, action, or another notification, i.e., a notification node MUST NOT have an rpc, action, or a notification node as one of its ancestors in the schema tree. For example, this means that it is an error if a grouping that contains a notification somewhere in its node hierarchy is used in an rpc definition. A notification MUST NOT have any ancestor node that is a list node without a "key" statement. Since a notification cannot be defined in a "case" statement, it is an error if a grouping that contains a notification at the top of its node hierarchy is used in a case definition. If a leaf in the notification tree has a "mandatory" statement with the value "true", the leaf MUST be present in a notification instance. If a leaf in the notification tree has a default value, the client MUST use this value in the same cases as those described in Section 7.6.1. In these cases, the client MUST operationally behave as if the leaf was present in the notification instance with the default value as its value. If a leaf-list in the notification tree has one or more default values, the client MUST use these values in the same cases as those described in Section 7.7.2. In these cases, the client MUST operationally behave as if the leaf-list was present in the notification instance with the default values as its values. (§7.16) | {gap}, no test | goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| [`RFC7950-7.17-1`](#rfc7950-7.17-1) The target node MUST be either a container, list, choice, case, input, output, or notification node. It is augmented with the nodes defined in the substatements that follow the "augment" statement. The argument string is a schema node identifier (see Section 6.5). If the "augment" statement is on the top level in a module or submodule, the absolute form (defined by the rule "absolute-schema-nodeid" in Section 14) of a schema node identifier MUST be used. If the "augment" statement is a substatement to the "uses" statement, the descendant form (defined by the rule "descendant-schema-nodeid" in Section 14) MUST be used. If the target node is a container, list, case, input, output, or notification node, the "container", "leaf", "list", "leaf-list", "uses", and "choice" statements can be used within the "augment" statement. If the target node is a container or list node, the "action" and "notification" statements can be used within the "augment" statement. If the target node is a choice node, the "case" statement or a shorthand "case" statement (see Section 7.9.2) can be used within the "augment" statement. The "augment" statement MUST NOT add multiple nodes with the same name from the same module to the target node. If the augmentation adds mandatory nodes (see Section 3) that represent configuration to a target node in another module, the augmentation MUST be made conditional with a "when" statement. (§7.17) | {gap}, no test | goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| [`RFC7950-7.18.2-1`](#rfc7950-7.18.2-1) If a prefix is present on the base name, it refers to an identity defined in the module that was imported with that prefix, or the local module if the prefix matches the local module's prefix. Otherwise, an identity with the matching name MUST be defined in the current module or an included submodule. An identity MUST NOT reference itself, neither directly nor indirectly through a chain of other identities. (§7.18.2) | {gap}, no test | goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| [`RFC7950-7.20.1-1`](#rfc7950-7.20.1-1) A feature MUST NOT reference itself, neither directly nor indirectly through a chain of other features. In order for a server to support a feature that is dependent on any other features (i.e., the feature has one or more "if-feature" substatements), the server MUST also support all the dependent features. (§7.20.1) | {gap}, no test | Ze evaluates no if-feature and declares no feature; plan/spec-config-yang-if-feature.md |
| [`RFC7950-7.20.2-1`](#rfc7950-7.20.2-1) If a prefix is present on a feature name in the boolean expression, the prefixed name refers to a feature defined in the module that was imported with that prefix, or the local module if the prefix matches the local module's prefix. Otherwise, a feature with the matching name MUST be defined in the current module or an included submodule. A leaf that is a list key MUST NOT have any "if-feature" statements. (§7.20.2) | {gap}, no test | Ze evaluates no if-feature and declares no feature; plan/spec-config-yang-if-feature.md |
| [`RFC7950-7.20.3-1`](#rfc7950-7.20.3-1) This means that deviations MUST never be part of a published standard, since they are the mechanism for learning how implementations vary from the standards. Server deviations are strongly discouraged and MUST only be used as a last resort. Telling the application how a server fails to follow a standard is no substitute for implementing the standard correctly. A server that deviates from a module is not fully compliant with the module. However, in some cases, a particular device may not have the hardware or software ability to support parts of a standard module. When this occurs, the server makes a choice to either treat attempts to configure unsupported parts of the module as an error that is reported back to the unsuspecting application or ignore those incoming requests. Neither choice is acceptable. Instead, YANG allows servers to document portions of a base module that are not supported, or that are supported but with different syntax, by using the "deviation" statement. After applying all deviations announced by a server, in any order, the resulting data model MUST still be valid. (§7.20.3) | {gap}, no test | Loader.Resolve calls goyang Modules.Process and Entry.ApplyDeviate, so deviations are applied; complete schema validity after every supported deviation ordering is not established; plan/post-release/features/spec-config-yang-deviation.md |
| [`RFC7950-7.20.3.2-1`](#rfc7950-7.20.3.2-1) The argument "add" adds properties to the target node. The properties to add are identified by substatements to the "deviate" statement. If a property can only appear once, the property MUST NOT exist in the target node. The argument "replace" replaces properties of the target node. The properties to replace are identified by substatements to the "deviate" statement. The properties to replace MUST exist in the target node. The argument "delete" deletes properties from the target node. The properties to delete are identified by substatements to the "delete" statement. The substatement's keyword MUST match a corresponding keyword in the target node, and the argument's string MUST be equal to the corresponding keyword's argument string in the target node. (§7.20.3.2) | {partial}, Partial test coverage | tested "If a property can only appear once, the property MUST NOT exist in the target node."; gap "The properties to replace MUST exist in the target node."; vendor/github.com/openconfig/goyang/pkg/yang/entry.go::Entry.ApplyDeviate is the boundary reached by Loader.Resolve: the tagged tests exercise add of built-in singleton config, mandatory, units, leaf default and list bounds, with explicit false, empty, zero and unbounded values. The remaining replace-presence and delete keyword/value matching clauses, and extension-defined deviations, are not claimed; plan/post-release/features/spec-config-yang-deviation.md |
| [`RFC7950-7.21.2-1`](#rfc7950-7.21.2-1) If a definition is "current", it MUST NOT reference a "deprecated" or "obsolete" definition within the same module. If a definition is "deprecated", it MUST NOT reference an "obsolete" definition within the same module. (§7.21.2) | {gap}, no test | goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| [`RFC7950-7.21.5-1`](#rfc7950-7.21.5-1) A leaf that is a list key MUST NOT have a "when" statement. If a key leaf is defined in a grouping that is used in a list, the "uses" statement MUST NOT have a "when" statement. (§7.21.5) | {gap}, no test | walkTree evaluates no when, unique or choice; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| [`RFC7950-8.1-1`](#rfc7950-8.1-1) These constraints are enforced in different ways, depending on what type of data the statement defines. o If the constraint is defined on configuration data, it MUST be true in a valid configuration data tree. o If the constraint is defined on state data, it MUST be true in a valid state data tree. o If the constraint is defined on notification content, it MUST be true in any notification data tree. o If the constraint is defined on RPC or action input parameters, it MUST be true in an invocation of the RPC or action operation. o If the constraint is defined on RPC or action output parameters, it MUST be true in the RPC or action reply. (§8.1) | {gap}, no test | walkTree evaluates no when, unique or choice; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| [`RFC7950-8.1-4`](#rfc7950-8.1-4) All key leafs MUST be present for all list entries. o Nodes MUST be present for at most one case branch in all choices. o There MUST be no nodes tagged with "if-feature" present if the "if-feature" expression evaluates to "false" in the server. o There MUST be no nodes tagged with "when" present if the "when" condition evaluates to "false" in the data tree. The following properties are true in a valid data tree: o All "must" constraints MUST evaluate to "true". o All referential integrity constraints defined via the "path" statement MUST be satisfied. o All "unique" constraints on lists MUST be satisfied. o The "mandatory" constraint is enforced for leafs and choices, unless the node or any of its ancestors has a "when" condition or "if-feature" expression that evaluates to "false". (§8.1) | {gap}, no test | walkTree evaluates no when, unique or choice; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| [`RFC7950-8.1-2`](#rfc7950-8.1-2) The running configuration datastore MUST always be valid. (Section 8.1) | {partial}, Partial test coverage | tested "running configuration datastore"; gap "always"; the split is by case, not by clause. A start leaves out or refuses, and a reload refuses, a value that a ze:validate rule refuses in a section the walk visits. Four cases stay unmet. First, internal/component/config/service_blocks.go::excludeInvalidServiceBlocks keeps a refused closed block in the tree, so a start runs it. Second, the walk drops a cardinality or ze:validate failure under bgp and under each section that validatedSections leaves out (plan/release/fixes/spec-validation-walks-every-schema-section.md). Third, the walk evaluates no when, no unique and no exclusivity of a choice (plan/release/fixes/spec-config-yang-when-unique-choice.md). Fourth, internal/component/config/config_path_override.go::ApplyConfigPathOverrides writes a value of the environment or the command line into the tree after the walk, and checks a scalar leaf against its YANG type alone |
| [`RFC7950-8.3.1-2`](#rfc7950-8.3.1-2) If data for more than one case branch of a choice is present, the server MUST reply with a "bad-element" <error-tag> in the <rpc-error>. o If data for a node tagged with "if-feature" is present and the "if-feature" expression evaluates to "false" in the server, the server MUST reply with an "unknown-element" <error-tag> in the <rpc-error>. o If data for a node tagged with "when" is present and the "when" condition evaluates to "false", the server MUST reply with an "unknown-element" <error-tag> in the <rpc-error>. (§8.3.1) | {gap}, no test | walkTree evaluates no when, unique or choice; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| [`RFC7950-8.3.2-1`](#rfc7950-8.3.2-1) During this processing, the following errors MUST be detected: o Delete requests for non-existent data. o Create requests for existent data. o Insert requests with "before" or "after" parameters that do not exist. o Modification requests for nodes tagged with "when", and the "when" condition evaluates to "false". In this case, the server MUST reply with an "unknown-element" <error-tag> in the <rpc-error>. (§8.3.2) | {gap}, no test | walkTree evaluates no when, unique or choice; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| [`RFC7950-8.3.3-2`](#rfc7950-8.3.3-2) If the datastore is "running" or "startup", these constraints MUST be enforced at the end of the <edit-config> or <copy-config> operation. (§8.3.3) | {gap}, no test | LoadConfig (the <copy-config> window), the web editor commit (internal/component/cli/editor_commit.go validateStagedTree, through config/cli.ValidateContent) and the SSH editor commit (internal/component/cli/validator.go sectionErrors) all run ValidateCustomSections, which refuses a type or ze:validate violation in the sections validatedSections lists, a missing mandatory leaf in every top-level section present in the config, and, through the whole-tree reference walk (Validator.ValidateReferences, the SSH editor commit included for the bgp section), a leafref or instance-identifier naming no instance, but none of them evaluates when, unique or choice exclusivity, and Ze's modules declare unique (ze-iface-conf), so the end of the operation does not enforce these constraints; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| [`RFC7950-9.2.4-2`](#rfc7950-9.2.4-2) If multiple values or ranges are given, they all MUST be disjoint and MUST be in ascending order. If a range restriction is applied to a type that is already range-restricted, the new restriction MUST be equally limiting or more limiting, i.e., raising the lower bounds, reducing the upper bounds, removing explicit values or ranges, or splitting ranges into multiple ranges with intermediate gaps. Each explicit value and range boundary value given in the range expression MUST match the type being restricted or be one of the special values "min" or "max". (§9.2.4) | {gap}, no test | goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| [`RFC7950-9.6.4-1`](#rfc7950-9.6.4-1) The "enum" statement, which is a substatement to the "type" statement, MUST be present if the type is "enumeration". It is repeatedly used to specify each assigned name of an enumeration type. It takes as an argument a string that is the assigned name. The string MUST NOT be zero-length and MUST NOT have any leading or trailing whitespace characters (any Unicode character with the "White_Space" property). The use of Unicode control codes SHOULD be avoided. The statement is optionally followed by a block of substatements that holds detailed enum information. All assigned names in an enumeration MUST be unique. (§9.6.4) | {gap}, no test | goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| [`RFC7950-9.7-1`](#rfc7950-9.7-1) When an existing bits type is restricted, the set of assigned names in the new type MUST be a subset of the base type's set of assigned names. The bit position of such an assigned name MUST NOT be changed. (§9.7) | {gap}, no test | Ze checks a bits value's names (validateBits, internal/component/config/yang/validator_lexical.go) but adds no check of its own on a bits type's bit statements, and goyang builds a restricted bits type's bits afresh from the restricting statements (types.go, (*Type).resolve: NewBitfield) without comparing them with the base type; plan/post-release/features/spec-config-yang-type-bits.md |
| [`RFC7950-9.7.4-1`](#rfc7950-9.7.4-1) The "bit" statement, which is a substatement to the "type" statement, MUST be present if the type is "bits". It is repeatedly used to specify each assigned named bit of a bits type. It takes as an argument a string that is the assigned name of the bit. It is followed by a block of substatements that holds detailed bit information. The assigned name follows the same syntax rules as an identifier (see Section 6.2). All assigned names in a bits type MUST be unique. (§9.7.4) | {gap}, no test | Ze checks a bits value's names (validateBits, internal/component/config/yang/validator_lexical.go) but adds no check of its own on a bits type's bit statements; goyang refuses a repeated bit name when it resolves the type (EnumType.Set: "field %s already assigned"), and no Ze test proves that refusal or the presence of a bit statement; plan/post-release/features/spec-config-yang-type-bits.md |
| [`RFC7950-9.7.4.2-1`](#rfc7950-9.7.4.2-1) The position value MUST be in the range 0 to 4294967295, and it MUST be unique within the bits type. If a bit position is not specified, then one will be automatically assigned. If the "bit" substatement is the first one defined, the assigned value is zero (0); otherwise, the assigned value is one greater than the current highest bit position (i.e., the highest bit position, implicit or explicit, prior to the current "bit" substatement in the parent "type" statement). Note that the presence of an "if-feature" statement in a "bit" statement does not affect the automatically assigned position. If the current highest bit position value is equal to 4294967295, then a position value MUST be specified for "bit" substatements following the one with the current highest position value. When an existing bits type is restricted, the "position" statement MUST either have the same value as in the base type or not be present, in which case the value is the same as in the base type. (§9.7.4.2) | {gap}, no test | Ze checks a bits value's names (validateBits, internal/component/config/yang/validator_lexical.go) but adds no check of its own on a bits type's bit statements; goyang refuses a position outside 0 to 4294967295 (NewBitfield bounds, EnumType.Set) but accepts a position assigned twice, because a bitfield is built non-unique (NewBitfield), and never compares a restricted type's positions with the base type; plan/post-release/features/spec-config-yang-type-bits.md |
| [`RFC7950-9.10.2-1`](#rfc7950-9.10.2-1) The "base" statement, which is a substatement to the "type" statement, MUST be present at least once if the type is "identityref". The argument is the name of an identity, as defined by an "identity" statement. If a prefix is present on the identity name, it refers to an identity defined in the module that was imported with that prefix. Otherwise, an identity with the matching name MUST be defined in the current module or an included submodule. (§9.10.2) | {partial}, Partial test coverage | tested "If a prefix is present on the identity name, it refers to an identity defined in the module that was imported with that prefix"; gap "MUST be present at least once"; internal/component/config/yang/compiled_identity_validation.go::Validator.validateIdentityref is the boundary: Tested covers an identityref with one base, prefixed by an imported module's prefix or local, resolved by goyang (which refuses an identityref with no base or a base it cannot resolve), whose value must name an identity derived from it; Gap is a type naming the base statement more than once, because goyang keeps one base statement per identityref type (Type.IdentityBase holds one value), so the values derived from every base are not computed; plan/post-release/features/spec-config-yang-reference-types.md |
| [`RFC7950-9.12-2`](#rfc7950-9.12-2) When the type is "union", the "type" statement (Section 7.4) MUST be present. (Section 9.12) | {gap}, no test | goyang accepts the violating module and Ze adds no check of its own; plan/post-release/features/spec-config-yang-rfc7950-structural-conformance.md |
| [`RFC7950-11-1`](#rfc7950-11-1) For any published change, a new "revision" statement (Section 7.1.9) MUST be included in front of the existing "revision" statements. If there are no existing "revision" statements, then one MUST be added to identify the new revision. Furthermore, any necessary changes MUST be applied to any metadata statements, including the "organization" and "contact" statements (Sections 7.1.7 and 7.1.8). Note that definitions contained in a module are available to be imported by any other module and are referenced in "import" statements via the module name. Thus, a module name MUST NOT be changed. Furthermore, the "namespace" statement MUST NOT be changed, since all XML elements are qualified by the namespace. Obsolete definitions MUST NOT be removed from published modules, since their identifiers may still be referenced by other modules. (§11) | {gap}, no test | no repository check reads the namespace or the revision history of the embedded modules; plan/post-release/engineering/spec-config-yang-authoring-checks.md |
| [`RFC7950-11-2`](#rfc7950-11-2) Otherwise, if the semantics of any previous definition are changed (i.e., if a non-editorial change is made to any definition other than those specifically allowed above), then this MUST be achieved by a new definition with a new identifier. (§11) | {gap}, no test | no repository check reads the namespace or the revision history of the embedded modules; plan/post-release/engineering/spec-config-yang-authoring-checks.md |
| [`RFC7950-11-3`](#rfc7950-11-3) In statements that have any data definition statements as substatements, those data definition substatements MUST NOT be reordered. (§11) | {gap}, no test | no repository check reads the namespace or the revision history of the embedded modules; plan/post-release/engineering/spec-config-yang-authoring-checks.md |
| [`RFC7950-7.21.5-2`](#rfc7950-7.21.5-2) If the XPath expression references any node that also has associated "when" statements, those "when" expressions MUST be evaluated first. There MUST NOT be any circular dependencies among "when" expressions. (§7.21.5) | {gap}, no test | walkTree evaluates no when, unique or choice; plan/release/fixes/spec-config-yang-when-unique-choice.md |
| [`RFC7950-12-1`](#rfc7950-12-1) A YANG version 1.1 module MUST NOT include a YANG version 1 submodule, and a YANG version 1 module MUST NOT include a YANG version 1.1 submodule. A YANG version 1 module or submodule MUST NOT import a YANG version 1.1 module by revision. (§12) | {gap}, no test | no Ze module declares yang-version and none is a submodule; plan/spec-config-yang-version-submodule.md |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC7950-9.6-1`](#rfc7950-9.6-1)

The enumeration built-in type represents values from a set of assigned names. (§9.6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-12, second pass (independent auditor) after 60a74fc04b, 600996fb77, 975428e1b3, 3f1bec74f0 and 84382339ce. SHIFTED only: the tagged units are byte-identical (gate-verified) and validateEnumeration is unchanged. Re-read: TestValidateTree_FamilyModeEnum and TestValidateTree_AddPathDirectionEnum supply router-id and session/asn/local, so no missing-mandatory error precedes errs[0]; the invalid name is refused ErrTypeEnum and every assigned name gives no error; radius auth-method and isis algorithm refuse an unassigned name with ErrTypeEnum and accept every defined one. Re-run green 2026-10-12. Verdict stands.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestISISAuthAlgorithmEnumAcceptsAll`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_isis_auth_algorithm_enum_test.go#L81) | unit/verify | not verified |
| negative | [`TestRadiusAuthMethodEnum`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_radius_auth_method_enum_test.go#L64) | unit/verify | mutant, verified |
| negative | [`TestValidateTree_AddPathDirectionEnum`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L617) | unit/verify | not verified |
| negative | [`TestValidateTree_FamilyModeEnum`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L551) | unit/verify | not verified |
| positive | [`TestISISAuthAlgorithmEnumAcceptsAll`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_isis_auth_algorithm_enum_test.go#L64) | unit/verify | not verified |
| positive | [`TestRadiusAuthMethodEnum`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_radius_auth_method_enum_test.go#L53) | unit/verify | mutant, verified |
| positive | [`TestValidateTree_AddPathDirectionEnum`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L616) | unit/verify | not verified |
| positive | [`TestValidateTree_FamilyModeEnum`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L550) | unit/verify | not verified |

### [`RFC7950-9.12-1`](#rfc7950-9.12-1)

The union built-in type represents a value that corresponds to one of its member types. (§9.12)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-12, second pass (independent auditor) after 60a74fc04b, 600996fb77, 975428e1b3, 3f1bec74f0 and 84382339ce. SHIFTED only: the tagged units are byte-identical (gate-verified) and validateUnion is unchanged. negative: "not-an-ip" matching no member refused with ErrTypeType; positive: values matching only the first, only the second and only the enum member each accepted, so a union check trying one member alone goes red. Records on validateUnion for all three units. Re-run green 2026-10-12. Verdict stands.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestValidateTree_UnionViolation`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L364) | unit/verify | mutant, verified |
| positive | [`TestRFC7950UnionAcceptsEveryMemberType`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_union_test.go#L32) | unit/verify | mutant, verified |
| positive | [`TestValidateTree_ValidConfig`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L44) | unit/verify | mutant, verified |

### [`RFC7950-7.6.5-1`](#rfc7950-7.6.5-1)

If "mandatory" is "true", the behavior of the constraint depends on the type of the leaf's closest ancestor node in the schema tree that is not a non-presence container (see Section 7.5.1): o If no such ancestor exists in the schema tree, the leaf MUST exist. (§7.6.5)

Records cover only part of this requirement: tested "the leaf MUST exist"; gap "If no such ancestor exists in the schema tree"; internal/component/config/validate_sections.go::ValidateCustomSections is the boundary: Tested covers a mandatory leaf whose ancestors are all non-presence containers, required whenever its top-level section is present in the config (bgp/router-id, bgp/session/asn/local, once the bgp section holds a peer or a group); Gap is the same leaf when the whole top-level section is absent, which Ze does not require, because its top-level sections are non-presence containers that stand for an enabled feature and requiring their leaves would refuse every config that omits bgp; owner-approved deviation, OWNER RULING 6 of 2026-10-12 (Thomas, "Like FRR/libyang (Recommended)"): mandatory leaves are checked only in sections present in the config, as libyang's LYD_VALIDATE_PRESENT ("Validate only modules whose data actually exist") does when FRR sets it in nb_candidate_validate_yang (lib/northbound.c) and yang_parse_data (lib/yang.c); Gap also holds bgp/router-id and bgp/session/asn/local absent at the bgp level while every BGP session carries the value itself or from its group, which bgpMandatoryFailures counts as present through EverySessionCarries: a second owner-approved deviation, ruling of 2026-10-12 (Thomas, "yes enforce", spec AC-2); that ruling binds only once a session exists: a bgp section with no peer and no group is accepted and does nothing, so EverySessionCarries counts both leaves as present there (Thomas, 2026-10-16, spec AC-2 RULING 7); a deviation is never counted conformant; plan/release/fixes/spec-config-yang-when-unique-choice.md; they do not verify the whole requirement.

Audit verdict: partial (the tests enforce only the declared tested scope; the whole requirement remains unmet), fresh. Re-judged 2026-12-30 (independent auditor, authored none of the change). Re-read RFC 7950 Section 7.6.5, all seven tagged covers, and all cited producers at HEAD. Tested "the leaf MUST exist". Gap "If no such ancestor exists in the schema tree". Producer internal/component/config/validate_sections.go::ValidateCustomSections. Since the prior audit, validateCustomSectionsSchema added network to validatedSections and skips ErrTypeMissing under isInstanceBGPMandatoryPath so bgpMandatoryFailures owns named-instance BGP mandatory checks without duplicates, and bgpMandatoryFailures now iterates BGPBlocks(tree) across top-level bgp and named network instances (requiring an explicit router-id on each named instance bgp block while keeping top-level bgp identical via ValidateTreeAllModules and EverySessionCarries). ValidateCustomSections and EverySessionCarries are unchanged. Tested scope holds: all four audit questions pass within Tested across TestRFC7950MandatoryWithNoQualifyingAncestor, TestRFC7950MandatoryRefusesBGPConfig, TestValidator_MandatoryField, and TestValidateTree_MandatoryMissing, asserting exact missing paths and set-command fixes in both polarities with verified mutant discrimination records. Gap stands: an absent top-level section is skipped (sectionData returns written=false and BGPBlocks yields no top-level block), and EverySessionCarries still excuses top-level bgp/router-id and bgp/session/asn/local when every session carries them or when bgp holds no peer and no group. Partial stands and earns zero whole-requirement credit.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950MandatoryRefusesBGPConfig`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_mandatory_bgp_test.go#L31) | unit/verify | mutant, verified |
| negative | [`TestValidateTree_MandatoryMissing`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L336) | unit/verify | mutant, verified |
| negative | [`TestValidator_MandatoryField`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L941) | unit/verify | mutant, verified |
| negative | [`TestRFC7950MandatoryWithNoQualifyingAncestor`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_mandatory_test.go#L69) | unit/verify | mutant, verified |
| positive | [`TestRFC7950MandatoryRefusesBGPConfig`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_mandatory_bgp_test.go#L32) | unit/verify | mutant, verified |
| positive | [`TestValidator_MandatoryField`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L940) | unit/verify | mutant, verified |
| positive | [`TestRFC7950MandatoryWithNoQualifyingAncestor`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_mandatory_test.go#L70) | unit/verify | mutant, verified |

### [`RFC7950-7.6.5-2`](#rfc7950-7.6.5-2)

Otherwise, if this ancestor is a case node, the leaf MUST exist if any node from the case exists in the data tree. (§7.6.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-20 (independent auditor, after 4bf9935e38 and 29419d46cf). Read at rfc/full/rfc7950.txt Section 7.6.5: "Otherwise, if this ancestor is a case node, the leaf MUST exist if any node from the case exists in the data tree." The row's {gap} is gone and the code now does it. walkTree resolves each data key through schemaChild, which descends through choice and case entries, so case data is type-checked and walked; requireMandatoryChildren handles a choice child by requireMandatoryInPresentCases, which runs requireMandatoryChildren over every case for which holdsData finds a node in the map holding the choice, and skips the rest. Shapes checked by probe (go test -overlay, nothing written to the tree): a mandatory leaf directly in a case; below non-presence containers a present case holds (walked through schemaChild, then requireMandatoryUnderAbsent); a non-presence container ABSENT inside a case that has another node present is still required (closest qualifying ancestor is the case); a presence container inside a case owes its leaf only when present; a case inside a nested choice (inner choice handled by the IsChoice branch of requireMandatoryChildren on the outer case); an implicit case: goyang's FixChoice wraps each shorthand node in a CaseEntry, so a shorthand container's mandatory leaf is checked against the container's own map and reported as wrap/shc/m, with no false error when supplied. goyang refuses a choice as shorthand of a choice, so that shape cannot be loaded. Negative TestRFC7950MandatoryRequiredWhenCaseExists asserts the exact missing path, the set command and that it is the only missing path for each of the three placements; positive TestRFC7950MandatoryNotRequiredForAbsentCase asserts zero errors with no case present and with each case complete. The .ci drives ze config validate over a gre tunnel with local ip and no remote ip and requires exit 1, the path interface/tunnel[gre0]/encapsulation/gre/remote/ip and the set command. Question 2 judged by my own mutants, not by the records: (A) requireMandatoryInPresentCases checks every case regardless of holdsData: positive goes red in all four subtests and the negative too; (B) it checks no case: negative goes red (leaf in case, leaf in nested case); (C) walkTree reverted to the pre-fix entry.Dir lookup: negative goes red (leaf below containers, empty container), and ze config validate over the .ci's config prints 'configuration valid' and exits 0, so the .ci discriminates the defect it names. The recorded revert breaks (panic in requireMandatoryInPresentCases; panic in schemaChild, which crashes ze at schema load) prove only that the units reach those producers; they are coarse, but they do not weaken this verdict because the mutants above show both polarities fail on the actual non-compliance in each direction. The .ci record is worth re-recording on the mutant route (for example the entry.Dir lookup in walkTree), since a crash at schema load turns every .ci red. Population: the case-scoped mandatory leaves in shipped modules are iface tunnel remote/ip (tunnel-v4/v6-endpoints) and vxlan vni; static and bfd hold mandatory choices (Section 7.9.4, not this row). One reading to note: an empty non-presence container written in a case (gre { }) counts as the case existing, which is the strict reading and fails closed. All tagged units green at HEAD; ./le rfc discriminate id RFC7950-7.6.5-2 lists three records, none stale or unproven.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950MandatoryRequiredWhenCaseExists`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_mandatory_case_test.go#L69) | unit/verify | mutant, verified |
| negative | [`iface-tunnel-invalid-gre-no-remote.ci`](https://github.com/ze-software/ze/blob/main/test/parse/iface-tunnel-invalid-gre-no-remote.ci#L16) | functional/verify | mutant, verified |
| positive | [`TestRFC7950MandatoryNotRequiredForAbsentCase`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_mandatory_case_test.go#L111) | unit/verify | mutant, verified |

### [`RFC7950-7.6.5-3`](#rfc7950-7.6.5-3)

Otherwise, the leaf MUST exist if the ancestor node exists in the data tree. (§7.6.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. RFC 7950 Section 7.6.5 requires the leaf when its closest qualifying ancestor exists. TestRFC7950MandatoryRequiredWhenAncestorExists isolates list and presence-container instances, requires the precise missing paths under non-presence containers, and shows both absent ancestors and supplied leaves pass. TestRFC7950MandatoryOutsideValidatedSections checks BFD is outside the full validation walk and asserts typed LoadConfig refusal naming both missing auth leaves, followed by acceptance of the complete auth container. The compiled schema still carries the presence and mandatory flags consumed by requireMandatoryChildren. The C3 revert records reach mandatoryFailures and fail by disabling it. The exact paths and positive controls supply the behavioral check.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950MandatoryOutsideValidatedSections`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_mandatory_sections_test.go#L33) | unit/verify | mutant, verified |
| negative | [`TestRFC7950MandatoryRequiredWhenAncestorExists`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_mandatory_test.go#L104) | unit/verify | mutant, verified |
| positive | [`TestRFC7950MandatoryOutsideValidatedSections`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_mandatory_sections_test.go#L34) | unit/verify | mutant, verified |
| positive | [`TestRFC7950MandatoryRequiredWhenAncestorExists`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_mandatory_test.go#L105) | unit/verify | mutant, verified |

### [`RFC7950-7.5.3-1`](#rfc7950-7.5.3-1)

All such constraints MUST evaluate to "true" for the data to be valid. (§7.5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-7.5.3-1, so there is no linked test.

### [`RFC7950-9.2.4-1`](#rfc7950-9.2.4-1)

If a range restriction is applied to a type that is already range-restricted, the new restriction MUST be equally limiting or more limiting, i.e., raising the lower bounds, reducing the upper bounds, removing explicit values or ranges, or splitting ranges into multiple ranges with intermediate gaps. (§9.2.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-9.2.4-1, so there is no linked test.

### [`RFC7950-9.4.5-1`](#rfc7950-9.4.5-1)

If the type has multiple "pattern" statements, the expressions are ANDed together, i.e., all such expressions have to match. (§9.4.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-9.4.5-1, so there is no linked test.

### [`RFC7950-x-1`](#rfc7950-x-1)

The "yang-version" statement specifies which version of the YANG language was used in developing the module. The statement's argument is a string. It MUST contain the value "1.1" for YANG modules defined based on this specification. (§7.1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-x-1, so there is no linked test.

### [`RFC7950-x-2`](#rfc7950-x-2)

An "enumeration" type may have new enums added, provided the old enums's values do not change. (§11)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-x-2, so there is no linked test.

### [`RFC7950-5.1-1`](#rfc7950-5.1-1)

Within a server, all module names MUST be unique. A module uses the "include" statement to list all its submodules. A module, or submodule belonging to that module, can reference definitions in the module and all submodules included by the module. A module or submodule uses the "import" statement to reference external modules. Statements in the module or submodule can reference definitions in the external module using the prefix specified in the "import" statement. For backward compatibility with YANG version 1, a submodule MAY use the "include" statement to reference other submodules within its module, but this is not necessary in YANG version 1.1. A submodule can reference any definition in the module it belongs to and in all submodules included by the module. A submodule MUST NOT include different revisions of other submodules than the revisions that its module includes. A module or submodule MUST NOT include submodules from other modules, and a submodule MUST NOT import its own module. The "import" and "include" statements are used to make definitions available from other modules: o For a module or submodule to reference definitions in an external module, the external module MUST be imported. o A module MUST include all its submodules. o A module, or submodule belonging to that module, MAY reference definitions in the module and all submodules included by the module. There MUST NOT be any circular chains of imports. For example, if module "a" imports module "b", "b" cannot import "a". When a definition in an external module is referenced, a locally defined prefix MUST be used, followed by a colon (":") and then the external identifier. (§5.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-5.1-1, so there is no linked test.

### [`RFC7950-5.3-1`](#rfc7950-5.3-1)

Namespace URIs MUST be chosen so they cannot collide with standard or other enterprise namespaces -- for example, by using the enterprise or organization name in the namespace. (Section 5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-5.3-1, so there is no linked test.

### [`RFC7950-5.5-1`](#rfc7950-5.5-1)

Scoped definitions MUST NOT shadow definitions at a higher scope. (§5.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-5.5-1, so there is no linked test.

### [`RFC7950-5.6.5-1`](#rfc7950-5.6.5-1)

A server MUST NOT implement more than one revision of a module. If a server implements a module A that imports a module B, and A uses any node from B in an "augment" or "path" statement that the server supports, then the server MUST implement a revision of module B that has these nodes defined. (§5.6.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-5.6.5-1, so there is no linked test.

### [`RFC7950-6.1.3-1`](#rfc7950-6.1.3-1)

The backslash MUST NOT be followed by any other character. (§6.1.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. The accepted module uses a double-quoted description containing all four legal escapes and must compile. The matched description with an invalid q escape must be refused with an escape diagnostic. Both still reach the lexer through Loader.AddModuleFromText. The assertion concerns whether the escape is admitted. The exact mutant rejects a legal escape and makes the valid-escapes subtest fail.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950ModuleLoadRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L67) | unit/verify | mutant, verified |
| positive | [`TestRFC7950ModuleLoadAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L117) | unit/verify | mutant, verified |

### [`RFC7950-6.2-1`](#rfc7950-6.2-1)

Implementations MUST support identifiers up to 64 characters in length and MAY support longer identifiers. (§6.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. The 64-character ASCII leaf must compile and remain discoverable in schema.ModuleRoot and Child under its exact full identifier, which catches a compiler that truncates accepted names. RFC 7950 permits identifiers longer than 64, so this test correctly makes no refusal claim. Truncating names to 63 characters makes the exact linked-name assertion fail.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC7950ModuleLoadAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L119) | unit/verify | mutant, verified |

### [`RFC7950-6.2.1-1`](#rfc7950-6.2.1-1)

All identifiers defined in a namespace MUST be unique. o All module and submodule names share the same global module identifier namespace. o All extension names defined in a module and its submodules share the same extension identifier namespace. o All feature names defined in a module and its submodules share the same feature identifier namespace. o All identity names defined in a module and its submodules share the same identity identifier namespace. o All derived type names defined within a parent node or at the top level of the module or its submodules share the same type identifier namespace. This namespace is scoped to all descendant nodes of the parent node or module. This means that any descendant node may use that typedef, and it MUST NOT define a typedef with the same name. o All grouping names defined within a parent node or at the top level of the module or its submodules share the same grouping identifier namespace. This namespace is scoped to all descendant nodes of the parent node or module. This means that any descendant node may use that grouping, and it MUST NOT define a grouping with the same name. (§6.2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-6.2.1-1, so there is no linked test.

### [`RFC7950-6.3.1-1`](#rfc7950-6.3.1-1)

When an imported extension is used, the extension's keyword MUST be qualified using the prefix with which the extension's module was imported. If an extension is used in the module where it is defined, the extension's keyword MUST be qualified with the prefix of this module. The processing of extensions depends on whether support for those extensions is claimed for a given YANG parser or the tool set in which it is embedded. An unsupported extension appearing in a YANG module as an unknown-statement (see Section 14) MAY be ignored in its entirety. Any supported extension MUST be processed in accordance with the specification governing that extension. (§6.3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-6.3.1-1, so there is no linked test.

### [`RFC7950-6.4-1`](#rfc7950-6.4-1)

An implementation is not required to implement an XPath interpreter but MUST ensure that the requirements encoded in the data model are enforced. (Section 6.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-6.4-1, so there is no linked test.

### [`RFC7950-6.4-2`](#rfc7950-6.4-2)

The XPath expressions MUST be syntactically correct, and all prefixes used MUST be present in the XPath context (see Section 6.4.1). (§6.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-6.4-2, so there is no linked test.

### [`RFC7950-6.5-1`](#rfc7950-6.5-1)

References to identifiers defined in external modules MUST be qualified with appropriate prefixes, and references to identifiers defined in the current module and its submodules MAY use a prefix. (§6.5)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), fresh. The tagged positive resolves the external typedef through its import prefix and also resolves a bare local typedef. The negative drops the external typedef prefix and expects an unknown-type diagnostic. These assertions cover type resolution. Section 6.5 requires the appropriate prefixes on schema node identifiers, which are paths. A resolver that misroutes an unprefixed augment path across modules leaves both tagged tests green. Cover a prefixed external augment and a matched unprefixed target with no local node, and verify that a local unprefixed target remains legal. The targeted mutant confirms only the prefixed typedef case.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950ModuleLoadRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L70) | unit/verify | mutant, verified |
| positive | [`TestRFC7950ModuleLoadAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L124) | unit/verify | mutant, verified |

### [`RFC7950-7.1.4-1`](#rfc7950-7.1.4-1)

If there is a conflict, i.e., two different modules that both have defined the same prefix are imported, at least one of them MUST be imported with a different prefix. All prefixes, including the prefix for the module itself, MUST be unique within the module or submodule. (§7.1.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-7.1.4-1, so there is no linked test.

### [`RFC7950-7.3-1`](#rfc7950-7.3-1)

The "typedef" statement's argument is an identifier that is the name of the type to be defined and MUST be followed by a block of substatements that holds detailed typedef information. The name of the type MUST NOT be one of the YANG built-in types. If the typedef is defined at the top level of a YANG module or submodule, the name of the type to be defined MUST be unique within the module. (§7.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-7.3-1, so there is no linked test.

### [`RFC7950-7.3.4-1`](#rfc7950-7.3.4-1)

The value of the "default" statement MUST be valid according to the type specified in the "type" statement. If the base type has a default value and the new derived type does not specify a new default value, the base type's default value is also the default value of the new derived type. If the type's default value is not valid according to the new restrictions specified in a derived type or leaf definition, the derived type or leaf definition MUST specify a new default value compatible with the restrictions. (§7.3.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. all three sentences, both polarities, isolated by one-statement twins: (1) typedef default in/out of its own range (old pair, records on validateLeafDefaults); (2) a leaf of the typedef with no default carries 5, a narrowing leaf or typedef giving a new default carries 7/8 with no error (record on yangToLeaf); (3) a leaf and a typedef narrowing 1..10 to 6..10 with no new default each refused naming "5" (record on validateTypedefDefault).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950DerivedTypeMustReplaceAnInvalidatedDefault`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_clauses_test.go#L60) | unit/verify | mutant, verified |
| negative | [`TestRFC7950DefaultInvalidForType`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_test.go#L48) | unit/verify | mutant, verified |
| positive | [`TestRFC7950DerivedTypeInheritsOrReplacesTheDefault`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_clauses_test.go#L41) | unit/verify | mutant, verified |
| positive | [`TestRFC7950DefaultValidForType`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_test.go#L33) | unit/verify | mutant, verified |

### [`RFC7950-7.6.1-1`](#rfc7950-7.6.1-1)

The usage of the default value depends on the leaf's closest ancestor node in the schema tree that is not a non-presence container (see Section 7.5.1): o If no such ancestor exists in the schema tree, the default value MUST be used. (§7.6.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Both halves of the no-ancestor branch are now tagged: TestRFC7950LeafDefaultUsedWhenAbsent (top-level leaf gets its default) and TestApplyDefaults_NonPresenceContainer (a leaf whose only ancestor is a non-presence container absent from the data: ApplyDefaults creates the container and fills 90/120, both values asserted). Negative TestRFC7950LeafDefaultNotUsedWhenSet (a set value keeps its value) is valid. Observed-red records: applyChildDefault for both RFC units, applyContainerDefault for the non-presence unit.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950LeafDefaultNotUsedWhenSet`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_leaf_default_test.go#L42) | unit/verify | mutant, verified |
| positive | [`TestRFC7950LeafDefaultUsedWhenAbsent`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_leaf_default_test.go#L14) | unit/verify | mutant, verified |
| positive | [`TestApplyDefaults_NonPresenceContainer`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_schema_defaults_test.go#L38) | unit/verify | mutant, verified |

### [`RFC7950-7.6.1-2`](#rfc7950-7.6.1-2)

Otherwise, if this ancestor is a case node, the default value MUST be used if any node from the case exists in the data tree or the case node is the choice's default case, and if no nodes from any other case exist in the data tree. (§7.6.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. RFC 7950 Section 7.6.1 requires a case's leaf defaults when that case alone has data, or when no case has data and the choice names it as default. TestRFC7950CaseDefaultsFollowTheCaseInEffect checks the actual default values in both populated cases, the default case's leaf and nested non-presence container, and a populated list entry. TestRFC7950CaseDefaultsIgnoredOutsideTheCaseInEffect independently checks data in another case, conflicting populated cases, an empty non-default case, an empty choice without a default, and the list-entry boundary. Its final exact-map assertion now exercises a real cross-module augment through the compiler and the same schema converter used by the config parser. ApplyDefaults uses choiceMembers.skipsDefaults and compiled CaseInEffect. The recorded nil-data and inverted-predicate mutations distinguish loss of active defaults from insertion into inactive cases.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950CaseDefaultsIgnoredOutsideTheCaseInEffect`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_case_defaults_test.go#L111) | unit/verify | mutant, verified |
| positive | [`TestRFC7950CaseDefaultsFollowTheCaseInEffect`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_case_defaults_test.go#L69) | unit/verify | mutant, verified |

### [`RFC7950-7.6.1-3`](#rfc7950-7.6.1-3)

Otherwise, the default value MUST be used if the ancestor node exists in the data tree. (§7.6.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. §7.6.1 third branch, both polarities on one isolated unit (own schema build and map per subtest). Positive: an existing presence container and an existing list entry each receive their child leaf's default through ApplyDefaults. Negative: with both ancestors absent ApplyDefaults creates neither and the map stays empty. Records: positive on applyContainerDefault (revert); negative on the targeted mutant 'c.Presence' -> 'false' (a presence container treated as non-presence), observed red on the ancestor-absent subtest, so the negative discriminates the rule rather than a panic.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950LeafDefaultFollowsItsAncestor`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_leaf_default_test.go#L70) | unit/verify | mutant, verified |
| positive | [`TestRFC7950LeafDefaultFollowsItsAncestor`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_leaf_default_test.go#L69) | unit/verify | mutant, verified |

### [`RFC7950-7.6.1-4`](#rfc7950-7.6.1-4)

In these cases, the default value is said to be in use. Note that if the leaf or any of its ancestors has a "when" condition or "if-feature" expression that evaluates to "false", then the default value is not in use. When the default value is in use, the server MUST operationally behave as if the leaf was present in the data tree with the default value as its value. (§7.6.1)

Audit verdict: unimplemented (no code path enforces the requirement), fresh. Re-judged 2026-10-20 (independent judge, after 7f34543a08). Section 7.6.1: "Note that if the leaf or any of its ancestors has a \"when\" condition or \"if-feature\" expression that evaluates to \"false\", then the default value is not in use." ApplyDefaults changed only to skip children whose case is not in effect (choiceMembers.skipsDefaults -> yang.CaseInEffect); it still evaluates no when and no if-feature, so a default under a false when stays in use. The {gap} annotation remains accurate. Owned by plan/pre-release/spec-config-yang-when-unique-choice.md.

No test carries RFC7950-7.6.1-4, so there is no linked test.

### [`RFC7950-7.6.3-1`](#rfc7950-7.6.3-1)

The "type" statement, which MUST be present, takes as an argument the name of an existing built-in or derived type. (Section 7.6.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. The loader twin with a missing leaf type must name the type fault and the twin containing a valid built-in type must compile. TestRFC7950LeafTypeMustNameAnExistingType separately accepts a local and an imported typedef and refuses an unknown type by name. These inputs isolate both presence and lookup of the type statement. The leaf-with-type subtest fails when emission refuses a declared built-in string type.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950LeafTypeMustNameAnExistingType`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_clauses_test.go#L39) | unit/verify | mutant, verified |
| negative | [`TestRFC7950ModuleLoadRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L76) | unit/verify | mutant, verified |
| positive | [`TestRFC7950LeafTypeMustNameAnExistingType`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_clauses_test.go#L40) | unit/verify | mutant, verified |
| positive | [`TestRFC7950ModuleLoadAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L131) | unit/verify | mutant, verified |

### [`RFC7950-7.6.4-2`](#rfc7950-7.6.4-2)

The value of the "default" statement MUST be valid according to the type specified in the leaf's "type" statement. The "default" statement MUST NOT be present on nodes where "mandatory" is "true". The definition of the default value MUST NOT be marked with an "if-feature" statement. (§7.6.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. all three sentences, both polarities: (1) default valid for the type and (2) no default beside mandatory true, by TestRFC7950DefaultInvalidForType/ValidForType on validateLeafDefaults; (3) if-feature on the default's definition, for an enum named directly (TestRFC7950DefaultNotAnIfFeatureEnum) and through a union member enumeration, a bits type and a typedef chain (TestRFC7950DefaultNotAnIfFeatureMemberBitOrTypedef: x / 'b1 b2' / x refused naming the if-feature, y / 'b1' / y load). The union branch was a D-8 defect fixed here: validateDefaultNotIfFeature now follows the first member type that accepts the default (Section 9.12 order); red observed before the fix. Records on validateDefaultNotIfFeature and validateLeafDefaults.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950DefaultNotAnIfFeatureEnum`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_clauses_test.go#L75) | unit/verify | mutant, verified |
| negative | [`TestRFC7950DefaultNotAnIfFeatureMemberBitOrTypedef`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_clauses_test.go#L93) | unit/verify | mutant, verified |
| negative | [`TestRFC7950DefaultInvalidForType`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_test.go#L49) | unit/verify | mutant, verified |
| positive | [`TestRFC7950DefaultNotAnIfFeatureEnum`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_clauses_test.go#L76) | unit/verify | mutant, verified |
| positive | [`TestRFC7950DefaultNotAnIfFeatureMemberBitOrTypedef`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_clauses_test.go#L94) | unit/verify | mutant, verified |
| positive | [`TestRFC7950DefaultValidForType`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_test.go#L34) | unit/verify | mutant, verified |

### [`RFC7950-7.7-1`](#rfc7950-7.7-1)

In configuration data, the values in a leaf-list MUST be unique. The definitions of the default values MUST NOT be marked with an "if-feature" statement. Conceptually, the values in the data tree MUST be in the canonical form (see Section 9.1). (§7.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-7.7-1, so there is no linked test.

### [`RFC7950-7.7.2-1`](#rfc7950-7.7.2-1)

The usage of the default values depends on the leaf-list's closest ancestor node in the schema tree that is not a non-presence container (see Section 7.5.1): o If no such ancestor exists in the schema tree, the default values MUST be used. o Otherwise, if this ancestor is a case node, the default values MUST be used if any node from the case exists in the data tree or the case node is the choice's default case, and if no nodes from any other case exist in the data tree. o Otherwise, the default values MUST be used if the ancestor node exists in the data tree. In these cases, the default values are said to be in use. Note that if the leaf-list or any of its ancestors has a "when" condition or "if-feature" expression that evaluates to "false", then the default values are not in use. When the default values are in use, the server MUST operationally behave as if the leaf-list was present in the data tree with the default values as its values. (§7.7.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-7.7.2-1, so there is no linked test.

### [`RFC7950-7.7.4-1`](#rfc7950-7.7.4-1)

The value of the "default" statement MUST be valid according to the type specified in the leaf-list's "type" statement. The "default" statement MUST NOT be present on nodes where "min-elements" has a value greater than or equal to one. (§7.7.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. (a) forbidden: a leaf-list default invalid for its type loading; a leaf-list default beside min-elements >= 1 loading. (b) TestRFC7950DefaultInvalidForType: leaf-list range 1..10 default 30 requires an error containing `default "30" is not valid for type uint8`, and leaf-list min-elements 1 default 1 requires "min-elements 1 is invalid"; positive TestRFC7950DefaultValidForType: leaf-list default 3 inside 1..10 with no min-elements, assert.NoError. min-elements above 1 is not cased separately; 1 is the boundary.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950DefaultInvalidForType`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_test.go#L50) | unit/verify | mutant, verified |
| positive | [`TestRFC7950DefaultValidForType`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_defaults_test.go#L35) | unit/verify | mutant, verified |

### [`RFC7950-7.7.5-1`](#rfc7950-7.7.5-1)

A valid leaf-list or list MUST have at least min-elements entries. (Section 7.7.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. (a) forbidden: accepting a leaf-list or list with fewer entries than min-elements. (b) TestRFC7950MinElementsViolated: leaf-list with 1 of min 2, absent leaf-list with min 1, and list with 1 of min 2 each require.Len 1 and Contains "too few entries: N (minimum M)"; TestRFC7950MinElementsMet: leaf-list at exactly min 2 and list of 2 above min 1 assert.Empty.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950MinElementsViolated`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_test.go#L67) | unit/verify | mutant, verified |
| positive | [`TestRFC7950MinElementsMet`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_test.go#L48) | unit/verify | mutant, verified |

### [`RFC7950-7.8.2-1`](#rfc7950-7.8.2-1)

The "key" statement, which MUST be present if the list represents configuration and MAY be present otherwise, takes as an argument a string that specifies a space-separated list of one or more leaf identifiers of this list. A leaf identifier MUST NOT appear more than once in the key. Each such leaf identifier MUST refer to a child leaf of the list. The leafs can be defined directly in substatements to the list or in groupings used in the list. The combined values of all the leafs specified in the key are used to uniquely identify a list entry. All key leafs MUST be given values when a list entry is created. Thus, any default values in the key leafs or their types are ignored. Any "mandatory" statements in the key leafs are ignored. A leaf that is part of the key can be of any built-in or derived type. All key leafs in a list MUST have the same value for their "config" as the list itself. (§7.8.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-7.8.2-1, so there is no linked test.

### [`RFC7950-7.8.3-1`](#rfc7950-7.8.3-1)

The "unique" statement is used to put constraints on valid list entries. It takes as an argument a string that contains a space- separated list of schema node identifiers, which MUST be given in the descendant form (see the rule "descendant-schema-nodeid" in Section 14). Each such schema node identifier MUST refer to a leaf. If one of the referenced leafs represents configuration data, then all of the referenced leafs MUST represent configuration data. The "unique" constraint specifies that the combined values of all the leaf instances specified in the argument string, including leafs with default values, MUST be unique within all list entry instances in which all referenced leafs exist or have default values. (§7.8.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-7.8.3-1, so there is no linked test.

### [`RFC7950-7.9.2-1`](#rfc7950-7.9.2-1)

The identifiers of all these child nodes MUST be unique within all cases in a choice. (§7.9.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-7.9.2-1, so there is no linked test.

### [`RFC7950-7.9.3-1`](#rfc7950-7.9.3-1)

The "default" statement MUST NOT be present on choices where "mandatory" is "true". The default case is only important when considering the "default" statements of nodes under the cases (i.e., default values of leafs and leaf-lists, and default cases of nested choices). The default values and nested default cases under the default case are used if none of the nodes under any of the cases are present. There MUST NOT be any mandatory nodes (Section 3) directly under the default case. (§7.9.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-7.9.3-1, so there is no linked test.

### [`RFC7950-7.9.4-1`](#rfc7950-7.9.4-1)

If "mandatory" is "true", at least one node from exactly one of the choice's case branches MUST exist. (Section 7.9.4)

Records cover only part of this requirement: tested "at least one node from"; gap "exactly one of the choice's case branches"; internal/component/config/yang/validator_mandatory.go::mandatoryPresent is the boundary: Tested covers a mandatory choice reported missing when no data node of any of its cases exists, and satisfied by a node of one case, nested choices included; Gap is data holding nodes from two cases of one choice, which mandatoryPresent accepts at the first case node it finds, and no other check compares the cases; plan/release/fixes/spec-config-yang-when-unique-choice.md; they do not verify the whole requirement.

Audit verdict: partial (the tests enforce only the declared tested scope; the whole requirement remains unmet), fresh. Rejudged against RFC 7950 Section 7.9.4. Tested "at least one node from". Gap "exactly one of the choice's case branches". Producer internal/component/config/yang/validator_mandatory.go::mandatoryPresent. TestMandatoryChoiceSatisfiedByACaseNode identifies the absent choice at wrap/kind and independently supplies a concrete nested-case leaf as a positive control. Its additional empty non-presence container case is less discriminating than the concrete leaf. The C3 reverts reach mandatoryPresent. The compiled check still asks whether any branch has data, and its following per-case mandatory walk does not refuse multiple populated branches. The declared exclusivity gap remains open and the row earns no whole-requirement credit.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestMandatoryChoiceSatisfiedByACaseNode`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_mandatory_test.go#L150) | unit/verify | mutant, verified |
| positive | [`TestMandatoryChoiceSatisfiedByACaseNode`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_mandatory_test.go#L151) | unit/verify | mutant, verified |

### [`RFC7950-7.12-1`](#rfc7950-7.12-1)

A grouping MUST NOT reference itself, neither directly nor indirectly through a chain of other groupings. If the grouping is defined at the top level of a YANG module or submodule, the grouping's identifier MUST be unique within the module. (§7.12)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-7.12-1, so there is no linked test.

### [`RFC7950-7.14.2-1`](#rfc7950-7.14.2-1)

If a leaf in the input tree has a "mandatory" statement with the value "true", the leaf MUST be present in an RPC invocation. If a leaf in the input tree has a default value, the server MUST use this value in the same cases as those described in Section 7.6.1. In these cases, the server MUST operationally behave as if the leaf was present in the RPC invocation with the default value as its value. If a leaf-list in the input tree has one or more default values, the server MUST use these values in the same cases as those described in Section 7.7.2. In these cases, the server MUST operationally behave as if the leaf-list was present in the RPC invocation with the default values as its values. Since the input tree is not part of any datastore, all "config" statements for nodes in the input tree are ignored. If any node has a "when" statement that would evaluate to "false", then this node MUST NOT be present in the input tree. (§7.14.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-7.14.2-1, so there is no linked test.

### [`RFC7950-7.14.3-1`](#rfc7950-7.14.3-1)

If a leaf in the output tree has a "mandatory" statement with the value "true", the leaf MUST be present in an RPC reply. If a leaf in the output tree has a default value, the client MUST use this value in the same cases as those described in Section 7.6.1. In these cases, the client MUST operationally behave as if the leaf was present in the RPC reply with the default value as its value. If a leaf-list in the output tree has one or more default values, the client MUST use these values in the same cases as those described in Section 7.7.2. In these cases, the client MUST operationally behave as if the leaf-list was present in the RPC reply with the default values as its values. Since the output tree is not part of any datastore, all "config" statements for nodes in the output tree are ignored. If any node has a "when" statement that would evaluate to "false", then this node MUST NOT be present in the output tree. (§7.14.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-7.14.3-1, so there is no linked test.

### [`RFC7950-7.15-1`](#rfc7950-7.15-1)

An action MUST NOT be defined within an rpc, another action, or a notification, i.e., an action node MUST NOT have an rpc, action, or a notification node as one of its ancestors in the schema tree. For example, this means that it is an error if a grouping that contains an action somewhere in its node hierarchy is used in a notification definition. An action MUST NOT have any ancestor node that is a list node without a "key" statement. (§7.15)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-7.15-1, so there is no linked test.

### [`RFC7950-7.16-1`](#rfc7950-7.16-1)

A notification MUST NOT be defined within an rpc, action, or another notification, i.e., a notification node MUST NOT have an rpc, action, or a notification node as one of its ancestors in the schema tree. For example, this means that it is an error if a grouping that contains a notification somewhere in its node hierarchy is used in an rpc definition. A notification MUST NOT have any ancestor node that is a list node without a "key" statement. Since a notification cannot be defined in a "case" statement, it is an error if a grouping that contains a notification at the top of its node hierarchy is used in a case definition. If a leaf in the notification tree has a "mandatory" statement with the value "true", the leaf MUST be present in a notification instance. If a leaf in the notification tree has a default value, the client MUST use this value in the same cases as those described in Section 7.6.1. In these cases, the client MUST operationally behave as if the leaf was present in the notification instance with the default value as its value. If a leaf-list in the notification tree has one or more default values, the client MUST use these values in the same cases as those described in Section 7.7.2. In these cases, the client MUST operationally behave as if the leaf-list was present in the notification instance with the default values as its values. (§7.16)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-7.16-1, so there is no linked test.

### [`RFC7950-7.17-1`](#rfc7950-7.17-1)

The target node MUST be either a container, list, choice, case, input, output, or notification node. It is augmented with the nodes defined in the substatements that follow the "augment" statement. The argument string is a schema node identifier (see Section 6.5). If the "augment" statement is on the top level in a module or submodule, the absolute form (defined by the rule "absolute-schema-nodeid" in Section 14) of a schema node identifier MUST be used. If the "augment" statement is a substatement to the "uses" statement, the descendant form (defined by the rule "descendant-schema-nodeid" in Section 14) MUST be used. If the target node is a container, list, case, input, output, or notification node, the "container", "leaf", "list", "leaf-list", "uses", and "choice" statements can be used within the "augment" statement. If the target node is a container or list node, the "action" and "notification" statements can be used within the "augment" statement. If the target node is a choice node, the "case" statement or a shorthand "case" statement (see Section 7.9.2) can be used within the "augment" statement. The "augment" statement MUST NOT add multiple nodes with the same name from the same module to the target node. If the augmentation adds mandatory nodes (see Section 3) that represent configuration to a target node in another module, the augmentation MUST be made conditional with a "when" statement. (§7.17)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-7.17-1, so there is no linked test.

### [`RFC7950-7.18.2-1`](#rfc7950-7.18.2-1)

If a prefix is present on the base name, it refers to an identity defined in the module that was imported with that prefix, or the local module if the prefix matches the local module's prefix. Otherwise, an identity with the matching name MUST be defined in the current module or an included submodule. An identity MUST NOT reference itself, neither directly nor indirectly through a chain of other identities. (§7.18.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-7.18.2-1, so there is no linked test.

### [`RFC7950-7.19-1`](#rfc7950-7.19-1)

Syntactically, the substatements MUST be YANG statements, including extensions defined using "extension" statements. YANG statements in extensions MUST follow the syntactical rules in Section 14. (§7.19)

Audit verdict: enforced (the tests do what the requirement demands), fresh. The declaration tests reject an unrecognized bare substatement and accept legal declaration substatements. The extension-usage tests then isolate the known keyword rule, arguments, URI and path grammar, repeated singleton and required children, required blocks, and the alternative statement forms of Section 14. A legal extension used inside an extension and matched legal ordinary statements compile. The compiler runs moduleExtensionSubstatementErrors through moduleStructureErrors. Refusing a legal description on an extension declaration makes the tagged extension case fail.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950ExtensionSubstatementCardinality`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_extension_grammar_test.go#L43) | unit/verify | mutant, verified |
| negative | [`TestRFC7950ExtensionSubstatementContextForms`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_extension_grammar_test.go#L87) | unit/verify | mutant, verified |
| negative | [`TestRFC7950ExtensionSubstatementRequiredStatementsAndBlocks`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_extension_grammar_test.go#L62) | unit/verify | mutant, verified |
| negative | [`TestRFC7950ExtensionSubstatementURIAndPathArguments`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_extension_grammar_test.go#L21) | unit/verify | mutant, verified |
| negative | [`TestRFC7950ExtensionUsageSubstatementsAreYANGStatements`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L35) | unit/verify | mutant, verified |
| negative | [`TestRFC7950ModuleLoadRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L83) | unit/verify | mutant, verified |
| positive | [`TestRFC7950ExtensionSubstatementCardinality`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_extension_grammar_test.go#L44) | unit/verify | mutant, verified |
| positive | [`TestRFC7950ExtensionSubstatementContextForms`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_extension_grammar_test.go#L88) | unit/verify | mutant, verified |
| positive | [`TestRFC7950ExtensionSubstatementRequiredStatementsAndBlocks`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_extension_grammar_test.go#L63) | unit/verify | mutant, verified |
| positive | [`TestRFC7950ExtensionSubstatementURIAndPathArguments`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_extension_grammar_test.go#L22) | unit/verify | mutant, verified |
| positive | [`TestRFC7950ExtensionUsageSubstatementsAreYANGStatements`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L36) | unit/verify | mutant, verified |
| positive | [`TestRFC7950ModuleLoadAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L139) | unit/verify | mutant, verified |

### [`RFC7950-7.20.1-1`](#rfc7950-7.20.1-1)

A feature MUST NOT reference itself, neither directly nor indirectly through a chain of other features. In order for a server to support a feature that is dependent on any other features (i.e., the feature has one or more "if-feature" substatements), the server MUST also support all the dependent features. (§7.20.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-7.20.1-1, so there is no linked test.

### [`RFC7950-7.20.2-1`](#rfc7950-7.20.2-1)

If a prefix is present on a feature name in the boolean expression, the prefixed name refers to a feature defined in the module that was imported with that prefix, or the local module if the prefix matches the local module's prefix. Otherwise, a feature with the matching name MUST be defined in the current module or an included submodule. A leaf that is a list key MUST NOT have any "if-feature" statements. (§7.20.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-7.20.2-1, so there is no linked test.

### [`RFC7950-7.20.3-1`](#rfc7950-7.20.3-1)

This means that deviations MUST never be part of a published standard, since they are the mechanism for learning how implementations vary from the standards. Server deviations are strongly discouraged and MUST only be used as a last resort. Telling the application how a server fails to follow a standard is no substitute for implementing the standard correctly. A server that deviates from a module is not fully compliant with the module. However, in some cases, a particular device may not have the hardware or software ability to support parts of a standard module. When this occurs, the server makes a choice to either treat attempts to configure unsupported parts of the module as an error that is reported back to the unsuspecting application or ignore those incoming requests. Neither choice is acceptable. Instead, YANG allows servers to document portions of a base module that are not supported, or that are supported but with different syntax, by using the "deviation" statement. After applying all deviations announced by a server, in any order, the resulting data model MUST still be valid. (§7.20.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-7.20.3-1, so there is no linked test.

### [`RFC7950-7.20.3.2-1`](#rfc7950-7.20.3.2-1)

The argument "add" adds properties to the target node. The properties to add are identified by substatements to the "deviate" statement. If a property can only appear once, the property MUST NOT exist in the target node. The argument "replace" replaces properties of the target node. The properties to replace are identified by substatements to the "deviate" statement. The properties to replace MUST exist in the target node. The argument "delete" deletes properties from the target node. The properties to delete are identified by substatements to the "delete" statement. The substatement's keyword MUST match a corresponding keyword in the target node, and the argument's string MUST be equal to the corresponding keyword's argument string in the target node. (§7.20.3.2)

Records cover only part of this requirement: tested "If a property can only appear once, the property MUST NOT exist in the target node."; gap "The properties to replace MUST exist in the target node."; vendor/github.com/openconfig/goyang/pkg/yang/entry.go::Entry.ApplyDeviate is the boundary reached by Loader.Resolve: the tagged tests exercise add of built-in singleton config, mandatory, units, leaf default and list bounds, with explicit false, empty, zero and unbounded values. The remaining replace-presence and delete keyword/value matching clauses, and extension-defined deviations, are not claimed; plan/post-release/features/spec-config-yang-deviation.md; they do not verify the whole requirement.

Audit verdict: partial (the tests enforce only the declared tested scope; the whole requirement remains unmet), fresh. Tested: "If a property can only appear once, the property MUST NOT exist in the target node." Gap: "The properties to replace MUST exist in the target node." Producer: vendor/github.com/openconfig/goyang/pkg/yang/entry.go::Entry.ApplyDeviate. The tagged negative test requires Loader.Resolve to refuse an explicitly present built-in config, mandatory, units, leaf default, min-elements or max-elements property, including explicit false, empty, zero and unbounded values. The tagged positive test requires acceptance of the corresponding absent property and its exact specified effective value. The hand-written negative break bypasses only checkDeviationAdd while retaining assignments; its config, mandatory, units and bound cases must fail on erroneous acceptance, while the separate existing-default guard may still refuse defaults. The hand-written positive break omits deviation application and must fail on the exact missing effective values. Neither break adds a parsing error or a test-only failure. This is bounded singleton-add evidence, not whole-row enforcement: replace-presence, delete keyword/value matching, extension-defined deviations and complete deviation-order validity remain unmet or unproven.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLoaderDeviateAddExistingSingletonProperty`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_uses_deviation_test.go#L192) | unit/verify | mutant, verified |
| positive | [`TestLoaderDeviateAddMissingSingletonProperty`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_uses_deviation_test.go#L211) | unit/verify | mutant, verified |

### [`RFC7950-7.21.2-1`](#rfc7950-7.21.2-1)

If a definition is "current", it MUST NOT reference a "deprecated" or "obsolete" definition within the same module. If a definition is "deprecated", it MUST NOT reference an "obsolete" definition within the same module. (§7.21.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-7.21.2-1, so there is no linked test.

### [`RFC7950-7.21.5-1`](#rfc7950-7.21.5-1)

A leaf that is a list key MUST NOT have a "when" statement. If a key leaf is defined in a grouping that is used in a list, the "uses" statement MUST NOT have a "when" statement. (§7.21.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-7.21.5-1, so there is no linked test.

### [`RFC7950-8.1-1`](#rfc7950-8.1-1)

These constraints are enforced in different ways, depending on what type of data the statement defines. o If the constraint is defined on configuration data, it MUST be true in a valid configuration data tree. o If the constraint is defined on state data, it MUST be true in a valid state data tree. o If the constraint is defined on notification content, it MUST be true in any notification data tree. o If the constraint is defined on RPC or action input parameters, it MUST be true in an invocation of the RPC or action operation. o If the constraint is defined on RPC or action output parameters, it MUST be true in the RPC or action reply. (§8.1)

Audit verdict: unimplemented (no code path enforces the requirement), fresh. Re-judged 2026-12-30 (independent auditor, authored none of the change). Re-read RFC 7950 Section 8.1 and internal/component/config/yang/validator.go::walkTree at HEAD. Commit f8b66d9f3b only updated the unknown-key skip comment in walkTree (and removed ValidateContainer). Searching validator*.go, validate_sections.go, cli/validator.go, and cli/editor_commit.go confirms walkTree still evaluates no when, unique, must, if-feature, or choice exclusivity constraints, so valid data trees are not checked against every applicable YANG constraint. No tests are tagged. The gap stays with plan/release/fixes/spec-config-yang-when-unique-choice.md. Unimplemented stands.

No test carries RFC7950-8.1-1, so there is no linked test.

### [`RFC7950-8.1-3`](#rfc7950-8.1-3)

All leaf data values MUST match the type constraints for the leaf, including those defined in the type's "range", "length", and "pattern" properties. (§8.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-12, second pass (independent auditor) after 60a74fc04b, 600996fb77, 975428e1b3, 3f1bec74f0 and 84382339ce. SHIFTED only: the tagged units are byte-identical (gate-verified). range: receive-hold-time 2 and port 0 refused ErrTypeRange, 1 and 2 refused and 0, 3, 180, 65535 accepted; pattern: router-id not-an-ip refused ErrTypePattern at errs[0] with session/asn/local supplied so no missing-mandatory error comes first, 192.0.2.1 accepted; length: a 256-char isis hostname refused ErrTypeLength and a within-length one raises no length error. The validateString record on TestValidateTree_PatternViolation is current again (no stale record). Base-type conformance is carried by the Section 9 rows. Re-run green 2026-10-12. Verdict stands.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestValidateTree_LengthViolation`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L415) | unit/verify | mutant, verified |
| negative | [`TestValidateTree_PatternViolation`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L314) | unit/verify | mutant, verified |
| negative | [`TestValidateTree_RangeViolation`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L173) | unit/verify | mutant, verified |
| negative | [`TestValidator_HoldTimeRange`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L898) | unit/verify | mutant, verified |
| negative | [`TestValidator_ValidatePattern`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L849) | unit/verify | mutant, verified |
| positive | [`TestValidator_HoldTimeRange`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L897) | unit/verify | mutant, verified |
| positive | [`TestValidator_ValidatePattern`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_validator_yang_test.go#L848) | unit/verify | mutant, verified |

### [`RFC7950-8.1-4`](#rfc7950-8.1-4)

All key leafs MUST be present for all list entries. o Nodes MUST be present for at most one case branch in all choices. o There MUST be no nodes tagged with "if-feature" present if the "if-feature" expression evaluates to "false" in the server. o There MUST be no nodes tagged with "when" present if the "when" condition evaluates to "false" in the data tree. The following properties are true in a valid data tree: o All "must" constraints MUST evaluate to "true". o All referential integrity constraints defined via the "path" statement MUST be satisfied. o All "unique" constraints on lists MUST be satisfied. o The "mandatory" constraint is enforced for leafs and choices, unless the node or any of its ancestors has a "when" condition or "if-feature" expression that evaluates to "false". (§8.1)

Audit verdict: unimplemented (no code path enforces the requirement), fresh. Re-judged 2026-12-30 (independent auditor, authored none of the change). Re-read RFC 7950 Section 8.1, internal/component/config/yang/validator.go::walkTree, and internal/component/config/yang/validator_mandatory.go::requireMandatoryInPresentCases at HEAD. Only the unknown-key skip comment in walkTree changed (commit f8b66d9f3b), and requireMandatoryInPresentCases is unchanged. Neither function counts populated cases of a choice or rejects data nodes from multiple cases of one choice (CaseInEffect only suppresses defaults without error), and neither evaluates when, unique, must, or if-feature. No tests are tagged. The gap stays with plan/release/fixes/spec-config-yang-when-unique-choice.md. Unimplemented stands.

No test carries RFC7950-8.1-4, so there is no linked test.

### [`RFC7950-8.1-2`](#rfc7950-8.1-2)

The running configuration datastore MUST always be valid. (Section 8.1)

Records cover only part of this requirement: tested "running configuration datastore"; gap "always"; the split is by case, not by clause. A start leaves out or refuses, and a reload refuses, a value that a ze:validate rule refuses in a section the walk visits. Four cases stay unmet. First, internal/component/config/service_blocks.go::excludeInvalidServiceBlocks keeps a refused closed block in the tree, so a start runs it. Second, the walk drops a cardinality or ze:validate failure under bgp and under each section that validatedSections leaves out (plan/release/fixes/spec-validation-walks-every-schema-section.md). Third, the walk evaluates no when, no unique and no exclusivity of a choice (plan/release/fixes/spec-config-yang-when-unique-choice.md). Fourth, internal/component/config/config_path_override.go::ApplyConfigPathOverrides writes a value of the environment or the command line into the tree after the walk, and checks a scalar leaf against its YANG type alone; they do not verify the whole requirement.

Audit verdict: partial (the tests enforce only the declared tested scope; the whole requirement remains unmet), fresh. Independent rejudgment 2027-01-02 by reading the tree, no test and no break run by the auditor. RFC 7950 Section 8.1: 'The running configuration datastore MUST always be valid.' Tested: "running configuration datastore". Gap: "always", split by case. Producer: internal/component/config/service_blocks.go::excludeInvalidServiceBlocks, which decides what a start does with each refusal. Tested holds on both routes into the running configuration. Start, through ReadConfigForStart, the loader runYANGConfig calls: a valid text runs whole and equals the tree of the parser alone; an archive entry that a ze:validate rule refuses is left out, reported with its cause, and the strict loader accepts the rest; a refused value that no registered block owns ends the start with no configuration. Reload, through diskConfigLoaders and doReload: a valid text reaches the reactor, and a refused one leaves the earlier valid tree there. The records break the decision to leave a block out, the refusal of the start, the strict refusal of a reload and of LoadConfig, and the installed map. Unmet, as the annotation says and as the code shows: a refused closed block stays in the tree that a start runs, which TestRFC7950StartKeepsARefusedClosedBlock reads and rightly does not tag; bgpMandatoryFailures and mandatoryFailures keep a missing node alone, so a cardinality or ze:validate failure under bgp and the unlisted sections is dropped; no walk evaluates when, unique or the exclusivity of a choice. The fourth case of the annotation was read and not run: ApplyConfigPathOverrides writes a ze.<config-path> value of the environment or the command line into the tree after the walk, at a start (cmd/ze/hub/main.go::runYANGConfig) and at a reload (loadConfig). A scalar leaf is checked there against its YANG type alone (validateConfigPathValue), so neither its ze:validate rule nor a reference from or to it is checked again. TestRFC7950RunningDatastoreAcceptsAValidConfig was reported red at HEAD because its test binary lacked an interface backend; that does not carry this verdict, because the start and the reload each have a positive of their own.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950ReloadRefusesAConstraintViolation`](https://github.com/ze-software/ze/blob/main/cmd/ze/hub/rfc7950_reload_validation_test.go#L94) | unit/verify | mutant, verified |
| negative | [`TestRFC7950StartLeavesOutARefusedServiceBlock`](https://github.com/ze-software/ze/blob/main/internal/component/config/archive/rfc7950_start_path_test.go#L122) | unit/verify | mutant, verified |
| negative | [`TestRFC7950StartRefusesAValueWithNoService`](https://github.com/ze-software/ze/blob/main/internal/component/config/archive/rfc7950_start_path_test.go#L152) | unit/verify | mutant, verified |
| negative | [`TestRFC7950RunningDatastoreRefusesAViolationAfterParse`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_datastore_test.go#L81) | unit/verify | mutant, verified |
| positive | [`TestRFC7950ReloadInstallsAValidConfig`](https://github.com/ze-software/ze/blob/main/cmd/ze/hub/rfc7950_reload_validation_test.go#L76) | unit/verify | mutant, verified |
| positive | [`TestRFC7950StartRunsAValidConfigWhole`](https://github.com/ze-software/ze/blob/main/internal/component/config/archive/rfc7950_start_path_test.go#L97) | unit/verify | mutant, verified |
| positive | [`TestRFC7950RunningDatastoreAcceptsAValidConfig`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_datastore_test.go#L37) | unit/verify | mutant, verified |

### [`RFC7950-8.3-1`](#rfc7950-8.3-1)

For configuration data, there are three windows when constraints MUST be enforced: o during parsing of RPC payloads o during processing of the <edit-config> operation o during validation (§8.3)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), fresh. Independent rejudgment 2027-01-02 by reading the tree, no test and no break run by the auditor. RFC 7950 Section 8.3: 'For configuration data, there are three windows when constraints MUST be enforced': parsing of RPC payloads, processing of the <edit-config> operation, and validation. Parsing: an mtu outside its range is refused and no tree comes back. Validation: LoadConfig refuses a value that only a ze:validate rule refuses, and so does a web commit, which writes a valid edit. The fault of the last verdict in the web test is repaired: one rule alone refuses the value, the record breaks that rule, and the refused value is then written, so the test notices a violating commit. MISSING: (1) the edit-config window has no test tagged for this row. Section 8.3.2 lists its errors: a delete of absent data, a create of existing data, an insert beside an absent entry, and a change under a false when. By reading, Editor.DeleteValue and DeleteContainer without a session answer success for a node that is absent. AC-14 of spec-config-yang-when-unique-choice owns the delete and the insert, and RFC7950-8.3.2-1 records the window as a gap. (2) The validation window evaluates no when, no unique and no exclusivity of a choice, which that spec owns, and drops cardinality and ze:validate failures under bgp and the sections validatedSections leaves out, which spec-validation-walks-every-schema-section owns. Every tagged test stays green over both. The row has no {gap} or {partial} annotation, so weak is the verdict that can be recorded. The landing of the two specs does not by itself close the row: it needs a tagged test of the edit-config window. AC-14 plans that test with the tag RFC7950-8.3.2-1 alone. The test of AC-14 must carry the tag RFC7950-8.3-1 too, with a discrimination record for it. TestRFC7950RunningDatastoreAcceptsAValidConfig was reported red at HEAD through its test binary; the web commit has a positive of its own, and the verdict would be weak with it green.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950WebCommitRefusesAConstraintViolation`](https://github.com/ze-software/ze/blob/main/cmd/ze/hub/rfc7950_web_commit_validation_test.go#L86) | unit/verify | mutant, verified |
| negative | [`TestRFC7950RunningDatastoreRefusesAViolationAfterParse`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_datastore_test.go#L82) | unit/verify | mutant, verified |
| negative | [`TestRFC7950RunningDatastoreRefusesAViolationAtParse`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_datastore_test.go#L57) | unit/verify | mutant, verified |
| positive | [`TestRFC7950WebCommitWritesAValidEdit`](https://github.com/ze-software/ze/blob/main/cmd/ze/hub/rfc7950_web_commit_validation_test.go#L58) | unit/verify | mutant, verified |
| positive | [`TestRFC7950RunningDatastoreAcceptsAValidConfig`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_datastore_test.go#L38) | unit/verify | mutant, verified |

### [`RFC7950-8.3.1-2`](#rfc7950-8.3.1-2)

If data for more than one case branch of a choice is present, the server MUST reply with a "bad-element" <error-tag> in the <rpc-error>. o If data for a node tagged with "if-feature" is present and the "if-feature" expression evaluates to "false" in the server, the server MUST reply with an "unknown-element" <error-tag> in the <rpc-error>. o If data for a node tagged with "when" is present and the "when" condition evaluates to "false", the server MUST reply with an "unknown-element" <error-tag> in the <rpc-error>. (§8.3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-8.3.1-2, so there is no linked test.

### [`RFC7950-8.3.2-1`](#rfc7950-8.3.2-1)

During this processing, the following errors MUST be detected: o Delete requests for non-existent data. o Create requests for existent data. o Insert requests with "before" or "after" parameters that do not exist. o Modification requests for nodes tagged with "when", and the "when" condition evaluates to "false". In this case, the server MUST reply with an "unknown-element" <error-tag> in the <rpc-error>. (§8.3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-8.3.2-1, so there is no linked test.

### [`RFC7950-8.3.3-1`](#rfc7950-8.3.3-1)

When datastore processing is complete, the final contents MUST obey all validation constraints. (§8.3.3)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), shifted: internal/component/config/rfc7950_datastore_test.go::TestRFC7950RunningDatastoreAcceptsAValidConfig, internal/component/config/rfc7950_datastore_test.go::TestRFC7950RunningDatastoreRefusesAViolationAfterParse moved. Independent source rejudgment 2026-11-25 against RFC 7950 Section 8.3.3 (rfc/full/rfc7950.txt): "When datastore processing is complete, the final contents MUST obey all validation constraints." Verified changes in internal/component/config/rfc7950_datastore_test.go since dcc219072a: e0d8562d69 migrated TestRFC7950RunningDatastoreRefusesAViolationAfterParse from retired plugin/internal/use to bus/endpoint/internal (which carries ze:validate "internal-plugin-name" in ze-plugin-conf.yang), and 1f82b2727d updated validRunningConfig from retired "backend netlink;" to "backend kernel;" (matching ze-iface-conf.yang default "kernel"). Both tests still prove LoadConfig accepts a valid config and refuses a ze:validate violation with ErrCustomValidation and no partial tree, but "all validation constraints" remains unenforced for when, unique, and choice exclusivity (spec-config-yang-when-unique-choice). Verdict unchanged: weak. Source rejudgment only; no test or gate executed.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950RunningDatastoreRefusesAViolationAfterParse`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_datastore_test.go#L83) | unit/verify | mutant, verified |
| positive | [`TestRFC7950RunningDatastoreAcceptsAValidConfig`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_datastore_test.go#L39) | unit/verify | mutant, verified |

### [`RFC7950-8.3.3-2`](#rfc7950-8.3.3-2)

If the datastore is "running" or "startup", these constraints MUST be enforced at the end of the <edit-config> or <copy-config> operation. (§8.3.3)

Audit verdict: unimplemented (no code path enforces the requirement), fresh. Re-judged 2026-12-30 (independent auditor, authored none of the change). Re-read RFC 7950 Section 8.3.3 and all five cited producers at HEAD. validateStagedTree, ValidateCustomSections, and referenceFailures are unchanged in body; sectionErrors extracted LG diagnostic formatting into findingText (commit dc637b4cbf); validateCustomSectionsSchema added network to validatedSections and skips isInstanceBGPMandatoryPath mandatory errors so bgpMandatoryFailures owns them without duplicates (commits 211ef27576, 0e10f94624). None of LoadConfig, validateStagedTree, sectionErrors, ValidateCustomSections, validateCustomSectionsSchema, or referenceFailures evaluates when, unique, or choice exclusivity, while shipped modules (ze-iface-conf.yang, ze-bgp-conf.yang, ze-healthcheck-conf.yang) declare unique. No tests are tagged. The gap stays with plan/release/fixes/spec-config-yang-when-unique-choice.md. Unimplemented stands.

No test carries RFC7950-8.3.3-2, so there is no linked test.

### [`RFC7950-9.1-1`](#rfc7950-9.1-1)

Implementations MUST support all lexical representations specified in this document. (§9.1)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), fresh. The tests distinguish signed and unsigned integer text, canonical hexadecimal and octal module defaults, decimal fraction and sign forms, binary base64 padding, defined bit names, the target leaf's lexical type, and alternate quoting in instance-identifier leaf-list predicates. The union default test drives the linked model and proves fallback to the leafref member with a matching target type, plus refusal for a value outside both members' range. Loading a schema declaring a reference type does not exercise values of that type, and the absent leaf-list value test covers require-instance rather than lexical rejection. The selected tests still leave the universal lexical-representation obligation unproven.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950IntegerModuleDefaultMalformedNotation`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_integer_default_test.go#L88) | unit/verify | mutant, verified |
| negative | [`TestRFC7950LeafrefLexical`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L146) | unit/verify | mutant, verified |
| negative | [`TestRFC7950InstanceIdentifierLeafListPredicateAbsent`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_walk_test.go#L450) | unit/verify | mutant, verified |
| negative | [`TestRFC7950Decimal64Refused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_decimal64_test.go#L57) | unit/verify | mutant, verified |
| negative | [`TestRFC7950BinaryRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_lexical_test.go#L65) | unit/verify | mutant, verified |
| negative | [`TestRFC7950BitsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_lexical_test.go#L91) | unit/verify | mutant, verified |
| positive | [`TestRFC7950IntegerModuleDefaultHexAndOctal`](https://github.com/ze-software/ze/blob/main/internal/component/config/rfc7950_yang_schema_integer_default_test.go#L39) | unit/verify | mutant, verified |
| positive | [`TestRFC7950ReferenceTypesLoad`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L77) | unit/verify | mutant, verified |
| positive | [`TestRFC7950InstanceIdentifierLeafListPredicate`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_walk_test.go#L438) | unit/verify | mutant, verified |
| positive | [`TestRFC7950UnionDefaultLeafrefMember`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_walk_test.go#L157) | unit/verify | mutant, verified |
| positive | [`TestRFC7950Decimal64Accepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_decimal64_test.go#L42) | unit/verify | mutant, verified |
| positive | [`TestRFC7950IntegerSignedLexicalForms`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_integer_test.go#L15) | unit/verify | mutant, verified |
| positive | [`TestRFC7950BinaryAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_lexical_test.go#L51) | unit/verify | mutant, verified |
| positive | [`TestRFC7950BitsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_lexical_test.go#L78) | unit/verify | mutant, verified |

### [`RFC7950-9.2.4-2`](#rfc7950-9.2.4-2)

If multiple values or ranges are given, they all MUST be disjoint and MUST be in ascending order. If a range restriction is applied to a type that is already range-restricted, the new restriction MUST be equally limiting or more limiting, i.e., raising the lower bounds, reducing the upper bounds, removing explicit values or ranges, or splitting ranges into multiple ranges with intermediate gaps. Each explicit value and range boundary value given in the range expression MUST match the type being restricted or be one of the special values "min" or "max". (§9.2.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-9.2.4-2, so there is no linked test.

### [`RFC7950-9.3.1-1`](#rfc7950-9.3.1-1)

A decimal64 value is lexically represented as an optional sign ("+" or "-"), followed by a sequence of decimal digits, optionally followed by a period ('.') as a decimal indicator and a sequence of decimal digits. (§9.3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-18 (independent auditor, after 2e4be94ae3). Read at rfc/full/rfc7950.txt Section 9.3.1: "A decimal64 value is lexically represented as an optional sign ("+" or "-"), followed by a sequence of decimal digits, optionally followed by a period ('.') as a decimal indicator and a sequence of decimal digits." The units changed only from validateYangType to ValidateType, which is the same producer path (validateLeafValue with no leaf). validateDecimal64 tests ^[+-]?\d+(\.\d+)?$ (ASCII digits in Go RE2) before the fraction-digits parse. Positive accepts +1.5, -1.5, -10.5, 1, 0.25, 0.0, 10.50; negative refuses .5, 1., +, -, 1.2.3, abc and the empty string with ErrTypeType and 'expected decimal64', with fraction-digits and range refusals asserted as distinct kinds. Each clause of the sentence has a value that would flip if the regexp lost it; records on validateDecimal64 replay.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950Decimal64Refused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_decimal64_test.go#L58) | unit/verify | mutant, verified |
| positive | [`TestRFC7950Decimal64Accepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_decimal64_test.go#L43) | unit/verify | mutant, verified |

### [`RFC7950-9.3.4-1`](#rfc7950-9.3.4-1)

The "fraction-digits" statement, which is a substatement to the "type" statement, MUST be present if the type is "decimal64". (Section 9.3.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. The same decimal64 leaf is refused when fraction-digits is missing or set to 19 and accepted when it is set to 2. The two rejected cases require the fraction-digits bounds diagnostic. The only changed declaration is the fraction-digits statement. Raising the minimum fraction-digits argument to 3 makes the conforming fraction-digits 2 case fail.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950ModuleLoadRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L88) | unit/verify | mutant, verified |
| positive | [`TestRFC7950ModuleLoadAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L142) | unit/verify | mutant, verified |

### [`RFC7950-9.4.4-1`](#rfc7950-9.4.4-1)

Length-restricting values MUST NOT be negative. If multiple values or ranges are given, they all MUST be disjoint and MUST be in ascending order. (§9.4.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. A negative length is refused by type resolution. The structural tests contrast overlapping or descending parts with non-negative, ascending disjoint parts and cover min and max over an already restricted type, with each duplicate bound pinned to a length diagnostic. The folded and separated cases reach compiler.lengthPartsAscending before emission, so goyang merging overlapping ranges cannot make them pass. Rejecting the gap between disjoint length parts makes the ascending-length subtest fail.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950LengthMinMaxAreTheRestrictedTypeBounds`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L58) | unit/verify | mutant, verified |
| negative | [`TestRFC7950LengthPartsDisjointAndAscending`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L73) | unit/verify | mutant, verified |
| negative | [`TestRFC7950ModuleLoadRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L91) | unit/verify | mutant, verified |
| positive | [`TestRFC7950LengthMinMaxAreTheRestrictedTypeBounds`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L59) | unit/verify | mutant, verified |
| positive | [`TestRFC7950LengthPartsDisjointAndAscending`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L74) | unit/verify | mutant, verified |
| positive | [`TestRFC7950ModuleLoadAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L144) | unit/verify | mutant, verified |

### [`RFC7950-9.5.1-1`](#rfc7950-9.5.1-1)

The lexical representation of a boolean value is a string with a value of "true" or "false". These values MUST be in lowercase. (§9.5.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-18 (independent auditor, after 2e4be94ae3). Read at rfc/full/rfc7950.txt Section 9.5.1: "The lexical representation of a boolean value is a string with a value of "true" or "false". These values MUST be in lowercase." The units changed only from validateYangType to ValidateType, the same producer path. validateBoolean accepts exactly "true" and "false"; the negative requires ErrTypeType 'expected boolean' for True, FALSE, TRUE, yes and 1, so a case-folding comparison would turn it red. Ze's config spelling enable/disable is rewritten by NormalizeBool (case-sensitive) before the validator, and TestBooleanConfigSpellingRefused pins that the validator itself refuses them.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950BooleanNotLowercaseRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_test.go#L104) | unit/verify | mutant, verified |
| positive | [`TestRFC7950BooleanLowercaseAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_validator_test.go#L93) | unit/verify | mutant, verified |

### [`RFC7950-9.6.4-1`](#rfc7950-9.6.4-1)

The "enum" statement, which is a substatement to the "type" statement, MUST be present if the type is "enumeration". It is repeatedly used to specify each assigned name of an enumeration type. It takes as an argument a string that is the assigned name. The string MUST NOT be zero-length and MUST NOT have any leading or trailing whitespace characters (any Unicode character with the "White_Space" property). The use of Unicode control codes SHOULD be avoided. The statement is optionally followed by a block of substatements that holds detailed enum information. All assigned names in an enumeration MUST be unique. (§9.6.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-9.6.4-1, so there is no linked test.

### [`RFC7950-9.6.4-2`](#rfc7950-9.6.4-2)

When an existing enumeration type is restricted, the set of assigned names in the new type MUST be a subset of the base type's set of assigned names. The value of such an assigned name MUST NOT be changed. (§9.6.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950EnumRestrictionKeepsTheBaseValue`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L13) | unit/verify | mutant, verified |
| positive | [`TestRFC7950EnumRestrictionKeepsTheBaseValue`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L14) | unit/verify | mutant, verified |

### [`RFC7950-9.6.4.2-1`](#rfc7950-9.6.4.2-1)

This integer value MUST be in the range -2147483648 to 2147483647, and it MUST be unique within the enumeration type. If a value is not specified, then one will be automatically assigned. If the "enum" substatement is the first one defined, the assigned value is zero (0); otherwise, the assigned value is one greater than the current highest enum value (i.e., the highest enum value, implicit or explicit, prior to the current "enum" substatement in the parent "type" statement). Note that the presence of an "if-feature" statement in an "enum" statement does not affect the automatically assigned value. If the current highest value is equal to 2147483647, then an enum value MUST be specified for "enum" substatements following the one with the current highest value. When an existing enumeration type is restricted, the "value" statement MUST either have the same value as in the base type or not be present, in which case the value is the same as in the base type. (§9.6.4.2)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), fresh. The tagged units cover int32 endpoints, duplicate values, overflow of an implicit value after the maximum, explicit values after the maximum, and inherited values including the highest-so-far and if-feature cases. TestGoyangNumbersAnEnumAfterANegativeValue still has no RFC tag. Only that positive fixture requires the stack to accept an unrestricted enum after negative value -5 together with an explicit 0. Reverting goyang's lowest-first numbering fix can leave the tagged positives green because the restricted-type fixtures restate the intended value and the direct distinct-value fixture uses -3 instead of 0. Forcing automatic numbering for an explicit enum after the maximum makes the exact explicit-values case fail.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950EnumImplicitValueFollowsTheHighest`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_enum_value_test.go#L28) | unit/verify | mutant, verified |
| negative | [`TestRFC7950EnumValueRangeAndUniqueness`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_enum_value_test.go#L61) | unit/verify | mutant, verified |
| negative | [`TestRFC7950EnumValueWithinInt32`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_clauses_test.go#L107) | unit/verify | mutant, verified |
| negative | [`TestRFC7950EnumRestrictionKeepsTheBaseValue`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L11) | unit/verify | mutant, verified |
| negative | [`TestRFC7950ModuleLoadRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L95) | unit/verify | mutant, verified |
| positive | [`TestRFC7950EnumImplicitValueFollowsTheHighest`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_enum_value_test.go#L29) | unit/verify | mutant, verified |
| positive | [`TestRFC7950EnumValueRangeAndUniqueness`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_enum_value_test.go#L62) | unit/verify | mutant, verified |
| positive | [`TestRFC7950EnumValueWithinInt32`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_clauses_test.go#L108) | unit/verify | mutant, verified |
| positive | [`TestRFC7950EnumRestrictionKeepsTheBaseValue`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L12) | unit/verify | mutant, verified |
| positive | [`TestRFC7950ModuleLoadAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_test.go#L148) | unit/verify | mutant, verified |

### [`RFC7950-9.7-1`](#rfc7950-9.7-1)

When an existing bits type is restricted, the set of assigned names in the new type MUST be a subset of the base type's set of assigned names. The bit position of such an assigned name MUST NOT be changed. (§9.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-9.7-1, so there is no linked test.

### [`RFC7950-9.7.4-1`](#rfc7950-9.7.4-1)

The "bit" statement, which is a substatement to the "type" statement, MUST be present if the type is "bits". It is repeatedly used to specify each assigned named bit of a bits type. It takes as an argument a string that is the assigned name of the bit. It is followed by a block of substatements that holds detailed bit information. The assigned name follows the same syntax rules as an identifier (see Section 6.2). All assigned names in a bits type MUST be unique. (§9.7.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-9.7.4-1, so there is no linked test.

### [`RFC7950-9.7.4.2-1`](#rfc7950-9.7.4.2-1)

The position value MUST be in the range 0 to 4294967295, and it MUST be unique within the bits type. If a bit position is not specified, then one will be automatically assigned. If the "bit" substatement is the first one defined, the assigned value is zero (0); otherwise, the assigned value is one greater than the current highest bit position (i.e., the highest bit position, implicit or explicit, prior to the current "bit" substatement in the parent "type" statement). Note that the presence of an "if-feature" statement in a "bit" statement does not affect the automatically assigned position. If the current highest bit position value is equal to 4294967295, then a position value MUST be specified for "bit" substatements following the one with the current highest position value. When an existing bits type is restricted, the "position" statement MUST either have the same value as in the base type or not be present, in which case the value is the same as in the base type. (§9.7.4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-9.7.4.2-1, so there is no linked test.

### [`RFC7950-9.9-1`](#rfc7950-9.9-1)

If the "require-instance" property (Section 9.9.3) is "true", there MUST exist a node in the data tree, or a node with a default value in use (see Sections 7.6.1 and 7.7.2), of the referred schema tree leaf or leaf-list node with the same value as the leafref value in a valid data tree. If the referring node represents configuration data and the "require-instance" property (Section 9.9.3) is "true", the referred node MUST also represent configuration. There MUST NOT be any circular chains of leafrefs. If the leaf that the leafref refers to is conditional based on one or more features (see Section 7.20.2), then the leaf with the leafref type MUST also be conditional based on at least the same set of features. (§9.9)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950LeafrefConfigAndLoop`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L190) | unit/verify | mutant, verified |
| negative | [`TestRFC7950LeafrefInstanceRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L100) | unit/verify | mutant, verified |
| negative | [`TestRFC7950LeafrefDefaultNotInUse`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_walk_test.go#L77) | unit/verify | mutant, verified |
| negative | [`TestRFC7950LeafrefUnionLoop`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_walk_test.go#L183) | unit/verify | mutant, verified |
| positive | [`TestRFC7950LeafrefPredicateCanonicalValue`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_canonical_test.go#L98) | unit/verify | mutant, verified |
| positive | [`TestRFC7950LeafrefValueAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L85) | unit/verify | mutant, verified |
| positive | [`TestRFC7950LeafrefDefaultInUse`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_walk_test.go#L64) | unit/verify | mutant, verified |

### [`RFC7950-9.9.2-1`](#rfc7950-9.9.2-1)

The "path" statement, which is a substatement to the "type" statement, MUST be present if the type is "leafref". It takes as an argument a string that MUST refer to a leaf or leaf-list node. The syntax for a path argument is a subset of the XPath abbreviated syntax. Predicates are used only for constraining the values for the key nodes for list entries. Each predicate consists of exactly one equality test per key, and multiple adjacent predicates MAY be present if a list has multiple keys. The syntax is formally defined by the rule "path-arg" in Section 14. The predicates are only used when more than one key reference is needed to uniquely identify a leaf instance. This occurs if a list has multiple keys or a reference to a leaf other than the key in a list is needed. In these cases, multiple leafrefs are typically specified, and predicates are used to tie them together. The "path" expression evaluates to a node set consisting of zero, one, or more nodes. If the "require-instance" property is "true", this node set MUST be non-empty. (§9.9.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950LeafrefPathRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L161) | unit/verify | mutant, verified |
| positive | [`TestRFC7950LeafrefPathAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L179) | unit/verify | mutant, verified |

### [`RFC7950-9.9.3-1`](#rfc7950-9.9.3-1)

If "require-instance" is "true", it means that the instance being referred to MUST exist for the data to be valid. (Section 9.9.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950LeafrefRequireInstanceMissing`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L122) | unit/verify | mutant, verified |
| positive | [`TestRFC7950LeafrefRequireInstance`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L112) | unit/verify | mutant, verified |

### [`RFC7950-9.10.2-1`](#rfc7950-9.10.2-1)

The "base" statement, which is a substatement to the "type" statement, MUST be present at least once if the type is "identityref". The argument is the name of an identity, as defined by an "identity" statement. If a prefix is present on the identity name, it refers to an identity defined in the module that was imported with that prefix. Otherwise, an identity with the matching name MUST be defined in the current module or an included submodule. (§9.10.2)

Records cover only part of this requirement: tested "If a prefix is present on the identity name, it refers to an identity defined in the module that was imported with that prefix"; gap "MUST be present at least once"; internal/component/config/yang/compiled_identity_validation.go::Validator.validateIdentityref is the boundary: Tested covers an identityref with one base, prefixed by an imported module's prefix or local, resolved by goyang (which refuses an identityref with no base or a base it cannot resolve), whose value must name an identity derived from it; Gap is a type naming the base statement more than once, because goyang keeps one base statement per identityref type (Type.IdentityBase holds one value), so the values derived from every base are not computed; plan/post-release/features/spec-config-yang-reference-types.md; they do not verify the whole requirement.

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950IdentityrefRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L216) | unit/verify | mutant, verified |
| positive | [`TestRFC7950IdentityrefAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L205) | unit/verify | mutant, verified |

### [`RFC7950-9.10.3-1`](#rfc7950-9.10.3-1)

Otherwise, an identity with the matching name MUST be defined in the current module or one of its submodules. (Section 9.10.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950IdentityrefPrefixRefused`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L134) | unit/verify | mutant, verified |
| positive | [`TestRFC7950IdentityrefOtherModule`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L228) | unit/verify | mutant, verified |

### [`RFC7950-9.12-2`](#rfc7950-9.12-2)

When the type is "union", the "type" statement (Section 7.4) MUST be present. (Section 9.12)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-9.12-2, so there is no linked test.

### [`RFC7950-9.13-1`](#rfc7950-9.13-1)

For identifying list entries with keys, each predicate consists of one equality test per key, and each key MUST have a corresponding predicate. If a key is of type "empty", it is represented as a zero-length string (""). If the leaf with the instance-identifier type represents configuration data and the "require-instance" property (Section 9.9.3) is "true", the node it refers to MUST also represent configuration. Such a leaf puts a constraint on valid data. All such leaf nodes MUST reference existing nodes or leaf or leaf-list nodes with their default value in use (see Sections 7.6.1 and 7.7.2) for the data to be valid. (§9.13)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950InstanceIdentifierKeys`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L267) | unit/verify | mutant, verified |
| positive | [`TestRFC7950InstanceIdentifierCanonicalValue`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_canonical_test.go#L73) | unit/verify | mutant, verified |
| positive | [`TestRFC7950InstanceIdentifierExists`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L278) | unit/verify | mutant, verified |
| positive | [`TestRFC7950InstanceIdentifierDefaultInUse`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_walk_test.go#L88) | unit/verify | mutant, verified |

### [`RFC7950-11-1`](#rfc7950-11-1)

For any published change, a new "revision" statement (Section 7.1.9) MUST be included in front of the existing "revision" statements. If there are no existing "revision" statements, then one MUST be added to identify the new revision. Furthermore, any necessary changes MUST be applied to any metadata statements, including the "organization" and "contact" statements (Sections 7.1.7 and 7.1.8). Note that definitions contained in a module are available to be imported by any other module and are referenced in "import" statements via the module name. Thus, a module name MUST NOT be changed. Furthermore, the "namespace" statement MUST NOT be changed, since all XML elements are qualified by the namespace. Obsolete definitions MUST NOT be removed from published modules, since their identifiers may still be referenced by other modules. (§11)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-11-1, so there is no linked test.

### [`RFC7950-11-2`](#rfc7950-11-2)

Otherwise, if the semantics of any previous definition are changed (i.e., if a non-editorial change is made to any definition other than those specifically allowed above), then this MUST be achieved by a new definition with a new identifier. (§11)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-11-2, so there is no linked test.

### [`RFC7950-11-3`](#rfc7950-11-3)

In statements that have any data definition statements as substatements, those data definition substatements MUST NOT be reordered. (§11)

Audit verdict: unimplemented (no code path enforces the requirement), fresh. Independent re-judgment against RFC 7950 Section 11 ("In statements that have any data definition statements as substatements, those data definition substatements MUST NOT be reordered."). Re-read standards/rfc/full/rfc7950.txt Section 11 and recent diffs in internal/le/yang/glue/compiled.go::compileFiles and compiled_manifest.go::CheckDaemonYANGInputs. Recent changes pass participantTargets to CompileWithBusParticipants and validate checkoutGeneratorManifestFormat; neither compares data definition statement ordering against prior published revisions. The gap under plan/post-release/engineering/spec-config-yang-authoring-checks.md stands. Both guard keys retained. Verdict unchanged: unimplemented.

No test carries RFC7950-11-3, so there is no linked test.

### [`RFC7950-7.2.2-1`](#rfc7950-7.2.2-1)

A submodule MUST only be included by either the module to which it belongs or another submodule that belongs to that module. (§7.2.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. The tagged test proves both allowed includers. A module and its submodule each refuse a foreign submodule naming its owner, while the same ownership relationships work for a module including its own submodule and a submodule including a sibling. The compiler still enumerates included declarations in checkStructure and applies the belongs-to comparison in moduleIncludeErrors.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950SubmoduleIncludedOnlyByItsModule`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L103) | unit/verify | mutant, verified |
| positive | [`TestRFC7950SubmoduleIncludedOnlyByItsModule`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_structural_test.go#L104) | unit/verify | mutant, verified |

### [`RFC7950-7.3.2-1`](#rfc7950-7.3.2-1)

The "type" statement, which MUST be present, defines the base type from which this type is derived. (§7.3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. A typedef with a description and no type is refused naming the type. The matched typedef with type uint8 and the same description compiles. The leaf that uses it is found in the linked module and its compiled type kind must be uint8, so the assertion still catches a compiler that loads the input but drops the declared base.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950TypedefTypeMustBePresent`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_clauses_test.go#L54) | unit/verify | mutant, verified |
| positive | [`TestRFC7950TypedefTypeMustBePresent`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_clauses_test.go#L55) | unit/verify | mutant, verified |

### [`RFC7950-7.9.2-2`](#rfc7950-7.9.2-2)

The case identifier MUST be unique within a choice. (§7.9.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. negative: two cases named x in one choice refused as duplicate; positive: cases x and y load, and case x in two different choices loads, which pins the scope to one choice. Records on Resolve. (2026-10-09: tagged units byte-identical, re-stamped for a file shift; the Resolve revert records no longer verify since 180df07922 changed Resolve, re-record owed.)

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950CaseIdentifierUniqueWithinAChoice`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_clauses_test.go#L78) | unit/verify | mutant, verified |
| positive | [`TestRFC7950CaseIdentifierUniqueWithinAChoice`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_clauses_test.go#L79) | unit/verify | mutant, verified |

### [`RFC7950-7.21.5-2`](#rfc7950-7.21.5-2)

If the XPath expression references any node that also has associated "when" statements, those "when" expressions MUST be evaluated first. There MUST NOT be any circular dependencies among "when" expressions. (§7.21.5)

Audit verdict: unimplemented (no code path enforces the requirement), fresh. Re-judged 2026-12-30 (independent auditor, authored none of the change). Re-read RFC 7950 Section 7.21.5 and internal/component/config/yang/validator.go::walkTree at HEAD. Commit f8b66d9f3b removed ValidateContainer and expanded the unknown-key skip comment in walkTree; no when expression evaluation, dependency ordering, or circular-dependency check exists in walkTree or anywhere else in the validator or compiler (model.Node.When is never consumed). No tests are tagged. The gap stays with plan/release/fixes/spec-config-yang-when-unique-choice.md. Unimplemented stands.

No test carries RFC7950-7.21.5-2, so there is no linked test.

### [`RFC7950-9.1-2`](#rfc7950-9.1-2)

If the data type does not have a canonical form, the format of the value MUST match the data type's lexical representation, but the exact format is implementation dependent. (§9.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Identityref accepts an existing qualified identity, then rejects an extra colon and whitespace with its lexical-format diagnostic before doing an identity lookup. Instance-identifier accepts equivalent legal quoting forms and rejects the missing leading slash, missing node prefix and unclosed predicate. The key-prefix case proves reference to a known key with its defining prefix and distinguishes missing and foreign key prefixes by their diagnostics.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950IdentityrefFormat`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L289) | unit/verify | mutant, verified |
| negative | [`TestRFC7950InstanceIdentifierKeyPrefix`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_walk_test.go#L127) | unit/verify | mutant, verified |
| positive | [`TestRFC7950InstanceIdentifierLexical`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_reference_test.go#L249) | unit/verify | mutant, verified |

### [`RFC7950-9.4.4-2`](#rfc7950-9.4.4-2)

If a length restriction is applied to a type that is already length-restricted, the new restriction MUST be equally limiting or more limiting, i.e., raising the lower bounds, reducing the upper bounds, removing explicit length values or ranges, or splitting ranges into multiple ranges with intermediate gaps. (§9.4.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. negative: widening a typedef's length 2..5 to 1..10 refused naming length; positive: equal 2..5, narrowed 3..4, and split 2..3 | 5..5 load, covering the allowed restriction kinds. Records on Resolve. (2026-10-09: tagged units byte-identical, re-stamped for a file shift; the Resolve revert records no longer verify since 180df07922 changed Resolve, re-record owed.)

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7950LengthRestrictionMustNotWiden`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_clauses_test.go#L94) | unit/verify | mutant, verified |
| positive | [`TestRFC7950LengthRestrictionMustNotWiden`](https://github.com/ze-software/ze/blob/main/internal/component/config/yang/rfc7950_loader_clauses_test.go#L95) | unit/verify | mutant, verified |

### [`RFC7950-12-1`](#rfc7950-12-1)

A YANG version 1.1 module MUST NOT include a YANG version 1 submodule, and a YANG version 1 module MUST NOT include a YANG version 1.1 submodule. A YANG version 1 module or submodule MUST NOT import a YANG version 1.1 module by revision. (§12)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7950-12-1, so there is no linked test.

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-30 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc7950.txt |
| Source fingerprint | e4e6e164b23abaf7 |
| Record | standards/rfc/extraction/rfc7950.json |
| Mapped sentences | 190 |
| Declined as scope | 37 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | boilerplate and bibliography carrying no protocol obligation | 0 | skipped (front-matter) | boilerplate and bibliography carrying no protocol obligation |
| `1` | not stated | 0 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `3` | not stated | 0 | reviewed | not stated |
| `3.1` | not stated | 0 | reviewed | not stated |
| `4` | not stated | 0 | reviewed | not stated |
| `4.1` | not stated | 0 | reviewed | not stated |
| `4.2` | not stated | 0 | reviewed | not stated |
| `4.2.1` | not stated | 0 | reviewed | not stated |
| `4.2.2` | not stated | 0 | reviewed | not stated |
| `4.2.2.1` | not stated | 0 | reviewed | not stated |
| `4.2.2.2` | not stated | 0 | reviewed | not stated |
| `4.2.2.3` | not stated | 0 | reviewed | not stated |
| `4.2.2.4` | not stated | 0 | reviewed | not stated |
| `4.2.2.5` | not stated | 0 | reviewed | not stated |
| `4.2.3` | not stated | 0 | reviewed | not stated |
| `4.2.4` | not stated | 0 | reviewed | not stated |
| `4.2.5` | not stated | 0 | reviewed | not stated |
| `4.2.6` | not stated | 0 | reviewed | not stated |
| `4.2.7` | not stated | 0 | reviewed | not stated |
| `4.2.8` | not stated | 0 | reviewed | not stated |
| `4.2.9` | not stated | 0 | reviewed | not stated |
| `4.2.10` | not stated | 0 | reviewed | not stated |
| `5` | not stated | 0 | reviewed | not stated |
| `5.1` | not stated | 7 | reviewed | not stated |
| `5.1.1` | not stated | 0 | reviewed | not stated |
| `5.1.2` | not stated | 0 | reviewed | not stated |
| `5.1.2.1` | not stated | 0 | reviewed | not stated |
| `5.2` | not stated | 0 | reviewed | not stated |
| `5.3` | not stated | 2 | reviewed | not stated |
| `5.3.1` | not stated | 0 | reviewed | not stated |
| `5.4` | not stated | 0 | reviewed | not stated |
| `5.5` | not stated | 1 | reviewed | not stated |
| `5.6` | not stated | 0 | reviewed | not stated |
| `5.6.1` | not stated | 0 | reviewed | not stated |
| `5.6.2` | not stated | 0 | reviewed | not stated |
| `5.6.3` | not stated | 0 | reviewed | not stated |
| `5.6.4` | not stated | 4 | reviewed | not stated |
| `5.6.5` | not stated | 4 | reviewed | not stated |
| `5.7` | not stated | 0 | reviewed | not stated |
| `6` | not stated | 0 | reviewed | not stated |
| `6.1` | not stated | 0 | reviewed | not stated |
| `6.1.1` | not stated | 0 | reviewed | not stated |
| `6.1.2` | not stated | 0 | reviewed | not stated |
| `6.1.3` | not stated | 1 | reviewed | not stated |
| `6.1.3.1` | not stated | 0 | reviewed | not stated |
| `6.2` | not stated | 1 | reviewed | not stated |
| `6.2.1` | not stated | 3 | reviewed | not stated |
| `6.3` | not stated | 0 | reviewed | not stated |
| `6.3.1` | not stated | 3 | reviewed | not stated |
| `6.4` | not stated | 2 | reviewed | not stated |
| `6.4.1` | not stated | 0 | reviewed | not stated |
| `6.4.1.1` | not stated | 0 | reviewed | not stated |
| `6.5` | not stated | 1 | reviewed | not stated |
| `7` | not stated | 0 | reviewed | not stated |
| `7.1` | not stated | 1 | reviewed | not stated |
| `7.1.1` | not stated | 0 | reviewed | not stated |
| `7.1.2` | not stated | 1 | reviewed | not stated |
| `7.1.3` | not stated | 0 | reviewed | not stated |
| `7.1.4` | not stated | 2 | reviewed | not stated |
| `7.1.5` | not stated | 0 | reviewed | not stated |
| `7.1.5.1` | not stated | 0 | reviewed | not stated |
| `7.1.6` | not stated | 1 | reviewed | not stated |
| `7.1.7` | not stated | 0 | reviewed | not stated |
| `7.1.8` | not stated | 0 | reviewed | not stated |
| `7.1.9` | not stated | 0 | reviewed | not stated |
| `7.1.9.1` | not stated | 0 | reviewed | not stated |
| `7.1.10` | not stated | 0 | reviewed | not stated |
| `7.2` | not stated | 1 | reviewed | not stated |
| `7.2.1` | not stated | 0 | reviewed | not stated |
| `7.2.2` | not stated | 1 | reviewed | not stated |
| `7.2.3` | not stated | 0 | reviewed | not stated |
| `7.3` | not stated | 3 | reviewed | not stated |
| `7.3.1` | not stated | 0 | reviewed | not stated |
| `7.3.2` | not stated | 1 | reviewed | not stated |
| `7.3.3` | not stated | 0 | reviewed | not stated |
| `7.3.4` | not stated | 2 | reviewed | not stated |
| `7.3.5` | not stated | 0 | reviewed | not stated |
| `7.4` | not stated | 0 | reviewed | not stated |
| `7.4.1` | not stated | 0 | reviewed | not stated |
| `7.5` | not stated | 0 | reviewed | not stated |
| `7.5.1` | not stated | 0 | reviewed | not stated |
| `7.5.2` | not stated | 0 | reviewed | not stated |
| `7.5.3` | not stated | 1 | reviewed | not stated |
| `7.5.4` | not stated | 0 | reviewed | not stated |
| `7.5.4.1` | not stated | 0 | reviewed | not stated |
| `7.5.4.2` | not stated | 0 | reviewed | not stated |
| `7.5.4.3` | not stated | 0 | reviewed | not stated |
| `7.5.5` | not stated | 0 | reviewed | not stated |
| `7.5.6` | not stated | 0 | reviewed | not stated |
| `7.5.7` | not stated | 0 | reviewed | not stated |
| `7.5.8` | not stated | 0 | reviewed | not stated |
| `7.5.9` | not stated | 0 | reviewed | not stated |
| `7.6` | not stated | 0 | reviewed | not stated |
| `7.6.1` | not stated | 4 | reviewed | not stated |
| `7.6.2` | not stated | 0 | reviewed | not stated |
| `7.6.3` | not stated | 1 | reviewed | not stated |
| `7.6.4` | not stated | 3 | reviewed | not stated |
| `7.6.5` | not stated | 3 | reviewed | not stated |
| `7.6.6` | not stated | 0 | reviewed | not stated |
| `7.6.7` | not stated | 0 | reviewed | not stated |
| `7.6.8` | not stated | 0 | reviewed | not stated |
| `7.7` | not stated | 3 | reviewed | not stated |
| `7.7.1` | not stated | 0 | reviewed | not stated |
| `7.7.2` | not stated | 4 | reviewed | not stated |
| `7.7.3` | not stated | 0 | reviewed | not stated |
| `7.7.4` | not stated | 2 | reviewed | not stated |
| `7.7.5` | not stated | 1 | reviewed | not stated |
| `7.7.6` | not stated | 0 | reviewed | not stated |
| `7.7.7` | not stated | 0 | reviewed | not stated |
| `7.7.7.1` | not stated | 0 | reviewed | not stated |
| `7.7.7.2` | not stated | 0 | reviewed | not stated |
| `7.7.8` | not stated | 1 | reviewed | not stated |
| `7.7.9` | not stated | 1 | reviewed | not stated |
| `7.7.10` | not stated | 0 | reviewed | not stated |
| `7.8` | not stated | 0 | reviewed | not stated |
| `7.8.1` | not stated | 0 | reviewed | not stated |
| `7.8.2` | not stated | 5 | reviewed | not stated |
| `7.8.3` | not stated | 4 | reviewed | not stated |
| `7.8.3.1` | not stated | 0 | reviewed | not stated |
| `7.8.4` | not stated | 0 | reviewed | not stated |
| `7.8.5` | not stated | 1 | reviewed | not stated |
| `7.8.6` | not stated | 1 | reviewed | not stated |
| `7.8.7` | not stated | 0 | reviewed | not stated |
| `7.9` | not stated | 0 | reviewed | not stated |
| `7.9.1` | not stated | 0 | reviewed | not stated |
| `7.9.2` | not stated | 3 | reviewed | not stated |
| `7.9.2.1` | not stated | 0 | reviewed | not stated |
| `7.9.3` | not stated | 2 | reviewed | not stated |
| `7.9.4` | not stated | 1 | reviewed | not stated |
| `7.9.5` | not stated | 1 | reviewed | not stated |
| `7.9.6` | not stated | 0 | reviewed | not stated |
| `7.10` | not stated | 0 | reviewed | not stated |
| `7.10.1` | not stated | 0 | reviewed | not stated |
| `7.10.2` | not stated | 0 | reviewed | not stated |
| `7.10.3` | not stated | 0 | reviewed | not stated |
| `7.10.4` | not stated | 0 | reviewed | not stated |
| `7.11` | not stated | 0 | reviewed | not stated |
| `7.11.1` | not stated | 0 | reviewed | not stated |
| `7.11.2` | not stated | 0 | reviewed | not stated |
| `7.11.3` | not stated | 0 | reviewed | not stated |
| `7.11.4` | not stated | 0 | reviewed | not stated |
| `7.12` | not stated | 2 | reviewed | not stated |
| `7.12.1` | not stated | 0 | reviewed | not stated |
| `7.12.2` | not stated | 0 | reviewed | not stated |
| `7.13` | not stated | 0 | reviewed | not stated |
| `7.13.1` | not stated | 0 | reviewed | not stated |
| `7.13.2` | not stated | 0 | reviewed | not stated |
| `7.13.3` | not stated | 0 | reviewed | not stated |
| `7.13.4` | not stated | 0 | reviewed | not stated |
| `7.14` | not stated | 0 | reviewed | not stated |
| `7.14.1` | not stated | 0 | reviewed | not stated |
| `7.14.2` | not stated | 6 | reviewed | not stated |
| `7.14.2.1` | not stated | 0 | reviewed | not stated |
| `7.14.3` | not stated | 6 | reviewed | not stated |
| `7.14.3.1` | not stated | 0 | reviewed | not stated |
| `7.14.4` | not stated | 0 | reviewed | not stated |
| `7.14.5` | not stated | 0 | reviewed | not stated |
| `7.15` | not stated | 2 | reviewed | not stated |
| `7.15.1` | not stated | 0 | reviewed | not stated |
| `7.15.2` | not stated | 3 | reviewed | not stated |
| `7.15.3` | not stated | 0 | reviewed | not stated |
| `7.16` | not stated | 7 | reviewed | not stated |
| `7.16.1` | not stated | 0 | reviewed | not stated |
| `7.16.2` | not stated | 2 | reviewed | not stated |
| `7.16.3` | not stated | 0 | reviewed | not stated |
| `7.17` | not stated | 5 | reviewed | not stated |
| `7.17.1` | not stated | 0 | reviewed | not stated |
| `7.17.2` | not stated | 0 | reviewed | not stated |
| `7.17.3` | not stated | 0 | reviewed | not stated |
| `7.18` | not stated | 0 | reviewed | not stated |
| `7.18.1` | not stated | 0 | reviewed | not stated |
| `7.18.2` | not stated | 2 | reviewed | not stated |
| `7.18.3` | not stated | 0 | reviewed | not stated |
| `7.19` | not stated | 2 | reviewed | not stated |
| `7.19.1` | not stated | 0 | reviewed | not stated |
| `7.19.2` | not stated | 0 | reviewed | not stated |
| `7.19.2.1` | not stated | 0 | reviewed | not stated |
| `7.19.2.2` | not stated | 0 | reviewed | not stated |
| `7.19.3` | not stated | 0 | reviewed | not stated |
| `7.20` | not stated | 0 | reviewed | not stated |
| `7.20.1` | not stated | 2 | reviewed | not stated |
| `7.20.1.1` | not stated | 0 | reviewed | not stated |
| `7.20.2` | not stated | 2 | reviewed | not stated |
| `7.20.2.1` | not stated | 0 | reviewed | not stated |
| `7.20.3` | not stated | 3 | reviewed | not stated |
| `7.20.3.1` | not stated | 0 | reviewed | not stated |
| `7.20.3.2` | not stated | 3 | reviewed | not stated |
| `7.20.3.3` | not stated | 0 | reviewed | not stated |
| `7.21` | not stated | 0 | reviewed | not stated |
| `7.21.1` | not stated | 0 | reviewed | not stated |
| `7.21.2` | not stated | 2 | reviewed | not stated |
| `7.21.3` | not stated | 0 | reviewed | not stated |
| `7.21.4` | not stated | 0 | reviewed | not stated |
| `7.21.5` | not stated | 4 | reviewed | not stated |
| `8` | not stated | 0 | reviewed | not stated |
| `8.1` | not stated | 14 | reviewed | not stated |
| `8.2` | not stated | 0 | reviewed | not stated |
| `8.3` | not stated | 1 | reviewed | not stated |
| `8.3.1` | not stated | 7 | reviewed | not stated |
| `8.3.2` | not stated | 2 | reviewed | not stated |
| `8.3.3` | not stated | 2 | reviewed | not stated |
| `9` | not stated | 0 | reviewed | not stated |
| `9.1` | not stated | 3 | reviewed | not stated |
| `9.2` | not stated | 0 | reviewed | not stated |
| `9.2.1` | not stated | 0 | reviewed | not stated |
| `9.2.2` | not stated | 0 | reviewed | not stated |
| `9.2.3` | not stated | 0 | reviewed | not stated |
| `9.2.4` | not stated | 3 | reviewed | not stated |
| `9.2.4.1` | not stated | 0 | reviewed | not stated |
| `9.2.5` | not stated | 0 | reviewed | not stated |
| `9.3` | not stated | 0 | reviewed | not stated |
| `9.3.1` | not stated | 0 | reviewed | not stated |
| `9.3.2` | not stated | 1 | reviewed | not stated |
| `9.3.3` | not stated | 0 | reviewed | not stated |
| `9.3.4` | not stated | 1 | reviewed | not stated |
| `9.3.5` | not stated | 0 | reviewed | not stated |
| `9.4` | not stated | 0 | reviewed | not stated |
| `9.4.1` | not stated | 0 | reviewed | not stated |
| `9.4.2` | not stated | 0 | reviewed | not stated |
| `9.4.3` | not stated | 0 | reviewed | not stated |
| `9.4.4` | not stated | 3 | reviewed | not stated |
| `9.4.4.1` | not stated | 0 | reviewed | not stated |
| `9.4.5` | not stated | 0 | reviewed | not stated |
| `9.4.5.1` | not stated | 0 | reviewed | not stated |
| `9.4.6` | not stated | 0 | reviewed | not stated |
| `9.4.7` | not stated | 0 | reviewed | not stated |
| `9.5` | not stated | 0 | reviewed | not stated |
| `9.5.1` | not stated | 1 | reviewed | not stated |
| `9.5.2` | not stated | 0 | reviewed | not stated |
| `9.5.3` | not stated | 0 | reviewed | not stated |
| `9.6` | not stated | 0 | reviewed | not stated |
| `9.6.1` | not stated | 0 | reviewed | not stated |
| `9.6.2` | not stated | 0 | reviewed | not stated |
| `9.6.3` | not stated | 0 | reviewed | not stated |
| `9.6.4` | not stated | 5 | reviewed | not stated |
| `9.6.4.1` | not stated | 0 | reviewed | not stated |
| `9.6.4.2` | not stated | 3 | reviewed | not stated |
| `9.6.5` | not stated | 0 | reviewed | not stated |
| `9.7` | not stated | 2 | reviewed | not stated |
| `9.7.1` | not stated | 0 | reviewed | not stated |
| `9.7.2` | not stated | 0 | reviewed | not stated |
| `9.7.3` | not stated | 0 | reviewed | not stated |
| `9.7.4` | not stated | 2 | reviewed | not stated |
| `9.7.4.1` | not stated | 0 | reviewed | not stated |
| `9.7.4.2` | not stated | 3 | reviewed | not stated |
| `9.7.5` | not stated | 0 | reviewed | not stated |
| `9.8` | not stated | 0 | reviewed | not stated |
| `9.8.1` | not stated | 0 | reviewed | not stated |
| `9.8.2` | not stated | 0 | reviewed | not stated |
| `9.8.3` | not stated | 0 | reviewed | not stated |
| `9.9` | not stated | 4 | reviewed | not stated |
| `9.9.1` | not stated | 0 | reviewed | not stated |
| `9.9.2` | not stated | 3 | reviewed | not stated |
| `9.9.3` | not stated | 1 | reviewed | not stated |
| `9.9.4` | not stated | 0 | reviewed | not stated |
| `9.9.5` | not stated | 0 | reviewed | not stated |
| `9.9.6` | not stated | 0 | reviewed | not stated |
| `9.10` | not stated | 0 | reviewed | not stated |
| `9.10.1` | not stated | 0 | reviewed | not stated |
| `9.10.2` | not stated | 2 | reviewed | not stated |
| `9.10.3` | not stated | 1 | reviewed | not stated |
| `9.10.4` | not stated | 0 | reviewed | not stated |
| `9.10.5` | not stated | 0 | reviewed | not stated |
| `9.11` | not stated | 0 | reviewed | not stated |
| `9.11.1` | not stated | 0 | reviewed | not stated |
| `9.11.2` | not stated | 0 | reviewed | not stated |
| `9.11.3` | not stated | 0 | reviewed | not stated |
| `9.11.4` | not stated | 0 | reviewed | not stated |
| `9.12` | not stated | 1 | reviewed | not stated |
| `9.12.1` | not stated | 0 | reviewed | not stated |
| `9.12.2` | not stated | 0 | reviewed | not stated |
| `9.12.3` | not stated | 0 | reviewed | not stated |
| `9.12.4` | not stated | 0 | reviewed | not stated |
| `9.13` | not stated | 3 | reviewed | not stated |
| `9.13.1` | not stated | 0 | reviewed | not stated |
| `9.13.2` | not stated | 1 | reviewed | not stated |
| `9.13.3` | not stated | 0 | reviewed | not stated |
| `9.13.4` | not stated | 0 | reviewed | not stated |
| `10` | not stated | 0 | reviewed | not stated |
| `10.1` | not stated | 0 | reviewed | not stated |
| `10.1.1` | not stated | 0 | reviewed | not stated |
| `10.1.1.1` | not stated | 0 | reviewed | not stated |
| `10.2` | not stated | 0 | reviewed | not stated |
| `10.2.1` | not stated | 0 | reviewed | not stated |
| `10.2.1.1` | not stated | 0 | reviewed | not stated |
| `10.3` | not stated | 0 | reviewed | not stated |
| `10.3.1` | not stated | 0 | reviewed | not stated |
| `10.3.1.1` | not stated | 0 | reviewed | not stated |
| `10.4` | not stated | 0 | reviewed | not stated |
| `10.4.1` | not stated | 0 | reviewed | not stated |
| `10.4.1.1` | not stated | 0 | reviewed | not stated |
| `10.4.2` | not stated | 0 | reviewed | not stated |
| `10.4.2.1` | not stated | 0 | reviewed | not stated |
| `10.5` | not stated | 0 | reviewed | not stated |
| `10.5.1` | not stated | 0 | reviewed | not stated |
| `10.5.1.1` | not stated | 0 | reviewed | not stated |
| `10.6` | not stated | 0 | reviewed | not stated |
| `10.6.1` | not stated | 0 | reviewed | not stated |
| `10.6.1.1` | not stated | 0 | reviewed | not stated |
| `11` | not stated | 8 | reviewed | not stated |
| `12` | not stated | 3 | reviewed | not stated |
| `13` | not stated | 0 | reviewed | not stated |
| `13.1` | not stated | 3 | reviewed | not stated |
| `13.1.1` | not stated | 0 | reviewed | not stated |
| `14` | not stated | 0 | reviewed | not stated |
| `15` | not stated | 0 | reviewed | not stated |
| `15.1` | not stated | 1 | reviewed | not stated |
| `15.2` | not stated | 1 | reviewed | not stated |
| `15.3` | not stated | 1 | reviewed | not stated |
| `15.4` | not stated | 1 | reviewed | not stated |
| `15.5` | not stated | 1 | reviewed | not stated |
| `15.6` | not stated | 1 | reviewed | not stated |
| `15.7` | not stated | 1 | reviewed | not stated |
| `16` | not stated | 0 | skipped (iana) | IANA registration actions for the YANG module names registry, carrying no obligation on an implementation |
| `17` | not stated | 0 | reviewed | not stated |
| `18` | boilerplate and bibliography carrying no protocol obligation | 0 | skipped (references) | boilerplate and bibliography carrying no protocol obligation |
| `18.1` | boilerplate and bibliography carrying no protocol obligation | 0 | skipped (references) | boilerplate and bibliography carrying no protocol obligation |
| `18.2` | boilerplate and bibliography carrying no protocol obligation | 0 | skipped (references) | boilerplate and bibliography carrying no protocol obligation |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `5.3:1` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | the sentence delegates the obligation to the IANA registration procedure of the earlier YANG specification it cites, which binds IANA and the RFC stream publication process; ze publishes no module in an RFC stream | XML namespaces for modules published in RFC streams [RFC4844] MUST be assigned by IANA; see Section 14 in [RFC6020]. |
| `5.6.4:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the NETCONF protocol binding of YANG, and Section 1 makes that binding one of several: "YANG has been used or proposed to be used for other protocols". ze serves its YANG-modeled configuration over gNMI and its own CLI and implements no NETCONF server, no ietf-yang-library module and no rpc-error envelope: no Go file under internal/ names NETCONF except a port-name table (internal/core/portname/services_table.go) | A NETCONF server MUST announce the modules it implements (see Section 5.6.5) by implementing the YANG module "ietf-yang-library" defined in [RFC7895] and listing all implemented modules in the "/modules-state/module" list. |
| `5.6.4:2` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the NETCONF protocol binding of YANG, and Section 1 makes that binding one of several: "YANG has been used or proposed to be used for other protocols". ze serves its YANG-modeled configuration over gNMI and its own CLI and implements no NETCONF server, no ietf-yang-library module and no rpc-error envelope: no Go file under internal/ names NETCONF except a port-name table (internal/core/portname/services_table.go) | The server also MUST advertise the following capability in the <hello> message (line breaks and whitespaces are used for formatting reasons only): |
| `5.6.4:3` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the NETCONF protocol binding of YANG, and Section 1 makes that binding one of several: "YANG has been used or proposed to be used for other protocols". ze serves its YANG-modeled configuration over gNMI and its own CLI and implements no NETCONF server, no ietf-yang-library module and no rpc-error envelope: no Go file under internal/ names NETCONF except a port-name table (internal/core/portname/services_table.go) | This parameter MUST be present. |
| `5.6.4:4` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the NETCONF protocol binding of YANG, and Section 1 makes that binding one of several: "YANG has been used or proposed to be used for other protocols". ze serves its YANG-modeled configuration over gNMI and its own CLI and implements no NETCONF server, no ietf-yang-library module and no rpc-error envelope: no Go file under internal/ names NETCONF except a port-name table (internal/core/portname/services_table.go) | This parameter MUST be present. |
| `5.6.5:3` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the NETCONF protocol binding of YANG, and Section 1 makes that binding one of several: "YANG has been used or proposed to be used for other protocols". ze serves its YANG-modeled configuration over gNMI and its own CLI and implements no NETCONF server, no ietf-yang-library module and no rpc-error envelope: no Go file under internal/ names NETCONF except a port-name table (internal/core/portname/services_table.go) | If a server implements a module A that imports a module C without specifying the revision date of module C and the server does not implement C (e.g., if C only defines some typedefs), the server MUST list module C in the "/modules-state/module" list from "ietf-yang-library" [RFC7895], and it MUST set the leaf "conformance-type" to "import" for this module. |
| `5.6.5:4` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the NETCONF protocol binding of YANG, and Section 1 makes that binding one of several: "YANG has been used or proposed to be used for other protocols". ze serves its YANG-modeled configuration over gNMI and its own CLI and implements no NETCONF server, no ietf-yang-library module and no rpc-error envelope: no Go file under internal/ names NETCONF except a port-name table (internal/core/portname/services_table.go) | If a server lists a module C in the "/modules-state/module" list from "ietf-yang-library" and there are other modules Ms listed that import C without specifying the revision date of module C, the server MUST use the definitions from the most recent revision of C listed for modules Ms. |
| `7.1:1` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | the sentence delegates the obligation to the IANA registration procedure of the earlier YANG specification it cites, which binds IANA and the RFC stream publication process; ze publishes no module in an RFC stream | Names of modules published in RFC streams [RFC4844] MUST be assigned by IANA; see Section 14 in [RFC6020]. |
| `7.2:1` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | the sentence delegates the obligation to the IANA registration procedure of the earlier YANG specification it cites, which binds IANA and the RFC stream publication process; ze publishes no module in an RFC stream | Names of submodules published in RFC streams [RFC4844] MUST be assigned by IANA; see Section 14 in [RFC6020]. |
| `7.7.8:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the XML encoding of YANG data, and Section 1 makes that encoding one of several: "Further, encodings other than XML have been proposed". ze encodes configuration in its own YANG-modeled tree and in JSON, and emits no XML instance document, so the XML element order, the insert attributes and the XML prefix rules have no producer here | The XML elements representing leaf-list entries MUST appear in the order specified by the user if the leaf-list is "ordered-by user"; otherwise, the order is implementation dependent. |
| `7.7.9:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the NETCONF protocol binding of YANG, and Section 1 makes that binding one of several: "YANG has been used or proposed to be used for other protocols". ze serves its YANG-modeled configuration over gNMI and its own CLI and implements no NETCONF server, no ietf-yang-library module and no rpc-error envelope: no Go file under internal/ names NETCONF except a port-name table (internal/core/portname/services_table.go) | If the value is "before" or "after", the "value" attribute MUST also be used to specify an existing entry in the leaf-list. |
| `7.8.5:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the XML encoding of YANG data, and Section 1 makes that encoding one of several: "Further, encodings other than XML have been proposed". ze encodes configuration in its own YANG-modeled tree and in JSON, and emits no XML instance document, so the XML element order, the insert attributes and the XML prefix rules have no producer here | The XML elements representing list entries MUST appear in the order specified by the user if the list is "ordered-by user"; otherwise, the order is implementation dependent. |
| `7.8.6:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the NETCONF protocol binding of YANG, and Section 1 makes that binding one of several: "YANG has been used or proposed to be used for other protocols". ze serves its YANG-modeled configuration over gNMI and its own CLI and implements no NETCONF server, no ietf-yang-library module and no rpc-error envelope: no Go file under internal/ names NETCONF except a port-name table (internal/core/portname/services_table.go) | If the value is "before" or "after", the "key" attribute MUST also be used, to specify an existing element in the list. |
| `7.9.5:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the XML encoding of YANG data, and Section 1 makes that encoding one of several: "Further, encodings other than XML have been proposed". ze encodes configuration in its own YANG-modeled tree and in JSON, and emits no XML instance document, so the XML element order, the insert attributes and the XML prefix rules have no producer here | The child nodes of the selected "case" statement MUST be encoded in the same order as they are defined in the "case" statement if they are part of an RPC or action input or output parameter definition. |
| `7.15.2:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the XML encoding of YANG data, and Section 1 makes that encoding one of several: "Further, encodings other than XML have been proposed". ze encodes configuration in its own YANG-modeled tree and in JSON, and emits no XML instance document, so the XML element order, the insert attributes and the XML prefix rules have no producer here | It MUST contain all containers and list nodes in the direct path from the top level down to the list or container containing the action. |
| `7.15.2:2` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the XML encoding of YANG data, and Section 1 makes that encoding one of several: "Further, encodings other than XML have been proposed". ze encodes configuration in its own YANG-modeled tree and in JSON, and emits no XML instance document, so the XML element order, the insert attributes and the XML prefix rules have no producer here | For lists, all key leafs MUST also be included. |
| `7.15.2:3` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the NETCONF protocol binding of YANG, and Section 1 makes that binding one of several: "YANG has been used or proposed to be used for other protocols". ze serves its YANG-modeled configuration over gNMI and its own CLI and implements no NETCONF server, no ietf-yang-library module and no rpc-error envelope: no Go file under internal/ names NETCONF except a port-name table (internal/core/portname/services_table.go) | If more than one action is present in the <rpc>, the server MUST reply with a "bad-element" <error-tag> in the <rpc-error>. |
| `7.16.2:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the XML encoding of YANG data, and Section 1 makes that encoding one of several: "Further, encodings other than XML have been proposed". ze encodes configuration in its own YANG-modeled tree and in JSON, and emits no XML instance document, so the XML element order, the insert attributes and the XML prefix rules have no producer here | It MUST contain all containers and list nodes from the top level down to the list or container containing the notification. |
| `7.16.2:2` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the XML encoding of YANG data, and Section 1 makes that encoding one of several: "Further, encodings other than XML have been proposed". ze encodes configuration in its own YANG-modeled tree and in JSON, and emits no XML instance document, so the XML element order, the insert attributes and the XML prefix rules have no producer here | For lists, all key leafs MUST also be included. |
| `8.3.1:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the XML encoding of YANG data, and Section 1 makes that encoding one of several: "Further, encodings other than XML have been proposed". ze encodes configuration in its own YANG-modeled tree and in JSON, and emits no XML instance document, so the XML element order, the insert attributes and the XML prefix rules have no producer here | When content arrives in RPC payloads, it MUST be well-formed XML, following the hierarchy and content rules defined by the set of models the server implements. |
| `8.3.1:2` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the NETCONF protocol binding of YANG, and Section 1 makes that binding one of several: "YANG has been used or proposed to be used for other protocols". ze serves its YANG-modeled configuration over gNMI and its own CLI and implements no NETCONF server, no ietf-yang-library module and no rpc-error envelope: no Go file under internal/ names NETCONF except a port-name table (internal/core/portname/services_table.go). The type constraints the reply follows are Section 8.1's, row RFC7950-8.1-3 | o If a leaf data value does not match the type constraints for the leaf, including those defined in the type's "range", "length", and "pattern" properties, the server MUST reply with an "invalid-value" <error-tag> in the <rpc-error>, and with the error-app-tag (Section 7.5.4.2) and error-message (Section 7.5.4.1) associated with the constraint, if any exist. o If all keys of a list entry are not present, the server MUST reply with a "missing-element" <error-tag> in the <rpc-error>. |
| `8.3.1:6` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the NETCONF protocol binding of YANG, and Section 1 makes that binding one of several: "YANG has been used or proposed to be used for other protocols". ze serves its YANG-modeled configuration over gNMI and its own CLI and implements no NETCONF server, no ietf-yang-library module and no rpc-error envelope: no Go file under internal/ names NETCONF except a port-name table (internal/core/portname/services_table.go) | o For insert handling, if the values for the attributes "before" and "after" are not valid for the type of the appropriate key leafs, the server MUST reply with a "bad-attribute" <error-tag> in the <rpc-error>. |
| `8.3.1:7` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the NETCONF protocol binding of YANG, and Section 1 makes that binding one of several: "YANG has been used or proposed to be used for other protocols". ze serves its YANG-modeled configuration over gNMI and its own CLI and implements no NETCONF server, no ietf-yang-library module and no rpc-error envelope: no Go file under internal/ names NETCONF except a port-name table (internal/core/portname/services_table.go) | o If the attributes "before" and "after" appear in any element that is not a list whose "ordered-by" property is "user", the server MUST reply with an "unknown-attribute" <error-tag> in the <rpc-error>. |
| `9.1:2` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the XML encoding of YANG data, and Section 1 makes that encoding one of several: "Further, encodings other than XML have been proposed". ze encodes configuration in its own YANG-modeled tree and in JSON, and emits no XML instance document, so the XML element order, the insert attributes and the XML prefix rules have no producer here | When a server sends XML-encoded data, it MUST use the canonical form defined in this section. |
| `9.3.2:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the sentence defines the decimal64 canonical form, and Section 9.1 binds the canonical form to the XML encoding only: "When a server sends XML-encoded data, it MUST use the canonical form defined in this section." (site 9.1:2, excluded for the same reason). ze encodes configuration in its own YANG-modeled tree and in JSON and emits no XML instance document. The decimal64 lexical form ze parses is Section 9.3.1, row RFC7950-9.3.1-1 | Leading and trailing zeros are prohibited, subject to the rule that there MUST be at least one digit before and after the decimal point. |
| `9.13.2:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the XML encoding of YANG data, and Section 1 makes that encoding one of several: "Further, encodings other than XML have been proposed". ze encodes configuration in its own YANG-modeled tree and in JSON, and emits no XML instance document, so the XML element order, the insert attributes and the XML prefix rules have no producer here | All node names in an instance-identifier value MUST be qualified with explicit namespace prefixes, and these prefixes MUST be declared in the XML namespace scope in the instance-identifier's XML element. |
| `12:3` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the NETCONF protocol binding of YANG, and Section 1 makes that binding one of several: "YANG has been used or proposed to be used for other protocols". ze serves its YANG-modeled configuration over gNMI and its own CLI and implements no NETCONF server, no ietf-yang-library module and no rpc-error envelope: no Go file under internal/ names NETCONF except a port-name table (internal/core/portname/services_table.go) | In such cases, a NETCONF server MUST advertise both modules using the rules defined in Section 5.6.4, and SHOULD advertise module A and the latest revision of module B that is specified with YANG version 1 according to the rules defined in [RFC6020]. |
| `13.1:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the YIN syntax, which Section 4.1 presents as a translation a module can be given: "YANG modules can be translated into an equivalent XML syntax called YANG Independent Notation (YIN)". ze parses YANG text with goyang and never produces or consumes YIN | The names of all YIN elements MUST be properly qualified with their namespaces (as specified above) using the standard mechanisms of [XML-NAMES], i.e., "xmlns" and "xmlns:xxx" attributes. |
| `13.1:2` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the YIN syntax, which Section 4.1 presents as a translation a module can be given: "YANG modules can be translated into an equivalent XML syntax called YANG Independent Notation (YIN)". ze parses YANG text with goyang and never produces or consumes YIN | o If the argument is represented as an element, it MUST be the first child of the keyword element. |
| `13.1:3` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the YIN syntax, which Section 4.1 presents as a translation a module can be given: "YANG modules can be translated into an equivalent XML syntax called YANG Independent Notation (YIN)". ze parses YANG text with goyang and never produces or consumes YIN | Substatements of a YANG statement are represented as (additional) children of the keyword element, and their relative order MUST be the same as the order of substatements in YANG. |
| `15.1:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the NETCONF protocol binding of YANG, and Section 1 makes that binding one of several: "YANG has been used or proposed to be used for other protocols". ze serves its YANG-modeled configuration over gNMI and its own CLI and implements no NETCONF server, no ietf-yang-library module and no rpc-error envelope: no Go file under internal/ names NETCONF except a port-name table (internal/core/portname/services_table.go) | If a NETCONF operation would result in configuration data where a "unique" constraint is invalidated, the following error MUST be returned: |
| `15.2:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the NETCONF protocol binding of YANG, and Section 1 makes that binding one of several: "YANG has been used or proposed to be used for other protocols". ze serves its YANG-modeled configuration over gNMI and its own CLI and implements no NETCONF server, no ietf-yang-library module and no rpc-error envelope: no Go file under internal/ names NETCONF except a port-name table (internal/core/portname/services_table.go) | If a NETCONF operation would result in configuration data where a list or a leaf-list would have too many entries, the following error MUST be returned: |
| `15.3:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the NETCONF protocol binding of YANG, and Section 1 makes that binding one of several: "YANG has been used or proposed to be used for other protocols". ze serves its YANG-modeled configuration over gNMI and its own CLI and implements no NETCONF server, no ietf-yang-library module and no rpc-error envelope: no Go file under internal/ names NETCONF except a port-name table (internal/core/portname/services_table.go) | If a NETCONF operation would result in configuration data where a list or a leaf-list would have too few entries, the following error MUST be returned: |
| `15.4:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the NETCONF protocol binding of YANG, and Section 1 makes that binding one of several: "YANG has been used or proposed to be used for other protocols". ze serves its YANG-modeled configuration over gNMI and its own CLI and implements no NETCONF server, no ietf-yang-library module and no rpc-error envelope: no Go file under internal/ names NETCONF except a port-name table (internal/core/portname/services_table.go) | If a NETCONF operation would result in configuration data where the restrictions imposed by a "must" statement are violated, the following error MUST be returned, unless a specific "error-app-tag" substatement is present for the "must" statement. |
| `15.5:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the NETCONF protocol binding of YANG, and Section 1 makes that binding one of several: "YANG has been used or proposed to be used for other protocols". ze serves its YANG-modeled configuration over gNMI and its own CLI and implements no NETCONF server, no ietf-yang-library module and no rpc-error envelope: no Go file under internal/ names NETCONF except a port-name table (internal/core/portname/services_table.go) | If a NETCONF operation would result in configuration data where a leaf of type "instance-identifier" or "leafref" marked with require-instance "true" refers to an instance that does not exist, the following error MUST be returned: |
| `15.6:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the NETCONF protocol binding of YANG, and Section 1 makes that binding one of several: "YANG has been used or proposed to be used for other protocols". ze serves its YANG-modeled configuration over gNMI and its own CLI and implements no NETCONF server, no ietf-yang-library module and no rpc-error envelope: no Go file under internal/ names NETCONF except a port-name table (internal/core/portname/services_table.go) | If a NETCONF operation would result in configuration data where no nodes exists in a mandatory choice, the following error MUST be returned: |
| `15.7:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | the obligation binds the NETCONF protocol binding of YANG, and Section 1 makes that binding one of several: "YANG has been used or proposed to be used for other protocols". ze serves its YANG-modeled configuration over gNMI and its own CLI and implements no NETCONF server, no ietf-yang-library module and no rpc-error envelope: no Go file under internal/ names NETCONF except a port-name table (internal/core/portname/services_table.go) | If the "insert" and "key" or "value" attributes are used in an <edit-config> for a list or leaf-list node and the "key" or "value" refers to an instance that does not exist, the following error MUST be returned: |

## Superseded

No document obsoletes RFC 7950, so its obligations are stated where they were written.
