# RFC 8538 - Notification Message Support for BGP Graceful Restart

Notification GR. Every requirement listed for RFC 8538, the tests linked to it, and their recorded reviews. This summary is excluded from automatic compliance checks.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 1 | of 2 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 2 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 2 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 2 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 2 | 2 of 2 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 1 | of 2 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 2 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 2 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 2 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 2 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 2 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level), not checked | 2 | of 2 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements listed in this summary. This RFC is excluded from automatic checks (backlog), so these requirements are not checked. The counts above show what the summary records. |

The 9 counts marked as a part above are the whole of the 2 mandatory requirements: they add up to 2. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | Notification GR |
| Automatic checks | Excluded (backlog) |
| Requirements | 2 |
| Mandatory requirements (MUST level), not checked | 2 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 1 |
| Nightly-only evidence | 0 |
| Test tags | 2 |
| Tests linked to requirements | 2 |
| Recorded audit verdicts | 0 |
| Fault test records | 2 |
| Summary | `standards/rfc/short/rfc8538.md` |
| Requirement table | `standards/rfc/requirements/rfc8538.md` |
| RFC text | `standards/rfc/full/rfc8538.txt` |

## Automatic checks

Excluded from automatic checks (backlog, the requirements have not been extracted from the document yet; this is work owed rather than a decision): Not enrolled: two requirements are extracted (RFC8538-4.1-1 and RFC8538-4.1-2) and the others are not. The source text is standards/rfc/full/rfc8538.txt, so the rest of the extraction is owed. Ze does not implement this document, and no obligation here is gated.

## Published support status

**Area:** Notification GR

**Test verification:** not walked

**Evidence:** -

**Unmet:** -


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 1 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 0 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 1 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level), not checked** | **2** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (1):** [`RFC8538-4.1-2`](#rfc8538-4.1-2)

**No test and no annotation (1):** [`RFC8538-4.1-1`](#rfc8538-4.1-1)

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

Source: [data/rfc/rfc8538.json](../../../../../data/rfc/rfc8538.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC8538-4.1-1` | If the "N" bit has not been exchanged with the peer, then to deal with possible consecutive restarts, a route (from the peer) previously marked as stale MUST be deleted. (Section 4.1) | MUST | 4.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8538-4.1-2` | To put an upper bound on the amount of time a router retains the stale routes, an implementation MUST support a (configurable) timer, called the "stale timer", that imposes this upper bound. A suggested default value for the stale timer is 180 seconds. (Section 4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestEndOfRIBWaitEndsStaleRoutesAfterReturn`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_end_of_rib_wait_test.go#L101). **negative:** `unit/verify` [`TestEndOfRIBWaitEndsStaleRoutesAfterReturn`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_end_of_rib_wait_test.go#L102) |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC8538-4.1-1`](#rfc8538-4.1-1) If the "N" bit has not been exchanged with the peer, then to deal with possible consecutive restarts, a route (from the peer) previously marked as stale MUST be deleted. (Section 4.1) | no test | no test carries this requirement id |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC8538-4.1-1`](#rfc8538-4.1-1)

If the "N" bit has not been exchanged with the peer, then to deal with possible consecutive restarts, a route (from the peer) previously marked as stale MUST be deleted. (Section 4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8538-4.1-1, so there is no linked test.

### [`RFC8538-4.1-2`](#rfc8538-4.1-2)

To put an upper bound on the amount of time a router retains the stale routes, an implementation MUST support a (configurable) timer, called the "stale timer", that imposes this upper bound. A suggested default value for the stale timer is 180 seconds. (Section 4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEndOfRIBWaitEndsStaleRoutesAfterReturn`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_end_of_rib_wait_test.go#L102) | unit/verify | mutant, verified |
| positive | [`TestEndOfRIBWaitEndsStaleRoutesAfterReturn`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/gr/rfc4724_end_of_rib_wait_test.go#L101) | unit/verify | mutant, verified |

## Requirement list review

No requirement list review is recorded for RFC 8538, so there is no recorded check of its requirements against the original RFC, sentence by sentence.

## Superseded

No document obsoletes RFC 8538, so its obligations are stated where they were written.
