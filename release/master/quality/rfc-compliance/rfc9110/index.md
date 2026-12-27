# RFC 9110 - HTTP Semantics

No entry in the public support list. Every requirement listed for RFC 9110, the tests linked to it, and their recorded reviews. This summary is excluded from automatic compliance checks.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 0 | of 204 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 204 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 204 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 204 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 0 | 0 of 0 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 204 | of 204 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 204 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 204 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 204 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 204 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 204 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level), not checked | 204 | of 216 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements listed in this summary. This RFC is excluded from automatic checks (out-of-scope), so these requirements are not checked. The counts above show what the summary records. |

The 9 counts marked as a part above are the whole of the 204 mandatory requirements: they add up to 204. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Automatic checks | Excluded (out-of-scope) |
| Requirements | 216 |
| Mandatory requirements (MUST level), not checked | 204 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 204 |
| Nightly-only evidence | 0 |
| Test tags | 0 |
| Tests linked to requirements | 0 |
| Recorded audit verdicts | 0 |
| Fault test records | 0 |
| Summary | `standards/rfc/short/rfc9110.md` |
| Requirement table | `standards/rfc/requirements/rfc9110.md` |
| RFC text | `standards/rfc/full/rfc9110.txt` |

## Automatic checks

Excluded from automatic checks (out-of-scope, the requirements ARE extracted and the owner decided not to offer the feature for now, so the absence is a scope decision rather than a conformance gap): OUT OF SCOPE as a reference by owner decision, 2026-12-11 (commit 3da9855e63, ai/META-DECISIONS-SITUATIONAL.md, "Protocol and RFC scope", the rule "RFC validation scope does not grow"): HTTP and HTTPS are a protocol Ze uses but does not implement itself, since they come from Go's standard library, so this summary is kept as a reference, binds Ze to none of its requirements and counts in no conformance figure. The requirement rows are every MUST-level site `./le rfc extraction create stem rfc9110` derives from standards/rfc/full/rfc9110.txt (200 sites, 204 MUST-level rows once the sentences stating two obligations are split into one row each, the split also giving three SHOULD and eight MAY rows), plus RFC9110-13.1.2-2 (SHOULD), which another document cites by id. The other SHOULD- and MAY-level sentences are not extracted. No extraction sign-off is filed under standards/rfc/extraction/, so no rollup counts a row of this summary.

## Published support status

No entry in the public support list, so its summary declares `| Support | - |` and docs/features/rfc-status.md carries no row for RFC 9110.

## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 0 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 0 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 204 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level), not checked** | **204** | every mandatory requirement appears in exactly one group above |

**No test and no annotation (204):** [`RFC9110-2.2-1`](#rfc9110-2.2-1), [`RFC9110-2.2-2`](#rfc9110-2.2-2), [`RFC9110-2.3-1`](#rfc9110-2.3-1), [`RFC9110-2.4-1`](#rfc9110-2.4-1), [`RFC9110-3.3-1`](#rfc9110-3.3-1), [`RFC9110-4.2.1-1`](#rfc9110-4.2.1-1), [`RFC9110-4.2.1-2`](#rfc9110-4.2.1-2), [`RFC9110-4.2.2-1`](#rfc9110-4.2.2-1), [`RFC9110-4.2.2-2`](#rfc9110-4.2.2-2), [`RFC9110-4.2.2-3`](#rfc9110-4.2.2-3), [`RFC9110-4.2.4-1`](#rfc9110-4.2.4-1), [`RFC9110-4.3.4-1`](#rfc9110-4.3.4-1), [`RFC9110-4.3.4-2`](#rfc9110-4.3.4-2), [`RFC9110-4.3.4-3`](#rfc9110-4.3.4-3), [`RFC9110-4.3.4-4`](#rfc9110-4.3.4-4), [`RFC9110-4.3.4-5`](#rfc9110-4.3.4-5), [`RFC9110-4.3.4-6`](#rfc9110-4.3.4-6), [`RFC9110-4.3.4-9`](#rfc9110-4.3.4-9), [`RFC9110-5.1-1`](#rfc9110-5.1-1), [`RFC9110-5.3-1`](#rfc9110-5.3-1), [`RFC9110-5.3-2`](#rfc9110-5.3-2), [`RFC9110-5.3-3`](#rfc9110-5.3-3), [`RFC9110-5.4-1`](#rfc9110-5.4-1), [`RFC9110-5.5-1`](#rfc9110-5.5-1), [`RFC9110-5.5-2`](#rfc9110-5.5-2), [`RFC9110-5.6.1.1-1`](#rfc9110-5.6.1.1-1), [`RFC9110-5.6.1.2-1`](#rfc9110-5.6.1.2-1), [`RFC9110-5.6.1.2-2`](#rfc9110-5.6.1.2-2), [`RFC9110-5.6.3-1`](#rfc9110-5.6.3-1), [`RFC9110-5.6.3-2`](#rfc9110-5.6.3-2), [`RFC9110-5.6.4-1`](#rfc9110-5.6.4-1), [`RFC9110-5.6.7-1`](#rfc9110-5.6.7-1), [`RFC9110-5.6.7-2`](#rfc9110-5.6.7-2), [`RFC9110-5.6.7-3`](#rfc9110-5.6.7-3), [`RFC9110-5.6.7-4`](#rfc9110-5.6.7-4), [`RFC9110-6-1`](#rfc9110-6-1), [`RFC9110-6.2-1`](#rfc9110-6.2-1), [`RFC9110-6.2-2`](#rfc9110-6.2-2), [`RFC9110-6.5.1-1`](#rfc9110-6.5.1-1), [`RFC9110-6.5.1-2`](#rfc9110-6.5.1-2), [`RFC9110-6.5.2-1`](#rfc9110-6.5.2-1), [`RFC9110-6.6.1-1`](#rfc9110-6.6.1-1), [`RFC9110-6.6.1-3`](#rfc9110-6.6.1-3), [`RFC9110-6.6.1-4`](#rfc9110-6.6.1-4), [`RFC9110-7.1-1`](#rfc9110-7.1-1), [`RFC9110-7.2-1`](#rfc9110-7.2-1), [`RFC9110-7.4-1`](#rfc9110-7.4-1), [`RFC9110-7.4-2`](#rfc9110-7.4-2), [`RFC9110-7.6-1`](#rfc9110-7.6-1), [`RFC9110-7.6-2`](#rfc9110-7.6-2), [`RFC9110-7.6.1-1`](#rfc9110-7.6.1-1), [`RFC9110-7.6.1-2`](#rfc9110-7.6.1-2), [`RFC9110-7.6.1-3`](#rfc9110-7.6.1-3), [`RFC9110-7.6.2-1`](#rfc9110-7.6.2-1), [`RFC9110-7.6.2-2`](#rfc9110-7.6.2-2), [`RFC9110-7.6.2-3`](#rfc9110-7.6.2-3), [`RFC9110-7.6.2-4`](#rfc9110-7.6.2-4), [`RFC9110-7.6.3-1`](#rfc9110-7.6.3-1), [`RFC9110-7.6.3-2`](#rfc9110-7.6.3-2), [`RFC9110-7.6.3-4`](#rfc9110-7.6.3-4), [`RFC9110-7.7-1`](#rfc9110-7.7-1), [`RFC9110-7.7-2`](#rfc9110-7.7-2), [`RFC9110-7.7-3`](#rfc9110-7.7-3), [`RFC9110-7.8-1`](#rfc9110-7.8-1), [`RFC9110-7.8-2`](#rfc9110-7.8-2), [`RFC9110-7.8-3`](#rfc9110-7.8-3), [`RFC9110-7.8-4`](#rfc9110-7.8-4), [`RFC9110-7.8-5`](#rfc9110-7.8-5), [`RFC9110-7.8-6`](#rfc9110-7.8-6), [`RFC9110-7.8-7`](#rfc9110-7.8-7), [`RFC9110-7.8-8`](#rfc9110-7.8-8), [`RFC9110-8.3.3-1`](#rfc9110-8.3.3-1), [`RFC9110-8.4-1`](#rfc9110-8.4-1), [`RFC9110-8.6-2`](#rfc9110-8.6-2), [`RFC9110-8.6-4`](#rfc9110-8.6-4), [`RFC9110-8.6-5`](#rfc9110-8.6-5), [`RFC9110-8.6-6`](#rfc9110-8.6-6), [`RFC9110-8.6-7`](#rfc9110-8.6-7), [`RFC9110-8.6-8`](#rfc9110-8.6-8), [`RFC9110-8.6-9`](#rfc9110-8.6-9), [`RFC9110-8.7-1`](#rfc9110-8.7-1), [`RFC9110-8.7-2`](#rfc9110-8.7-2), [`RFC9110-8.8.2.1-1`](#rfc9110-8.8.2.1-1), [`RFC9110-8.8.2.1-2`](#rfc9110-8.8.2.1-2), [`RFC9110-8.8.2.1-3`](#rfc9110-8.8.2.1-3), [`RFC9110-8.8.3-1`](#rfc9110-8.8.3-1), [`RFC9110-9.1-1`](#rfc9110-9.1-1), [`RFC9110-9.2.1-1`](#rfc9110-9.2.1-1), [`RFC9110-9.2.2-1`](#rfc9110-9.2.2-1), [`RFC9110-9.3.2-1`](#rfc9110-9.3.2-1), [`RFC9110-9.3.4-1`](#rfc9110-9.3.4-1), [`RFC9110-9.3.4-2`](#rfc9110-9.3.4-2), [`RFC9110-9.3.4-3`](#rfc9110-9.3.4-3), [`RFC9110-9.3.4-4`](#rfc9110-9.3.4-4), [`RFC9110-9.3.6-1`](#rfc9110-9.3.6-1), [`RFC9110-9.3.6-2`](#rfc9110-9.3.6-2), [`RFC9110-9.3.6-3`](#rfc9110-9.3.6-3), [`RFC9110-9.3.6-4`](#rfc9110-9.3.6-4), [`RFC9110-9.3.6-5`](#rfc9110-9.3.6-5), [`RFC9110-9.3.7-1`](#rfc9110-9.3.7-1), [`RFC9110-9.3.7-2`](#rfc9110-9.3.7-2), [`RFC9110-9.3.8-1`](#rfc9110-9.3.8-1), [`RFC9110-9.3.8-2`](#rfc9110-9.3.8-2), [`RFC9110-10.1.1-1`](#rfc9110-10.1.1-1), [`RFC9110-10.1.1-2`](#rfc9110-10.1.1-2), [`RFC9110-10.1.1-3`](#rfc9110-10.1.1-3), [`RFC9110-10.1.1-4`](#rfc9110-10.1.1-4), [`RFC9110-10.1.1-5`](#rfc9110-10.1.1-5), [`RFC9110-10.1.1-6`](#rfc9110-10.1.1-6), [`RFC9110-10.1.1-7`](#rfc9110-10.1.1-7), [`RFC9110-10.1.3-1`](#rfc9110-10.1.3-1), [`RFC9110-10.1.3-2`](#rfc9110-10.1.3-2), [`RFC9110-10.1.3-3`](#rfc9110-10.1.3-3), [`RFC9110-10.1.4-1`](#rfc9110-10.1.4-1), [`RFC9110-10.1.5-2`](#rfc9110-10.1.5-2), [`RFC9110-10.2.1-1`](#rfc9110-10.2.1-1), [`RFC9110-10.2.1-3`](#rfc9110-10.2.1-3), [`RFC9110-10.2.2-1`](#rfc9110-10.2.2-1), [`RFC9110-11.2-1`](#rfc9110-11.2-1), [`RFC9110-11.5-1`](#rfc9110-11.5-1), [`RFC9110-11.6.1-1`](#rfc9110-11.6.1-1), [`RFC9110-11.6.1-2`](#rfc9110-11.6.1-2), [`RFC9110-11.6.2-1`](#rfc9110-11.6.2-1), [`RFC9110-11.7.1-1`](#rfc9110-11.7.1-1), [`RFC9110-12.4.2-1`](#rfc9110-12.4.2-1), [`RFC9110-12.5.3-1`](#rfc9110-12.5.3-1), [`RFC9110-12.5.4-1`](#rfc9110-12.5.4-1), [`RFC9110-12.5.5-1`](#rfc9110-12.5.5-1), [`RFC9110-12.5.5-2`](#rfc9110-12.5.5-2), [`RFC9110-13.1.1-1`](#rfc9110-13.1.1-1), [`RFC9110-13.1.1-2`](#rfc9110-13.1.1-2), [`RFC9110-13.1.1-3`](#rfc9110-13.1.1-3), [`RFC9110-13.1.2-1`](#rfc9110-13.1.2-1), [`RFC9110-13.1.2-3`](#rfc9110-13.1.2-3), [`RFC9110-13.1.2-4`](#rfc9110-13.1.2-4), [`RFC9110-13.1.2-5`](#rfc9110-13.1.2-5), [`RFC9110-13.1.3-1`](#rfc9110-13.1.3-1), [`RFC9110-13.1.3-2`](#rfc9110-13.1.3-2), [`RFC9110-13.1.3-3`](#rfc9110-13.1.3-3), [`RFC9110-13.1.3-4`](#rfc9110-13.1.3-4), [`RFC9110-13.1.4-1`](#rfc9110-13.1.4-1), [`RFC9110-13.1.4-2`](#rfc9110-13.1.4-2), [`RFC9110-13.1.4-3`](#rfc9110-13.1.4-3), [`RFC9110-13.1.4-4`](#rfc9110-13.1.4-4), [`RFC9110-13.1.4-5`](#rfc9110-13.1.4-5), [`RFC9110-13.1.4-6`](#rfc9110-13.1.4-6), [`RFC9110-13.1.5-1`](#rfc9110-13.1.5-1), [`RFC9110-13.1.5-2`](#rfc9110-13.1.5-2), [`RFC9110-13.1.5-3`](#rfc9110-13.1.5-3), [`RFC9110-13.1.5-4`](#rfc9110-13.1.5-4), [`RFC9110-13.1.5-5`](#rfc9110-13.1.5-5), [`RFC9110-13.1.5-6`](#rfc9110-13.1.5-6), [`RFC9110-13.1.5-7`](#rfc9110-13.1.5-7), [`RFC9110-13.2.1-1`](#rfc9110-13.2.1-1), [`RFC9110-13.2.1-2`](#rfc9110-13.2.1-2), [`RFC9110-13.2.1-3`](#rfc9110-13.2.1-3), [`RFC9110-13.2.1-4`](#rfc9110-13.2.1-4), [`RFC9110-13.2.1-5`](#rfc9110-13.2.1-5), [`RFC9110-13.2.2-1`](#rfc9110-13.2.2-1), [`RFC9110-14.1.2-1`](#rfc9110-14.1.2-1), [`RFC9110-14.2-1`](#rfc9110-14.2-1), [`RFC9110-14.2-2`](#rfc9110-14.2-2), [`RFC9110-14.3-1`](#rfc9110-14.3-1), [`RFC9110-14.4-1`](#rfc9110-14.4-1), [`RFC9110-14.4-2`](#rfc9110-14.4-2), [`RFC9110-14.4-3`](#rfc9110-14.4-3), [`RFC9110-15-1`](#rfc9110-15-1), [`RFC9110-15.2-1`](#rfc9110-15.2-1), [`RFC9110-15.2-2`](#rfc9110-15.2-2), [`RFC9110-15.2-3`](#rfc9110-15.2-3), [`RFC9110-15.2.2-1`](#rfc9110-15.2.2-1), [`RFC9110-15.3.6-1`](#rfc9110-15.3.6-1), [`RFC9110-15.3.7-1`](#rfc9110-15.3.7-1), [`RFC9110-15.3.7-2`](#rfc9110-15.3.7-2), [`RFC9110-15.3.7-3`](#rfc9110-15.3.7-3), [`RFC9110-15.3.7.1-1`](#rfc9110-15.3.7.1-1), [`RFC9110-15.3.7.2-1`](#rfc9110-15.3.7.2-1), [`RFC9110-15.3.7.2-2`](#rfc9110-15.3.7.2-2), [`RFC9110-15.3.7.2-3`](#rfc9110-15.3.7.2-3), [`RFC9110-15.3.7.2-4`](#rfc9110-15.3.7.2-4), [`RFC9110-15.3.7.2-5`](#rfc9110-15.3.7.2-5), [`RFC9110-15.3.7.2-6`](#rfc9110-15.3.7.2-6), [`RFC9110-15.3.7.3-1`](#rfc9110-15.3.7.3-1), [`RFC9110-15.3.7.3-2`](#rfc9110-15.3.7.3-2), [`RFC9110-15.3.7.3-3`](#rfc9110-15.3.7.3-3), [`RFC9110-15.4.5-1`](#rfc9110-15.4.5-1), [`RFC9110-15.4.8-1`](#rfc9110-15.4.8-1), [`RFC9110-15.5.2-1`](#rfc9110-15.5.2-1), [`RFC9110-15.5.6-1`](#rfc9110-15.5.6-1), [`RFC9110-15.5.8-1`](#rfc9110-15.5.8-1), [`RFC9110-15.5.20-1`](#rfc9110-15.5.20-1), [`RFC9110-15.5.22-1`](#rfc9110-15.5.22-1), [`RFC9110-16.1.1-1`](#rfc9110-16.1.1-1), [`RFC9110-16.2.1-1`](#rfc9110-16.2.1-1), [`RFC9110-16.3.1-1`](#rfc9110-16.3.1-1), [`RFC9110-16.4.1-1`](#rfc9110-16.4.1-1), [`RFC9110-16.4.2-1`](#rfc9110-16.4.2-1), [`RFC9110-16.4.2-2`](#rfc9110-16.4.2-2), [`RFC9110-16.5.1-1`](#rfc9110-16.5.1-1), [`RFC9110-16.6.1-1`](#rfc9110-16.6.1-1), [`RFC9110-16.6.1-2`](#rfc9110-16.6.1-2), [`RFC9110-16.6.1-3`](#rfc9110-16.6.1-3), [`RFC9110-16.7-1`](#rfc9110-16.7-1), [`RFC9110-16.7-2`](#rfc9110-16.7-2)

## Figures

- **MUST bar**: requirements not reviewed
- **Overview bar**: requirements not reviewed

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 1 |
| Mandatory requirements complete | not complete |
| MUST rows | requirements not reviewed |
| MUST rows kept (the MUST bar) | requirements not reviewed |
| Ze verified | requirements not reviewed |
| OS verified | requirements not reviewed |
| Tests awaiting verification | requirements not reviewed |
| OS testing gap | requirements not reviewed |
| Exclusion unchecked | requirements not reviewed |
| Not assessed | requirements not reviewed |
| Not built | requirements not reviewed |
| MUST rows not owed | requirements not reviewed |
| MUST not owed: feature-declined | requirements not reviewed |
| MUST not owed: linux-limit | requirements not reviewed |
| MUST not owed: not-applicable | requirements not reviewed |
| SHOULD / MAY rows | requirements not reviewed |
| SHOULD verified | requirements not reviewed |
| SHOULD OS verified | requirements not reviewed |
| SHOULD OS testing gap | requirements not reviewed |
| SHOULD not owed | requirements not reviewed |
| SHOULD not owed: feature-declined | requirements not reviewed |
| SHOULD not owed: linux-limit | requirements not reviewed |
| SHOULD not owed: not-applicable | requirements not reviewed |
| SHOULD tests awaiting verification | requirements not reviewed |
| SHOULD exclusion unchecked | requirements not reviewed |
| SHOULD not assessed | requirements not reviewed |
| SHOULD not built | requirements not reviewed |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc9110.json](../../../../../data/rfc/rfc9110.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC9110-2.2-1` | A sender MUST NOT generate protocol elements that do not match the grammar defined by the corresponding ABNF rules. (§2.2) | MUST NOT | 2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-2.2-2` | Within a given message, a sender MUST NOT generate protocol elements or syntax alternatives that are only allowed to be generated by participants in other roles (i.e., a role that the sender does not have for that message). (§2.2) | MUST NOT | 2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-2.3-1` | At a minimum, a recipient MUST be able to parse and process protocol element lengths that are at least as long as the values that it generates for those same protocol elements in other messages. (§2.3) | MUST | 2.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-2.4-1` | A recipient MUST interpret a received protocol element according to the semantics defined for it by this specification, including extensions to this specification, unless the recipient has determined (through experience or configuration) that the sender incorrectly implements what is implied by those semantics. (§2.4) | MUST | 2.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-3.3-1` | As a result, a server MUST NOT assume that two requests on the same connection are from the same user agent unless the connection is secured and specific to that agent. (§3.3) | MUST NOT | 3.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-4.2.1-1` | A sender MUST NOT generate an "http" URI with an empty host identifier. (§4.2.1) | MUST NOT | 4.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-4.2.1-2` | A recipient that processes such a URI reference MUST reject it as invalid. (§4.2.1) | MUST | 4.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-4.2.2-1` | A sender MUST NOT generate an "https" URI with an empty host identifier. (§4.2.2) | MUST NOT | 4.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-4.2.2-2` | A recipient that processes such a URI reference MUST reject it as invalid. (§4.2.2) | MUST | 4.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-4.2.2-3` | A client MUST ensure that its HTTP requests for an "https" resource are secured, prior to being communicated, and that it only accepts secured responses to those requests. (§4.2.2) | MUST | 4.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-4.2.4-1` | A sender MUST NOT generate the userinfo subcomponent (and its "@" delimiter) when an "http" or "https" URI reference is generated within a message as a target URI or field value. (§4.2.4) | MUST NOT | 4.2.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-4.3.4-1` | To establish a secured connection to dereference a URI, a client MUST verify that the service's identity is an acceptable match for the URI's origin server. (§4.3.4) | MUST | 4.3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-4.3.4-2` | In general, a client MUST verify the service identity using the verification process defined in Section 6 of [RFC6125]. (§4.3.4) | MUST | 4.3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-4.3.4-3` | The client MUST construct a reference identity from the service's host: if the host is a literal IP address (Section 4.3.5), the reference identity is an IP-ID, otherwise the host is a name and the reference identity is a DNS-ID. (§4.3.4) | MUST | 4.3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-4.3.4-4` | A reference identity of type CN-ID MUST NOT be used by clients. (§4.3.4) | MUST NOT | 4.3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-4.3.4-5` | If the certificate is not valid for the target URI's origin, a user agent MUST either obtain confirmation from the user before proceeding (see Section 3.5) or terminate the connection with a bad certificate error. (§4.3.4) | MUST | 4.3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-4.3.4-6` | Automated clients MUST log the error to an appropriate audit log (if available) (§4.3.4) | MUST | 4.3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-4.3.4-9` | MUST provide a setting which enables it. (§4.3.4) | MUST | 4.3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-5.1-1` | A proxy MUST forward unrecognized header fields unless the field name is listed in the Connection header field (Section 7.6.1) or the proxy is specifically configured to block, or otherwise transform, such fields. (§5.1) | MUST | 5.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-5.3-1` | The order in which field lines with the same name are received is therefore significant to the interpretation of the field value; a proxy MUST NOT change the order of these field line values when forwarding a message. (§5.3) | MUST NOT | 5.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-5.3-2` | This means that, aside from the well-known exception noted below, a sender MUST NOT generate multiple field lines with the same name in a message (whether in the headers or trailers) or append a field line when a field line of the same name already exists in the message, unless that field's definition allows multiple field line values to be recombined as a comma-separated list (i.e., at least one alternative of the field's definition allows a comma-separated list, such as an ABNF rule of #(values) defined in Section 5.6.1). (§5.3) | MUST NOT | 5.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-5.3-3` | A server MUST NOT apply a request to the target resource until it receives the entire request header section, since later header field lines might include conditionals, authentication credentials, or deliberately misleading duplicate header fields that could impact request processing. (§5.3) | MUST NOT | 5.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-5.4-1` | A server that receives a request header field line, field value, or set of fields larger than it wishes to process MUST respond with an appropriate 4xx (Client Error) status code. (§5.4) | MUST | 5.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-5.5-1` | When a specific version of HTTP allows such whitespace to appear in a message, a field parsing implementation MUST exclude such whitespace prior to evaluating the field value. (§5.5) | MUST | 5.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-5.5-2` | Field values containing CR, LF, or NUL characters are invalid and dangerous, due to the varying ways that implementations might parse and interpret those characters; a recipient of CR, LF, or NUL within a field value MUST either reject the message or replace each of those characters with SP before further processing or forwarding of that message. (§5.5) | MUST | 5.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-5.6.1.1-1` | In any production that uses the list construct, a sender MUST NOT generate empty list elements. (§5.6.1.1) | MUST NOT | 5.6.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-5.6.1.2-1` | A recipient MUST parse and ignore a reasonable number of empty list elements: enough to handle common mistakes by senders that merge values, but not so much that they could be used as a denial-of- service mechanism. (§5.6.1.2) | MUST | 5.6.1.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-5.6.1.2-2` | In other words, a recipient MUST accept lists that satisfy the following syntax: (§5.6.1.2) | MUST | 5.6.1.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-5.6.3-1` | A sender MUST NOT generate BWS in messages. (§5.6.3) | MUST NOT | 5.6.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-5.6.3-2` | A recipient MUST parse for such bad whitespace and remove it before interpreting the protocol element. (§5.6.3) | MUST | 5.6.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-5.6.4-1` | Recipients that process the value of a quoted-string MUST handle a quoted-pair as if it were replaced by the octet following the backslash. (§5.6.4) | MUST | 5.6.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-5.6.7-1` | A recipient that parses a timestamp value in an HTTP field MUST accept all three HTTP-date formats. (§5.6.7) | MUST | 5.6.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-5.6.7-2` | When a sender generates a field that contains one or more timestamps defined as HTTP-date, the sender MUST generate those timestamps in the IMF-fixdate format. (§5.6.7) | MUST | 5.6.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-5.6.7-3` | A sender MUST NOT generate additional whitespace in an HTTP-date beyond that specifically included as SP in the grammar. (§5.6.7) | MUST NOT | 5.6.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-5.6.7-4` | Recipients of a timestamp value in rfc850-date format, which uses a two-digit year, MUST interpret a timestamp that appears to be more than 50 years in the future as representing the most recent year in the past that had the same last two digits. (§5.6.7) | MUST | 5.6.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-6-1` | However, a client MUST retain knowledge of the request when parsing, interpreting, or caching a corresponding response. (§6) | MUST | 6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-6.2-1` | A client MUST NOT send a version to which it is not conformant. (§6.2) | MUST NOT | 6.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-6.2-2` | A server MUST NOT send a version to which it is not conformant. (§6.2) | MUST NOT | 6.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-6.5.1-1` | A sender MUST NOT generate a trailer field unless the sender knows the corresponding header field name's definition permits the field to be sent in trailers. (§6.5.1) | MUST NOT | 6.5.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-6.5.1-2` | A recipient MUST NOT merge a trailer field into a header section unless the recipient understands the corresponding header field definition and that definition explicitly permits and defines how trailer field values can be safely merged. (§6.5.1) | MUST NOT | 6.5.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-6.5.2-1` | Trailer fields that might be generated more than once during a message MUST be defined as a list-based field even if each member value is only processed once per field line received. (§6.5.2) | MUST | 6.5.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-6.6.1-1` | An origin server with a clock (as defined in Section 5.6.7) MUST generate a Date header field in all 2xx (Successful), 3xx (Redirection), and 4xx (Client Error) responses (§6.6.1) | MUST | 6.6.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-6.6.1-3` | An origin server without a clock MUST NOT generate a Date header field. (§6.6.1) | MUST NOT | 6.6.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-6.6.1-4` | A recipient with a clock that receives a response message without a Date header field MUST record the time it was received and append a corresponding Date header field to the message's header section if it is cached or forwarded downstream. (§6.6.1) | MUST | 6.6.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.1-1` | These forms MUST NOT be used with other methods. (§7.1) | MUST NOT | 7.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.2-1` | A user agent MUST generate a Host header field in a request unless it sends that information as an ":authority" pseudo-header field. (§7.2) | MUST | 7.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.4-1` | Unless the connection is from a trusted gateway, an origin server MUST reject a request if any scheme-specific requirements for the target URI are not met. (§7.4) | MUST | 7.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.4-2` | In particular, a request for an "https" resource MUST be rejected unless it has been received over a connection that has been secured via a certificate valid for that target URI's origin, as defined by Section 4.2.2. (§7.4) | MUST | 7.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.6-1` | An intermediary not acting as a tunnel MUST implement the Connection header field, as specified in Section 7.6.1, and exclude fields from being forwarded that are only intended for the incoming connection. (§7.6) | MUST | 7.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.6-2` | An intermediary MUST NOT forward a message to itself unless it is protected from an infinite request loop. (§7.6) | MUST NOT | 7.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.6.1-1` | When a field aside from Connection is used to supply control information for or about the current connection, the sender MUST list the corresponding field name within the Connection header field. (§7.6.1) | MUST | 7.6.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.6.1-2` | Intermediaries MUST parse a received Connection header field before a message is forwarded and, for each connection-option in this field, remove any header or trailer field(s) from the message with the same name as the connection-option, and then remove the Connection header field itself (or replace it with the intermediary's own control options for the forwarded message). (§7.6.1) | MUST | 7.6.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.6.1-3` | A sender MUST NOT send a connection option corresponding to a field that is intended for all recipients of the content. (§7.6.1) | MUST NOT | 7.6.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.6.2-1` | Each intermediary that receives a TRACE or OPTIONS request containing a Max-Forwards header field MUST check and update its value prior to forwarding the request. (§7.6.2) | MUST | 7.6.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.6.2-2` | If the received value is zero (0), the intermediary MUST NOT forward the request (§7.6.2) | MUST NOT | 7.6.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.6.2-3` | instead, the intermediary MUST respond as the final recipient. (§7.6.2) | MUST | 7.6.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.6.2-4` | If the received Max-Forwards value is greater than zero, the intermediary MUST generate an updated Max-Forwards field in the forwarded message with a field value that is the lesser of a) the received value decremented by one (1) or b) the recipient's maximum supported value for Max-Forwards. (§7.6.2) | MUST | 7.6.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.6.3-1` | A proxy MUST send an appropriate Via header field, as described below, in each message that it forwards. (§7.6.3) | MUST | 7.6.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.6.3-2` | An HTTP-to-HTTP gateway MUST send an appropriate Via header field in each inbound request message (§7.6.3) | MUST | 7.6.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.6.3-4` | A sender MUST NOT combine members that have different received-protocol values. (§7.6.3) | MUST NOT | 7.6.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.7-1` | A proxy MUST NOT change the host name if the target URI contains a fully qualified domain name. (§7.7) | MUST NOT | 7.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.7-2` | A proxy MUST NOT modify the "absolute-path" and "query" parts of the received target URI when forwarding it to the next inbound server except as required by that forwarding protocol. (§7.7) | MUST NOT | 7.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.7-3` | A proxy MUST NOT transform the content (Section 6.4) of a response message that contains a no-transform cache directive (Section 5.2.2.6 of [CACHING]). (§7.7) | MUST NOT | 7.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.8-1` | A server that sends a 101 (Switching Protocols) response MUST send an Upgrade header field to indicate the new protocol(s) to which the connection is being switched (§7.8) | MUST | 7.8 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.8-2` | if multiple protocol layers are being switched, the sender MUST list the protocols in layer-ascending order. (§7.8) | MUST | 7.8 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.8-3` | A server MUST NOT switch to a protocol that was not indicated by the client in the corresponding request's Upgrade header field. (§7.8) | MUST NOT | 7.8 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.8-4` | A server that sends a 426 (Upgrade Required) response MUST send an Upgrade header field to indicate the acceptable protocols, in order of descending preference. (§7.8) | MUST | 7.8 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.8-5` | A server MUST NOT switch protocols unless the received message semantics can be honored by the new protocol; an OPTIONS request can be honored by any protocol. (§7.8) | MUST NOT | 7.8 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.8-6` | A sender of Upgrade MUST also send an "Upgrade" connection option in the Connection header field (Section 7.6.1) to inform intermediaries not to forward this field. (§7.8) | MUST | 7.8 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.8-7` | A server that receives an Upgrade header field in an HTTP/1.0 request MUST ignore that Upgrade field. (§7.8) | MUST | 7.8 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.8-8` | If a server receives both an Upgrade and an Expect header field with the "100-continue" expectation (Section 10.1.1), the server MUST send a 100 (Continue) response before sending a 101 (Switching Protocols) response. (§7.8) | MUST | 7.8 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-8.3.3-1` | The message body is itself a protocol element; a sender MUST generate only CRLF to represent line breaks between body parts. (§8.3.3) | MUST | 8.3.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-8.4-1` | If one or more encodings have been applied to a representation, the sender that applied the encodings MUST generate a Content-Encoding header field that lists the content codings in the order in which they were applied. (§8.4) | MUST | 8.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-8.6-2` | a server MUST NOT send Content-Length in such a response unless its field value equals the decimal number of octets that would have been sent in the content of a response if the same request had used the GET method. (§8.6) | MUST NOT | 8.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-8.6-4` | a server MUST NOT send Content-Length in such a response unless its field value equals the decimal number of octets that would have been sent in the content of a 200 (OK) response to the same request. (§8.6) | MUST NOT | 8.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-8.6-5` | A server MUST NOT send a Content-Length header field in any response with a status code of 1xx (Informational) or 204 (No Content). (§8.6) | MUST NOT | 8.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-8.6-6` | A server MUST NOT send a Content-Length header field in any 2xx (Successful) response to a CONNECT request (Section 9.3.6). (§8.6) | MUST NOT | 8.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-8.6-7` | Since there is no predefined limit to the length of content, a recipient MUST anticipate potentially large decimal numerals and prevent parsing errors due to integer conversion overflows or precision loss due to integer conversion (Section 17.5). (§8.6) | MUST | 8.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-8.6-8` | As a result, a sender MUST NOT forward a message with a Content- Length header field value that is known to be incorrect. (§8.6) | MUST NOT | 8.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-8.6-9` | Likewise, a sender MUST NOT forward a message with a Content-Length header field value that does not match the ABNF above (§8.6) | MUST NOT | 8.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-8.7-1` | An origin server that receives a Content-Location field in a request message MUST treat the information as transitory request context rather than as metadata to be saved verbatim as part of the representation. (§8.7) | MUST | 8.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-8.7-2` | However, an origin server MUST NOT use such context information to alter the request semantics. (§8.7) | MUST NOT | 8.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-8.8.2.1-1` | An origin server with a clock (as defined in Section 5.6.7) MUST NOT generate a Last-Modified date that is later than the server's time of message origination (Date, Section 6.6.1). (§8.8.2.1) | MUST NOT | 8.8.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-8.8.2.1-2` | If the last modification time is derived from implementation-specific metadata that evaluates to some time in the future, according to the origin server's clock, then the origin server MUST replace that value with the message origination date. (§8.8.2.1) | MUST | 8.8.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-8.8.2.1-3` | An origin server without a clock MUST NOT generate a Last-Modified date for a response unless that date value was assigned to the resource by some other system (presumably one with a clock). (§8.8.2.1) | MUST NOT | 8.8.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-8.8.3-1` | If an origin server provides an entity tag for a representation and the generation of that entity tag does not satisfy all of the characteristics of a strong validator (Section 8.8.1), then the origin server MUST mark the entity tag as weak by prefixing its opaque value with "W/" (case-sensitive). (§8.8.3) | MUST | 8.8.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-9.1-1` | All general-purpose servers MUST support the methods GET and HEAD. (§9.1) | MUST | 9.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-9.2.1-1` | If the purpose of such a resource is to perform an unsafe action, then the resource owner MUST disable or disallow that action when it is accessed using a safe request method. (§9.2.1) | MUST | 9.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-9.2.2-1` | A proxy MUST NOT automatically retry non-idempotent requests. (§9.2.2) | MUST NOT | 9.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-9.3.2-1` | The HEAD method is identical to GET except that the server MUST NOT send content in the response. (§9.3.2) | MUST NOT | 9.3.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-9.3.4-1` | If the target resource does not have a current representation and the PUT successfully creates one, then the origin server MUST inform the user agent by sending a 201 (Created) response. (§9.3.4) | MUST | 9.3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-9.3.4-2` | If the target resource does have a current representation and that representation is successfully modified in accordance with the state of the enclosed representation, then the origin server MUST send either a 200 (OK) or a 204 (No Content) response to indicate successful completion of the request. (§9.3.4) | MUST | 9.3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-9.3.4-3` | An origin server MUST NOT send a validator field (Section 8.8), such as an ETag or Last-Modified field, in a successful response to PUT unless the request's representation data was saved without any transformation applied to the content (i.e., the resource's new representation data is identical to the content received in the PUT request) and the validator field value reflects the new representation. (§9.3.4) | MUST NOT | 9.3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-9.3.4-4` | If the origin server will not make the requested PUT state change to the target resource and instead wishes to have it applied to a different resource, such as when the resource has been moved to a different URI, then the origin server MUST send an appropriate 3xx (Redirection) response (§9.3.4) | MUST | 9.3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-9.3.6-1` | There is no default port; a client MUST send the port number even if the CONNECT request is based on a URI reference that contains an authority component with an elided port (Section 4.1). (§9.3.6) | MUST | 9.3.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-9.3.6-2` | A server MUST reject a CONNECT request that targets an empty or invalid port number, typically by responding with a 400 (Bad Request) status code. (§9.3.6) | MUST | 9.3.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-9.3.6-3` | A tunnel is closed when a tunnel intermediary detects that either side has closed its connection: the intermediary MUST attempt to send any outstanding data that came from the closed side to the other side, close both connections, and then discard any remaining data left undelivered. (§9.3.6) | MUST | 9.3.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-9.3.6-4` | A server MUST NOT send any Transfer-Encoding or Content-Length header fields in a 2xx (Successful) response to CONNECT. (§9.3.6) | MUST NOT | 9.3.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-9.3.6-5` | A client MUST ignore any Content-Length or Transfer-Encoding header fields received in a successful response to CONNECT. (§9.3.6) | MUST | 9.3.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-9.3.7-1` | A proxy MUST NOT generate a Max-Forwards header field while forwarding a request unless that request was received with a Max-Forwards field. (§9.3.7) | MUST NOT | 9.3.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-9.3.7-2` | A client that generates an OPTIONS request containing content MUST send a valid Content-Type header field describing the representation media type. (§9.3.7) | MUST | 9.3.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-9.3.8-1` | A client MUST NOT generate fields in a TRACE request containing sensitive data that might be disclosed by the response. (§9.3.8) | MUST NOT | 9.3.8 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-9.3.8-2` | A client MUST NOT send content in a TRACE request. (§9.3.8) | MUST NOT | 9.3.8 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-10.1.1-1` | A client MUST NOT generate a 100-continue expectation in a request that does not include content. (§10.1.1) | MUST NOT | 10.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-10.1.1-2` | A client that will wait for a 100 (Continue) response before sending the request content MUST send an Expect header field containing a 100-continue expectation. (§10.1.1) | MUST | 10.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-10.1.1-3` | A server that receives a 100-continue expectation in an HTTP/1.0 request MUST ignore that expectation. (§10.1.1) | MUST | 10.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-10.1.1-4` | A server that sends a 100 (Continue) response MUST ultimately send a final status code, once it receives and processes the request content, unless the connection is closed prematurely. (§10.1.1) | MUST | 10.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-10.1.1-5` | Upon receiving an HTTP/1.1 (or later) request that has a method, target URI, and complete header section that contains a 100-continue expectation and an indication that request content will follow, an origin server MUST send either: (§10.1.1) | MUST | 10.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-10.1.1-6` | The origin server MUST NOT wait for the content before sending the 100 (Continue) response. (§10.1.1) | MUST NOT | 10.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-10.1.1-7` | Upon receiving an HTTP/1.1 (or later) request that has a method, target URI, and complete header section that contains a 100-continue expectation and indicates a request content will follow, a proxy MUST either: (§10.1.1) | MUST | 10.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-10.1.3-1` | A user agent MUST NOT include the fragment and userinfo components of the URI reference [URI], if any, when generating the Referer field value. (§10.1.3) | MUST NOT | 10.1.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-10.1.3-2` | If the target URI was obtained from a source that does not have its own URI (e.g., input from the user keyboard, or an entry within the user's bookmarks/favorites), the user agent MUST either exclude the Referer header field or send it with a value of "about:blank". (§10.1.3) | MUST | 10.1.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-10.1.3-3` | A user agent MUST NOT send a Referer header field in an unsecured HTTP request if the referring resource was accessed with a secure protocol. (§10.1.3) | MUST NOT | 10.1.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-10.1.4-1` | A sender of TE MUST also send a "TE" connection option within the Connection header field (Section 7.6.1) to inform intermediaries not to forward this field. (§10.1.4) | MUST | 10.1.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-10.1.5-2` | a sender MUST NOT generate advertising or other nonessential information within the product identifier. (§10.1.5) | MUST NOT | 10.1.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-10.2.1-1` | An origin server MUST generate an Allow header field in a 405 (Method Not Allowed) response (§10.2.1) | MUST | 10.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-10.2.1-3` | A proxy MUST NOT modify the Allow header field -- it does not need to understand all of the indicated methods in order to handle them according to the generic message handling rules. (§10.2.1) | MUST NOT | 10.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-10.2.2-1` | If the Location value provided in a 3xx (Redirection) response does not have a fragment component, a user agent MUST process the redirection as if the value inherits the fragment component of the URI reference used to generate the target URI (i.e., the redirection inherits the original reference's fragment, if any). (§10.2.2) | MUST | 10.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-11.2-1` | Authentication parameters are name/value pairs, where the name token is matched case-insensitively and each parameter name MUST only occur once per challenge. (§11.2) | MUST | 11.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-11.5-1` | For historical reasons, a sender MUST only generate the quoted-string syntax. (§11.5) | MUST | 11.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-11.6.1-1` | A server generating a 401 (Unauthorized) response MUST send a WWW- Authenticate header field containing at least one challenge. (§11.6.1) | MUST | 11.6.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-11.6.1-2` | A proxy forwarding a response MUST NOT modify any WWW-Authenticate header fields in that response. (§11.6.1) | MUST NOT | 11.6.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-11.6.2-1` | A proxy forwarding a request MUST NOT modify any Authorization header fields in that request. (§11.6.2) | MUST NOT | 11.6.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-11.7.1-1` | A proxy MUST send at least one Proxy-Authenticate header field in each 407 (Proxy Authentication Required) response that it generates. (§11.7.1) | MUST | 11.7.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-12.4.2-1` | A sender of qvalue MUST NOT generate more than three digits after the decimal point. (§12.4.2) | MUST NOT | 12.4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-12.5.3-1` | In order to avoid confusion with issues related to media types, servers that fail a request with a 415 status for reasons unrelated to content codings MUST NOT include the Accept- Encoding header field. (§12.5.3) | MUST NOT | 12.5.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-12.5.4-1` | A user agent that does not provide such control to the user MUST NOT send an Accept- Language header field. (§12.5.4) | MUST NOT | 12.5.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-12.5.5-1` | A proxy MUST NOT generate "*" in a Vary field value. (§12.5.5) | MUST NOT | 12.5.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-12.5.5-2` | To inform cache recipients that they MUST NOT use this response to satisfy a later request unless the later request has the same values for the listed header fields as the original request (Section 4.1 of [CACHING]) or reuse of the response has been validated by the origin server. (§12.5.5) | MUST NOT | 12.5.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.1-1` | An origin server MUST use the strong comparison function when comparing entity tags for If-Match (Section 8.8.3.2), since the client intends this precondition to prevent the method from being applied if there have been any changes to the representation data. (§13.1.1) | MUST | 13.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.1-2` | When an origin server receives a request that selects a representation and that request includes an If-Match header field, the origin server MUST evaluate the If-Match condition per Section 13.2 prior to performing the method. (§13.1.1) | MUST | 13.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.1-3` | An origin server that evaluates an If-Match condition MUST NOT perform the requested method if the condition evaluates to false. (§13.1.1) | MUST NOT | 13.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.2-1` | A recipient MUST use the weak comparison function when comparing entity tags for If-None-Match (Section 8.8.3.2), since weak entity tags can be used for cache validation even if there have been changes to the representation data. (§13.1.2) | MUST | 13.1.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.2-3` | When an origin server receives a request that selects a representation and that request includes an If-None-Match header field, the origin server MUST evaluate the If-None-Match condition per Section 13.2 prior to performing the method. (§13.1.2) | MUST | 13.1.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.2-4` | An origin server that evaluates an If-None-Match condition MUST NOT perform the requested method if the condition evaluates to false (§13.1.2) | MUST NOT | 13.1.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.2-5` | instead, the origin server MUST respond with either a) the 304 (Not Modified) status code if the request method is GET or HEAD or b) the 412 (Precondition Failed) status code for all other request methods. (§13.1.2) | MUST | 13.1.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.3-1` | A recipient MUST ignore If-Modified-Since if the request contains an If-None-Match header field; the condition in If-None-Match is considered to be a more accurate replacement for the condition in If- Modified-Since, and the two are only combined for the sake of interoperating with older intermediaries that might not implement If-None-Match. (§13.1.3) | MUST | 13.1.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.3-2` | A recipient MUST ignore the If-Modified-Since header field if the received field value is not a valid HTTP-date, the field value has more than one member, or if the request method is neither GET nor HEAD. (§13.1.3) | MUST | 13.1.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.3-3` | A recipient MUST ignore the If-Modified-Since header field if the resource does not have a modification date available. (§13.1.3) | MUST | 13.1.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.3-4` | A recipient MUST interpret an If-Modified-Since field value's timestamp in terms of the origin server's clock. (§13.1.3) | MUST | 13.1.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.4-1` | A recipient MUST ignore If-Unmodified-Since if the request contains an If-Match header field; the condition in If-Match is considered to be a more accurate replacement for the condition in If-Unmodified- Since, and the two are only combined for the sake of interoperating with older intermediaries that might not implement If-Match. (§13.1.4) | MUST | 13.1.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.4-2` | A recipient MUST ignore the If-Unmodified-Since header field if the received field value is not a valid HTTP-date (including when the field value appears to be a list of dates). (§13.1.4) | MUST | 13.1.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.4-3` | A recipient MUST ignore the If-Unmodified-Since header field if the resource does not have a modification date available. (§13.1.4) | MUST | 13.1.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.4-4` | A recipient MUST interpret an If-Unmodified-Since field value's timestamp in terms of the origin server's clock. (§13.1.4) | MUST | 13.1.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.4-5` | When an origin server receives a request that selects a representation and that request includes an If-Unmodified-Since header field without an If-Match header field, the origin server MUST evaluate the If-Unmodified-Since condition per Section 13.2 prior to performing the method. (§13.1.4) | MUST | 13.1.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.4-6` | An origin server that evaluates an If-Unmodified-Since condition MUST NOT perform the requested method if the condition evaluates to false. (§13.1.4) | MUST NOT | 13.1.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.5-1` | A client MUST NOT generate an If-Range header field in a request that does not contain a Range header field. (§13.1.5) | MUST NOT | 13.1.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.5-2` | A server MUST ignore an If- Range header field received in a request that does not contain a Range header field. (§13.1.5) | MUST | 13.1.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.5-3` | An origin server MUST ignore an If-Range header field received in a request for a target resource that does not support Range requests. (§13.1.5) | MUST | 13.1.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.5-4` | A client MUST NOT generate an If-Range header field containing an entity tag that is marked as weak. (§13.1.5) | MUST NOT | 13.1.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.5-5` | A client MUST NOT generate an If- Range header field containing an HTTP-date unless the client has no entity tag for the corresponding representation and the date is a strong validator in the sense defined by Section 8.8.2.2. (§13.1.5) | MUST NOT | 13.1.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.5-6` | A server that receives an If-Range header field on a Range request MUST evaluate the condition per Section 13.2 prior to performing the method. (§13.1.5) | MUST | 13.1.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.5-7` | A recipient of an If-Range header field MUST ignore the Range header field if the If-Range condition evaluates to false. (§13.1.5) | MUST | 13.1.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.2.1-1` | Except when excluded below, a recipient cache or origin server MUST evaluate received request preconditions after it has successfully performed its normal request checks and just before it would process the request content (if any) or perform the action associated with the request method. (§13.2.1) | MUST | 13.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.2.1-2` | A server MUST ignore all received preconditions if its response to the same request without those conditions, prior to processing the request content, would have been a status code other than a 2xx (Successful) or 412 (Precondition Failed). (§13.2.1) | MUST | 13.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.2.1-3` | A server that is not the origin server for the target resource and cannot act as a cache for requests on the target resource MUST NOT evaluate the conditional request header fields defined by this specification (§13.2.1) | MUST NOT | 13.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.2.1-4` | it MUST forward them if the request is forwarded, since the generating client intends that they be evaluated by a server that can provide a current representation. (§13.2.1) | MUST | 13.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.2.1-5` | Likewise, a server MUST ignore the conditional request header fields defined by this specification when received with a request method that does not involve the selection or modification of a selected representation, such as CONNECT, OPTIONS, or TRACE. (§13.2.1) | MUST | 13.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.2.2-1` | A recipient cache or origin server MUST evaluate the request preconditions defined by this specification in the following order: (§13.2.2) | MUST | 13.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-14.1.2-1` | Since there is no predefined limit to the length of content, recipients MUST anticipate potentially large decimal numerals and prevent parsing errors due to integer conversion overflows. (§14.1.2) | MUST | 14.1.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-14.2-1` | A server MUST ignore a Range header field received with a request method that is unrecognized or for which range handling is not defined. (§14.2) | MUST | 14.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-14.2-2` | An origin server MUST ignore a Range header field that contains a range unit it does not understand. (§14.2) | MUST | 14.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-14.3-1` | Conversely, a client MUST NOT assume that receiving an Accept-Ranges field means that future range requests will return partial responses. (§14.3) | MUST NOT | 14.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-14.4-1` | If a 206 (Partial Content) response contains a Content-Range header field with a range unit (Section 14.1) that the recipient does not understand, the recipient MUST NOT attempt to recombine it with a stored representation. (§14.4) | MUST NOT | 14.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-14.4-2` | A server MUST ignore a Content-Range header field received in a request with a method for which Content-Range support is not defined. (§14.4) | MUST | 14.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-14.4-3` | The recipient of an invalid Content-Range MUST NOT attempt to recombine the received content with a stored representation. (§14.4) | MUST NOT | 14.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15-1` | However, a client MUST understand the class of any status code, as indicated by the first digit, and treat an unrecognized status code as being equivalent to the x00 status code of that class. (§15) | MUST | 15 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.2-1` | Since HTTP/1.0 did not define any 1xx status codes, a server MUST NOT send a 1xx response to an HTTP/1.0 client. (§15.2) | MUST NOT | 15.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.2-2` | A client MUST be able to parse one or more 1xx responses received prior to a final response, even if the client does not expect one. (§15.2) | MUST | 15.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.2-3` | A proxy MUST forward 1xx responses unless the proxy itself requested the generation of the 1xx response. (§15.2) | MUST | 15.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.2.2-1` | The server MUST generate an Upgrade header field in the response that indicates which protocol(s) will be in effect after this response. (§15.2.2) | MUST | 15.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.3.6-1` | Since the 205 status code implies that no additional content will be provided, a server MUST NOT generate content in a 205 response. (§15.3.6) | MUST NOT | 15.3.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.3.7-1` | A client MUST inspect a 206 response's Content-Type and Content-Range field(s) to determine what parts are enclosed and whether additional requests are needed. (§15.3.7) | MUST | 15.3.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.3.7-2` | A server that generates a 206 response MUST generate the following header fields, in addition to those required in the subsections below, if the field would have been sent in a 200 (OK) response to the same request: Date, Cache-Control, ETag, Expires, Content-Location, and Vary. (§15.3.7) | MUST | 15.3.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.3.7-3` | Otherwise, a sender MUST generate all of the representation header fields that would have been sent in a 200 (OK) response to the same request. (§15.3.7) | MUST | 15.3.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.3.7.1-1` | If a single part is being transferred, the server generating the 206 response MUST generate a Content-Range header field, describing what range of the selected representation is enclosed, and a content consisting of the range. (§15.3.7.1) | MUST | 15.3.7.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.3.7.2-1` | If multiple parts are being transferred, the server generating the 206 response MUST generate "multipart/byteranges" content, as defined in Section 14.6, and a Content-Type header field containing the "multipart/byteranges" media type and its required boundary parameter. (§15.3.7.2) | MUST | 15.3.7.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.3.7.2-2` | To avoid confusion with single-part responses, a server MUST NOT generate a Content-Range header field in the HTTP header section of a multiple part response (this field will be sent in each part instead). (§15.3.7.2) | MUST NOT | 15.3.7.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.3.7.2-3` | Within the header area of each body part in the multipart content, the server MUST generate a Content-Range header field corresponding to the range being enclosed in that body part. (§15.3.7.2) | MUST | 15.3.7.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.3.7.2-4` | A server MUST NOT generate a multipart response to a request for a single range, since a client that does not request multiple parts might not support multipart responses. (§15.3.7.2) | MUST NOT | 15.3.7.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.3.7.2-5` | A client that cannot process a "multipart/byteranges" response MUST NOT generate a request that asks for multiple ranges. (§15.3.7.2) | MUST NOT | 15.3.7.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.3.7.2-6` | A client that receives a multipart response MUST inspect the Content-Range header field present in each body part in order to determine which range is contained in that body part; a client cannot rely on receiving the same ranges that it requested, nor the same order that it requested. (§15.3.7.2) | MUST | 15.3.7.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.3.7.3-1` | If all of the matching stored responses are 206 responses, then the stored response with the most recent header fields is used as the source of header fields for the combined response, except that the client MUST use other header fields provided in the new response, aside from Content-Range, to replace all instances of the corresponding header fields in the stored response. (§15.3.7.3) | MUST | 15.3.7.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.3.7.3-2` | If the union consists of the entire range of the representation, then the client MUST process the combined response as if it were a complete 200 (OK) response, including a Content-Length header field that reflects the complete length. (§15.3.7.3) | MUST | 15.3.7.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.3.7.3-3` | Otherwise, the client MUST process the set of continuous ranges as one of the following: an incomplete 200 (OK) response if the combined response is a prefix of the representation, a single 206 (Partial Content) response containing "multipart/byteranges" content, or multiple 206 (Partial Content) responses, each with one continuous range that is indicated by a Content-Range header field. (§15.3.7.3) | MUST | 15.3.7.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.4.5-1` | The server generating a 304 response MUST generate any of the following header fields that would have been sent in a 200 (OK) response to the same request: (§15.4.5) | MUST | 15.4.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.4.8-1` | The 307 (Temporary Redirect) status code indicates that the target resource resides temporarily under a different URI and the user agent MUST NOT change the request method if it performs an automatic redirection to that URI. (§15.4.8) | MUST NOT | 15.4.8 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.5.2-1` | The server generating a 401 response MUST send a WWW-Authenticate header field (Section 11.6.1) containing at least one challenge applicable to the target resource. (§15.5.2) | MUST | 15.5.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.5.6-1` | The origin server MUST generate an Allow header field in a 405 response containing a list of the target resource's currently supported methods. (§15.5.6) | MUST | 15.5.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.5.8-1` | The proxy MUST send a Proxy-Authenticate header field (Section 11.7.1) containing a challenge applicable to that proxy for the request. (§15.5.8) | MUST | 15.5.8 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.5.20-1` | A proxy MUST NOT generate a 421 response. (§15.5.20) | MUST NOT | 15.5.20 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-15.5.22-1` | The server MUST send an Upgrade header field in a 426 response to indicate the required protocol(s) (Section 7.8). (§15.5.22) | MUST | 15.5.22 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-16.1.1-1` | HTTP method registrations MUST include the following fields: (§16.1.1) | MUST | 16.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-16.2.1-1` | A registration MUST include the following fields: (§16.2.1) | MUST | 16.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-16.3.1-1` | It MUST conform to the field-name syntax defined in Section 5.1 (§16.3.1) | MUST | 16.3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-16.4.1-1` | Registrations MUST include the following fields: (§16.4.1) | MUST | 16.4.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-16.4.2-1` | HTTP authentication is presumed to be stateless: all of the information necessary to authenticate a request MUST be provided in the request, rather than be dependent on the server remembering prior requests. (§16.4.2) | MUST | 16.4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-16.4.2-2` | New schemes MUST NOT use it in a way incompatible with that definition. (§16.4.2) | MUST NOT | 16.4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-16.5.1-1` | Registration of an HTTP Range Unit MUST include the following fields: (§16.5.1) | MUST | 16.5.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-16.6.1-1` | Content coding registrations MUST include the following fields: (§16.6.1) | MUST | 16.6.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-16.6.1-2` | Names of content codings MUST NOT overlap with names of transfer codings (per the "HTTP Transfer Coding Registry" located at <https://www.iana.org/assignments/http-parameters/>) unless the encoding transformation is identical (as is the case for the compression codings defined in Section 8.4.1). (§16.6.1) | MUST NOT | 16.6.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-16.6.1-3` | Values to be added to this namespace require IETF Review (see Section 4.8 of [RFC8126]) and MUST conform to the purpose of content coding defined in Section 8.4.1. (§16.6.1) | MUST | 16.6.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-16.7-1` | The registration MUST name a responsible party for the registration. (§16.7) | MUST | 16.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-16.7-2` | The registration MUST name a point of contact. (§16.7) | MUST | 16.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-4.3.4-7` | SHOULD terminate the connection (with a bad certificate error). (§4.3.4) | SHOULD | 4.3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-10.1.5-1` | A sender SHOULD limit generated product identifiers to what is necessary to identify the product (§10.1.5) | SHOULD | 10.1.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-13.1.2-2` | When a client desires to update one or more stored responses that have entity tags, the client SHOULD generate an If-None-Match header field containing a list of those entity tags when making a GET request; this allows recipient servers to send a 304 (Not Modified) response to indicate when one of those stored responses matches the selected representation. (§13.1.2) | SHOULD | 13.1.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-16.3.1-2` | it SHOULD be restricted to just letters, digits, and hyphen ('-') characters, with the first character being a letter. (§16.3.1) | SHOULD | 16.3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-4.3.4-8` | Automated clients MAY provide a configuration setting that disables this check (§4.3.4) | MAY | 4.3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-6.6.1-2` | MAY generate a Date header field in 1xx (Informational) and 5xx (Server Error) responses. (§6.6.1) | MAY | 6.6.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-7.6.3-3` | MAY send a Via header field in forwarded response messages. (§7.6.3) | MAY | 7.6.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-8.6-1` | A server MAY send a Content-Length header field in a response to a HEAD request (Section 9.3.2) (§8.6) | MAY | 8.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-8.6-3` | A server MAY send a Content-Length header field in a 304 (Not Modified) response to a conditional GET request (Section 15.4.5) (§8.6) | MAY | 8.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-8.6-10` | a recipient of a Content-Length header field value consisting of the same decimal value repeated as a comma-separated list (e.g, "Content-Length: 42, 42") MAY either reject the message as invalid or replace that invalid field value with a single instance of the decimal value, since this likely indicates that a duplicate was generated or combined by an upstream message processor. (§8.6) | MAY | 8.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-9.3.4-5` | the user agent MAY then make its own decision regarding whether or not to redirect the request. (§9.3.4) | MAY | 9.3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9110-10.2.1-2` | MAY do so in any other response. (§10.2.1) | MAY | 10.2.1 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC9110-2.2-1`](#rfc9110-2.2-1) A sender MUST NOT generate protocol elements that do not match the grammar defined by the corresponding ABNF rules. (§2.2) | no test | no test carries this requirement id |
| [`RFC9110-2.2-2`](#rfc9110-2.2-2) Within a given message, a sender MUST NOT generate protocol elements or syntax alternatives that are only allowed to be generated by participants in other roles (i.e., a role that the sender does not have for that message). (§2.2) | no test | no test carries this requirement id |
| [`RFC9110-2.3-1`](#rfc9110-2.3-1) At a minimum, a recipient MUST be able to parse and process protocol element lengths that are at least as long as the values that it generates for those same protocol elements in other messages. (§2.3) | no test | no test carries this requirement id |
| [`RFC9110-2.4-1`](#rfc9110-2.4-1) A recipient MUST interpret a received protocol element according to the semantics defined for it by this specification, including extensions to this specification, unless the recipient has determined (through experience or configuration) that the sender incorrectly implements what is implied by those semantics. (§2.4) | no test | no test carries this requirement id |
| [`RFC9110-3.3-1`](#rfc9110-3.3-1) As a result, a server MUST NOT assume that two requests on the same connection are from the same user agent unless the connection is secured and specific to that agent. (§3.3) | no test | no test carries this requirement id |
| [`RFC9110-4.2.1-1`](#rfc9110-4.2.1-1) A sender MUST NOT generate an "http" URI with an empty host identifier. (§4.2.1) | no test | no test carries this requirement id |
| [`RFC9110-4.2.1-2`](#rfc9110-4.2.1-2) A recipient that processes such a URI reference MUST reject it as invalid. (§4.2.1) | no test | no test carries this requirement id |
| [`RFC9110-4.2.2-1`](#rfc9110-4.2.2-1) A sender MUST NOT generate an "https" URI with an empty host identifier. (§4.2.2) | no test | no test carries this requirement id |
| [`RFC9110-4.2.2-2`](#rfc9110-4.2.2-2) A recipient that processes such a URI reference MUST reject it as invalid. (§4.2.2) | no test | no test carries this requirement id |
| [`RFC9110-4.2.2-3`](#rfc9110-4.2.2-3) A client MUST ensure that its HTTP requests for an "https" resource are secured, prior to being communicated, and that it only accepts secured responses to those requests. (§4.2.2) | no test | no test carries this requirement id |
| [`RFC9110-4.2.4-1`](#rfc9110-4.2.4-1) A sender MUST NOT generate the userinfo subcomponent (and its "@" delimiter) when an "http" or "https" URI reference is generated within a message as a target URI or field value. (§4.2.4) | no test | no test carries this requirement id |
| [`RFC9110-4.3.4-1`](#rfc9110-4.3.4-1) To establish a secured connection to dereference a URI, a client MUST verify that the service's identity is an acceptable match for the URI's origin server. (§4.3.4) | no test | no test carries this requirement id |
| [`RFC9110-4.3.4-2`](#rfc9110-4.3.4-2) In general, a client MUST verify the service identity using the verification process defined in Section 6 of [RFC6125]. (§4.3.4) | no test | no test carries this requirement id |
| [`RFC9110-4.3.4-3`](#rfc9110-4.3.4-3) The client MUST construct a reference identity from the service's host: if the host is a literal IP address (Section 4.3.5), the reference identity is an IP-ID, otherwise the host is a name and the reference identity is a DNS-ID. (§4.3.4) | no test | no test carries this requirement id |
| [`RFC9110-4.3.4-4`](#rfc9110-4.3.4-4) A reference identity of type CN-ID MUST NOT be used by clients. (§4.3.4) | no test | no test carries this requirement id |
| [`RFC9110-4.3.4-5`](#rfc9110-4.3.4-5) If the certificate is not valid for the target URI's origin, a user agent MUST either obtain confirmation from the user before proceeding (see Section 3.5) or terminate the connection with a bad certificate error. (§4.3.4) | no test | no test carries this requirement id |
| [`RFC9110-4.3.4-6`](#rfc9110-4.3.4-6) Automated clients MUST log the error to an appropriate audit log (if available) (§4.3.4) | no test | no test carries this requirement id |
| [`RFC9110-4.3.4-9`](#rfc9110-4.3.4-9) MUST provide a setting which enables it. (§4.3.4) | no test | no test carries this requirement id |
| [`RFC9110-5.1-1`](#rfc9110-5.1-1) A proxy MUST forward unrecognized header fields unless the field name is listed in the Connection header field (Section 7.6.1) or the proxy is specifically configured to block, or otherwise transform, such fields. (§5.1) | no test | no test carries this requirement id |
| [`RFC9110-5.3-1`](#rfc9110-5.3-1) The order in which field lines with the same name are received is therefore significant to the interpretation of the field value; a proxy MUST NOT change the order of these field line values when forwarding a message. (§5.3) | no test | no test carries this requirement id |
| [`RFC9110-5.3-2`](#rfc9110-5.3-2) This means that, aside from the well-known exception noted below, a sender MUST NOT generate multiple field lines with the same name in a message (whether in the headers or trailers) or append a field line when a field line of the same name already exists in the message, unless that field's definition allows multiple field line values to be recombined as a comma-separated list (i.e., at least one alternative of the field's definition allows a comma-separated list, such as an ABNF rule of #(values) defined in Section 5.6.1). (§5.3) | no test | no test carries this requirement id |
| [`RFC9110-5.3-3`](#rfc9110-5.3-3) A server MUST NOT apply a request to the target resource until it receives the entire request header section, since later header field lines might include conditionals, authentication credentials, or deliberately misleading duplicate header fields that could impact request processing. (§5.3) | no test | no test carries this requirement id |
| [`RFC9110-5.4-1`](#rfc9110-5.4-1) A server that receives a request header field line, field value, or set of fields larger than it wishes to process MUST respond with an appropriate 4xx (Client Error) status code. (§5.4) | no test | no test carries this requirement id |
| [`RFC9110-5.5-1`](#rfc9110-5.5-1) When a specific version of HTTP allows such whitespace to appear in a message, a field parsing implementation MUST exclude such whitespace prior to evaluating the field value. (§5.5) | no test | no test carries this requirement id |
| [`RFC9110-5.5-2`](#rfc9110-5.5-2) Field values containing CR, LF, or NUL characters are invalid and dangerous, due to the varying ways that implementations might parse and interpret those characters; a recipient of CR, LF, or NUL within a field value MUST either reject the message or replace each of those characters with SP before further processing or forwarding of that message. (§5.5) | no test | no test carries this requirement id |
| [`RFC9110-5.6.1.1-1`](#rfc9110-5.6.1.1-1) In any production that uses the list construct, a sender MUST NOT generate empty list elements. (§5.6.1.1) | no test | no test carries this requirement id |
| [`RFC9110-5.6.1.2-1`](#rfc9110-5.6.1.2-1) A recipient MUST parse and ignore a reasonable number of empty list elements: enough to handle common mistakes by senders that merge values, but not so much that they could be used as a denial-of- service mechanism. (§5.6.1.2) | no test | no test carries this requirement id |
| [`RFC9110-5.6.1.2-2`](#rfc9110-5.6.1.2-2) In other words, a recipient MUST accept lists that satisfy the following syntax: (§5.6.1.2) | no test | no test carries this requirement id |
| [`RFC9110-5.6.3-1`](#rfc9110-5.6.3-1) A sender MUST NOT generate BWS in messages. (§5.6.3) | no test | no test carries this requirement id |
| [`RFC9110-5.6.3-2`](#rfc9110-5.6.3-2) A recipient MUST parse for such bad whitespace and remove it before interpreting the protocol element. (§5.6.3) | no test | no test carries this requirement id |
| [`RFC9110-5.6.4-1`](#rfc9110-5.6.4-1) Recipients that process the value of a quoted-string MUST handle a quoted-pair as if it were replaced by the octet following the backslash. (§5.6.4) | no test | no test carries this requirement id |
| [`RFC9110-5.6.7-1`](#rfc9110-5.6.7-1) A recipient that parses a timestamp value in an HTTP field MUST accept all three HTTP-date formats. (§5.6.7) | no test | no test carries this requirement id |
| [`RFC9110-5.6.7-2`](#rfc9110-5.6.7-2) When a sender generates a field that contains one or more timestamps defined as HTTP-date, the sender MUST generate those timestamps in the IMF-fixdate format. (§5.6.7) | no test | no test carries this requirement id |
| [`RFC9110-5.6.7-3`](#rfc9110-5.6.7-3) A sender MUST NOT generate additional whitespace in an HTTP-date beyond that specifically included as SP in the grammar. (§5.6.7) | no test | no test carries this requirement id |
| [`RFC9110-5.6.7-4`](#rfc9110-5.6.7-4) Recipients of a timestamp value in rfc850-date format, which uses a two-digit year, MUST interpret a timestamp that appears to be more than 50 years in the future as representing the most recent year in the past that had the same last two digits. (§5.6.7) | no test | no test carries this requirement id |
| [`RFC9110-6-1`](#rfc9110-6-1) However, a client MUST retain knowledge of the request when parsing, interpreting, or caching a corresponding response. (§6) | no test | no test carries this requirement id |
| [`RFC9110-6.2-1`](#rfc9110-6.2-1) A client MUST NOT send a version to which it is not conformant. (§6.2) | no test | no test carries this requirement id |
| [`RFC9110-6.2-2`](#rfc9110-6.2-2) A server MUST NOT send a version to which it is not conformant. (§6.2) | no test | no test carries this requirement id |
| [`RFC9110-6.5.1-1`](#rfc9110-6.5.1-1) A sender MUST NOT generate a trailer field unless the sender knows the corresponding header field name's definition permits the field to be sent in trailers. (§6.5.1) | no test | no test carries this requirement id |
| [`RFC9110-6.5.1-2`](#rfc9110-6.5.1-2) A recipient MUST NOT merge a trailer field into a header section unless the recipient understands the corresponding header field definition and that definition explicitly permits and defines how trailer field values can be safely merged. (§6.5.1) | no test | no test carries this requirement id |
| [`RFC9110-6.5.2-1`](#rfc9110-6.5.2-1) Trailer fields that might be generated more than once during a message MUST be defined as a list-based field even if each member value is only processed once per field line received. (§6.5.2) | no test | no test carries this requirement id |
| [`RFC9110-6.6.1-1`](#rfc9110-6.6.1-1) An origin server with a clock (as defined in Section 5.6.7) MUST generate a Date header field in all 2xx (Successful), 3xx (Redirection), and 4xx (Client Error) responses (§6.6.1) | no test | no test carries this requirement id |
| [`RFC9110-6.6.1-3`](#rfc9110-6.6.1-3) An origin server without a clock MUST NOT generate a Date header field. (§6.6.1) | no test | no test carries this requirement id |
| [`RFC9110-6.6.1-4`](#rfc9110-6.6.1-4) A recipient with a clock that receives a response message without a Date header field MUST record the time it was received and append a corresponding Date header field to the message's header section if it is cached or forwarded downstream. (§6.6.1) | no test | no test carries this requirement id |
| [`RFC9110-7.1-1`](#rfc9110-7.1-1) These forms MUST NOT be used with other methods. (§7.1) | no test | no test carries this requirement id |
| [`RFC9110-7.2-1`](#rfc9110-7.2-1) A user agent MUST generate a Host header field in a request unless it sends that information as an ":authority" pseudo-header field. (§7.2) | no test | no test carries this requirement id |
| [`RFC9110-7.4-1`](#rfc9110-7.4-1) Unless the connection is from a trusted gateway, an origin server MUST reject a request if any scheme-specific requirements for the target URI are not met. (§7.4) | no test | no test carries this requirement id |
| [`RFC9110-7.4-2`](#rfc9110-7.4-2) In particular, a request for an "https" resource MUST be rejected unless it has been received over a connection that has been secured via a certificate valid for that target URI's origin, as defined by Section 4.2.2. (§7.4) | no test | no test carries this requirement id |
| [`RFC9110-7.6-1`](#rfc9110-7.6-1) An intermediary not acting as a tunnel MUST implement the Connection header field, as specified in Section 7.6.1, and exclude fields from being forwarded that are only intended for the incoming connection. (§7.6) | no test | no test carries this requirement id |
| [`RFC9110-7.6-2`](#rfc9110-7.6-2) An intermediary MUST NOT forward a message to itself unless it is protected from an infinite request loop. (§7.6) | no test | no test carries this requirement id |
| [`RFC9110-7.6.1-1`](#rfc9110-7.6.1-1) When a field aside from Connection is used to supply control information for or about the current connection, the sender MUST list the corresponding field name within the Connection header field. (§7.6.1) | no test | no test carries this requirement id |
| [`RFC9110-7.6.1-2`](#rfc9110-7.6.1-2) Intermediaries MUST parse a received Connection header field before a message is forwarded and, for each connection-option in this field, remove any header or trailer field(s) from the message with the same name as the connection-option, and then remove the Connection header field itself (or replace it with the intermediary's own control options for the forwarded message). (§7.6.1) | no test | no test carries this requirement id |
| [`RFC9110-7.6.1-3`](#rfc9110-7.6.1-3) A sender MUST NOT send a connection option corresponding to a field that is intended for all recipients of the content. (§7.6.1) | no test | no test carries this requirement id |
| [`RFC9110-7.6.2-1`](#rfc9110-7.6.2-1) Each intermediary that receives a TRACE or OPTIONS request containing a Max-Forwards header field MUST check and update its value prior to forwarding the request. (§7.6.2) | no test | no test carries this requirement id |
| [`RFC9110-7.6.2-2`](#rfc9110-7.6.2-2) If the received value is zero (0), the intermediary MUST NOT forward the request (§7.6.2) | no test | no test carries this requirement id |
| [`RFC9110-7.6.2-3`](#rfc9110-7.6.2-3) instead, the intermediary MUST respond as the final recipient. (§7.6.2) | no test | no test carries this requirement id |
| [`RFC9110-7.6.2-4`](#rfc9110-7.6.2-4) If the received Max-Forwards value is greater than zero, the intermediary MUST generate an updated Max-Forwards field in the forwarded message with a field value that is the lesser of a) the received value decremented by one (1) or b) the recipient's maximum supported value for Max-Forwards. (§7.6.2) | no test | no test carries this requirement id |
| [`RFC9110-7.6.3-1`](#rfc9110-7.6.3-1) A proxy MUST send an appropriate Via header field, as described below, in each message that it forwards. (§7.6.3) | no test | no test carries this requirement id |
| [`RFC9110-7.6.3-2`](#rfc9110-7.6.3-2) An HTTP-to-HTTP gateway MUST send an appropriate Via header field in each inbound request message (§7.6.3) | no test | no test carries this requirement id |
| [`RFC9110-7.6.3-4`](#rfc9110-7.6.3-4) A sender MUST NOT combine members that have different received-protocol values. (§7.6.3) | no test | no test carries this requirement id |
| [`RFC9110-7.7-1`](#rfc9110-7.7-1) A proxy MUST NOT change the host name if the target URI contains a fully qualified domain name. (§7.7) | no test | no test carries this requirement id |
| [`RFC9110-7.7-2`](#rfc9110-7.7-2) A proxy MUST NOT modify the "absolute-path" and "query" parts of the received target URI when forwarding it to the next inbound server except as required by that forwarding protocol. (§7.7) | no test | no test carries this requirement id |
| [`RFC9110-7.7-3`](#rfc9110-7.7-3) A proxy MUST NOT transform the content (Section 6.4) of a response message that contains a no-transform cache directive (Section 5.2.2.6 of [CACHING]). (§7.7) | no test | no test carries this requirement id |
| [`RFC9110-7.8-1`](#rfc9110-7.8-1) A server that sends a 101 (Switching Protocols) response MUST send an Upgrade header field to indicate the new protocol(s) to which the connection is being switched (§7.8) | no test | no test carries this requirement id |
| [`RFC9110-7.8-2`](#rfc9110-7.8-2) if multiple protocol layers are being switched, the sender MUST list the protocols in layer-ascending order. (§7.8) | no test | no test carries this requirement id |
| [`RFC9110-7.8-3`](#rfc9110-7.8-3) A server MUST NOT switch to a protocol that was not indicated by the client in the corresponding request's Upgrade header field. (§7.8) | no test | no test carries this requirement id |
| [`RFC9110-7.8-4`](#rfc9110-7.8-4) A server that sends a 426 (Upgrade Required) response MUST send an Upgrade header field to indicate the acceptable protocols, in order of descending preference. (§7.8) | no test | no test carries this requirement id |
| [`RFC9110-7.8-5`](#rfc9110-7.8-5) A server MUST NOT switch protocols unless the received message semantics can be honored by the new protocol; an OPTIONS request can be honored by any protocol. (§7.8) | no test | no test carries this requirement id |
| [`RFC9110-7.8-6`](#rfc9110-7.8-6) A sender of Upgrade MUST also send an "Upgrade" connection option in the Connection header field (Section 7.6.1) to inform intermediaries not to forward this field. (§7.8) | no test | no test carries this requirement id |
| [`RFC9110-7.8-7`](#rfc9110-7.8-7) A server that receives an Upgrade header field in an HTTP/1.0 request MUST ignore that Upgrade field. (§7.8) | no test | no test carries this requirement id |
| [`RFC9110-7.8-8`](#rfc9110-7.8-8) If a server receives both an Upgrade and an Expect header field with the "100-continue" expectation (Section 10.1.1), the server MUST send a 100 (Continue) response before sending a 101 (Switching Protocols) response. (§7.8) | no test | no test carries this requirement id |
| [`RFC9110-8.3.3-1`](#rfc9110-8.3.3-1) The message body is itself a protocol element; a sender MUST generate only CRLF to represent line breaks between body parts. (§8.3.3) | no test | no test carries this requirement id |
| [`RFC9110-8.4-1`](#rfc9110-8.4-1) If one or more encodings have been applied to a representation, the sender that applied the encodings MUST generate a Content-Encoding header field that lists the content codings in the order in which they were applied. (§8.4) | no test | no test carries this requirement id |
| [`RFC9110-8.6-2`](#rfc9110-8.6-2) a server MUST NOT send Content-Length in such a response unless its field value equals the decimal number of octets that would have been sent in the content of a response if the same request had used the GET method. (§8.6) | no test | no test carries this requirement id |
| [`RFC9110-8.6-4`](#rfc9110-8.6-4) a server MUST NOT send Content-Length in such a response unless its field value equals the decimal number of octets that would have been sent in the content of a 200 (OK) response to the same request. (§8.6) | no test | no test carries this requirement id |
| [`RFC9110-8.6-5`](#rfc9110-8.6-5) A server MUST NOT send a Content-Length header field in any response with a status code of 1xx (Informational) or 204 (No Content). (§8.6) | no test | no test carries this requirement id |
| [`RFC9110-8.6-6`](#rfc9110-8.6-6) A server MUST NOT send a Content-Length header field in any 2xx (Successful) response to a CONNECT request (Section 9.3.6). (§8.6) | no test | no test carries this requirement id |
| [`RFC9110-8.6-7`](#rfc9110-8.6-7) Since there is no predefined limit to the length of content, a recipient MUST anticipate potentially large decimal numerals and prevent parsing errors due to integer conversion overflows or precision loss due to integer conversion (Section 17.5). (§8.6) | no test | no test carries this requirement id |
| [`RFC9110-8.6-8`](#rfc9110-8.6-8) As a result, a sender MUST NOT forward a message with a Content- Length header field value that is known to be incorrect. (§8.6) | no test | no test carries this requirement id |
| [`RFC9110-8.6-9`](#rfc9110-8.6-9) Likewise, a sender MUST NOT forward a message with a Content-Length header field value that does not match the ABNF above (§8.6) | no test | no test carries this requirement id |
| [`RFC9110-8.7-1`](#rfc9110-8.7-1) An origin server that receives a Content-Location field in a request message MUST treat the information as transitory request context rather than as metadata to be saved verbatim as part of the representation. (§8.7) | no test | no test carries this requirement id |
| [`RFC9110-8.7-2`](#rfc9110-8.7-2) However, an origin server MUST NOT use such context information to alter the request semantics. (§8.7) | no test | no test carries this requirement id |
| [`RFC9110-8.8.2.1-1`](#rfc9110-8.8.2.1-1) An origin server with a clock (as defined in Section 5.6.7) MUST NOT generate a Last-Modified date that is later than the server's time of message origination (Date, Section 6.6.1). (§8.8.2.1) | no test | no test carries this requirement id |
| [`RFC9110-8.8.2.1-2`](#rfc9110-8.8.2.1-2) If the last modification time is derived from implementation-specific metadata that evaluates to some time in the future, according to the origin server's clock, then the origin server MUST replace that value with the message origination date. (§8.8.2.1) | no test | no test carries this requirement id |
| [`RFC9110-8.8.2.1-3`](#rfc9110-8.8.2.1-3) An origin server without a clock MUST NOT generate a Last-Modified date for a response unless that date value was assigned to the resource by some other system (presumably one with a clock). (§8.8.2.1) | no test | no test carries this requirement id |
| [`RFC9110-8.8.3-1`](#rfc9110-8.8.3-1) If an origin server provides an entity tag for a representation and the generation of that entity tag does not satisfy all of the characteristics of a strong validator (Section 8.8.1), then the origin server MUST mark the entity tag as weak by prefixing its opaque value with "W/" (case-sensitive). (§8.8.3) | no test | no test carries this requirement id |
| [`RFC9110-9.1-1`](#rfc9110-9.1-1) All general-purpose servers MUST support the methods GET and HEAD. (§9.1) | no test | no test carries this requirement id |
| [`RFC9110-9.2.1-1`](#rfc9110-9.2.1-1) If the purpose of such a resource is to perform an unsafe action, then the resource owner MUST disable or disallow that action when it is accessed using a safe request method. (§9.2.1) | no test | no test carries this requirement id |
| [`RFC9110-9.2.2-1`](#rfc9110-9.2.2-1) A proxy MUST NOT automatically retry non-idempotent requests. (§9.2.2) | no test | no test carries this requirement id |
| [`RFC9110-9.3.2-1`](#rfc9110-9.3.2-1) The HEAD method is identical to GET except that the server MUST NOT send content in the response. (§9.3.2) | no test | no test carries this requirement id |
| [`RFC9110-9.3.4-1`](#rfc9110-9.3.4-1) If the target resource does not have a current representation and the PUT successfully creates one, then the origin server MUST inform the user agent by sending a 201 (Created) response. (§9.3.4) | no test | no test carries this requirement id |
| [`RFC9110-9.3.4-2`](#rfc9110-9.3.4-2) If the target resource does have a current representation and that representation is successfully modified in accordance with the state of the enclosed representation, then the origin server MUST send either a 200 (OK) or a 204 (No Content) response to indicate successful completion of the request. (§9.3.4) | no test | no test carries this requirement id |
| [`RFC9110-9.3.4-3`](#rfc9110-9.3.4-3) An origin server MUST NOT send a validator field (Section 8.8), such as an ETag or Last-Modified field, in a successful response to PUT unless the request's representation data was saved without any transformation applied to the content (i.e., the resource's new representation data is identical to the content received in the PUT request) and the validator field value reflects the new representation. (§9.3.4) | no test | no test carries this requirement id |
| [`RFC9110-9.3.4-4`](#rfc9110-9.3.4-4) If the origin server will not make the requested PUT state change to the target resource and instead wishes to have it applied to a different resource, such as when the resource has been moved to a different URI, then the origin server MUST send an appropriate 3xx (Redirection) response (§9.3.4) | no test | no test carries this requirement id |
| [`RFC9110-9.3.6-1`](#rfc9110-9.3.6-1) There is no default port; a client MUST send the port number even if the CONNECT request is based on a URI reference that contains an authority component with an elided port (Section 4.1). (§9.3.6) | no test | no test carries this requirement id |
| [`RFC9110-9.3.6-2`](#rfc9110-9.3.6-2) A server MUST reject a CONNECT request that targets an empty or invalid port number, typically by responding with a 400 (Bad Request) status code. (§9.3.6) | no test | no test carries this requirement id |
| [`RFC9110-9.3.6-3`](#rfc9110-9.3.6-3) A tunnel is closed when a tunnel intermediary detects that either side has closed its connection: the intermediary MUST attempt to send any outstanding data that came from the closed side to the other side, close both connections, and then discard any remaining data left undelivered. (§9.3.6) | no test | no test carries this requirement id |
| [`RFC9110-9.3.6-4`](#rfc9110-9.3.6-4) A server MUST NOT send any Transfer-Encoding or Content-Length header fields in a 2xx (Successful) response to CONNECT. (§9.3.6) | no test | no test carries this requirement id |
| [`RFC9110-9.3.6-5`](#rfc9110-9.3.6-5) A client MUST ignore any Content-Length or Transfer-Encoding header fields received in a successful response to CONNECT. (§9.3.6) | no test | no test carries this requirement id |
| [`RFC9110-9.3.7-1`](#rfc9110-9.3.7-1) A proxy MUST NOT generate a Max-Forwards header field while forwarding a request unless that request was received with a Max-Forwards field. (§9.3.7) | no test | no test carries this requirement id |
| [`RFC9110-9.3.7-2`](#rfc9110-9.3.7-2) A client that generates an OPTIONS request containing content MUST send a valid Content-Type header field describing the representation media type. (§9.3.7) | no test | no test carries this requirement id |
| [`RFC9110-9.3.8-1`](#rfc9110-9.3.8-1) A client MUST NOT generate fields in a TRACE request containing sensitive data that might be disclosed by the response. (§9.3.8) | no test | no test carries this requirement id |
| [`RFC9110-9.3.8-2`](#rfc9110-9.3.8-2) A client MUST NOT send content in a TRACE request. (§9.3.8) | no test | no test carries this requirement id |
| [`RFC9110-10.1.1-1`](#rfc9110-10.1.1-1) A client MUST NOT generate a 100-continue expectation in a request that does not include content. (§10.1.1) | no test | no test carries this requirement id |
| [`RFC9110-10.1.1-2`](#rfc9110-10.1.1-2) A client that will wait for a 100 (Continue) response before sending the request content MUST send an Expect header field containing a 100-continue expectation. (§10.1.1) | no test | no test carries this requirement id |
| [`RFC9110-10.1.1-3`](#rfc9110-10.1.1-3) A server that receives a 100-continue expectation in an HTTP/1.0 request MUST ignore that expectation. (§10.1.1) | no test | no test carries this requirement id |
| [`RFC9110-10.1.1-4`](#rfc9110-10.1.1-4) A server that sends a 100 (Continue) response MUST ultimately send a final status code, once it receives and processes the request content, unless the connection is closed prematurely. (§10.1.1) | no test | no test carries this requirement id |
| [`RFC9110-10.1.1-5`](#rfc9110-10.1.1-5) Upon receiving an HTTP/1.1 (or later) request that has a method, target URI, and complete header section that contains a 100-continue expectation and an indication that request content will follow, an origin server MUST send either: (§10.1.1) | no test | no test carries this requirement id |
| [`RFC9110-10.1.1-6`](#rfc9110-10.1.1-6) The origin server MUST NOT wait for the content before sending the 100 (Continue) response. (§10.1.1) | no test | no test carries this requirement id |
| [`RFC9110-10.1.1-7`](#rfc9110-10.1.1-7) Upon receiving an HTTP/1.1 (or later) request that has a method, target URI, and complete header section that contains a 100-continue expectation and indicates a request content will follow, a proxy MUST either: (§10.1.1) | no test | no test carries this requirement id |
| [`RFC9110-10.1.3-1`](#rfc9110-10.1.3-1) A user agent MUST NOT include the fragment and userinfo components of the URI reference [URI], if any, when generating the Referer field value. (§10.1.3) | no test | no test carries this requirement id |
| [`RFC9110-10.1.3-2`](#rfc9110-10.1.3-2) If the target URI was obtained from a source that does not have its own URI (e.g., input from the user keyboard, or an entry within the user's bookmarks/favorites), the user agent MUST either exclude the Referer header field or send it with a value of "about:blank". (§10.1.3) | no test | no test carries this requirement id |
| [`RFC9110-10.1.3-3`](#rfc9110-10.1.3-3) A user agent MUST NOT send a Referer header field in an unsecured HTTP request if the referring resource was accessed with a secure protocol. (§10.1.3) | no test | no test carries this requirement id |
| [`RFC9110-10.1.4-1`](#rfc9110-10.1.4-1) A sender of TE MUST also send a "TE" connection option within the Connection header field (Section 7.6.1) to inform intermediaries not to forward this field. (§10.1.4) | no test | no test carries this requirement id |
| [`RFC9110-10.1.5-2`](#rfc9110-10.1.5-2) a sender MUST NOT generate advertising or other nonessential information within the product identifier. (§10.1.5) | no test | no test carries this requirement id |
| [`RFC9110-10.2.1-1`](#rfc9110-10.2.1-1) An origin server MUST generate an Allow header field in a 405 (Method Not Allowed) response (§10.2.1) | no test | no test carries this requirement id |
| [`RFC9110-10.2.1-3`](#rfc9110-10.2.1-3) A proxy MUST NOT modify the Allow header field -- it does not need to understand all of the indicated methods in order to handle them according to the generic message handling rules. (§10.2.1) | no test | no test carries this requirement id |
| [`RFC9110-10.2.2-1`](#rfc9110-10.2.2-1) If the Location value provided in a 3xx (Redirection) response does not have a fragment component, a user agent MUST process the redirection as if the value inherits the fragment component of the URI reference used to generate the target URI (i.e., the redirection inherits the original reference's fragment, if any). (§10.2.2) | no test | no test carries this requirement id |
| [`RFC9110-11.2-1`](#rfc9110-11.2-1) Authentication parameters are name/value pairs, where the name token is matched case-insensitively and each parameter name MUST only occur once per challenge. (§11.2) | no test | no test carries this requirement id |
| [`RFC9110-11.5-1`](#rfc9110-11.5-1) For historical reasons, a sender MUST only generate the quoted-string syntax. (§11.5) | no test | no test carries this requirement id |
| [`RFC9110-11.6.1-1`](#rfc9110-11.6.1-1) A server generating a 401 (Unauthorized) response MUST send a WWW- Authenticate header field containing at least one challenge. (§11.6.1) | no test | no test carries this requirement id |
| [`RFC9110-11.6.1-2`](#rfc9110-11.6.1-2) A proxy forwarding a response MUST NOT modify any WWW-Authenticate header fields in that response. (§11.6.1) | no test | no test carries this requirement id |
| [`RFC9110-11.6.2-1`](#rfc9110-11.6.2-1) A proxy forwarding a request MUST NOT modify any Authorization header fields in that request. (§11.6.2) | no test | no test carries this requirement id |
| [`RFC9110-11.7.1-1`](#rfc9110-11.7.1-1) A proxy MUST send at least one Proxy-Authenticate header field in each 407 (Proxy Authentication Required) response that it generates. (§11.7.1) | no test | no test carries this requirement id |
| [`RFC9110-12.4.2-1`](#rfc9110-12.4.2-1) A sender of qvalue MUST NOT generate more than three digits after the decimal point. (§12.4.2) | no test | no test carries this requirement id |
| [`RFC9110-12.5.3-1`](#rfc9110-12.5.3-1) In order to avoid confusion with issues related to media types, servers that fail a request with a 415 status for reasons unrelated to content codings MUST NOT include the Accept- Encoding header field. (§12.5.3) | no test | no test carries this requirement id |
| [`RFC9110-12.5.4-1`](#rfc9110-12.5.4-1) A user agent that does not provide such control to the user MUST NOT send an Accept- Language header field. (§12.5.4) | no test | no test carries this requirement id |
| [`RFC9110-12.5.5-1`](#rfc9110-12.5.5-1) A proxy MUST NOT generate "*" in a Vary field value. (§12.5.5) | no test | no test carries this requirement id |
| [`RFC9110-12.5.5-2`](#rfc9110-12.5.5-2) To inform cache recipients that they MUST NOT use this response to satisfy a later request unless the later request has the same values for the listed header fields as the original request (Section 4.1 of [CACHING]) or reuse of the response has been validated by the origin server. (§12.5.5) | no test | no test carries this requirement id |
| [`RFC9110-13.1.1-1`](#rfc9110-13.1.1-1) An origin server MUST use the strong comparison function when comparing entity tags for If-Match (Section 8.8.3.2), since the client intends this precondition to prevent the method from being applied if there have been any changes to the representation data. (§13.1.1) | no test | no test carries this requirement id |
| [`RFC9110-13.1.1-2`](#rfc9110-13.1.1-2) When an origin server receives a request that selects a representation and that request includes an If-Match header field, the origin server MUST evaluate the If-Match condition per Section 13.2 prior to performing the method. (§13.1.1) | no test | no test carries this requirement id |
| [`RFC9110-13.1.1-3`](#rfc9110-13.1.1-3) An origin server that evaluates an If-Match condition MUST NOT perform the requested method if the condition evaluates to false. (§13.1.1) | no test | no test carries this requirement id |
| [`RFC9110-13.1.2-1`](#rfc9110-13.1.2-1) A recipient MUST use the weak comparison function when comparing entity tags for If-None-Match (Section 8.8.3.2), since weak entity tags can be used for cache validation even if there have been changes to the representation data. (§13.1.2) | no test | no test carries this requirement id |
| [`RFC9110-13.1.2-3`](#rfc9110-13.1.2-3) When an origin server receives a request that selects a representation and that request includes an If-None-Match header field, the origin server MUST evaluate the If-None-Match condition per Section 13.2 prior to performing the method. (§13.1.2) | no test | no test carries this requirement id |
| [`RFC9110-13.1.2-4`](#rfc9110-13.1.2-4) An origin server that evaluates an If-None-Match condition MUST NOT perform the requested method if the condition evaluates to false (§13.1.2) | no test | no test carries this requirement id |
| [`RFC9110-13.1.2-5`](#rfc9110-13.1.2-5) instead, the origin server MUST respond with either a) the 304 (Not Modified) status code if the request method is GET or HEAD or b) the 412 (Precondition Failed) status code for all other request methods. (§13.1.2) | no test | no test carries this requirement id |
| [`RFC9110-13.1.3-1`](#rfc9110-13.1.3-1) A recipient MUST ignore If-Modified-Since if the request contains an If-None-Match header field; the condition in If-None-Match is considered to be a more accurate replacement for the condition in If- Modified-Since, and the two are only combined for the sake of interoperating with older intermediaries that might not implement If-None-Match. (§13.1.3) | no test | no test carries this requirement id |
| [`RFC9110-13.1.3-2`](#rfc9110-13.1.3-2) A recipient MUST ignore the If-Modified-Since header field if the received field value is not a valid HTTP-date, the field value has more than one member, or if the request method is neither GET nor HEAD. (§13.1.3) | no test | no test carries this requirement id |
| [`RFC9110-13.1.3-3`](#rfc9110-13.1.3-3) A recipient MUST ignore the If-Modified-Since header field if the resource does not have a modification date available. (§13.1.3) | no test | no test carries this requirement id |
| [`RFC9110-13.1.3-4`](#rfc9110-13.1.3-4) A recipient MUST interpret an If-Modified-Since field value's timestamp in terms of the origin server's clock. (§13.1.3) | no test | no test carries this requirement id |
| [`RFC9110-13.1.4-1`](#rfc9110-13.1.4-1) A recipient MUST ignore If-Unmodified-Since if the request contains an If-Match header field; the condition in If-Match is considered to be a more accurate replacement for the condition in If-Unmodified- Since, and the two are only combined for the sake of interoperating with older intermediaries that might not implement If-Match. (§13.1.4) | no test | no test carries this requirement id |
| [`RFC9110-13.1.4-2`](#rfc9110-13.1.4-2) A recipient MUST ignore the If-Unmodified-Since header field if the received field value is not a valid HTTP-date (including when the field value appears to be a list of dates). (§13.1.4) | no test | no test carries this requirement id |
| [`RFC9110-13.1.4-3`](#rfc9110-13.1.4-3) A recipient MUST ignore the If-Unmodified-Since header field if the resource does not have a modification date available. (§13.1.4) | no test | no test carries this requirement id |
| [`RFC9110-13.1.4-4`](#rfc9110-13.1.4-4) A recipient MUST interpret an If-Unmodified-Since field value's timestamp in terms of the origin server's clock. (§13.1.4) | no test | no test carries this requirement id |
| [`RFC9110-13.1.4-5`](#rfc9110-13.1.4-5) When an origin server receives a request that selects a representation and that request includes an If-Unmodified-Since header field without an If-Match header field, the origin server MUST evaluate the If-Unmodified-Since condition per Section 13.2 prior to performing the method. (§13.1.4) | no test | no test carries this requirement id |
| [`RFC9110-13.1.4-6`](#rfc9110-13.1.4-6) An origin server that evaluates an If-Unmodified-Since condition MUST NOT perform the requested method if the condition evaluates to false. (§13.1.4) | no test | no test carries this requirement id |
| [`RFC9110-13.1.5-1`](#rfc9110-13.1.5-1) A client MUST NOT generate an If-Range header field in a request that does not contain a Range header field. (§13.1.5) | no test | no test carries this requirement id |
| [`RFC9110-13.1.5-2`](#rfc9110-13.1.5-2) A server MUST ignore an If- Range header field received in a request that does not contain a Range header field. (§13.1.5) | no test | no test carries this requirement id |
| [`RFC9110-13.1.5-3`](#rfc9110-13.1.5-3) An origin server MUST ignore an If-Range header field received in a request for a target resource that does not support Range requests. (§13.1.5) | no test | no test carries this requirement id |
| [`RFC9110-13.1.5-4`](#rfc9110-13.1.5-4) A client MUST NOT generate an If-Range header field containing an entity tag that is marked as weak. (§13.1.5) | no test | no test carries this requirement id |
| [`RFC9110-13.1.5-5`](#rfc9110-13.1.5-5) A client MUST NOT generate an If- Range header field containing an HTTP-date unless the client has no entity tag for the corresponding representation and the date is a strong validator in the sense defined by Section 8.8.2.2. (§13.1.5) | no test | no test carries this requirement id |
| [`RFC9110-13.1.5-6`](#rfc9110-13.1.5-6) A server that receives an If-Range header field on a Range request MUST evaluate the condition per Section 13.2 prior to performing the method. (§13.1.5) | no test | no test carries this requirement id |
| [`RFC9110-13.1.5-7`](#rfc9110-13.1.5-7) A recipient of an If-Range header field MUST ignore the Range header field if the If-Range condition evaluates to false. (§13.1.5) | no test | no test carries this requirement id |
| [`RFC9110-13.2.1-1`](#rfc9110-13.2.1-1) Except when excluded below, a recipient cache or origin server MUST evaluate received request preconditions after it has successfully performed its normal request checks and just before it would process the request content (if any) or perform the action associated with the request method. (§13.2.1) | no test | no test carries this requirement id |
| [`RFC9110-13.2.1-2`](#rfc9110-13.2.1-2) A server MUST ignore all received preconditions if its response to the same request without those conditions, prior to processing the request content, would have been a status code other than a 2xx (Successful) or 412 (Precondition Failed). (§13.2.1) | no test | no test carries this requirement id |
| [`RFC9110-13.2.1-3`](#rfc9110-13.2.1-3) A server that is not the origin server for the target resource and cannot act as a cache for requests on the target resource MUST NOT evaluate the conditional request header fields defined by this specification (§13.2.1) | no test | no test carries this requirement id |
| [`RFC9110-13.2.1-4`](#rfc9110-13.2.1-4) it MUST forward them if the request is forwarded, since the generating client intends that they be evaluated by a server that can provide a current representation. (§13.2.1) | no test | no test carries this requirement id |
| [`RFC9110-13.2.1-5`](#rfc9110-13.2.1-5) Likewise, a server MUST ignore the conditional request header fields defined by this specification when received with a request method that does not involve the selection or modification of a selected representation, such as CONNECT, OPTIONS, or TRACE. (§13.2.1) | no test | no test carries this requirement id |
| [`RFC9110-13.2.2-1`](#rfc9110-13.2.2-1) A recipient cache or origin server MUST evaluate the request preconditions defined by this specification in the following order: (§13.2.2) | no test | no test carries this requirement id |
| [`RFC9110-14.1.2-1`](#rfc9110-14.1.2-1) Since there is no predefined limit to the length of content, recipients MUST anticipate potentially large decimal numerals and prevent parsing errors due to integer conversion overflows. (§14.1.2) | no test | no test carries this requirement id |
| [`RFC9110-14.2-1`](#rfc9110-14.2-1) A server MUST ignore a Range header field received with a request method that is unrecognized or for which range handling is not defined. (§14.2) | no test | no test carries this requirement id |
| [`RFC9110-14.2-2`](#rfc9110-14.2-2) An origin server MUST ignore a Range header field that contains a range unit it does not understand. (§14.2) | no test | no test carries this requirement id |
| [`RFC9110-14.3-1`](#rfc9110-14.3-1) Conversely, a client MUST NOT assume that receiving an Accept-Ranges field means that future range requests will return partial responses. (§14.3) | no test | no test carries this requirement id |
| [`RFC9110-14.4-1`](#rfc9110-14.4-1) If a 206 (Partial Content) response contains a Content-Range header field with a range unit (Section 14.1) that the recipient does not understand, the recipient MUST NOT attempt to recombine it with a stored representation. (§14.4) | no test | no test carries this requirement id |
| [`RFC9110-14.4-2`](#rfc9110-14.4-2) A server MUST ignore a Content-Range header field received in a request with a method for which Content-Range support is not defined. (§14.4) | no test | no test carries this requirement id |
| [`RFC9110-14.4-3`](#rfc9110-14.4-3) The recipient of an invalid Content-Range MUST NOT attempt to recombine the received content with a stored representation. (§14.4) | no test | no test carries this requirement id |
| [`RFC9110-15-1`](#rfc9110-15-1) However, a client MUST understand the class of any status code, as indicated by the first digit, and treat an unrecognized status code as being equivalent to the x00 status code of that class. (§15) | no test | no test carries this requirement id |
| [`RFC9110-15.2-1`](#rfc9110-15.2-1) Since HTTP/1.0 did not define any 1xx status codes, a server MUST NOT send a 1xx response to an HTTP/1.0 client. (§15.2) | no test | no test carries this requirement id |
| [`RFC9110-15.2-2`](#rfc9110-15.2-2) A client MUST be able to parse one or more 1xx responses received prior to a final response, even if the client does not expect one. (§15.2) | no test | no test carries this requirement id |
| [`RFC9110-15.2-3`](#rfc9110-15.2-3) A proxy MUST forward 1xx responses unless the proxy itself requested the generation of the 1xx response. (§15.2) | no test | no test carries this requirement id |
| [`RFC9110-15.2.2-1`](#rfc9110-15.2.2-1) The server MUST generate an Upgrade header field in the response that indicates which protocol(s) will be in effect after this response. (§15.2.2) | no test | no test carries this requirement id |
| [`RFC9110-15.3.6-1`](#rfc9110-15.3.6-1) Since the 205 status code implies that no additional content will be provided, a server MUST NOT generate content in a 205 response. (§15.3.6) | no test | no test carries this requirement id |
| [`RFC9110-15.3.7-1`](#rfc9110-15.3.7-1) A client MUST inspect a 206 response's Content-Type and Content-Range field(s) to determine what parts are enclosed and whether additional requests are needed. (§15.3.7) | no test | no test carries this requirement id |
| [`RFC9110-15.3.7-2`](#rfc9110-15.3.7-2) A server that generates a 206 response MUST generate the following header fields, in addition to those required in the subsections below, if the field would have been sent in a 200 (OK) response to the same request: Date, Cache-Control, ETag, Expires, Content-Location, and Vary. (§15.3.7) | no test | no test carries this requirement id |
| [`RFC9110-15.3.7-3`](#rfc9110-15.3.7-3) Otherwise, a sender MUST generate all of the representation header fields that would have been sent in a 200 (OK) response to the same request. (§15.3.7) | no test | no test carries this requirement id |
| [`RFC9110-15.3.7.1-1`](#rfc9110-15.3.7.1-1) If a single part is being transferred, the server generating the 206 response MUST generate a Content-Range header field, describing what range of the selected representation is enclosed, and a content consisting of the range. (§15.3.7.1) | no test | no test carries this requirement id |
| [`RFC9110-15.3.7.2-1`](#rfc9110-15.3.7.2-1) If multiple parts are being transferred, the server generating the 206 response MUST generate "multipart/byteranges" content, as defined in Section 14.6, and a Content-Type header field containing the "multipart/byteranges" media type and its required boundary parameter. (§15.3.7.2) | no test | no test carries this requirement id |
| [`RFC9110-15.3.7.2-2`](#rfc9110-15.3.7.2-2) To avoid confusion with single-part responses, a server MUST NOT generate a Content-Range header field in the HTTP header section of a multiple part response (this field will be sent in each part instead). (§15.3.7.2) | no test | no test carries this requirement id |
| [`RFC9110-15.3.7.2-3`](#rfc9110-15.3.7.2-3) Within the header area of each body part in the multipart content, the server MUST generate a Content-Range header field corresponding to the range being enclosed in that body part. (§15.3.7.2) | no test | no test carries this requirement id |
| [`RFC9110-15.3.7.2-4`](#rfc9110-15.3.7.2-4) A server MUST NOT generate a multipart response to a request for a single range, since a client that does not request multiple parts might not support multipart responses. (§15.3.7.2) | no test | no test carries this requirement id |
| [`RFC9110-15.3.7.2-5`](#rfc9110-15.3.7.2-5) A client that cannot process a "multipart/byteranges" response MUST NOT generate a request that asks for multiple ranges. (§15.3.7.2) | no test | no test carries this requirement id |
| [`RFC9110-15.3.7.2-6`](#rfc9110-15.3.7.2-6) A client that receives a multipart response MUST inspect the Content-Range header field present in each body part in order to determine which range is contained in that body part; a client cannot rely on receiving the same ranges that it requested, nor the same order that it requested. (§15.3.7.2) | no test | no test carries this requirement id |
| [`RFC9110-15.3.7.3-1`](#rfc9110-15.3.7.3-1) If all of the matching stored responses are 206 responses, then the stored response with the most recent header fields is used as the source of header fields for the combined response, except that the client MUST use other header fields provided in the new response, aside from Content-Range, to replace all instances of the corresponding header fields in the stored response. (§15.3.7.3) | no test | no test carries this requirement id |
| [`RFC9110-15.3.7.3-2`](#rfc9110-15.3.7.3-2) If the union consists of the entire range of the representation, then the client MUST process the combined response as if it were a complete 200 (OK) response, including a Content-Length header field that reflects the complete length. (§15.3.7.3) | no test | no test carries this requirement id |
| [`RFC9110-15.3.7.3-3`](#rfc9110-15.3.7.3-3) Otherwise, the client MUST process the set of continuous ranges as one of the following: an incomplete 200 (OK) response if the combined response is a prefix of the representation, a single 206 (Partial Content) response containing "multipart/byteranges" content, or multiple 206 (Partial Content) responses, each with one continuous range that is indicated by a Content-Range header field. (§15.3.7.3) | no test | no test carries this requirement id |
| [`RFC9110-15.4.5-1`](#rfc9110-15.4.5-1) The server generating a 304 response MUST generate any of the following header fields that would have been sent in a 200 (OK) response to the same request: (§15.4.5) | no test | no test carries this requirement id |
| [`RFC9110-15.4.8-1`](#rfc9110-15.4.8-1) The 307 (Temporary Redirect) status code indicates that the target resource resides temporarily under a different URI and the user agent MUST NOT change the request method if it performs an automatic redirection to that URI. (§15.4.8) | no test | no test carries this requirement id |
| [`RFC9110-15.5.2-1`](#rfc9110-15.5.2-1) The server generating a 401 response MUST send a WWW-Authenticate header field (Section 11.6.1) containing at least one challenge applicable to the target resource. (§15.5.2) | no test | no test carries this requirement id |
| [`RFC9110-15.5.6-1`](#rfc9110-15.5.6-1) The origin server MUST generate an Allow header field in a 405 response containing a list of the target resource's currently supported methods. (§15.5.6) | no test | no test carries this requirement id |
| [`RFC9110-15.5.8-1`](#rfc9110-15.5.8-1) The proxy MUST send a Proxy-Authenticate header field (Section 11.7.1) containing a challenge applicable to that proxy for the request. (§15.5.8) | no test | no test carries this requirement id |
| [`RFC9110-15.5.20-1`](#rfc9110-15.5.20-1) A proxy MUST NOT generate a 421 response. (§15.5.20) | no test | no test carries this requirement id |
| [`RFC9110-15.5.22-1`](#rfc9110-15.5.22-1) The server MUST send an Upgrade header field in a 426 response to indicate the required protocol(s) (Section 7.8). (§15.5.22) | no test | no test carries this requirement id |
| [`RFC9110-16.1.1-1`](#rfc9110-16.1.1-1) HTTP method registrations MUST include the following fields: (§16.1.1) | no test | no test carries this requirement id |
| [`RFC9110-16.2.1-1`](#rfc9110-16.2.1-1) A registration MUST include the following fields: (§16.2.1) | no test | no test carries this requirement id |
| [`RFC9110-16.3.1-1`](#rfc9110-16.3.1-1) It MUST conform to the field-name syntax defined in Section 5.1 (§16.3.1) | no test | no test carries this requirement id |
| [`RFC9110-16.4.1-1`](#rfc9110-16.4.1-1) Registrations MUST include the following fields: (§16.4.1) | no test | no test carries this requirement id |
| [`RFC9110-16.4.2-1`](#rfc9110-16.4.2-1) HTTP authentication is presumed to be stateless: all of the information necessary to authenticate a request MUST be provided in the request, rather than be dependent on the server remembering prior requests. (§16.4.2) | no test | no test carries this requirement id |
| [`RFC9110-16.4.2-2`](#rfc9110-16.4.2-2) New schemes MUST NOT use it in a way incompatible with that definition. (§16.4.2) | no test | no test carries this requirement id |
| [`RFC9110-16.5.1-1`](#rfc9110-16.5.1-1) Registration of an HTTP Range Unit MUST include the following fields: (§16.5.1) | no test | no test carries this requirement id |
| [`RFC9110-16.6.1-1`](#rfc9110-16.6.1-1) Content coding registrations MUST include the following fields: (§16.6.1) | no test | no test carries this requirement id |
| [`RFC9110-16.6.1-2`](#rfc9110-16.6.1-2) Names of content codings MUST NOT overlap with names of transfer codings (per the "HTTP Transfer Coding Registry" located at <https://www.iana.org/assignments/http-parameters/>) unless the encoding transformation is identical (as is the case for the compression codings defined in Section 8.4.1). (§16.6.1) | no test | no test carries this requirement id |
| [`RFC9110-16.6.1-3`](#rfc9110-16.6.1-3) Values to be added to this namespace require IETF Review (see Section 4.8 of [RFC8126]) and MUST conform to the purpose of content coding defined in Section 8.4.1. (§16.6.1) | no test | no test carries this requirement id |
| [`RFC9110-16.7-1`](#rfc9110-16.7-1) The registration MUST name a responsible party for the registration. (§16.7) | no test | no test carries this requirement id |
| [`RFC9110-16.7-2`](#rfc9110-16.7-2) The registration MUST name a point of contact. (§16.7) | no test | no test carries this requirement id |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC9110-2.2-1`](#rfc9110-2.2-1)

A sender MUST NOT generate protocol elements that do not match the grammar defined by the corresponding ABNF rules. (§2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-2.2-1, so there is no linked test.

### [`RFC9110-2.2-2`](#rfc9110-2.2-2)

Within a given message, a sender MUST NOT generate protocol elements or syntax alternatives that are only allowed to be generated by participants in other roles (i.e., a role that the sender does not have for that message). (§2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-2.2-2, so there is no linked test.

### [`RFC9110-2.3-1`](#rfc9110-2.3-1)

At a minimum, a recipient MUST be able to parse and process protocol element lengths that are at least as long as the values that it generates for those same protocol elements in other messages. (§2.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-2.3-1, so there is no linked test.

### [`RFC9110-2.4-1`](#rfc9110-2.4-1)

A recipient MUST interpret a received protocol element according to the semantics defined for it by this specification, including extensions to this specification, unless the recipient has determined (through experience or configuration) that the sender incorrectly implements what is implied by those semantics. (§2.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-2.4-1, so there is no linked test.

### [`RFC9110-3.3-1`](#rfc9110-3.3-1)

As a result, a server MUST NOT assume that two requests on the same connection are from the same user agent unless the connection is secured and specific to that agent. (§3.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-3.3-1, so there is no linked test.

### [`RFC9110-4.2.1-1`](#rfc9110-4.2.1-1)

A sender MUST NOT generate an "http" URI with an empty host identifier. (§4.2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-4.2.1-1, so there is no linked test.

### [`RFC9110-4.2.1-2`](#rfc9110-4.2.1-2)

A recipient that processes such a URI reference MUST reject it as invalid. (§4.2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-4.2.1-2, so there is no linked test.

### [`RFC9110-4.2.2-1`](#rfc9110-4.2.2-1)

A sender MUST NOT generate an "https" URI with an empty host identifier. (§4.2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-4.2.2-1, so there is no linked test.

### [`RFC9110-4.2.2-2`](#rfc9110-4.2.2-2)

A recipient that processes such a URI reference MUST reject it as invalid. (§4.2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-4.2.2-2, so there is no linked test.

### [`RFC9110-4.2.2-3`](#rfc9110-4.2.2-3)

A client MUST ensure that its HTTP requests for an "https" resource are secured, prior to being communicated, and that it only accepts secured responses to those requests. (§4.2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-4.2.2-3, so there is no linked test.

### [`RFC9110-4.2.4-1`](#rfc9110-4.2.4-1)

A sender MUST NOT generate the userinfo subcomponent (and its "@" delimiter) when an "http" or "https" URI reference is generated within a message as a target URI or field value. (§4.2.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-4.2.4-1, so there is no linked test.

### [`RFC9110-4.3.4-1`](#rfc9110-4.3.4-1)

To establish a secured connection to dereference a URI, a client MUST verify that the service's identity is an acceptable match for the URI's origin server. (§4.3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-4.3.4-1, so there is no linked test.

### [`RFC9110-4.3.4-2`](#rfc9110-4.3.4-2)

In general, a client MUST verify the service identity using the verification process defined in Section 6 of [RFC6125]. (§4.3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-4.3.4-2, so there is no linked test.

### [`RFC9110-4.3.4-3`](#rfc9110-4.3.4-3)

The client MUST construct a reference identity from the service's host: if the host is a literal IP address (Section 4.3.5), the reference identity is an IP-ID, otherwise the host is a name and the reference identity is a DNS-ID. (§4.3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-4.3.4-3, so there is no linked test.

### [`RFC9110-4.3.4-4`](#rfc9110-4.3.4-4)

A reference identity of type CN-ID MUST NOT be used by clients. (§4.3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-4.3.4-4, so there is no linked test.

### [`RFC9110-4.3.4-5`](#rfc9110-4.3.4-5)

If the certificate is not valid for the target URI's origin, a user agent MUST either obtain confirmation from the user before proceeding (see Section 3.5) or terminate the connection with a bad certificate error. (§4.3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-4.3.4-5, so there is no linked test.

### [`RFC9110-4.3.4-6`](#rfc9110-4.3.4-6)

Automated clients MUST log the error to an appropriate audit log (if available) (§4.3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-4.3.4-6, so there is no linked test.

### [`RFC9110-4.3.4-9`](#rfc9110-4.3.4-9)

MUST provide a setting which enables it. (§4.3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-4.3.4-9, so there is no linked test.

### [`RFC9110-5.1-1`](#rfc9110-5.1-1)

A proxy MUST forward unrecognized header fields unless the field name is listed in the Connection header field (Section 7.6.1) or the proxy is specifically configured to block, or otherwise transform, such fields. (§5.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-5.1-1, so there is no linked test.

### [`RFC9110-5.3-1`](#rfc9110-5.3-1)

The order in which field lines with the same name are received is therefore significant to the interpretation of the field value; a proxy MUST NOT change the order of these field line values when forwarding a message. (§5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-5.3-1, so there is no linked test.

### [`RFC9110-5.3-2`](#rfc9110-5.3-2)

This means that, aside from the well-known exception noted below, a sender MUST NOT generate multiple field lines with the same name in a message (whether in the headers or trailers) or append a field line when a field line of the same name already exists in the message, unless that field's definition allows multiple field line values to be recombined as a comma-separated list (i.e., at least one alternative of the field's definition allows a comma-separated list, such as an ABNF rule of #(values) defined in Section 5.6.1). (§5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-5.3-2, so there is no linked test.

### [`RFC9110-5.3-3`](#rfc9110-5.3-3)

A server MUST NOT apply a request to the target resource until it receives the entire request header section, since later header field lines might include conditionals, authentication credentials, or deliberately misleading duplicate header fields that could impact request processing. (§5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-5.3-3, so there is no linked test.

### [`RFC9110-5.4-1`](#rfc9110-5.4-1)

A server that receives a request header field line, field value, or set of fields larger than it wishes to process MUST respond with an appropriate 4xx (Client Error) status code. (§5.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-5.4-1, so there is no linked test.

### [`RFC9110-5.5-1`](#rfc9110-5.5-1)

When a specific version of HTTP allows such whitespace to appear in a message, a field parsing implementation MUST exclude such whitespace prior to evaluating the field value. (§5.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-5.5-1, so there is no linked test.

### [`RFC9110-5.5-2`](#rfc9110-5.5-2)

Field values containing CR, LF, or NUL characters are invalid and dangerous, due to the varying ways that implementations might parse and interpret those characters; a recipient of CR, LF, or NUL within a field value MUST either reject the message or replace each of those characters with SP before further processing or forwarding of that message. (§5.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-5.5-2, so there is no linked test.

### [`RFC9110-5.6.1.1-1`](#rfc9110-5.6.1.1-1)

In any production that uses the list construct, a sender MUST NOT generate empty list elements. (§5.6.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-5.6.1.1-1, so there is no linked test.

### [`RFC9110-5.6.1.2-1`](#rfc9110-5.6.1.2-1)

A recipient MUST parse and ignore a reasonable number of empty list elements: enough to handle common mistakes by senders that merge values, but not so much that they could be used as a denial-of- service mechanism. (§5.6.1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-5.6.1.2-1, so there is no linked test.

### [`RFC9110-5.6.1.2-2`](#rfc9110-5.6.1.2-2)

In other words, a recipient MUST accept lists that satisfy the following syntax: (§5.6.1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-5.6.1.2-2, so there is no linked test.

### [`RFC9110-5.6.3-1`](#rfc9110-5.6.3-1)

A sender MUST NOT generate BWS in messages. (§5.6.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-5.6.3-1, so there is no linked test.

### [`RFC9110-5.6.3-2`](#rfc9110-5.6.3-2)

A recipient MUST parse for such bad whitespace and remove it before interpreting the protocol element. (§5.6.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-5.6.3-2, so there is no linked test.

### [`RFC9110-5.6.4-1`](#rfc9110-5.6.4-1)

Recipients that process the value of a quoted-string MUST handle a quoted-pair as if it were replaced by the octet following the backslash. (§5.6.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-5.6.4-1, so there is no linked test.

### [`RFC9110-5.6.7-1`](#rfc9110-5.6.7-1)

A recipient that parses a timestamp value in an HTTP field MUST accept all three HTTP-date formats. (§5.6.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-5.6.7-1, so there is no linked test.

### [`RFC9110-5.6.7-2`](#rfc9110-5.6.7-2)

When a sender generates a field that contains one or more timestamps defined as HTTP-date, the sender MUST generate those timestamps in the IMF-fixdate format. (§5.6.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-5.6.7-2, so there is no linked test.

### [`RFC9110-5.6.7-3`](#rfc9110-5.6.7-3)

A sender MUST NOT generate additional whitespace in an HTTP-date beyond that specifically included as SP in the grammar. (§5.6.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-5.6.7-3, so there is no linked test.

### [`RFC9110-5.6.7-4`](#rfc9110-5.6.7-4)

Recipients of a timestamp value in rfc850-date format, which uses a two-digit year, MUST interpret a timestamp that appears to be more than 50 years in the future as representing the most recent year in the past that had the same last two digits. (§5.6.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-5.6.7-4, so there is no linked test.

### [`RFC9110-6-1`](#rfc9110-6-1)

However, a client MUST retain knowledge of the request when parsing, interpreting, or caching a corresponding response. (§6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-6-1, so there is no linked test.

### [`RFC9110-6.2-1`](#rfc9110-6.2-1)

A client MUST NOT send a version to which it is not conformant. (§6.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-6.2-1, so there is no linked test.

### [`RFC9110-6.2-2`](#rfc9110-6.2-2)

A server MUST NOT send a version to which it is not conformant. (§6.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-6.2-2, so there is no linked test.

### [`RFC9110-6.5.1-1`](#rfc9110-6.5.1-1)

A sender MUST NOT generate a trailer field unless the sender knows the corresponding header field name's definition permits the field to be sent in trailers. (§6.5.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-6.5.1-1, so there is no linked test.

### [`RFC9110-6.5.1-2`](#rfc9110-6.5.1-2)

A recipient MUST NOT merge a trailer field into a header section unless the recipient understands the corresponding header field definition and that definition explicitly permits and defines how trailer field values can be safely merged. (§6.5.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-6.5.1-2, so there is no linked test.

### [`RFC9110-6.5.2-1`](#rfc9110-6.5.2-1)

Trailer fields that might be generated more than once during a message MUST be defined as a list-based field even if each member value is only processed once per field line received. (§6.5.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-6.5.2-1, so there is no linked test.

### [`RFC9110-6.6.1-1`](#rfc9110-6.6.1-1)

An origin server with a clock (as defined in Section 5.6.7) MUST generate a Date header field in all 2xx (Successful), 3xx (Redirection), and 4xx (Client Error) responses (§6.6.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-6.6.1-1, so there is no linked test.

### [`RFC9110-6.6.1-3`](#rfc9110-6.6.1-3)

An origin server without a clock MUST NOT generate a Date header field. (§6.6.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-6.6.1-3, so there is no linked test.

### [`RFC9110-6.6.1-4`](#rfc9110-6.6.1-4)

A recipient with a clock that receives a response message without a Date header field MUST record the time it was received and append a corresponding Date header field to the message's header section if it is cached or forwarded downstream. (§6.6.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-6.6.1-4, so there is no linked test.

### [`RFC9110-7.1-1`](#rfc9110-7.1-1)

These forms MUST NOT be used with other methods. (§7.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.1-1, so there is no linked test.

### [`RFC9110-7.2-1`](#rfc9110-7.2-1)

A user agent MUST generate a Host header field in a request unless it sends that information as an ":authority" pseudo-header field. (§7.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.2-1, so there is no linked test.

### [`RFC9110-7.4-1`](#rfc9110-7.4-1)

Unless the connection is from a trusted gateway, an origin server MUST reject a request if any scheme-specific requirements for the target URI are not met. (§7.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.4-1, so there is no linked test.

### [`RFC9110-7.4-2`](#rfc9110-7.4-2)

In particular, a request for an "https" resource MUST be rejected unless it has been received over a connection that has been secured via a certificate valid for that target URI's origin, as defined by Section 4.2.2. (§7.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.4-2, so there is no linked test.

### [`RFC9110-7.6-1`](#rfc9110-7.6-1)

An intermediary not acting as a tunnel MUST implement the Connection header field, as specified in Section 7.6.1, and exclude fields from being forwarded that are only intended for the incoming connection. (§7.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.6-1, so there is no linked test.

### [`RFC9110-7.6-2`](#rfc9110-7.6-2)

An intermediary MUST NOT forward a message to itself unless it is protected from an infinite request loop. (§7.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.6-2, so there is no linked test.

### [`RFC9110-7.6.1-1`](#rfc9110-7.6.1-1)

When a field aside from Connection is used to supply control information for or about the current connection, the sender MUST list the corresponding field name within the Connection header field. (§7.6.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.6.1-1, so there is no linked test.

### [`RFC9110-7.6.1-2`](#rfc9110-7.6.1-2)

Intermediaries MUST parse a received Connection header field before a message is forwarded and, for each connection-option in this field, remove any header or trailer field(s) from the message with the same name as the connection-option, and then remove the Connection header field itself (or replace it with the intermediary's own control options for the forwarded message). (§7.6.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.6.1-2, so there is no linked test.

### [`RFC9110-7.6.1-3`](#rfc9110-7.6.1-3)

A sender MUST NOT send a connection option corresponding to a field that is intended for all recipients of the content. (§7.6.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.6.1-3, so there is no linked test.

### [`RFC9110-7.6.2-1`](#rfc9110-7.6.2-1)

Each intermediary that receives a TRACE or OPTIONS request containing a Max-Forwards header field MUST check and update its value prior to forwarding the request. (§7.6.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.6.2-1, so there is no linked test.

### [`RFC9110-7.6.2-2`](#rfc9110-7.6.2-2)

If the received value is zero (0), the intermediary MUST NOT forward the request (§7.6.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.6.2-2, so there is no linked test.

### [`RFC9110-7.6.2-3`](#rfc9110-7.6.2-3)

instead, the intermediary MUST respond as the final recipient. (§7.6.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.6.2-3, so there is no linked test.

### [`RFC9110-7.6.2-4`](#rfc9110-7.6.2-4)

If the received Max-Forwards value is greater than zero, the intermediary MUST generate an updated Max-Forwards field in the forwarded message with a field value that is the lesser of a) the received value decremented by one (1) or b) the recipient's maximum supported value for Max-Forwards. (§7.6.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.6.2-4, so there is no linked test.

### [`RFC9110-7.6.3-1`](#rfc9110-7.6.3-1)

A proxy MUST send an appropriate Via header field, as described below, in each message that it forwards. (§7.6.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.6.3-1, so there is no linked test.

### [`RFC9110-7.6.3-2`](#rfc9110-7.6.3-2)

An HTTP-to-HTTP gateway MUST send an appropriate Via header field in each inbound request message (§7.6.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.6.3-2, so there is no linked test.

### [`RFC9110-7.6.3-4`](#rfc9110-7.6.3-4)

A sender MUST NOT combine members that have different received-protocol values. (§7.6.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.6.3-4, so there is no linked test.

### [`RFC9110-7.7-1`](#rfc9110-7.7-1)

A proxy MUST NOT change the host name if the target URI contains a fully qualified domain name. (§7.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.7-1, so there is no linked test.

### [`RFC9110-7.7-2`](#rfc9110-7.7-2)

A proxy MUST NOT modify the "absolute-path" and "query" parts of the received target URI when forwarding it to the next inbound server except as required by that forwarding protocol. (§7.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.7-2, so there is no linked test.

### [`RFC9110-7.7-3`](#rfc9110-7.7-3)

A proxy MUST NOT transform the content (Section 6.4) of a response message that contains a no-transform cache directive (Section 5.2.2.6 of [CACHING]). (§7.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.7-3, so there is no linked test.

### [`RFC9110-7.8-1`](#rfc9110-7.8-1)

A server that sends a 101 (Switching Protocols) response MUST send an Upgrade header field to indicate the new protocol(s) to which the connection is being switched (§7.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.8-1, so there is no linked test.

### [`RFC9110-7.8-2`](#rfc9110-7.8-2)

if multiple protocol layers are being switched, the sender MUST list the protocols in layer-ascending order. (§7.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.8-2, so there is no linked test.

### [`RFC9110-7.8-3`](#rfc9110-7.8-3)

A server MUST NOT switch to a protocol that was not indicated by the client in the corresponding request's Upgrade header field. (§7.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.8-3, so there is no linked test.

### [`RFC9110-7.8-4`](#rfc9110-7.8-4)

A server that sends a 426 (Upgrade Required) response MUST send an Upgrade header field to indicate the acceptable protocols, in order of descending preference. (§7.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.8-4, so there is no linked test.

### [`RFC9110-7.8-5`](#rfc9110-7.8-5)

A server MUST NOT switch protocols unless the received message semantics can be honored by the new protocol; an OPTIONS request can be honored by any protocol. (§7.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.8-5, so there is no linked test.

### [`RFC9110-7.8-6`](#rfc9110-7.8-6)

A sender of Upgrade MUST also send an "Upgrade" connection option in the Connection header field (Section 7.6.1) to inform intermediaries not to forward this field. (§7.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.8-6, so there is no linked test.

### [`RFC9110-7.8-7`](#rfc9110-7.8-7)

A server that receives an Upgrade header field in an HTTP/1.0 request MUST ignore that Upgrade field. (§7.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.8-7, so there is no linked test.

### [`RFC9110-7.8-8`](#rfc9110-7.8-8)

If a server receives both an Upgrade and an Expect header field with the "100-continue" expectation (Section 10.1.1), the server MUST send a 100 (Continue) response before sending a 101 (Switching Protocols) response. (§7.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-7.8-8, so there is no linked test.

### [`RFC9110-8.3.3-1`](#rfc9110-8.3.3-1)

The message body is itself a protocol element; a sender MUST generate only CRLF to represent line breaks between body parts. (§8.3.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-8.3.3-1, so there is no linked test.

### [`RFC9110-8.4-1`](#rfc9110-8.4-1)

If one or more encodings have been applied to a representation, the sender that applied the encodings MUST generate a Content-Encoding header field that lists the content codings in the order in which they were applied. (§8.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-8.4-1, so there is no linked test.

### [`RFC9110-8.6-2`](#rfc9110-8.6-2)

a server MUST NOT send Content-Length in such a response unless its field value equals the decimal number of octets that would have been sent in the content of a response if the same request had used the GET method. (§8.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-8.6-2, so there is no linked test.

### [`RFC9110-8.6-4`](#rfc9110-8.6-4)

a server MUST NOT send Content-Length in such a response unless its field value equals the decimal number of octets that would have been sent in the content of a 200 (OK) response to the same request. (§8.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-8.6-4, so there is no linked test.

### [`RFC9110-8.6-5`](#rfc9110-8.6-5)

A server MUST NOT send a Content-Length header field in any response with a status code of 1xx (Informational) or 204 (No Content). (§8.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-8.6-5, so there is no linked test.

### [`RFC9110-8.6-6`](#rfc9110-8.6-6)

A server MUST NOT send a Content-Length header field in any 2xx (Successful) response to a CONNECT request (Section 9.3.6). (§8.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-8.6-6, so there is no linked test.

### [`RFC9110-8.6-7`](#rfc9110-8.6-7)

Since there is no predefined limit to the length of content, a recipient MUST anticipate potentially large decimal numerals and prevent parsing errors due to integer conversion overflows or precision loss due to integer conversion (Section 17.5). (§8.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-8.6-7, so there is no linked test.

### [`RFC9110-8.6-8`](#rfc9110-8.6-8)

As a result, a sender MUST NOT forward a message with a Content- Length header field value that is known to be incorrect. (§8.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-8.6-8, so there is no linked test.

### [`RFC9110-8.6-9`](#rfc9110-8.6-9)

Likewise, a sender MUST NOT forward a message with a Content-Length header field value that does not match the ABNF above (§8.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-8.6-9, so there is no linked test.

### [`RFC9110-8.7-1`](#rfc9110-8.7-1)

An origin server that receives a Content-Location field in a request message MUST treat the information as transitory request context rather than as metadata to be saved verbatim as part of the representation. (§8.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-8.7-1, so there is no linked test.

### [`RFC9110-8.7-2`](#rfc9110-8.7-2)

However, an origin server MUST NOT use such context information to alter the request semantics. (§8.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-8.7-2, so there is no linked test.

### [`RFC9110-8.8.2.1-1`](#rfc9110-8.8.2.1-1)

An origin server with a clock (as defined in Section 5.6.7) MUST NOT generate a Last-Modified date that is later than the server's time of message origination (Date, Section 6.6.1). (§8.8.2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-8.8.2.1-1, so there is no linked test.

### [`RFC9110-8.8.2.1-2`](#rfc9110-8.8.2.1-2)

If the last modification time is derived from implementation-specific metadata that evaluates to some time in the future, according to the origin server's clock, then the origin server MUST replace that value with the message origination date. (§8.8.2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-8.8.2.1-2, so there is no linked test.

### [`RFC9110-8.8.2.1-3`](#rfc9110-8.8.2.1-3)

An origin server without a clock MUST NOT generate a Last-Modified date for a response unless that date value was assigned to the resource by some other system (presumably one with a clock). (§8.8.2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-8.8.2.1-3, so there is no linked test.

### [`RFC9110-8.8.3-1`](#rfc9110-8.8.3-1)

If an origin server provides an entity tag for a representation and the generation of that entity tag does not satisfy all of the characteristics of a strong validator (Section 8.8.1), then the origin server MUST mark the entity tag as weak by prefixing its opaque value with "W/" (case-sensitive). (§8.8.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-8.8.3-1, so there is no linked test.

### [`RFC9110-9.1-1`](#rfc9110-9.1-1)

All general-purpose servers MUST support the methods GET and HEAD. (§9.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-9.1-1, so there is no linked test.

### [`RFC9110-9.2.1-1`](#rfc9110-9.2.1-1)

If the purpose of such a resource is to perform an unsafe action, then the resource owner MUST disable or disallow that action when it is accessed using a safe request method. (§9.2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-9.2.1-1, so there is no linked test.

### [`RFC9110-9.2.2-1`](#rfc9110-9.2.2-1)

A proxy MUST NOT automatically retry non-idempotent requests. (§9.2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-9.2.2-1, so there is no linked test.

### [`RFC9110-9.3.2-1`](#rfc9110-9.3.2-1)

The HEAD method is identical to GET except that the server MUST NOT send content in the response. (§9.3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-9.3.2-1, so there is no linked test.

### [`RFC9110-9.3.4-1`](#rfc9110-9.3.4-1)

If the target resource does not have a current representation and the PUT successfully creates one, then the origin server MUST inform the user agent by sending a 201 (Created) response. (§9.3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-9.3.4-1, so there is no linked test.

### [`RFC9110-9.3.4-2`](#rfc9110-9.3.4-2)

If the target resource does have a current representation and that representation is successfully modified in accordance with the state of the enclosed representation, then the origin server MUST send either a 200 (OK) or a 204 (No Content) response to indicate successful completion of the request. (§9.3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-9.3.4-2, so there is no linked test.

### [`RFC9110-9.3.4-3`](#rfc9110-9.3.4-3)

An origin server MUST NOT send a validator field (Section 8.8), such as an ETag or Last-Modified field, in a successful response to PUT unless the request's representation data was saved without any transformation applied to the content (i.e., the resource's new representation data is identical to the content received in the PUT request) and the validator field value reflects the new representation. (§9.3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-9.3.4-3, so there is no linked test.

### [`RFC9110-9.3.4-4`](#rfc9110-9.3.4-4)

If the origin server will not make the requested PUT state change to the target resource and instead wishes to have it applied to a different resource, such as when the resource has been moved to a different URI, then the origin server MUST send an appropriate 3xx (Redirection) response (§9.3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-9.3.4-4, so there is no linked test.

### [`RFC9110-9.3.6-1`](#rfc9110-9.3.6-1)

There is no default port; a client MUST send the port number even if the CONNECT request is based on a URI reference that contains an authority component with an elided port (Section 4.1). (§9.3.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-9.3.6-1, so there is no linked test.

### [`RFC9110-9.3.6-2`](#rfc9110-9.3.6-2)

A server MUST reject a CONNECT request that targets an empty or invalid port number, typically by responding with a 400 (Bad Request) status code. (§9.3.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-9.3.6-2, so there is no linked test.

### [`RFC9110-9.3.6-3`](#rfc9110-9.3.6-3)

A tunnel is closed when a tunnel intermediary detects that either side has closed its connection: the intermediary MUST attempt to send any outstanding data that came from the closed side to the other side, close both connections, and then discard any remaining data left undelivered. (§9.3.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-9.3.6-3, so there is no linked test.

### [`RFC9110-9.3.6-4`](#rfc9110-9.3.6-4)

A server MUST NOT send any Transfer-Encoding or Content-Length header fields in a 2xx (Successful) response to CONNECT. (§9.3.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-9.3.6-4, so there is no linked test.

### [`RFC9110-9.3.6-5`](#rfc9110-9.3.6-5)

A client MUST ignore any Content-Length or Transfer-Encoding header fields received in a successful response to CONNECT. (§9.3.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-9.3.6-5, so there is no linked test.

### [`RFC9110-9.3.7-1`](#rfc9110-9.3.7-1)

A proxy MUST NOT generate a Max-Forwards header field while forwarding a request unless that request was received with a Max-Forwards field. (§9.3.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-9.3.7-1, so there is no linked test.

### [`RFC9110-9.3.7-2`](#rfc9110-9.3.7-2)

A client that generates an OPTIONS request containing content MUST send a valid Content-Type header field describing the representation media type. (§9.3.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-9.3.7-2, so there is no linked test.

### [`RFC9110-9.3.8-1`](#rfc9110-9.3.8-1)

A client MUST NOT generate fields in a TRACE request containing sensitive data that might be disclosed by the response. (§9.3.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-9.3.8-1, so there is no linked test.

### [`RFC9110-9.3.8-2`](#rfc9110-9.3.8-2)

A client MUST NOT send content in a TRACE request. (§9.3.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-9.3.8-2, so there is no linked test.

### [`RFC9110-10.1.1-1`](#rfc9110-10.1.1-1)

A client MUST NOT generate a 100-continue expectation in a request that does not include content. (§10.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-10.1.1-1, so there is no linked test.

### [`RFC9110-10.1.1-2`](#rfc9110-10.1.1-2)

A client that will wait for a 100 (Continue) response before sending the request content MUST send an Expect header field containing a 100-continue expectation. (§10.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-10.1.1-2, so there is no linked test.

### [`RFC9110-10.1.1-3`](#rfc9110-10.1.1-3)

A server that receives a 100-continue expectation in an HTTP/1.0 request MUST ignore that expectation. (§10.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-10.1.1-3, so there is no linked test.

### [`RFC9110-10.1.1-4`](#rfc9110-10.1.1-4)

A server that sends a 100 (Continue) response MUST ultimately send a final status code, once it receives and processes the request content, unless the connection is closed prematurely. (§10.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-10.1.1-4, so there is no linked test.

### [`RFC9110-10.1.1-5`](#rfc9110-10.1.1-5)

Upon receiving an HTTP/1.1 (or later) request that has a method, target URI, and complete header section that contains a 100-continue expectation and an indication that request content will follow, an origin server MUST send either: (§10.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-10.1.1-5, so there is no linked test.

### [`RFC9110-10.1.1-6`](#rfc9110-10.1.1-6)

The origin server MUST NOT wait for the content before sending the 100 (Continue) response. (§10.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-10.1.1-6, so there is no linked test.

### [`RFC9110-10.1.1-7`](#rfc9110-10.1.1-7)

Upon receiving an HTTP/1.1 (or later) request that has a method, target URI, and complete header section that contains a 100-continue expectation and indicates a request content will follow, a proxy MUST either: (§10.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-10.1.1-7, so there is no linked test.

### [`RFC9110-10.1.3-1`](#rfc9110-10.1.3-1)

A user agent MUST NOT include the fragment and userinfo components of the URI reference [URI], if any, when generating the Referer field value. (§10.1.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-10.1.3-1, so there is no linked test.

### [`RFC9110-10.1.3-2`](#rfc9110-10.1.3-2)

If the target URI was obtained from a source that does not have its own URI (e.g., input from the user keyboard, or an entry within the user's bookmarks/favorites), the user agent MUST either exclude the Referer header field or send it with a value of "about:blank". (§10.1.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-10.1.3-2, so there is no linked test.

### [`RFC9110-10.1.3-3`](#rfc9110-10.1.3-3)

A user agent MUST NOT send a Referer header field in an unsecured HTTP request if the referring resource was accessed with a secure protocol. (§10.1.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-10.1.3-3, so there is no linked test.

### [`RFC9110-10.1.4-1`](#rfc9110-10.1.4-1)

A sender of TE MUST also send a "TE" connection option within the Connection header field (Section 7.6.1) to inform intermediaries not to forward this field. (§10.1.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-10.1.4-1, so there is no linked test.

### [`RFC9110-10.1.5-2`](#rfc9110-10.1.5-2)

a sender MUST NOT generate advertising or other nonessential information within the product identifier. (§10.1.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-10.1.5-2, so there is no linked test.

### [`RFC9110-10.2.1-1`](#rfc9110-10.2.1-1)

An origin server MUST generate an Allow header field in a 405 (Method Not Allowed) response (§10.2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-10.2.1-1, so there is no linked test.

### [`RFC9110-10.2.1-3`](#rfc9110-10.2.1-3)

A proxy MUST NOT modify the Allow header field -- it does not need to understand all of the indicated methods in order to handle them according to the generic message handling rules. (§10.2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-10.2.1-3, so there is no linked test.

### [`RFC9110-10.2.2-1`](#rfc9110-10.2.2-1)

If the Location value provided in a 3xx (Redirection) response does not have a fragment component, a user agent MUST process the redirection as if the value inherits the fragment component of the URI reference used to generate the target URI (i.e., the redirection inherits the original reference's fragment, if any). (§10.2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-10.2.2-1, so there is no linked test.

### [`RFC9110-11.2-1`](#rfc9110-11.2-1)

Authentication parameters are name/value pairs, where the name token is matched case-insensitively and each parameter name MUST only occur once per challenge. (§11.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-11.2-1, so there is no linked test.

### [`RFC9110-11.5-1`](#rfc9110-11.5-1)

For historical reasons, a sender MUST only generate the quoted-string syntax. (§11.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-11.5-1, so there is no linked test.

### [`RFC9110-11.6.1-1`](#rfc9110-11.6.1-1)

A server generating a 401 (Unauthorized) response MUST send a WWW- Authenticate header field containing at least one challenge. (§11.6.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-11.6.1-1, so there is no linked test.

### [`RFC9110-11.6.1-2`](#rfc9110-11.6.1-2)

A proxy forwarding a response MUST NOT modify any WWW-Authenticate header fields in that response. (§11.6.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-11.6.1-2, so there is no linked test.

### [`RFC9110-11.6.2-1`](#rfc9110-11.6.2-1)

A proxy forwarding a request MUST NOT modify any Authorization header fields in that request. (§11.6.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-11.6.2-1, so there is no linked test.

### [`RFC9110-11.7.1-1`](#rfc9110-11.7.1-1)

A proxy MUST send at least one Proxy-Authenticate header field in each 407 (Proxy Authentication Required) response that it generates. (§11.7.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-11.7.1-1, so there is no linked test.

### [`RFC9110-12.4.2-1`](#rfc9110-12.4.2-1)

A sender of qvalue MUST NOT generate more than three digits after the decimal point. (§12.4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-12.4.2-1, so there is no linked test.

### [`RFC9110-12.5.3-1`](#rfc9110-12.5.3-1)

In order to avoid confusion with issues related to media types, servers that fail a request with a 415 status for reasons unrelated to content codings MUST NOT include the Accept- Encoding header field. (§12.5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-12.5.3-1, so there is no linked test.

### [`RFC9110-12.5.4-1`](#rfc9110-12.5.4-1)

A user agent that does not provide such control to the user MUST NOT send an Accept- Language header field. (§12.5.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-12.5.4-1, so there is no linked test.

### [`RFC9110-12.5.5-1`](#rfc9110-12.5.5-1)

A proxy MUST NOT generate "*" in a Vary field value. (§12.5.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-12.5.5-1, so there is no linked test.

### [`RFC9110-12.5.5-2`](#rfc9110-12.5.5-2)

To inform cache recipients that they MUST NOT use this response to satisfy a later request unless the later request has the same values for the listed header fields as the original request (Section 4.1 of [CACHING]) or reuse of the response has been validated by the origin server. (§12.5.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-12.5.5-2, so there is no linked test.

### [`RFC9110-13.1.1-1`](#rfc9110-13.1.1-1)

An origin server MUST use the strong comparison function when comparing entity tags for If-Match (Section 8.8.3.2), since the client intends this precondition to prevent the method from being applied if there have been any changes to the representation data. (§13.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.1-1, so there is no linked test.

### [`RFC9110-13.1.1-2`](#rfc9110-13.1.1-2)

When an origin server receives a request that selects a representation and that request includes an If-Match header field, the origin server MUST evaluate the If-Match condition per Section 13.2 prior to performing the method. (§13.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.1-2, so there is no linked test.

### [`RFC9110-13.1.1-3`](#rfc9110-13.1.1-3)

An origin server that evaluates an If-Match condition MUST NOT perform the requested method if the condition evaluates to false. (§13.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.1-3, so there is no linked test.

### [`RFC9110-13.1.2-1`](#rfc9110-13.1.2-1)

A recipient MUST use the weak comparison function when comparing entity tags for If-None-Match (Section 8.8.3.2), since weak entity tags can be used for cache validation even if there have been changes to the representation data. (§13.1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.2-1, so there is no linked test.

### [`RFC9110-13.1.2-3`](#rfc9110-13.1.2-3)

When an origin server receives a request that selects a representation and that request includes an If-None-Match header field, the origin server MUST evaluate the If-None-Match condition per Section 13.2 prior to performing the method. (§13.1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.2-3, so there is no linked test.

### [`RFC9110-13.1.2-4`](#rfc9110-13.1.2-4)

An origin server that evaluates an If-None-Match condition MUST NOT perform the requested method if the condition evaluates to false (§13.1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.2-4, so there is no linked test.

### [`RFC9110-13.1.2-5`](#rfc9110-13.1.2-5)

instead, the origin server MUST respond with either a) the 304 (Not Modified) status code if the request method is GET or HEAD or b) the 412 (Precondition Failed) status code for all other request methods. (§13.1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.2-5, so there is no linked test.

### [`RFC9110-13.1.3-1`](#rfc9110-13.1.3-1)

A recipient MUST ignore If-Modified-Since if the request contains an If-None-Match header field; the condition in If-None-Match is considered to be a more accurate replacement for the condition in If- Modified-Since, and the two are only combined for the sake of interoperating with older intermediaries that might not implement If-None-Match. (§13.1.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.3-1, so there is no linked test.

### [`RFC9110-13.1.3-2`](#rfc9110-13.1.3-2)

A recipient MUST ignore the If-Modified-Since header field if the received field value is not a valid HTTP-date, the field value has more than one member, or if the request method is neither GET nor HEAD. (§13.1.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.3-2, so there is no linked test.

### [`RFC9110-13.1.3-3`](#rfc9110-13.1.3-3)

A recipient MUST ignore the If-Modified-Since header field if the resource does not have a modification date available. (§13.1.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.3-3, so there is no linked test.

### [`RFC9110-13.1.3-4`](#rfc9110-13.1.3-4)

A recipient MUST interpret an If-Modified-Since field value's timestamp in terms of the origin server's clock. (§13.1.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.3-4, so there is no linked test.

### [`RFC9110-13.1.4-1`](#rfc9110-13.1.4-1)

A recipient MUST ignore If-Unmodified-Since if the request contains an If-Match header field; the condition in If-Match is considered to be a more accurate replacement for the condition in If-Unmodified- Since, and the two are only combined for the sake of interoperating with older intermediaries that might not implement If-Match. (§13.1.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.4-1, so there is no linked test.

### [`RFC9110-13.1.4-2`](#rfc9110-13.1.4-2)

A recipient MUST ignore the If-Unmodified-Since header field if the received field value is not a valid HTTP-date (including when the field value appears to be a list of dates). (§13.1.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.4-2, so there is no linked test.

### [`RFC9110-13.1.4-3`](#rfc9110-13.1.4-3)

A recipient MUST ignore the If-Unmodified-Since header field if the resource does not have a modification date available. (§13.1.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.4-3, so there is no linked test.

### [`RFC9110-13.1.4-4`](#rfc9110-13.1.4-4)

A recipient MUST interpret an If-Unmodified-Since field value's timestamp in terms of the origin server's clock. (§13.1.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.4-4, so there is no linked test.

### [`RFC9110-13.1.4-5`](#rfc9110-13.1.4-5)

When an origin server receives a request that selects a representation and that request includes an If-Unmodified-Since header field without an If-Match header field, the origin server MUST evaluate the If-Unmodified-Since condition per Section 13.2 prior to performing the method. (§13.1.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.4-5, so there is no linked test.

### [`RFC9110-13.1.4-6`](#rfc9110-13.1.4-6)

An origin server that evaluates an If-Unmodified-Since condition MUST NOT perform the requested method if the condition evaluates to false. (§13.1.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.4-6, so there is no linked test.

### [`RFC9110-13.1.5-1`](#rfc9110-13.1.5-1)

A client MUST NOT generate an If-Range header field in a request that does not contain a Range header field. (§13.1.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.5-1, so there is no linked test.

### [`RFC9110-13.1.5-2`](#rfc9110-13.1.5-2)

A server MUST ignore an If- Range header field received in a request that does not contain a Range header field. (§13.1.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.5-2, so there is no linked test.

### [`RFC9110-13.1.5-3`](#rfc9110-13.1.5-3)

An origin server MUST ignore an If-Range header field received in a request for a target resource that does not support Range requests. (§13.1.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.5-3, so there is no linked test.

### [`RFC9110-13.1.5-4`](#rfc9110-13.1.5-4)

A client MUST NOT generate an If-Range header field containing an entity tag that is marked as weak. (§13.1.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.5-4, so there is no linked test.

### [`RFC9110-13.1.5-5`](#rfc9110-13.1.5-5)

A client MUST NOT generate an If- Range header field containing an HTTP-date unless the client has no entity tag for the corresponding representation and the date is a strong validator in the sense defined by Section 8.8.2.2. (§13.1.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.5-5, so there is no linked test.

### [`RFC9110-13.1.5-6`](#rfc9110-13.1.5-6)

A server that receives an If-Range header field on a Range request MUST evaluate the condition per Section 13.2 prior to performing the method. (§13.1.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.5-6, so there is no linked test.

### [`RFC9110-13.1.5-7`](#rfc9110-13.1.5-7)

A recipient of an If-Range header field MUST ignore the Range header field if the If-Range condition evaluates to false. (§13.1.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.1.5-7, so there is no linked test.

### [`RFC9110-13.2.1-1`](#rfc9110-13.2.1-1)

Except when excluded below, a recipient cache or origin server MUST evaluate received request preconditions after it has successfully performed its normal request checks and just before it would process the request content (if any) or perform the action associated with the request method. (§13.2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.2.1-1, so there is no linked test.

### [`RFC9110-13.2.1-2`](#rfc9110-13.2.1-2)

A server MUST ignore all received preconditions if its response to the same request without those conditions, prior to processing the request content, would have been a status code other than a 2xx (Successful) or 412 (Precondition Failed). (§13.2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.2.1-2, so there is no linked test.

### [`RFC9110-13.2.1-3`](#rfc9110-13.2.1-3)

A server that is not the origin server for the target resource and cannot act as a cache for requests on the target resource MUST NOT evaluate the conditional request header fields defined by this specification (§13.2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.2.1-3, so there is no linked test.

### [`RFC9110-13.2.1-4`](#rfc9110-13.2.1-4)

it MUST forward them if the request is forwarded, since the generating client intends that they be evaluated by a server that can provide a current representation. (§13.2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.2.1-4, so there is no linked test.

### [`RFC9110-13.2.1-5`](#rfc9110-13.2.1-5)

Likewise, a server MUST ignore the conditional request header fields defined by this specification when received with a request method that does not involve the selection or modification of a selected representation, such as CONNECT, OPTIONS, or TRACE. (§13.2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.2.1-5, so there is no linked test.

### [`RFC9110-13.2.2-1`](#rfc9110-13.2.2-1)

A recipient cache or origin server MUST evaluate the request preconditions defined by this specification in the following order: (§13.2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-13.2.2-1, so there is no linked test.

### [`RFC9110-14.1.2-1`](#rfc9110-14.1.2-1)

Since there is no predefined limit to the length of content, recipients MUST anticipate potentially large decimal numerals and prevent parsing errors due to integer conversion overflows. (§14.1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-14.1.2-1, so there is no linked test.

### [`RFC9110-14.2-1`](#rfc9110-14.2-1)

A server MUST ignore a Range header field received with a request method that is unrecognized or for which range handling is not defined. (§14.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-14.2-1, so there is no linked test.

### [`RFC9110-14.2-2`](#rfc9110-14.2-2)

An origin server MUST ignore a Range header field that contains a range unit it does not understand. (§14.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-14.2-2, so there is no linked test.

### [`RFC9110-14.3-1`](#rfc9110-14.3-1)

Conversely, a client MUST NOT assume that receiving an Accept-Ranges field means that future range requests will return partial responses. (§14.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-14.3-1, so there is no linked test.

### [`RFC9110-14.4-1`](#rfc9110-14.4-1)

If a 206 (Partial Content) response contains a Content-Range header field with a range unit (Section 14.1) that the recipient does not understand, the recipient MUST NOT attempt to recombine it with a stored representation. (§14.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-14.4-1, so there is no linked test.

### [`RFC9110-14.4-2`](#rfc9110-14.4-2)

A server MUST ignore a Content-Range header field received in a request with a method for which Content-Range support is not defined. (§14.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-14.4-2, so there is no linked test.

### [`RFC9110-14.4-3`](#rfc9110-14.4-3)

The recipient of an invalid Content-Range MUST NOT attempt to recombine the received content with a stored representation. (§14.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-14.4-3, so there is no linked test.

### [`RFC9110-15-1`](#rfc9110-15-1)

However, a client MUST understand the class of any status code, as indicated by the first digit, and treat an unrecognized status code as being equivalent to the x00 status code of that class. (§15)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15-1, so there is no linked test.

### [`RFC9110-15.2-1`](#rfc9110-15.2-1)

Since HTTP/1.0 did not define any 1xx status codes, a server MUST NOT send a 1xx response to an HTTP/1.0 client. (§15.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.2-1, so there is no linked test.

### [`RFC9110-15.2-2`](#rfc9110-15.2-2)

A client MUST be able to parse one or more 1xx responses received prior to a final response, even if the client does not expect one. (§15.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.2-2, so there is no linked test.

### [`RFC9110-15.2-3`](#rfc9110-15.2-3)

A proxy MUST forward 1xx responses unless the proxy itself requested the generation of the 1xx response. (§15.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.2-3, so there is no linked test.

### [`RFC9110-15.2.2-1`](#rfc9110-15.2.2-1)

The server MUST generate an Upgrade header field in the response that indicates which protocol(s) will be in effect after this response. (§15.2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.2.2-1, so there is no linked test.

### [`RFC9110-15.3.6-1`](#rfc9110-15.3.6-1)

Since the 205 status code implies that no additional content will be provided, a server MUST NOT generate content in a 205 response. (§15.3.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.3.6-1, so there is no linked test.

### [`RFC9110-15.3.7-1`](#rfc9110-15.3.7-1)

A client MUST inspect a 206 response's Content-Type and Content-Range field(s) to determine what parts are enclosed and whether additional requests are needed. (§15.3.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.3.7-1, so there is no linked test.

### [`RFC9110-15.3.7-2`](#rfc9110-15.3.7-2)

A server that generates a 206 response MUST generate the following header fields, in addition to those required in the subsections below, if the field would have been sent in a 200 (OK) response to the same request: Date, Cache-Control, ETag, Expires, Content-Location, and Vary. (§15.3.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.3.7-2, so there is no linked test.

### [`RFC9110-15.3.7-3`](#rfc9110-15.3.7-3)

Otherwise, a sender MUST generate all of the representation header fields that would have been sent in a 200 (OK) response to the same request. (§15.3.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.3.7-3, so there is no linked test.

### [`RFC9110-15.3.7.1-1`](#rfc9110-15.3.7.1-1)

If a single part is being transferred, the server generating the 206 response MUST generate a Content-Range header field, describing what range of the selected representation is enclosed, and a content consisting of the range. (§15.3.7.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.3.7.1-1, so there is no linked test.

### [`RFC9110-15.3.7.2-1`](#rfc9110-15.3.7.2-1)

If multiple parts are being transferred, the server generating the 206 response MUST generate "multipart/byteranges" content, as defined in Section 14.6, and a Content-Type header field containing the "multipart/byteranges" media type and its required boundary parameter. (§15.3.7.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.3.7.2-1, so there is no linked test.

### [`RFC9110-15.3.7.2-2`](#rfc9110-15.3.7.2-2)

To avoid confusion with single-part responses, a server MUST NOT generate a Content-Range header field in the HTTP header section of a multiple part response (this field will be sent in each part instead). (§15.3.7.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.3.7.2-2, so there is no linked test.

### [`RFC9110-15.3.7.2-3`](#rfc9110-15.3.7.2-3)

Within the header area of each body part in the multipart content, the server MUST generate a Content-Range header field corresponding to the range being enclosed in that body part. (§15.3.7.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.3.7.2-3, so there is no linked test.

### [`RFC9110-15.3.7.2-4`](#rfc9110-15.3.7.2-4)

A server MUST NOT generate a multipart response to a request for a single range, since a client that does not request multiple parts might not support multipart responses. (§15.3.7.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.3.7.2-4, so there is no linked test.

### [`RFC9110-15.3.7.2-5`](#rfc9110-15.3.7.2-5)

A client that cannot process a "multipart/byteranges" response MUST NOT generate a request that asks for multiple ranges. (§15.3.7.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.3.7.2-5, so there is no linked test.

### [`RFC9110-15.3.7.2-6`](#rfc9110-15.3.7.2-6)

A client that receives a multipart response MUST inspect the Content-Range header field present in each body part in order to determine which range is contained in that body part; a client cannot rely on receiving the same ranges that it requested, nor the same order that it requested. (§15.3.7.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.3.7.2-6, so there is no linked test.

### [`RFC9110-15.3.7.3-1`](#rfc9110-15.3.7.3-1)

If all of the matching stored responses are 206 responses, then the stored response with the most recent header fields is used as the source of header fields for the combined response, except that the client MUST use other header fields provided in the new response, aside from Content-Range, to replace all instances of the corresponding header fields in the stored response. (§15.3.7.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.3.7.3-1, so there is no linked test.

### [`RFC9110-15.3.7.3-2`](#rfc9110-15.3.7.3-2)

If the union consists of the entire range of the representation, then the client MUST process the combined response as if it were a complete 200 (OK) response, including a Content-Length header field that reflects the complete length. (§15.3.7.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.3.7.3-2, so there is no linked test.

### [`RFC9110-15.3.7.3-3`](#rfc9110-15.3.7.3-3)

Otherwise, the client MUST process the set of continuous ranges as one of the following: an incomplete 200 (OK) response if the combined response is a prefix of the representation, a single 206 (Partial Content) response containing "multipart/byteranges" content, or multiple 206 (Partial Content) responses, each with one continuous range that is indicated by a Content-Range header field. (§15.3.7.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.3.7.3-3, so there is no linked test.

### [`RFC9110-15.4.5-1`](#rfc9110-15.4.5-1)

The server generating a 304 response MUST generate any of the following header fields that would have been sent in a 200 (OK) response to the same request: (§15.4.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.4.5-1, so there is no linked test.

### [`RFC9110-15.4.8-1`](#rfc9110-15.4.8-1)

The 307 (Temporary Redirect) status code indicates that the target resource resides temporarily under a different URI and the user agent MUST NOT change the request method if it performs an automatic redirection to that URI. (§15.4.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.4.8-1, so there is no linked test.

### [`RFC9110-15.5.2-1`](#rfc9110-15.5.2-1)

The server generating a 401 response MUST send a WWW-Authenticate header field (Section 11.6.1) containing at least one challenge applicable to the target resource. (§15.5.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.5.2-1, so there is no linked test.

### [`RFC9110-15.5.6-1`](#rfc9110-15.5.6-1)

The origin server MUST generate an Allow header field in a 405 response containing a list of the target resource's currently supported methods. (§15.5.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.5.6-1, so there is no linked test.

### [`RFC9110-15.5.8-1`](#rfc9110-15.5.8-1)

The proxy MUST send a Proxy-Authenticate header field (Section 11.7.1) containing a challenge applicable to that proxy for the request. (§15.5.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.5.8-1, so there is no linked test.

### [`RFC9110-15.5.20-1`](#rfc9110-15.5.20-1)

A proxy MUST NOT generate a 421 response. (§15.5.20)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.5.20-1, so there is no linked test.

### [`RFC9110-15.5.22-1`](#rfc9110-15.5.22-1)

The server MUST send an Upgrade header field in a 426 response to indicate the required protocol(s) (Section 7.8). (§15.5.22)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-15.5.22-1, so there is no linked test.

### [`RFC9110-16.1.1-1`](#rfc9110-16.1.1-1)

HTTP method registrations MUST include the following fields: (§16.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-16.1.1-1, so there is no linked test.

### [`RFC9110-16.2.1-1`](#rfc9110-16.2.1-1)

A registration MUST include the following fields: (§16.2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-16.2.1-1, so there is no linked test.

### [`RFC9110-16.3.1-1`](#rfc9110-16.3.1-1)

It MUST conform to the field-name syntax defined in Section 5.1 (§16.3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-16.3.1-1, so there is no linked test.

### [`RFC9110-16.4.1-1`](#rfc9110-16.4.1-1)

Registrations MUST include the following fields: (§16.4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-16.4.1-1, so there is no linked test.

### [`RFC9110-16.4.2-1`](#rfc9110-16.4.2-1)

HTTP authentication is presumed to be stateless: all of the information necessary to authenticate a request MUST be provided in the request, rather than be dependent on the server remembering prior requests. (§16.4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-16.4.2-1, so there is no linked test.

### [`RFC9110-16.4.2-2`](#rfc9110-16.4.2-2)

New schemes MUST NOT use it in a way incompatible with that definition. (§16.4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-16.4.2-2, so there is no linked test.

### [`RFC9110-16.5.1-1`](#rfc9110-16.5.1-1)

Registration of an HTTP Range Unit MUST include the following fields: (§16.5.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-16.5.1-1, so there is no linked test.

### [`RFC9110-16.6.1-1`](#rfc9110-16.6.1-1)

Content coding registrations MUST include the following fields: (§16.6.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-16.6.1-1, so there is no linked test.

### [`RFC9110-16.6.1-2`](#rfc9110-16.6.1-2)

Names of content codings MUST NOT overlap with names of transfer codings (per the "HTTP Transfer Coding Registry" located at <https://www.iana.org/assignments/http-parameters/>) unless the encoding transformation is identical (as is the case for the compression codings defined in Section 8.4.1). (§16.6.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-16.6.1-2, so there is no linked test.

### [`RFC9110-16.6.1-3`](#rfc9110-16.6.1-3)

Values to be added to this namespace require IETF Review (see Section 4.8 of [RFC8126]) and MUST conform to the purpose of content coding defined in Section 8.4.1. (§16.6.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-16.6.1-3, so there is no linked test.

### [`RFC9110-16.7-1`](#rfc9110-16.7-1)

The registration MUST name a responsible party for the registration. (§16.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-16.7-1, so there is no linked test.

### [`RFC9110-16.7-2`](#rfc9110-16.7-2)

The registration MUST name a point of contact. (§16.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9110-16.7-2, so there is no linked test.

## Requirement list review

No requirement list review is recorded for RFC 9110, so there is no recorded check of its requirements against the original RFC, sentence by sentence.

## Superseded

No document obsoletes RFC 9110, so its obligations are stated where they were written.
