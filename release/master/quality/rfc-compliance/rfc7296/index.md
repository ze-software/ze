# RFC 7296 - Internet Key Exchange Protocol Version 2 (IKEv2)

IKEv2. Every requirement listed for RFC 7296, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 234 | of 236 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 236 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 236 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 236 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 613 | 613 of 785 tests linked to requirements, 172 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 2 | of 236 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Audit verdicts | 97 | of 236 mandatory requirements reviewed | 1 weak, wrong or unimplemented, 1 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 236 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 236 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 236 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 236 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 236 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 236 | of 245 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 236 mandatory requirements: they add up to 236. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | IKEv2 |
| Automatic checks | Included |
| Requirements | 245 |
| Mandatory requirements (MUST level) | 236 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 2 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 788 |
| Tests linked to requirements | 785 |
| Recorded audit verdicts | 97 |
| Fault test records | 613 |
| Summary | `standards/rfc/short/rfc7296.md` |
| Requirement table | `standards/rfc/requirements/rfc7296.md` |
| RFC text | `standards/rfc/full/rfc7296.txt` |

## Automatic checks

Included in automatic checks: Internet Key Exchange Protocol Version 2 / IKEv2 (RFC 7296): Enrolled with every gated row carrying a positive and a negative `RFC requirement:` tag or an annotation saying why not; `./le rfc check` prints the current row, tag and annotation counts. A tag is its author's claim, not a proof: the independent verdicts in standards/rfc/audit/rfc7296.json say which rows are judged enforced, and the rows judged weak or unimplemented there are open findings, so this enrolment does not claim every row is met. The 2026-08 pilot grew the summary from 23 rows and implemented what was absent: COOKIE (engine/cookie.go), the authenticated and out-of-SA error notifications (engine/notify_error.go), traffic-selector narrowing (engine/ts_narrow.go), per-SPI Child SA Delete (engine/delete.go), Message ID exhaustion (engine/msgid.go), and dual ESP form reception (dataplane/espform_linux.go). One obligation set is extracted and stays gated in its destination spec instead of here: IPComp (plan/spec-ipsec-ipcomp.md). The Configuration payload IRAS obligations that owner ruling D-1 had moved to plan/immediate/spec-ipsec-remote-access.md came back with the responder that discharges them (spec-ike-virtual-ip-assignment): RFC7296-1.7-3, RFC7296-2.19-5 to RFC7296-2.19-8, RFC7296-3.15.1-8 to RFC7296-3.15.1-10, RFC7296-3.15.4-1, RFC7296-4-6 and RFC7296-4-7. Ze takes no IRAC role, which Section 4 permits. The Section 3.2 extraction walk added the two Critical-bit SENDER obligations the summary never carried, RFC7296-3.2-5 (zero asks the recipient to skip an unrecognized payload) and RFC7296-3.2-6 (one asks it to reject the whole message). The same walk added two more the summary never carried, RFC7296-1.3.3-2 (a CREATE_CHILD_SA that replaces an ESP or AH SA carries the REKEY_SA notification) and RFC7296-4-5 (the four-message IKE_SA_INIT and IKE_AUTH exchange establishes two SAs). standards/rfc/extraction/rfc7296.json is signed off (2026-08-02): 261 sites in 104 sections, all classified, so the bound is a recorded walk of the source rather than the 222 extracted rows alone. The sites still relocated-to-spec carry the IPComp obligations owner ruling D-1 moved to plan/spec-ipsec-ipcomp.md, and the requirements are unsourced-ids read from indicative prose that carries no keyword

## Published support status

**Area:** IKEv2

**Test verification:** 234 of 236 MUST proven

**Evidence:** interop 2, functional 7, unit 225

**Unmet:** RFC7296-2.8.3-1, RFC7296-2.8.3-2


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 234 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 2 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **236** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (234):** [`RFC7296-1.2-1`](#rfc7296-1.2-1), [`RFC7296-2.6-1`](#rfc7296-2.6-1), [`RFC7296-2.7-1`](#rfc7296-2.7-1), [`RFC7296-3.3-1`](#rfc7296-3.3-1), [`RFC7296-3.3-2`](#rfc7296-3.3-2), [`RFC7296-3.3.2-1`](#rfc7296-3.3.2-1), [`RFC7296-1.3.3-1`](#rfc7296-1.3.3-1), [`RFC7296-1.3.3-2`](#rfc7296-1.3.3-2), [`RFC7296-1.3.3-3`](#rfc7296-1.3.3-3), [`RFC7296-1.3.3-4`](#rfc7296-1.3.3-4), [`RFC7296-2.9-1`](#rfc7296-2.9-1), [`RFC7296-2.9-2`](#rfc7296-2.9-2), [`RFC7296-2.9.2-1`](#rfc7296-2.9.2-1), [`RFC7296-2.9.2-2`](#rfc7296-2.9.2-2), [`RFC7296-1.3.1-1`](#rfc7296-1.3.1-1), [`RFC7296-1.3.1-2`](#rfc7296-1.3.1-2), [`RFC7296-2.23.1-1`](#rfc7296-2.23.1-1), [`RFC7296-2.23.1-2`](#rfc7296-2.23.1-2), [`RFC7296-2.23.1-3`](#rfc7296-2.23.1-3), [`RFC7296-3.13.1-1`](#rfc7296-3.13.1-1), [`RFC7296-3.13.1-2`](#rfc7296-3.13.1-2), [`RFC7296-3.13.1-3`](#rfc7296-3.13.1-3), [`RFC7296-2.23-1`](#rfc7296-2.23-1), [`RFC7296-2.23-2`](#rfc7296-2.23-2), [`RFC7296-2.23-3`](#rfc7296-2.23-3), [`RFC7296-2.4-1`](#rfc7296-2.4-1), [`RFC7296-2.8-2`](#rfc7296-2.8-2), [`RFC7296-1-1`](#rfc7296-1-1), [`RFC7296-1.2-2`](#rfc7296-1.2-2), [`RFC7296-1.2-3`](#rfc7296-1.2-3), [`RFC7296-1.2-4`](#rfc7296-1.2-4), [`RFC7296-1.2-5`](#rfc7296-1.2-5), [`RFC7296-1.2-6`](#rfc7296-1.2-6), [`RFC7296-2.4-11`](#rfc7296-2.4-11), [`RFC7296-2.4-12`](#rfc7296-2.4-12), [`RFC7296-2.4-13`](#rfc7296-2.4-13), [`RFC7296-2.7-2`](#rfc7296-2.7-2), [`RFC7296-2.10-4`](#rfc7296-2.10-4), [`RFC7296-2.11-1`](#rfc7296-2.11-1), [`RFC7296-2.11-2`](#rfc7296-2.11-2), [`RFC7296-2.11-3`](#rfc7296-2.11-3), [`RFC7296-2.16-11`](#rfc7296-2.16-11), [`RFC7296-2.16-6`](#rfc7296-2.16-6), [`RFC7296-2.16-7`](#rfc7296-2.16-7), [`RFC7296-2.23-7`](#rfc7296-2.23-7), [`RFC7296-2.23-8`](#rfc7296-2.23-8), [`RFC7296-2.23-9`](#rfc7296-2.23-9), [`RFC7296-2.23-10`](#rfc7296-2.23-10), [`RFC7296-2.23-11`](#rfc7296-2.23-11), [`RFC7296-2.23-12`](#rfc7296-2.23-12), [`RFC7296-3.9-2`](#rfc7296-3.9-2), [`RFC7296-1.3-2`](#rfc7296-1.3-2), [`RFC7296-2.8.2-1`](#rfc7296-2.8.2-1), [`RFC7296-3.3.6-3`](#rfc7296-3.3.6-3), [`RFC7296-1.4-3`](#rfc7296-1.4-3), [`RFC7296-1.4-4`](#rfc7296-1.4-4), [`RFC7296-1.4-5`](#rfc7296-1.4-5), [`RFC7296-1.4.1-6`](#rfc7296-1.4.1-6), [`RFC7296-1.4.1-7`](#rfc7296-1.4.1-7), [`RFC7296-1.5-1`](#rfc7296-1.5-1), [`RFC7296-2.12-1`](#rfc7296-2.12-1), [`RFC7296-2.24-1`](#rfc7296-2.24-1), [`RFC7296-2.24-2`](#rfc7296-2.24-2), [`RFC7296-2.16-12`](#rfc7296-2.16-12), [`RFC7296-2.16-13`](#rfc7296-2.16-13), [`RFC7296-2.16-14`](#rfc7296-2.16-14), [`RFC7296-2.16-15`](#rfc7296-2.16-15), [`RFC7296-3.1-13`](#rfc7296-3.1-13), [`RFC7296-3.5-5`](#rfc7296-3.5-5), [`RFC7296-3.5-6`](#rfc7296-3.5-6), [`RFC7296-1.4.1-1`](#rfc7296-1.4.1-1), [`RFC7296-1.4.1-4`](#rfc7296-1.4.1-4), [`RFC7296-1.4.1-5`](#rfc7296-1.4.1-5), [`RFC7296-2.4-9`](#rfc7296-2.4-9), [`RFC7296-2.4-10`](#rfc7296-2.4-10), [`RFC7296-2.16-5`](#rfc7296-2.16-5), [`RFC7296-3.4-1`](#rfc7296-3.4-1), [`RFC7296-1.3-1`](#rfc7296-1.3-1), [`RFC7296-2.1-3`](#rfc7296-2.1-3), [`RFC7296-2.1-4`](#rfc7296-2.1-4), [`RFC7296-2.1-5`](#rfc7296-2.1-5), [`RFC7296-2.1-6`](#rfc7296-2.1-6), [`RFC7296-2.1-7`](#rfc7296-2.1-7), [`RFC7296-2.1-8`](#rfc7296-2.1-8), [`RFC7296-2.2-1`](#rfc7296-2.2-1), [`RFC7296-2.2-2`](#rfc7296-2.2-2), [`RFC7296-2.2-3`](#rfc7296-2.2-3), [`RFC7296-2.3-2`](#rfc7296-2.3-2), [`RFC7296-2.3-4`](#rfc7296-2.3-4), [`RFC7296-2.3-5`](#rfc7296-2.3-5), [`RFC7296-2.3-7`](#rfc7296-2.3-7), [`RFC7296-2.3-8`](#rfc7296-2.3-8), [`RFC7296-2.3-9`](#rfc7296-2.3-9), [`RFC7296-2.25-1`](#rfc7296-2.25-1), [`RFC7296-2.8-5`](#rfc7296-2.8-5), [`RFC7296-2.8-6`](#rfc7296-2.8-6), [`RFC7296-2.8-7`](#rfc7296-2.8-7), [`RFC7296-2.8.1-1`](#rfc7296-2.8.1-1), [`RFC7296-2.18-2`](#rfc7296-2.18-2), [`RFC7296-2.18-3`](#rfc7296-2.18-3), [`RFC7296-3.16-1`](#rfc7296-3.16-1), [`RFC7296-3.16-2`](#rfc7296-3.16-2), [`RFC7296-3.16-3`](#rfc7296-3.16-3), [`RFC7296-3.16-4`](#rfc7296-3.16-4), [`RFC7296-1.7-2`](#rfc7296-1.7-2), [`RFC7296-2-1`](#rfc7296-2-1), [`RFC7296-2.5-1`](#rfc7296-2.5-1), [`RFC7296-2.5-2`](#rfc7296-2.5-2), [`RFC7296-2.5-6`](#rfc7296-2.5-6), [`RFC7296-2.5-7`](#rfc7296-2.5-7), [`RFC7296-2.5-8`](#rfc7296-2.5-8), [`RFC7296-2.5-9`](#rfc7296-2.5-9), [`RFC7296-2.5-11`](#rfc7296-2.5-11), [`RFC7296-2.5-13`](#rfc7296-2.5-13), [`RFC7296-2.5-14`](#rfc7296-2.5-14), [`RFC7296-2.5-15`](#rfc7296-2.5-15), [`RFC7296-2.5-16`](#rfc7296-2.5-16), [`RFC7296-2.5-17`](#rfc7296-2.5-17), [`RFC7296-2.5-18`](#rfc7296-2.5-18), [`RFC7296-2.21.2-1`](#rfc7296-2.21.2-1), [`RFC7296-2.21.2-2`](#rfc7296-2.21.2-2), [`RFC7296-2.21.2-3`](#rfc7296-2.21.2-3), [`RFC7296-2.21.3-1`](#rfc7296-2.21.3-1), [`RFC7296-2.21.4-1`](#rfc7296-2.21.4-1), [`RFC7296-2.21.4-2`](#rfc7296-2.21.4-2), [`RFC7296-2.21.4-3`](#rfc7296-2.21.4-3), [`RFC7296-2.21.4-4`](#rfc7296-2.21.4-4), [`RFC7296-2.21.4-5`](#rfc7296-2.21.4-5), [`RFC7296-2.21.4-6`](#rfc7296-2.21.4-6), [`RFC7296-2.21.4-7`](#rfc7296-2.21.4-7), [`RFC7296-3.10.1-1`](#rfc7296-3.10.1-1), [`RFC7296-3.10.1-2`](#rfc7296-3.10.1-2), [`RFC7296-3.10.1-3`](#rfc7296-3.10.1-3), [`RFC7296-2.6-2`](#rfc7296-2.6-2), [`RFC7296-2.6-3`](#rfc7296-2.6-3), [`RFC7296-2.6-4`](#rfc7296-2.6-4), [`RFC7296-2.6-5`](#rfc7296-2.6-5), [`RFC7296-2.6.1-1`](#rfc7296-2.6.1-1), [`RFC7296-2.10-2`](#rfc7296-2.10-2), [`RFC7296-2.10-3`](#rfc7296-2.10-3), [`RFC7296-2.13-1`](#rfc7296-2.13-1), [`RFC7296-2.13-3`](#rfc7296-2.13-3), [`RFC7296-2.13-4`](#rfc7296-2.13-4), [`RFC7296-2.15-1`](#rfc7296-2.15-1), [`RFC7296-2.15-2`](#rfc7296-2.15-2), [`RFC7296-2.17-1`](#rfc7296-2.17-1), [`RFC7296-2.17-2`](#rfc7296-2.17-2), [`RFC7296-3.1-1`](#rfc7296-3.1-1), [`RFC7296-3.1-2`](#rfc7296-3.1-2), [`RFC7296-3.1-3`](#rfc7296-3.1-3), [`RFC7296-3.1-4`](#rfc7296-3.1-4), [`RFC7296-3.1-5`](#rfc7296-3.1-5), [`RFC7296-3.1-6`](#rfc7296-3.1-6), [`RFC7296-3.1-7`](#rfc7296-3.1-7), [`RFC7296-3.1-8`](#rfc7296-3.1-8), [`RFC7296-3.1-9`](#rfc7296-3.1-9), [`RFC7296-3.1-11`](#rfc7296-3.1-11), [`RFC7296-3.1-12`](#rfc7296-3.1-12), [`RFC7296-3.2-2`](#rfc7296-3.2-2), [`RFC7296-3.2-3`](#rfc7296-3.2-3), [`RFC7296-3.2-4`](#rfc7296-3.2-4), [`RFC7296-3.2-5`](#rfc7296-3.2-5), [`RFC7296-3.2-6`](#rfc7296-3.2-6), [`RFC7296-3.3-3`](#rfc7296-3.3-3), [`RFC7296-3.3-4`](#rfc7296-3.3-4), [`RFC7296-3.3-5`](#rfc7296-3.3-5), [`RFC7296-3.3-6`](#rfc7296-3.3-6), [`RFC7296-3.3-7`](#rfc7296-3.3-7), [`RFC7296-3.3.1-1`](#rfc7296-3.3.1-1), [`RFC7296-3.3.1-2`](#rfc7296-3.3.1-2), [`RFC7296-3.3.3-1`](#rfc7296-3.3.3-1), [`RFC7296-3.3.4-2`](#rfc7296-3.3.4-2), [`RFC7296-3.3.4-3`](#rfc7296-3.3.4-3), [`RFC7296-3.3.5-1`](#rfc7296-3.3.5-1), [`RFC7296-3.3.5-2`](#rfc7296-3.3.5-2), [`RFC7296-3.3.5-3`](#rfc7296-3.3.5-3), [`RFC7296-3.3.5-4`](#rfc7296-3.3.5-4), [`RFC7296-3.3.5-5`](#rfc7296-3.3.5-5), [`RFC7296-3.3.6-4`](#rfc7296-3.3.6-4), [`RFC7296-3.3.6-5`](#rfc7296-3.3.6-5), [`RFC7296-3.3.6-7`](#rfc7296-3.3.6-7), [`RFC7296-3.9-1`](#rfc7296-3.9-1), [`RFC7296-3.10-3`](#rfc7296-3.10-3), [`RFC7296-3.10-4`](#rfc7296-3.10-4), [`RFC7296-3.10-5`](#rfc7296-3.10-5), [`RFC7296-3.11-1`](#rfc7296-3.11-1), [`RFC7296-3.11-2`](#rfc7296-3.11-2), [`RFC7296-3.12-2`](#rfc7296-3.12-2), [`RFC7296-3.12-3`](#rfc7296-3.12-3), [`RFC7296-3.12-4`](#rfc7296-3.12-4), [`RFC7296-3.14-2`](#rfc7296-3.14-2), [`RFC7296-3.14-3`](#rfc7296-3.14-3), [`RFC7296-3.14-4`](#rfc7296-3.14-4), [`RFC7296-3.14-5`](#rfc7296-3.14-5), [`RFC7296-3.14-6`](#rfc7296-3.14-6), [`RFC7296-3.14-7`](#rfc7296-3.14-7), [`RFC7296-5-2`](#rfc7296-5-2), [`RFC7296-5-3`](#rfc7296-5-3), [`RFC7296-2.19-1`](#rfc7296-2.19-1), [`RFC7296-2.19-4`](#rfc7296-2.19-4), [`RFC7296-2.20-1`](#rfc7296-2.20-1), [`RFC7296-3.15.1-2`](#rfc7296-3.15.1-2), [`RFC7296-3.15.1-5`](#rfc7296-3.15.1-5), [`RFC7296-3.15.1-6`](#rfc7296-3.15.1-6), [`RFC7296-3.15.1-7`](#rfc7296-3.15.1-7), [`RFC7296-1.7-3`](#rfc7296-1.7-3), [`RFC7296-2.19-5`](#rfc7296-2.19-5), [`RFC7296-2.19-6`](#rfc7296-2.19-6), [`RFC7296-2.19-7`](#rfc7296-2.19-7), [`RFC7296-2.19-8`](#rfc7296-2.19-8), [`RFC7296-3.15.1-8`](#rfc7296-3.15.1-8), [`RFC7296-3.15.1-9`](#rfc7296-3.15.1-9), [`RFC7296-3.15.1-10`](#rfc7296-3.15.1-10), [`RFC7296-3.15.4-1`](#rfc7296-3.15.4-1), [`RFC7296-4-6`](#rfc7296-4-6), [`RFC7296-4-7`](#rfc7296-4-7), [`RFC7296-2.4-3`](#rfc7296-2.4-3), [`RFC7296-2.4-4`](#rfc7296-2.4-4), [`RFC7296-3.4-2`](#rfc7296-3.4-2), [`RFC7296-3.4-3`](#rfc7296-3.4-3), [`RFC7296-3.3.6-8`](#rfc7296-3.3.6-8), [`RFC7296-2.4-14`](#rfc7296-2.4-14), [`RFC7296-2.8-8`](#rfc7296-2.8-8), [`RFC7296-4-1`](#rfc7296-4-1), [`RFC7296-2.15-3`](#rfc7296-2.15-3), [`RFC7296-3.3.4-4`](#rfc7296-3.3.4-4), [`RFC7296-3.5-2`](#rfc7296-3.5-2), [`RFC7296-3.5-3`](#rfc7296-3.5-3), [`RFC7296-3.5-4`](#rfc7296-3.5-4), [`RFC7296-3.6-1`](#rfc7296-3.6-1), [`RFC7296-3.6-2`](#rfc7296-3.6-2), [`RFC7296-3.6-3`](#rfc7296-3.6-3), [`RFC7296-4-4`](#rfc7296-4-4), [`RFC7296-4-5`](#rfc7296-4-5)

**Annotated (including scoped evidence) (2):** [`RFC7296-2.8.3-1`](#rfc7296-2.8.3-1), [`RFC7296-2.8.3-2`](#rfc7296-2.8.3-2)

## Figures

- **MUST bar**: Ze verified 234, Not built 2
- **Overview bar**: Ze MUST verified 234, SHOULD verified 4, Tests awaiting verification 2, Not assessed 3, Not built 2

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 236 |
| MUST rows kept (the MUST bar) | 236 |
| Ze verified | 234 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 2 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 9 |
| SHOULD verified | 4 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 2 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 3 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc7296.json](../../../../../data/rfc/rfc7296.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC7296-1.2-1` | The first pair of messages (IKE_SA_INIT) negotiate cryptographic algorithms, exchange nonces, and do a Diffie-Hellman exchange [DH]. The second pair of messages (IKE_AUTH) authenticate the previous messages, exchange identities and certificates, and establish the first Child SA. Parts of these messages are encrypted and integrity protected with keys established through the IKE_SA_INIT exchange, so the identities are hidden from eavesdroppers and all fields in all the messages are authenticated. (§1.2) | MUST | 1.2 - The initial exchanges | **positive:** `unit/verify` [`TestInitialExchangeEncryptionBoundary`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L33). **positive:** `unit/verify` [`TestRFC7296InitialExchangesCarryWhatSection12Names`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_initial_exchanges_test.go#L81). **negative:** `unit/verify` [`TestInitialExchangeEncryptionBoundary`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L37). **negative:** `unit/verify` [`TestRFC7296TamperedIKESAInitFailsIKEAuth`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_initial_exchanges_test.go#L190) |
| `RFC7296-2.6-1` | The initial two eight-octet fields in the header, called the "IKE SPIs", are used as a connection identifier at the beginning of IKE packets. (§2.6) | MUST | 2.6 | **positive:** `unit/verify` [`TestHeaderRoundtrip`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_header_test.go#L9). **positive:** `unit/verify` [`TestRFC7296IKESPIPairIdentifiesTheIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_spi_pair_identifier_test.go#L51). **positive:** `unit/verify` [`TestRFC7296MismatchedResponderSPIReachesNoSAThroughTheReceiveLoops`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_spi_pair_dispatch_test.go#L48). **negative:** `unit/verify` [`TestDecodeTruncatedHeader`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_header_test.go#L75). **negative:** `unit/verify` [`TestRFC7296MismatchedResponderSPIReachesNoSAThroughTheReceiveLoops`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_spi_pair_dispatch_test.go#L43). **negative:** `unit/verify` [`TestRFC7296UnknownIKESPIPairMapsToNoSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_spi_pair_identifier_test.go#L81) |
| `RFC7296-2.7-1` | The responder MUST accept a single proposal or reject them all and return an error. The error is given in a notification of type NO_PROPOSAL_CHOSEN. Each IPsec protocol proposal contains one or more transforms. Each transform contains a Transform Type. The accepted cryptographic suite MUST contain exactly one transform of each type included in the proposal. (§2.7) | MUST | 2.7 | **positive:** `unit/verify` [`TestEsnResponderAnswersOnlyAValueTheOfferCarried`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_esn_test.go#L96). **positive:** `unit/verify` [`TestProposalNegotiationFirstMatch`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_negotiation_test.go#L8). **positive:** `unit/verify` [`TestRFC7296AnswerCarriesEachTypeOfferedAsNone`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_none_answer_test.go#L134). **negative:** `unit/verify` [`TestEsnResponderAnswersOnlyAValueTheOfferCarried`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_esn_test.go#L88). **negative:** `unit/verify` [`TestProposalNegotiationNoMatch`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_negotiation_test.go#L63). **negative:** `unit/verify` [`TestRFC7296AnswerCarriesEachTypeOfferedAsNone`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_none_answer_test.go#L137). **positive:** `interop/nightly` [`checkESNBothOffered`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/ipsec/checkers.go#L1633). **negative:** `interop/nightly` [`checkESNExtendedOnlyRefused`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/ipsec/checkers.go#L1602) |
| `RFC7296-3.3-1` | If an initiator wants to propose both combined- mode ciphers and normal ciphers, it must include two proposals: one will have all the combined-mode ciphers, and the other will have all the normal ciphers with the integrity algorithms. (§3.3) | MUST | 3.3 | **positive:** `unit/verify` [`TestAeadAloneInItsOwnProposalIsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_aead_mix_test.go#L68). **positive:** `unit/verify` [`TestESPProposalsNeverMixAEADClass`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L207). **negative:** `unit/verify` [`TestAeadMixInOneProposalIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_aead_mix_test.go#L35) |
| `RFC7296-3.3-2` | Combined-mode ciphers include both integrity and encryption in a single encryption algorithm, and MUST either offer no integrity algorithm or a single integrity algorithm of "NONE" (§3.3) | MUST | 3.3 | **positive:** `unit/verify` [`TestESPWireProposalAEADIntegNone`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L183). **negative:** `unit/verify` [`TestESPWireProposalAEADIntegNone`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L186) |
| `RFC7296-3.3.2-1` | An SA payload proposing the establishment of an SA has the following mandatory and optional Transform Types. A compliant implementation MUST understand all mandatory and optional types for each protocol it supports (though it need not accept proposals with unacceptable suites). A proposal MAY omit the optional types if the only value for them it will accept is NONE. Protocol Mandatory Types Optional Types --------------------------------------------------- IKE ENCR, PRF, INTEG*, D-H (§3.3.3) | MUST | 3.3.3 | **positive:** `unit/verify` [`TestIKEWireProposalHasAllTransforms`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L230). **positive:** `unit/verify` [`TestRFC7296PeerIKEProposalWithTheMandatoryTypesIsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_proposal_mandatory_test.go#L46). **positive:** `unit/verify` [`TestResponderRequiresKEForDH`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L261). **positive:** `unit/verify` [`TestTftUnknownTransformTypeMakesProposalUnacceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transformtype_test.go#L42). **negative:** `unit/verify` [`TestIKEWireProposalHasAllTransforms`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L233). **negative:** `unit/verify` [`TestRFC7296PeerIKEProposalMissingAMandatoryTypeIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_proposal_mandatory_test.go#L82). **negative:** `unit/verify` [`TestResponderRefusesIKESAProposalWithESN`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go#L53). **negative:** `unit/verify` [`TestResponderRequiresKEForDH`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L264). **negative:** `unit/verify` [`TestTftUnknownTransformTypeMakesProposalUnacceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transformtype_test.go#L43) |
| `RFC7296-1.3.3-1` | The KEi payload MUST be included. (§1.3.2) | MUST | 1.3.2 - Rekeying the IKE SA | **positive:** `unit/verify` [`TestRespondIKERekey`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_responder_test.go#L285). **negative:** `unit/verify` [`TestRespondIKERekeyRejectsMissingKE`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L158) |
| `RFC7296-1.3.3-2` | The REKEY_SA notification MUST be included in a CREATE_CHILD_SA exchange if the purpose of the exchange is to replace an existing ESP or AH SA (§1.3.3) | MUST | 1.3.3 - Rekeying a Child SA | **positive:** `unit/verify` [`TestRksaChildRekeyCarriesTheRekeySANotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekeysa_test.go#L40). **negative:** `unit/verify` [`TestRksaChildRekeyCarriesTheRekeySANotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekeysa_test.go#L46) |
| `RFC7296-1.3.3-3` | The initiator sends SA offer(s) in the SA payload, a nonce in the Ni payload, optionally a Diffie-Hellman value in the KEi payload, and the proposed Traffic Selectors for the proposed Child SA in the TSi and TSr payloads. (§1.3.3) | MUST | 1.3.3 - Rekeying a Child SA | **positive:** `unit/verify` [`TestRFC7296ChildRekeyRequestCarriesTheOfferNonceAndSelectors`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_payloads_test.go#L57). **positive:** `unit/verify` [`TestRekeyWithoutTrafficSelectorsIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_collision_test.go#L344). **negative:** `unit/verify` [`TestRFC7296ChildRekeyRequestMissingAPayloadIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_payloads_test.go#L96). **negative:** `unit/verify` [`TestRekeyWithoutTrafficSelectorsIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_collision_test.go#L338) |
| `RFC7296-1.3.3-4` | The Traffic Selectors for traffic to be sent on that SA are specified in the TS payloads in the response, which may be a subset of what the initiator of the Child SA proposed. (§1.3.3) | MUST | 1.3.3 - Rekeying a Child SA | **positive:** `unit/verify` [`TestChildRekeyAnswerWithoutTrafficSelectorsIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_initiator_answer_test.go#L287). **positive:** `unit/verify` [`TestRFC7296ChildRekeyResponseCarriesTheSelectorsAndMayNarrow`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_payloads_test.go#L157). **negative:** `unit/verify` [`TestChildRekeyAnswerWithoutTrafficSelectorsIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_initiator_answer_test.go#L282) |
| `RFC7296-2.9-1` | When the responder chooses a subset of the traffic proposed by the initiator, it narrows the Traffic Selectors to some subset of the initiator's proposal (provided the set does not become the null set). (§2.9) | MUST | 2.9 | **positive:** `unit/verify` [`TestChildRekeyInitiatorInstallsTheAnsweredSelectors`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_initiator_answer_test.go#L120). **positive:** `unit/verify` [`TestRFC7296RekeyFloorIsAnsweredOnlyInsideTheProposal`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_floor_scope_test.go#L24). **positive:** `unit/verify` [`TestRFC7296ResponderAnswersOnlyCombinationsItChose`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_ts_combinations_test.go#L123). **positive:** `unit/verify` [`TestRFC7296VirtualIPAnsweredOnlyInsideTheProposal`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_virtual_ip_subset_test.go#L55). **positive:** `unit/verify` [`TestResponderNarrowsBothSelectorsToPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L620). **positive:** `unit/verify` [`TestTSUnacceptableIsSentWhenNothingIsAcceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L61). **negative:** `unit/verify` [`TestChildRekeyInitiatorInstallsTheAnsweredSelectors`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_initiator_answer_test.go#L127). **negative:** `unit/verify` [`TestRFC7296RekeyFloorIsAnsweredOnlyInsideTheProposal`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_floor_scope_test.go#L25). **negative:** `unit/verify` [`TestRFC7296ResponderAnswersOnlyCombinationsItChose`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_ts_combinations_test.go#L138). **negative:** `unit/verify` [`TestRFC7296VirtualIPAnsweredOnlyInsideTheProposal`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_virtual_ip_subset_test.go#L56). **negative:** `unit/verify` [`TestResponderNarrowsBothSelectorsToPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L649). **negative:** `unit/verify` [`TestTSUnacceptableIsSentWhenNothingIsAcceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L77) |
| `RFC7296-2.9-2` | If the responder's policy allows it to accept the first selector of TSi and TSr, then the responder MUST narrow the Traffic Selectors to a subset that includes the initiator's first choices (§2.9) | MUST | 2.9 | **positive:** `unit/verify` [`TestAuthResponsePayloadsCarryTheNarrowedSelectors`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L468). **positive:** `unit/verify` [`TestNarrowingIncludesFirstChoice`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L99). **positive:** `unit/verify` [`TestPeerInitiatedRekeyIsNarrowedInTheExchangeOrientation`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_orientation_test.go#L133). **positive:** `unit/verify` [`TestRFC7296TransportResponderNarrowsToFirstPair`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_one_pair_test.go#L43). **negative:** `unit/verify` [`TestNarrowingIncludesFirstChoice`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L144) |
| `RFC7296-2.9.2-1` | Thus, the new SA MUST NOT have narrower selectors than the original (§2.9.2) | MUST NOT | 2.9.2 | **positive:** `unit/verify` [`TestChildRekeyAnswerBelowTheScopeInUseIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_initiator_answer_test.go#L198). **positive:** `unit/verify` [`TestRekeyAnswerMatchesTheInstalledSelectors`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_orientation_test.go#L322). **positive:** `unit/verify` [`TestRekeyFloorIsNotNarrowed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L223). **negative:** `unit/verify` [`TestChildRekeyAnswerBelowTheScopeInUseIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_initiator_answer_test.go#L209). **negative:** `unit/verify` [`TestRekeyFloorIsNotNarrowed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L238) |
| `RFC7296-2.9.2-2` | The responder MUST NOT narrow down the Traffic Selectors narrower than the scope currently in use (§2.9.2) | MUST NOT | 2.9.2 | **positive:** `unit/verify` [`TestChildRekeyAnswerBelowTheScopeInUseIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_initiator_answer_test.go#L203). **positive:** `unit/verify` [`TestRekeyFloorIsNotNarrowed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L252). **positive:** `unit/verify` [`TestRekeyProposalBelowTheFloorIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_orientation_test.go#L378). **negative:** `unit/verify` [`TestChildRekeyAnswerBelowTheScopeInUseIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_initiator_answer_test.go#L213). **negative:** `unit/verify` [`TestRekeyFloorIsNotNarrowed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L266). **negative:** `unit/verify` [`TestRekeyProposalBelowTheFloorIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_orientation_test.go#L384) |
| `RFC7296-1.3.1-1` | If the request is accepted, the response MUST also include a notification of type USE_TRANSPORT_MODE (§1.3.1) | MUST | 1.3.1 - Creating a new Child SA | **positive:** `unit/verify` [`TestUseTransportModeNotifyIsEchoedOnlyWhenAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L261). **negative:** `unit/verify` [`TestUseTransportModeNotifyIsEchoedOnlyWhenAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L273) |
| `RFC7296-1.3.1-2` | If the responder declines the request, the Child SA will be established in tunnel mode. If this is unacceptable to the initiator, the initiator MUST delete the SA (§1.3.1) | MUST | 1.3.1 - Creating a new Child SA | **positive:** `unit/verify` [`TestChildlessInitiatorDeletesDeclinedTransportChildSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_create_child_transport_test.go#L85). **positive:** `unit/verify` [`TestTransportRequiredDeletesTheSAOnDecline`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L303). **negative:** `unit/verify` [`TestTransportRequiredDeletesTheSAOnDecline`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L319) |
| `RFC7296-2.23.1-1` | For transport mode, it MUST use exactly one IP address in the TSi and TSr payloads (§2.23.1) | MUST | 2.23.1 | **positive:** `unit/verify` [`TestResponderAnswersTheIKESAAddressesBehindANAT`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_nat_test.go#L107). **positive:** `unit/verify` [`TestTransportChildRekeyAfterIKERekeyHoldsOneAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_nat_rekey_test.go#L302). **positive:** `unit/verify` [`TestTransportModeUsesExactlyOneAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L121). **negative:** `unit/verify` [`TestResponderAnswersTheIKESAAddressesBehindANAT`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_nat_test.go#L117). **negative:** `unit/verify` [`TestTransportModeUsesExactlyOneAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L134) |
| `RFC7296-2.23.1-2` | The TSi entries MUST have exactly one IP address, and that MUST match the source address of the IKE SA (§2.23.1) | MUST | 2.23.1 | **positive:** `unit/verify` [`TestTransportModeDNSRemoteProposesResolvedPair`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_mode_test.go#L17). **positive:** `unit/verify` [`TestTransportModeUsesExactlyOneAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L145). **positive:** `unit/verify` [`TestTransportSelectorsMatchTheIKESAAddressesBehindANAT`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_nat_test.go#L39). **negative:** `unit/verify` [`TestTransportModeUsesExactlyOneAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L175). **negative:** `unit/verify` [`TestTransportSelectorsMatchTheIKESAAddressesBehindANAT`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_nat_test.go#L62) |
| `RFC7296-2.23.1-3` | The TSr entries MUST have exactly one IP address, and that MUST match the destination address of the IKE SA (§2.23.1) | MUST | 2.23.1 | **positive:** `unit/verify` [`TestTransportModeDNSRemoteProposesResolvedPair`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_mode_test.go#L19). **positive:** `unit/verify` [`TestTransportModeUsesExactlyOneAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L155). **positive:** `unit/verify` [`TestTransportSelectorsMatchTheIKESAAddressesBehindANAT`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_nat_test.go#L51). **negative:** `unit/verify` [`TestTransportModeUsesExactlyOneAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L181). **negative:** `unit/verify` [`TestTransportSelectorsMatchTheIKESAAddressesBehindANAT`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_nat_test.go#L71) |
| `RFC7296-3.13.1-1` | For protocols for which port is undefined (including protocol 0), or if all ports are allowed, this field MUST be zero. (§3.13.1) | MUST | 3.13.1 | **positive:** `unit/verify` [`TestPortEncodingFollowsSection3131`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L346). **positive:** `unit/verify` [`TestTSWireAnyPortsForEveryProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_protocol_selector_test.go#L169). **negative:** `unit/verify` [`TestPortEncodingFollowsSection3131`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L355). **negative:** `unit/verify` [`TestTSWireRefusesUndefinedPortValues`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_protocol_selector_test.go#L194) |
| `RFC7296-3.13.1-2` | For protocols for which port is undefined (including protocol 0), or if all ports are allowed, this field MUST be 65535. (§3.13.1) | MUST | 3.13.1 | **positive:** `unit/verify` [`TestPortEncodingFollowsSection3131`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L363). **positive:** `unit/verify` [`TestTSWireAnyPortsForEveryProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_protocol_selector_test.go#L170). **negative:** `unit/verify` [`TestPortEncodingFollowsSection3131`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L369). **negative:** `unit/verify` [`TestTSWireRefusesUndefinedPortValues`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_protocol_selector_test.go#L195) |
| `RFC7296-3.13.1-3` | Systems working with [IPSECARCH] that wish to indicate "OPAQUE" ports, but not "ANY" ports, MUST set the start port to 65535 and the end port to 0. (§3.13.1) | MUST | 3.13.1 | **positive:** `unit/verify` [`TestPortEncodingFollowsSection3131`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L377). **negative:** `unit/verify` [`TestPortEncodingFollowsSection3131`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L403) |
| `RFC7296-2.23-1` | The IKE initiator MUST check the NAT_DETECTION_SOURCE_IP or NAT_DETECTION_DESTINATION_IP payloads if present (§2.23) | MUST | 2.23 | **positive:** `unit/verify` [`TestDNSRemoteNATMismatchFloats`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_nat_dns_test.go#L210). **positive:** `unit/verify` [`TestNATDetectionPresent`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/nat_test.go#L43). **positive:** `unit/verify` [`TestRFC7296InitiatorChecksEachNATDetectionPayload`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_nat_port4500_test.go#L36). **negative:** `unit/verify` [`TestNATDetectionAbsent`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/nat_test.go#L63). **negative:** `unit/verify` [`TestRFC7296InitiatorCheckFindsNoNATOnMatchingPayloads`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_nat_port4500_test.go#L73) |
| `RFC7296-2.23-2` | However, if a NAT is detected, both devices MUST use UDP encapsulation for ESP. (§2.23) | MUST | 2.23 | **positive:** `unit/verify` [`TestChildSANATTEncapPorts`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/child_test.go#L292). **negative:** `unit/verify` [`TestChildSANoNATNoEncap`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L311) |
| `RFC7296-2.23-3` | To tunnel IKE packets over UDP port 4500, the IKE header has four octets of zeros prepended and the result immediately follows the UDP header. (§2.23) | MUST | 2.23 | **positive:** `unit/verify` [`TestNonESPMarker`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/nat_test.go#L80). **positive:** `unit/verify` [`TestRFC7296IKEOnPort4500CarriesTheZeroMarker`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_nat_port4500_test.go#L121). **negative:** `unit/verify` [`TestNonESPMarkerESPPacket`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/nat_test.go#L109). **negative:** `unit/verify` [`TestRFC7296IKEOnPort500CarriesNoMarker`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_nat_port4500_test.go#L147) |
| `RFC7296-2.8-1` | If redundant SAs are created through such a collision, the SA created with the lowest of the four nonces used in the two exchanges SHOULD be closed by the endpoint that created it (§2.8, §2.8.1) | SHOULD | 2.8 | **positive:** `unit/verify` [`TestRekeyCollision`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_collision_test.go#L23). **positive:** `unit/verify` [`TestRekeyCollisionIKEBranchLowestNonceAbandons`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_collision_test.go#L101). **positive:** `unit/verify` [`TestRekeyCollisionLowestNonceAbandons`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_collision_test.go#L46). **negative:** `unit/verify` [`TestRekeyCollision`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_collision_test.go#L27). **negative:** `unit/verify` [`TestRekeyCollisionIKEBranchLowestNonceAbandons`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_collision_test.go#L104). **negative:** `unit/verify` [`TestRekeyCollisionLowestNonceAbandons`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_collision_test.go#L50) |
| `RFC7296-2.4-1` | To check whether the other side is alive, IKE specifies an empty INFORMATIONAL request that (like all IKE requests) requires an acknowledgement (§2.4) | MUST | 2.4 | **positive:** `unit/verify` [`TestDPDEmptyInformationalGetsEmptyResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L105). **negative:** `unit/verify` [`TestDPDEmptyInformationalGetsEmptyResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L108) |
| `RFC7296-1.4-1` | Normally, the response in the INFORMATIONAL exchange will contain Delete payloads for the paired SAs going in the other direction. (§1.4.1) | SHOULD | 1.4.1 - Deleting an SA | **positive:** `unit/verify` [`TestDelResponseCarriesThePairedDelete`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_test.go#L111). **negative:** `unit/verify` [`TestDelIKEDeleteDrawsAnEmptyResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_test.go#L132) |
| `RFC7296-2.8-2` | A difference between IKEv1 and IKEv2 is that in IKEv1 SA lifetimes were negotiated. In IKEv2, each end of the SA is responsible for enforcing its own lifetime policy on the SA and rekeying the SA when necessary. (§2.8) | MUST NOT | 2.8 | **positive:** `unit/verify` [`TestSALifetimeTime`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_collision_test.go#L151). **negative:** `unit/verify` [`TestLifetimesNotNegotiatedOnWire`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L335) |
| `RFC7296-1-1` | In all cases, all IKE_SA_INIT exchanges MUST complete before any other exchange type, then all IKE_AUTH exchanges MUST complete, and following that, any number of CREATE_CHILD_SA and INFORMATIONAL exchanges may occur in any order (§1) | MUST | 1 | **positive:** `unit/verify` [`TestAutExchangesRunInRFCOrder`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L168). **negative:** `unit/verify` [`TestAutExchangesRunInRFCOrder`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L170) |
| `RFC7296-1.2-2` | If any CERT payloads are included, the first certificate provided MUST contain the public key used to verify the AUTH field (§1.2, §3.6) | MUST | 1.2 - The initial exchanges | **positive:** `unit/verify` [`TestAutFirstCertificateCarriesTheAuthKey`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L250). **positive:** `unit/verify` [`TestRccTwoLevelChainAuthenticates`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_remote_cert_chain_test.go#L210). **negative:** `unit/verify` [`TestAutFirstCertificateCarriesTheAuthKey`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L252). **negative:** `unit/verify` [`TestRccTwoLevelChainAuthenticates`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_remote_cert_chain_test.go#L213) |
| `RFC7296-1.2-3` | Both parties in the IKE_AUTH exchange MUST verify that all signatures and Message Authentication Codes (MACs) are computed correctly (§1.2) | MUST | 1.2 - The initial exchanges | **positive:** `unit/verify` [`TestAutIKEAuthVerifiesEveryMAC`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L301). **positive:** `unit/verify` [`TestAutIKEAuthVerifiesSignatures`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L366). **negative:** `unit/verify` [`TestAutIKEAuthVerifiesEveryMAC`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L303). **negative:** `unit/verify` [`TestAutIKEAuthVerifiesSignatures`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L368) |
| `RFC7296-1.2-4` | If either side uses a shared secret for authentication, the names in the ID payload MUST correspond to the key used to generate the AUTH payload (§1.2) | MUST | 1.2 - The initial exchanges | **positive:** `unit/verify` [`TestAutSharedSecretAuthBindsTheIDName`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L428). **negative:** `unit/verify` [`TestAutSharedSecretAuthBindsTheIDName`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L430) |
| `RFC7296-1.2-5` | If the initiator guesses wrong, the responder will respond with a Notify payload of type INVALID_KE_PAYLOAD indicating the selected group. In this case, the initiator MUST retry the IKE_SA_INIT with the corrected Diffie-Hellman group (§1.2) | MUST | 1.2 - The initial exchanges | **positive:** `unit/verify` [`TestKegInitiatorRetriesOnInvalidKEPayload`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_kegroup_test.go#L103). **negative:** `unit/verify` [`TestBurstOfEqualInvalidKEDrawsOneRetry`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_sa_init_burst_test.go#L141). **negative:** `unit/verify` [`TestKegInitiatorRefusesUnofferedGroup`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_kegroup_test.go#L142) |
| `RFC7296-1.2-6` | The initiator MUST again propose its full set of acceptable cryptographic suites because the rejection message was unauthenticated and otherwise an active attacker could trick the endpoints into negotiating a weaker suite than a stronger one that they both prefer (§1.2) | MUST | 1.2 - The initial exchanges | **positive:** `unit/verify` [`TestKegRetryReproposesEveryConfiguredSuite`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_kegroup_test.go#L190). **negative:** `unit/verify` [`TestKegRetryOfferIsNotNarrowedByTheNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_kegroup_test.go#L225) |
| `RFC7296-2.4-11` | An endpoint MUST conclude that the other endpoint has failed only when repeated attempts to contact it have gone unanswered for a timeout period or when a cryptographically protected INITIAL_CONTACT notification is received on a different IKE SA to the same authenticated identity (§2.4) | MUST | 2.4 | **positive:** `unit/verify` [`TestDPDVerdictEndsAProbeThatCannotBeRepeated`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dpd_liveness_test.go#L277). **positive:** `unit/verify` [`TestDPDVerdictNeedsARepeatedAttempt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dpd_liveness_test.go#L233). **positive:** `unit/verify` [`TestSesPeerFailedOnlyAfterRepeatedSilence`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L306). **negative:** `unit/verify` [`TestDPDNoTransportTakesNoWindow`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dpd_liveness_test.go#L104). **negative:** `unit/verify` [`TestDPDVerdictNeedsARepeatedAttempt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dpd_liveness_test.go#L231). **negative:** `unit/verify` [`TestSesPeerFailedOnlyAfterRepeatedSilence`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L311) |
| `RFC7296-2.4-12` | Implementations MUST limit the rate at which they take actions based on unprotected messages (§2.4) | MUST | 2.4 | **positive:** `unit/verify` [`TestErrResponderWindowDoesNotReflectToObservedSource`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L577). **positive:** `unit/verify` [`TestErrUnprotectedMessageDrawsNoCachedResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L229). **positive:** `unit/verify` [`TestSesLimitsWorkOnUnprotectedMessages`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L543). **negative:** `unit/verify` [`TestErrResponderWindowDoesNotReflectToObservedSource`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L584). **negative:** `unit/verify` [`TestErrUnprotectedMessageDrawsNoCachedResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L234). **negative:** `unit/verify` [`TestSesLimitsWorkOnUnprotectedMessages`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L547) |
| `RFC7296-2.4-13` | To be a good network citizen, retransmission times MUST increase exponentially to avoid flooding the network and making an existing congestion situation worse (§2.4) | MUST | 2.4 | **positive:** `unit/verify` [`TestSesRetransmitWaitIncreasesExponentially`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L260). **negative:** `unit/verify` [`TestSesRetransmitWaitIncreasesExponentially`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L262) |
| `RFC7296-2.7-2` | Each proposal contains one protocol. If a proposal is accepted, the SA response MUST contain the same protocol (§2.7) | MUST | 2.7 | **positive:** `unit/verify` [`TestSesAcceptedProposalKeepsItsProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L396). **negative:** `unit/verify` [`TestSesAcceptedProposalKeepsItsProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L399) |
| `RFC7296-2.10-4` | Nonces used in IKEv2 MUST be randomly chosen (§2.10) | MUST | 2.10 | **positive:** `unit/verify` [`TestSesNoncesAreRandomlyChosenAndNeverReused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L93). **negative:** `unit/verify` [`TestSesNoncesAreRandomlyChosenAndNeverReused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L95) |
| `RFC7296-2.11-1` | An implementation MUST accept incoming requests even if the source port is not 500 or 4500 (§2.11, §2.23) | MUST | 2.11 | **positive:** `unit/verify` [`TestPrtAcceptsDatagramFromAnySourcePort`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/rfc7296_port_test.go#L43). **positive:** `unit/verify` [`TestSesAcceptsRequestFromAnySourcePort`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L483). **negative:** `unit/verify` [`TestPrtAcceptsDatagramFromAnySourcePort`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/rfc7296_port_test.go#L46). **negative:** `unit/verify` [`TestSesAcceptsRequestFromAnySourcePort`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L486) |
| `RFC7296-2.11-2` | MUST respond to the address and port from which the request was received (§2.11) | MUST | 2.11 | **positive:** `unit/verify` [`TestNtfOutOfSAAnswersWithInvalidIKESPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L86). **positive:** `unit/verify` [`TestRFC7296EstablishedResponseFollowsTheRequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_established_reply_test.go#L240). **positive:** `unit/verify` [`TestRFC7296HandshakeResponsesReachTheRequestSource`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_handshake_reply_test.go#L165). **positive:** `unit/verify` [`TestRFC7296ReplyLandsOnTheRequestSourcePort`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_reply_port_test.go#L59). **positive:** `unit/verify` [`TestRFC7296UnadoptedSourceStillGetsTheResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_established_reply_test.go#L317). **negative:** `unit/verify` [`TestRFC7296AuthResponseDoesNotReachTheConfiguredAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_reply_address_linux_test.go#L102). **negative:** `unit/verify` [`TestRFC7296EstablishedResponseIsNotSentToTheStoredEndpoint`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_established_reply_test.go#L285). **negative:** `unit/verify` [`TestRFC7296ReplyDoesNotGoToTheConfiguredEndpoint`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_reply_port_test.go#L85). **negative:** `unit/verify` [`TestRFC7296ReplyGoesToTheRequestAddressNotTheConfiguredOne`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_reply_address_linux_test.go#L32) |
| `RFC7296-2.11-3` | It MUST specify the address and port at which the request was received as the source address and port in the response (§2.11) | MUST | 2.11 | **positive:** `unit/verify` [`TestMobikeNoNATsReplyUsesReceivedDestination`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/mobike_test.go#L472). **positive:** `unit/verify` [`TestNattReplyLeavesFromTheArrivalSocket`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_test.go#L265). **positive:** `unit/verify` [`TestRFC7296EstablishedResponseLeavesFromTheArrivalSocket`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_established_reply_test.go#L370). **positive:** `unit/verify` [`TestRFC7296HandshakeResponsesLeaveFromTheRequestDestination`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_reply_address_linux_test.go#L221). **positive:** `unit/verify` [`TestRFC7296OutOfSAResponseLeavesFromTheRequestDestination`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_reply_address_linux_test.go#L338). **negative:** `unit/verify` [`TestNattReplyRefusesWithoutADestination`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_test.go#L370) |
| `RFC7296-2.16-11` | these protocols are typically used to authenticate the initiator to the responder and MUST be used in conjunction with a public-key-signature-based authentication of the responder to the initiator. (§2.16) | MUST | 2.16 | **positive:** `unit/verify` [`TestEapAuthConfigAcceptsPreSharedKeyPeer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_auth_test.go#L318). **positive:** `unit/verify` [`TestEapAuthNonEAPPreSharedKeyStillAuthenticates`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_auth_test.go#L234). **positive:** `unit/verify` [`TestEapAuthResponderSignsWithPublicKey`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_auth_test.go#L78). **negative:** `unit/verify` [`TestEapAuthConfigRejectsEAPWithoutCertificate`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_auth_test.go#L202). **negative:** `unit/verify` [`TestEapAuthInitiatorRefusesPreSharedKeyResponder`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_auth_test.go#L261). **negative:** `unit/verify` [`TestEapAuthResponderRefusesWithoutCertificate`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_auth_test.go#L149) |
| `RFC7296-2.16-6` | Extensible authentication is implemented in IKE as additional IKE_AUTH exchanges that MUST be completed in order to initialize the IKE SA (§2.16) | MUST | 2.16 | **positive:** `unit/verify` [`TestAutEAPRunsAsExtraIKEAuthExchanges`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L562). **negative:** `unit/verify` [`TestAutEAPRunsAsExtraIKEAuthExchanges`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L564) |
| `RFC7296-2.16-7` | This shared key generated during an IKE exchange MUST NOT be used for any other purpose (§2.16) | MUST NOT | 2.16 | **positive:** `unit/verify` [`TestAutEAPSharedKeyServesAuthAlone`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L619). **negative:** `unit/verify` [`TestAutEAPSharedKeyServesAuthAlone`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L621) |
| `RFC7296-2.23-7` | Both the IKE initiator and responder MUST include in their IKE_SA_INIT packets Notify payloads of type NAT_DETECTION_SOURCE_IP and NAT_DETECTION_DESTINATION_IP (§2.23) | MUST | 2.23 | **positive:** `unit/verify` [`TestDNSRemoteSendsNATDetection`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_nat_dns_test.go#L69). **positive:** `unit/verify` [`TestSesBothEndsSendNATDetectionNotifies`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L631). **negative:** `unit/verify` [`TestSesBothEndsSendNATDetectionNotifies`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L633) |
| `RFC7296-2.23-8` | An IPsec endpoint that discovers a NAT between it and its correspondent (as described below) MUST send all subsequent traffic from port 4500 (§2.23) | MUST | 2.23 | **positive:** `unit/verify` [`TestDNSRemoteNATMismatchFloats`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_nat_dns_test.go#L213). **positive:** `unit/verify` [`TestNattFloatsEverySenderToPort4500`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_test.go#L395). **positive:** `unit/verify` [`TestNattRekeyedChildKeepsUDPEncap`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_test.go#L596). **negative:** `unit/verify` [`TestNattFloatedSAWithoutNATTSocketSendsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_test.go#L499). **negative:** `unit/verify` [`TestNattNoFloatWithoutNAT`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_test.go#L465) |
| `RFC7296-2.23-9` | UDP encapsulation MUST NOT be done on port 500 (§2.23) | MUST NOT | 2.23 | **positive:** `unit/verify` [`TestEncapNeverRequestedOnPort500`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_test.go#L521). **negative:** `unit/verify` [`TestEncapPortsAreExpressible`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_test.go#L628) |
| `RFC7296-2.23-10` | If Network Address Translation Traversal (NAT-T) is supported (that is, if NAT_DETECTION_*_IP payloads were exchanged during IKE_SA_INIT), all devices MUST be able to receive and process both UDP-encapsulated ESP and non-UDP-encapsulated ESP packets at any time. (§2.23) | MUST | 2.23 | **positive:** `unit/verify` [`TestBfmBothESPFormsAreReachable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_bothforms_test.go#L160). **negative:** `unit/verify` [`TestBfmBothESPFormsReceivedOnOneChildSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_bothforms_test.go#L216) |
| `RFC7296-2.23-11` | Implementations MUST process received UDP-encapsulated ESP packets even when no NAT was detected (§2.23) | MUST | 2.23 | **positive:** `unit/verify` [`TestBfmEncapsulatedESPAcceptedWithoutNAT`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_bothforms_test.go#L66). **positive:** `unit/verify` [`TestBfmEncapsulatedESPSentWhenNATDetected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_bothforms_test.go#L117). **negative:** `unit/verify` [`TestBfmBareESPKeptForUnfloatedSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_bothforms_test.go#L143) |
| `RFC7296-2.23-12` | To tunnel ESP packets over UDP port 4500, the ESP header immediately follows the UDP header. Since the first four octets of the ESP header contain the SPI, and the SPI cannot validly be zero, it is always possible to distinguish ESP and IKE messages. (§2.23) | MUST | 2.23 | **positive:** `unit/verify` [`TestNonESPMarker`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/nat_test.go#L83). **positive:** `unit/verify` [`TestRFC7296ESPInUDPStateHasESPRightAfterUDP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc7296_esp_in_udp_linux_test.go#L24). **negative:** `unit/verify` [`TestNonESPMarkerESPPacket`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/nat_test.go#L112). **negative:** `unit/verify` [`TestRFC7296ESPInUDPStateRefusesSPIZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc7296_esp_in_udp_linux_test.go#L54) |
| `RFC7296-2.23-13` | When such a validated packet is found, a host that does not support other methods of recovery such as IKEv2 Mobility and Multihoming (MOBIKE) [MOBIKE], and that is not behind a NAT, SHOULD send all packets (including retransmission packets) to the IP address and port in the validated packet, and SHOULD store this as the new address and port combination for the SA (that is, they SHOULD dynamically update the address). (§2.23) | SHOULD | 2.23 | **positive:** `unit/verify` [`TestRFC7296LivenessAnswerMovesTheEndpoint`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dynamic_update_test.go#L248). **positive:** `unit/verify` [`TestRFC7296RefusedRequestMovesTheEndpoint`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dynamic_update_test.go#L219). **positive:** `unit/verify` [`TestRFC7296ValidatedPacketFromANewEndpointMovesTheSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dynamic_update_test.go#L64). **positive:** `unit/verify` [`TestRFC7296ValidatedPacketMovesAHeldSuccessor`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dynamic_update_test.go#L182). **negative:** `unit/verify` [`TestNattUnauthenticatedPacketDoesNotMoveTheEndpoint`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_test.go#L163). **negative:** `unit/verify` [`TestRFC7296ReplayedAnswerDoesNotMoveTheEndpoint`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dynamic_update_test.go#L270). **negative:** `unit/verify` [`TestRFC7296ValidatedPacketDoesNotMoveTheSAOutsideTheRow`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dynamic_update_test.go#L108) |
| `RFC7296-3.9-2` | Nonce values MUST NOT be reused (§3.9) | MUST NOT | 3.9 | **positive:** `unit/verify` [`TestSesNoncesAreRandomlyChosenAndNeverReused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L97). **positive:** `unit/verify` [`TestSesRekeyDrawsFreshNoncesOnBothSides`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L145). **negative:** `unit/verify` [`TestSesNoncesAreRandomlyChosenAndNeverReused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L99). **negative:** `unit/verify` [`TestSesRekeyDrawsFreshNoncesOnBothSides`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L147) |
| `RFC7296-1.3-2` | If the responder selects a proposal using a different Diffie-Hellman group (other than NONE), the responder MUST reject the request and indicate its preferred Diffie-Hellman group in the INVALID_KE_PAYLOAD Notify payload (§1.3, §3.4) | MUST | 1.3 - The CREATE_CHILD_SA exchange | **positive:** `unit/verify` [`TestNegRekeyRejectsMismatchedKEGroup`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_negotiation_test.go#L288). **negative:** `unit/verify` [`TestNegRekeyRejectsMismatchedKEGroup`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_negotiation_test.go#L292) |
| `RFC7296-2.8.2-1` | The new IKE SA containing the lowest nonce SHOULD be deleted by the node that created it, and the other surviving new IKE SA MUST inherit all the Child SAs (§2.8.2) | MUST | 2.8.2 | **positive:** `unit/verify` [`TestNegIKERekeyCollisionResolves`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_negotiation_test.go#L411). **positive:** `unit/verify` [`TestNegSurvivingSAInheritsChildren`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_negotiation_test.go#L488). **negative:** `unit/verify` [`TestNegIKERekeyCollisionResolves`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_negotiation_test.go#L415). **negative:** `unit/verify` [`TestNegSurvivingSAInheritsChildren`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_negotiation_test.go#L491) |
| `RFC7296-2.8.3-1` | Rekeying the IKE SA establishes new keys for the IKE SA and resets the Message ID counters, but it does not authenticate the parties again (no AUTH or EAP payloads are involved). (§2.8.3) | MUST | 2.8.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** gap in proof: internal/component/ike/engine/rekey.go::initiateIKERekey meets it, because the CREATE_CHILD_SA request that rekeys the IKE SA carries only SA, Nonce and KE payloads; no tagged test asserts that an IKE SA rekey carries no AUTH or EAP payload |
| `RFC7296-2.8.3-2` | Reauthentication is done by creating a new IKE SA from scratch (using IKE_SA_INIT/IKE_AUTH exchanges, without any REKEY_SA Notify payloads), creating new Child SAs within the new IKE SA (without REKEY_SA Notify payloads), and finally deleting the old IKE SA (which deletes the old Child SAs as well). (§2.8.3) | MUST | 2.8.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** gap in proof: internal/component/ike/engine/reauth_receive.go::adoptPeerStartedSuccessor meets it on the side that receives a reauthentication, because it adopts the IKE SA the gateway created from scratch only once its Child SA is installed and then retires the old IKE SA; no tagged test asserts the sequence |
| `RFC7296-3.3.6-3` | The initiator of an exchange MUST check that the accepted offer is consistent with one of its proposals, and if not MUST terminate the exchange (§3.3.6) | MUST | 3.3.6 | **positive:** `unit/verify` [`TestEsnInitiatorRefusesAnESNValueItNeverOffered`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_esn_test.go#L151). **positive:** `unit/verify` [`TestInitiatorParseAgreedESN`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_esn_test.go#L236). **positive:** `unit/verify` [`TestKlnInitiatorRefusesLongerAcceptedKey`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_keylength_test.go#L52). **positive:** `unit/verify` [`TestNegInitiatorRejectsUnproposedOffer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_negotiation_test.go#L554). **positive:** `unit/verify` [`TestVerInitiatorRefusesUnsentESPKeyLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_verify_test.go#L76). **positive:** `unit/verify` [`TestVerInitiatorRefusesUnsentIKEKeyLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_verify_test.go#L41). **negative:** `unit/verify` [`TestEsnInitiatorRefusesAnESNValueItNeverOffered`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_esn_test.go#L145). **negative:** `unit/verify` [`TestInitiatorParseAgreedESN`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_esn_test.go#L228). **negative:** `unit/verify` [`TestKlnInitiatorRefusesLongerAcceptedKey`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_keylength_test.go#L46). **negative:** `unit/verify` [`TestNegInitiatorRejectsUnproposedOffer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_negotiation_test.go#L558). **negative:** `unit/verify` [`TestVerInitiatorRefusesUnsentESPKeyLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_verify_test.go#L74). **negative:** `unit/verify` [`TestVerInitiatorRefusesUnsentIKEKeyLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_verify_test.go#L34) |
| `RFC7296-1.4-3` | Control messages that pertain to an IKE SA MUST be sent under that IKE SA. Control messages that pertain to Child SAs MUST be sent under the protection of the IKE SA that generated them (§1.4) | MUST | 1.4 - The INFORMATIONAL exchange | **positive:** `unit/verify` [`TestLcyControlMessagesRideTheirOwnIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L126). **negative:** `unit/verify` [`TestLcyControlMessagesRideTheirOwnIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L130) |
| `RFC7296-1.4-4` | The recipient of an INFORMATIONAL exchange request MUST send some response; otherwise, the sender will assume the message was lost in the network and will retransmit it (§1.4, §4) | MUST | 1.4 - The INFORMATIONAL exchange | **positive:** `unit/verify` [`TestHeldSuccessorAnswersLivenessAndDelete`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_reauth_receive_test.go#L553). **positive:** `unit/verify` [`TestLcyEveryInformationalRequestDrawsAResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L186). **negative:** `unit/verify` [`TestLcyEveryInformationalRequestDrawsAResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L189) |
| `RFC7296-1.4-5` | INFORMATIONAL exchanges MUST ONLY occur after the initial exchanges and are cryptographically protected with the negotiated keys (§1.4) | MUST | 1.4 - The INFORMATIONAL exchange | **positive:** `unit/verify` [`TestDpdProbeIsEncrypted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dpd_test.go#L63). **negative:** `unit/verify` [`TestDpdProbeIsEncrypted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dpd_test.go#L67) |
| `RFC7296-1.4.1-6` | To delete an SA, an INFORMATIONAL exchange with one or more Delete payloads is sent listing the SPIs (as they would be expected in the headers of inbound packets) of the SAs to be deleted. The recipient MUST close the designated SAs (§1.4.1) | MUST | 1.4.1 - Deleting an SA | **positive:** `unit/verify` [`TestDelPeerDeleteClosesTheDesignatedChildSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_test.go#L61). **positive:** `unit/verify` [`TestHeldSuccessorAnswersLivenessAndDelete`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_reauth_receive_test.go#L557). **negative:** `unit/verify` [`TestDelUnknownSPIClosesNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_test.go#L81) |
| `RFC7296-1.4.1-7` | If a node receives a delete request for SAs for which it has already issued a delete request, it MUST delete the outgoing SAs while processing the request and the incoming SAs while processing the response (§1.4.1) | MUST | 1.4.1 - Deleting an SA | **positive:** `unit/verify` [`TestDelCrossingDeleteAnswersWithoutAPairedDelete`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_test.go#L159). **negative:** `unit/verify` [`TestDelWithoutOwnDeleteTheSameRequestIsPaired`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_test.go#L281) |
| `RFC7296-1.5-1` | This message is not part of an INFORMATIONAL exchange, and the receiving node MUST NOT respond to it because doing so could cause a message loop (§1.5) | MUST NOT | 1.5 - Informational messages outside an IKE SA | **positive:** `unit/verify` [`TestWp2OutOfSAEmitterIsAFixedPoint`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_wp2_test.go#L21). **negative:** `unit/verify` [`TestWp2OutOfSAAnswersARequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_wp2_test.go#L44) |
| `RFC7296-2.12-1` | Achieving perfect forward secrecy requires that when a connection is closed, each endpoint MUST forget not only the keys used by the connection but also any information that could be used to recompute those keys (§2.12) | MUST | 2.12 | **positive:** `unit/verify` [`TestRunEstablishedClearsPendingIKESwapOnExit`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_established_test.go#L487). **positive:** `unit/verify` [`TestWp2ForgetKeysErasesEverySecret`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_wp2_test.go#L85). **negative:** `unit/verify` [`TestWp2OpenSAKeepsItsKeys`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_wp2_test.go#L116) |
| `RFC7296-2.24-1` | tunnel encapsulators and decapsulators for all tunnel mode SAs created by IKEv2 MUST support the ECN full-functionality option for tunnels specified in [ECN] (§2.24) | MUST | 2.24 | **positive:** `unit/verify` [`TestEcnKernelStoresTunnelSAWithoutNoECN`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc7296_ecn_kernel_state_linux_test.go#L88). **positive:** `unit/verify` [`TestVPPInstallSACopiesECN`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc7296_vpp_message_test.go#L1308). **negative:** `unit/verify` [`TestRFC7296BareESPOnTemplatedSAKeepsTheOuterCE`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc4301_espform_policy_integration_linux_test.go#L1057). **negative:** `unit/verify` [`TestVPPInstallSAECNIsOnTheSAZeInstalls`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc7296_vpp_message_test.go#L1332) |
| `RFC7296-2.24-2` | MUST implement the tunnel encapsulation and decapsulation processing specified in [IPSECARCH] to prevent discarding of ECN congestion indications. (§2.24) | MUST | 2.24 | **positive:** `unit/verify` [`TestRFC7296BareESPOnTemplatedSAKeepsTheOuterCE`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc4301_espform_policy_integration_linux_test.go#L1055). **positive:** `unit/verify` [`TestVPPInstallSACopiesECN`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc7296_vpp_message_test.go#L1312). **negative:** `unit/verify` [`TestRFC7296BareESPOnTemplatedSAKeepsTheOuterCE`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc4301_espform_policy_integration_linux_test.go#L1058). **negative:** `unit/verify` [`TestVPPInstallSAECNIsOnTheSAZeInstalls`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc7296_vpp_message_test.go#L1336) |
| `RFC7296-2.16-12` | For EAP methods that create a shared key as a side effect of authentication, that shared key MUST be used by both the initiator and responder to generate AUTH payloads in messages 7 and 8 using the syntax for shared secrets specified in Section 2.15 (§2.16) | MUST | 2.16 | **positive:** `unit/verify` [`TestEapAuthProducerIsKeyedByTheNegotiatedMSK`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_auth_producer_test.go#L43). **negative:** `unit/verify` [`TestEapAuthProducerOutputIsRefusedUnderAnotherKey`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_auth_producer_test.go#L82) |
| `RFC7296-2.16-13` | Following such an extended exchange, the EAP AUTH payloads MUST be included in the two messages following the one containing the EAP Success message (§2.16) | MUST | 2.16 | **positive:** `unit/verify` [`TestEapAuthFollowsTheSuccessMessage`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_auth_producer_test.go#L232). **negative:** `unit/verify` [`TestEapAuthFollowsTheSuccessMessage`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_auth_producer_test.go#L235) |
| `RFC7296-2.16-14` | Once the protocol exchange defined by the chosen EAP authentication method has successfully terminated, the responder MUST send an EAP payload containing the Success message (§2.16) | MUST | 2.16 | **positive:** `unit/verify` [`TestEapResultSuccessIsSent`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc7296_eap_result_test.go#L55). **negative:** `unit/verify` [`TestEapResultFailureIsSent`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc7296_eap_result_test.go#L81) |
| `RFC7296-2.16-15` | Similarly, if the authentication method has failed, the responder MUST send an EAP payload containing the Failure message (§2.16) | MUST | 2.16 | **positive:** `unit/verify` [`TestEapResultFailureIsSent`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc7296_eap_result_test.go#L78). **negative:** `unit/verify` [`TestEapResultSuccessIsNotFailure`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc7296_eap_result_test.go#L101) |
| `RFC7296-3.1-13` | * I (Initiator) - This bit MUST be set in messages sent by the original initiator of the IKE SA and MUST be cleared in messages sent by the original responder. (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC7296InitiatorBitAtEveryRemainingCallSite`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_initiator_bit_sites_test.go#L75). **positive:** `unit/verify` [`TestRFC7296InitiatorBitFollowsTheOriginalRole`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_initiator_bit_test.go#L34). **positive:** `unit/verify` [`TestWp2DPDProbeIBitFollowsRole`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_wp2_test.go#L259). **negative:** `unit/verify` [`TestWp2DPDProbeIBitDiffersByRole`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_wp2_test.go#L276) |
| `RFC7296-3.5-5` | A fully-qualified domain name string. An example of an ID_FQDN is "example.com". The string MUST NOT contain any terminators (e.g., NULL, CR, etc.). (§3.5) | MUST NOT | 3.5 | **positive:** `unit/verify` [`TestWp2IDTerminatorRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_wp2_test.go#L299). **negative:** `unit/verify` [`TestWp2IDWithoutTerminatorAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_wp2_test.go#L342) |
| `RFC7296-3.5-6` | A fully-qualified RFC 822 email address string. An example of a ID_RFC822_ADDR is "jsmith@example.com". The string MUST NOT contain any terminators. (§3.5) | MUST NOT | 3.5 | **positive:** `unit/verify` [`TestWp2IDTerminatorRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_wp2_test.go#L303). **negative:** `unit/verify` [`TestWp2IDWithoutTerminatorAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_wp2_test.go#L346) |
| `RFC7296-1.4.1-1` | When an SA is closed, both members of the pair MUST be closed (that is, deleted). Each endpoint MUST close its incoming SAs and allow the other endpoint to close the other SA in each pair (§1.4.1) | MUST | 1.4.1 - Deleting an SA | **positive:** `unit/verify` [`TestLcyClosingAChildSAClosesBothHalvesAndDeletesOurInbound`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L242). **positive:** `unit/verify` [`TestRFC7296RefusedRekeyAnswerDeletesTheNewPair`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_refused_delete_test.go#L23). **negative:** `unit/verify` [`TestLcyClosingAChildSAClosesBothHalvesAndDeletesOurInbound`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L246). **negative:** `unit/verify` [`TestRFC7296RefusedRekeyAnswerDeletesTheNewPair`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_refused_delete_test.go#L24) |
| `RFC7296-1.4.1-4` | In that case, the responses MUST NOT include Delete payloads for the deleted SAs, since that would result in duplicate deletion and could in theory delete the wrong SA. (§1.4.1) | MUST NOT | 1.4.1 - Deleting an SA | **positive:** `unit/verify` [`TestDelCrossingDeleteAnswersWithoutAPairedDelete`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_test.go#L166). **negative:** `unit/verify` [`TestDelWithoutOwnDeleteTheSameRequestIsPaired`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_test.go#L284) |
| `RFC7296-1.4.1-5` | A node MAY refuse to accept incoming data on half-closed connections but MUST NOT unilaterally close them and reuse the SPIs (§1.4.1) | MUST NOT | 1.4.1 - Deleting an SA | **positive:** `unit/verify` [`TestLcyRetiredSPIsAreNeverReused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L357). **negative:** `unit/verify` [`TestLcyRetiredSPIsAreNeverReused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L361) |
| `RFC7296-2.4-9` | If a system creates Child SAs that can fail independently from one another without the associated IKE SA being able to send a delete message, then the system MUST negotiate such Child SAs using separate IKE SAs (§2.4) | MUST | 2.4 | **positive:** `unit/verify` [`TestLcyOneChildSALivesUnderOneIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L430). **negative:** `unit/verify` [`TestLcyOneChildSALivesUnderOneIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L435) |
| `RFC7296-2.4-10` | If an IKE endpoint chooses to delete Child SAs, it MUST send Delete payloads to the other end notifying it of the deletion (§2.4) | MUST | 2.4 | **positive:** `unit/verify` [`TestLcyRetiringAChildSASendsADeletePayload`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L466). **negative:** `unit/verify` [`TestLcyRetiringAChildSASendsADeletePayload`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L469) |
| `RFC7296-2.16-5` | If EAP methods that do not generate a shared key are used, the AUTH payloads in messages 7 and 8 MUST be generated using SK_pi and SK_pr, respectively (§2.16) | MUST | 2.16 | **positive:** `unit/verify` [`TestEAPAuthOfNonKeyDerivingMethodUsesSKpiAndSKpr`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_nonkeying_auth_test.go#L126). **negative:** `unit/verify` [`TestEAPAuthOfKeyDerivingMethodStillUsesTheMSK`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_nonkeying_auth_test.go#L174) |
| `RFC7296-2.16-16` | EAP methods that do not establish a shared key SHOULD NOT be used, as they are subject to a number of man-in-the-middle attacks [EAPMITM] if these EAP methods are used in other protocols that do not use a server-authenticated tunnel. (§2.16) | SHOULD NOT | 2.16 | **positive:** `unit/verify` [`TestRFC3748IKEv2EAPModesSelectAKeyDerivingMethod`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_ikev2_method_selection_test.go#L121). **negative:** `unit/verify` [`TestRFC3748IKEv2NoAuthModeSelectsAKeylessMethod`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_ikev2_method_selection_test.go#L172) |
| `RFC7296-3.4-1` | The length of the Diffie-Hellman public value for MODP groups MUST be equal to the length of the prime modulus over which the exponentiation was performed, prepending zero bits to the value if necessary (§3.4) | MUST | 3.4 | **positive:** `unit/verify` [`TestRFC7296MODPPublicValueMatchesModulusLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_dh_test.go#L30). **negative:** `unit/verify` [`TestRFC7296MODPShortPublicValueIsRefusedOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_dh_test.go#L91) |
| `RFC7296-1.3-1` | If a CREATE_CHILD_SA exchange includes a KEi payload, at least one of the SA offers MUST include the Diffie-Hellman group of the KEi (§1.3) | MUST | 1.3 - The CREATE_CHILD_SA exchange | **positive:** `unit/verify` [`TestChildRekeyProposesDiffieHellmanWhenPFSIsEnabled`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_pfs_test.go#L62). **positive:** `unit/verify` [`TestRkyIKERekeyOffersTheKEiGroup`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_test.go#L169). **negative:** `unit/verify` [`TestChildRekeyProposesDiffieHellmanWhenPFSIsEnabled`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_pfs_test.go#L66). **negative:** `unit/verify` [`TestChildRekeyProposesNoDiffieHellmanWhenPFSIsDisabled`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_pfs_test.go#L100). **negative:** `unit/verify` [`TestRkyIKERekeyOffersTheKEiGroup`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_test.go#L173) |
| `RFC7296-2.1-3` | The responder MUST never retransmit a response unless it receives a retransmission of the request (§2.1) | MUST | 2.1 - Retransmission timers | **positive:** `unit/verify` [`TestEapRtxResponderReplaysCachedResponseMidEAP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_retransmit_test.go#L97). **positive:** `unit/verify` [`TestMobikeRetransmitArmCountsUnprotectedMessage`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/mobike_test.go#L1961). **positive:** `unit/verify` [`TestRFC7296RepeatedSAInitDrawsTheSameResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_handshake_reply_test.go#L312). **positive:** `unit/verify` [`TestRtxResponderReplaysCachedResponseOnlyForDuplicate`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L206). **negative:** `unit/verify` [`TestEapRtxMidEAPReplayRefusesUnprotected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_retransmit_test.go#L226). **negative:** `unit/verify` [`TestMobikeRetransmitArmCountsUnprotectedMessage`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/mobike_test.go#L1957). **negative:** `unit/verify` [`TestRFC7296AnotherSAInitWithTheSameSPIDrawsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_handshake_reply_test.go#L357). **negative:** `unit/verify` [`TestRFC7296ForgedRepeatFromAnotherAddressDrawsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_reply_address_linux_test.go#L144). **negative:** `unit/verify` [`TestRFC7296ForgedRepeatFromAnotherSourceDrawsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_established_reply_test.go#L449). **negative:** `unit/verify` [`TestRtxResponderReplaysCachedResponseOnlyForDuplicate`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L209) |
| `RFC7296-2.1-4` | In that event, the responder MUST ignore the retransmitted request except insofar as it causes a retransmission of the response (§2.1) | MUST | 2.1 - Retransmission timers | **positive:** `unit/verify` [`TestEapRtxResponderReplaysCachedResponseMidEAP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_retransmit_test.go#L90). **positive:** `unit/verify` [`TestRtxResponderReplaysCachedResponseOnlyForDuplicate`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L211). **negative:** `unit/verify` [`TestEapRtxResponderReplaysCachedResponseMidEAP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_retransmit_test.go#L94). **negative:** `unit/verify` [`TestRtxResponderReplaysCachedResponseOnlyForDuplicate`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L213) |
| `RFC7296-2.1-5` | The initiator MUST remember each request until it receives the corresponding response. The responder MUST remember each response until it receives a request whose sequence number is larger than or equal to the sequence number in the response plus its window size (§2.1, §2.3) | MUST | 2.1 - Retransmission timers | **positive:** `unit/verify` [`TestRtxEachSideRemembersWhatItSent`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L147). **positive:** `unit/verify` [`TestWinDeleteIsRememberedUntilAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_window_test.go#L434). **negative:** `unit/verify` [`TestRtxEachSideRemembersWhatItSent`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L150). **negative:** `unit/verify` [`TestWinDeleteIsRememberedUntilAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_window_test.go#L439) |
| `RFC7296-2.1-6` | If the responder receives a retransmitted request for which it has already forgotten the response, it MUST ignore the request (and not, for example, attempt constructing a new response) (§2.1) | MUST | 2.1 - Retransmission timers | **positive:** `unit/verify` [`TestRtxResponderIgnoresRequestWithForgottenResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L272). **negative:** `unit/verify` [`TestRtxResponderIgnoresRequestWithForgottenResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L275) |
| `RFC7296-2.1-7` | IKE is a reliable protocol: the initiator MUST retransmit a request until it either receives a corresponding response or deems the IKE SA to have failed (§2.1) | MUST | 2.1 - Retransmission timers | **positive:** `unit/verify` [`TestRtxInitiatorResendsUnansweredRekeyRequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L331). **positive:** `unit/verify` [`TestRtxInitiatorResendsUnansweredSAInit`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L395). **positive:** `unit/verify` [`TestWinUnansweredRequestFailsTheSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_window_test.go#L341). **negative:** `unit/verify` [`TestRtxInitiatorResendsUnansweredRekeyRequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L334). **negative:** `unit/verify` [`TestRtxInitiatorResendsUnansweredSAInit`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L398). **negative:** `unit/verify` [`TestWinUnansweredRequestFailsTheSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_window_test.go#L346) |
| `RFC7296-2.1-8` | A retransmission from the initiator MUST be bitwise identical to the original request (§2.1) | MUST | 2.1 - Retransmission timers | **positive:** `unit/verify` [`TestRtxRetransmissionIsBitwiseIdenticalAndReusesMessageID`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L446). **negative:** `unit/verify` [`TestRtxRetransmissionIsBitwiseIdenticalAndReusesMessageID`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L448) |
| `RFC7296-2.2-1` | Retransmission of a message MUST use the same Message ID as the original message (§2.2) | MUST | 2.2 - Message ID sequence numbers | **positive:** `unit/verify` [`TestRtxRetransmissionIsBitwiseIdenticalAndReusesMessageID`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L451). **negative:** `unit/verify` [`TestRtxRetransmissionIsBitwiseIdenticalAndReusesMessageID`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L453) |
| `RFC7296-2.2-2` | In the unlikely event that Message IDs grow too large to fit in 32 bits, the IKE SA MUST be closed or rekeyed (§2.2) | MUST | 2.2 - Message ID sequence numbers | **positive:** `unit/verify` [`TestMidInboundCounterFreezesAtTheCeiling`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L211). **positive:** `unit/verify` [`TestMidNearExhaustionRekeysTheIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L112). **positive:** `unit/verify` [`TestMidOutboundCounterFreezesAtTheCeiling`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L42). **positive:** `unit/verify` [`TestMidResponderEstablishDoesNotWrapTheCounter`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L464). **negative:** `unit/verify` [`TestMidInboundCounterFreezesAtTheCeiling`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L217). **negative:** `unit/verify` [`TestMidNearExhaustionRekeysTheIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L118). **negative:** `unit/verify` [`TestMidOutboundCounterFreezesAtTheCeiling`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L49). **negative:** `unit/verify` [`TestMidResponderEstablishDoesNotWrapTheCounter`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L469) |
| `RFC7296-2.2-3` | Each endpoint in the IKE Security Association maintains two "current" Message IDs: the next one to be used for a request it initiates and the next one it expects to see in a request from the other end. (§2.2) | MUST | 2.2 - Message ID sequence numbers | **positive:** `unit/verify` [`TestResponderFirstRequestMatchesWhatTheInitiatorExpects`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_responder_request_test.go#L35). **negative:** `unit/verify` [`TestMidResponderEstablishDoesNotWrapTheCounter`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L474) |
| `RFC7296-2.3-2` | An IKE endpoint MUST wait for a response to each of its messages before sending a subsequent message unless it has received a SET_WINDOW_SIZE Notify message from its peer (§2.3) | MUST | 2.3 - Window size for overlapping requests | **positive:** `unit/verify` [`TestWinOneRequestPerTick`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_window_test.go#L84). **positive:** `unit/verify` [`TestWinTeardownDoesNotHang`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_window_test.go#L546). **negative:** `unit/verify` [`TestDPDNoTransportTakesNoWindow`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dpd_liveness_test.go#L106). **negative:** `unit/verify` [`TestWinOneRequestPerTick`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_window_test.go#L89). **negative:** `unit/verify` [`TestWinTeardownDoesNotHang`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_window_test.go#L552) |
| `RFC7296-2.3-4` | An IKE endpoint MUST NOT exceed the peer's stated window size for transmitted IKE requests (§2.3) | MUST NOT | 2.3 - Window size for overlapping requests | **positive:** `unit/verify` [`TestWinResponseReleasesSlot`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_window_test.go#L180). **negative:** `unit/verify` [`TestWinResponseReleasesSlot`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_window_test.go#L186) |
| `RFC7296-2.3-5` | This Notify message MUST NOT be sent in a response; the invalid request MUST NOT be acknowledged (§2.3) | MUST NOT | 2.3 - Window size for overlapping requests | **positive:** `unit/verify` [`TestImiNotificationCarriesTheFourOctetMessageID`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_invalidmsgid_test.go#L199). **positive:** `unit/verify` [`TestOsrOutOfWindowRequestIsNotAcknowledged`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_outstanding_test.go#L182). **negative:** `unit/verify` [`TestOsrOutOfWindowRequestIsNotAcknowledged`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_outstanding_test.go#L188) |
| `RFC7296-2.3-7` | The data associated with a SET_WINDOW_SIZE notification MUST be 4 octets long and contain the big endian representation of the number of messages the sender promises to keep (§2.3) | MUST | 2.3 - Window size for overlapping requests | **positive:** `unit/verify` [`TestNtfySetWindowSizeDataIsFourOctets`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_notify_test.go#L161). **positive:** `unit/verify` [`TestSwzPeerWindowSizeIsRead`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_setwindow_test.go#L97). **negative:** `unit/verify` [`TestNtfySetWindowSizeDataIsFourOctets`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_notify_test.go#L167). **negative:** `unit/verify` [`TestSwzMalformedWindowSizeIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_setwindow_test.go#L139). **negative:** `unit/verify` [`TestSwzPeerWindowSizeIsRead`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_setwindow_test.go#L104) |
| `RFC7296-2.3-8` | An IKE endpoint MUST be prepared to accept and process a request while it has a request outstanding in order to avoid a deadlock in this situation (§2.3) | MUST | 2.3 - Window size for overlapping requests | **positive:** `unit/verify` [`TestOsrOwnerLoopRetiresTheStrandedWindow`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_outstanding_test.go#L134). **positive:** `unit/verify` [`TestOsrRequestAcceptedWhileOursIsOutstanding`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_outstanding_test.go#L51). **negative:** `unit/verify` [`TestImiHeldWindowSuppressesTheNotification`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_invalidmsgid_test.go#L257). **negative:** `unit/verify` [`TestOsrOwnerLoopKeepsAForeignWindowHeld`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_outstanding_test.go#L270). **negative:** `unit/verify` [`TestOsrRequestAcceptedWhileOursIsOutstanding`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_outstanding_test.go#L58). **negative:** `unit/verify` [`TestOsrRetireOnlyFreesItsOwnWindow`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_outstanding_test.go#L353) |
| `RFC7296-2.3-9` | Sending this notification is OPTIONAL, and notifications of this type MUST be rate limited (§2.3) | MUST | 2.3 - Window size for overlapping requests | **positive:** `unit/verify` [`TestImiNotificationCarriesTheFourOctetMessageID`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_invalidmsgid_test.go#L192). **positive:** `unit/verify` [`TestImiRateLimitCapsTheNotification`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_invalidmsgid_test.go#L94). **negative:** `unit/verify` [`TestImiHeldWindowSuppressesTheNotification`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_invalidmsgid_test.go#L253). **negative:** `unit/verify` [`TestImiUnauthenticatedRequestDrawsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_invalidmsgid_test.go#L143) |
| `RFC7296-2.25-1` | When a peer receives a TEMPORARY_FAILURE notification, it MUST NOT immediately retry the operation; it MUST wait so that the sender may complete whatever operation caused the temporary condition (§2.25) | MUST NOT | 2.25 | **positive:** `unit/verify` [`TestMidTemporaryFailureDefersTheIKERekey`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L390). **positive:** `unit/verify` [`TestMidTemporaryFailureDefersTheRetry`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L268). **negative:** `unit/verify` [`TestMidTemporaryFailureDefersTheIKERekey`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L394). **negative:** `unit/verify` [`TestMidTemporaryFailureDefersTheRetry`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L276) |
| `RFC7296-2.8-5` | If an SA has expired or is about to expire and rekeying attempts using the mechanisms described here fail, an implementation MUST close the IKE SA and any associated Child SAs and then MAY start new ones (§2.8) | MUST | 2.8 | **positive:** `unit/verify` [`TestRkyExhaustedRekeyClosesTheChildSAs`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_test.go#L240). **negative:** `unit/verify` [`TestRkyExhaustedRekeyClosesTheChildSAs`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_test.go#L243) |
| `RFC7296-2.8-6` | After the new equivalent IKE SA is created, the initiator deletes the old IKE SA, and the Delete payload to delete itself MUST be the last request sent over the old IKE SA (§2.8) | MUST | 2.8 | **positive:** `unit/verify` [`TestRkyIKERekeyDeleteIsTheLastRequestOnTheOldSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_test.go#L305). **negative:** `unit/verify` [`TestRkyIKERekeyDeleteIsTheLastRequestOnTheOldSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_test.go#L308) |
| `RFC7296-2.8-7` | The responder to a CREATE_CHILD_SA MUST be prepared to accept messages on an SA before sending its response to the creation request, so there is no ambiguity for the initiator (§2.8) | MUST | 2.8 | **positive:** `unit/verify` [`TestRkyResponderInstallsTheNewChildBeforeItAnswers`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_test.go#L414). **negative:** `unit/verify` [`TestRkyResponderInstallsTheNewChildBeforeItAnswers`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_test.go#L417) |
| `RFC7296-2.8.1-1` | When there are two SAs eligible to receive packets, a node MUST accept incoming packets through either SA (§2.8.1) | MUST | 2.8.1 | **positive:** `unit/verify` [`TestRkyOldAndNewChildBothReceiveUntilThePeerDeletes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_test.go#L527). **negative:** `unit/verify` [`TestRkyOldAndNewChildBothReceiveUntilThePeerDeletes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_test.go#L530) |
| `RFC7296-2.18-2` | The new IKE SA MUST reset its message counters to 0 (§2.18) | MUST | 2.18 | **positive:** `unit/verify` [`TestRtxRekeyedIKESAResetsMessageCounters`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L543). **negative:** `unit/verify` [`TestRtxRekeyedIKESAResetsMessageCounters`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L546) |
| `RFC7296-2.18-3` | implementations MUST perform a new Diffie-Hellman exchange when rekeying the IKE SA. In other words, an initiator MUST NOT propose the value "NONE" for the Diffie-Hellman transform, and a responder MUST NOT accept such a proposal. (§2.18) | MUST NOT | 2.18 | **positive:** `unit/verify` [`TestPropDHNoneRefusedForIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L313). **positive:** `unit/verify` [`TestRFC7296IKERekeyInitiatorNeverProposesDHNone`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_dh_test.go#L38). **positive:** `unit/verify` [`TestRFC7296IKERekeyResponderRefusesDHNone`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_dh_test.go#L98). **negative:** `unit/verify` [`TestPropDHNoneRefusedForIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L309). **negative:** `unit/verify` [`TestRFC7296IKERekeyInitiatorNeverProposesDHNone`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_dh_test.go#L42). **negative:** `unit/verify` [`TestRFC7296IKERekeyResponderRefusesDHNone`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_dh_test.go#L93) |
| `RFC7296-3.16-1` | Identifier (1 octet) - Used in PPP to distinguish replayed messages from repeated ones. Since in IKE, EAP runs over a reliable protocol, the Identifier serves no function here. In a response message, this octet MUST be set to match the identifier in the corresponding request. (§3.16) | MUST | 3.16 - The EAP payload and the EAP message format | **positive:** `unit/verify` [`TestEapfmtResponseIdentifierMatchesRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc7296_eap_test.go#L20). **negative:** `unit/verify` [`TestEapfmtResponseIdentifierMatchesRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc7296_eap_test.go#L25) |
| `RFC7296-3.16-2` | Length (2 octets, unsigned integer) - The length of the EAP message. MUST be four less than the Payload Length of the encapsulating payload. (§3.16) | MUST | 3.16 - The EAP payload and the EAP message format | **positive:** `unit/verify` [`TestEapfmtEAPLengthIsFourLessThanPayloadLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_eap_test.go#L47). **negative:** `unit/verify` [`TestEapfmtEAPLengthIsFourLessThanPayloadLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_eap_test.go#L52) |
| `RFC7296-3.16-3` | For other codes, the EAP message length MUST be four octets and the Type and Type_Data fields MUST NOT be present. (§3.16) | MUST | 3.16 - The EAP payload and the EAP message format | **positive:** `unit/verify` [`TestEapfmtSuccessAndFailureCarryNoTypeField`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc7296_eap_test.go#L84). **negative:** `unit/verify` [`TestEapfmtSuccessAndFailureCarryNoTypeField`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc7296_eap_test.go#L88) |
| `RFC7296-3.16-4` | In a Response (2) message, Type MUST either be Nak or match the type of the data requested (§3.16) | MUST | 3.16 - The EAP payload and the EAP message format | **positive:** `unit/verify` [`TestEapfmtPeerResponseTypeIsNakOrMatchesRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc7296_eap_test.go#L118). **negative:** `unit/verify` [`TestEapfmtPeerResponseTypeIsNakOrMatchesRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc7296_eap_test.go#L122) |
| `RFC7296-1.7-2` | This document adds the restriction in Section 2.13 that all pseudorandom functions (PRFs) used with IKEv2 MUST take variable- sized keys. (§1.7) | MUST | 1.7 - The change list against RFC 4306 | **positive:** `unit/verify` [`TestPRFTakesVariableSizedKeys`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L16). **negative:** `unit/verify` [`TestPRFTakesVariableSizedKeys`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L20) |
| `RFC7296-2-1` | All IKEv2 implementations MUST be able to send, receive, and process IKE messages that are up to 1280 octets long (§2) | MUST | 2 - IKE protocol details and variations | **positive:** `unit/verify` [`TestMessageHandles1280Octets`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L52). **negative:** `unit/verify` [`TestMessageHandles1280Octets`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L56) |
| `RFC7296-2.5-1` | The minor version number indicates new capabilities, and MUST be ignored by a node with a smaller minor version number, but used for informational purposes by the node with the larger minor version number (§2.5, §3.1) | MUST | 2.5 | **positive:** `unit/verify` [`TestMinorVersionIgnoredMajorIsNot`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L100). **negative:** `unit/verify` [`TestMinorVersionIgnoredMajorIsNot`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L104) |
| `RFC7296-2.5-2` | If an endpoint receives a message with a higher major version number, it MUST drop the message (§2.5, §3.1) | MUST | 2.5 | **positive:** `unit/verify` [`TestHigherMajorVersionDropped`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L116). **negative:** `unit/verify` [`TestHigherMajorVersionDropped`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L119) |
| `RFC7296-2.5-6` | Also, for forward compatibility, all fields marked RESERVED MUST be set to zero by an implementation running version 2.0 (§2.5, §3.2, §3.3.1, §3.3.2, §3.5, §3.8, §3.13, §3.15, §3.15.1) | MUST | 2.5 | **positive:** `unit/verify` [`TestConfigAttributeReservedBitSentAsZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_cp_test.go#L125). **positive:** `unit/verify` [`TestReservedFieldsSentAsZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L145). **negative:** `unit/verify` [`TestConfigAttributeReservedBitSentAsZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_cp_test.go#L130). **negative:** `unit/verify` [`TestReservedFieldsSentAsZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L151) |
| `RFC7296-2.5-7` | Also, for forward compatibility, all fields marked RESERVED MUST be set to zero by an implementation running version 2.0, and their content MUST be ignored by an implementation running version 2.0 (§2.5) | MUST | 2.5 | **positive:** `unit/verify` [`TestConfigAttributeReservedBitIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_cp_test.go#L38). **positive:** `unit/verify` [`TestRFC7296EveryReservedOctetIsIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_reserved_fields_test.go#L78). **positive:** `unit/verify` [`TestReservedFieldsIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L209). **negative:** `unit/verify` [`TestConfigAttributeReservedBitIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_cp_test.go#L48). **negative:** `unit/verify` [`TestRFC7296DefinedOctetBesideReservedIsNotIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_reserved_fields_test.go#L108). **negative:** `unit/verify` [`TestReservedFieldsIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L213) |
| `RFC7296-2.5-8` | Similarly, payload types that are not defined are reserved for future use; implementations of a version where they are undefined MUST skip over those payloads and ignore their contents. (§2.5) | MUST | 2.5 | **positive:** `unit/verify` [`TestInnerChainSkipsUndefinedType`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_innerchain_test.go#L141). **positive:** `unit/verify` [`TestUndefinedPayloadTypeSkipped`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L261). **negative:** `unit/verify` [`TestInnerChainSkipsUndefinedType`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_innerchain_test.go#L144). **negative:** `unit/verify` [`TestUndefinedPayloadTypeSkipped`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L265) |
| `RFC7296-2.5-9` | If the critical flag is set and the payload type is unrecognized, the message MUST be rejected (§2.5, §4) | MUST | 2.5 | **positive:** `unit/verify` [`TestCriticalUnrecognizedPayloadRejected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L305). **positive:** `unit/verify` [`TestInnerChainRejectsCriticalUnrecognized`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_innerchain_test.go#L65). **negative:** `unit/verify` [`TestCriticalUnrecognizedPayloadRejected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L308). **negative:** `unit/verify` [`TestInnerChainRejectsCriticalUnrecognized`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_innerchain_test.go#L69) |
| `RFC7296-2.5-11` | If the critical flag is not set and the payload type is unsupported, that payload MUST be ignored (§2.5) | MUST | 2.5 | **positive:** `unit/verify` [`TestInnerChainIgnoresNonCriticalUnsupported`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_innerchain_test.go#L95). **positive:** `unit/verify` [`TestNonCriticalUnsupportedPayloadIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L332). **negative:** `unit/verify` [`TestInnerChainIgnoresNonCriticalUnsupported`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_innerchain_test.go#L98). **negative:** `unit/verify` [`TestNonCriticalUnsupportedPayloadIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L335) |
| `RFC7296-2.5-13` | implementations MUST NOT reject as invalid a message with those payloads in any other order. (§2.5) | MUST NOT | 2.5 | **positive:** `unit/verify` [`TestPayloadOrderNotRejected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L369). **positive:** `unit/verify` [`TestPodAuthResponseAcceptsAuthBeforeIdentity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_payload_order_test.go#L97). **negative:** `unit/verify` [`TestPayloadOrderNotRejected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L372). **negative:** `unit/verify` [`TestPodAuthResponseAcceptsAuthBeforeIdentity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_payload_order_test.go#L99) |
| `RFC7296-2.5-14` | If an endpoint supports major version n, and major version m, it MUST support all versions between n and m (§2.5) | MUST | 2.5 | **positive:** `unit/verify` [`TestSupportedMajorVersionSetIsSingleton`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_version_test.go#L213). **negative:** `unit/verify` [`TestNATTDispatchAppliesTheSameVersionGate`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_version_test.go#L245) |
| `RFC7296-2.5-15` | If it receives a message with a major version that it supports, it MUST respond with that version number (§2.5) | MUST | 2.5 | **positive:** `unit/verify` [`TestResponderEchoesTheSupportedMajorVersion`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_version_test.go#L256). **negative:** `unit/verify` [`TestResponderEchoesTheSupportedMajorVersion`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_version_test.go#L262) |
| `RFC7296-2.5-16` | If they mistakenly (perhaps through an active attacker sending error messages) negotiate to version n, then both will notice that the other side can support a higher version number, and they MUST break the connection and reconnect using version n+1 (§2.5) | MUST | 2.5 | **positive:** `unit/verify` [`TestSupportedMajorVersionSetIsSingleton`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_version_test.go#L218). **negative:** `unit/verify` [`TestNATTDispatchAppliesTheSameVersionGate`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_version_test.go#L249) |
| `RFC7296-2.5-17` | Payloads sent in IKE response messages MUST NOT have the critical flag set (§2.5) | MUST NOT | 2.5 | **positive:** `unit/verify` [`TestResponsePayloadsAreNeverCritical`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_critical_bit_test.go#L183). **negative:** `unit/verify` [`TestResponsePayloadsAreNeverCritical`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_critical_bit_test.go#L189) |
| `RFC7296-2.5-18` | the response to the IKE request containing that payload MUST include a Notify payload UNSUPPORTED_CRITICAL_PAYLOAD, indicating an unsupported critical payload was included. In that Notify payload, the Notification Data contains the one-octet payload type. (§2.5) | MUST | 2.5 | **positive:** `unit/verify` [`TestCritUnknownCriticalPayloadNamesItsType`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_critpayload_test.go#L201). **positive:** `unit/verify` [`TestRFC7296UnsupportedCriticalResponseNamesThePayloadType`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unsupported_critical_test.go#L36). **negative:** `unit/verify` [`TestCritUnknownCriticalPayloadNamesItsType`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_critpayload_test.go#L206). **negative:** `unit/verify` [`TestRFC7296NonCriticalUnknownPayloadDrawsNoUnsupportedCritical`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unsupported_critical_test.go#L59) |
| `RFC7296-2.21.2-1` | Note, however, that request messages that contain an unsupported critical payload, or where the whole message is malformed (rather than just bad payload contents), MUST be rejected in their entirety, and MUST only lead to an UNSUPPORTED_CRITICAL_PAYLOAD or INVALID_SYNTAX Notification sent as a response. (§2.21.2) | MUST | 2.21.2 | **positive:** `unit/verify` [`TestCritChainReportsTruncationButNotBadContents`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_critpayload_test.go#L278). **positive:** `unit/verify` [`TestErrInnerParseFailureDrawsInvalidSyntaxAndOuterDrawsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L161). **positive:** `unit/verify` [`TestRFC7296UnsupportedCriticalPayloadDrawsOnlyThatNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_inner_error_answers_test.go#L89). **negative:** `unit/verify` [`TestCritChainReportsTruncationButNotBadContents`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_critpayload_test.go#L284) |
| `RFC7296-2.21.2-2` | Specifically, a responder may include all the payloads associated with authentication (IDr, CERT, and AUTH) while sending error notifications for the piggybacked exchanges (FAILED_CP_REQUIRED, NO_PROPOSAL_CHOSEN, and so on), and the initiator MUST NOT fail the authentication because of this. (§2.21.2) | MUST NOT | 2.21.2 | **positive:** `unit/verify` [`TestErrInitiatorSurvivesPiggybackedErrorNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L458). **positive:** `unit/verify` [`TestInitiatorKeepsChildlessIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_child_refusal_test.go#L115). **negative:** `unit/verify` [`TestErrInitiatorSurvivesPiggybackedErrorNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L468). **negative:** `unit/verify` [`TestInitiatorKeepsChildlessIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_child_refusal_test.go#L118) |
| `RFC7296-2.21.2-3` | Extension documents may define new error notifications with these semantics, but MUST NOT use them unless the peer has been shown to understand them, such as by using the Vendor ID payload (§2.21.2) | MUST NOT | 2.21.2 | **positive:** `unit/verify` [`TestMobikeAuthExtensionErrorsRequirePeerUnderstanding`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/mobike_test.go#L139). **negative:** `unit/verify` [`TestMobikeAuthExtensionErrorsRequirePeerUnderstanding`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/mobike_test.go#L141) |
| `RFC7296-2.21.3-1` | After the IKE SA is authenticated, all requests having errors MUST result in a response notifying the other end of the error (§2.21.3) | MUST | 2.21.3 | **positive:** `unit/verify` [`TestDelMalformedSPISizeDrawsInvalidSyntax`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_test.go#L224). **positive:** `unit/verify` [`TestErrNewChildRequestIsAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L121). **positive:** `unit/verify` [`TestErrRefusedChildRekeyIsAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L23). **positive:** `unit/verify` [`TestErrRefusedIKERekeyIsAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L648). **negative:** `unit/verify` [`TestErrNewChildRequestIsAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L125). **negative:** `unit/verify` [`TestErrRefusedChildRekeyIsAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L30). **negative:** `unit/verify` [`TestErrRefusedIKERekeyIsAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L653) |
| `RFC7296-2.21.4-1` | If the message is marked as a response, the node can audit the suspicious event but MUST NOT respond (§2.21.4) | MUST NOT | 2.21.4 | **positive:** `unit/verify` [`TestNtfOutOfSAIgnoresResponses`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L166). **positive:** `unit/verify` [`TestNtfOutOfSASkipsSAInitAndRateLimits`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L184). **negative:** `unit/verify` [`TestNtfOutOfSAIgnoresResponses`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L169). **negative:** `unit/verify` [`TestNtfOutOfSASkipsSAInitAndRateLimits`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L188). **positive:** `functional/verify` [`ipsec-error-notify-no-loop.ci`](https://github.com/ze-software/ze/blob/main/test/ipsec/ipsec-error-notify-no-loop.ci#L21). **negative:** `functional/verify` [`ipsec-error-notify-no-loop.ci`](https://github.com/ze-software/ze/blob/main/test/ipsec/ipsec-error-notify-no-loop.ci#L24) |
| `RFC7296-2.21.4-2` | If a response is sent, the response MUST be sent to the IP address and port from where it came with the same IKE SPIs and the Message ID copied. (§2.21.4) | MUST | 2.21.4 | **positive:** `unit/verify` [`TestNtfOutOfSAAnswerCarriesTheSocketFraming`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L313). **positive:** `unit/verify` [`TestNtfOutOfSAAnswersWithInvalidIKESPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L75). **negative:** `unit/verify` [`TestNtfOutOfSAAnswerCarriesTheSocketFraming`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L317). **negative:** `unit/verify` [`TestNtfOutOfSAAnswersWithInvalidIKESPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L79). **positive:** `functional/verify` [`ipsec-error-notify-no-loop.ci`](https://github.com/ze-software/ze/blob/main/test/ipsec/ipsec-error-notify-no-loop.ci#L26). **negative:** `functional/verify` [`ipsec-error-notify-no-loop.ci`](https://github.com/ze-software/ze/blob/main/test/ipsec/ipsec-error-notify-no-loop.ci#L28) |
| `RFC7296-2.21.4-3` | The response MUST NOT be cryptographically protected (§2.21.4) | MUST NOT | 2.21.4 | **positive:** `unit/verify` [`TestNtfOutOfSAAnswerIsUnprotected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L236). **negative:** `unit/verify` [`TestNtfOutOfSAAnswerIsUnprotected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L242) |
| `RFC7296-2.21.4-4` | The response MUST NOT be cryptographically protected and MUST contain an INVALID_IKE_SPI Notify payload. (§2.21.4) | MUST | 2.21.4 | **positive:** `unit/verify` [`TestNtfOutOfSAAnswersWithInvalidIKESPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L82). **negative:** `unit/verify` [`TestNtfOutOfSAAnswersWithInvalidIKESPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L84). **positive:** `functional/verify` [`ipsec-error-notify-no-loop.ci`](https://github.com/ze-software/ze/blob/main/test/ipsec/ipsec-error-notify-no-loop.ci#L30). **negative:** `functional/verify` [`ipsec-error-notify-no-loop.ci`](https://github.com/ze-software/ze/blob/main/test/ipsec/ipsec-error-notify-no-loop.ci#L32) |
| `RFC7296-2.21.4-5` | A peer receiving such an unprotected Notify payload MUST NOT respond (§2.21.4) | MUST NOT | 2.21.4 | **positive:** `unit/verify` [`TestNtfEmitterIsAFixedPoint`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L286). **negative:** `unit/verify` [`TestNtfEmitterIsAFixedPoint`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L291). **positive:** `functional/verify` [`ipsec-error-notify-no-loop.ci`](https://github.com/ze-software/ze/blob/main/test/ipsec/ipsec-error-notify-no-loop.ci#L34). **negative:** `functional/verify` [`ipsec-error-notify-no-loop.ci`](https://github.com/ze-software/ze/blob/main/test/ipsec/ipsec-error-notify-no-loop.ci#L37) |
| `RFC7296-2.21.4-6` | A peer receiving such an unprotected Notify payload MUST NOT respond and MUST NOT change the state of any existing SAs. (§2.21.4) | MUST NOT | 2.21.4 | **positive:** `unit/verify` [`TestErrUnprotectedNotifyChangesNoState`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L292). **positive:** `unit/verify` [`TestErrUnprotectedNotifyLeavesHalfOpenSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_notify_handshake_test.go#L25). **negative:** `unit/verify` [`TestErrUnprotectedNotifyChangesNoState`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L296) |
| `RFC7296-2.21.4-7` | The recipient MUST NOT change the state of any SAs as a result, but may wish to audit the event to aid in diagnosing malfunctions. (§2.21.4) | MUST NOT | 2.21.4 | **positive:** `unit/verify` [`TestErrProtectedInformationalNotifyChangesNoState`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L403). **negative:** `unit/verify` [`TestErrProtectedInformationalNotifyChangesNoState`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L410) |
| `RFC7296-2.21.4-8` | A node receiving a suspicious message from an IP address (and port, if NAT traversal is used) with which it has an IKE SA SHOULD send an IKE Notify payload in an IKE INFORMATIONAL exchange over that SA. (§2.21.4) | SHOULD | 2.21.4 | **positive:** `unit/verify` [`TestSusMovedSAEndpointDrawsTheNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_suspicious_test.go#L222). **positive:** `unit/verify` [`TestSusOutOfSARequestFromSAPeerDrawsProtectedNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_suspicious_test.go#L79). **positive:** `unit/verify` [`TestSusOwnerLoopPublishesMovedEndpoint`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_suspicious_test.go#L284). **negative:** `unit/verify` [`TestSusOnlyTheSAEndpointDrawsTheNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_suspicious_test.go#L137). **negative:** `unit/verify` [`TestSusRateLimitCapsTheNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_suspicious_test.go#L191) |
| `RFC7296-3.10.1-1` | Types in the range 0 - 16383 are intended for reporting errors. An implementation receiving a Notify payload with one of these types that it does not recognize in a response MUST assume that the corresponding request has failed entirely. (§3.10.1) | MUST | 3.10.1 | **positive:** `unit/verify` [`TestErrUnrecognizedNotifyHandling`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L497). **negative:** `unit/verify` [`TestErrUnrecognizedNotifyHandling`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L501) |
| `RFC7296-3.10.1-2` | Unrecognized error types in a request and status types in a request or response MUST be ignored, and they should be logged (§3.10.1) | MUST | 3.10.1 | **positive:** `unit/verify` [`TestCritNotifyTypeClassification`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_critpayload_test.go#L379). **positive:** `unit/verify` [`TestErrUnrecognizedNotifyHandling`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L504). **negative:** `unit/verify` [`TestCritNotifyTypeClassification`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_critpayload_test.go#L383). **negative:** `unit/verify` [`TestErrUnrecognizedNotifyHandling`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L508) |
| `RFC7296-3.10.1-3` | To avoid leaking information to someone probing a node, this status MUST be sent in response to any error not covered by one of the other status types. (§3.10.1) | MUST | 3.10.1 | **positive:** `unit/verify` [`TestErrInnerParseFailureDrawsInvalidSyntaxAndOuterDrawsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L164). **positive:** `unit/verify` [`TestRFC7296UncoveredInnerErrorsDrawInvalidSyntax`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_inner_error_answers_test.go#L130). **negative:** `unit/verify` [`TestErrInnerParseFailureDrawsInvalidSyntaxAndOuterDrawsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L167) |
| `RFC7296-3.10.1-4` | Notify payloads with status types MAY be added to any message and MUST be ignored if not recognized (§3.10.1) | MAY | 3.10.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7296-2.6-2` | Each endpoint chooses one of the two SPIs and MUST choose them so as to be unique identifiers of an IKE SA (§2.6) | MUST | 2.6 | **positive:** `unit/verify` [`TestSPIsAreUniqueIdentifiers`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L282). **negative:** `unit/verify` [`TestSPIsAreUniqueIdentifiers`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L285) |
| `RFC7296-2.6-3` | The data associated with this notification MUST be between 1 and 64 octets in length (inclusive) (§2.6) | MUST | 2.6 | **positive:** `unit/verify` [`TestCkeMintedCookieIsWithinTheLengthBound`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cookie_test.go#L58). **negative:** `unit/verify` [`TestCkeEchoedCookieIsBoundedToo`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cookie_test.go#L101) |
| `RFC7296-2.6-4` | If the IKE_SA_INIT response includes the COOKIE notification, the initiator MUST then retry the IKE_SA_INIT request, and include the COOKIE notification containing the received data as the first payload, and all other payloads unchanged (§2.6) | MUST | 2.6 | **positive:** `unit/verify` [`TestCkeRetryCarriesCookieFirstAndNothingElseChanged`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cookie_test.go#L140). **negative:** `unit/verify` [`TestBurstOfEqualCookiesDrawsOneRetry`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_sa_init_burst_test.go#L117). **negative:** `unit/verify` [`TestCkeCookieIsAbsentWithoutAChallenge`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cookie_test.go#L204) |
| `RFC7296-2.6-5` | When one party receives an IKE_SA_INIT request containing a cookie whose contents do not match the value expected, that party MUST ignore the cookie and process the message as if no cookie had been included; usually this means sending a response containing a new cookie (§2.6) | MUST | 2.6 | **positive:** `unit/verify` [`TestCkeMismatchedCookieIsIgnoredNotRejected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cookie_test.go#L223). **negative:** `unit/verify` [`TestCkeValidCookieReachesTheHandshake`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cookie_test.go#L258) |
| `RFC7296-2.6.1-1` | Implementations SHOULD support this shorter exchange, but MUST NOT fail if other implementations do not support this shorter exchange (§2.6.1) | MUST NOT | 2.6.1 | **positive:** `unit/verify` [`TestCkeSecondCookieReplacesTheFirstWithoutFailing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cookie_test.go#L304). **negative:** `unit/verify` [`TestCkeCookieAndInvalidKECombineWithoutFailing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cookie_test.go#L350) |
| `RFC7296-2.10-2` | Nonces used in IKEv2 MUST be randomly chosen, MUST be at least 128 bits in size (§2.10) | MUST | 2.10 | **positive:** `unit/verify` [`TestNonceLengthBounds`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L609). **positive:** `unit/verify` [`TestRFC7296EmittedNoncesAreAtLeast128Bits`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_nonce_floor_test.go#L57). **negative:** `unit/verify` [`TestNonceLengthBounds`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L611) |
| `RFC7296-2.10-3` | Nonces used in IKEv2 MUST be randomly chosen, MUST be at least 128 bits in size, and MUST be at least half the key size of the negotiated pseudorandom function (PRF). (§2.10) | MUST | 2.10 | **positive:** `unit/verify` [`TestRFC7296EmittedNoncesMeetHalfOfEveryPRFKey`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_nonce_size_test.go#L128). **negative:** `unit/verify` [`TestRFC7296EmittedNoncesMeetTheLargestPRFBound`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_nonce_size_test.go#L150) |
| `RFC7296-2.13-1` | For algorithms that accept a variable-length key, a fixed key size MUST be specified as part of the cryptographic transform negotiated (§2.13) | MUST | 2.13 | **positive:** `unit/verify` [`TestTransformRegistryStatesKeySizes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L60). **negative:** `unit/verify` [`TestTransformRegistryStatesKeySizes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L64) |
| `RFC7296-2.13-3` | The preferred key size MUST be used as the length of SK_d, SK_pi, and SK_pr (§2.13, §2.14) | MUST | 2.13 | **positive:** `unit/verify` [`TestSKKeyLengthsComeFromTransforms`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L113). **negative:** `unit/verify` [`TestSKKeyLengthsComeFromTransforms`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L116) |
| `RFC7296-2.13-4` | Other types of PRFs MUST specify their preferred key size (§2.13) | MUST | 2.13 | **positive:** `unit/verify` [`TestTransformRegistryStatesKeySizes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L67). **negative:** `unit/verify` [`TestTransformRegistryStatesKeySizes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L70) |
| `RFC7296-2.15-1` | The management interface by which the shared secret is provided MUST accept ASCII strings of at least 64 octets (§2.15) | MUST | 2.15 | **positive:** `unit/verify` [`TestPSKAcceptsAtLeast64ASCIIOctets`](https://github.com/ze-software/ze/blob/main/internal/component/ike/ipsec/rfc7296_test.go#L34). **negative:** `unit/verify` [`TestPSKAcceptsAtLeast64ASCIIOctets`](https://github.com/ze-software/ze/blob/main/internal/component/ike/ipsec/rfc7296_test.go#L39) |
| `RFC7296-2.15-2` | MUST NOT add a null terminator before using them as shared secrets (§2.15) | MUST NOT | 2.15 | **positive:** `unit/verify` [`TestPSKHasNoNullTerminatorAdded`](https://github.com/ze-software/ze/blob/main/internal/component/ike/ipsec/rfc7296_test.go#L81). **positive:** `unit/verify` [`TestRFC7296PSKIsUsedWithoutANullTerminator`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_psk_terminator_test.go#L57). **negative:** `unit/verify` [`TestPSKHasNoNullTerminatorAdded`](https://github.com/ze-software/ze/blob/main/internal/component/ike/ipsec/rfc7296_test.go#L86). **negative:** `unit/verify` [`TestRFC7296PSKWithANullTerminatorAddedIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_psk_terminator_test.go#L85) |
| `RFC7296-2.17-1` | keying material for each Child SA MUST be taken from the expanded KEYMAT using the following rules: o All keys for SAs carrying data from the initiator to the responder are taken before SAs going from the responder to the initiator. (§2.17) | MUST | 2.17 | **positive:** `unit/verify` [`TestChildSAKeymatOrder`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L219). **negative:** `unit/verify` [`TestChildSAKeymatOrder`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L227) |
| `RFC7296-2.17-2` | For ESP and AH, [IPSECARCH] defines the order, namely: the encryption key (if any) MUST be taken from the first bits and the integrity key (if any) MUST be taken from the remaining bits. (§2.17) | MUST | 2.17 | **positive:** `unit/verify` [`TestChildSAKeymatOrder`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L223). **negative:** `unit/verify` [`TestChildSAKeymatOrder`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L231) |
| `RFC7296-3.1-1` | An Encrypted payload MUST be the last payload in a packet (§3.1, §3.14) | MUST | 3.1 | **positive:** `unit/verify` [`TestSKBuiltIsLastOuterPayload`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_sk_shape_test.go#L50). **negative:** `unit/verify` [`TestSKFollowedByAnotherPayloadIsDropped`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_sk_shape_test.go#L243) |
| `RFC7296-3.1-2` | an Encrypted payload MUST NOT contain another Encrypted payload (§3.1) | MUST NOT | 3.1 | **positive:** `unit/verify` [`TestSKBuildRefusesANestedEncryptedPayload`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_sk_shape_test.go#L108). **negative:** `unit/verify` [`TestSKNestedInTheInnerChainIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_sk_shape_test.go#L289) |
| `RFC7296-3.1-3` | Initiator's SPI (8 octets) - A value chosen by the initiator to identify a unique IKE Security Association. This value MUST NOT be zero. (§3.1) | MUST NOT | 3.1 | **positive:** `unit/verify` [`TestSPIZeroRules`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L201). **negative:** `unit/verify` [`TestRFC7296ZeroInitiatorSPIIsDroppedOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_zero_ispi_test.go#L34). **negative:** `unit/verify` [`TestRFC7296ZeroInitiatorSPIIsDroppedOnTheNATTSocket`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_zero_ispi_natt_test.go#L33) |
| `RFC7296-3.1-4` | Responder's SPI (8 octets) - A value chosen by the responder to identify a unique IKE Security Association. This value MUST be zero in the first message of an IKE initial exchange (including repeats of that message including a cookie). (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC7296ResponderSPIIsZeroInTheFirstMessageAndItsCookieRepeat`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_spi_cookie_test.go#L32). **positive:** `unit/verify` [`TestSPIZeroRules`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L204). **negative:** `unit/verify` [`TestSPIZeroRules`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L209) |
| `RFC7296-3.1-5` | Implementations based on this version of IKE MUST set the major version to 2 (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestBuiltMessagesCarryVersion2Point0`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L79). **negative:** `unit/verify` [`TestBuiltMessagesCarryVersion2Point0`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L87) |
| `RFC7296-3.1-6` | Implementations based on this version of IKE MUST set the minor version to 0 (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestBuiltMessagesCarryVersion2Point0`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L84). **negative:** `unit/verify` [`TestBuiltMessagesCarryVersion2Point0`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L90) |
| `RFC7296-3.1-7` | 'X' bits MUST be cleared when sending (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestBuiltMessagesClearXAndVBits`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L325). **negative:** `unit/verify` [`TestBuiltMessagesClearXAndVBits`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L332) |
| `RFC7296-3.1-8` | 'X' bits MUST be cleared when sending and MUST be ignored on receipt. (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestXBitsIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L424). **negative:** `unit/verify` [`TestXBitsIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L433) |
| `RFC7296-3.1-9` | R (Response) - This bit indicates that this message is a response to a message containing the same Message ID. This bit MUST be cleared in all request messages and MUST be set in all responses. (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestResponseBitMatchesDirection`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L370). **negative:** `unit/verify` [`TestRFC7296InitiatorIgnoresAResponseWithTheRBitClear`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_response_bit_receive_test.go#L33) |
| `RFC7296-3.1-11` | V (Version) - This bit indicates that the transmitter is capable of speaking a higher major version number of the protocol than the one indicated in the major version number field. Implementations of IKEv2 MUST clear this bit when sending and MUST ignore it in incoming messages. (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestBuiltMessagesClearXAndVBits`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L329). **positive:** `unit/verify` [`TestInvalidIKESPIClearsXAndVBits`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_notify_writers_test.go#L89). **positive:** `unit/verify` [`TestSAInitNotifiesClearXAndVBits`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_notify_writers_test.go#L62). **negative:** `unit/verify` [`TestBuiltMessagesClearXAndVBits`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L334). **negative:** `unit/verify` [`TestXBitsIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L429) |
| `RFC7296-3.1-12` | An IKE endpoint MUST NOT generate a response to a message that is marked as being a response (with one exception; see Section 2.21.2) (§3.1) | MUST NOT | 3.1 | **positive:** `unit/verify` [`TestNrsInformationalHandlerRefusesAResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_noresponse_test.go#L252). **positive:** `unit/verify` [`TestNrsResponseNeverDrawsAResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_noresponse_test.go#L46). **negative:** `unit/verify` [`TestNrsInformationalHandlerRefusesAResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_noresponse_test.go#L257). **negative:** `unit/verify` [`TestNrsResponseNeverDrawsAResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_noresponse_test.go#L56). **negative:** `unit/verify` [`TestResponseBitMatchesDirection`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L374) |
| `RFC7296-3.2-2` | Critical (1 bit) - MUST be set to zero if the sender wants the recipient to skip this payload if it does not understand the payload type code in the Next Payload field of the previous payload. MUST be set to one if the sender wants the recipient to reject this entire message if it does not understand the payload type. MUST be ignored by the recipient if the recipient understands the payload type code. (§3.2) | MUST | 3.2 | **positive:** `unit/verify` [`TestCriticalBitIgnoredForKnownType`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L414). **positive:** `unit/verify` [`TestInnerChainIgnoresCriticalOnKnownType`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_innerchain_test.go#L174). **negative:** `unit/verify` [`TestCriticalBitIgnoredForKnownType`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L417). **negative:** `unit/verify` [`TestInnerChainIgnoresCriticalOnKnownType`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_innerchain_test.go#L177) |
| `RFC7296-3.2-3` | all implementations MUST understand all payload types defined in this document (§3.2) | MUST | 3.2 | **positive:** `unit/verify` [`TestAllDefinedPayloadTypesUnderstood`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L454). **negative:** `unit/verify` [`TestAllDefinedPayloadTypesUnderstood`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L458) |
| `RFC7296-3.2-4` | Critical (1 bit) - MUST be set to zero if the sender wants the recipient to skip this payload if it does not understand the payload type code in the Next Payload field of the previous payload. MUST be set to one if the sender wants the recipient to reject this entire message if it does not understand the payload type. MUST be ignored by the recipient if the recipient understands the payload type code. MUST be set to zero for payload types defined in this document. (§3.2) | MUST | 3.2 | **positive:** `unit/verify` [`TestDefinedPayloadTypesAreSentUncritical`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_critical_bit_test.go#L112). **positive:** `unit/verify` [`TestEngineSourceNeverSetsTheCriticalField`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_critical_bit_test.go#L385). **negative:** `unit/verify` [`TestDefinedPayloadTypesAreSentUncritical`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_critical_bit_test.go#L119) |
| `RFC7296-3.2-5` | o Critical (1 bit) - MUST be set to zero if the sender wants the recipient to skip this payload if it does not understand the payload type code in the Next Payload field of the previous payload. (§3.2) | MUST | 3.2 | **positive:** `unit/verify` [`TestCritSenderZeroBitRequestsSkip`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_critpayload_test.go#L101). **negative:** `unit/verify` [`TestCritSenderZeroBitRequestsSkip`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_critpayload_test.go#L106) |
| `RFC7296-3.2-6` | Critical (1 bit) - MUST be set to zero if the sender wants the recipient to skip this payload if it does not understand the payload type code in the Next Payload field of the previous payload. MUST be set to one if the sender wants the recipient to reject this entire message if it does not understand the payload type. (§3.2) | MUST | 3.2 | **positive:** `unit/verify` [`TestCritSenderOneBitRequestsWholeMessageRejection`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_critpayload_test.go#L155). **negative:** `unit/verify` [`TestCritSenderOneBitRequestsWholeMessageRejection`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_critpayload_test.go#L159) |
| `RFC7296-3.3-3` | An SA payload MAY contain multiple proposals. If there is more than one, they MUST be ordered from most preferred to least preferred (§3.3) | MUST | 3.3 | **positive:** `unit/verify` [`TestProposalOrderPreserved`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L510). **negative:** `unit/verify` [`TestProposalOrderPreserved`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L514) |
| `RFC7296-3.3-4` | When parsing an SA, an implementation MUST check that the total Payload Length is consistent with the payload's internal lengths and counts (§3.3) | MUST | 3.3 | **positive:** `unit/verify` [`TestSAInternalLengthConsistency`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L559). **negative:** `unit/verify` [`TestSAInternalLengthConsistency`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L563) |
| `RFC7296-3.3-5` | Each structure MUST have a proposal number one (1) greater than the previous structure. The first Proposal in the initiator's SA payload MUST have a Proposal Num of one (1) (§3.3, §3.3.1) | MUST | 3.3 | **positive:** `unit/verify` [`TestPropProposalNumbering`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L303). **negative:** `unit/verify` [`TestPropProposalNumbering`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L307) |
| `RFC7296-3.3-6` | A transform MUST NOT have multiple attributes of the same type (§3.3) | MUST NOT | 3.3 | **positive:** `unit/verify` [`TestPropDuplicateAttributeRejected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L80). **negative:** `unit/verify` [`TestPropDuplicateAttributeRejected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L76) |
| `RFC7296-3.3-7` | To propose alternate values for an attribute (for example, multiple key sizes for the AES encryption algorithm), an implementation MUST include multiple transforms with the same Transform Type each with a single Attribute. (§3.3) | MUST | 3.3 | **positive:** `unit/verify` [`TestPropAlternateKeyLengthsUseSeparateTransforms`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L98). **positive:** `unit/verify` [`TestRFC7296AlternateKeyLengthsAreOfferedAsSeparateTransforms`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_alternate_key_length_test.go#L65). **negative:** `unit/verify` [`TestPropAlternateKeyLengthsUseSeparateTransforms`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L102) |
| `RFC7296-3.3.1-1` | When a proposal is accepted, the proposal number in the SA payload MUST match the number on the proposal sent that was accepted (§3.3.1) | MUST | 3.3.1 | **positive:** `unit/verify` [`TestPropAcceptedProposalNumberMatchesOffer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L43). **negative:** `unit/verify` [`TestPropAcceptedProposalNumberMatchesOffer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L47) |
| `RFC7296-3.3.1-2` | o SPI Size (1 octet) - For an initial IKE SA negotiation, this field MUST be zero; the SPI is obtained from the outer header. (§3.3.1) | MUST | 3.3.1 | **positive:** `unit/verify` [`TestPropSPISizeMatchesProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L250). **positive:** `unit/verify` [`TestSpzInitialIKESANegotiationNeedsZeroSPISize`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_spisize_test.go#L49). **negative:** `unit/verify` [`TestPropSPISizeMatchesProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L254). **negative:** `unit/verify` [`TestSpzInitialIKESANegotiationNeedsZeroSPISize`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_spisize_test.go#L45) |
| `RFC7296-3.3.3-1` | A compliant implementation MUST understand all mandatory and optional types for each protocol it supports (§3.3.3) | MUST | 3.3.3 | **positive:** `unit/verify` [`TestPropTransformTypesUnderstoodPerProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L70). **positive:** `unit/verify` [`TestTftUnknownTransformTypeMakesProposalUnacceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transformtype_test.go#L40). **negative:** `unit/verify` [`TestPropTransformTypesUnderstoodPerProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L76). **negative:** `unit/verify` [`TestTftUnknownTransformTypeMakesProposalUnacceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transformtype_test.go#L37) |
| `RFC7296-3.3.4-2` | Upon receipt of a payload with a set of Transform IDs, the implementation MUST compare the transmitted Transform IDs against those locally configured via the management controls, to verify that the proposed suite is acceptable based on local policy (§3.3.4) | MUST | 3.3.4 | **positive:** `unit/verify` [`TestPropTransformIDsComparedAgainstLocalPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L119). **negative:** `unit/verify` [`TestPropTransformIDsComparedAgainstLocalPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L125) |
| `RFC7296-3.3.4-3` | The implementation MUST reject SA proposals that are not authorized by these IKE suite controls (§3.3.4) | MUST | 3.3.4 | **positive:** `unit/verify` [`TestPropUnauthorizedProposalRejected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L157). **negative:** `unit/verify` [`TestPropUnauthorizedProposalRejected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L161) |
| `RFC7296-3.3.5-1` | Attributes described as fixed length MUST NOT be encoded using the variable-length encoding unless that length exceeds two bytes (§3.3.5) | MUST NOT | 3.3.5 | **positive:** `unit/verify` [`TestPropFixedLengthAttributeRejectsTLVEncoding`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L136). **negative:** `unit/verify` [`TestPropFixedLengthAttributeRejectsTLVEncoding`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L132) |
| `RFC7296-3.3.5-2` | Variable-length attributes MUST NOT be encoded as fixed-length even if their value can fit into two octets (§3.3.5) | MUST NOT | 3.3.5 | **positive:** `unit/verify` [`TestPropVariableLengthAttributeRejectsTVEncoding`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L161). **negative:** `unit/verify` [`TestPropVariableLengthAttributeRejectsTVEncoding`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L156) |
| `RFC7296-3.3.5-3` | The Key Length attribute specifies the key length in bits (MUST use network byte order) (§3.3.5) | MUST | 3.3.5 | **positive:** `unit/verify` [`TestPropKeyLengthUsesNetworkByteOrder`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L184). **negative:** `unit/verify` [`TestPropKeyLengthUsesNetworkByteOrder`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L187) |
| `RFC7296-3.3.5-4` | The Key Length attribute MUST NOT be used with transforms that use a fixed-length key (§3.3.5) | MUST NOT | 3.3.5 | **positive:** `unit/verify` [`TestPropKeyLengthRejectedOnFixedKeyTransform`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L223). **negative:** `unit/verify` [`TestPropKeyLengthRejectedOnFixedKeyTransform`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L219) |
| `RFC7296-3.3.5-5` | o Some transforms specify that the Key Length attribute MUST be always included (omitting the attribute is not allowed, and proposals not containing it MUST be rejected). (§3.3.5) | MUST | 3.3.5 | **positive:** `unit/verify` [`TestPropKeyLengthRequiredTransformRejectedWithoutIt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L193). **positive:** `unit/verify` [`TestRFC7296OffersAlwaysCarryTheRequiredKeyLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_keylength_sender_test.go#L52). **negative:** `unit/verify` [`TestPropKeyLengthRequiredTransformRejectedWithoutIt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L188) |
| `RFC7296-3.3.6-4` | If the responder receives a proposal that contains a Transform Type it does not understand, or a proposal that is missing a mandatory Transform Type, it MUST consider this proposal unacceptable; however, other proposals in the same SA payload are processed as usual (§3.3.6) | MUST | 3.3.6 | **positive:** `unit/verify` [`TestPropProposalMissingMandatoryTransformTypeUnacceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L253). **positive:** `unit/verify` [`TestRFC7296ResponderRefusesESPOfferMissingESN`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_esp_mandatory_type_test.go#L22). **positive:** `unit/verify` [`TestResponderIKERekeyRefusesProposalWithESN`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go#L164). **positive:** `unit/verify` [`TestResponderRefusesIKESAProposalWithESN`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go#L56). **positive:** `unit/verify` [`TestTftForeignTransformTypeRefusedInESPOffer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transformtype_test.go#L82). **positive:** `unit/verify` [`TestTftUnknownTransformTypeMakesProposalUnacceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transformtype_test.go#L34). **negative:** `unit/verify` [`TestPropProposalMissingMandatoryTransformTypeUnacceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L247). **negative:** `unit/verify` [`TestRFC7296ResponderRefusesESPOfferMissingESN`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_esp_mandatory_type_test.go#L14). **negative:** `unit/verify` [`TestResponderIKERekeyRefusesProposalWithESN`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go#L161). **negative:** `unit/verify` [`TestTftForeignTransformTypeRefusedInESPOffer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transformtype_test.go#L79). **negative:** `unit/verify` [`TestTftUnknownTransformTypeMakesProposalUnacceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transformtype_test.go#L29) |
| `RFC7296-3.3.6-5` | Similarly, if the responder receives a transform that it does not understand, or one that contains a Transform Attribute it does not understand, it MUST consider this transform unacceptable; other transforms with the same Transform Type are processed as usual. (§3.3.6) | MUST | 3.3.6 | **positive:** `unit/verify` [`TestAltDHAlternativesAreBothOffered`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transform_alternatives_test.go#L52). **positive:** `unit/verify` [`TestPropUnknownTransformIDMakesTransformUnacceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L287). **positive:** `unit/verify` [`TestRFC7296UnacceptableTransformLeavesSiblingsOnOffer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unknown_transform_test.go#L91). **negative:** `unit/verify` [`TestAltUnusableAlternativesAreStillRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transform_alternatives_test.go#L89). **negative:** `unit/verify` [`TestPropUnknownTransformIDMakesTransformUnacceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L283). **negative:** `unit/verify` [`TestRFC7296UnacceptableTransformAloneRefusesTheProposal`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unknown_transform_test.go#L140) |
| `RFC7296-3.3.6-7` | Any attributes of a selected transform MUST be returned unmodified (§3.3.6) | MUST | 3.3.6 | **positive:** `unit/verify` [`TestPropSelectedTransformAttributesUnmodified`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L214). **negative:** `unit/verify` [`TestPropSelectedTransformAttributesUnmodified`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L218) |
| `RFC7296-3.9-1` | The size of the Nonce Data MUST be between 16 and 256 octets, inclusive (§3.9) | MUST | 3.9 | **positive:** `unit/verify` [`TestNonceLengthBounds`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L604). **negative:** `unit/verify` [`TestNonceLengthBounds`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L607) |
| `RFC7296-3.10-3` | For a notification concerning the IKE SA, the SPI Size MUST be zero and the field must be empty. (§3.10) | MUST | 3.10 | **positive:** `unit/verify` [`TestNotifyIKESAHasEmptySPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L633). **positive:** `unit/verify` [`TestRFC7296IKESANotifiesZeSendsCarryNoSPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_ikesa_notify_spi_test.go#L58). **negative:** `unit/verify` [`TestNotifyIKESAHasEmptySPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L639). **negative:** `unit/verify` [`TestRFC7296IKESANotifyWithAnSPISizeButNoSPIIsSentEmpty`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_ikesa_notify_spi_test.go#L82) |
| `RFC7296-3.10-4` | For notifications concerning Child SAs, this field MUST contain either (2) to indicate AH or (3) to indicate ESP. (§3.10) | MUST | 3.10 | **positive:** `unit/verify` [`TestNtfyChildSAProtocolIDIsAHOrESP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_notify_test.go#L9). **negative:** `unit/verify` [`TestNtfyChildSAProtocolIDIsAHOrESP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_notify_test.go#L14) |
| `RFC7296-3.10-5` | If the SPI field is empty, this field MUST be sent as zero and MUST be ignored on receipt. (§3.10) | MUST | 3.10 | **positive:** `unit/verify` [`TestNtfyEmptySPIProtocolIDIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_notify_test.go#L113). **positive:** `unit/verify` [`TestNtfyEmptySPISendsProtocolIDZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_notify_test.go#L60). **negative:** `unit/verify` [`TestNtfyEmptySPIProtocolIDIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_notify_test.go#L117). **negative:** `unit/verify` [`TestNtfyEmptySPISendsProtocolIDZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_notify_test.go#L65) |
| `RFC7296-3.11-1` | each SPI MUST be for the same protocol. Mixing of protocol identifiers MUST NOT be performed in the Delete payload. (§3.11) | MUST NOT | 3.11 | **positive:** `unit/verify` [`TestDeletePayloadSingleProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L680). **negative:** `unit/verify` [`TestDeletePayloadSingleProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L684) |
| `RFC7296-3.11-2` | SPI Size (1 octet) - Length in octets of the SPI as defined by the protocol ID. It MUST be zero for IKE (SPI is in message header) or four for AH and ESP. (§3.11) | MUST | 3.11 | **positive:** `unit/verify` [`TestDelWellFormedSPISizeIsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_test.go#L261). **positive:** `unit/verify` [`TestDeleteSPISizeByProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L729). **positive:** `unit/verify` [`TestRFC7296DeleteSPISizeFixedForItsProtocolIsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_spi_size_test.go#L71). **negative:** `unit/verify` [`TestDelMalformedSPISizeDrawsInvalidSyntax`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_test.go#L221). **negative:** `unit/verify` [`TestDeleteSPISizeByProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L733). **negative:** `unit/verify` [`TestRFC7296DeleteWrongSPISizeForItsProtocolIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_spi_size_test.go#L21) |
| `RFC7296-3.12-2` | Unfamiliar Vendor IDs MUST be ignored (§3.12) | MUST | 3.12 | **positive:** `unit/verify` [`TestVendorIDIgnoredButPreserved`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L766). **negative:** `unit/verify` [`TestVendorIDIgnoredButPreserved`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L774) |
| `RFC7296-3.12-3` | Writers of documents who wish to extend this protocol MUST define a Vendor ID payload to announce the ability to implement the extension in the document (§3.12) | MUST | 3.12 | **positive:** `unit/verify` [`TestVendorIDIgnoredButPreserved`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L770). **negative:** `unit/verify` [`TestVendorIDIgnoredButPreserved`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L776) |
| `RFC7296-3.12-4` | A Vendor ID payload MUST NOT change the interpretation of any information defined in this specification (i.e., the critical bit MUST be set to 0) (§3.12) | MUST NOT | 3.12 | **positive:** `unit/verify` [`TestVendorIDDoesNotChangeInterpretation`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_critical_bit_test.go#L256). **negative:** `unit/verify` [`TestVendorIDDoesNotChangeInterpretation`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_critical_bit_test.go#L265) |
| `RFC7296-3.14-2` | Senders MUST select a new unpredictable IV for every message (§3.14) | MUST | 3.14 | **positive:** `unit/verify` [`TestSKSelectsFreshIVPerMessage`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_encrypt_test.go#L144). **negative:** `unit/verify` [`TestSKSelectsFreshIVPerMessage`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_encrypt_test.go#L148) |
| `RFC7296-3.14-3` | Initialization Vector - For CBC mode ciphers, the length of the initialization vector (IV) is equal to the block length of the underlying encryption algorithm. Senders MUST select a new unpredictable IV for every message; recipients MUST accept any value. (§3.14) | MUST | 3.14 | **positive:** `unit/verify` [`TestSKAcceptsAnyIVOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_encrypt_test.go#L189). **negative:** `unit/verify` [`TestRFC7296RecipientAcceptsAnIVTheSenderShouldNotHaveChosen`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_iv_receive_test.go#L30) |
| `RFC7296-3.14-4` | Padding MAY contain any value chosen by the sender, and MUST have a length that makes the combination of the payloads, the Padding, and the Pad Length to be a multiple of the encryption block size (§3.14) | MUST | 3.14 | **positive:** `unit/verify` [`TestSKPaddingAlignsAndChecksumCoversCiphertext`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_encrypt_test.go#L246). **negative:** `unit/verify` [`TestSKPaddingAlignsAndChecksumCoversCiphertext`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_encrypt_test.go#L255) |
| `RFC7296-3.14-5` | the recipient MUST accept any length that results in proper alignment (§3.14) | MUST | 3.14 | **positive:** `unit/verify` [`TestSKAcceptsAnyAligningPadLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_encrypt_test.go#L329). **negative:** `unit/verify` [`TestSKAcceptsAnyAligningPadLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_encrypt_test.go#L333) |
| `RFC7296-3.14-6` | The checksum MUST be computed over the encrypted message (§3.14) | MUST | 3.14 | **positive:** `unit/verify` [`TestRFC7296ChecksumIsTheHMACOfTheEncryptedMessage`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_checksum_scope_test.go#L50). **positive:** `unit/verify` [`TestSKPaddingAlignsAndChecksumCoversCiphertext`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_encrypt_test.go#L250). **negative:** `unit/verify` [`TestRFC7296ChecksumOverThePlaintextIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_checksum_scope_test.go#L75). **negative:** `unit/verify` [`TestSKAcceptsAnyIVOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_encrypt_test.go#L193). **negative:** `unit/verify` [`TestSKPaddingAlignsAndChecksumCoversCiphertext`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_encrypt_test.go#L258) |
| `RFC7296-3.14-7` | Peers MUST NOT negotiate transforms for which no such specification exists (§3.14) | MUST NOT | 3.14 | **positive:** `unit/verify` [`TestPropUnspecifiedTransformRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L336). **negative:** `unit/verify` [`TestPropUnspecifiedTransformRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L332) |
| `RFC7296-5-2` | Though the security of negotiated Child SAs does not depend on the strength of the encryption and integrity protection negotiated in the IKE SA, implementations MUST NOT negotiate NONE as the IKE integrity protection algorithm or ENCR_NULL as the IKE encryption algorithm. (§5) | MUST NOT | 5 - Security considerations | **positive:** `unit/verify` [`TestIKENeverNegotiatesNullAlgorithms`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L300). **positive:** `unit/verify` [`TestRFC7296NegotiationRefusesNullIntegrityAndNullCipher`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_null_negotiation_test.go#L36). **negative:** `unit/verify` [`TestRFC7296NegotiationRefusesNullIntegrityAndNullCipher`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_null_negotiation_test.go#L31) |
| `RFC7296-5-3` | For this reason, a PRF whose output is less than 128 bits (e.g., 3DES-CBC) MUST NOT be used with this protocol. (§5) | MUST NOT | 5 - Security considerations | **positive:** `unit/verify` [`TestPrfFloorRefusesOutputBelow128Bits`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_prffloor_test.go#L18). **positive:** `unit/verify` [`TestPropPRFOutputBelow128BitsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L366). **negative:** `unit/verify` [`TestPrfFloorRefusesOutputBelow128Bits`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_prffloor_test.go#L14). **negative:** `unit/verify` [`TestPropPRFOutputBelow128BitsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L361) |
| `RFC7296-2.19-1` | Since the IKE_AUTH exchange creates an IKE SA and a Child SA, the IRAC MUST request the IRAS-controlled address (and optionally other information concerning the protected network) in the IKE_AUTH exchange (§2.19, §4) | MUST | 2.19 - Six MUST-level sentences | **positive:** `unit/verify` [`TestZeSendsNoConfigurationRequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L67). **negative:** `unit/verify` [`TestZeSendsNoConfigurationRequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L80) |
| `RFC7296-2.19-4` | CP(CFG_REQUEST) MUST contain at least an INTERNAL_ADDRESS attribute (either IPv4 or IPv6) but MAY contain any number of additional attributes the initiator wants returned in the response (§2.19) | MUST | 2.19 - Six MUST-level sentences | **positive:** `unit/verify` [`TestZeSendsNoConfigurationRequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L85). **negative:** `unit/verify` [`TestZeSendsNoConfigurationRequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L94) |
| `RFC7296-2.20-1` | An IKE implementation MAY decline to give out version information prior to authentication or even after authentication in case some implementation is known to have some security weakness. In that case, it MUST either return an empty string or no CP payload if CP is not supported. (§2.20) | MUST | 2.20 | **positive:** `unit/verify` [`TestRFC7296GrantedVersionRequestIsAnsweredEmpty`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_version_reply_test.go#L48). **positive:** `unit/verify` [`TestRFC7296InformationalVersionRequestDrawsNoCP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_version_informational_test.go#L63). **positive:** `unit/verify` [`TestRFC7296ResponderAnswersAVersionRequestWithNoCP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_version_test.go#L34). **positive:** `unit/verify` [`TestZeDeclinesApplicationVersion`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L133). **negative:** `unit/verify` [`TestRFC7296GrantedVersionRequestReflectsNoVersionString`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_version_reply_test.go#L76). **negative:** `unit/verify` [`TestRFC7296InformationalVersionRequestReflectsNoVersionString`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_version_informational_test.go#L78). **negative:** `unit/verify` [`TestZeDeclinesApplicationVersion`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L141) |
| `RFC7296-3.15.1-2` | An empty INTERNAL_IP4_NETMASK attribute can be included in a CFG_REQUEST to request this information (although the gateway can send the information even when not requested). Non-empty values for this attribute in a CFG_REQUEST do not make sense and thus MUST NOT be included. (§3.15.1) | MUST NOT | 3.15.1 | **positive:** `unit/verify` [`TestZeSendsNoConfigRequestNetmask`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L178). **negative:** `unit/verify` [`TestZeSendsNoConfigRequestNetmask`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L184) |
| `RFC7296-3.15.1-5` | The responder MUST return a Configuration payload if it accepted any of the configuration data, and the Configuration payload MUST contain the attributes that the responder accepted with zero-length data (§3.15.1) | MUST | 3.15.1 | **positive:** `unit/verify` [`TestCFGSetIsIgnoredAndDrawsNoCFGACK`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L266). **negative:** `unit/verify` [`TestCFGSetIsIgnoredAndDrawsNoCFGACK`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L274) |
| `RFC7296-3.15.1-6` | Those attributes that it did not accept MUST NOT be in the CFG_ACK Configuration payload (§3.15.1) | MUST NOT | 3.15.1 | **positive:** `unit/verify` [`TestCFGSetIsIgnoredAndDrawsNoCFGACK`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L279). **negative:** `unit/verify` [`TestCFGSetIsIgnoredAndDrawsNoCFGACK`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L283) |
| `RFC7296-3.15.1-7` | If no attributes were accepted, the responder MUST return either an empty CFG_ACK payload or a response message without a CFG_ACK payload (§3.15.1) | MUST | 3.15.1 | **positive:** `unit/verify` [`TestCFGSetIsIgnoredAndDrawsNoCFGACK`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L287). **negative:** `unit/verify` [`TestCFGSetIsIgnoredAndDrawsNoCFGACK`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L291) |
| `RFC7296-1.7-3` | Implementations that conform to this document MUST ignore proposals that have configuration attribute type 5, the old value for INTERNAL_ADDRESS_EXPIRY. (§1.7) | MUST | 1.7 - The change list against RFC 4306 | **positive:** `unit/verify` [`TestUnknownAttributesIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L493). **negative:** `unit/verify` [`TestOnlyUnrecognizedAttributesIsNoRequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L584) |
| `RFC7296-2.19-5` | The responder MUST NOT send a CFG_REPLY without having first received a CP(CFG_REQUEST) from the initiator, because we do not want the IRAS to perform an unnecessary configuration lookup if the IRAC cannot process the REPLY. (§2.19) | MUST NOT | 2.19 - Six MUST-level sentences | **positive:** `unit/verify` [`TestNoChildSAWithoutLeaseOnBoundPeer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L368). **negative:** `unit/verify` [`TestNoCPReplyWithoutRequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L456) |
| `RFC7296-2.19-6` | In the case where the IRAS's configuration requires that CP be used for a given identity IDi, but IRAC has failed to send a CP(CFG_REQUEST), IRAS MUST fail the request, and terminate the Child SA creation with a FAILED_CP_REQUIRED error. (§2.19) | MUST | 2.19 - Six MUST-level sentences | **positive:** `unit/verify` [`TestNoChildSAWithoutLeaseOnBoundPeer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L367). **negative:** `unit/verify` [`TestNoCPReplyWithoutRequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L457) |
| `RFC7296-2.19-7` | In all cases, the CP payload MUST be inserted before the SA payload. (§2.19) | MUST | 2.19 - Six MUST-level sentences | **positive:** `unit/verify` [`TestResponderCFGRequestLeasesFromBoundPool`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L167). **negative:** `unit/verify` [`TestCFGReplyInEAPFinalResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_eap_test.go#L124) |
| `RFC7296-2.19-8` | In variations of the protocol where there are multiple IKE_AUTH exchanges, the CP payloads MUST be inserted in the messages containing the SA payloads. (§2.19) | MUST | 2.19 - Six MUST-level sentences | **positive:** `unit/verify` [`TestCFGReplyInEAPFinalResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_eap_test.go#L125). **negative:** `unit/verify` [`TestCFGReplyInEAPFinalResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_eap_test.go#L126) |
| `RFC7296-3.15.1-8` | Only one netmask is allowed in the request and response messages (e.g., 255.255.255.0), and it MUST be used only with an INTERNAL_IP4_ADDRESS attribute. (§3.15.1) | MUST | 3.15.1 | **positive:** `unit/verify` [`TestNetmaskOnlyBesideIPv4Address`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L203). **negative:** `unit/verify` [`TestNetmaskOnlyBesideIPv4Address`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L204) |
| `RFC7296-3.15.1-9` | SUPPORTED_ATTRIBUTES - When used within a Request, this attribute MUST be zero-length and specifies a query to the responder to reply back with all of the attributes that it supports. (§3.15.1) | MUST | 3.15.1 | **positive:** `unit/verify` [`TestSupportedAttributesDerived`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L526). **negative:** `unit/verify` [`TestSupportedAttributesOnlyForZeroLengthQuery`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L556) |
| `RFC7296-3.15.1-10` | Unrecognized or unsupported attributes MUST be ignored in both requests and responses. (§3.15.1) | MUST | 3.15.1 | **positive:** `unit/verify` [`TestUnknownAttributesIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L492). **negative:** `unit/verify` [`TestOnlyUnrecognizedAttributesIsNoRequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L583) |
| `RFC7296-3.15.4-1` | If the responder encounters an error while attempting to assign an IP address to the initiator during the processing of a Configuration payload, it responds with an INTERNAL_ADDRESS_FAILURE notification. (§3.15.4) | MUST | 3.15.4 - Address assignment failures | **positive:** `unit/verify` [`TestNoChildSAWithoutLeaseOnBoundPeer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L369). **negative:** `unit/verify` [`TestFamilyFidelity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L420) |
| `RFC7296-4-6` | If an implementation supports responding to such requests, it MUST parse the CP payload of type CFG_REQUEST in the first message in the IKE_AUTH exchange and recognize a field of type INTERNAL_IP4_ADDRESS or INTERNAL_IP6_ADDRESS. (§4) | MUST | 4 - Conformance requirements | **positive:** `unit/verify` [`TestResponderCFGRequestLeasesFromBoundPool`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L168). **negative:** `unit/verify` [`TestNoChildSAWithoutLeaseOnBoundPeer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L370) |
| `RFC7296-4-7` | If it supports leasing an address of the appropriate type, it MUST return a CP payload of type CFG_REPLY containing an address of the requested type. (§4) | MUST | 4 - Conformance requirements | **positive:** `unit/verify` [`TestFamilyFidelity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L418). **negative:** `unit/verify` [`TestFamilyFidelity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L419) |
| `RFC7296-2.1-2` | they SHOULD be able to send, receive, and process messages that are up to 3000 octets long. (§2) | SHOULD | 2 - IKE protocol details and variations | **positive:** no positive test. **negative:** no negative test |
| `RFC7296-2.4-2` | If there has only been outgoing traffic on all of the SAs associated with an IKE SA, it is essential to confirm liveness of the other endpoint to avoid black holes.  If no cryptographically protected messages have been received on an IKE SA or any of its Child SAs recently, the system needs to perform a liveness check in order to prevent sending messages to a dead peer. (§2.4) | SHOULD | 2.4 | **positive:** `unit/verify` [`TestRFC7296LivenessCheckFollowsTheInterval`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dpd_arming_test.go#L47). **negative:** `unit/verify` [`TestRFC7296LivenessCheckWaitsForTheOutstandingProbe`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dpd_arming_test.go#L76) |
| `RFC7296-2.4-3` | Since IKE is designed to operate in spite of DoS attacks from the network, an endpoint MUST NOT conclude that the other endpoint has failed based on any routing information (e.g., ICMP messages) or IKE messages that arrive without cryptographic protection (e.g., Notify messages complaining about unknown SPIs). (§2.4) | MUST NOT | 2.4 | **positive:** `unit/verify` [`TestInitiatorAuthEndsOnAuthenticatedMalformedResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_response_test.go#L565). **positive:** `unit/verify` [`TestRFC7296ICMPUnreachableDoesNotFailTheSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_icmp_linux_test.go#L67). **positive:** `unit/verify` [`TestResponderAcceptsReinitAfterStaleSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_responder_test.go#L700). **positive:** `unit/verify` [`TestResponderEAPEndsOnAuthenticatedMalformedRound`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_handshake_test.go#L198). **positive:** `unit/verify` [`TestRteUnownedEstablishedSATrustsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_routing_test.go#L53). **negative:** `unit/verify` [`TestEstablishedSACountsUnprotectedMessage`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_response_test.go#L923). **negative:** `unit/verify` [`TestEstablishedSACountsUnprotectedOutOfWindowResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_response_test.go#L983). **negative:** `unit/verify` [`TestHeldSuccessorSurvivesUnprotectedMessage`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_response_test.go#L1047). **negative:** `unit/verify` [`TestInitiatorAuthSurvivesUnprotectedIKEAuthResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_response_test.go#L52). **negative:** `unit/verify` [`TestInitiatorEAPSurvivesUnprotectedIKEAuthResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_response_test.go#L125). **negative:** `unit/verify` [`TestInitiatorSecondAuthExchangeCountsUnprotectedResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_response_test.go#L507). **negative:** `unit/verify` [`TestMobikeRetransmitArmCountsUnprotectedMessage`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/mobike_test.go#L1951). **negative:** `unit/verify` [`TestRFC7296ICMPFromThePeerWhileWaitingFailsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_icmp_linux_test.go#L95). **negative:** `unit/verify` [`TestResponderAuthSurvivesUnprotectedIKEAuth`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_handshake_test.go#L160). **negative:** `unit/verify` [`TestResponderEAPSurvivesUnprotectedIKEAuth`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_handshake_test.go#L107). **negative:** `unit/verify` [`TestResponderKeepsOldSAOnUnauthenticatedInit`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_responder_test.go#L751). **negative:** `unit/verify` [`TestResponderSecondAuthRoundDropsUnprotectedRequestQuietly`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_handshake_test.go#L322). **negative:** `unit/verify` [`TestRteUnownedEstablishedSATrustsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_routing_test.go#L47). **negative:** `functional/verify` [`ike-auth-corrupt-response.ci`](https://github.com/ze-software/ze/blob/main/test/ipsec/ike-auth-corrupt-response.ci#L5). **negative:** `interop/nightly` [`checkInitiatorSurvivesUnprotectedAuthResponse`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/ipsec/unprotected_response.go#L114) |
| `RFC7296-2.4-4` | The INITIAL_CONTACT notification, if sent, MUST be in the first IKE_AUTH request or response, not as a separate exchange afterwards (§2.4) | MUST | 2.4 | **positive:** `unit/verify` [`TestInitiatorEmitsInitialContact`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_responder_test.go#L849). **negative:** `unit/verify` [`TestInitialContactAbsentFromRekey`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L365) |
| `RFC7296-2.8-3` | To reduce the probability of this happening, the timing of rekeying requests SHOULD be jittered (delayed by a random amount of time after the need for rekeying is noticed). (§2.8.1) | SHOULD | 2.8.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7296-3.4-2` | This Diffie-Hellman Group Num MUST match a Diffie-Hellman group specified in a proposal in the SA payload that is sent in the same message (§3.4) | MUST | 3.4 | **positive:** `unit/verify` [`TestKesaKEGroupOfferedIsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_kesa_test.go#L38). **negative:** `unit/verify` [`TestKesaKEGroupNotOfferedIsRejected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_kesa_test.go#L70). **negative:** `unit/verify` [`TestResInitiatorRejectsKEGroupOutsideTheAcceptedOffer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_residual_test.go#L332) |
| `RFC7296-3.4-3` | If none of the proposals in that SA payload specifies a Diffie-Hellman group, the KE payload MUST NOT be present (§3.4) | MUST NOT | 3.4 | **positive:** `unit/verify` [`TestKesaAbsentKEIsAlwaysAllowed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_kesa_test.go#L127). **negative:** `unit/verify` [`TestKesaKEWithoutDHProposalIsRejected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_kesa_test.go#L100) |
| `RFC7296-3.3.6-8` | If one of the proposals offered is for the Diffie-Hellman group of NONE, and the responder selects that Diffie-Hellman group, then it MUST ignore the initiator's KE payload and omit the KE payload from the response (§3.3.6) | MUST | 3.3.6 | **positive:** `unit/verify` [`TestResSelectedDHGroupNoneOmitsKEFromTheResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_residual_test.go#L416). **negative:** `unit/verify` [`TestResIKESANeverSelectsDHGroupNone`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_residual_test.go#L367) |
| `RFC7296-2.4-14` | This notification MUST NOT be sent by an entity that may be replicated (§2.4) | MUST NOT | 2.4 | **positive:** `unit/verify` [`TestResInitialContactSentByNonReplicableIdentity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_residual_test.go#L52). **negative:** `unit/verify` [`TestResInitialContactNotSentByReplicableIdentity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_residual_test.go#L77) |
| `RFC7296-2.8-8` | When the lifetime of a Security Association expires, the Security Association MUST NOT be used (§2.8) | MUST NOT | 2.8 | **positive:** `unit/verify` [`TestResRekeyLeadLeavesRoomBeforeHardExpiry`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_residual_test.go#L169). **positive:** `unit/verify` [`TestResUnexpiredSAIsUsed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_residual_test.go#L97). **negative:** `unit/verify` [`TestResExpiredSAIsNotUsed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_residual_test.go#L132) |
| `RFC7296-4-1` | If the responder rejects the CREATE_CHILD_SA request with a NO_ADDITIONAL_SAS notification, the implementation MUST be capable of instead deleting the old SA and creating a new one (§4) | MUST | 4 - Conformance requirements | **positive:** `unit/verify` [`TestResNoAdditionalSAsTriggersReestablish`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_residual_test.go#L260). **negative:** `unit/verify` [`TestResOtherRekeyFailuresDoNotReestablish`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_residual_test.go#L279) |
| `RFC7296-2.15-3` | It MUST also accept a hex encoding of the shared secret (§2.15) | MUST | 2.15 | **positive:** `unit/verify` [`TestPSKAcceptsHexEncoding`](https://github.com/ze-software/ze/blob/main/internal/component/ike/ipsec/rfc7296_test.go#L283). **negative:** `unit/verify` [`TestHexEncodingIsExplicitAndNeverGuessed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/ipsec/rfc7296_test.go#L328) |
| `RFC7296-3.3.4-4` | All implementations of IKEv2 MUST include a management facility that enables a user or system administrator to specify the suites that are acceptable for use with IKE (§3.3.4) | MUST | 3.3.4 | **positive:** `unit/verify` [`TestIKESuitePolicyIsOperatorSpecified`](https://github.com/ze-software/ze/blob/main/internal/component/ike/ipsec/rfc7296_test.go#L126). **negative:** `unit/verify` [`TestIKESuitePolicyRejectsAnUnhonourableSuite`](https://github.com/ze-software/ze/blob/main/internal/component/ike/ipsec/rfc7296_test.go#L198) |
| `RFC7296-3.5-2` | To assure maximum interoperability, implementations MUST be configurable to send at least one of ID_IPV4_ADDR, ID_FQDN, ID_RFC822_ADDR, or ID_KEY_ID (§3.5) | MUST | 3.5 | **positive:** `unit/verify` [`TestLocalIDTypeFollowsConfiguredIdentity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_identity_test.go#L40). **negative:** `unit/verify` [`TestLocalIDIsOperatorControlledNotDerived`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_identity_test.go#L93) |
| `RFC7296-3.5-3` | To assure maximum interoperability, implementations MUST be configurable to send at least one of ID_IPV4_ADDR, ID_FQDN, ID_RFC822_ADDR, or ID_KEY_ID, and MUST be configurable to accept all of these four types. (§3.5) | MUST | 3.5 | **positive:** `unit/verify` [`TestRemoteIDAcceptsEveryMandatoryType`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_identity_test.go#L133). **negative:** `unit/verify` [`TestRemoteIDRefusesTypesItCannotCompare`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_identity_test.go#L188) |
| `RFC7296-3.5-4` | IPv6-capable implementations MUST additionally be configurable to accept ID_IPV6_ADDR (§3.5) | MUST | 3.5 | **positive:** `unit/verify` [`TestRemoteIDAcceptsIPv6Identity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_identity_test.go#L217). **negative:** `unit/verify` [`TestIPv6IdentityLengthIsEnforced`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_identity_test.go#L256) |
| `RFC7296-3.6-1` | Implementations MUST be capable of being configured to send and accept up to four X.509 certificates in support of authentication (§3.6) | MUST | 3.6 | **positive:** `unit/verify` [`TestCcnCertificateCountReachesFourInBothDirections`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cert_chain_test.go#L230). **negative:** `unit/verify` [`TestCcnCertificateCountIsBoundedAndConfigurable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cert_chain_test.go#L293). **negative:** `unit/verify` [`TestCcnCertificateCountReachesFourInBothDirections`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cert_chain_test.go#L232). **negative:** `unit/verify` [`TestCcnOverlongChainKillsTheSAOnBothRoles`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cert_chain_test.go#L837). **negative:** `functional/verify` [`ipsec-certificate-count-range.ci`](https://github.com/ze-software/ze/blob/main/test/parse/ipsec-certificate-count-range.ci#L9) |
| `RFC7296-3.6-2` | and also MUST be capable of being configured to send and accept the two Hash and URL formats (with HTTP URLs). (§3.6) | MUST | 3.6 | **positive:** `unit/verify` [`TestChuBothHashAndURLFormatsAreConfigurable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cert_chain_test.go#L348). **positive:** `unit/verify` [`TestRFC7296ReceivedHashAndURLFormatsAreAcceptedWhenConfigured`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_hash_url_accept_test.go#L66). **negative:** `unit/verify` [`TestChuBothHashAndURLFormatsAreConfigurable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cert_chain_test.go#L350). **negative:** `unit/verify` [`TestChuHashAndURLIsOffByDefault`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cert_chain_test.go#L482). **positive:** `functional/verify` [`ipsec-hash-and-url-accepted.ci`](https://github.com/ze-software/ze/blob/main/test/parse/ipsec-hash-and-url-accepted.ci#L25) |
| `RFC7296-3.6-3` | Implementations MUST support the "http:" scheme for hash-and-URL lookup (§3.6, §1.7) | MUST | 3.6 | **positive:** `unit/verify` [`TestChuHashURLLookupCacheIsContentAddressed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cert_chain_test.go#L760). **positive:** `unit/verify` [`TestChuHashURLLookupUsesHTTPAndVerifiesTheHash`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cert_chain_test.go#L591). **negative:** `unit/verify` [`TestChuHashURLLookupRefusesEverythingOutsideTheBound`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cert_chain_test.go#L652). **negative:** `unit/verify` [`TestChuHashURLLookupUsesHTTPAndVerifiesTheHash`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cert_chain_test.go#L593) |
| `RFC7296-4-4` | For an implementation to be called conforming to this specification, it MUST be possible to configure it to accept the following: o  Public Key Infrastructure using X.509 (PKIX) Certificates containing and signed by RSA keys of size 1024 or 2048 bits, where the ID passed is any of ID_KEY_ID, ID_FQDN, ID_RFC822_ADDR, or ID_DER_ASN1_DN. o  Shared key authentication where the ID passed is any of ID_KEY_ID, ID_FQDN, or ID_RFC822_ADDR. (§4) | MUST | 4 - Conformance requirements | **positive:** `unit/verify` [`TestCfmConformanceConfigurationSetIsAcceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_conformance_test.go#L132). **negative:** `unit/verify` [`TestCfmConformanceConfigurationSetIsAcceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_conformance_test.go#L134). **negative:** `unit/verify` [`TestCfmConformanceSetDoesNotAcceptWhatItMustNot`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_conformance_test.go#L226). **positive:** `functional/verify` [`ipsec-hash-and-url-accepted.ci`](https://github.com/ze-software/ze/blob/main/test/parse/ipsec-hash-and-url-accepted.ci#L28). **negative:** `functional/verify` [`ipsec-remote-id-type-enum.ci`](https://github.com/ze-software/ze/blob/main/test/parse/ipsec-remote-id-type-enum.ci#L14) |
| `RFC7296-4-5` | Every implementation MUST be capable of doing four-message IKE_SA_INIT and IKE_AUTH exchanges establishing two SAs (one for IKE, one for ESP or AH) (§4) | MUST | 4 - Conformance requirements | **positive:** `unit/verify` [`TestResponderHandshakePSKEndToEnd`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_responder_test.go#L365). **negative:** `unit/verify` [`TestFourmFirstPairEstablishesNeitherSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_fourmessage_test.go#L26) |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC7296-2.8.3-1`](#rfc7296-2.8.3-1) Rekeying the IKE SA establishes new keys for the IKE SA and resets the Message ID counters, but it does not authenticate the parties again (no AUTH or EAP payloads are involved). (§2.8.3) | {gap}, no test | gap in proof: internal/component/ike/engine/rekey.go::initiateIKERekey meets it, because the CREATE_CHILD_SA request that rekeys the IKE SA carries only SA, Nonce and KE payloads; no tagged test asserts that an IKE SA rekey carries no AUTH or EAP payload |
| [`RFC7296-2.8.3-2`](#rfc7296-2.8.3-2) Reauthentication is done by creating a new IKE SA from scratch (using IKE_SA_INIT/IKE_AUTH exchanges, without any REKEY_SA Notify payloads), creating new Child SAs within the new IKE SA (without REKEY_SA Notify payloads), and finally deleting the old IKE SA (which deletes the old Child SAs as well). (§2.8.3) | {gap}, no test | gap in proof: internal/component/ike/engine/reauth_receive.go::adoptPeerStartedSuccessor meets it on the side that receives a reauthentication, because it adopts the IKE SA the gateway created from scratch only once its Child SA is installed and then retires the old IKE SA; no tagged test asserts the sequence |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC7296-1.2-1`](#rfc7296-1.2-1)

The first pair of messages (IKE_SA_INIT) negotiate cryptographic algorithms, exchange nonces, and do a Diffie-Hellman exchange [DH]. The second pair of messages (IKE_AUTH) authenticate the previous messages, exchange identities and certificates, and establish the first Child SA. Parts of these messages are encrypted and integrity protected with keys established through the IKE_SA_INIT exchange, so the identities are hidden from eavesdroppers and all fields in all the messages are authenticated. (§1.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-29 (independent auditor) after 50c39f6538. RFC 7296 Section 1.2. TestRFC7296InitialExchangesCarryWhatSection12Names (unchanged) follows all four X.509 messages: the accepted proposal is one offered, nonces and KE values are held crosswise, SK_d matches, IKE_AUTH carries ID, CERT, AUTH, an ESP SA and TSi/TSr each way, and both ends establish. 'authenticate the previous messages': TestRFC7296TamperedIKESAInitFailsIKEAuth flips one octet of the stored IKE_SA_INIT, in PSK and X.509, and that side does not establish. Encryption: TestInitialExchangeEncryptionBoundary now reads the IKE_AUTH request before delivery and requires a 37-octet identity absent from its octets and present once decrypted, so a request that left it readable goes red for that reason. Its negative requires SA, KE and Nonce readable in IKE_SA_INIT with no SK payload. Limits: the readable-identity search covers the initiator's request only, over PSK; the responder's IDr is shown inside SK by the X.509 unit. Receiver-side MAC verification is its own row, RFC7296-1.2-3.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7296TamperedIKESAInitFailsIKEAuth`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_initial_exchanges_test.go#L190) | unit/verify | mutant, verified |
| negative | [`TestInitialExchangeEncryptionBoundary`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L37) | unit/verify | mutant, verified |
| positive | [`TestRFC7296InitialExchangesCarryWhatSection12Names`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_initial_exchanges_test.go#L81) | unit/verify | mutant, verified |
| positive | [`TestInitialExchangeEncryptionBoundary`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L33) | unit/verify | mutant, verified |

### [`RFC7296-2.6-1`](#rfc7296-2.6-1)

The initial two eight-octet fields in the header, called the "IKE SPIs", are used as a connection identifier at the beginning of IKE packets. (§2.6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent rejudgment 2027-01-02 by reading the tree, no test and no break run by the auditor. RFC 7296 Section 2.6: 'The initial two eight-octet fields in the header, called the "IKE SPIs", are used as a connection identifier at the beginning of IKE packets.' Both receive loops now call SATable.lookupDatagram. It sends every message but a request to start an IKE SA to lookupInbound, whose text is unchanged: two SAs with one initiator SPI are each reached by their own pair, an IKE_SA_INIT response reaches the half-open SA, and a pair with one wrong half reaches none, in the unit tests and through the real receive loops. A request to start an IKE SA has no responder SPI, so its pair does not name one SA. lookupSAInitRequest therefore requires the initiator SPI and the octets of the stored request, which Section 2.1 asks for: 'It is not sufficient to use the initiator's SPI and/or IP address to differentiate between these three cases'. The changed positive test reads that case through lookupDatagram, and its other assertions are the ones it had. Its record was taken again on lookupInbound, so it does not break the lookup by octets. The tests of RFC7296-2.1-3 send another nonce under the same SPI, and hold that part. The header tags are unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7296MismatchedResponderSPIReachesNoSAThroughTheReceiveLoops`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_spi_pair_dispatch_test.go#L43) | unit/verify | mutant, verified |
| negative | [`TestRFC7296UnknownIKESPIPairMapsToNoSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_spi_pair_identifier_test.go#L81) | unit/verify | mutant, verified |
| negative | [`TestDecodeTruncatedHeader`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_header_test.go#L75) | unit/verify | mutant, verified |
| positive | [`TestRFC7296MismatchedResponderSPIReachesNoSAThroughTheReceiveLoops`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_spi_pair_dispatch_test.go#L48) | unit/verify | mutant, verified |
| positive | [`TestRFC7296IKESPIPairIdentifiesTheIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_spi_pair_identifier_test.go#L51) | unit/verify | mutant, verified |
| positive | [`TestHeaderRoundtrip`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_header_test.go#L9) | unit/verify | mutant, verified |

### [`RFC7296-2.7-1`](#rfc7296-2.7-1)

The responder MUST accept a single proposal or reject them all and return an error. The error is given in a notification of type NO_PROPOSAL_CHOSEN. Each IPsec protocol proposal contains one or more transforms. Each transform contains a Transform Type. The accepted cryptographic suite MUST contain exactly one transform of each type included in the proposal. (§2.7)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/le/interoplab/ipsec/checkers.go::checkESNBothOffered, internal/le/interoplab/ipsec/checkers.go::checkESNExtendedOnlyRefused moved. Re-judged 2026-12-30 by reading, after 8f1fdef1cb added TestRFC7296AnswerCarriesEachTypeOfferedAsNone; no break was observed by this judge. Exactly one transform of each offered type: the new test compares the complete transform list, the proposal count and the Proposal Num of the ESP answer, for seven offers, on IKE_AUTH, a new Child SA and a Child SA rekey. Its negative half is a true boundary: a type the proposal leaves out is not answered, so an answer that always adds NONE fails as surely as one that never does. TestEsnResponderAnswersOnlyAValueTheOfferCarried holds the ESN type and maps its refusal to NO_PROPOSAL_CHOSEN. Accept one proposal or reject all: TestProposalNegotiationFirstMatch selects proposal 2 of 3, TestProposalNegotiationNoMatch gets ErrNoProposalChosen. Interop: checkESNExtendedOnlyRefused and checkESNBothOffered drive a strongSwan peer. Limitations: (1) no tagged unit reads the IKE SA answer (chosenIKEProposalToWire); strongSwan accepting it in checkESNBothOffered is the only tagged witness, and TestIKEAnswerCarriesOfferedIntegrityNone, which reads its integrity transform, is untagged. (2) The NO_PROPOSAL_CHOSEN notify is checked as a mapping and in ze's log, not in octets a peer received. (3) TestProposalNegotiationFirstMatch asserts the number and the encryption, not the PRF, integrity or group its claim names. (4) Only the two crypto tests carry discrimination records; the ESN, NONE and interop tags have none and were judged by reading.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestProposalNegotiationNoMatch`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_negotiation_test.go#L63) | unit/verify | mutant, verified |
| negative | [`TestEsnResponderAnswersOnlyAValueTheOfferCarried`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_esn_test.go#L88) | unit/verify | not verified |
| negative | [`TestRFC7296AnswerCarriesEachTypeOfferedAsNone`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_none_answer_test.go#L137) | unit/verify | not verified |
| negative | [`checkESNExtendedOnlyRefused`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/ipsec/checkers.go#L1602) | interop/nightly | not verified |
| positive | [`TestProposalNegotiationFirstMatch`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_negotiation_test.go#L8) | unit/verify | mutant, verified |
| positive | [`TestEsnResponderAnswersOnlyAValueTheOfferCarried`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_esn_test.go#L96) | unit/verify | not verified |
| positive | [`TestRFC7296AnswerCarriesEachTypeOfferedAsNone`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_none_answer_test.go#L134) | unit/verify | not verified |
| positive | [`checkESNBothOffered`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/ipsec/checkers.go#L1633) | interop/nightly | not verified |

### [`RFC7296-3.3-1`](#rfc7296-3.3-1)

If an initiator wants to propose both combined- mode ciphers and normal ciphers, it must include two proposals: one will have all the combined-mode ciphers, and the other will have all the normal ciphers with the integrity algorithms. (§3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-10 (independent closure auditor, spec-ipsec-esp-offer-requires-esn) after affa3d8684 and da3ff616f6. Section 3.3 (rfc/full/rfc7296.txt): "If an initiator wants to propose both combined- mode ciphers and normal ciphers, it must include two proposals". Both receive-side units changed only by adding espESNTransform() (Type 5, ID 0), judge-approved in affa3d8684. Without it espProposalMatches now refuses every offer at the mandatory-type mask, which would leave TestAeadMixInOneProposalIsRefused passing for the wrong reason and TestAeadAloneInItsOwnProposalIsAccepted red. With it the mixed offer passes the mask, encryption and ESN checks and differs from the accepted explicitNone offer only by the INTEG id, so the refusal is again isolated to the AEAD-with-integrity rule (question 3), and the two positives (absent INTEG, INTEG NONE) still rule out a refuse-every-AEAD comparison. The send-side TestESPProposalsNeverMixAEADClass is unchanged. Negative revert record re-recorded over the changed unit. Retain enforced. Prior judgement: Re-judged 2026-09-30 after R30 D-8 (lookups return errors). The sentence (Section 3.3, rfc/full/rfc7296.txt:4308) obliges an initiator offering both classes to use two proposals. Send side: TestESPProposalsNeverMixAEADClass builds a group holding an AEAD and a non-AEAD proposal through the offer builder (now wireESPOffer via the test-only one-value wrapper) and asserts two proposals, AEAD with one ENCR and no INTEG, non-AEAD with one ENCR and one INTEG; a merge or an INTEG beside the AEAD cipher goes red. ipsec.ESPProposal holds one cipher, so the send-side negative is inexpressible (single-polarity positive on that side). Receive side: TestAeadMixInOneProposalIsRefused (negative) feeds espProposalMatches one proposal with the AEAD cipher plus a real INTEG and asserts refusal; TestAeadAloneInItsOwnProposalIsAccepted (positive, absent INTEG and explicit NONE) rules out a comparison that refuses every AEAD proposal. The edit to the negative is mechanical: lookupIntegrity now returns (T, error) and the test fails on the error; assertions and fixture unchanged. Records: negative revert on responder.go::espProposalMatches, observed red. The two positives carry no record (tags predate the record ratchet).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestAeadMixInOneProposalIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_aead_mix_test.go#L35) | unit/verify | mutant, verified |
| positive | [`TestAeadAloneInItsOwnProposalIsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_aead_mix_test.go#L68) | unit/verify | not verified |
| positive | [`TestESPProposalsNeverMixAEADClass`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L207) | unit/verify | not verified |

### [`RFC7296-3.3-2`](#rfc7296-3.3-2)

Combined-mode ciphers include both integrity and encryption in a single encryption algorithm, and MUST either offer no integrity algorithm or a single integrity algorithm of "NONE" (§3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. AEAD ESP proposal built with no INTEG transform, non-AEAD keeps it (TestESPWireProposalAEADIntegNone)

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestESPWireProposalAEADIntegNone`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L186) | unit/verify | mutant, verified |
| positive | [`TestESPWireProposalAEADIntegNone`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L183) | unit/verify | mutant, verified |

### [`RFC7296-3.3.2-1`](#rfc7296-3.3.2-1)

An SA payload proposing the establishment of an SA has the following mandatory and optional Transform Types. A compliant implementation MUST understand all mandatory and optional types for each protocol it supports (though it need not accept proposals with unacceptable suites). A proposal MAY omit the optional types if the only value for them it will accept is NONE. Protocol Mandatory Types Optional Types --------------------------------------------------- IKE ENCR, PRF, INTEG*, D-H (§3.3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Row quotes the Section 3.3.3 span: the understand-all-types sentence and the IKE line (ENCR, PRF, INTEG*, D-H). IKE line through the responder's selection (wireProposalsToIKE + crypto.NegotiateIKE): a complete proposal is chosen and an AES-GCM proposal without INTEG is chosen with integrity NONE (TestRFC7296PeerIKEProposalWithTheMandatoryTypesIsAccepted); proposals missing ENCR or INTEG draw ErrProposalIncomplete and one missing D-H draws ErrDHGroupNone (TestRFC7296PeerIKEProposalMissingAMandatoryTypeIsRefused); missing PRF draws ErrNoProposalChosen (TestIKEWireProposalHasAllTransforms). TestResponderRequiresKEForDH proves the KE payload, a neighbour. Re-judged 2026-09-30 (leftovers): the weak finding (understand-every-type clause unproven under this id) is closed by tagging TestTftUnknownTransformTypeMakesProposalUnacceptable: positive, a wire IKE proposal of ENCR, PRF, INTEG and D-H is converted and accepted, so every IKE-line type is understood (an ununderstood one would mark the proposal unacceptable); negative, the same proposal plus an unassigned type 6 or an ESN transform is refused with ErrNoProposalChosen, which shows the understood predicate is what admits the four. Re-judged 2026-12-27: TestResponderRefusesIKESAProposalWithESN adds a full handleSAInitRequest UDP loopback negative test for Transform Type 5 (ESN IDs 0 and 1) in an otherwise valid IKE_SA_INIT offer, asserting exact StateDead, single NotifyNoProposalChosen, and ErrTransformTypeNotUnderstood in logs against an unmodified clean-control (Proposal 1 accepted). Its recorded mutant break on TransformTypeUnderstoodIKE (line 108: transformTypeUnderstood(protoIKE, tt) -> true) specifically simulates accepting/ignoring ESN in IKE while leaving valid IKE offers green. Prior records on TransformTypeUnderstoodIKE, ikeProposalComplete, negotiateIKE, and handleSAInitRequest remain present.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestResponderRefusesIKESAProposalWithESN`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go#L53) | unit/verify | mutant, verified |
| negative | [`TestRFC7296PeerIKEProposalMissingAMandatoryTypeIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_proposal_mandatory_test.go#L82) | unit/verify | mutant, verified |
| negative | [`TestIKEWireProposalHasAllTransforms`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L233) | unit/verify | mutant, verified |
| negative | [`TestResponderRequiresKEForDH`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L264) | unit/verify | mutant, verified |
| negative | [`TestTftUnknownTransformTypeMakesProposalUnacceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transformtype_test.go#L43) | unit/verify | mutant, verified |
| positive | [`TestRFC7296PeerIKEProposalWithTheMandatoryTypesIsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_proposal_mandatory_test.go#L46) | unit/verify | mutant, verified |
| positive | [`TestIKEWireProposalHasAllTransforms`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L230) | unit/verify | mutant, verified |
| positive | [`TestResponderRequiresKEForDH`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L261) | unit/verify | mutant, verified |
| positive | [`TestTftUnknownTransformTypeMakesProposalUnacceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transformtype_test.go#L42) | unit/verify | mutant, verified |

### [`RFC7296-1.3.3-1`](#rfc7296-1.3.3-1)

The KEi payload MUST be included. (§1.3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-12 (independent auditor). SHIFTED by 6e063fb498 (tests: give ten assert-nothing tests a real assertion), whose hunks sit in untagged sibling tests and the import block. The tagged unit is byte-identical (gate-verified) and no helper it calls changed. Verdict stands. initiateIKERekey emits KEi (TestRespondIKERekey) and respondIKERekey refuses a rekey without KE naming KEi; test comment still cites Section 1.3.3 where the sentence is 1.3.2

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRespondIKERekeyRejectsMissingKE`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L158) | unit/verify | mutant, verified |
| positive | [`TestRespondIKERekey`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_responder_test.go#L285) | unit/verify | mutant, verified |

### [`RFC7296-1.3.3-2`](#rfc7296-1.3.3-2)

The REKEY_SA notification MUST be included in a CREATE_CHILD_SA exchange if the purpose of the exchange is to replace an existing ESP or AH SA (§1.3.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRksaChildRekeyCarriesTheRekeySANotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekeysa_test.go#L46) | unit/verify | mutant, verified |
| positive | [`TestRksaChildRekeyCarriesTheRekeySANotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekeysa_test.go#L40) | unit/verify | mutant, verified |

### [`RFC7296-1.3.3-3`](#rfc7296-1.3.3-3)

The initiator sends SA offer(s) in the SA payload, a nonce in the Ni payload, optionally a Diffie-Hellman value in the KEi payload, and the proposed Traffic Selectors for the proposed Child SA in the TSi and TSr payloads. (§1.3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Positive: TestRFC7296ChildRekeyRequestCarriesTheOfferNonceAndSelectors decrypts ze's initiateChildRekey request at the peer: exactly one SA, one Ni, one TSi and one TSr with selectors, KEi present with pfs enable and absent with pfs disable (the optional clause both ways). Negative (receive side): TestRFC7296ChildRekeyRequestMissingAPayloadIsRefused removes SA, Ni, TSi or TSr one at a time from a peer request: each refused with errMalformedRequest and INVALID_SYNTAX, nothing installed; the complete request is answered. TestRekeyWithoutTrafficSelectorsIsRefused (moved from 2.9-1) adds the no-TS request refusal and its answered twin.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRekeyWithoutTrafficSelectorsIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_collision_test.go#L338) | unit/verify | mutant, verified |
| negative | [`TestRFC7296ChildRekeyRequestMissingAPayloadIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_payloads_test.go#L96) | unit/verify | mutant, verified |
| positive | [`TestRekeyWithoutTrafficSelectorsIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_collision_test.go#L344) | unit/verify | mutant, verified |
| positive | [`TestRFC7296ChildRekeyRequestCarriesTheOfferNonceAndSelectors`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_payloads_test.go#L57) | unit/verify | mutant, verified |

### [`RFC7296-1.3.3-4`](#rfc7296-1.3.3-4)

The Traffic Selectors for traffic to be sent on that SA are specified in the TS payloads in the response, which may be a subset of what the initiator of the Child SA proposed. (§1.3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC7296ChildRekeyResponseCarriesTheSelectorsAndMayNarrow: ze's respondChildRekey response announces TSi/TSr equal to the installed scope, and ze as rekey initiator installs an answer narrowed to 10.1.0.0/25 from a /24 proposal (the may-be-a-subset clause). TestChildRekeyAnswerWithoutTrafficSelectorsIsRefused (moved from 2.9-1): a response without TS payloads is refused and installs nothing, the same fixture with both payloads installs their scope.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestChildRekeyAnswerWithoutTrafficSelectorsIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_initiator_answer_test.go#L282) | unit/verify | mutant, verified |
| positive | [`TestChildRekeyAnswerWithoutTrafficSelectorsIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_initiator_answer_test.go#L287) | unit/verify | mutant, verified |
| positive | [`TestRFC7296ChildRekeyResponseCarriesTheSelectorsAndMayNarrow`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_payloads_test.go#L157) | unit/verify | mutant, verified |

### [`RFC7296-2.9-1`](#rfc7296-2.9-1)

When the responder chooses a subset of the traffic proposed by the initiator, it narrows the Traffic Selectors to some subset of the initiator's proposal (provided the set does not become the null set). (§2.9)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-26 against HEAD c8584247bb (independent judge, clean clone). Upgraded from weak. Section 2.9: "When the responder chooses a subset of the traffic proposed by the initiator, it narrows the Traffic Selectors to some subset of the initiator's proposal (provided the set does not become the null set)." The defect the weak verdict recorded is fixed at the producer by a8797fd0c2: substituteVirtualIP keeps a proposed TSi only when leaseHostIn finds the lease host inside it (containsNet, family read from the mask length) and narrows it to that host with its port and protocol kept, drops every other selector, and answers TS_UNACCEPTABLE when none is left, before narrowSelectors, floorWithinProposal and the floor check run, so the policy match and the rekey floor judge only selectors the proposal covers. Every answered selector is therefore a subset of a proposed one on the pool-bound path as on the policy path. New tagged carrier TestRFC7296VirtualIPAnsweredOnlyInsideTheProposal drives narrowChildSelectors for a leased responder: 0.0.0.0/0 and the pool /29 are answered exactly lease/32 <-> 0.0.0.0/0, fresh and on a rekey over that scope; 192.0.2.50/32 and an IPv4-mapped IPv6 range draw errTSUnacceptable with no recorded pair, fresh and with floor lease/32 <-> 0.0.0.0/0 (the exact scenario of the earlier overlay probe). Its records (leaseHostIn containsNet -> true / -> false) were observed red; the other-host case is the containment discriminator, the mapped case refuses for lack of an IPv6 lease. TestCreateChildUsesLease and TestRemoteSelectorIsLease, which encoded the widening, now assert TS_UNACCEPTABLE for a proposal outside the lease. Policy-path carriers unchanged and still assert the subset rule (TestResponderNarrowsBothSelectorsToPolicy, TestTSUnacceptableIsSentWhenNothingIsAcceptable, TestRFC7296RekeyFloorIsAnsweredOnlyInsideTheProposal, TestRFC7296ResponderAnswersOnlyCombinationsItChose, TestChildRekeyInitiatorInstallsTheAnsweredSelectors). All PASS at HEAD (./le job run, scoped -run). ./le rfc discriminate id RFC7296-2.9-1: eight records, none stale; four carriers' claims remain unproven by record and were judged by reading.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestChildRekeyInitiatorInstallsTheAnsweredSelectors`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_initiator_answer_test.go#L127) | unit/verify | not verified |
| negative | [`TestRFC7296RekeyFloorIsAnsweredOnlyInsideTheProposal`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_floor_scope_test.go#L25) | unit/verify | mutant, verified |
| negative | [`TestResponderNarrowsBothSelectorsToPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L649) | unit/verify | mutant, verified |
| negative | [`TestTSUnacceptableIsSentWhenNothingIsAcceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L77) | unit/verify | not verified |
| negative | [`TestRFC7296ResponderAnswersOnlyCombinationsItChose`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_ts_combinations_test.go#L138) | unit/verify | mutant, verified |
| negative | [`TestRFC7296VirtualIPAnsweredOnlyInsideTheProposal`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_virtual_ip_subset_test.go#L56) | unit/verify | mutant, verified |
| positive | [`TestChildRekeyInitiatorInstallsTheAnsweredSelectors`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_initiator_answer_test.go#L120) | unit/verify | not verified |
| positive | [`TestRFC7296RekeyFloorIsAnsweredOnlyInsideTheProposal`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_floor_scope_test.go#L24) | unit/verify | mutant, verified |
| positive | [`TestResponderNarrowsBothSelectorsToPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L620) | unit/verify | mutant, verified |
| positive | [`TestTSUnacceptableIsSentWhenNothingIsAcceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L61) | unit/verify | not verified |
| positive | [`TestRFC7296ResponderAnswersOnlyCombinationsItChose`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_ts_combinations_test.go#L123) | unit/verify | mutant, verified |
| positive | [`TestRFC7296VirtualIPAnsweredOnlyInsideTheProposal`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_virtual_ip_subset_test.go#L55) | unit/verify | mutant, verified |

### [`RFC7296-2.9-2`](#rfc7296-2.9-2)

If the responder's policy allows it to accept the first selector of TSi and TSr, then the responder MUST narrow the Traffic Selectors to a subset that includes the initiator's first choices (§2.9)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-26 against HEAD c8584247bb (independent judge, clean clone, after a8797fd0c2). Section 2.9: "If the responder's policy allows it to accept the first selector of TSi and TSr, then the responder MUST narrow the Traffic Selectors to a subset that includes the initiator's first choices." substituteVirtualIP now drops a proposed TSi that does not contain the lease rather than replacing it, and walks the proposal in order, so the substituted list keeps proposal order. For a pool-bound peer the policy can accept TSi[0] only when TSi[0] contains the lease; then the substituted TSi[0] is the lease host with TSi[0]'s port and protocol and stays first, and narrowSelectors (unchanged) leads the answer with the (proposedI[0], proposedR[0]) intersections. When TSi[0] does not contain the lease the bullet's condition is false and the drop is the third bullet's acceptable subset. Tagged carriers TestNarrowingIncludesFirstChoice (both halves check got[0]), TestAuthResponsePayloadsCarryTheNarrowedSelectors, TestRFC7296TransportResponderNarrowsToFirstPair and TestPeerInitiatedRekeyIsNarrowedInTheExchangeOrientation PASS at HEAD. ./le rfc discriminate id RFC7296-2.9-2: one record (oneTransportPair), none stale, four claims unproven, judged by reading. Observation, verdict-neutral: no carrier of this row drives a pool-bound peer, so a reorder inside substituteVirtualIP would go unseen here; the order is preserved by construction (one in-order append loop). Verdict stands.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNarrowingIncludesFirstChoice`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L144) | unit/verify | not verified |
| positive | [`TestPeerInitiatedRekeyIsNarrowedInTheExchangeOrientation`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_orientation_test.go#L133) | unit/verify | not verified |
| positive | [`TestRFC7296TransportResponderNarrowsToFirstPair`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_one_pair_test.go#L43) | unit/verify | mutant, verified |
| positive | [`TestAuthResponsePayloadsCarryTheNarrowedSelectors`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L468) | unit/verify | not verified |
| positive | [`TestNarrowingIncludesFirstChoice`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L99) | unit/verify | not verified |

### [`RFC7296-2.9.2-1`](#rfc7296-2.9.2-1)

Thus, the new SA MUST NOT have narrower selectors than the original (§2.9.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestChildRekeyAnswerBelowTheScopeInUseIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_initiator_answer_test.go#L209) | unit/verify | not verified |
| negative | [`TestRekeyFloorIsNotNarrowed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L238) | unit/verify | mutant, verified |
| positive | [`TestChildRekeyAnswerBelowTheScopeInUseIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_initiator_answer_test.go#L198) | unit/verify | not verified |
| positive | [`TestRekeyAnswerMatchesTheInstalledSelectors`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_orientation_test.go#L322) | unit/verify | not verified |
| positive | [`TestRekeyFloorIsNotNarrowed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L223) | unit/verify | mutant, verified |

### [`RFC7296-2.9.2-2`](#rfc7296-2.9.2-2)

The responder MUST NOT narrow down the Traffic Selectors narrower than the scope currently in use (§2.9.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestChildRekeyAnswerBelowTheScopeInUseIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_initiator_answer_test.go#L213) | unit/verify | not verified |
| negative | [`TestRekeyProposalBelowTheFloorIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_orientation_test.go#L384) | unit/verify | not verified |
| negative | [`TestRekeyFloorIsNotNarrowed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L266) | unit/verify | mutant, verified |
| positive | [`TestChildRekeyAnswerBelowTheScopeInUseIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_initiator_answer_test.go#L203) | unit/verify | not verified |
| positive | [`TestRekeyProposalBelowTheFloorIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_orientation_test.go#L378) | unit/verify | not verified |
| positive | [`TestRekeyFloorIsNotNarrowed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L252) | unit/verify | mutant, verified |

### [`RFC7296-1.3.1-1`](#rfc7296-1.3.1-1)

If the request is accepted, the response MUST also include a notification of type USE_TRANSPORT_MODE (§1.3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestUseTransportModeNotifyIsEchoedOnlyWhenAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L273) | unit/verify | mutant, verified |
| positive | [`TestUseTransportModeNotifyIsEchoedOnlyWhenAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L261) | unit/verify | mutant, verified |

### [`RFC7296-1.3.1-2`](#rfc7296-1.3.1-2)

If the responder declines the request, the Child SA will be established in tunnel mode. If this is unacceptable to the initiator, the initiator MUST delete the SA (§1.3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestTransportRequiredDeletesTheSAOnDecline`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L319) | unit/verify | mutant, verified |
| positive | [`TestChildlessInitiatorDeletesDeclinedTransportChildSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_create_child_transport_test.go#L85) | unit/verify | mutant, verified |
| positive | [`TestTransportRequiredDeletesTheSAOnDecline`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L303) | unit/verify | mutant, verified |

### [`RFC7296-2.23.1-1`](#rfc7296-2.23.1-1)

For transport mode, it MUST use exactly one IP address in the TSi and TSr payloads (§2.23.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-27 (independent judge, after 5935713168). RFC 7296 Section 2.23.1: "For transport mode, it MUST use exactly one IP address in the TSi and TSr payloads." and "It can have multiple Traffic Selectors if it has, for example, multiple port ranges that it wants to negotiate, but all TSi entries must use the IP1-IP1 range as the IP addresses, and all TSr entries must have the IPN2-IPN2 range as IP addresses." 5935713168 moved the floor/ceiling/one-pair doc comment from the IKE_AUTH wrapper narrowChildSelectors onto narrowChildSelectorsIn and renamed recordInitiatorSelectors to recordInitiatorSelectorsIn in two comments; the code of narrowChildSelectorsIn is unchanged (substitution, policy match, then for mode == modeTransport keepSingleAddress refusing an empty result with errTSUnacceptable and oneTransportPair), and the wrapper still passes decidedChildMode(sa). keepSingleAddress, oneTransportPair and transportSelectorPairs are unchanged, and no tagged unit changed. Initiator: transportSelectorPairs builds every proposed selector from the IKE SA's two observed addresses while ports and protocols survive, and TestTransportModeUsesExactlyOneAddress sweeps every TSi/TSr entry for start == end and requires the two port selectors to survive (the permitted multi-selector clause; its verified mutant record cuts transportSelectorPairs to one configured pair). Responder: the /16 refusal in that unit, reached through decideResponderTransportMode with a Fatal setup guard, discriminates the gate: commenting out keepSingleAddress in narrowChildSelectorsIn turns that unit red ("a transport-mode exchange accepted a /16 selector"), observed again this audit at 405f0fe639. TestResponderAnswersTheIKESAAddressesBehindANAT answers exactly one selector each, one address each, substituted to the observed addresses; its two revert records on substituteResponderSelectors verify. TestTransportChildRekeyAfterIKERekeyHoldsOneAddress is the positive half only, as tagged: a transport Child SA rekeyed after an IKE SA rekey answers one address in TSi and TSr and installs the one host pair in transport mode (verified mutant record on the rekey mode decision in respondChildRekey); under the keepSingleAddress mutant it stays green, observed this audit, because the Section 2.9.2 floor narrows a /24 to the retired host pair first, so no rekey-path negative of the gate exists and none is claimed. The new TestTransportChildRekeyAfterIKERekeyThroughSession (untagged) and TestChildRekeyWithoutTransportNotifyBehindNATIsRefused (Section 2.9.2 floor, AC-5) carry no 2.23.1-1 tag and are not counted. All tagged units PASS at 405f0fe639. Pre-existing labeling note, unchanged: the negative tag in TestTransportModeUsesExactlyOneAddress guards the permitted multi-selector clause rather than a violating input; the violating-input negatives are the /16 refusal in the same unit and the NAT responder's substituted answer.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestResponderAnswersTheIKESAAddressesBehindANAT`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_nat_test.go#L117) | unit/verify | mutant, verified |
| negative | [`TestTransportModeUsesExactlyOneAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L134) | unit/verify | mutant, verified |
| positive | [`TestTransportChildRekeyAfterIKERekeyHoldsOneAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_nat_rekey_test.go#L302) | unit/verify | mutant, verified |
| positive | [`TestResponderAnswersTheIKESAAddressesBehindANAT`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_nat_test.go#L107) | unit/verify | mutant, verified |
| positive | [`TestTransportModeUsesExactlyOneAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L121) | unit/verify | not verified |

### [`RFC7296-2.23.1-2`](#rfc7296-2.23.1-2)

The TSi entries MUST have exactly one IP address, and that MUST match the source address of the IKE SA (§2.23.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestTransportSelectorsMatchTheIKESAAddressesBehindANAT`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_nat_test.go#L62) | unit/verify | mutant, verified |
| negative | [`TestTransportModeUsesExactlyOneAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L175) | unit/verify | not verified |
| positive | [`TestTransportModeDNSRemoteProposesResolvedPair`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_mode_test.go#L17) | unit/verify | mutant, verified |
| positive | [`TestTransportSelectorsMatchTheIKESAAddressesBehindANAT`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_nat_test.go#L39) | unit/verify | mutant, verified |
| positive | [`TestTransportModeUsesExactlyOneAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L145) | unit/verify | not verified |

### [`RFC7296-2.23.1-3`](#rfc7296-2.23.1-3)

The TSr entries MUST have exactly one IP address, and that MUST match the destination address of the IKE SA (§2.23.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestTransportSelectorsMatchTheIKESAAddressesBehindANAT`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_nat_test.go#L71) | unit/verify | mutant, verified |
| negative | [`TestTransportModeUsesExactlyOneAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L181) | unit/verify | not verified |
| positive | [`TestTransportModeDNSRemoteProposesResolvedPair`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_mode_test.go#L19) | unit/verify | mutant, verified |
| positive | [`TestTransportSelectorsMatchTheIKESAAddressesBehindANAT`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_nat_test.go#L51) | unit/verify | mutant, verified |
| positive | [`TestTransportModeUsesExactlyOneAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transport_test.go#L155) | unit/verify | not verified |

### [`RFC7296-3.13.1-1`](#rfc7296-3.13.1-1)

For protocols for which port is undefined (including protocol 0), or if all ports are allowed, this field MUST be zero. (§3.13.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-25 by an independent agent after commit 1f82b2727d reworded one comment inside TestPortEncodingFollowsSection3131 (netlink to netlink library); no code or assertion changed. RFC 7296 Section 3.13.1 (Start Port): "For protocols for which port is undefined (including protocol 0), or if all ports are allowed, this field MUST be zero." TestTSWireAnyPortsForEveryProtocol still verifies StartPort == 0 and EndPort == 65535 for ANY ports across all 256 IP protocol values, TestTSWireRefusesUndefinedPortValues verifies selectorsToWire refuses specific and OPAQUE ports for portless protocols (0, GRE, ESP, AH, OSPF, VRRP, 255), and TestPortEncodingFollowsSection3131 asserts StartPort == 0 for protocol 0 alongside the single-port 443 discriminator. Verdict stands.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestTSWireRefusesUndefinedPortValues`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_protocol_selector_test.go#L194) | unit/verify | mutant, verified |
| negative | [`TestPortEncodingFollowsSection3131`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L355) | unit/verify | mutant, verified |
| positive | [`TestTSWireAnyPortsForEveryProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_protocol_selector_test.go#L169) | unit/verify | mutant, verified |
| positive | [`TestPortEncodingFollowsSection3131`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L346) | unit/verify | mutant, verified |

### [`RFC7296-3.13.1-2`](#rfc7296-3.13.1-2)

For protocols for which port is undefined (including protocol 0), or if all ports are allowed, this field MUST be 65535. (§3.13.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-25 by an independent agent after commit 1f82b2727d reworded one comment inside TestPortEncodingFollowsSection3131 (netlink to netlink library); no code or assertion changed. RFC 7296 Section 3.13.1 (End Port): "For protocols for which port is undefined (including protocol 0), or if all ports are allowed, this field MUST be 65535." TestTSWireAnyPortsForEveryProtocol still verifies EndPort == 65535 and StartPort == 0 for ANY ports across all 256 IP protocol values, TestTSWireRefusesUndefinedPortValues verifies selectorsToWire refuses specific and OPAQUE ports for portless protocols (0, GRE, ESP, AH, OSPF, VRRP, 255), and TestPortEncodingFollowsSection3131 asserts EndPort == 65535 for protocol 0 alongside the single-port 443 discriminator. Verdict stands.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestTSWireRefusesUndefinedPortValues`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_protocol_selector_test.go#L195) | unit/verify | mutant, verified |
| negative | [`TestPortEncodingFollowsSection3131`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L369) | unit/verify | mutant, verified |
| positive | [`TestTSWireAnyPortsForEveryProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_protocol_selector_test.go#L170) | unit/verify | mutant, verified |
| positive | [`TestPortEncodingFollowsSection3131`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L363) | unit/verify | mutant, verified |

### [`RFC7296-3.13.1-3`](#rfc7296-3.13.1-3)

Systems working with [IPSECARCH] that wish to indicate "OPAQUE" ports, but not "ANY" ports, MUST set the start port to 65535 and the end port to 0. (§3.13.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-25 by an independent agent after commit 1f82b2727d reworded one comment inside TestPortEncodingFollowsSection3131 (netlink to netlink library); no code or assertion changed. RFC 7296 Section 3.13.1: "Systems working with [IPSECARCH] that wish to indicate 'OPAQUE' ports, but not 'ANY' ports, MUST set the start port to 65535 and the end port to 0." PortSelector.Wire and selectorsToWire are unchanged; TestPortEncodingFollowsSection3131 still asserts exact 65535/0 for PortOpaque and asserts ANY is not emitted in 65535/0 form. Verdict stands.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPortEncodingFollowsSection3131`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L403) | unit/verify | mutant, verified |
| positive | [`TestPortEncodingFollowsSection3131`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/ts_narrow_test.go#L377) | unit/verify | mutant, verified |

### [`RFC7296-2.23-1`](#rfc7296-2.23-1)

The IKE initiator MUST check the NAT_DETECTION_SOURCE_IP or NAT_DETECTION_DESTINATION_IP payloads if present (§2.23)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-08 (independent auditor) after 67700fd37e. A new positive tag, TestDNSRemoteNATMismatchFloats (nat_dns_test.go), drives handleSAInitResponse for a peer named by DNS over a real encoded response: a NAT_DETECTION_SOURCE_IP hash that is not over the resolved address sets detected+peerBehindNAT and floats to 4500, and one over the resolved address changes nothing, so a check made against the configured name, or skipped, goes red. It carries a mutant record. The earlier units are unchanged and keep their records. Prior judgement: Rejudged 2026-09-30 (ike-eap judge). TestRFC7296InitiatorChecksEachNATDetectionPayload drives handleSAInitResponse over a real encoded IKE_SA_INIT response: a SOURCE_IP mismatch alone sets NATDetected+PeerBehindNAT and floats to 4500, a DESTINATION_IP mismatch alone sets NATDetected+BehindNAT and floats, so ignoring either payload goes red. TestRFC7296InitiatorCheckFindsNoNATOnMatchingPayloads (both present, both matching: no NAT, not floated) goes red if presence alone were taken as a NAT, i.e. if the payloads were not checked. Both carry observed-red records on fsm.go handleSAInitResponse. HEAD tags on transport TestNATDetectionPresent/Absent (DetectNAT in isolation) are supplementary and hold no record.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7296InitiatorCheckFindsNoNATOnMatchingPayloads`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_nat_port4500_test.go#L73) | unit/verify | mutant, verified |
| negative | [`TestNATDetectionAbsent`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/nat_test.go#L63) | unit/verify | mutant, verified |
| positive | [`TestDNSRemoteNATMismatchFloats`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_nat_dns_test.go#L210) | unit/verify | mutant, verified |
| positive | [`TestRFC7296InitiatorChecksEachNATDetectionPayload`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_nat_port4500_test.go#L36) | unit/verify | mutant, verified |
| positive | [`TestNATDetectionPresent`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/nat_test.go#L43) | unit/verify | mutant, verified |

### [`RFC7296-2.23-2`](#rfc7296-2.23-2)

However, if a NAT is detected, both devices MUST use UDP encapsulation for ESP. (§2.23)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-15 after b457ba88cf rewrote TestChildSANATTEncapPorts. RFC 7296 Section 2.23: 'However, if a NAT is detected, both devices MUST use UDP encapsulation for ESP.' With NATDetected and the IKE SA floated to its NAT-T socket, the test runs createFirstChildSA and requires exactly two installed states, inbound and outbound, each with UDPEncap true, so a NAT-detected Child SA installed without UDP encapsulation on either direction fails. The rewrite added port assertions (the IKE SA's ports, both fixtures off 4500) that serve RFC 3948 Section 2.1 and do not weaken the UDPEncap assertion. No receive-side refusal is legitimate (RFC7296-2.23-10 requires plain ESP to stay accepted), so TestChildSANoNATNoEncap stays a supplementary no-NAT guard. Rekey still carries NATDetected and UDPEncap from the old child (rekey.go newRekeyedChild), asserted by the untagged TestRekeyKeepsBothESPFormAcceptance outside this fingerprint.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestChildSANoNATNoEncap`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L311) | unit/verify | mutant, verified |
| positive | [`TestChildSANATTEncapPorts`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/child_test.go#L292) | unit/verify | mutant, verified |

### [`RFC7296-2.23-3`](#rfc7296-2.23-3)

To tunnel IKE packets over UDP port 4500, the IKE header has four octets of zeros prepended and the result immediately follows the UDP header. (§2.23)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-09-30 (ike-eap judge). TestRFC7296IKEOnPort4500CarriesTheZeroMarker sends through sendRaw (the shared post-establishment send path) on an SA floated to 4500 and reads the raw UDP payload at the peer: exactly 00000000 followed by the IKE message byte for byte, so a missing marker or anything between the UDP header and the marker goes red. TestRFC7296IKEOnPort500CarriesNoMarker shows the same send on port 500 carries the message unchanged, so the zeros are conditional on 4500. Both carry observed-red records on established.go sendRaw. HEAD tags on transport TestNonESPMarker/TestNonESPMarkerESPPacket (helpers in isolation) are supplementary and hold no record.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7296IKEOnPort500CarriesNoMarker`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_nat_port4500_test.go#L147) | unit/verify | mutant, verified |
| negative | [`TestNonESPMarkerESPPacket`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/nat_test.go#L109) | unit/verify | mutant, verified |
| positive | [`TestRFC7296IKEOnPort4500CarriesTheZeroMarker`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_nat_port4500_test.go#L121) | unit/verify | mutant, verified |
| positive | [`TestNonESPMarker`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/nat_test.go#L80) | unit/verify | mutant, verified |

### [`RFC7296-2.8-1`](#rfc7296-2.8-1)

If redundant SAs are created through such a collision, the SA created with the lowest of the four nonces used in the two exchanges SHOULD be closed by the endpoint that created it (§2.8, §2.8.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRekeyCollision`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_collision_test.go#L27) | unit/verify | not verified |
| negative | [`TestRekeyCollisionIKEBranchLowestNonceAbandons`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_collision_test.go#L104) | unit/verify | not verified |
| negative | [`TestRekeyCollisionLowestNonceAbandons`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_collision_test.go#L50) | unit/verify | not verified |
| positive | [`TestRekeyCollision`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_collision_test.go#L23) | unit/verify | not verified |
| positive | [`TestRekeyCollisionIKEBranchLowestNonceAbandons`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_collision_test.go#L101) | unit/verify | not verified |
| positive | [`TestRekeyCollisionLowestNonceAbandons`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_collision_test.go#L46) | unit/verify | not verified |

### [`RFC7296-2.4-1`](#rfc7296-2.4-1)

To check whether the other side is alive, IKE specifies an empty INFORMATIONAL request that (like all IKE requests) requires an acknowledgement (§2.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. empty INFORMATIONAL request answered by an encrypted INFORMATIONAL response with zero inner payloads echoing the message ID; a response is not answered

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDPDEmptyInformationalGetsEmptyResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L108) | unit/verify | mutant, verified |
| positive | [`TestDPDEmptyInformationalGetsEmptyResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L105) | unit/verify | mutant, verified |

### [`RFC7296-1.4-1`](#rfc7296-1.4-1)

Normally, the response in the INFORMATIONAL exchange will contain Delete payloads for the paired SAs going in the other direction. (§1.4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-11 by an independent judge after the owner moved the level from MUST to SHOULD (970ea021d8); quote unchanged. RFC 7296 1.4.1: 'Normally, the response in the INFORMATIONAL exchange will contain Delete payloads for the paired SAs going in the other direction.' TestDelResponseCarriesThePairedDelete sends a Child SA Delete naming ze's outbound SPI and requires the response to carry one ESP Delete naming the paired inbound SPI and not the deleted one, so an empty or echoing response fails; that is the recommended behavior at either level. TestDelIKEDeleteDrawsAnEmptyResponse (IKE SA Delete draws an empty response, per the same paragraph) is a scoping control rather than a violating input, and the crossing-Delete exception is proven under RFC7296-1.4.1-4 and -7. The lower level asks less, so the proof still covers it. No discrimination record.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDelIKEDeleteDrawsAnEmptyResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_test.go#L132) | unit/verify | not verified |
| positive | [`TestDelResponseCarriesThePairedDelete`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_test.go#L111) | unit/verify | not verified |

### [`RFC7296-2.8-2`](#rfc7296-2.8-2)

A difference between IKEv1 and IKEv2 is that in IKEv1 SA lifetimes were negotiated. In IKEv2, each end of the SA is responsible for enforcing its own lifetime policy on the SA and rekeying the SA when necessary. (§2.8)

Audit verdict: enforced (the tests do what the requirement demands), fresh. no lifetime transform or attribute reaches the wire (TestLifetimesNotNegotiatedOnWire); lifetime state derives from the local value (TestSALifetimeTime)

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLifetimesNotNegotiatedOnWire`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L335) | unit/verify | mutant, verified |
| positive | [`TestSALifetimeTime`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_collision_test.go#L151) | unit/verify | mutant, verified |

### [`RFC7296-1-1`](#rfc7296-1-1)

In all cases, all IKE_SA_INIT exchanges MUST complete before any other exchange type, then all IKE_AUTH exchanges MUST complete, and following that, any number of CREATE_CHILD_SA and INFORMATIONAL exchanges may occur in any order (§1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestAutExchangesRunInRFCOrder`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L170) | unit/verify | mutant, verified |
| positive | [`TestAutExchangesRunInRFCOrder`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L168) | unit/verify | mutant, verified |

### [`RFC7296-1.2-2`](#rfc7296-1.2-2)

If any CERT payloads are included, the first certificate provided MUST contain the public key used to verify the AUTH field (§1.2, §3.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestAutFirstCertificateCarriesTheAuthKey`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L252) | unit/verify | mutant, verified |
| negative | [`TestRccTwoLevelChainAuthenticates`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_remote_cert_chain_test.go#L213) | unit/verify | not verified |
| positive | [`TestAutFirstCertificateCarriesTheAuthKey`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L250) | unit/verify | mutant, verified |
| positive | [`TestRccTwoLevelChainAuthenticates`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_remote_cert_chain_test.go#L210) | unit/verify | not verified |

### [`RFC7296-1.2-3`](#rfc7296-1.2-3)

Both parties in the IKE_AUTH exchange MUST verify that all signatures and Message Authentication Codes (MACs) are computed correctly (§1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestAutIKEAuthVerifiesEveryMAC`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L303) | unit/verify | mutant, verified |
| negative | [`TestAutIKEAuthVerifiesSignatures`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L368) | unit/verify | not verified |
| positive | [`TestAutIKEAuthVerifiesEveryMAC`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L301) | unit/verify | mutant, verified |
| positive | [`TestAutIKEAuthVerifiesSignatures`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L366) | unit/verify | not verified |

### [`RFC7296-1.2-4`](#rfc7296-1.2-4)

If either side uses a shared secret for authentication, the names in the ID payload MUST correspond to the key used to generate the AUTH payload (§1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestAutSharedSecretAuthBindsTheIDName`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L430) | unit/verify | mutant, verified |
| positive | [`TestAutSharedSecretAuthBindsTheIDName`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L428) | unit/verify | mutant, verified |

### [`RFC7296-1.2-5`](#rfc7296-1.2-5)

If the initiator guesses wrong, the responder will respond with a Notify payload of type INVALID_KE_PAYLOAD indicating the selected group. In this case, the initiator MUST retry the IKE_SA_INIT with the corrected Diffie-Hellman group (§1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestKegInitiatorRefusesUnofferedGroup`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_kegroup_test.go#L142) | unit/verify | mutant, verified |
| negative | [`TestBurstOfEqualInvalidKEDrawsOneRetry`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_sa_init_burst_test.go#L141) | unit/verify | mutant, verified |
| positive | [`TestKegInitiatorRetriesOnInvalidKEPayload`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_kegroup_test.go#L103) | unit/verify | mutant, verified |

### [`RFC7296-1.2-6`](#rfc7296-1.2-6)

The initiator MUST again propose its full set of acceptable cryptographic suites because the rejection message was unauthenticated and otherwise an active attacker could trick the endpoints into negotiating a weaker suite than a stronger one that they both prefer (§1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestKegRetryOfferIsNotNarrowedByTheNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_kegroup_test.go#L225) | unit/verify | mutant, verified |
| positive | [`TestKegRetryReproposesEveryConfiguredSuite`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_kegroup_test.go#L190) | unit/verify | mutant, verified |

### [`RFC7296-2.4-11`](#rfc7296-2.4-11)

An endpoint MUST conclude that the other endpoint has failed only when repeated attempts to contact it have gone unanswered for a timeout period or when a cryptographically protected INITIAL_CONTACT notification is received on a different IKE SA to the same authenticated identity (§2.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDPDNoTransportTakesNoWindow`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dpd_liveness_test.go#L104) | unit/verify | not verified |
| negative | [`TestDPDVerdictNeedsARepeatedAttempt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dpd_liveness_test.go#L231) | unit/verify | mutant, verified |
| negative | [`TestSesPeerFailedOnlyAfterRepeatedSilence`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L311) | unit/verify | not verified |
| positive | [`TestDPDVerdictEndsAProbeThatCannotBeRepeated`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dpd_liveness_test.go#L277) | unit/verify | not verified |
| positive | [`TestDPDVerdictNeedsARepeatedAttempt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dpd_liveness_test.go#L233) | unit/verify | mutant, verified |
| positive | [`TestSesPeerFailedOnlyAfterRepeatedSilence`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L306) | unit/verify | not verified |

### [`RFC7296-2.4-12`](#rfc7296-2.4-12)

Implementations MUST limit the rate at which they take actions based on unprotected messages (§2.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestErrResponderWindowDoesNotReflectToObservedSource`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L584) | unit/verify | not verified |
| negative | [`TestErrUnprotectedMessageDrawsNoCachedResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L234) | unit/verify | mutant, verified |
| negative | [`TestSesLimitsWorkOnUnprotectedMessages`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L547) | unit/verify | not verified |
| positive | [`TestErrResponderWindowDoesNotReflectToObservedSource`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L577) | unit/verify | not verified |
| positive | [`TestErrUnprotectedMessageDrawsNoCachedResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L229) | unit/verify | mutant, verified |
| positive | [`TestSesLimitsWorkOnUnprotectedMessages`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L543) | unit/verify | not verified |

### [`RFC7296-2.4-13`](#rfc7296-2.4-13)

To be a good network citizen, retransmission times MUST increase exponentially to avoid flooding the network and making an existing congestion situation worse (§2.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSesRetransmitWaitIncreasesExponentially`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L262) | unit/verify | mutant, verified |
| positive | [`TestSesRetransmitWaitIncreasesExponentially`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L260) | unit/verify | mutant, verified |

### [`RFC7296-2.7-2`](#rfc7296-2.7-2)

Each proposal contains one protocol. If a proposal is accepted, the SA response MUST contain the same protocol (§2.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSesAcceptedProposalKeepsItsProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L399) | unit/verify | mutant, verified |
| positive | [`TestSesAcceptedProposalKeepsItsProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L396) | unit/verify | mutant, verified |

### [`RFC7296-2.10-4`](#rfc7296-2.10-4)

Nonces used in IKEv2 MUST be randomly chosen (§2.10)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSesNoncesAreRandomlyChosenAndNeverReused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L95) | unit/verify | mutant, verified |
| positive | [`TestSesNoncesAreRandomlyChosenAndNeverReused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L93) | unit/verify | mutant, verified |

### [`RFC7296-2.11-1`](#rfc7296-2.11-1)

An implementation MUST accept incoming requests even if the source port is not 500 or 4500 (§2.11, §2.23)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSesAcceptsRequestFromAnySourcePort`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L486) | unit/verify | mutant, verified |
| negative | [`TestPrtAcceptsDatagramFromAnySourcePort`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/rfc7296_port_test.go#L46) | unit/verify | not verified |
| positive | [`TestSesAcceptsRequestFromAnySourcePort`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L483) | unit/verify | mutant, verified |
| positive | [`TestPrtAcceptsDatagramFromAnySourcePort`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/rfc7296_port_test.go#L43) | unit/verify | not verified |

### [`RFC7296-2.11-2`](#rfc7296-2.11-2)

MUST respond to the address and port from which the request was received (§2.11)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent rejudgment 2027-01-02 by reading the tree, no test and no break run by the auditor. RFC 7296 Section 2.11: an implementation 'MUST respond to the address and port from which the request was received.' The three places that the last verdict named are closed. An IKE_AUTH refused with UNEXPECTED_NAT_DETECTED goes through respondAuthError, the second of two authentication rounds goes through handleResponderAuthRound, and each response is read at the port that request alone came from. The INVALID_IKE_SPI answer to a request that names no SA is read at the source of that request, and its record sends it to port 500. Proven before: COOKIE, NO_PROPOSAL_CHOSEN, the IKE_SA_INIT response and its repeat, the IKE_AUTH response and its repeat, AUTHENTICATION_FAILED, two EAP rounds, and on an established SA a new request, a repeat and a refused one, behind a NAT, with MOBIKE and on a held successor. A sentinel shows silence at the stored endpoint, and the Linux file tells by the address as well as the port. The senders were listed again: every response leaves through sendRaw, sendReplyFrom or sendInvalidIKESPI, and each has a record that breaks its destination. INVALID_KE_PAYLOAD shares sendSAInitNotify with the tested refusal.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7296EstablishedResponseIsNotSentToTheStoredEndpoint`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_established_reply_test.go#L285) | unit/verify | mutant, verified |
| negative | [`TestRFC7296AuthResponseDoesNotReachTheConfiguredAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_reply_address_linux_test.go#L102) | unit/verify | mutant, verified |
| negative | [`TestRFC7296ReplyGoesToTheRequestAddressNotTheConfiguredOne`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_reply_address_linux_test.go#L32) | unit/verify | mutant, verified |
| negative | [`TestRFC7296ReplyDoesNotGoToTheConfiguredEndpoint`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_reply_port_test.go#L85) | unit/verify | mutant, verified |
| positive | [`TestRFC7296EstablishedResponseFollowsTheRequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_established_reply_test.go#L240) | unit/verify | mutant, verified |
| positive | [`TestRFC7296UnadoptedSourceStillGetsTheResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_established_reply_test.go#L317) | unit/verify | mutant, verified |
| positive | [`TestRFC7296HandshakeResponsesReachTheRequestSource`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_handshake_reply_test.go#L165) | unit/verify | mutant, verified |
| positive | [`TestNtfOutOfSAAnswersWithInvalidIKESPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L86) | unit/verify | mutant, verified |
| positive | [`TestRFC7296ReplyLandsOnTheRequestSourcePort`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_reply_port_test.go#L59) | unit/verify | mutant, verified |

### [`RFC7296-2.11-3`](#rfc7296-2.11-3)

It MUST specify the address and port at which the request was received as the source address and port in the response (§2.11)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent rejudgment 2027-01-02 by reading the tree, no test and no break run by the auditor. RFC 7296 Section 2.11: 'It MUST specify the address and port at which the request was received as the source address and port in the response.' The defect of the last verdict is fixed: sendInvalidIKESPI now sends from pkt.LocalAddr. The address half is proven on Linux with Ze's socket on 0.0.0.0 and each request sent through a real socket to 127.0.0.2, while the kernel would pick 127.0.0.1. The source of the response is 127.0.0.2 and the port of that socket for the COOKIE challenge, the refusal of an IKE_SA_INIT, the IKE_SA_INIT response and its repeat, the IKE_AUTH response and its repeat, AUTHENTICATION_FAILED, UNEXPECTED_NAT_DETECTED, two EAP rounds, both authentication rounds, the out-of-SA answer on both sockets, and a refusal and its repeat on an established MOBIKE SA. The port half is proven for a new and a repeated request on an established SA and for a repeated IKE_SA_INIT. The records pass nil at sendReplyFrom and at sendInvalidIKESPI, and take the SA's own address in sendRaw: the three places every response leaves through. Limit: the one negative tag, a reply with no socket or no destination, is not the boundary of this clause. The positives carry the proof, because in each the wrong source is the one the kernel or the SA would choose.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNattReplyRefusesWithoutADestination`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_test.go#L370) | unit/verify | mutant, verified |
| positive | [`TestMobikeNoNATsReplyUsesReceivedDestination`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/mobike_test.go#L472) | unit/verify | mutant, verified |
| positive | [`TestRFC7296EstablishedResponseLeavesFromTheArrivalSocket`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_established_reply_test.go#L370) | unit/verify | mutant, verified |
| positive | [`TestNattReplyLeavesFromTheArrivalSocket`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_test.go#L265) | unit/verify | mutant, verified |
| positive | [`TestRFC7296HandshakeResponsesLeaveFromTheRequestDestination`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_reply_address_linux_test.go#L221) | unit/verify | mutant, verified |
| positive | [`TestRFC7296OutOfSAResponseLeavesFromTheRequestDestination`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_reply_address_linux_test.go#L338) | unit/verify | mutant, verified |

### [`RFC7296-2.16-11`](#rfc7296-2.16-11)

these protocols are typically used to authenticate the initiator to the responder and MUST be used in conjunction with a public-key-signature-based authentication of the responder to the initiator. (§2.16)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-30 by an independent auditor after 05646d85eb dropped the always-true hasCA/hasCert stubs from ValidatePKIRefs (existence now a ze:reference at config load). RFC 7296 Section 2.16 re-read in rfc/full/rfc7296.txt: "For this reason, these protocols are typically used to authenticate the initiator to the responder and MUST be used in conjunction with a public-key-signature-based authentication of the responder to the initiator." The two changed units keep their inputs and assertions: TestEapAuthConfigRejectsEAPWithoutCertificate requires ValidatePKIRefs to refuse an eap-mschapv2 and an eap-tls peer with no certificate, naming the peer, 'certificate' and 'RFC 7296 Section 2.16', and to accept the same peer once a certificate is named; TestEapAuthConfigAcceptsPreSharedKeyPeer requires a pre-shared-secret peer to pass. Read at the producer: ipsec/validate.go ValidatePKIRefs still refuses IsEAPMode with an empty Auth.Certificate before any lookup, so the stubs never decided the outcome. The unchanged units still cover the wire: the EAP responder AUTH is an RFC 7427 signature verified under the certificate key, computeServerAuth refuses no-cert EAP at setup, and the initiator refuses a PSK AUTH from an EAP responder. Q1-Q4 unchanged from the earlier judgement: EAP responder AUTH is a public-key signature, no-cert EAP refused at setup and config, PSK peers unaffected.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEapAuthConfigRejectsEAPWithoutCertificate`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_auth_test.go#L202) | unit/verify | not verified |
| negative | [`TestEapAuthInitiatorRefusesPreSharedKeyResponder`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_auth_test.go#L261) | unit/verify | not verified |
| negative | [`TestEapAuthResponderRefusesWithoutCertificate`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_auth_test.go#L149) | unit/verify | mutant, verified |
| positive | [`TestEapAuthConfigAcceptsPreSharedKeyPeer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_auth_test.go#L318) | unit/verify | not verified |
| positive | [`TestEapAuthNonEAPPreSharedKeyStillAuthenticates`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_auth_test.go#L234) | unit/verify | not verified |
| positive | [`TestEapAuthResponderSignsWithPublicKey`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_auth_test.go#L78) | unit/verify | mutant, verified |

### [`RFC7296-2.16-6`](#rfc7296-2.16-6)

Extensible authentication is implemented in IKE as additional IKE_AUTH exchanges that MUST be completed in order to initialize the IKE SA (§2.16)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestAutEAPRunsAsExtraIKEAuthExchanges`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L564) | unit/verify | mutant, verified |
| positive | [`TestAutEAPRunsAsExtraIKEAuthExchanges`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L562) | unit/verify | mutant, verified |

### [`RFC7296-2.16-7`](#rfc7296-2.16-7)

This shared key generated during an IKE exchange MUST NOT be used for any other purpose (§2.16)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestAutEAPSharedKeyServesAuthAlone`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L621) | unit/verify | mutant, verified |
| positive | [`TestAutEAPSharedKeyServesAuthAlone`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_test.go#L619) | unit/verify | mutant, verified |

### [`RFC7296-2.23-7`](#rfc7296-2.23-7)

Both the IKE initiator and responder MUST include in their IKE_SA_INIT packets Notify payloads of type NAT_DETECTION_SOURCE_IP and NAT_DETECTION_DESTINATION_IP (§2.23)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSesBothEndsSendNATDetectionNotifies`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L633) | unit/verify | not verified |
| positive | [`TestDNSRemoteSendsNATDetection`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_nat_dns_test.go#L69) | unit/verify | mutant, verified |
| positive | [`TestSesBothEndsSendNATDetectionNotifies`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L631) | unit/verify | not verified |

### [`RFC7296-2.23-8`](#rfc7296-2.23-8)

An IPsec endpoint that discovers a NAT between it and its correspondent (as described below) MUST send all subsequent traffic from port 4500 (§2.23)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNattFloatedSAWithoutNATTSocketSendsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_test.go#L499) | unit/verify | mutant, verified |
| negative | [`TestNattNoFloatWithoutNAT`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_test.go#L465) | unit/verify | mutant, verified |
| positive | [`TestDNSRemoteNATMismatchFloats`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_nat_dns_test.go#L213) | unit/verify | mutant, verified |
| positive | [`TestNattFloatsEverySenderToPort4500`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_test.go#L395) | unit/verify | mutant, verified |
| positive | [`TestNattRekeyedChildKeepsUDPEncap`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_test.go#L596) | unit/verify | not verified |

### [`RFC7296-2.23-9`](#rfc7296-2.23-9)

UDP encapsulation MUST NOT be done on port 500 (§2.23)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEncapPortsAreExpressible`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_test.go#L628) | unit/verify | not verified |
| positive | [`TestEncapNeverRequestedOnPort500`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_test.go#L521) | unit/verify | mutant, verified |

### [`RFC7296-2.23-10`](#rfc7296-2.23-10)

If Network Address Translation Traversal (NAT-T) is supported (that is, if NAT_DETECTION_*_IP payloads were exchanged during IKE_SA_INIT), all devices MUST be able to receive and process both UDP-encapsulated ESP and non-UDP-encapsulated ESP packets at any time. (§2.23)

Audit verdict: enforced (the tests do what the requirement demands), fresh. every Child SA accepts both ESP forms inbound (AcceptBothESPForms) and both forms are programmable; kernel behavior measured by the cited QEMU tests

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestBfmBothESPFormsReceivedOnOneChildSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_bothforms_test.go#L216) | unit/verify | mutant, verified |
| positive | [`TestBfmBothESPFormsAreReachable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_bothforms_test.go#L160) | unit/verify | mutant, verified |

### [`RFC7296-2.23-11`](#rfc7296-2.23-11)

Implementations MUST process received UDP-encapsulated ESP packets even when no NAT was detected (§2.23)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestBfmBareESPKeptForUnfloatedSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_bothforms_test.go#L143) | unit/verify | not verified |
| positive | [`TestBfmEncapsulatedESPAcceptedWithoutNAT`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_bothforms_test.go#L66) | unit/verify | mutant, verified |
| positive | [`TestBfmEncapsulatedESPSentWhenNATDetected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_bothforms_test.go#L117) | unit/verify | mutant, verified |

### [`RFC7296-2.23-12`](#rfc7296-2.23-12)

To tunnel ESP packets over UDP port 4500, the ESP header immediately follows the UDP header. Since the first four octets of the ESP header contain the SPI, and the SPI cannot validly be zero, it is always possible to distinguish ESP and IKE messages. (§2.23)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-09-30 (ike-eap judge). Sentence 1: Linux performs ESP-in-UDP, so the proof is the state Ze installs: TestRFC7296ESPInUDPStateHasESPRightAfterUDP asserts xfrmStateFromParams builds an encapsulated 4500/4500 SA with Encap.Type XFRM_ENCAP_ESPINUDP (the RFC 3948 form, ESP header right after UDP, not ESPINUDP_NON_IKE) and the SA's SPI. Sentence 2: TestRFC7296ESPInUDPStateRefusesSPIZero forces SPI 0 on an encapsulated SA and requires a refusal with no state; judge mutation (SPI==0 check disabled in xfrmStateFromParams) turned it red, so it is not vacuous. Both carry records. Receive-side distinction stays on transport TestNonESPMarker/TestNonESPMarkerESPPacket (recorded). No netns wire capture (needs root); the template Ze installs is the boundary Ze owns.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7296ESPInUDPStateRefusesSPIZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc7296_esp_in_udp_linux_test.go#L54) | unit/verify | mutant, verified |
| negative | [`TestNonESPMarkerESPPacket`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/nat_test.go#L112) | unit/verify | mutant, verified |
| positive | [`TestRFC7296ESPInUDPStateHasESPRightAfterUDP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc7296_esp_in_udp_linux_test.go#L24) | unit/verify | mutant, verified |
| positive | [`TestNonESPMarker`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/nat_test.go#L83) | unit/verify | mutant, verified |

### [`RFC7296-2.23-13`](#rfc7296-2.23-13)

When such a validated packet is found, a host that does not support other methods of recovery such as IKEv2 Mobility and Multihoming (MOBIKE) [MOBIKE], and that is not behind a NAT, SHOULD send all packets (including retransmission packets) to the IP address and port in the validated packet, and SHOULD store this as the new address and port combination for the SA (that is, they SHOULD dynamically update the address). (§2.23)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent rejudgment 2027-01-02 by reading the tree, no test and no break run by the auditor. RFC 7296 Section 2.23: when a validated packet with another address or port is found, a host with no MOBIKE and not behind a NAT 'SHOULD send all packets (including retransmission packets) to the IP address and port in the validated packet, and SHOULD store this as the new address and port combination for the SA'. The open cases of the last verdict are closed. On a held successor a liveness request and a refused request each move the stored endpoint. On an owned SA a request that authenticates and does not parse, and the answer to Ze's outstanding liveness request, each move it, and Ze's next own request is read at the new port and not at the old one. The records remove followPeer at each of those two places. The negatives: an answer already taken, received again with no request outstanding and with a later one outstanding, moves nothing although it passes its integrity check; behind a NAT and with MOBIKE nothing moves; a forgery moves nothing. So does the repeat of the refused request. Limits, each narrower than the SHOULD and each for the reason the section gives, that only a new packet may move the endpoint: a response that authenticates and does not parse, and a request Ze could not answer, move nothing because a replay of them would pass the window again; and a first answer that arrives after another message moved the endpoint does not move it, so a peer that moved twice is followed at its next request. The test of that last case carries no tag, which is right.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7296ReplayedAnswerDoesNotMoveTheEndpoint`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dynamic_update_test.go#L270) | unit/verify | mutant, verified |
| negative | [`TestRFC7296ValidatedPacketDoesNotMoveTheSAOutsideTheRow`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dynamic_update_test.go#L108) | unit/verify | mutant, verified |
| negative | [`TestNattUnauthenticatedPacketDoesNotMoveTheEndpoint`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_test.go#L163) | unit/verify | mutant, verified |
| positive | [`TestRFC7296LivenessAnswerMovesTheEndpoint`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dynamic_update_test.go#L248) | unit/verify | mutant, verified |
| positive | [`TestRFC7296RefusedRequestMovesTheEndpoint`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dynamic_update_test.go#L219) | unit/verify | mutant, verified |
| positive | [`TestRFC7296ValidatedPacketFromANewEndpointMovesTheSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dynamic_update_test.go#L64) | unit/verify | mutant, verified |
| positive | [`TestRFC7296ValidatedPacketMovesAHeldSuccessor`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dynamic_update_test.go#L182) | unit/verify | mutant, verified |

### [`RFC7296-3.9-2`](#rfc7296-3.9-2)

Nonce values MUST NOT be reused (§3.9)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSesNoncesAreRandomlyChosenAndNeverReused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L99) | unit/verify | not verified |
| negative | [`TestSesRekeyDrawsFreshNoncesOnBothSides`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L147) | unit/verify | mutant, verified |
| positive | [`TestSesNoncesAreRandomlyChosenAndNeverReused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L97) | unit/verify | mutant, verified |
| positive | [`TestSesRekeyDrawsFreshNoncesOnBothSides`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_session_test.go#L145) | unit/verify | not verified |

### [`RFC7296-1.3-2`](#rfc7296-1.3-2)

If the responder selects a proposal using a different Diffie-Hellman group (other than NONE), the responder MUST reject the request and indicate its preferred Diffie-Hellman group in the INVALID_KE_PAYLOAD Notify payload (§1.3, §3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNegRekeyRejectsMismatchedKEGroup`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_negotiation_test.go#L292) | unit/verify | mutant, verified |
| positive | [`TestNegRekeyRejectsMismatchedKEGroup`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_negotiation_test.go#L288) | unit/verify | mutant, verified |

### [`RFC7296-2.8.2-1`](#rfc7296-2.8.2-1)

The new IKE SA containing the lowest nonce SHOULD be deleted by the node that created it, and the other surviving new IKE SA MUST inherit all the Child SAs (§2.8.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNegIKERekeyCollisionResolves`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_negotiation_test.go#L415) | unit/verify | mutant, verified |
| negative | [`TestNegSurvivingSAInheritsChildren`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_negotiation_test.go#L491) | unit/verify | not verified |
| positive | [`TestNegIKERekeyCollisionResolves`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_negotiation_test.go#L411) | unit/verify | mutant, verified |
| positive | [`TestNegSurvivingSAInheritsChildren`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_negotiation_test.go#L488) | unit/verify | not verified |

### [`RFC7296-2.8.3-1`](#rfc7296-2.8.3-1)

Rekeying the IKE SA establishes new keys for the IKE SA and resets the Message ID counters, but it does not authenticate the parties again (no AUTH or EAP payloads are involved). (§2.8.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7296-2.8.3-1, so there is no linked test.

### [`RFC7296-2.8.3-2`](#rfc7296-2.8.3-2)

Reauthentication is done by creating a new IKE SA from scratch (using IKE_SA_INIT/IKE_AUTH exchanges, without any REKEY_SA Notify payloads), creating new Child SAs within the new IKE SA (without REKEY_SA Notify payloads), and finally deleting the old IKE SA (which deletes the old Child SAs as well). (§2.8.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7296-2.8.3-2, so there is no linked test.

### [`RFC7296-3.3.6-3`](#rfc7296-3.3.6-3)

The initiator of an exchange MUST check that the accepted offer is consistent with one of its proposals, and if not MUST terminate the exchange (§3.3.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestVerInitiatorRefusesUnsentESPKeyLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_verify_test.go#L74) | unit/verify | not verified |
| negative | [`TestVerInitiatorRefusesUnsentIKEKeyLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_verify_test.go#L34) | unit/verify | not verified |
| negative | [`TestEsnInitiatorRefusesAnESNValueItNeverOffered`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_esn_test.go#L145) | unit/verify | not verified |
| negative | [`TestInitiatorParseAgreedESN`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_esn_test.go#L228) | unit/verify | mutant, verified |
| negative | [`TestKlnInitiatorRefusesLongerAcceptedKey`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_keylength_test.go#L46) | unit/verify | not verified |
| negative | [`TestNegInitiatorRejectsUnproposedOffer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_negotiation_test.go#L558) | unit/verify | not verified |
| positive | [`TestVerInitiatorRefusesUnsentESPKeyLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_verify_test.go#L76) | unit/verify | not verified |
| positive | [`TestVerInitiatorRefusesUnsentIKEKeyLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_verify_test.go#L41) | unit/verify | not verified |
| positive | [`TestEsnInitiatorRefusesAnESNValueItNeverOffered`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_esn_test.go#L151) | unit/verify | not verified |
| positive | [`TestInitiatorParseAgreedESN`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_esn_test.go#L236) | unit/verify | mutant, verified |
| positive | [`TestKlnInitiatorRefusesLongerAcceptedKey`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_keylength_test.go#L52) | unit/verify | not verified |
| positive | [`TestNegInitiatorRejectsUnproposedOffer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_negotiation_test.go#L554) | unit/verify | not verified |

### [`RFC7296-1.4-3`](#rfc7296-1.4-3)

Control messages that pertain to an IKE SA MUST be sent under that IKE SA. Control messages that pertain to Child SAs MUST be sent under the protection of the IKE SA that generated them (§1.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLcyControlMessagesRideTheirOwnIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L130) | unit/verify | mutant, verified |
| positive | [`TestLcyControlMessagesRideTheirOwnIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L126) | unit/verify | mutant, verified |

### [`RFC7296-1.4-4`](#rfc7296-1.4-4)

The recipient of an INFORMATIONAL exchange request MUST send some response; otherwise, the sender will assume the message was lost in the network and will retransmit it (§1.4, §4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLcyEveryInformationalRequestDrawsAResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L189) | unit/verify | not verified |
| positive | [`TestLcyEveryInformationalRequestDrawsAResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L186) | unit/verify | not verified |
| positive | [`TestHeldSuccessorAnswersLivenessAndDelete`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_reauth_receive_test.go#L553) | unit/verify | mutant, verified |

### [`RFC7296-1.4-5`](#rfc7296-1.4-5)

INFORMATIONAL exchanges MUST ONLY occur after the initial exchanges and are cryptographically protected with the negotiated keys (§1.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDpdProbeIsEncrypted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dpd_test.go#L67) | unit/verify | mutant, verified |
| positive | [`TestDpdProbeIsEncrypted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dpd_test.go#L63) | unit/verify | mutant, verified |

### [`RFC7296-1.4.1-6`](#rfc7296-1.4.1-6)

To delete an SA, an INFORMATIONAL exchange with one or more Delete payloads is sent listing the SPIs (as they would be expected in the headers of inbound packets) of the SAs to be deleted. The recipient MUST close the designated SAs (§1.4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDelUnknownSPIClosesNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_test.go#L81) | unit/verify | not verified |
| positive | [`TestDelPeerDeleteClosesTheDesignatedChildSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_test.go#L61) | unit/verify | not verified |
| positive | [`TestHeldSuccessorAnswersLivenessAndDelete`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_reauth_receive_test.go#L557) | unit/verify | mutant, verified |

### [`RFC7296-1.4.1-7`](#rfc7296-1.4.1-7)

If a node receives a delete request for SAs for which it has already issued a delete request, it MUST delete the outgoing SAs while processing the request and the incoming SAs while processing the response (§1.4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDelWithoutOwnDeleteTheSameRequestIsPaired`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_test.go#L281) | unit/verify | mutant, verified |
| positive | [`TestDelCrossingDeleteAnswersWithoutAPairedDelete`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_test.go#L159) | unit/verify | mutant, verified |

### [`RFC7296-1.5-1`](#rfc7296-1.5-1)

This message is not part of an INFORMATIONAL exchange, and the receiving node MUST NOT respond to it because doing so could cause a message loop (§1.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestWp2OutOfSAAnswersARequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_wp2_test.go#L44) | unit/verify | mutant, verified |
| positive | [`TestWp2OutOfSAEmitterIsAFixedPoint`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_wp2_test.go#L21) | unit/verify | mutant, verified |

### [`RFC7296-2.12-1`](#rfc7296-2.12-1)

Achieving perfect forward secrecy requires that when a connection is closed, each endpoint MUST forget not only the keys used by the connection but also any information that could be used to recompute those keys (§2.12)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestWp2OpenSAKeepsItsKeys`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_wp2_test.go#L116) | unit/verify | mutant, verified |
| positive | [`TestRunEstablishedClearsPendingIKESwapOnExit`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_established_test.go#L487) | unit/verify | not verified |
| positive | [`TestWp2ForgetKeysErasesEverySecret`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_wp2_test.go#L85) | unit/verify | mutant, verified |

### [`RFC7296-2.24-1`](#rfc7296-2.24-1)

tunnel encapsulators and decapsulators for all tunnel mode SAs created by IKEv2 MUST support the ECN full-functionality option for tunnels specified in [ECN] (§2.24)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-20 by an independent agent after the tag set moved (d5f71bb580, 2dd2252506): engine/rfc7296_ecn_test.go is gone, rfc7296_ecn_linux_test.go is untagged, and the row is now carried by TestEcnKernelStoresTunnelSAWithoutNoECN, TestRFC7296BareESPOnTemplatedSAKeepsTheOuterCE and the VPP message units. RFC 7296 Section 2.24: "tunnel encapsulators and decapsulators for all tunnel mode SAs created by IKEv2 MUST support the ECN full-functionality option for tunnels specified in [ECN]". The positive installs a tunnel ESP state through xfrmBackend.InstallSA in a private namespace, dumps the SAD over raw netlink and decodes the stored xfrm_usersa_info: mode tunnel, XFRM_STATE_AF_UNSPEC set (proving the octet is Ze's) and XFRM_STATE_NOECN clear, the flag under which Linux skips the ECN step on encapsulation and decapsulation; its documented mutant sets NOECN in the serializer and goes red. The VPP positive asserts ENCAP_COPY_ECN and DECAP_COPY_ECN in the SAD message sent. The negative is on the decapsulated packet: a fragmented bare ESP datagram with outer ECT(0) around an ECN-capable inner packet arrives with inner TOS 0x02, so the CE the positive row of the same test delivers comes from the outer header and is not set unconditionally; the VPP negative shows a refused SA sends no message. Verdict stands.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestVPPInstallSAECNIsOnTheSAZeInstalls`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc7296_vpp_message_test.go#L1332) | unit/verify | not verified |
| negative | [`TestRFC7296BareESPOnTemplatedSAKeepsTheOuterCE`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc4301_espform_policy_integration_linux_test.go#L1057) | unit/verify | mutant, verified |
| positive | [`TestEcnKernelStoresTunnelSAWithoutNoECN`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc7296_ecn_kernel_state_linux_test.go#L88) | unit/verify | mutant, verified |
| positive | [`TestVPPInstallSACopiesECN`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc7296_vpp_message_test.go#L1308) | unit/verify | not verified |

### [`RFC7296-2.24-2`](#rfc7296-2.24-2)

MUST implement the tunnel encapsulation and decapsulation processing specified in [IPSECARCH] to prevent discarding of ECN congestion indications. (§2.24)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-20 by an independent agent after the tag set moved (d5f71bb580, 2dd2252506): engine/rfc7296_ecn_test.go is gone and rfc7296_ecn_linux_test.go is untagged. RFC 7296 Section 2.24: "MUST implement the tunnel encapsulation and decapsulation processing specified in [IPSECARCH] to prevent discarding of ECN congestion indications." TestRFC7296BareESPOnTemplatedSAKeepsTheOuterCE, on a Child SA from createFirstChildSA under the first-apply SPD, sends bare ESP with outer CE around an ECT(0) inner packet: whole, it must be rewritten once by the fast path and delivered with inner TOS 0x03; fragmented past the link MTU, it must move ReasmOKs, not touch the fast path and also arrive as 0x03. Its negative row sends the fragmented datagram with outer ECT(0) and requires inner 0x02, so the complete path copies the outer indication rather than marking every packet. The VPP units assert both COPY_ECN flags in the SAD message and no message for a refused SA. Each receive path that could drop CE is observed on the packet Ze delivers. Verdict stands.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestVPPInstallSAECNIsOnTheSAZeInstalls`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc7296_vpp_message_test.go#L1336) | unit/verify | not verified |
| negative | [`TestRFC7296BareESPOnTemplatedSAKeepsTheOuterCE`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc4301_espform_policy_integration_linux_test.go#L1058) | unit/verify | mutant, verified |
| positive | [`TestVPPInstallSACopiesECN`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc7296_vpp_message_test.go#L1312) | unit/verify | not verified |
| positive | [`TestRFC7296BareESPOnTemplatedSAKeepsTheOuterCE`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc4301_espform_policy_integration_linux_test.go#L1055) | unit/verify | mutant, verified |

### [`RFC7296-2.16-12`](#rfc7296-2.16-12)

For EAP methods that create a shared key as a side effect of authentication, that shared key MUST be used by both the initiator and responder to generate AUTH payloads in messages 7 and 8 using the syntax for shared secrets specified in Section 2.15 (§2.16)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEapAuthProducerOutputIsRefusedUnderAnotherKey`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_auth_producer_test.go#L82) | unit/verify | mutant, verified |
| positive | [`TestEapAuthProducerIsKeyedByTheNegotiatedMSK`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_auth_producer_test.go#L43) | unit/verify | mutant, verified |

### [`RFC7296-2.16-13`](#rfc7296-2.16-13)

Following such an extended exchange, the EAP AUTH payloads MUST be included in the two messages following the one containing the EAP Success message (§2.16)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEapAuthFollowsTheSuccessMessage`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_auth_producer_test.go#L235) | unit/verify | mutant, verified |
| positive | [`TestEapAuthFollowsTheSuccessMessage`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_auth_producer_test.go#L232) | unit/verify | mutant, verified |

### [`RFC7296-2.16-14`](#rfc7296-2.16-14)

Once the protocol exchange defined by the chosen EAP authentication method has successfully terminated, the responder MUST send an EAP payload containing the Success message (§2.16)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEapResultFailureIsSent`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc7296_eap_result_test.go#L81) | unit/verify | mutant, verified |
| positive | [`TestEapResultSuccessIsSent`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc7296_eap_result_test.go#L55) | unit/verify | mutant, verified |

### [`RFC7296-2.16-15`](#rfc7296-2.16-15)

Similarly, if the authentication method has failed, the responder MUST send an EAP payload containing the Failure message (§2.16)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEapResultSuccessIsNotFailure`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc7296_eap_result_test.go#L101) | unit/verify | mutant, verified |
| positive | [`TestEapResultFailureIsSent`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc7296_eap_result_test.go#L78) | unit/verify | mutant, verified |

### [`RFC7296-3.1-13`](#rfc7296-3.1-13)

* I (Initiator) - This bit MUST be set in messages sent by the original initiator of the IKE SA and MUST be cleared in messages sent by the original responder. (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Every call site of initiatorFlag is now product-driven for both original roles: IKE_SA_INIT/IKE_AUTH request and response, INFORMATIONAL responses, IKE rekey request, DPD probes (earlier units), and TestRFC7296InitiatorBitAtEveryRemainingCallSite: writeDelete and sendIKESATeardown Delete requests and startMobikeRequest read off the peer socket, respondMobikeError, buildErrorNotifyResponse, initiateChildRekey, respondChildRekey accepted and INVALID_KE, respondIKERekey accepted and INVALID_KE. Each check asserts I == original-initiator and the R flag, so a site deriving I from direction goes red on a response or on the original responder's request, and a hard-coded value goes red for one role. The older unit's test-built Delete remains but no longer carries the Delete claim alone.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestWp2DPDProbeIBitDiffersByRole`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_wp2_test.go#L276) | unit/verify | mutant, verified |
| positive | [`TestRFC7296InitiatorBitAtEveryRemainingCallSite`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_initiator_bit_sites_test.go#L75) | unit/verify | mutant, verified |
| positive | [`TestRFC7296InitiatorBitFollowsTheOriginalRole`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_initiator_bit_test.go#L34) | unit/verify | mutant, verified |
| positive | [`TestWp2DPDProbeIBitFollowsRole`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_wp2_test.go#L259) | unit/verify | mutant, verified |

### [`RFC7296-3.5-5`](#rfc7296-3.5-5)

A fully-qualified domain name string. An example of an ID_FQDN is "example.com". The string MUST NOT contain any terminators (e.g., NULL, CR, etc.). (§3.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Row now quotes the ID_FQDN entry through its ban (verbatim §3.5; the keyword-free ASCII/IDNA sentence the old weak verdict turned on is out of the span). TestWp2IDTerminatorRefused: a peer ID_FQDN holding NUL, CR or LF is refused by refuseIDTerminators, and ze's own local-id/remote-id holding one is refused by ValidateIdentities (config.go:158), the only path to the ID_FQDN ze sends (encodeIKEID). TestWp2IDWithoutTerminatorAccepted: clean FQDN accepted on both paths, NUL ID_KEY_ID left alone, so neither check refuses everything. Both halves call the validators directly; the call sites remote_id.go:393 and config.go:158 are unasserted. Producer comments at remote_id.go:352 and ipsec/validate.go:181 still quote the invented sentence the row dropped.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestWp2IDWithoutTerminatorAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_wp2_test.go#L342) | unit/verify | mutant, verified |
| positive | [`TestWp2IDTerminatorRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_wp2_test.go#L299) | unit/verify | mutant, verified |

### [`RFC7296-3.5-6`](#rfc7296-3.5-6)

A fully-qualified RFC 822 email address string. An example of a ID_RFC822_ADDR is "jsmith@example.com". The string MUST NOT contain any terminators. (§3.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-01 under owner ruling 5 (ruling 2 reading). Ze never sends an ID_RFC822_ADDR: encodeIKEID (auth.go) emits only ID_IPV4_ADDR, ID_IPV6_ADDR or ID_FQDN, and the config path refuses a local-id/remote-id holding a terminator before it can be sent. The handling of the peer's violation is the refusal: TestWp2IDTerminatorRefused feeds refuseIDTerminators an ID_RFC822_ADDR holding a NUL and asserts refusal; TestWp2IDWithoutTerminatorAccepted is the control, a clean mail address accepted, so a check refusing every identity goes red. Tag labels are inverted relative to ruling 2 (refusal tagged positive, acceptance negative) but the pair is complete and isolated (one NUL octet is the only difference). Both units hold observed-red revert records.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestWp2IDWithoutTerminatorAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_wp2_test.go#L346) | unit/verify | mutant, verified |
| positive | [`TestWp2IDTerminatorRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_wp2_test.go#L303) | unit/verify | mutant, verified |

### [`RFC7296-1.4.1-1`](#rfc7296-1.4.1-1)

When an SA is closed, both members of the pair MUST be closed (that is, deleted). Each endpoint MUST close its incoming SAs and allow the other endpoint to close the other SA in each pair (§1.4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Section 1.4.1: "When an SA is closed, both members of the pair MUST be closed" and "Each endpoint MUST close its incoming SAs and allow the other endpoint to close the other SA in each pair". TestLcyClosingAChildSAClosesBothHalvesAndDeletesOurInbound runs a rekey through handleOwnedInbound over a recording dataplane: the Delete names exactly the retired inbound SPI, and the removed set equals exactly the retired inbound and outbound SPIs, so a missing half or an extra removal is red. It then requires cleanupChild, the session's common teardown, to remove both SPIs of the live pair. TestRFC7296RefusedRekeyAnswerDeletesTheNewPair requires one Delete naming only the new inbound SPI when ze refuses a rekey answer. The negatives take the case just outside the clause, a Child SA that is not being closed: the replacement keeps both SPIs, and the Child SA in use keeps both after a refusal. All four tags carry a recorded break. Both holes the previous verdict named are closed. Scope: cleanupChild is called directly, so the session exits that call it are not each driven here; an exit that skipped it would close neither half, which is not the half-closed pair this clause forbids.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLcyClosingAChildSAClosesBothHalvesAndDeletesOurInbound`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L246) | unit/verify | mutant, verified |
| negative | [`TestRFC7296RefusedRekeyAnswerDeletesTheNewPair`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_refused_delete_test.go#L24) | unit/verify | mutant, verified |
| positive | [`TestLcyClosingAChildSAClosesBothHalvesAndDeletesOurInbound`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L242) | unit/verify | mutant, verified |
| positive | [`TestRFC7296RefusedRekeyAnswerDeletesTheNewPair`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_refused_delete_test.go#L23) | unit/verify | mutant, verified |

### [`RFC7296-1.4.1-4`](#rfc7296-1.4.1-4)

In that case, the responses MUST NOT include Delete payloads for the deleted SAs, since that would result in duplicate deletion and could in theory delete the wrong SA. (§1.4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestDelCrossingDeleteAnswersWithoutAPairedDelete runs the production crossing sequence (recordOwnDelete, send, remove) and asserts the response to the peer's crossing Delete carries no Delete payload; reddens when crossOwnDelete stops detecting the crossing. TestDelWithoutOwnDeleteTheSameRequestIsPaired pins the row's own 'In that case' scope: outside the exception the same Delete draws the paired Delete §1.4.1 requires ('Normally, the response ... will contain Delete payloads for the paired SAs'), so a responder that never pairs cannot pass. The tags on TestLcyInformationalResponseCarriesNoDeletePayload are gone and its stale premise rewritten.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDelWithoutOwnDeleteTheSameRequestIsPaired`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_test.go#L284) | unit/verify | mutant, verified |
| positive | [`TestDelCrossingDeleteAnswersWithoutAPairedDelete`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_test.go#L166) | unit/verify | mutant, verified |

### [`RFC7296-1.4.1-5`](#rfc7296-1.4.1-5)

A node MAY refuse to accept incoming data on half-closed connections but MUST NOT unilaterally close them and reuse the SPIs (§1.4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLcyRetiredSPIsAreNeverReused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L361) | unit/verify | mutant, verified |
| positive | [`TestLcyRetiredSPIsAreNeverReused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L357) | unit/verify | mutant, verified |

### [`RFC7296-2.4-9`](#rfc7296-2.4-9)

If a system creates Child SAs that can fail independently from one another without the associated IKE SA being able to send a delete message, then the system MUST negotiate such Child SAs using separate IKE SAs (§2.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLcyOneChildSALivesUnderOneIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L435) | unit/verify | mutant, verified |
| positive | [`TestLcyOneChildSALivesUnderOneIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L430) | unit/verify | mutant, verified |

### [`RFC7296-2.4-10`](#rfc7296-2.4-10)

If an IKE endpoint chooses to delete Child SAs, it MUST send Delete payloads to the other end notifying it of the deletion (§2.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLcyRetiringAChildSASendsADeletePayload`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L469) | unit/verify | mutant, verified |
| positive | [`TestLcyRetiringAChildSASendsADeletePayload`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_lifecycle_test.go#L466) | unit/verify | mutant, verified |

### [`RFC7296-2.16-5`](#rfc7296-2.16-5)

If EAP methods that do not generate a shared key are used, the AUTH payloads in messages 7 and 8 MUST be generated using SK_pi and SK_pr, respectively (§2.16)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEAPAuthOfKeyDerivingMethodStillUsesTheMSK`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_nonkeying_auth_test.go#L174) | unit/verify | mutant, verified |
| positive | [`TestEAPAuthOfNonKeyDerivingMethodUsesSKpiAndSKpr`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_nonkeying_auth_test.go#L126) | unit/verify | mutant, verified |

### [`RFC7296-2.16-16`](#rfc7296-2.16-16)

EAP methods that do not establish a shared key SHOULD NOT be used, as they are subject to a number of man-in-the-middle attacks [EAPMITM] if these EAP methods are used in other protocols that do not use a server-authenticated tunnel. (§2.16)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Non-compliant behaviour: an IKEv2 exchange selecting an EAP method that establishes no key when the operator did not name one. Positive: TestRFC3748IKEv2EAPModesSelectAKeyDerivingMethod fails ('auth mode %s selected an EAP method that derives no key') for any EAP mode other than AuthEAPMD5 whose newEAPSession session answers false to DerivesKey. Negative: TestRFC3748IKEv2NoAuthModeSelectsAKeylessMethod sweeps every AuthMode value through newEAPSession and startEAPExchange, and assertKeylessModeIsNamedAndAnnounced goes red when a keyless method is reached by an unnamed value or without the adoption warning. The SHOULD NOT is met as a deviation the operator must name, which the warning makes visible.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3748IKEv2NoAuthModeSelectsAKeylessMethod`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_ikev2_method_selection_test.go#L172) | unit/verify | mutant, verified |
| positive | [`TestRFC3748IKEv2EAPModesSelectAKeyDerivingMethod`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_ikev2_method_selection_test.go#L121) | unit/verify | mutant, verified |

### [`RFC7296-3.4-1`](#rfc7296-3.4-1)

The length of the Diffie-Hellman public value for MODP groups MUST be equal to the length of the prime modulus over which the exponentiation was performed, prepending zero bits to the value if necessary (§3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7296MODPShortPublicValueIsRefusedOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_dh_test.go#L91) | unit/verify | mutant, verified |
| positive | [`TestRFC7296MODPPublicValueMatchesModulusLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_dh_test.go#L30) | unit/verify | mutant, verified |

### [`RFC7296-1.3-1`](#rfc7296-1.3-1)

If a CREATE_CHILD_SA exchange includes a KEi payload, at least one of the SA offers MUST include the Diffie-Hellman group of the KEi (§1.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestChildRekeyProposesDiffieHellmanWhenPFSIsEnabled`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_pfs_test.go#L66) | unit/verify | not verified |
| negative | [`TestChildRekeyProposesNoDiffieHellmanWhenPFSIsDisabled`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_pfs_test.go#L100) | unit/verify | mutant, verified |
| negative | [`TestRkyIKERekeyOffersTheKEiGroup`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_test.go#L173) | unit/verify | not verified |
| positive | [`TestChildRekeyProposesDiffieHellmanWhenPFSIsEnabled`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_child_rekey_pfs_test.go#L62) | unit/verify | mutant, verified |
| positive | [`TestRkyIKERekeyOffersTheKEiGroup`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_test.go#L169) | unit/verify | not verified |

### [`RFC7296-2.1-3`](#rfc7296-2.1-3)

The responder MUST never retransmit a response unless it receives a retransmission of the request (§2.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent rejudgment 2027-01-02 by reading the tree, no test and no break run by the auditor. RFC 7296 Section 2.1: 'The responder MUST never retransmit a response unless it receives a retransmission of the request.' The defect of the last verdict is fixed. resendResponderSAInit answers only when the datagram equals the stored IKE_SA_INIT, and SATable.lookupSAInitRequest finds the SA of such a request by its octets, as the section asks. Through deliverDatagram, the same octets from another port draw the first response byte for byte and open no second SA. Another nonce, and a bare header, each with a zero responder SPI and with that of the SA, draw nothing at their source or at the first one, and the intact repeat is then answered. The records turn the comparison on and off. The MOBIKE arm now has both polarities: a repeat with a changed checksum draws nothing and the intact one draws the cached response, with records on both guards. Proven before: a duplicate and an out-of-window request on an owned SA, a duplicate and an unprotected header during EAP, and forged repeats from another port or address on an owned SA, a held successor and an SA not adopted yet. No timer resends a response. The octets are stored before Insert publishes the SA. Limit: without MOBIKE, a forged packet with an Encrypted payload at the cached Message ID, which claims the stored endpoint as its source, still draws the cached response there. Section 2.2 gives the Message ID as what identifies a retransmission, the answer goes to the peer itself, and it is rate limited.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestMobikeRetransmitArmCountsUnprotectedMessage`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/mobike_test.go#L1957) | unit/verify | mutant, verified |
| negative | [`TestEapRtxMidEAPReplayRefusesUnprotected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_retransmit_test.go#L226) | unit/verify | mutant, verified |
| negative | [`TestRFC7296ForgedRepeatFromAnotherSourceDrawsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_established_reply_test.go#L449) | unit/verify | mutant, verified |
| negative | [`TestRFC7296AnotherSAInitWithTheSameSPIDrawsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_handshake_reply_test.go#L357) | unit/verify | mutant, verified |
| negative | [`TestRFC7296ForgedRepeatFromAnotherAddressDrawsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_reply_address_linux_test.go#L144) | unit/verify | mutant, verified |
| negative | [`TestRtxResponderReplaysCachedResponseOnlyForDuplicate`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L209) | unit/verify | mutant, verified |
| positive | [`TestMobikeRetransmitArmCountsUnprotectedMessage`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/mobike_test.go#L1961) | unit/verify | mutant, verified |
| positive | [`TestEapRtxResponderReplaysCachedResponseMidEAP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_retransmit_test.go#L97) | unit/verify | mutant, verified |
| positive | [`TestRFC7296RepeatedSAInitDrawsTheSameResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_handshake_reply_test.go#L312) | unit/verify | mutant, verified |
| positive | [`TestRtxResponderReplaysCachedResponseOnlyForDuplicate`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L206) | unit/verify | mutant, verified |

### [`RFC7296-2.1-4`](#rfc7296-2.1-4)

In that event, the responder MUST ignore the retransmitted request except insofar as it causes a retransmission of the response (§2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEapRtxResponderReplaysCachedResponseMidEAP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_retransmit_test.go#L94) | unit/verify | mutant, verified |
| negative | [`TestRtxResponderReplaysCachedResponseOnlyForDuplicate`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L213) | unit/verify | mutant, verified |
| positive | [`TestEapRtxResponderReplaysCachedResponseMidEAP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_eap_retransmit_test.go#L90) | unit/verify | mutant, verified |
| positive | [`TestRtxResponderReplaysCachedResponseOnlyForDuplicate`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L211) | unit/verify | mutant, verified |

### [`RFC7296-2.1-5`](#rfc7296-2.1-5)

The initiator MUST remember each request until it receives the corresponding response. The responder MUST remember each response until it receives a request whose sequence number is larger than or equal to the sequence number in the response plus its window size (§2.1, §2.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRtxEachSideRemembersWhatItSent`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L150) | unit/verify | not verified |
| negative | [`TestWinDeleteIsRememberedUntilAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_window_test.go#L439) | unit/verify | mutant, verified |
| positive | [`TestRtxEachSideRemembersWhatItSent`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L147) | unit/verify | not verified |
| positive | [`TestWinDeleteIsRememberedUntilAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_window_test.go#L434) | unit/verify | mutant, verified |

### [`RFC7296-2.1-6`](#rfc7296-2.1-6)

If the responder receives a retransmitted request for which it has already forgotten the response, it MUST ignore the request (and not, for example, attempt constructing a new response) (§2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRtxResponderIgnoresRequestWithForgottenResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L275) | unit/verify | mutant, verified |
| positive | [`TestRtxResponderIgnoresRequestWithForgottenResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L272) | unit/verify | mutant, verified |

### [`RFC7296-2.1-7`](#rfc7296-2.1-7)

IKE is a reliable protocol: the initiator MUST retransmit a request until it either receives a corresponding response or deems the IKE SA to have failed (§2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRtxInitiatorResendsUnansweredRekeyRequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L334) | unit/verify | mutant, verified |
| negative | [`TestRtxInitiatorResendsUnansweredSAInit`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L398) | unit/verify | not verified |
| negative | [`TestWinUnansweredRequestFailsTheSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_window_test.go#L346) | unit/verify | mutant, verified |
| positive | [`TestRtxInitiatorResendsUnansweredRekeyRequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L331) | unit/verify | mutant, verified |
| positive | [`TestRtxInitiatorResendsUnansweredSAInit`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L395) | unit/verify | not verified |
| positive | [`TestWinUnansweredRequestFailsTheSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_window_test.go#L341) | unit/verify | mutant, verified |

### [`RFC7296-2.1-8`](#rfc7296-2.1-8)

A retransmission from the initiator MUST be bitwise identical to the original request (§2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRtxRetransmissionIsBitwiseIdenticalAndReusesMessageID`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L448) | unit/verify | mutant, verified |
| positive | [`TestRtxRetransmissionIsBitwiseIdenticalAndReusesMessageID`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L446) | unit/verify | mutant, verified |

### [`RFC7296-2.2-1`](#rfc7296-2.2-1)

Retransmission of a message MUST use the same Message ID as the original message (§2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRtxRetransmissionIsBitwiseIdenticalAndReusesMessageID`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L453) | unit/verify | mutant, verified |
| positive | [`TestRtxRetransmissionIsBitwiseIdenticalAndReusesMessageID`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L451) | unit/verify | mutant, verified |

### [`RFC7296-2.2-2`](#rfc7296-2.2-2)

In the unlikely event that Message IDs grow too large to fit in 32 bits, the IKE SA MUST be closed or rekeyed (§2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestMidInboundCounterFreezesAtTheCeiling`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L217) | unit/verify | not verified |
| negative | [`TestMidNearExhaustionRekeysTheIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L118) | unit/verify | mutant, verified |
| negative | [`TestMidOutboundCounterFreezesAtTheCeiling`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L49) | unit/verify | mutant, verified |
| negative | [`TestMidResponderEstablishDoesNotWrapTheCounter`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L469) | unit/verify | not verified |
| positive | [`TestMidInboundCounterFreezesAtTheCeiling`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L211) | unit/verify | not verified |
| positive | [`TestMidNearExhaustionRekeysTheIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L112) | unit/verify | mutant, verified |
| positive | [`TestMidOutboundCounterFreezesAtTheCeiling`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L42) | unit/verify | mutant, verified |
| positive | [`TestMidResponderEstablishDoesNotWrapTheCounter`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L464) | unit/verify | not verified |

### [`RFC7296-2.2-3`](#rfc7296-2.2-3)

Each endpoint in the IKE Security Association maintains two "current" Message IDs: the next one to be used for a request it initiates and the next one it expects to see in a request from the other end. (§2.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. finishResponderEstablish advances only the inbound counter; responder's first request id 0 is classified as new by the initiator

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestMidResponderEstablishDoesNotWrapTheCounter`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L474) | unit/verify | mutant, verified |
| positive | [`TestResponderFirstRequestMatchesWhatTheInitiatorExpects`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_responder_request_test.go#L35) | unit/verify | mutant, verified |

### [`RFC7296-2.3-2`](#rfc7296-2.3-2)

An IKE endpoint MUST wait for a response to each of its messages before sending a subsequent message unless it has received a SET_WINDOW_SIZE Notify message from its peer (§2.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDPDNoTransportTakesNoWindow`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dpd_liveness_test.go#L106) | unit/verify | not verified |
| negative | [`TestWinOneRequestPerTick`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_window_test.go#L89) | unit/verify | mutant, verified |
| negative | [`TestWinTeardownDoesNotHang`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_window_test.go#L552) | unit/verify | mutant, verified |
| positive | [`TestWinOneRequestPerTick`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_window_test.go#L84) | unit/verify | mutant, verified |
| positive | [`TestWinTeardownDoesNotHang`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_window_test.go#L546) | unit/verify | mutant, verified |

### [`RFC7296-2.3-4`](#rfc7296-2.3-4)

An IKE endpoint MUST NOT exceed the peer's stated window size for transmitted IKE requests (§2.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestWinResponseReleasesSlot`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_window_test.go#L186) | unit/verify | mutant, verified |
| positive | [`TestWinResponseReleasesSlot`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_window_test.go#L180) | unit/verify | mutant, verified |

### [`RFC7296-2.3-5`](#rfc7296-2.3-5)

This Notify message MUST NOT be sent in a response; the invalid request MUST NOT be acknowledged (§2.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOsrOutOfWindowRequestIsNotAcknowledged`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_outstanding_test.go#L188) | unit/verify | mutant, verified |
| positive | [`TestImiNotificationCarriesTheFourOctetMessageID`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_invalidmsgid_test.go#L199) | unit/verify | not verified |
| positive | [`TestOsrOutOfWindowRequestIsNotAcknowledged`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_outstanding_test.go#L182) | unit/verify | mutant, verified |

### [`RFC7296-2.3-7`](#rfc7296-2.3-7)

The data associated with a SET_WINDOW_SIZE notification MUST be 4 octets long and contain the big endian representation of the number of messages the sender promises to keep (§2.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSwzMalformedWindowSizeIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_setwindow_test.go#L139) | unit/verify | not verified |
| negative | [`TestSwzPeerWindowSizeIsRead`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_setwindow_test.go#L104) | unit/verify | not verified |
| negative | [`TestNtfySetWindowSizeDataIsFourOctets`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_notify_test.go#L167) | unit/verify | mutant, verified |
| positive | [`TestSwzPeerWindowSizeIsRead`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_setwindow_test.go#L97) | unit/verify | not verified |
| positive | [`TestNtfySetWindowSizeDataIsFourOctets`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_notify_test.go#L161) | unit/verify | mutant, verified |

### [`RFC7296-2.3-8`](#rfc7296-2.3-8)

An IKE endpoint MUST be prepared to accept and process a request while it has a request outstanding in order to avoid a deadlock in this situation (§2.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestImiHeldWindowSuppressesTheNotification`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_invalidmsgid_test.go#L257) | unit/verify | not verified |
| negative | [`TestOsrOwnerLoopKeepsAForeignWindowHeld`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_outstanding_test.go#L270) | unit/verify | not verified |
| negative | [`TestOsrRequestAcceptedWhileOursIsOutstanding`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_outstanding_test.go#L58) | unit/verify | mutant, verified |
| negative | [`TestOsrRetireOnlyFreesItsOwnWindow`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_outstanding_test.go#L353) | unit/verify | not verified |
| positive | [`TestOsrOwnerLoopRetiresTheStrandedWindow`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_outstanding_test.go#L134) | unit/verify | not verified |
| positive | [`TestOsrRequestAcceptedWhileOursIsOutstanding`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_outstanding_test.go#L51) | unit/verify | mutant, verified |

### [`RFC7296-2.3-9`](#rfc7296-2.3-9)

Sending this notification is OPTIONAL, and notifications of this type MUST be rate limited (§2.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestImiHeldWindowSuppressesTheNotification`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_invalidmsgid_test.go#L253) | unit/verify | not verified |
| negative | [`TestImiUnauthenticatedRequestDrawsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_invalidmsgid_test.go#L143) | unit/verify | mutant, verified |
| positive | [`TestImiNotificationCarriesTheFourOctetMessageID`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_invalidmsgid_test.go#L192) | unit/verify | not verified |
| positive | [`TestImiRateLimitCapsTheNotification`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_invalidmsgid_test.go#L94) | unit/verify | not verified |

### [`RFC7296-2.25-1`](#rfc7296-2.25-1)

When a peer receives a TEMPORARY_FAILURE notification, it MUST NOT immediately retry the operation; it MUST wait so that the sender may complete whatever operation caused the temporary condition (§2.25)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestMidTemporaryFailureDefersTheIKERekey`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L394) | unit/verify | mutant, verified |
| negative | [`TestMidTemporaryFailureDefersTheRetry`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L276) | unit/verify | mutant, verified |
| positive | [`TestMidTemporaryFailureDefersTheIKERekey`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L390) | unit/verify | mutant, verified |
| positive | [`TestMidTemporaryFailureDefersTheRetry`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_msgid_test.go#L268) | unit/verify | mutant, verified |

### [`RFC7296-2.8-5`](#rfc7296-2.8-5)

If an SA has expired or is about to expire and rekeying attempts using the mechanisms described here fail, an implementation MUST close the IKE SA and any associated Child SAs and then MAY start new ones (§2.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRkyExhaustedRekeyClosesTheChildSAs`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_test.go#L243) | unit/verify | mutant, verified |
| positive | [`TestRkyExhaustedRekeyClosesTheChildSAs`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_test.go#L240) | unit/verify | mutant, verified |

### [`RFC7296-2.8-6`](#rfc7296-2.8-6)

After the new equivalent IKE SA is created, the initiator deletes the old IKE SA, and the Delete payload to delete itself MUST be the last request sent over the old IKE SA (§2.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRkyIKERekeyDeleteIsTheLastRequestOnTheOldSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_test.go#L308) | unit/verify | mutant, verified |
| positive | [`TestRkyIKERekeyDeleteIsTheLastRequestOnTheOldSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_test.go#L305) | unit/verify | mutant, verified |

### [`RFC7296-2.8-7`](#rfc7296-2.8-7)

The responder to a CREATE_CHILD_SA MUST be prepared to accept messages on an SA before sending its response to the creation request, so there is no ambiguity for the initiator (§2.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRkyResponderInstallsTheNewChildBeforeItAnswers`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_test.go#L417) | unit/verify | mutant, verified |
| positive | [`TestRkyResponderInstallsTheNewChildBeforeItAnswers`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_test.go#L414) | unit/verify | mutant, verified |

### [`RFC7296-2.8.1-1`](#rfc7296-2.8.1-1)

When there are two SAs eligible to receive packets, a node MUST accept incoming packets through either SA (§2.8.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRkyOldAndNewChildBothReceiveUntilThePeerDeletes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_test.go#L530) | unit/verify | mutant, verified |
| positive | [`TestRkyOldAndNewChildBothReceiveUntilThePeerDeletes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_test.go#L527) | unit/verify | mutant, verified |

### [`RFC7296-2.18-2`](#rfc7296-2.18-2)

The new IKE SA MUST reset its message counters to 0 (§2.18)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRtxRekeyedIKESAResetsMessageCounters`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L546) | unit/verify | mutant, verified |
| positive | [`TestRtxRekeyedIKESAResetsMessageCounters`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_retransmit_test.go#L543) | unit/verify | mutant, verified |

### [`RFC7296-2.18-3`](#rfc7296-2.18-3)

implementations MUST perform a new Diffie-Hellman exchange when rekeying the IKE SA. In other words, an initiator MUST NOT propose the value "NONE" for the Diffie-Hellman transform, and a responder MUST NOT accept such a proposal. (§2.18)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Both roles now proven on the rekey path itself. Initiator: TestRFC7296IKERekeyInitiatorNeverProposesDHNone decrypts the real initiateIKERekey request at the peer and asserts every proposal's D-H transform is the configured group 14 and the KE payload is group 14 (a new exchange); forced toward the violation (configured group NONE) initiateIKERekey returns an error, no bytes, and consumes no message ID. Responder: TestRFC7296IKERekeyResponderRefusesDHNone rewrites only the D-H transform of the real rekey request to NONE, sets local policy to NONE too so nothing else can refuse, and asserts errors.Is ErrDHGroupNone with no SA and no response; the unmodified request is accepted with a new SA. Crypto TestPropDHNoneRefusedForIKESA keeps the NegotiateIKE-level pair. Records: initiateIKERekey, respondIKERekey, NewDHExchange, acceptDHGroup reverts observed red; the crypto-level tags carry none.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPropDHNoneRefusedForIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L309) | unit/verify | mutant, verified |
| negative | [`TestRFC7296IKERekeyInitiatorNeverProposesDHNone`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_dh_test.go#L42) | unit/verify | mutant, verified |
| negative | [`TestRFC7296IKERekeyResponderRefusesDHNone`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_dh_test.go#L93) | unit/verify | mutant, verified |
| positive | [`TestPropDHNoneRefusedForIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L313) | unit/verify | mutant, verified |
| positive | [`TestRFC7296IKERekeyInitiatorNeverProposesDHNone`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_dh_test.go#L38) | unit/verify | mutant, verified |
| positive | [`TestRFC7296IKERekeyResponderRefusesDHNone`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_rekey_dh_test.go#L98) | unit/verify | mutant, verified |

### [`RFC7296-3.16-1`](#rfc7296-3.16-1)

Identifier (1 octet) - Used in PPP to distinguish replayed messages from repeated ones. Since in IKE, EAP runs over a reliable protocol, the Identifier serves no function here. In a response message, this octet MUST be set to match the identifier in the corresponding request. (§3.16)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-11 by an independent judge; row widened to the Identifier item head, obligation 'In a response message, this octet MUST be set to match the identifier in the corresponding request' (RFC 7296 3.16). TestEapfmtResponseIdentifierMatchesRequest drives the EAP peer through Identity, MS-CHAPv2 Challenge and Success with identifiers 200, 7 and 91 and requires each response to echo exactly, so a constant or a counter fails. Peer methods other than MS-CHAPv2 are not sampled. No discrimination record.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEapfmtResponseIdentifierMatchesRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc7296_eap_test.go#L25) | unit/verify | mutant, verified |
| positive | [`TestEapfmtResponseIdentifierMatchesRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc7296_eap_test.go#L20) | unit/verify | mutant, verified |

### [`RFC7296-3.16-2`](#rfc7296-3.16-2)

Length (2 octets, unsigned integer) - The length of the EAP message. MUST be four less than the Payload Length of the encapsulating payload. (§3.16)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-11 by an independent judge; row widened to the Length item head, obligation 'MUST be four less than the Payload Length of the encapsulating payload' (RFC 7296 3.16). TestEapfmtEAPLengthIsFourLessThanPayloadLength reads both lengths off the encoded IKE payload for five body sizes and requires eapLen == payloadLen-4 and eapLen == 4+size, refusing a repeated or copied length; the decoder recovers every data octet. Send side only; no test feeds a received EAP payload whose lengths disagree. No discrimination record.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEapfmtEAPLengthIsFourLessThanPayloadLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_eap_test.go#L52) | unit/verify | mutant, verified |
| positive | [`TestEapfmtEAPLengthIsFourLessThanPayloadLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_eap_test.go#L47) | unit/verify | mutant, verified |

### [`RFC7296-3.16-3`](#rfc7296-3.16-3)

For other codes, the EAP message length MUST be four octets and the Type and Type_Data fields MUST NOT be present. (§3.16)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Success/Failure encode to four octets with no Type; Request keeps Type

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEapfmtSuccessAndFailureCarryNoTypeField`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc7296_eap_test.go#L88) | unit/verify | mutant, verified |
| positive | [`TestEapfmtSuccessAndFailureCarryNoTypeField`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc7296_eap_test.go#L84) | unit/verify | mutant, verified |

### [`RFC7296-3.16-4`](#rfc7296-3.16-4)

In a Response (2) message, Type MUST either be Nak or match the type of the data requested (§3.16)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEapfmtPeerResponseTypeIsNakOrMatchesRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc7296_eap_test.go#L122) | unit/verify | mutant, verified |
| positive | [`TestEapfmtPeerResponseTypeIsNakOrMatchesRequest`](https://github.com/ze-software/ze/blob/main/internal/core/eap/rfc7296_eap_test.go#L118) | unit/verify | mutant, verified |

### [`RFC7296-1.7-2`](#rfc7296-1.7-2)

This document adds the restriction in Section 2.13 that all pseudorandom functions (PRFs) used with IKEv2 MUST take variable- sized keys. (§1.7)

Audit verdict: enforced (the tests do what the requirement demands), fresh. HMAC PRFs accept 1..200-octet keys and consume the key

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPRFTakesVariableSizedKeys`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L20) | unit/verify | mutant, verified |
| positive | [`TestPRFTakesVariableSizedKeys`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L16) | unit/verify | mutant, verified |

### [`RFC7296-2-1`](#rfc7296-2-1)

All IKEv2 implementations MUST be able to send, receive, and process IKE messages that are up to 1280 octets long (§2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestMessageHandles1280Octets`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L56) | unit/verify | mutant, verified |
| positive | [`TestMessageHandles1280Octets`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L52) | unit/verify | mutant, verified |

### [`RFC7296-2.5-1`](#rfc7296-2.5-1)

The minor version number indicates new capabilities, and MUST be ignored by a node with a smaller minor version number, but used for informational purposes by the node with the larger minor version number (§2.5, §3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestMinorVersionIgnoredMajorIsNot`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L104) | unit/verify | mutant, verified |
| positive | [`TestMinorVersionIgnoredMajorIsNot`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L100) | unit/verify | mutant, verified |

### [`RFC7296-2.5-2`](#rfc7296-2.5-2)

If an endpoint receives a message with a higher major version number, it MUST drop the message (§2.5, §3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestHigherMajorVersionDropped`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L119) | unit/verify | mutant, verified |
| positive | [`TestHigherMajorVersionDropped`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L116) | unit/verify | mutant, verified |

### [`RFC7296-2.5-6`](#rfc7296-2.5-6)

Also, for forward compatibility, all fields marked RESERVED MUST be set to zero by an implementation running version 2.0 (§2.5, §3.2, §3.3.1, §3.3.2, §3.5, §3.8, §3.13, §3.15, §3.15.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestConfigAttributeReservedBitSentAsZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_cp_test.go#L130) | unit/verify | not verified |
| negative | [`TestReservedFieldsSentAsZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L151) | unit/verify | mutant, verified |
| positive | [`TestConfigAttributeReservedBitSentAsZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_cp_test.go#L125) | unit/verify | not verified |
| positive | [`TestReservedFieldsSentAsZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L145) | unit/verify | mutant, verified |

### [`RFC7296-2.5-7`](#rfc7296-2.5-7)

Also, for forward compatibility, all fields marked RESERVED MUST be set to zero by an implementation running version 2.0, and their content MUST be ignored by an implementation running version 2.0 (§2.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged under the D-10 corrected row, which now quotes the whole Section 2.5 sentence (set to zero, and content ignored). Receive clause, this row's obligation: TestRFC7296EveryReservedOctetIsIgnoredOnReceipt parses AUTH, KE, ID, TS, CP bodies and Proposal/Transform substructures with every RESERVED octet at 0xff and asserts no error and DeepEqual to the clean decode; TestRFC7296DefinedOctetBesideReservedIsNotIgnored flips the adjacent defined octet and requires a changed decode or a refusal. Set-to-zero clause: the same positive unit asserts the encoder sends each RESERVED octet as zero for those bodies, and the sending obligation is also RFC7296-2.5-6's row. Generic header flags (wire/rfc7296_test.go) and the CP attribute R bit (rfc7296_cp_test.go) keep their tags. Records: payload_auth ReadFrom and payload_ke ReadFrom reverts observed red, re-recorded for the new row text.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestConfigAttributeReservedBitIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_cp_test.go#L48) | unit/verify | mutant, verified |
| negative | [`TestRFC7296DefinedOctetBesideReservedIsNotIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_reserved_fields_test.go#L108) | unit/verify | mutant, verified |
| negative | [`TestReservedFieldsIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L213) | unit/verify | mutant, verified |
| positive | [`TestConfigAttributeReservedBitIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_cp_test.go#L38) | unit/verify | mutant, verified |
| positive | [`TestRFC7296EveryReservedOctetIsIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_reserved_fields_test.go#L78) | unit/verify | mutant, verified |
| positive | [`TestReservedFieldsIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L209) | unit/verify | mutant, verified |

### [`RFC7296-2.5-8`](#rfc7296-2.5-8)

Similarly, payload types that are not defined are reserved for future use; implementations of a version where they are undefined MUST skip over those payloads and ignore their contents. (§2.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. undefined payload type decoded as payloadRaw and the chain continues, outer and inner chain; defined type not demoted

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestInnerChainSkipsUndefinedType`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_innerchain_test.go#L144) | unit/verify | not verified |
| negative | [`TestUndefinedPayloadTypeSkipped`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L265) | unit/verify | mutant, verified |
| positive | [`TestInnerChainSkipsUndefinedType`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_innerchain_test.go#L141) | unit/verify | not verified |
| positive | [`TestUndefinedPayloadTypeSkipped`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L261) | unit/verify | mutant, verified |

### [`RFC7296-2.5-9`](#rfc7296-2.5-9)

If the critical flag is set and the payload type is unrecognized, the message MUST be rejected (§2.5, §4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestInnerChainRejectsCriticalUnrecognized`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_innerchain_test.go#L69) | unit/verify | not verified |
| negative | [`TestCriticalUnrecognizedPayloadRejected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L308) | unit/verify | mutant, verified |
| positive | [`TestInnerChainRejectsCriticalUnrecognized`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_innerchain_test.go#L65) | unit/verify | not verified |
| positive | [`TestCriticalUnrecognizedPayloadRejected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L305) | unit/verify | mutant, verified |

### [`RFC7296-2.5-11`](#rfc7296-2.5-11)

If the critical flag is not set and the payload type is unsupported, that payload MUST be ignored (§2.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestInnerChainIgnoresNonCriticalUnsupported`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_innerchain_test.go#L98) | unit/verify | not verified |
| negative | [`TestNonCriticalUnsupportedPayloadIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L335) | unit/verify | mutant, verified |
| positive | [`TestInnerChainIgnoresNonCriticalUnsupported`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_innerchain_test.go#L95) | unit/verify | not verified |
| positive | [`TestNonCriticalUnsupportedPayloadIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L332) | unit/verify | mutant, verified |

### [`RFC7296-2.5-13`](#rfc7296-2.5-13)

implementations MUST NOT reject as invalid a message with those payloads in any other order. (§2.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Nonce/KE/SA order parses with all three; engine handleAuthResponse accepts unconventional order

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPodAuthResponseAcceptsAuthBeforeIdentity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_payload_order_test.go#L99) | unit/verify | not verified |
| negative | [`TestPayloadOrderNotRejected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L372) | unit/verify | mutant, verified |
| positive | [`TestPodAuthResponseAcceptsAuthBeforeIdentity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_payload_order_test.go#L97) | unit/verify | not verified |
| positive | [`TestPayloadOrderNotRejected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L369) | unit/verify | mutant, verified |

### [`RFC7296-2.5-14`](#rfc7296-2.5-14)

If an endpoint supports major version n, and major version m, it MUST support all versions between n and m (§2.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNATTDispatchAppliesTheSameVersionGate`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_version_test.go#L245) | unit/verify | mutant, verified |
| positive | [`TestSupportedMajorVersionSetIsSingleton`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_version_test.go#L213) | unit/verify | mutant, verified |

### [`RFC7296-2.5-15`](#rfc7296-2.5-15)

If it receives a message with a major version that it supports, it MUST respond with that version number (§2.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestResponderEchoesTheSupportedMajorVersion`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_version_test.go#L262) | unit/verify | mutant, verified |
| positive | [`TestResponderEchoesTheSupportedMajorVersion`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_version_test.go#L256) | unit/verify | mutant, verified |

### [`RFC7296-2.5-16`](#rfc7296-2.5-16)

If they mistakenly (perhaps through an active attacker sending error messages) negotiate to version n, then both will notice that the other side can support a higher version number, and they MUST break the connection and reconnect using version n+1 (§2.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNATTDispatchAppliesTheSameVersionGate`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_version_test.go#L249) | unit/verify | mutant, verified |
| positive | [`TestSupportedMajorVersionSetIsSingleton`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_version_test.go#L218) | unit/verify | mutant, verified |

### [`RFC7296-2.5-17`](#rfc7296-2.5-17)

Payloads sent in IKE response messages MUST NOT have the critical flag set (§2.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestResponsePayloadsAreNeverCritical`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_critical_bit_test.go#L189) | unit/verify | mutant, verified |
| positive | [`TestResponsePayloadsAreNeverCritical`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_critical_bit_test.go#L183) | unit/verify | mutant, verified |

### [`RFC7296-2.5-18`](#rfc7296-2.5-18)

the response to the IKE request containing that payload MUST include a Notify payload UNSUPPORTED_CRITICAL_PAYLOAD, indicating an unsupported critical payload was included. In that Notify payload, the Notification Data contains the one-octet payload type. (§2.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Response side now proven through the real handler: protected INFORMATIONAL requests with an unrecognized critical inner payload (types 200 and 49) draw a response with exactly one notify, UNSUPPORTED_CRITICAL_PAYLOAD, whose Notification Data is the one octet of that type (so the data follows the payload, not a constant). Negative: the same payload with the critical bit clear is answered with no such notify. Wire tags keep the parse error carrying the type and the non-critical demotion.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7296NonCriticalUnknownPayloadDrawsNoUnsupportedCritical`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unsupported_critical_test.go#L59) | unit/verify | mutant, verified |
| negative | [`TestCritUnknownCriticalPayloadNamesItsType`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_critpayload_test.go#L206) | unit/verify | mutant, verified |
| positive | [`TestRFC7296UnsupportedCriticalResponseNamesThePayloadType`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unsupported_critical_test.go#L36) | unit/verify | mutant, verified |
| positive | [`TestCritUnknownCriticalPayloadNamesItsType`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_critpayload_test.go#L201) | unit/verify | mutant, verified |

### [`RFC7296-2.21.2-1`](#rfc7296-2.21.2-1)

Note, however, that request messages that contain an unsupported critical payload, or where the whole message is malformed (rather than just bad payload contents), MUST be rejected in their entirety, and MUST only lead to an UNSUPPORTED_CRITICAL_PAYLOAD or INVALID_SYNTAX Notification sent as a response. (§2.21.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-09-30 (independent judge). Both halves asserted. Unsupported critical payload: rfc7296_inner_error_answers_test.go::TestRFC7296UnsupportedCriticalPayloadDrawsOnlyThatNotify sends a protected INFORMATIONAL whose only inner payload is private type 200 with C=1; the request never reaches the exchange handlers (peerAlive false) and the answer, decrypted under the IKE SA, carries exactly one payload, UNSUPPORTED_CRITICAL_PAYLOAD with data {200}. Malformed message: TestErrInnerParseFailureDrawsInvalidSyntaxAndOuterDrawsNothing (truncated inner chain answered with INVALID_SYNTAX only). Negative: TestCritChainReportsTruncationButNotBadContents (bad payload contents are not a malformed message). Revert record observed red on inbound.go::respondInnerParseError. Re-judged 2026-10-10 (independent judge, mode rejudge): every tagged unit is byte-identical to the judged one (git diff 2d57003d45..HEAD touches only other functions, a const block, and new functions appended to the file), so the verdict stands unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCritChainReportsTruncationButNotBadContents`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_critpayload_test.go#L284) | unit/verify | mutant, verified |
| positive | [`TestRFC7296UnsupportedCriticalPayloadDrawsOnlyThatNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_inner_error_answers_test.go#L89) | unit/verify | mutant, verified |
| positive | [`TestErrInnerParseFailureDrawsInvalidSyntaxAndOuterDrawsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L161) | unit/verify | mutant, verified |
| positive | [`TestCritChainReportsTruncationButNotBadContents`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_critpayload_test.go#L278) | unit/verify | mutant, verified |

### [`RFC7296-2.21.2-2`](#rfc7296-2.21.2-2)

Specifically, a responder may include all the payloads associated with authentication (IDr, CERT, and AUTH) while sending error notifications for the piggybacked exchanges (FAILED_CP_REQUIRED, NO_PROPOSAL_CHOSEN, and so on), and the initiator MUST NOT fail the authentication because of this. (§2.21.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-10 against RFC 7296 S2.21.2 "a responder may include all the payloads associated with authentication (IDr, CERT, and AUTH) while sending error notifications for the piggybacked exchanges (FAILED_CP_REQUIRED, NO_PROPOSAL_CHOSEN, and so on), and the initiator MUST NOT fail the authentication because of this." New unit TestInitiatorKeepsChildlessIKESA takes a real PSK IKE_AUTH response, removes SAr2/TSi/TSr and adds NO_PROPOSAL_CHOSEN with IDr and AUTH untouched: handleAuthResponse must reach StateEstablished, mark the SA childless, log the refusal and send nothing (no Delete). Its negative control flips one AUTH octet in the same response and requires StateDead, so the outcome is decided by AUTH, not by the notify. TestErrInitiatorSurvivesPiggybackedErrorNotify (unchanged) drives NO_PROPOSAL_CHOSEN, FAILED_CP_REQUIRED and TS_UNACCEPTABLE to established and AUTHENTICATION_FAILED to dead. An initiator that failed on the notify or on the missing SAr2 goes red in both. The negatives are controls, since a MUST NOT on the receiver has no violating input. Re-judged 2026-10-10 (independent judge, mode rejudge): every tagged unit is byte-identical to the judged one (git diff 2d57003d45..HEAD touches only other functions, a const block, and new functions appended to the file), so the verdict stands unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestInitiatorKeepsChildlessIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_child_refusal_test.go#L118) | unit/verify | mutant, verified |
| negative | [`TestErrInitiatorSurvivesPiggybackedErrorNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L468) | unit/verify | not verified |
| positive | [`TestInitiatorKeepsChildlessIKESA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_auth_child_refusal_test.go#L115) | unit/verify | mutant, verified |
| positive | [`TestErrInitiatorSurvivesPiggybackedErrorNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L458) | unit/verify | not verified |

### [`RFC7296-2.21.2-3`](#rfc7296-2.21.2-3)

Extension documents may define new error notifications with these semantics, but MUST NOT use them unless the peer has been shown to understand them, such as by using the Vendor ID payload (§2.21.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestMobikeAuthExtensionErrorsRequirePeerUnderstanding`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/mobike_test.go#L141) | unit/verify | mutant, verified |
| positive | [`TestMobikeAuthExtensionErrorsRequirePeerUnderstanding`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/mobike_test.go#L139) | unit/verify | mutant, verified |

### [`RFC7296-2.21.3-1`](#rfc7296-2.21.3-1)

After the IKE SA is authenticated, all requests having errors MUST result in a response notifying the other end of the error (§2.21.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestErrNewChildRequestIsAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L125) | unit/verify | not verified |
| negative | [`TestErrRefusedChildRekeyIsAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L30) | unit/verify | mutant, verified |
| negative | [`TestErrRefusedIKERekeyIsAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L653) | unit/verify | not verified |
| positive | [`TestDelMalformedSPISizeDrawsInvalidSyntax`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_test.go#L224) | unit/verify | not verified |
| positive | [`TestErrNewChildRequestIsAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L121) | unit/verify | not verified |
| positive | [`TestErrRefusedChildRekeyIsAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L23) | unit/verify | mutant, verified |
| positive | [`TestErrRefusedIKERekeyIsAnswered`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L648) | unit/verify | not verified |

### [`RFC7296-2.21.4-1`](#rfc7296-2.21.4-1)

If the message is marked as a response, the node can audit the suspicious event but MUST NOT respond (§2.21.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNtfOutOfSAIgnoresResponses`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L169) | unit/verify | mutant, verified |
| negative | [`TestNtfOutOfSASkipsSAInitAndRateLimits`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L188) | unit/verify | not verified |
| negative | [`ipsec-error-notify-no-loop.ci`](https://github.com/ze-software/ze/blob/main/test/ipsec/ipsec-error-notify-no-loop.ci#L24) | functional/verify | not verified |
| positive | [`TestNtfOutOfSAIgnoresResponses`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L166) | unit/verify | mutant, verified |
| positive | [`TestNtfOutOfSASkipsSAInitAndRateLimits`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L184) | unit/verify | not verified |
| positive | [`ipsec-error-notify-no-loop.ci`](https://github.com/ze-software/ze/blob/main/test/ipsec/ipsec-error-notify-no-loop.ci#L21) | functional/verify | not verified |

### [`RFC7296-2.21.4-2`](#rfc7296-2.21.4-2)

If a response is sent, the response MUST be sent to the IP address and port from where it came with the same IKE SPIs and the Message ID copied. (§2.21.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent rejudgment 2027-01-02 after d630ad2d49, by reading; no test and no break run by the auditor. RFC 7296 Section 2.21.4: 'If a response is sent, the response MUST be sent to the IP address and port from where it came with the same IKE SPIs and the Message ID copied.' The commit added a tag of row 2.11-2 to TestNtfOutOfSAAnswersWithInvalidIKESPI and changed nothing in its body or in the claims of this row. The test reads the answer on the socket that sent the request and requires both SPIs, the Exchange Type, the Response flag and Message ID 7; a second request with other SPIs and Message ID 99 draws an answer with those values. The records set the Message ID to zero and fix the initiator SPI in sendInvalidIKESPI, the one sender of this answer. That function now sends with SendFrom: the destination is still the source of the request, and only the source address of the answer is chosen by Ze, which is row 2.11-2. TestNtfOutOfSAAnswerCarriesTheSocketFraming covers the framing, and ipsec-error-notify-no-loop.ci reads the same fields from a daemon over UDP.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNtfOutOfSAAnswerCarriesTheSocketFraming`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L317) | unit/verify | not verified |
| negative | [`TestNtfOutOfSAAnswersWithInvalidIKESPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L79) | unit/verify | mutant, verified |
| negative | [`ipsec-error-notify-no-loop.ci`](https://github.com/ze-software/ze/blob/main/test/ipsec/ipsec-error-notify-no-loop.ci#L28) | functional/verify | not verified |
| positive | [`TestNtfOutOfSAAnswerCarriesTheSocketFraming`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L313) | unit/verify | not verified |
| positive | [`TestNtfOutOfSAAnswersWithInvalidIKESPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L75) | unit/verify | mutant, verified |
| positive | [`ipsec-error-notify-no-loop.ci`](https://github.com/ze-software/ze/blob/main/test/ipsec/ipsec-error-notify-no-loop.ci#L26) | functional/verify | not verified |

### [`RFC7296-2.21.4-3`](#rfc7296-2.21.4-3)

The response MUST NOT be cryptographically protected (§2.21.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNtfOutOfSAAnswerIsUnprotected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L242) | unit/verify | mutant, verified |
| positive | [`TestNtfOutOfSAAnswerIsUnprotected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L236) | unit/verify | mutant, verified |

### [`RFC7296-2.21.4-4`](#rfc7296-2.21.4-4)

The response MUST NOT be cryptographically protected and MUST contain an INVALID_IKE_SPI Notify payload. (§2.21.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent rejudgment 2027-01-02 after d630ad2d49, by reading; no test and no break run by the auditor. RFC 7296 Section 2.21.4: 'The response MUST NOT be cryptographically protected and MUST contain an INVALID_IKE_SPI Notify payload.' The commit added a tag of row 2.11-2 to TestNtfOutOfSAAnswersWithInvalidIKESPI and changed nothing in its body or in the claims of this row. The test parses the answer and requires exactly one payload, a Notify of type INVALID_IKE_SPI with an empty SPI and no data, so another type, a missing Notify, an extra payload or an Encrypted payload fails it. The negative is a control on the guard: an IKE_SA_INIT to an unknown SPI draws nothing. The records, which the previous note did not have, add a data octet to the Notify and remove the IKE_SA_INIT guard in sendInvalidIKESPI, the one sender of this answer. ipsec-error-notify-no-loop.ci requires the same single Notify from a daemon over UDP. That the answer is in the clear is row 2.21.4-3, with its own test.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNtfOutOfSAAnswersWithInvalidIKESPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L84) | unit/verify | mutant, verified |
| negative | [`ipsec-error-notify-no-loop.ci`](https://github.com/ze-software/ze/blob/main/test/ipsec/ipsec-error-notify-no-loop.ci#L32) | functional/verify | not verified |
| positive | [`TestNtfOutOfSAAnswersWithInvalidIKESPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L82) | unit/verify | mutant, verified |
| positive | [`ipsec-error-notify-no-loop.ci`](https://github.com/ze-software/ze/blob/main/test/ipsec/ipsec-error-notify-no-loop.ci#L30) | functional/verify | not verified |

### [`RFC7296-2.21.4-5`](#rfc7296-2.21.4-5)

A peer receiving such an unprotected Notify payload MUST NOT respond (§2.21.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNtfEmitterIsAFixedPoint`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L291) | unit/verify | mutant, verified |
| negative | [`ipsec-error-notify-no-loop.ci`](https://github.com/ze-software/ze/blob/main/test/ipsec/ipsec-error-notify-no-loop.ci#L37) | functional/verify | not verified |
| positive | [`TestNtfEmitterIsAFixedPoint`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_out_of_sa_test.go#L286) | unit/verify | mutant, verified |
| positive | [`ipsec-error-notify-no-loop.ci`](https://github.com/ze-software/ze/blob/main/test/ipsec/ipsec-error-notify-no-loop.ci#L34) | functional/verify | not verified |

### [`RFC7296-2.21.4-6`](#rfc7296-2.21.4-6)

A peer receiving such an unprotected Notify payload MUST NOT respond and MUST NOT change the state of any existing SAs. (§2.21.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-11 by an independent judge after 87b04ed6cd. RFC 7296 2.21.4: "A peer receiving such an unprotected Notify payload MUST NOT respond and MUST NOT change the state of any existing SAs." This row keeps the state clause (MUST NOT respond is RFC7296-2.21.4-5). The defect the previous verdict named is fixed at the producer: handleAuthResponse and handleEAPResponse (fsm.go) now return on an IKE_AUTH response with no SK payload before touching the SA, where they used to set StateDead. The new TestErrUnprotectedNotifyLeavesHalfOpenSA uses the bytes sendInvalidIKESPI writes (asserted: IKE_AUTH, R bit, one unprotected INVALID_IKE_SPI Notify), delivers them through routeInbound to an initiator SA (newInitiatorSA via testSAWithKeys) in StateAuthSent and in StateEAPInProgress, and asserts no datagram before a sentinel and State, NextMsgID, ExpectedMsgID, RetransmitTime, RetransmitCount and the EAP session unchanged. The mutant record restoring StateDead in the handleAuthResponse drop is observed red; the EAP subtest has no record, but read at the producer handleInbound's StateEAPInProgress arm reaches handleEAPResponse for this input, so a StateDead there fails the State assertion. The handshake arms read no Message ID before the SK check, so the message ID the test picks (sa.NextMsgID) does not weaken it. The established route stays as judged before: TestErrUnprotectedNotifyChangesNoState (positive, unit unchanged) with its SK-protected negative at the same R bit and Message ID, both polarities with mutant records on the inboundInvalid decrypt condition in handleOwnedInbound. Other routes, read at the producer: handleOwnedInbound drops every unprotected message silently (decryptAndParse fails on no SK); handleResponderInbound returns before its state switch on any message with the R bit, which TestNrsResponseNeverDrawsAResponse (tagged RFC7296-3.1-12) pins, untagged here; the initiator StateSAInitSent arm kills the attempt on an IKE_SA_INIT response holding only an error notify, which Section 2.21.1 sanctions ("In an IKE_SA_INIT exchange, any error notification causes the exchange to fail.") and which no keyed SA yet exists for. Residual outside this row: a half-open initiator SA still goes StateDead when an SK payload is present but fails decryption (handleAuthResponse and handleEAPResponse, 'decryption failed'), a forged-SK case, not an unprotected Notify.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestErrUnprotectedNotifyChangesNoState`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L296) | unit/verify | mutant, verified |
| positive | [`TestErrUnprotectedNotifyChangesNoState`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L292) | unit/verify | mutant, verified |
| positive | [`TestErrUnprotectedNotifyLeavesHalfOpenSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_notify_handshake_test.go#L25) | unit/verify | mutant, verified |

### [`RFC7296-2.21.4-7`](#rfc7296-2.21.4-7)

The recipient MUST NOT change the state of any SAs as a result, but may wish to audit the event to aid in diagnosing malfunctions. (§2.21.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-09-30 (independent judge) after the row was narrowed to the MUST NOT sentence, verbatim at RFC 7296 Section 2.21.4: "The recipient MUST NOT change the state of any SAs as a result, but may wish to audit the event to aid in diagnosing malfunctions." The SHOULD-send sentence is RFC7296-2.21.4-8 {gap}. TestErrProtectedInformationalNotifyChangesNoState: a protected INFORMATIONAL carrying INVALID_SELECTORS (the kind of notify a node sends after a suspicious ESP packet) is answered, leaves the IKE SA state unchanged and the Child SA in place; control: the same exchange carrying a Delete does change state. Revert records observed red on inbound.go::handleInformationalOwned. Limit: the Child SA check is pointer identity, so an in-place mutation of the Child SA would not be seen; handleInformationalOwned acts on Delete and MOBIKE notifies only. Re-judged 2026-10-10 (independent judge, mode rejudge): every tagged unit is byte-identical to the judged one (git diff 2d57003d45..HEAD touches only other functions, a const block, and new functions appended to the file), so the verdict stands unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestErrProtectedInformationalNotifyChangesNoState`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L410) | unit/verify | mutant, verified |
| positive | [`TestErrProtectedInformationalNotifyChangesNoState`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L403) | unit/verify | mutant, verified |

### [`RFC7296-2.21.4-8`](#rfc7296-2.21.4-8)

A node receiving a suspicious message from an IP address (and port, if NAT traversal is used) with which it has an IKE SA SHOULD send an IKE Notify payload in an IKE INFORMATIONAL exchange over that SA. (§2.21.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-12-20 after 77cef2b876 moved the new-DPD send in maintainSA (established.go) to the end of the tick, after any owed rekey, so a probe no longer takes the single request window ahead of an overdue rekey. Re-read RFC 7296 Section 2.21.4: 'A node receiving a suspicious message from an IP address (and port, if NAT traversal is used) with which it has an IKE SA SHOULD send an IKE Notify payload in an IKE INFORMATIONAL exchange over that SA.' The suspicious-notify path in maintainSA is unchanged: defer ps.saEndpoint.Store(nil), the top-of-loop ps.publishSAEndpoint(sa), and case suspect := <-ps.suspicious -> ps.informSuspicious(sa, suspect, tr, log); informSuspicious, noteSuspicious, establishedSessionFrom and publishSAEndpoint are unchanged. The five tagged TestSus units in rfc7296_suspicious_test.go are unchanged and prove the protected INVALID_IKE_SPI INFORMATIONAL sent over the matching SA, endpoint and NAT-T port discrimination, exclusion of responses and IKE_SA_INIT, rate limiting, and publication and withdrawal of a moved endpoint.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSusOnlyTheSAEndpointDrawsTheNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_suspicious_test.go#L137) | unit/verify | mutant, verified |
| negative | [`TestSusRateLimitCapsTheNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_suspicious_test.go#L191) | unit/verify | mutant, verified |
| positive | [`TestSusMovedSAEndpointDrawsTheNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_suspicious_test.go#L222) | unit/verify | mutant, verified |
| positive | [`TestSusOutOfSARequestFromSAPeerDrawsProtectedNotify`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_suspicious_test.go#L79) | unit/verify | mutant, verified |
| positive | [`TestSusOwnerLoopPublishesMovedEndpoint`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_suspicious_test.go#L284) | unit/verify | mutant, verified |

### [`RFC7296-3.10.1-1`](#rfc7296-3.10.1-1)

Types in the range 0 - 16383 are intended for reporting errors. An implementation receiving a Notify payload with one of these types that it does not recognize in a response MUST assume that the corresponding request has failed entirely. (§3.10.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. unrecognized error-range notify in an IKE_AUTH response ends the exchange; unrecognized status type ignored and SA establishes Re-judged 2026-10-10 (independent judge, mode rejudge): every tagged unit is byte-identical to the judged one (git diff 2d57003d45..HEAD touches only other functions, a const block, and new functions appended to the file), so the verdict stands unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestErrUnrecognizedNotifyHandling`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L501) | unit/verify | mutant, verified |
| positive | [`TestErrUnrecognizedNotifyHandling`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L497) | unit/verify | mutant, verified |

### [`RFC7296-3.10.1-2`](#rfc7296-3.10.1-2)

Unrecognized error types in a request and status types in a request or response MUST be ignored, and they should be logged (§3.10.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestErrUnrecognizedNotifyHandling`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L508) | unit/verify | mutant, verified |
| negative | [`TestCritNotifyTypeClassification`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_critpayload_test.go#L383) | unit/verify | not verified |
| positive | [`TestErrUnrecognizedNotifyHandling`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L504) | unit/verify | mutant, verified |
| positive | [`TestCritNotifyTypeClassification`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_critpayload_test.go#L379) | unit/verify | not verified |

### [`RFC7296-3.10.1-3`](#rfc7296-3.10.1-3)

To avoid leaking information to someone probing a node, this status MUST be sent in response to any error not covered by one of the other status types. (§3.10.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-09-30 (independent judge). INVALID_SYNTAX for errors no other status type covers, in an authenticated request: truncated inner chain (TestErrInnerParseFailureDrawsInvalidSyntaxAndOuterDrawsNothing) and now Payload Length 0 and 3 (rfc7296_inner_error_answers_test.go::TestRFC7296UncoveredInnerErrorsDrawInvalidSyntax), each answered with exactly one notify, INVALID_SYNTAX, and not dispatched. Every non-critical inner-chain parse error reaches the same single producer, respondInnerParseError, which answers INVALID_SYNTAX unconditionally. An invalid field value (a Delete with the wrong SPI Size) is answered with INVALID_SYNTAX under RFC7296-3.11-2's tests. Negative: an outer parse failure (Message ID and checksum never validated) draws nothing. Revert record observed red on inbound.go::respondInnerParseError. Re-judged 2026-10-10 (independent judge, mode rejudge): every tagged unit is byte-identical to the judged one (git diff 2d57003d45..HEAD touches only other functions, a const block, and new functions appended to the file), so the verdict stands unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestErrInnerParseFailureDrawsInvalidSyntaxAndOuterDrawsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L167) | unit/verify | mutant, verified |
| positive | [`TestRFC7296UncoveredInnerErrorsDrawInvalidSyntax`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_inner_error_answers_test.go#L130) | unit/verify | mutant, verified |
| positive | [`TestErrInnerParseFailureDrawsInvalidSyntaxAndOuterDrawsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_notify_error_test.go#L164) | unit/verify | mutant, verified |

### [`RFC7296-2.6-2`](#rfc7296-2.6-2)

Each endpoint chooses one of the two SPIs and MUST choose them so as to be unique identifiers of an IKE SA (§2.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSPIsAreUniqueIdentifiers`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L285) | unit/verify | mutant, verified |
| positive | [`TestSPIsAreUniqueIdentifiers`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L282) | unit/verify | mutant, verified |

### [`RFC7296-2.6-3`](#rfc7296-2.6-3)

The data associated with this notification MUST be between 1 and 64 octets in length (inclusive) (§2.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCkeEchoedCookieIsBoundedToo`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cookie_test.go#L101) | unit/verify | mutant, verified |
| positive | [`TestCkeMintedCookieIsWithinTheLengthBound`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cookie_test.go#L58) | unit/verify | mutant, verified |

### [`RFC7296-2.6-4`](#rfc7296-2.6-4)

If the IKE_SA_INIT response includes the COOKIE notification, the initiator MUST then retry the IKE_SA_INIT request, and include the COOKIE notification containing the received data as the first payload, and all other payloads unchanged (§2.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCkeCookieIsAbsentWithoutAChallenge`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cookie_test.go#L204) | unit/verify | mutant, verified |
| negative | [`TestBurstOfEqualCookiesDrawsOneRetry`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_sa_init_burst_test.go#L117) | unit/verify | mutant, verified |
| positive | [`TestCkeRetryCarriesCookieFirstAndNothingElseChanged`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cookie_test.go#L140) | unit/verify | mutant, verified |

### [`RFC7296-2.6-5`](#rfc7296-2.6-5)

When one party receives an IKE_SA_INIT request containing a cookie whose contents do not match the value expected, that party MUST ignore the cookie and process the message as if no cookie had been included; usually this means sending a response containing a new cookie (§2.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCkeValidCookieReachesTheHandshake`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cookie_test.go#L258) | unit/verify | mutant, verified |
| positive | [`TestCkeMismatchedCookieIsIgnoredNotRejected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cookie_test.go#L223) | unit/verify | mutant, verified |

### [`RFC7296-2.6.1-1`](#rfc7296-2.6.1-1)

Implementations SHOULD support this shorter exchange, but MUST NOT fail if other implementations do not support this shorter exchange (§2.6.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCkeCookieAndInvalidKECombineWithoutFailing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cookie_test.go#L350) | unit/verify | mutant, verified |
| positive | [`TestCkeSecondCookieReplacesTheFirstWithoutFailing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cookie_test.go#L304) | unit/verify | mutant, verified |

### [`RFC7296-2.10-2`](#rfc7296-2.10-2)

Nonces used in IKEv2 MUST be randomly chosen, MUST be at least 128 bits in size (§2.10)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-29 (independent auditor) after 50c39f6538. RFC 7296 Section 2.10, the 128-bit floor. Send: TestRFC7296EmittedNoncesAreAtLeast128Bits now also measures Ni and Nr in the octets of the built IKE_SA_INIT request and response with its own payload walker, because Ze's decoder refuses a short nonce and hid the length; the four rekey nonces are still read from the decrypted exchanges, six in all, each at least 16 octets. Receive: TestNonceLengthBounds accepts 16 octets and refuses 15 with ErrNonceTooShort. Scope, stated and not hidden: the row's quote also holds 'MUST be randomly chosen', and no unit tagged here fails on a constant nonce. That clause is row RFC7296-2.10-4 word for word, whose tagged unit carries recorded mutants of GenerateNonce's random read in both polarities. This verdict covers the floor alone.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNonceLengthBounds`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L611) | unit/verify | mutant, verified |
| positive | [`TestRFC7296EmittedNoncesAreAtLeast128Bits`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_nonce_floor_test.go#L57) | unit/verify | mutant, verified |
| positive | [`TestNonceLengthBounds`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L609) | unit/verify | mutant, verified |

### [`RFC7296-2.10-3`](#rfc7296-2.10-3)

Nonces used in IKEv2 MUST be randomly chosen, MUST be at least 128 bits in size, and MUST be at least half the key size of the negotiated pseudorandom function (PRF). (§2.10)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-09-30 after the row text was widened to the whole verbatim Section 2.10 sentence (D-10, rfc/corrections/rfc7296.md). The gated clause is the half-PRF-key floor; the random choice is gated by RFC7296-2.10-4 and the 128-bit floor by RFC7296-2.10-2, which quote the leading spans of the same sentence, so this row's tests are judged on the final clause alone. Positive TestRFC7296EmittedNoncesMeetHalfOfEveryPRFKey reads every PRF from the registry and asserts all six emission sites (IKE_SA_INIT Ni/Nr, Child SA rekey Ni/Nr, IKE SA rekey Ni/Nr, rekey nonces off the wire); negative TestRFC7296EmittedNoncesMeetTheLargestPRFBound negotiates prf-hmac-sha2-512 on a rekey and checks the wire Ni/Nr meet 32 octets. Records re-recorded (GenerateNonce revert). Judge's own clause probe: GenerateNonce capped at 16 octets via go test -overlay reddens both units (sha384/sha512 halves), so both discriminate the half-PRF clause, not merely call the producer.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7296EmittedNoncesMeetTheLargestPRFBound`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_nonce_size_test.go#L150) | unit/verify | mutant, verified |
| positive | [`TestRFC7296EmittedNoncesMeetHalfOfEveryPRFKey`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_nonce_size_test.go#L128) | unit/verify | mutant, verified |

### [`RFC7296-2.13-1`](#rfc7296-2.13-1)

For algorithms that accept a variable-length key, a fixed key size MUST be specified as part of the cryptographic transform negotiated (§2.13)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestTransformRegistryStatesKeySizes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L64) | unit/verify | mutant, verified |
| positive | [`TestTransformRegistryStatesKeySizes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L60) | unit/verify | mutant, verified |

### [`RFC7296-2.13-3`](#rfc7296-2.13-3)

The preferred key size MUST be used as the length of SK_d, SK_pi, and SK_pr (§2.13, §2.14)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSKKeyLengthsComeFromTransforms`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L116) | unit/verify | mutant, verified |
| positive | [`TestSKKeyLengthsComeFromTransforms`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L113) | unit/verify | mutant, verified |

### [`RFC7296-2.13-4`](#rfc7296-2.13-4)

Other types of PRFs MUST specify their preferred key size (§2.13)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestTransformRegistryStatesKeySizes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L70) | unit/verify | mutant, verified |
| positive | [`TestTransformRegistryStatesKeySizes`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L67) | unit/verify | mutant, verified |

### [`RFC7296-2.15-1`](#rfc7296-2.15-1)

The management interface by which the shared secret is provided MUST accept ASCII strings of at least 64 octets (§2.15)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPSKAcceptsAtLeast64ASCIIOctets`](https://github.com/ze-software/ze/blob/main/internal/component/ike/ipsec/rfc7296_test.go#L39) | unit/verify | mutant, verified |
| positive | [`TestPSKAcceptsAtLeast64ASCIIOctets`](https://github.com/ze-software/ze/blob/main/internal/component/ike/ipsec/rfc7296_test.go#L34) | unit/verify | mutant, verified |

### [`RFC7296-2.15-2`](#rfc7296-2.15-2)

MUST NOT add a null terminator before using them as shared secrets (§2.15)

Audit verdict: enforced (the tests do what the requirement demands), fresh. The weak finding (use path unexercised) is closed. Parse side: ipsec TestPSKHasNoNullTerminatorAdded (parseAuthConfig keeps the PSK octets, adds and strips nothing). Use side, new engine/rfc7296_psk_terminator_test.go: positive TestRFC7296PSKIsUsedWithoutANullTerminator compares computePSKAuth's AUTH with an independent stdlib HMAC-SHA2-256 prf(prf(secret,'Key Pad for IKEv2'),SignedOctets) over the secret octets alone (equal) and over secret+0x00 (not equal), and verifyPSKAuth accepts the no-terminator AUTH; negative TestRFC7296PSKWithANullTerminatorAddedIsRefused: verifyPSKAuth refuses the AUTH over secret+0x00 with errAuthFailed, so the receiving side adds no terminator either. Producers read: both pass []byte(sa.PeerCfg.Auth.PSK) to computeAuthFromSharedSecret/verifyAuthFromSharedSecret. Records: computePSKAuth and verifyPSKAuth panic reverts observed red. Judge ran both: PASS. Prose defect, not a proof gap: psktermSecret is 65 octets, while its comment and both claims say 64; the claim wording should be corrected (and the records re-recorded) by the author.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7296PSKWithANullTerminatorAddedIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_psk_terminator_test.go#L85) | unit/verify | mutant, verified |
| negative | [`TestPSKHasNoNullTerminatorAdded`](https://github.com/ze-software/ze/blob/main/internal/component/ike/ipsec/rfc7296_test.go#L86) | unit/verify | mutant, verified |
| positive | [`TestRFC7296PSKIsUsedWithoutANullTerminator`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_psk_terminator_test.go#L57) | unit/verify | mutant, verified |
| positive | [`TestPSKHasNoNullTerminatorAdded`](https://github.com/ze-software/ze/blob/main/internal/component/ike/ipsec/rfc7296_test.go#L81) | unit/verify | mutant, verified |

### [`RFC7296-2.17-1`](#rfc7296-2.17-1)

keying material for each Child SA MUST be taken from the expanded KEYMAT using the following rules: o All keys for SAs carrying data from the initiator to the responder are taken before SAs going from the responder to the initiator. (§2.17)

Audit verdict: enforced (the tests do what the requirement demands), fresh. DeriveChildSAKeys slices recomputed prf+ KEYMAT with both initiator keys before responder keys

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestChildSAKeymatOrder`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L227) | unit/verify | mutant, verified |
| positive | [`TestChildSAKeymatOrder`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L219) | unit/verify | mutant, verified |

### [`RFC7296-2.17-2`](#rfc7296-2.17-2)

For ESP and AH, [IPSECARCH] defines the order, namely: the encryption key (if any) MUST be taken from the first bits and the integrity key (if any) MUST be taken from the remaining bits. (§2.17)

Audit verdict: enforced (the tests do what the requirement demands), fresh. encryption key then integrity key per direction, positional, asserted against recomputed KEYMAT

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestChildSAKeymatOrder`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L231) | unit/verify | mutant, verified |
| positive | [`TestChildSAKeymatOrder`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L223) | unit/verify | mutant, verified |

### [`RFC7296-3.1-1`](#rfc7296-3.1-1)

An Encrypted payload MUST be the last payload in a packet (§3.1, §3.14)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSKFollowedByAnotherPayloadIsDropped`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_sk_shape_test.go#L243) | unit/verify | mutant, verified |
| positive | [`TestSKBuiltIsLastOuterPayload`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_sk_shape_test.go#L50) | unit/verify | mutant, verified |

### [`RFC7296-3.1-2`](#rfc7296-3.1-2)

an Encrypted payload MUST NOT contain another Encrypted payload (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Both halves of the MUST NOT, each at Ze's single choke point (buildEncryptedMessageEx seals every protected message, openProtected opens every one; no other non-test caller of the sealers or of decryptSKPayload). Positive: the builder refuses a Delete+SK inner chain with errNestedSKBuild and returns nil, under CBC and GCM, and a Delete+Notify control seals and opens to exactly those two payloads, so the refusal is tied to the nested SK. Negative: a peer-sealed Delete+SK chain (skSealInnerUnchecked, same sealers, no builder check) is not dropped as unauthenticated and is refused with errInnerChain, while the same sealer's Delete alone opens. The negative asserts errInnerChain rather than errNestedSK, but its mutant record (nested check disabled turns it red) shows ParsePayloadChain accepts the nested SK, so the refusal is this rule's. Both polarities carry mutant records against their producers.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSKNestedInTheInnerChainIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_sk_shape_test.go#L289) | unit/verify | mutant, verified |
| positive | [`TestSKBuildRefusesANestedEncryptedPayload`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_sk_shape_test.go#L108) | unit/verify | mutant, verified |

### [`RFC7296-3.1-3`](#rfc7296-3.1-3)

Initiator's SPI (8 octets) - A value chosen by the initiator to identify a unique IKE Security Association. This value MUST NOT be zero. (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Send: GenerateSPI and new SAs asserted non-zero (TestSPIZeroRules, positive, recorded on GenerateSPI). Receive, both dispatchers: TestRFC7296ZeroInitiatorSPIIsDroppedOnReceipt (port 500, dispatchInbound) and TestRFC7296ZeroInitiatorSPIIsDroppedOnTheNATTSocket (port 4500, dispatchNATTInbound, non-ESP marker) each put an SA with a zero Initiator's SPI in the table, so without the guard the zero-iSPI datagram would reach that SA's owner; the following non-zero datagram is delivered (NAT-T: marker stripped). Records are whole-producer reverts (reach); the isolation comes from the zero-iSPI SA in the table. Closure rejudge 2026-10-02: the negative tag on TestSPIZeroRules was removed, since its body never calls dispatchInbound; the negative polarity rests on the two dedicated recorded units above.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7296ZeroInitiatorSPIIsDroppedOnTheNATTSocket`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_zero_ispi_natt_test.go#L33) | unit/verify | mutant, verified |
| negative | [`TestRFC7296ZeroInitiatorSPIIsDroppedOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_zero_ispi_test.go#L34) | unit/verify | mutant, verified |
| positive | [`TestSPIZeroRules`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L201) | unit/verify | mutant, verified |

### [`RFC7296-3.1-4`](#rfc7296-3.1-4)

Responder's SPI (8 octets) - A value chosen by the responder to identify a unique IKE Security Association. This value MUST be zero in the first message of an IKE initial exchange (including repeats of that message including a cookie). (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. First message: TestSPIZeroRules asserts octets 8..15 zero in Ze's IKE_SA_INIT request, non-zero in the response. Cookie repeat: TestRFC7296ResponderSPIIsZeroInTheFirstMessageAndItsCookieRepeat answers a COOKIE challenge whose Responder's SPI is 0909..09, checks the repeat carries the COOKIE notify and the same Initiator's SPI, and asserts octets 8..15 of the repeat are zero, red on a retry that copies the challenge's SPI. Rejudged 2026-10-02: TestSPIZeroRules changed only by the removal of its RFC7296-3.1-3 negative tag lines; the 3.1-4 assertions are unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSPIZeroRules`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L209) | unit/verify | mutant, verified |
| positive | [`TestSPIZeroRules`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L204) | unit/verify | mutant, verified |
| positive | [`TestRFC7296ResponderSPIIsZeroInTheFirstMessageAndItsCookieRepeat`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_spi_cookie_test.go#L32) | unit/verify | mutant, verified |

### [`RFC7296-3.1-5`](#rfc7296-3.1-5)

Implementations based on this version of IKE MUST set the major version to 2 (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestBuiltMessagesCarryVersion2Point0`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L87) | unit/verify | not verified |
| positive | [`TestBuiltMessagesCarryVersion2Point0`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L79) | unit/verify | mutant, verified |

### [`RFC7296-3.1-6`](#rfc7296-3.1-6)

Implementations based on this version of IKE MUST set the minor version to 0 (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestBuiltMessagesCarryVersion2Point0`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L90) | unit/verify | mutant, verified |
| positive | [`TestBuiltMessagesCarryVersion2Point0`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L84) | unit/verify | mutant, verified |

### [`RFC7296-3.1-7`](#rfc7296-3.1-7)

'X' bits MUST be cleared when sending (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. every engine-built message has X bits clear; I and R observed so the mask is not vacuous

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestBuiltMessagesClearXAndVBits`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L332) | unit/verify | not verified |
| positive | [`TestBuiltMessagesClearXAndVBits`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L325) | unit/verify | mutant, verified |

### [`RFC7296-3.1-8`](#rfc7296-3.1-8)

'X' bits MUST be cleared when sending and MUST be ignored on receipt. (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-11 by an independent judge after e855bc0689. RFC 7296 3.1: "'X' bits MUST be cleared when sending and MUST be ignored on receipt." This row keeps the receive clause (the send clause is RFC7296-3.1-7, correction 2026-10-11). The earlier finding (the fresh request bypassed the dispatch site that reads the flags octet) is fixed: TestXBitsIgnoredOnReceipt now calls tryResponderSAInit, which tests pkt.Data[19] at register.go and then routes through handleInbound into handleResponderInbound (responder.go Flags&FlagResponse) and handleSAInitRequest; a protected INFORMATIONAL request with every X bit set goes through handleOwnedInbound (inbound.go isResponse) and must be answered, advance ExpectedMsgID and credit liveness; an IKE_SA_INIT response with the X bits goes through handleInbound (fsm.go StateSAInitSent arm) and must reach auth-sent. Each outcome is exact and matches the clean message, not 'no error'. Negative: the same fresh request with the R bit (not an X bit) is refused with no SA, so the positive is not passing through a flags-blind path; it is a control for the X-bit scope rather than a violation of this clause, which is the only negative an ignore obligation admits. Discrimination: mutant records at register.go tryResponderSAInit (refuse any bit but I: positive red; never refuse R: negative red). The owned and initiator sites carry no record, but by reading a break there that refuses or reclassifies on an X bit leaves the request unanswered or the initiator in sa-init-sent, both asserted. Residual, not a defect: four receive readers are not driven with X bits (fsm.go AUTH-response and EAP-response arms, the established-SA response arm, the out-of-SA guard in sendInvalidIKESPI); every one tests Flags&wire.FlagResponse alone, so the code complies, and the claim enumerates only the three messages it asserts.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestXBitsIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L433) | unit/verify | mutant, verified |
| positive | [`TestXBitsIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L424) | unit/verify | mutant, verified |

### [`RFC7296-3.1-9`](#rfc7296-3.1-9)

R (Response) - This bit indicates that this message is a response to a message containing the same Message ID. This bit MUST be cleared in all request messages and MUST be set in all responses. (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-11 by an independent judge after the row was widened to the R item head. Whole sentence 'This bit MUST be cleared in all request messages and MUST be set in all responses' (RFC 7296 3.1). TestResponseBitMatchesDirection compares the R bit for equality with isResponse on every engine-built message, so a request with R set or a response with R clear fails. TestRFC7296InitiatorIgnoresAResponseWithTheRBitClear feeds handleInbound the responder's real IKE_SA_INIT answer with only the R bit cleared (state stays sa-init-sent), then the untouched answer (advances): isolation by a one-bit difference. Revert records on buildSAInitResponse and handleInbound are reach proofs only.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7296InitiatorIgnoresAResponseWithTheRBitClear`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_response_bit_receive_test.go#L33) | unit/verify | mutant, verified |
| positive | [`TestResponseBitMatchesDirection`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L370) | unit/verify | mutant, verified |

### [`RFC7296-3.1-11`](#rfc7296-3.1-11)

V (Version) - This bit indicates that the transmitter is capable of speaking a higher major version number of the protocol than the one indicated in the major version number field. Implementations of IKEv2 MUST clear this bit when sending and MUST ignore it in incoming messages. (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-11 by an independent judge after 9c536b0e45. RFC 7296 3.1: "Implementations of IKEv2 MUST clear this bit when sending and MUST ignore it in incoming messages." Send clause: the previous gap is closed. A grep of non-test code under internal/component/ike finds exactly five header-flags writers: writeAuthHeaderWithMsgID (auth.go), the IKE_SA_INIT request literal (initiator.go), buildSAInitResponse and sendSAInitNotifyRaw (responder.go), sendInvalidIKESPI (notify_error.go); none copies an incoming flags octet and no non-test code sets wire.FlagVersion. TestBuiltMessagesClearXAndVBits (unit unchanged) samples the first three. The new TestSAInitNotifiesClearXAndVBits drives sendSAInitNotifyRaw through both of its production callers, sendCookieChallenge (COOKIE) and sendSAInitNotify (NO_PROPOSAL_CHOSEN, INVALID_KE_PAYLOAD), and TestInvalidIKESPIClearsXAndVBits drives sendInvalidIKESPI through answerOutOfSA, once with a request carrying V and every X bit so a flags copy would be caught. Each parses the datagram the peer read, pins the notify type (which writer) and the R bit (right octet), and asserts V clear. Mutant records setting wire.FlagVersion in each header literal are observed red. Receive clause unchanged and sound: the V-bit half of TestXBitsIgnoredOnReceipt (negative tag, unit unchanged) drives tryResponderSAInit, handleOwnedInbound and handleInbound with V set and asserts the clean outcome and a major version 2 answer, with a mutant record at tryResponderSAInit. The #2 tag of TestBuiltMessagesClearXAndVBits (the encoder can set V) is an anti-vacuity control, not a second negative. Residual for the reader: the receive readers in the AUTH and EAP response arms mask R alone and are not driven with V set.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestBuiltMessagesClearXAndVBits`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L334) | unit/verify | not verified |
| negative | [`TestXBitsIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L429) | unit/verify | mutant, verified |
| positive | [`TestInvalidIKESPIClearsXAndVBits`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_notify_writers_test.go#L89) | unit/verify | mutant, verified |
| positive | [`TestSAInitNotifiesClearXAndVBits`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_notify_writers_test.go#L62) | unit/verify | mutant, verified |
| positive | [`TestBuiltMessagesClearXAndVBits`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L329) | unit/verify | not verified |

### [`RFC7296-3.1-12`](#rfc7296-3.1-12)

An IKE endpoint MUST NOT generate a response to a message that is marked as being a response (with one exception; see Section 2.21.2) (§3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestNrsResponseNeverDrawsAResponse drives the responder handshake, out-of-SA admission (with a matching source so the flag is the only difference), INFORMATIONAL and CREATE_CHILD_SA paths: a message marked as a response builds and sends nothing, the same message with the flag clear is answered. TestNrsInformationalHandlerRefusesAResponse takes handleInformationalOwned at its own entry point, both ways. TestResponseBitMatchesDirection's moved negative repeats the handshake arm (R-set IKE_SA_INIT leaves the responder idle, the clear one reaches sa-init-received). The Section 2.21.2 exception is not exercised here.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestResponseBitMatchesDirection`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_header_test.go#L374) | unit/verify | mutant, verified |
| negative | [`TestNrsInformationalHandlerRefusesAResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_noresponse_test.go#L257) | unit/verify | mutant, verified |
| negative | [`TestNrsResponseNeverDrawsAResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_noresponse_test.go#L56) | unit/verify | mutant, verified |
| positive | [`TestNrsInformationalHandlerRefusesAResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_noresponse_test.go#L252) | unit/verify | mutant, verified |
| positive | [`TestNrsResponseNeverDrawsAResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_noresponse_test.go#L46) | unit/verify | mutant, verified |

### [`RFC7296-3.2-2`](#rfc7296-3.2-2)

Critical (1 bit) - MUST be set to zero if the sender wants the recipient to skip this payload if it does not understand the payload type code in the Next Payload field of the previous payload. MUST be set to one if the sender wants the recipient to reject this entire message if it does not understand the payload type. MUST be ignored by the recipient if the recipient understands the payload type code. (§3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-11 by an independent judge; row widened to the Critical item head, kept clause 'MUST be ignored by the recipient if the recipient understands the payload type code' (RFC 7296 3.2). TestCriticalBitIgnoredForKnownType (Message.ReadFrom, outer chain) and TestInnerChainIgnoresCriticalOnKnownType (ParsePayloadChain, inner chain) parse a critical Nonce to the same *PayloadNonce and data with no error, so a parser that refused or altered a critical known payload fails. The negatives (critical unknown type refused with ErrUnsupportedCrit) are scoping controls showing the bit is read, not violations of this clause. One known type (Nonce) is sampled; chain.go consults Critical only in the unknown-payload branch. No discrimination record.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestInnerChainIgnoresCriticalOnKnownType`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_innerchain_test.go#L177) | unit/verify | not verified |
| negative | [`TestCriticalBitIgnoredForKnownType`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L417) | unit/verify | mutant, verified |
| positive | [`TestInnerChainIgnoresCriticalOnKnownType`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_innerchain_test.go#L174) | unit/verify | not verified |
| positive | [`TestCriticalBitIgnoredForKnownType`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L414) | unit/verify | mutant, verified |

### [`RFC7296-3.2-3`](#rfc7296-3.2-3)

all implementations MUST understand all payload types defined in this document (§3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. decodePayload yields a concrete type for all sixteen types 33-48; type 204 is ErrUnknownPayload

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestAllDefinedPayloadTypesUnderstood`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L458) | unit/verify | mutant, verified |
| positive | [`TestAllDefinedPayloadTypesUnderstood`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L454) | unit/verify | mutant, verified |

### [`RFC7296-3.2-4`](#rfc7296-3.2-4)

Critical (1 bit) - MUST be set to zero if the sender wants the recipient to skip this payload if it does not understand the payload type code in the Next Payload field of the previous payload. MUST be set to one if the sender wants the recipient to reject this entire message if it does not understand the payload type. MUST be ignored by the recipient if the recipient understands the payload type code. MUST be set to zero for payload types defined in this document. (§3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-11 by an independent judge; row widened to the Critical item head, kept clause 'MUST be set to zero for payload types defined in this document' (RFC 7296 3.2). TestDefinedPayloadTypesAreSentUncritical sweeps the outer and inner chains of every engine-built message and fails on any defined type with Critical set, with a non-vacuity floor; TestEngineSourceNeverSetsTheCriticalField walks the engine source and refuses a literal or assigned Critical, proven against fixtures. The #2 tag (encoder writes 0x80 when asked) is an expressibility control, not a violating input. No discrimination record.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDefinedPayloadTypesAreSentUncritical`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_critical_bit_test.go#L119) | unit/verify | mutant, verified |
| positive | [`TestDefinedPayloadTypesAreSentUncritical`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_critical_bit_test.go#L112) | unit/verify | mutant, verified |
| positive | [`TestEngineSourceNeverSetsTheCriticalField`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_critical_bit_test.go#L385) | unit/verify | not verified |

### [`RFC7296-3.2-5`](#rfc7296-3.2-5)

o Critical (1 bit) - MUST be set to zero if the sender wants the recipient to skip this payload if it does not understand the payload type code in the Next Payload field of the previous payload. (§3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. zero bit on the wire from the encoded bytes; recipient skips as PayloadRaw; set bit refused

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCritSenderZeroBitRequestsSkip`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_critpayload_test.go#L106) | unit/verify | mutant, verified |
| positive | [`TestCritSenderZeroBitRequestsSkip`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_critpayload_test.go#L101) | unit/verify | mutant, verified |

### [`RFC7296-3.2-6`](#rfc7296-3.2-6)

Critical (1 bit) - MUST be set to zero if the sender wants the recipient to skip this payload if it does not understand the payload type code in the Next Payload field of the previous payload. MUST be set to one if the sender wants the recipient to reject this entire message if it does not understand the payload type. (§3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-11 by an independent judge; row widened to the Critical item head, kept clause 'MUST be set to one if the sender wants the recipient to reject this entire message if it does not understand the payload type' (RFC 7296 3.2). TestCritSenderOneBitRequestsWholeMessageRejection asserts the encoded bit is 0x80 when the sender chose rejection and that ReadFrom then rejects the whole message (ErrUnsupportedCrit, zero payloads, the payload type named); the negative asserts the bit is clear and the message accepted when the sender did not choose it. The obligation is met at the wire encoder; no engine path wants a rejection (RFC7296-3.2-4). No discrimination record.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCritSenderOneBitRequestsWholeMessageRejection`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_critpayload_test.go#L159) | unit/verify | mutant, verified |
| positive | [`TestCritSenderOneBitRequestsWholeMessageRejection`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_critpayload_test.go#L155) | unit/verify | mutant, verified |

### [`RFC7296-3.3-3`](#rfc7296-3.3-3)

An SA payload MAY contain multiple proposals. If there is more than one, they MUST be ordered from most preferred to least preferred (§3.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestProposalOrderPreserved`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L514) | unit/verify | mutant, verified |
| positive | [`TestProposalOrderPreserved`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L510) | unit/verify | mutant, verified |

### [`RFC7296-3.3-4`](#rfc7296-3.3-4)

When parsing an SA, an implementation MUST check that the total Payload Length is consistent with the payload's internal lengths and counts (§3.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSAInternalLengthConsistency`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L563) | unit/verify | mutant, verified |
| positive | [`TestSAInternalLengthConsistency`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L559) | unit/verify | mutant, verified |

### [`RFC7296-3.3-5`](#rfc7296-3.3-5)

Each structure MUST have a proposal number one (1) greater than the previous structure. The first Proposal in the initiator's SA payload MUST have a Proposal Num of one (1) (§3.3, §3.3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPropProposalNumbering`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L307) | unit/verify | mutant, verified |
| positive | [`TestPropProposalNumbering`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L303) | unit/verify | mutant, verified |

### [`RFC7296-3.3-6`](#rfc7296-3.3-6)

A transform MUST NOT have multiple attributes of the same type (§3.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPropDuplicateAttributeRejected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L76) | unit/verify | mutant, verified |
| positive | [`TestPropDuplicateAttributeRejected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L80) | unit/verify | mutant, verified |

### [`RFC7296-3.3-7`](#rfc7296-3.3-7)

To propose alternate values for an attribute (for example, multiple key sizes for the AES encryption algorithm), an implementation MUST include multiple transforms with the same Transform Type each with a single Attribute. (§3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Proposer side now proven: the IKE and ESP offers ze builds (buildWireIKEProposals, buildWireESPProposals) for AES-CBC/GCM at 128 and 256, encoded and decoded off the wire, carry both key lengths, every ENCR transform with exactly one Key Length attribute; packing two key lengths into one transform fails it. Ze places each alternate ENCR transform in its own proposal, which meets the clause: multiple ENCR transforms, each with a single attribute. Receive side (TestPropAlternateKeyLengthsUseSeparateTransforms) refuses one transform with two key lengths: the genuine receiving-side negative (R1a).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPropAlternateKeyLengthsUseSeparateTransforms`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L102) | unit/verify | mutant, verified |
| positive | [`TestRFC7296AlternateKeyLengthsAreOfferedAsSeparateTransforms`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_alternate_key_length_test.go#L65) | unit/verify | mutant, verified |
| positive | [`TestPropAlternateKeyLengthsUseSeparateTransforms`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L98) | unit/verify | mutant, verified |

### [`RFC7296-3.3.1-1`](#rfc7296-3.3.1-1)

When a proposal is accepted, the proposal number in the SA payload MUST match the number on the proposal sent that was accepted (§3.3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPropAcceptedProposalNumberMatchesOffer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L47) | unit/verify | mutant, verified |
| positive | [`TestPropAcceptedProposalNumberMatchesOffer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L43) | unit/verify | mutant, verified |

### [`RFC7296-3.3.1-2`](#rfc7296-3.3.1-2)

o SPI Size (1 octet) - For an initial IKE SA negotiation, this field MUST be zero; the SPI is obtained from the outer header. (§3.3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Ze's IKE_SA_INIT proposals carry SPI Size 0; responder kills an initial request with SPI Size 8 and answers nothing

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSpzInitialIKESANegotiationNeedsZeroSPISize`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_spisize_test.go#L45) | unit/verify | not verified |
| negative | [`TestPropSPISizeMatchesProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L254) | unit/verify | mutant, verified |
| positive | [`TestSpzInitialIKESANegotiationNeedsZeroSPISize`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_spisize_test.go#L49) | unit/verify | not verified |
| positive | [`TestPropSPISizeMatchesProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L250) | unit/verify | mutant, verified |

### [`RFC7296-3.3.3-1`](#rfc7296-3.3.3-1)

A compliant implementation MUST understand all mandatory and optional types for each protocol it supports (§3.3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. transformTypeUnderstood per protocol matches the Section 3.3.3 table; engine refuses ESN in an IKE proposal. Re-judged 2026-09-30 (leftovers): TestTftUnknownTransformTypeMakesProposalUnacceptable changed only by the two added RFC7296-3.3.2-1 tag lines; body identical to HEAD, judge ran it: PASS; verdict unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPropTransformTypesUnderstoodPerProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L76) | unit/verify | mutant, verified |
| negative | [`TestTftUnknownTransformTypeMakesProposalUnacceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transformtype_test.go#L37) | unit/verify | not verified |
| positive | [`TestPropTransformTypesUnderstoodPerProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L70) | unit/verify | mutant, verified |
| positive | [`TestTftUnknownTransformTypeMakesProposalUnacceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transformtype_test.go#L40) | unit/verify | not verified |

### [`RFC7296-3.3.4-2`](#rfc7296-3.3.4-2)

Upon receipt of a payload with a set of Transform IDs, the implementation MUST compare the transmitted Transform IDs against those locally configured via the management controls, to verify that the proposed suite is acceptable based on local policy (§3.3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPropTransformIDsComparedAgainstLocalPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L125) | unit/verify | mutant, verified |
| positive | [`TestPropTransformIDsComparedAgainstLocalPolicy`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L119) | unit/verify | mutant, verified |

### [`RFC7296-3.3.4-3`](#rfc7296-3.3.4-3)

The implementation MUST reject SA proposals that are not authorized by these IKE suite controls (§3.3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPropUnauthorizedProposalRejected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L161) | unit/verify | mutant, verified |
| positive | [`TestPropUnauthorizedProposalRejected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L157) | unit/verify | mutant, verified |

### [`RFC7296-3.3.5-1`](#rfc7296-3.3.5-1)

Attributes described as fixed length MUST NOT be encoded using the variable-length encoding unless that length exceeds two bytes (§3.3.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPropFixedLengthAttributeRejectsTLVEncoding`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L132) | unit/verify | mutant, verified |
| positive | [`TestPropFixedLengthAttributeRejectsTLVEncoding`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L136) | unit/verify | mutant, verified |

### [`RFC7296-3.3.5-2`](#rfc7296-3.3.5-2)

Variable-length attributes MUST NOT be encoded as fixed-length even if their value can fit into two octets (§3.3.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPropVariableLengthAttributeRejectsTVEncoding`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L156) | unit/verify | mutant, verified |
| positive | [`TestPropVariableLengthAttributeRejectsTVEncoding`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L161) | unit/verify | mutant, verified |

### [`RFC7296-3.3.5-3`](#rfc7296-3.3.5-3)

The Key Length attribute specifies the key length in bits (MUST use network byte order) (§3.3.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. 256 encodes 01 00; swapped octets read as 1

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPropKeyLengthUsesNetworkByteOrder`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L187) | unit/verify | mutant, verified |
| positive | [`TestPropKeyLengthUsesNetworkByteOrder`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L184) | unit/verify | mutant, verified |

### [`RFC7296-3.3.5-4`](#rfc7296-3.3.5-4)

The Key Length attribute MUST NOT be used with transforms that use a fixed-length key (§3.3.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPropKeyLengthRejectedOnFixedKeyTransform`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L219) | unit/verify | mutant, verified |
| positive | [`TestPropKeyLengthRejectedOnFixedKeyTransform`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_sa_test.go#L223) | unit/verify | mutant, verified |

### [`RFC7296-3.3.5-5`](#rfc7296-3.3.5-5)

o Some transforms specify that the Key Length attribute MUST be always included (omitting the attribute is not allowed, and proposals not containing it MUST be rejected). (§3.3.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Whole row proven. Sender clause (MUST be always included): new TestRFC7296OffersAlwaysCarryTheRequiredKeyLength builds the IKE offer (buildWireIKEProposals) and the ESP offer (espProposalToWire) for all 10 configurable AES ciphers (CBC, GCM, CCM 8/12/16 at 128/256) and asserts exactly one Key Length attribute equal to the configured size; an omitted, duplicated or wrong attribute is red (single-polarity by nature: a builder has no violating input). Receiver clause (proposals not containing it MUST be rejected): crypto TestPropKeyLengthRequiredTransformRejectedWithoutIt, AES-CBC/CTR offers without the attribute refused with ErrKeyLengthMissing and accepted with it. Ze builds no AES-CTR offer. Records: encAttrs revert observed red on the sender unit; the crypto receiver tags carry no record.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPropKeyLengthRequiredTransformRejectedWithoutIt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L188) | unit/verify | mutant, verified |
| positive | [`TestPropKeyLengthRequiredTransformRejectedWithoutIt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L193) | unit/verify | mutant, verified |
| positive | [`TestRFC7296OffersAlwaysCarryTheRequiredKeyLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_keylength_sender_test.go#L52) | unit/verify | mutant, verified |

### [`RFC7296-3.3.6-4`](#rfc7296-3.3.6-4)

If the responder receives a proposal that contains a Transform Type it does not understand, or a proposal that is missing a mandatory Transform Type, it MUST consider this proposal unacceptable; however, other proposals in the same SA payload are processed as usual (§3.3.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPropProposalMissingMandatoryTransformTypeUnacceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L247) | unit/verify | not verified |
| negative | [`TestRFC7296ResponderRefusesESPOfferMissingESN`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_esp_mandatory_type_test.go#L14) | unit/verify | mutant, verified |
| negative | [`TestResponderIKERekeyRefusesProposalWithESN`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go#L161) | unit/verify | mutant, verified |
| negative | [`TestTftForeignTransformTypeRefusedInESPOffer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transformtype_test.go#L79) | unit/verify | not verified |
| negative | [`TestTftUnknownTransformTypeMakesProposalUnacceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transformtype_test.go#L29) | unit/verify | not verified |
| positive | [`TestPropProposalMissingMandatoryTransformTypeUnacceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L253) | unit/verify | not verified |
| positive | [`TestRFC7296ResponderRefusesESPOfferMissingESN`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_esp_mandatory_type_test.go#L22) | unit/verify | mutant, verified |
| positive | [`TestResponderIKERekeyRefusesProposalWithESN`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go#L164) | unit/verify | mutant, verified |
| positive | [`TestResponderRefusesIKESAProposalWithESN`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_ike_esn_refusal_test.go#L56) | unit/verify | mutant, verified |
| positive | [`TestTftForeignTransformTypeRefusedInESPOffer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transformtype_test.go#L82) | unit/verify | not verified |
| positive | [`TestTftUnknownTransformTypeMakesProposalUnacceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transformtype_test.go#L34) | unit/verify | not verified |

### [`RFC7296-3.3.6-5`](#rfc7296-3.3.6-5)

Similarly, if the responder receives a transform that it does not understand, or one that contains a Transform Attribute it does not understand, it MUST consider this transform unacceptable; other transforms with the same Transform Type are processed as usual. (§3.3.6)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), fresh. Re-judged 2026-12-30 by reading; no break was observed by this judge. The change that made this stale (the espDHMatch argument in 8f1fdef1cb) costs nothing, and the first half stands: TestRFC7296UnacceptableTransformAloneRefusesTheProposal refuses an unknown ENCR id and an unknown attribute on each IKE and ESP type, each beside an accepted control. The second half does not hold in the code, and the tests cannot see it. Section 3.3.6: "other transforms with the same Transform Type are processed as usual." appendIKECombinations (initiator.go) drops a transform with an unknown attribute, but keeps one with an unknown Transform ID in the cross product, and stops at maxIKECombinations = 64 with ENCR turning slowest. An IKE proposal listing an unknown ENCR id first, then an ENCR ze runs, with 4 PRF, 4 INTEG and 4 D-H transforms, spends all 64 places on the unknown id: the understood sibling is never tried and the offer is refused NO_PROPOSAL_CHOSEN. Every tagged positive puts one unacceptable transform beside one sibling in an otherwise single-valued proposal, so the expansion never exceeds 2 and the cap is never reached. The ESP reader (espProposalMatchESN) has no cross product and is not affected. The earlier enforced verdict judged the drop and the refusal and did not weigh the cap. Closes with a producer fix that keeps transforms ze cannot use from consuming the cap, and a positive in rfc7296_unknown_transform_test.go that sends the offer above through wireProposalsToIKE and crypto.NegotiateIKE and requires the understood ENCR to be selected, red before the fix.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPropUnknownTransformIDMakesTransformUnacceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L283) | unit/verify | mutant, verified |
| negative | [`TestAltUnusableAlternativesAreStillRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transform_alternatives_test.go#L89) | unit/verify | mutant, verified |
| negative | [`TestRFC7296UnacceptableTransformAloneRefusesTheProposal`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unknown_transform_test.go#L140) | unit/verify | mutant, verified |
| positive | [`TestPropUnknownTransformIDMakesTransformUnacceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L287) | unit/verify | mutant, verified |
| positive | [`TestAltDHAlternativesAreBothOffered`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_transform_alternatives_test.go#L52) | unit/verify | mutant, verified |
| positive | [`TestRFC7296UnacceptableTransformLeavesSiblingsOnOffer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unknown_transform_test.go#L91) | unit/verify | mutant, verified |

### [`RFC7296-3.3.6-7`](#rfc7296-3.3.6-7)

Any attributes of a selected transform MUST be returned unmodified (§3.3.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPropSelectedTransformAttributesUnmodified`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L218) | unit/verify | mutant, verified |
| positive | [`TestPropSelectedTransformAttributesUnmodified`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L214) | unit/verify | mutant, verified |

### [`RFC7296-3.9-1`](#rfc7296-3.9-1)

The size of the Nonce Data MUST be between 16 and 256 octets, inclusive (§3.9)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNonceLengthBounds`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L607) | unit/verify | mutant, verified |
| positive | [`TestNonceLengthBounds`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L604) | unit/verify | mutant, verified |

### [`RFC7296-3.10-3`](#rfc7296-3.10-3)

For a notification concerning the IKE SA, the SPI Size MUST be zero and the field must be empty. (§3.10)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Producer side now proven: every notify of the IKE_SA_INIT request ze builds and the UNSUPPORTED_CRITICAL_PAYLOAD error answer ze sends, decoded off the wire, carry SPI Size 0 and no SPI octets (error data exactly one octet). Negative (R1b): an IKE-SA notify struct naming Protocol ID 1 and SPI Size 8 with no SPI octets is still encoded with SPI Size 0 and an empty SPI field. Engine notify producers read: only REKEY_SA (a Child SA notify, rekey.go) sets an SPI. INITIAL_CONTACT is not driven end to end; it uses the same WriteTo. Wire TestNotifyIKESAHasEmptySPI kept.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7296IKESANotifyWithAnSPISizeButNoSPIIsSentEmpty`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_ikesa_notify_spi_test.go#L82) | unit/verify | mutant, verified |
| negative | [`TestNotifyIKESAHasEmptySPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L639) | unit/verify | mutant, verified |
| positive | [`TestRFC7296IKESANotifiesZeSendsCarryNoSPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_ikesa_notify_spi_test.go#L58) | unit/verify | mutant, verified |
| positive | [`TestNotifyIKESAHasEmptySPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L633) | unit/verify | mutant, verified |

### [`RFC7296-3.10-4`](#rfc7296-3.10-4)

For notifications concerning Child SAs, this field MUST contain either (2) to indicate AH or (3) to indicate ESP. (§3.10)

Audit verdict: enforced (the tests do what the requirement demands), fresh. SPI-bearing notify with AH/ESP round-trips; Protocol ID 0,1,4,255 beside an SPI refused with ErrNotifyProtocolID

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNtfyChildSAProtocolIDIsAHOrESP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_notify_test.go#L14) | unit/verify | mutant, verified |
| positive | [`TestNtfyChildSAProtocolIDIsAHOrESP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_notify_test.go#L9) | unit/verify | mutant, verified |

### [`RFC7296-3.10-5`](#rfc7296-3.10-5)

If the SPI field is empty, this field MUST be sent as zero and MUST be ignored on receipt. (§3.10)

Audit verdict: enforced (the tests do what the requirement demands), fresh. WriteTo zeroes Protocol ID for an empty SPI; ReadFrom discards it; kept when an SPI is present

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNtfyEmptySPIProtocolIDIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_notify_test.go#L117) | unit/verify | not verified |
| negative | [`TestNtfyEmptySPISendsProtocolIDZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_notify_test.go#L65) | unit/verify | mutant, verified |
| positive | [`TestNtfyEmptySPIProtocolIDIgnoredOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_notify_test.go#L113) | unit/verify | not verified |
| positive | [`TestNtfyEmptySPISendsProtocolIDZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_notify_test.go#L60) | unit/verify | mutant, verified |

### [`RFC7296-3.11-1`](#rfc7296-3.11-1)

each SPI MUST be for the same protocol. Mixing of protocol identifiers MUST NOT be performed in the Delete payload. (§3.11)

Audit verdict: enforced (the tests do what the requirement demands), fresh. PayloadDelete holds one ProtocolID by construction; two protocols need two payloads

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDeletePayloadSingleProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L684) | unit/verify | mutant, verified |
| positive | [`TestDeletePayloadSingleProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L680) | unit/verify | mutant, verified |

### [`RFC7296-3.11-2`](#rfc7296-3.11-2)

SPI Size (1 octet) - Length in octets of the SPI as defined by the protocol ID. It MUST be zero for IKE (SPI is in message header) or four for AH and ESP. (§3.11)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC7296DeleteWrongSPISizeForItsProtocolIsRefused drives IKE size 4, AH 0 and 8, ESP 0 through handleInformationalOwned: exactly one INVALID_SYNTAX, no Delete, no SA removed, no reestablish. Each case reddens under the break of its own deleteMalformed arm. TestRFC7296DeleteSPISizeFixedForItsProtocolIsAccepted: IKE 0 and AH 4 draw no notify, so the refusal is per-protocol size and not a refusal of IKE/AH Deletes. The older ESP-size-3 units and the wire units carry no discrimination record; the wire negative (truncation) proves a neighbouring rule.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7296DeleteWrongSPISizeForItsProtocolIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_spi_size_test.go#L21) | unit/verify | mutant, verified |
| negative | [`TestDelMalformedSPISizeDrawsInvalidSyntax`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_test.go#L221) | unit/verify | mutant, verified |
| negative | [`TestDeleteSPISizeByProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L733) | unit/verify | mutant, verified |
| positive | [`TestRFC7296DeleteSPISizeFixedForItsProtocolIsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_spi_size_test.go#L71) | unit/verify | mutant, verified |
| positive | [`TestDelWellFormedSPISizeIsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_delete_test.go#L261) | unit/verify | mutant, verified |
| positive | [`TestDeleteSPISizeByProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L729) | unit/verify | mutant, verified |

### [`RFC7296-3.12-2`](#rfc7296-3.12-2)

Unfamiliar Vendor IDs MUST be ignored (§3.12)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestVendorIDIgnoredButPreserved`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L774) | unit/verify | mutant, verified |
| positive | [`TestVendorIDIgnoredButPreserved`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L766) | unit/verify | mutant, verified |

### [`RFC7296-3.12-3`](#rfc7296-3.12-3)

Writers of documents who wish to extend this protocol MUST define a Vendor ID payload to announce the ability to implement the extension in the document (§3.12)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestVendorIDIgnoredButPreserved`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L776) | unit/verify | not verified |
| positive | [`TestVendorIDIgnoredButPreserved`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_test.go#L770) | unit/verify | mutant, verified |

### [`RFC7296-3.12-4`](#rfc7296-3.12-4)

A Vendor ID payload MUST NOT change the interpretation of any information defined in this specification (i.e., the critical bit MUST be set to 0) (§3.12)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestVendorIDDoesNotChangeInterpretation`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_critical_bit_test.go#L265) | unit/verify | mutant, verified |
| positive | [`TestVendorIDDoesNotChangeInterpretation`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_critical_bit_test.go#L256) | unit/verify | mutant, verified |

### [`RFC7296-3.14-2`](#rfc7296-3.14-2)

Senders MUST select a new unpredictable IV for every message (§3.14)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSKSelectsFreshIVPerMessage`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_encrypt_test.go#L148) | unit/verify | not verified |
| positive | [`TestSKSelectsFreshIVPerMessage`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_encrypt_test.go#L144) | unit/verify | mutant, verified |

### [`RFC7296-3.14-3`](#rfc7296-3.14-3)

Initialization Vector - For CBC mode ciphers, the length of the initialization vector (IV) is equal to the block length of the underlying encryption algorithm. Senders MUST select a new unpredictable IV for every message; recipients MUST accept any value. (§3.14)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-11 by an independent judge after the fix round (2691e815b1); only the positive's claim comment changed. RFC 7296 3.14: "Senders MUST select a new unpredictable IV for every message; recipients MUST accept any value." This row's tests carry the recipient clause (the sender clause is RFC7296-3.14-2). TestSKAcceptsAnyIVOnReceipt now claims the three IVs it sends (all-zero, all-ones, ascending) and decrypts each to the exact single Delete payload through decryptAndParse; its claim points the repeated IV to TestRFC7296RecipientAcceptsAnIVTheSenderShouldNotHaveChosen, which decrypts a repeated IV and the previous final ciphertext block used as IV, the inputs a policing recipient would refuse. Claim and body now agree; the earlier defect is resolved. Revert records on auth.go::decryptSKPayload for both units.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7296RecipientAcceptsAnIVTheSenderShouldNotHaveChosen`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_iv_receive_test.go#L30) | unit/verify | mutant, verified |
| positive | [`TestSKAcceptsAnyIVOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_encrypt_test.go#L189) | unit/verify | mutant, verified |

### [`RFC7296-3.14-4`](#rfc7296-3.14-4)

Padding MAY contain any value chosen by the sender, and MUST have a length that makes the combination of the payloads, the Padding, and the Pad Length to be a multiple of the encryption block size (§3.14)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSKPaddingAlignsAndChecksumCoversCiphertext`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_encrypt_test.go#L255) | unit/verify | not verified |
| positive | [`TestSKPaddingAlignsAndChecksumCoversCiphertext`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_encrypt_test.go#L246) | unit/verify | mutant, verified |

### [`RFC7296-3.14-5`](#rfc7296-3.14-5)

the recipient MUST accept any length that results in proper alignment (§3.14)

Audit verdict: enforced (the tests do what the requirement demands), fresh. minimum pad and +16/+32 accepted; over-long Pad Length refused with a valid MAC

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSKAcceptsAnyAligningPadLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_encrypt_test.go#L333) | unit/verify | mutant, verified |
| positive | [`TestSKAcceptsAnyAligningPadLength`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_encrypt_test.go#L329) | unit/verify | mutant, verified |

### [`RFC7296-3.14-6`](#rfc7296-3.14-6)

The checksum MUST be computed over the encrypted message (§3.14)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-11 by an independent judge because the unit TestSKAcceptsAnyIVOnReceipt moved; the move is a claim comment for RFC7296-3.14-3 only, and its RFC7296-3.14-6 negative claim and body are unchanged. RFC 7296 3.14: "The checksum MUST be computed over the encrypted message." The proof rests on the dedicated pair: TestRFC7296ChecksumIsTheHMACOfTheEncryptedMessage recomputes HMAC-SHA2-256-128 under SK_ai outside Ze over header, SK header, IV and ciphertext and requires Ze's ICV to equal it, and TestRFC7296ChecksumOverThePlaintextIsRefused refuses an ICV computed over the plaintext while the same construction over the ciphertext is accepted. TestSKAcceptsAnyIVOnReceipt's negative (a flipped final ICV octet refused) and TestSKPaddingAlignsAndChecksumCoversCiphertext add integrity-refusal floors only; a plaintext-MAC implementation would also refuse a flipped octet, so those units alone would not discriminate the scope, but the pair above does.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7296ChecksumOverThePlaintextIsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_checksum_scope_test.go#L75) | unit/verify | mutant, verified |
| negative | [`TestSKAcceptsAnyIVOnReceipt`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_encrypt_test.go#L193) | unit/verify | mutant, verified |
| negative | [`TestSKPaddingAlignsAndChecksumCoversCiphertext`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_encrypt_test.go#L258) | unit/verify | mutant, verified |
| positive | [`TestRFC7296ChecksumIsTheHMACOfTheEncryptedMessage`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_checksum_scope_test.go#L50) | unit/verify | mutant, verified |
| positive | [`TestSKPaddingAlignsAndChecksumCoversCiphertext`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_encrypt_test.go#L250) | unit/verify | mutant, verified |

### [`RFC7296-3.14-7`](#rfc7296-3.14-7)

Peers MUST NOT negotiate transforms for which no such specification exists (§3.14)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPropUnspecifiedTransformRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L332) | unit/verify | mutant, verified |
| positive | [`TestPropUnspecifiedTransformRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L336) | unit/verify | mutant, verified |

### [`RFC7296-5-2`](#rfc7296-5-2)

Though the security of negotiated Child SAs does not depend on the strength of the encryption and integrity protection negotiated in the IKE SA, implementations MUST NOT negotiate NONE as the IKE integrity protection algorithm or ENCR_NULL as the IKE encryption algorithm. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-09-30. RFC 7296 Section 5: 'implementations MUST NOT negotiate NONE as the IKE integrity protection algorithm or ENCR_NULL as the IKE encryption algorithm.' The earlier residual is closed: the negative in TestRFC7296NegotiationRefusesNullIntegrityAndNullCipher now asserts errors.Is ErrProposalIncomplete for AUTH_NONE beside AES-CBC and ErrTransformUnspecified for ENCR_NULL, on both NegotiateIKE (responder) and VerifyAcceptedIKE (initiator), with policy holding the identical proposal; its positive accepts AES-CBC/HMAC-SHA2-256-128 on both. TestIKENeverNegotiatesNullAlgorithms keeps only its positive tag (the lookups refuse none/null, so ze cannot build a null proposal); its trailing block is now labelled a control, which it is. Three records observed red. Judge's own probe: removing the AUTH_NONE clause of ikeProposalComplete via go test -overlay reddens the negative on both sides.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7296NegotiationRefusesNullIntegrityAndNullCipher`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_null_negotiation_test.go#L31) | unit/verify | mutant, verified |
| positive | [`TestRFC7296NegotiationRefusesNullIntegrityAndNullCipher`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_null_negotiation_test.go#L36) | unit/verify | mutant, verified |
| positive | [`TestIKENeverNegotiatesNullAlgorithms`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_test.go#L300) | unit/verify | mutant, verified |

### [`RFC7296-5-3`](#rfc7296-5-3)

For this reason, a PRF whose output is less than 128 bits (e.g., 3DES-CBC) MUST NOT be used with this protocol. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. NegotiateIKE refuses a registered 64-bit PRF; prfOutputAcceptable floor at 128; every specified PRF at or above it

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPrfFloorRefusesOutputBelow128Bits`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_prffloor_test.go#L14) | unit/verify | mutant, verified |
| negative | [`TestPropPRFOutputBelow128BitsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L361) | unit/verify | not verified |
| positive | [`TestPrfFloorRefusesOutputBelow128Bits`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_prffloor_test.go#L18) | unit/verify | mutant, verified |
| positive | [`TestPropPRFOutputBelow128BitsRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/crypto/rfc7296_proposal_test.go#L366) | unit/verify | not verified |

### [`RFC7296-2.19-1`](#rfc7296-2.19-1)

Since the IKE_AUTH exchange creates an IKE SA and a Child SA, the IRAC MUST request the IRAS-controlled address (and optionally other information concerning the protected network) in the IKE_AUTH exchange (§2.19, §4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestZeSendsNoConfigurationRequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L80) | unit/verify | not verified |
| positive | [`TestZeSendsNoConfigurationRequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L67) | unit/verify | mutant, verified |

### [`RFC7296-2.19-4`](#rfc7296-2.19-4)

CP(CFG_REQUEST) MUST contain at least an INTERNAL_ADDRESS attribute (either IPv4 or IPv6) but MAY contain any number of additional attributes the initiator wants returned in the response (§2.19)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestZeSendsNoConfigurationRequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L94) | unit/verify | mutant, verified |
| positive | [`TestZeSendsNoConfigurationRequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L85) | unit/verify | mutant, verified |

### [`RFC7296-2.20-1`](#rfc7296-2.20-1)

An IKE implementation MAY decline to give out version information prior to authentication or even after authentication in case some implementation is known to have some security weakness. In that case, it MUST either return an empty string or no CP payload if CP is not supported. (§2.20)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-26 at HEAD 4741b4f68f (independent judge, clean clone), after 5b76639f4a and 051333ec73. Upgraded from weak: the units changed (two new tagged units, claim and prose edits), so this is a fresh judgement, not an upgrade over unchanged units. Section 2.20: "An IKE implementation MAY decline to give out version information prior to authentication or even after authentication in case some implementation is known to have some security weakness.  In that case, it MUST either return an empty string or no CP payload if CP is not supported." The weak finding is closed: rfc7296_cp_version_reply_test.go drives a pool-bound peer's real IKE_AUTH responder; positive TestRFC7296GrantedVersionRequestIsAnsweredEmpty asserts exactly one zero-length APPLICATION_VERSION in the CFG_REPLY (mutant cp.go:476 grant.req.appVersion -> false, verified red), negative TestRFC7296GrantedVersionRequestReflectsNoVersionString sends "strongSwan 6.0.1" and asserts one INTERNAL_IP4_ADDRESS plus exactly one zero-length APPLICATION_VERSION (mutant cp.go:477 Value []byte("ze"), verified red). That is the empty-string form where Ze supports CP. The no-CP form stays proven for a peer bound to no pool in IKE_AUTH (TestRFC7296ResponderAnswersAVersionRequestWithNoCP, revert of handleAuthRequest) and in INFORMATIONAL (two tests, reverts of mobikeResponsePayloads); TestZeDeclinesApplicationVersion's positive claim now states only what builtCPSweep checks. Seven records, none stale. Reading taken: Ze processes CP only in IKE_AUTH (decideCPRequest callers are responder.go and responder_eap.go only), so in INFORMATIONAL CP is not supported for any peer and no CP payload is the right form, which matches RFC 7296 Section 3.15.4 "If the responder does not support Configuration payloads at all, it can simply ignore all Configuration payloads." A pool-bound peer's INFORMATIONAL version request has no tagged test; under a strict reading that ties the no-CP form to global CP support it would owe the empty string, so name it if the owner reads it so. Residual weaknesses that do not change the verdict: TestZeDeclinesApplicationVersion's negative half is a codec round trip that violates nothing, and the two reply tests carry the real negative. Stale comment: rfc7296_cp_version_informational_test.go still says 'Ze, which supports no CP' in TestRFC7296InformationalVersionRequestDrawsNoCP's Goal comment; the true statement is that Ze answers no CP in INFORMATIONAL.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestZeDeclinesApplicationVersion`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L141) | unit/verify | mutant, verified |
| negative | [`TestRFC7296InformationalVersionRequestReflectsNoVersionString`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_version_informational_test.go#L78) | unit/verify | mutant, verified |
| negative | [`TestRFC7296GrantedVersionRequestReflectsNoVersionString`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_version_reply_test.go#L76) | unit/verify | mutant, verified |
| positive | [`TestZeDeclinesApplicationVersion`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L133) | unit/verify | mutant, verified |
| positive | [`TestRFC7296InformationalVersionRequestDrawsNoCP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_version_informational_test.go#L63) | unit/verify | mutant, verified |
| positive | [`TestRFC7296GrantedVersionRequestIsAnsweredEmpty`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_version_reply_test.go#L48) | unit/verify | mutant, verified |
| positive | [`TestRFC7296ResponderAnswersAVersionRequestWithNoCP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_version_test.go#L34) | unit/verify | mutant, verified |

### [`RFC7296-3.15.1-2`](#rfc7296-3.15.1-2)

An empty INTERNAL_IP4_NETMASK attribute can be included in a CFG_REQUEST to request this information (although the gateway can send the information even when not requested). Non-empty values for this attribute in a CFG_REQUEST do not make sense and thus MUST NOT be included. (§3.15.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-01 under owner ruling 5 (ruling 2 reading). Ze sends no CFG_REQUEST: no production code constructs a wire.PayloadCP (only the parser does), and TestZeSendsNoConfigRequestNetmask sweeps every engine-built chain (IKE_SA_INIT, IKE_AUTH, INFORMATIONAL, delete, IKE rekey; outer and decrypted inner, with a vacuity guard) and asserts no CP(CFG_REQUEST). Negative (handling of a peer's violation): a peer CFG_REQUEST with a non-empty 4-octet netmask is decrypted and parsed, not rejected, with the value preserved (RFC 7296 Section 2.5 tolerance). Both polarities hold observed-red revert records added 2026-09-30 (buildEncryptedMessageEx, decryptAndParse). The positive would miss a future CP builder only on an exchange the sweep does not drive.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestZeSendsNoConfigRequestNetmask`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L184) | unit/verify | mutant, verified |
| positive | [`TestZeSendsNoConfigRequestNetmask`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L178) | unit/verify | mutant, verified |

### [`RFC7296-3.15.1-5`](#rfc7296-3.15.1-5)

The responder MUST return a Configuration payload if it accepted any of the configuration data, and the Configuration payload MUST contain the attributes that the responder accepted with zero-length data (§3.15.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCFGSetIsIgnoredAndDrawsNoCFGACK`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L274) | unit/verify | mutant, verified |
| positive | [`TestCFGSetIsIgnoredAndDrawsNoCFGACK`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L266) | unit/verify | mutant, verified |

### [`RFC7296-3.15.1-6`](#rfc7296-3.15.1-6)

Those attributes that it did not accept MUST NOT be in the CFG_ACK Configuration payload (§3.15.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCFGSetIsIgnoredAndDrawsNoCFGACK`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L283) | unit/verify | mutant, verified |
| positive | [`TestCFGSetIsIgnoredAndDrawsNoCFGACK`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L279) | unit/verify | mutant, verified |

### [`RFC7296-3.15.1-7`](#rfc7296-3.15.1-7)

If no attributes were accepted, the responder MUST return either an empty CFG_ACK payload or a response message without a CFG_ACK payload (§3.15.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCFGSetIsIgnoredAndDrawsNoCFGACK`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L291) | unit/verify | mutant, verified |
| positive | [`TestCFGSetIsIgnoredAndDrawsNoCFGACK`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_test.go#L287) | unit/verify | mutant, verified |

### [`RFC7296-1.7-3`](#rfc7296-1.7-3)

Implementations that conform to this document MUST ignore proposals that have configuration attribute type 5, the old value for INTERNAL_ADDRESS_EXPIRY. (§1.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOnlyUnrecognizedAttributesIsNoRequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L584) | unit/verify | mutant, verified |
| positive | [`TestUnknownAttributesIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L493) | unit/verify | mutant, verified |

### [`RFC7296-2.19-5`](#rfc7296-2.19-5)

The responder MUST NOT send a CFG_REPLY without having first received a CP(CFG_REQUEST) from the initiator, because we do not want the IRAS to perform an unnecessary configuration lookup if the IRAC cannot process the REPLY. (§2.19)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNoCPReplyWithoutRequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L456) | unit/verify | mutant, verified |
| positive | [`TestNoChildSAWithoutLeaseOnBoundPeer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L368) | unit/verify | mutant, verified |

### [`RFC7296-2.19-6`](#rfc7296-2.19-6)

In the case where the IRAS's configuration requires that CP be used for a given identity IDi, but IRAC has failed to send a CP(CFG_REQUEST), IRAS MUST fail the request, and terminate the Child SA creation with a FAILED_CP_REQUIRED error. (§2.19)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNoCPReplyWithoutRequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L457) | unit/verify | mutant, verified |
| positive | [`TestNoChildSAWithoutLeaseOnBoundPeer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L367) | unit/verify | mutant, verified |

### [`RFC7296-2.19-7`](#rfc7296-2.19-7)

In all cases, the CP payload MUST be inserted before the SA payload. (§2.19)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCFGReplyInEAPFinalResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_eap_test.go#L124) | unit/verify | mutant, verified |
| positive | [`TestResponderCFGRequestLeasesFromBoundPool`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L167) | unit/verify | mutant, verified |

### [`RFC7296-2.19-8`](#rfc7296-2.19-8)

In variations of the protocol where there are multiple IKE_AUTH exchanges, the CP payloads MUST be inserted in the messages containing the SA payloads. (§2.19)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCFGReplyInEAPFinalResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_eap_test.go#L126) | unit/verify | mutant, verified |
| positive | [`TestCFGReplyInEAPFinalResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cp_eap_test.go#L125) | unit/verify | mutant, verified |

### [`RFC7296-3.15.1-8`](#rfc7296-3.15.1-8)

Only one netmask is allowed in the request and response messages (e.g., 255.255.255.0), and it MUST be used only with an INTERNAL_IP4_ADDRESS attribute. (§3.15.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNetmaskOnlyBesideIPv4Address`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L204) | unit/verify | mutant, verified |
| positive | [`TestNetmaskOnlyBesideIPv4Address`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L203) | unit/verify | mutant, verified |

### [`RFC7296-3.15.1-9`](#rfc7296-3.15.1-9)

SUPPORTED_ATTRIBUTES - When used within a Request, this attribute MUST be zero-length and specifies a query to the responder to reply back with all of the attributes that it supports. (§3.15.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSupportedAttributesOnlyForZeroLengthQuery`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L556) | unit/verify | mutant, verified |
| positive | [`TestSupportedAttributesDerived`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L526) | unit/verify | mutant, verified |

### [`RFC7296-3.15.1-10`](#rfc7296-3.15.1-10)

Unrecognized or unsupported attributes MUST be ignored in both requests and responses. (§3.15.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOnlyUnrecognizedAttributesIsNoRequest`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L583) | unit/verify | mutant, verified |
| positive | [`TestUnknownAttributesIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L492) | unit/verify | mutant, verified |

### [`RFC7296-3.15.4-1`](#rfc7296-3.15.4-1)

If the responder encounters an error while attempting to assign an IP address to the initiator during the processing of a Configuration payload, it responds with an INTERNAL_ADDRESS_FAILURE notification. (§3.15.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestFamilyFidelity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L420) | unit/verify | mutant, verified |
| positive | [`TestNoChildSAWithoutLeaseOnBoundPeer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L369) | unit/verify | mutant, verified |

### [`RFC7296-4-6`](#rfc7296-4-6)

If an implementation supports responding to such requests, it MUST parse the CP payload of type CFG_REQUEST in the first message in the IKE_AUTH exchange and recognize a field of type INTERNAL_IP4_ADDRESS or INTERNAL_IP6_ADDRESS. (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNoChildSAWithoutLeaseOnBoundPeer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L370) | unit/verify | mutant, verified |
| positive | [`TestResponderCFGRequestLeasesFromBoundPool`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L168) | unit/verify | mutant, verified |

### [`RFC7296-4-7`](#rfc7296-4-7)

If it supports leasing an address of the appropriate type, it MUST return a CP payload of type CFG_REPLY containing an address of the requested type. (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestFamilyFidelity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L419) | unit/verify | mutant, verified |
| positive | [`TestFamilyFidelity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L418) | unit/verify | mutant, verified |

### [`RFC7296-2.4-2`](#rfc7296-2.4-2)

If there has only been outgoing traffic on all of the SAs associated with an IKE SA, it is essential to confirm liveness of the other endpoint to avoid black holes.  If no cryptographically protected messages have been received on an IKE SA or any of its Child SAs recently, the system needs to perform a liveness check in order to prevent sending messages to a dead peer. (§2.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-18 (independent auditor, after 98975fb2d8; the earlier weak verdict recorded no tagged unit). Section 2.4: "If no cryptographically protected messages have been received on an IKE SA or any of its Child SAs recently, the system needs to perform a liveness check in order to prevent sending messages to a dead peer." Positive TestRFC7296LivenessCheckFollowsTheInterval arms the state newDPDState builds for a 30-second interval (the YANG default when no dead-peer-detection block is configured, ze-ipsec-conf.yang), asserts no probe at 29 s, one probe at 31 s that reaches the peer's socket, and the probe awaited; red if newDPDState arms nothing (recorded revert) or shouldSend ignores the interval. Negative TestRFC7296LivenessCheckWaitsForTheOutstandingProbe asserts shouldSend false at 61 s and 300 s and an unchanged Message ID while the probe is outstanding: that is the single-request rule of Sections 2.1 and 2.3, a neighbouring obligation, so the negative side of this row rests on the 29-second assertion in the positive. Seams: dpdArmedTick restates the two lines of maintainSA (established.go) rather than driving the owner loop, and lastSent is reset only by sendDPD, so ze probes every interval whether or not protected traffic arrived; that over-checks and does not violate this SHOULD.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7296LivenessCheckWaitsForTheOutstandingProbe`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dpd_arming_test.go#L76) | unit/verify | mutant, verified |
| positive | [`TestRFC7296LivenessCheckFollowsTheInterval`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_dpd_arming_test.go#L47) | unit/verify | mutant, verified |

### [`RFC7296-2.4-3`](#rfc7296-2.4-3)

Since IKE is designed to operate in spite of DoS attacks from the network, an endpoint MUST NOT conclude that the other endpoint has failed based on any routing information (e.g., ICMP messages) or IKE messages that arrive without cryptographic protection (e.g., Notify messages complaining about unknown SPIs). (§2.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent rejudgment 2027-01-02 by reading the tree, no test and no break run by the auditor. RFC 7296 Section 2.4: 'an endpoint MUST NOT conclude that the other endpoint has failed based on any routing information (e.g., ICMP messages) or IKE messages that arrive without cryptographic protection (e.g., Notify messages complaining about unknown SPIs).' Of the four cited producers only handleHeldSuccessorInbound changed: after a request that authenticated and does not parse was answered, it can store the source of that request. The branch is behind the integrity check, and a message that fails the check still returns before it with nothing changed. In handleOwnedInbound, which the tests also reach, each new call to followPeer is behind openProtected too, and the only end it can ask for, when a Child SA cannot follow the peer, needs an authenticated packet. resendResponderSAInit now drops another IKE_SA_INIT and leaves the half-open SA as it was. One tagged unit changed, TestMobikeRetransmitArmCountsUnprotectedMessage, by two tags in its comment; its assertions are the same. Proven: an unprotected or forged message ends no SA and credits no liveness during IKE_AUTH, EAP and the second authentication round in both roles, on an owned SA, a held successor and an SA not adopted yet; ICMP errors fail nothing; an authenticated malformed message does end the handshake, which shows that the silence is tied to the missing protection. The records break openProtected and the arms that answer before it.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestMobikeRetransmitArmCountsUnprotectedMessage`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/mobike_test.go#L1951) | unit/verify | mutant, verified |
| negative | [`TestRFC7296ICMPFromThePeerWhileWaitingFailsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_icmp_linux_test.go#L95) | unit/verify | mutant, verified |
| negative | [`TestResponderKeepsOldSAOnUnauthenticatedInit`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_responder_test.go#L751) | unit/verify | mutant, verified |
| negative | [`TestRteUnownedEstablishedSATrustsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_routing_test.go#L47) | unit/verify | mutant, verified |
| negative | [`TestResponderAuthSurvivesUnprotectedIKEAuth`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_handshake_test.go#L160) | unit/verify | mutant, verified |
| negative | [`TestResponderEAPSurvivesUnprotectedIKEAuth`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_handshake_test.go#L107) | unit/verify | mutant, verified |
| negative | [`TestResponderSecondAuthRoundDropsUnprotectedRequestQuietly`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_handshake_test.go#L322) | unit/verify | mutant, verified |
| negative | [`TestEstablishedSACountsUnprotectedMessage`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_response_test.go#L923) | unit/verify | mutant, verified |
| negative | [`TestEstablishedSACountsUnprotectedOutOfWindowResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_response_test.go#L983) | unit/verify | mutant, verified |
| negative | [`TestHeldSuccessorSurvivesUnprotectedMessage`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_response_test.go#L1047) | unit/verify | mutant, verified |
| negative | [`TestInitiatorAuthSurvivesUnprotectedIKEAuthResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_response_test.go#L52) | unit/verify | mutant, verified |
| negative | [`TestInitiatorEAPSurvivesUnprotectedIKEAuthResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_response_test.go#L125) | unit/verify | mutant, verified |
| negative | [`TestInitiatorSecondAuthExchangeCountsUnprotectedResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_response_test.go#L507) | unit/verify | mutant, verified |
| negative | [`checkInitiatorSurvivesUnprotectedAuthResponse`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/ipsec/unprotected_response.go#L114) | interop/nightly | mutant, verified |
| negative | [`ike-auth-corrupt-response.ci`](https://github.com/ze-software/ze/blob/main/test/ipsec/ike-auth-corrupt-response.ci#L5) | functional/verify | mutant, verified |
| positive | [`TestRFC7296ICMPUnreachableDoesNotFailTheSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_icmp_linux_test.go#L67) | unit/verify | mutant, verified |
| positive | [`TestResponderAcceptsReinitAfterStaleSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_responder_test.go#L700) | unit/verify | mutant, verified |
| positive | [`TestRteUnownedEstablishedSATrustsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_routing_test.go#L53) | unit/verify | mutant, verified |
| positive | [`TestResponderEAPEndsOnAuthenticatedMalformedRound`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_handshake_test.go#L198) | unit/verify | mutant, verified |
| positive | [`TestInitiatorAuthEndsOnAuthenticatedMalformedResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_unprotected_response_test.go#L565) | unit/verify | mutant, verified |

### [`RFC7296-2.4-4`](#rfc7296-2.4-4)

The INITIAL_CONTACT notification, if sent, MUST be in the first IKE_AUTH request or response, not as a separate exchange afterwards (§2.4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-12 (independent auditor). SHIFTED by 6e063fb498 (tests: give ten assert-nothing tests a real assertion), whose hunks sit in untagged sibling tests and the import block. The tagged unit is byte-identical (gate-verified) and no helper it calls changed. Verdict stands. Re-read 2026-09-27. Forbidden: INITIAL_CONTACT sent outside the first IKE_AUTH. TestInitiatorEmitsInitialContact fails if the responder did not parse it from the first IKE_AUTH; TestInitialContactAbsentFromRekey fails if an IKE rekey CREATE_CHILD_SA carries it. buildAuthRequest (auth.go) is the only producer of NotifyInitialContact, so no other exchange can carry it.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestInitialContactAbsentFromRekey`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_test.go#L365) | unit/verify | mutant, verified |
| positive | [`TestInitiatorEmitsInitialContact`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_responder_test.go#L849) | unit/verify | mutant, verified |

### [`RFC7296-3.4-2`](#rfc7296-3.4-2)

This Diffie-Hellman Group Num MUST match a Diffie-Hellman group specified in a proposal in the SA payload that is sent in the same message (§3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestResInitiatorRejectsKEGroupOutsideTheAcceptedOffer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_residual_test.go#L332) | unit/verify | not verified |
| negative | [`TestKesaKEGroupNotOfferedIsRejected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_kesa_test.go#L70) | unit/verify | mutant, verified |
| positive | [`TestKesaKEGroupOfferedIsAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_kesa_test.go#L38) | unit/verify | mutant, verified |

### [`RFC7296-3.4-3`](#rfc7296-3.4-3)

If none of the proposals in that SA payload specifies a Diffie-Hellman group, the KE payload MUST NOT be present (§3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestKesaKEWithoutDHProposalIsRejected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_kesa_test.go#L100) | unit/verify | mutant, verified |
| positive | [`TestKesaAbsentKEIsAlwaysAllowed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/wire/rfc7296_kesa_test.go#L127) | unit/verify | mutant, verified |

### [`RFC7296-3.3.6-8`](#rfc7296-3.3.6-8)

If one of the proposals offered is for the Diffie-Hellman group of NONE, and the responder selects that Diffie-Hellman group, then it MUST ignore the initiator's KE payload and omit the KE payload from the response (§3.3.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestResIKESANeverSelectsDHGroupNone`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_residual_test.go#L367) | unit/verify | mutant, verified |
| positive | [`TestResSelectedDHGroupNoneOmitsKEFromTheResponse`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_residual_test.go#L416) | unit/verify | mutant, verified |

### [`RFC7296-2.4-14`](#rfc7296-2.4-14)

This notification MUST NOT be sent by an entity that may be replicated (§2.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestResInitialContactNotSentByReplicableIdentity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_residual_test.go#L77) | unit/verify | mutant, verified |
| positive | [`TestResInitialContactSentByNonReplicableIdentity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_residual_test.go#L52) | unit/verify | mutant, verified |

### [`RFC7296-2.8-8`](#rfc7296-2.8-8)

When the lifetime of a Security Association expires, the Security Association MUST NOT be used (§2.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestResExpiredSAIsNotUsed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_residual_test.go#L132) | unit/verify | mutant, verified |
| positive | [`TestResRekeyLeadLeavesRoomBeforeHardExpiry`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_residual_test.go#L169) | unit/verify | not verified |
| positive | [`TestResUnexpiredSAIsUsed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_residual_test.go#L97) | unit/verify | mutant, verified |

### [`RFC7296-4-1`](#rfc7296-4-1)

If the responder rejects the CREATE_CHILD_SA request with a NO_ADDITIONAL_SAS notification, the implementation MUST be capable of instead deleting the old SA and creating a new one (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestResOtherRekeyFailuresDoNotReestablish`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_residual_test.go#L279) | unit/verify | mutant, verified |
| positive | [`TestResNoAdditionalSAsTriggersReestablish`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_residual_test.go#L260) | unit/verify | mutant, verified |

### [`RFC7296-2.15-3`](#rfc7296-2.15-3)

It MUST also accept a hex encoding of the shared secret (§2.15)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestHexEncodingIsExplicitAndNeverGuessed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/ipsec/rfc7296_test.go#L328) | unit/verify | mutant, verified |
| positive | [`TestPSKAcceptsHexEncoding`](https://github.com/ze-software/ze/blob/main/internal/component/ike/ipsec/rfc7296_test.go#L283) | unit/verify | mutant, verified |

### [`RFC7296-3.3.4-4`](#rfc7296-3.3.4-4)

All implementations of IKEv2 MUST include a management facility that enables a user or system administrator to specify the suites that are acceptable for use with IKE (§3.3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestIKESuitePolicyRejectsAnUnhonourableSuite`](https://github.com/ze-software/ze/blob/main/internal/component/ike/ipsec/rfc7296_test.go#L198) | unit/verify | mutant, verified |
| positive | [`TestIKESuitePolicyIsOperatorSpecified`](https://github.com/ze-software/ze/blob/main/internal/component/ike/ipsec/rfc7296_test.go#L126) | unit/verify | mutant, verified |

### [`RFC7296-3.5-2`](#rfc7296-3.5-2)

To assure maximum interoperability, implementations MUST be configurable to send at least one of ID_IPV4_ADDR, ID_FQDN, ID_RFC822_ADDR, or ID_KEY_ID (§3.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestLocalIDIsOperatorControlledNotDerived`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_identity_test.go#L93) | unit/verify | mutant, verified |
| positive | [`TestLocalIDTypeFollowsConfiguredIdentity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_identity_test.go#L40) | unit/verify | mutant, verified |

### [`RFC7296-3.5-3`](#rfc7296-3.5-3)

To assure maximum interoperability, implementations MUST be configurable to send at least one of ID_IPV4_ADDR, ID_FQDN, ID_RFC822_ADDR, or ID_KEY_ID, and MUST be configurable to accept all of these four types. (§3.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-11 by an independent judge after the fix round (2691e815b1). RFC 7296 3.5: "implementations MUST be configurable to send at least one of ID_IPV4_ADDR, ID_FQDN, ID_RFC822_ADDR, or ID_KEY_ID, and MUST be configurable to accept all of these four types." The send clause is proven under RFC7296-3.5-2 (buildIDPayload tests); this row's tests carry the accept clause. Positive TestRemoteIDAcceptsEveryMandatoryType (unchanged) requires checkRemoteIdentity to accept all four types under a configured remote-id, each with an anti-vacuity refusal of a wrong value, so refusing any of the four or short-circuiting on an empty remote-id fails. Negative TestRemoteIDRefusesTypesItCannotCompare: its claim now names ID_DER_ASN1_GN only, which is exactly what the body sends, and requires the not-comparable branch ("cannot compare") rather than a value mismatch, so a checker that accepts every type turns red; the earlier defect (claim naming ID_DER_ASN1_DN, which RFC7296-4-4 requires accepted) is resolved. Revert record on remote_id.go::assertedIdentity.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRemoteIDRefusesTypesItCannotCompare`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_identity_test.go#L188) | unit/verify | mutant, verified |
| positive | [`TestRemoteIDAcceptsEveryMandatoryType`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_identity_test.go#L133) | unit/verify | not verified |

### [`RFC7296-3.5-4`](#rfc7296-3.5-4)

IPv6-capable implementations MUST additionally be configurable to accept ID_IPV6_ADDR (§3.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestIPv6IdentityLengthIsEnforced`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_identity_test.go#L256) | unit/verify | mutant, verified |
| positive | [`TestRemoteIDAcceptsIPv6Identity`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_identity_test.go#L217) | unit/verify | mutant, verified |

### [`RFC7296-3.6-1`](#rfc7296-3.6-1)

Implementations MUST be capable of being configured to send and accept up to four X.509 certificates in support of authentication (§3.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCcnCertificateCountIsBoundedAndConfigurable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cert_chain_test.go#L293) | unit/verify | mutant, verified |
| negative | [`TestCcnCertificateCountReachesFourInBothDirections`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cert_chain_test.go#L232) | unit/verify | not verified |
| negative | [`TestCcnOverlongChainKillsTheSAOnBothRoles`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cert_chain_test.go#L837) | unit/verify | not verified |
| negative | [`ipsec-certificate-count-range.ci`](https://github.com/ze-software/ze/blob/main/test/parse/ipsec-certificate-count-range.ci#L9) | functional/verify | not verified |
| positive | [`TestCcnCertificateCountReachesFourInBothDirections`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cert_chain_test.go#L230) | unit/verify | mutant, verified |

### [`RFC7296-3.6-2`](#rfc7296-3.6-2)

and also MUST be capable of being configured to send and accept the two Hash and URL formats (with HTTP URLs). (§3.6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-29 (independent auditor) after 50c39f6538. RFC 7296 Section 3.6: 'capable of being configured to send and accept the two Hash and URL formats (with HTTP URLs)'. Send: TestChuBothHashAndURLFormatsAreConfigurable requires encoding 12 for a lone certificate and 13 for a bundle, the SHA-1 of the replaced structure and the http URL. Accept: TestRFC7296ReceivedHashAndURLFormatsAreAcceptedWhenConfigured fetches both from an http server and stores the leaf and the intermediate. Configured: test/parse/ipsec-hash-and-url-accepted.ci sets certificate-url-allow, which parseCertificatePolicy refuses unless hash-and-url was read as true, so a parser that dropped the leaf goes red there. Negative: the new subtest keeps the bundle and the certificate-url, leaves hash-and-url out, and requires encoding 4 for the whole chain, no HTTP_CERT_LOOKUP_SUPPORTED, encodings 12 and 13 not collected and encoding 4 still collected; before it, this function's negative tag had no assertion under it. TestChuHashAndURLIsOffByDefault adds the refused live fetch.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestChuBothHashAndURLFormatsAreConfigurable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cert_chain_test.go#L350) | unit/verify | mutant, verified |
| negative | [`TestChuHashAndURLIsOffByDefault`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cert_chain_test.go#L482) | unit/verify | mutant, verified |
| positive | [`TestChuBothHashAndURLFormatsAreConfigurable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cert_chain_test.go#L348) | unit/verify | mutant, verified |
| positive | [`TestRFC7296ReceivedHashAndURLFormatsAreAcceptedWhenConfigured`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_hash_url_accept_test.go#L66) | unit/verify | mutant, verified |
| positive | [`ipsec-hash-and-url-accepted.ci`](https://github.com/ze-software/ze/blob/main/test/parse/ipsec-hash-and-url-accepted.ci#L25) | functional/verify | revert, verified |

### [`RFC7296-3.6-3`](#rfc7296-3.6-3)

Implementations MUST support the "http:" scheme for hash-and-URL lookup (§3.6, §1.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestChuHashURLLookupRefusesEverythingOutsideTheBound`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cert_chain_test.go#L652) | unit/verify | mutant, verified |
| negative | [`TestChuHashURLLookupUsesHTTPAndVerifiesTheHash`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cert_chain_test.go#L593) | unit/verify | not verified |
| positive | [`TestChuHashURLLookupCacheIsContentAddressed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cert_chain_test.go#L760) | unit/verify | not verified |
| positive | [`TestChuHashURLLookupUsesHTTPAndVerifiesTheHash`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_cert_chain_test.go#L591) | unit/verify | mutant, verified |

### [`RFC7296-4-4`](#rfc7296-4-4)

For an implementation to be called conforming to this specification, it MUST be possible to configure it to accept the following: o  Public Key Infrastructure using X.509 (PKIX) Certificates containing and signed by RSA keys of size 1024 or 2048 bits, where the ID passed is any of ID_KEY_ID, ID_FQDN, ID_RFC822_ADDR, or ID_DER_ASN1_DN. o  Shared key authentication where the ID passed is any of ID_KEY_ID, ID_FQDN, or ID_RFC822_ADDR. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-read 2026-09-27. Forbidden: a configuration that cannot accept RSA-1024/2048 PKIX under ID_KEY_ID, ID_FQDN, ID_RFC822_ADDR, ID_DER_ASN1_DN, or PSK under ID_KEY_ID, ID_FQDN, ID_RFC822_ADDR. TestCfmConformanceConfigurationSetIsAcceptable fails if verifyRemoteAuth refuses RSA-1024+FQDN, RSA-2048+RFC822, RSA-2048+DN, RSA-2048+KEY_ID or PSK with each of the three; TestCfmConformanceSetDoesNotAcceptWhatItMustNot shows a mismatched identity is refused; the .ci tests show the DN remote-id commits and remote-id-type is a closed set. Every key size and every ID type is covered, not the full cross product. Re-judge 2026-10-12 (independent auditor) after 6e7a370dba changed test/parse/ipsec-hash-and-url-accepted.ci: the only edit adds bgp router-id 203.0.113.253 to the peer block, because a YANG mandatory leaf is now refused when absent (RFC 7950 7.6.5). The vpn ipsec block, the hash-and-url/certificate-url/certificate-url-allow leaves, the der-asn1-dn remote-id and the expectations (exit 0, stdout 'configuration valid') are unchanged. The edit keeps the buffer isolated: without it validate would fail on the bgp mandatory leaf, a neighbouring rule, rather than on the IPsec surface under test. RFC 7296 text re-read at the cited section. Verdict unchanged.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestCfmConformanceConfigurationSetIsAcceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_conformance_test.go#L134) | unit/verify | not verified |
| negative | [`TestCfmConformanceSetDoesNotAcceptWhatItMustNot`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_conformance_test.go#L226) | unit/verify | mutant, verified |
| negative | [`ipsec-remote-id-type-enum.ci`](https://github.com/ze-software/ze/blob/main/test/parse/ipsec-remote-id-type-enum.ci#L14) | functional/verify | not verified |
| positive | [`TestCfmConformanceConfigurationSetIsAcceptable`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_conformance_test.go#L132) | unit/verify | mutant, verified |
| positive | [`ipsec-hash-and-url-accepted.ci`](https://github.com/ze-software/ze/blob/main/test/parse/ipsec-hash-and-url-accepted.ci#L28) | functional/verify | not verified |

### [`RFC7296-4-5`](#rfc7296-4-5)

Every implementation MUST be capable of doing four-message IKE_SA_INIT and IKE_AUTH exchanges establishing two SAs (one for IKE, one for ESP or AH) (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestFourmFirstPairEstablishesNeitherSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_fourmessage_test.go#L26) | unit/verify | mutant, verified |
| positive | [`TestResponderHandshakePSKEndToEnd`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_responder_test.go#L365) | unit/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | six /ze-implement agents, one per section range, spec-rfcgate-1b-rfc7296-pilot AC-5; merged and re-checked in the main thread; site 2.13:2 re-walked by the spec-rfc-verdict-fix-ike-eap crypto author; on 2026-10-26 the ten Configuration payload sites owner ruling D-1 had relocated were re-mapped to the returned rows by the spec-ike-virtual-ip-assignment RFC agent, so exclusions fall by ten |
| Signed off | 2026-09-30 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc7296.txt |
| Source fingerprint | a6f1a101b818977b |
| Record | standards/rfc/extraction/rfc7296.json |
| Mapped sentences | 240 |
| Declined as scope | 19 |
| Relocated to a spec, which Ze OWES | 2 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | skipped (front-matter) | The abstract, the status of this memo, the copyright notice and the table of contents. No protocol obligation appears before Section 1. |
| `1` | not stated | 1 | reviewed | The introduction names the exchange types and their order. Its one keyword site is the exchange-order sentence, mapped to RFC7296-1-1. The rest of the section describes what each exchange carries. |
| `1.1` | not stated | 0 | reviewed | One paragraph introducing the four usage scenarios below it. It states no obligation. |
| `1.1.1` | not stated | 0 | reviewed | A figure and one paragraph on the security gateway to security gateway tunnel. It describes a deployment, not protocol behavior. |
| `1.1.2` | The endpoint-to-endpoint transport mode scenario | 0 | reviewed | The endpoint-to-endpoint transport mode scenario. Its only keyword is a MAY on application-layer access control, which gates nothing. |
| `1.1.3` | not stated | 0 | reviewed | The endpoint to security gateway tunnel scenario, including why the initiator asks for an address through configuration payloads. It states no obligation. |
| `1.1.4` | not stated | 0 | reviewed | One paragraph on nested combinations of the earlier scenarios. It states no obligation. |
| `1.2` | The initial exchanges | 5 | reviewed | The initial exchanges. Five keyword sites map to rows RFC7296-1.2-2 through RFC7296-1.2-6. Row RFC7296-1.2-1 is read from two indicative sentences, that the initial exchanges are four messages and that every message after IKE_SA_INIT is cryptographically protected, and neither carries a keyword. |
| `1.3` | The CREATE_CHILD_SA exchange | 3 | reviewed | The CREATE_CHILD_SA exchange. Two of its three keyword sites map to RFC7296-1.3-1 and RFC7296-1.3-2; the third restates the first. The NO_ADDITIONAL_SAS paragraph carries no keyword and no row. |
| `1.3.1` | Creating a new Child SA | 2 | reviewed | Creating a new Child SA. Both keyword sites sit in the USE_TRANSPORT_MODE paragraph and map to RFC7296-1.3.1-1 and RFC7296-1.3.1-2. The TFC padding and non-first-fragment paragraphs carry no keyword. |
| `1.3.2` | Rekeying the IKE SA | 1 | reviewed | Rekeying the IKE SA. Its one keyword site makes the KEi payload mandatory, and row RFC7296-1.3.3-1 holds that obligation under an id and a citation that name Section 1.3.3 instead. |
| `1.3.3` | Rekeying a Child SA | 1 | reviewed | Rekeying a Child SA. Its one keyword site binds the REKEY_SA notification into a CREATE_CHILD_SA exchange that replaces an ESP or AH SA. No row stated that obligation when the walk began: it was extracted during the walk as RFC7296-1.3.3-2, which site 1.3.3:1 now maps to. Note that RFC7296-1.3.3-1 is a different row whose obligation sits in section 1.3.2; its anchor is a recorded Known Limitation and was deliberately left alone. Rows RFC7296-1.3.3-3 and RFC7296-1.3.3-4 are read from the two sentences that give the rekey request its SA, Ni, optional KEi, TSi and TSr payloads and the rekey response its TS payloads; neither carries a keyword (added 2026-09-29, the mistagged-unit fix of spec-rfc-verdict-fix-ike-eap). |
| `1.4` | The INFORMATIONAL exchange | 4 | reviewed | The INFORMATIONAL exchange. Four keyword sites map to RFC7296-1.4-5, to RFC7296-1.4-3 twice, and to RFC7296-1.4-4. |
| `1.4.1` | Deleting an SA | 6 | reviewed | Deleting an SA. Six keyword sites map to RFC7296-1.4.1-1 twice and to RFC7296-1.4.1-4 through RFC7296-1.4.1-7. Row RFC7296-1.4-1 is read from the sentence that the response carries Delete payloads for the paired SAs in the other direction, which carries no keyword; that row cites Section 1.4. |
| `1.5` | Informational messages outside an IKE SA | 1 | reviewed | Informational messages outside an IKE SA. Its one keyword site bars an answer to the unprotected message and maps to RFC7296-1.5-1. The closing paragraphs that build the response carry no keyword, and row RFC7296-2.21.4-2 cites Section 2.21.4 first. |
| `1.6` | Requirements terminology | 0 | reviewed | Requirements terminology. It points at [IPSECARCH] for the primitive terms and gives the RFC 2119 reading of the keywords. It states no protocol obligation. |
| `1.7` | The change list against RFC 4306 | 7 | reviewed | The change list against RFC 4306. Three sites carry obligations that live in Sections 2.5, 2.13 and 3.6, two are prose about the keywords themselves, one quotes the Section 1.3.2 change, and one states the configuration attribute type 5 rule, mapped to RFC7296-1.7-3. |
| `1.8` | The change list against RFC 5996 | 0 | reviewed | The change list against RFC 5996. Every entry names a section that was added, clarified or corrected. It states no obligation. |
| `2` | IKE protocol details and variations | 2 | reviewed | IKE protocol details and variations. Two keyword sites: the 1280-octet message size and the four zero octets that prefix an IKE message on port 4500. |
| `2.1` | Retransmission timers | 7 | reviewed | Retransmission timers. Seven keyword sites map to rows RFC7296-2.1-3 through RFC7296-2.1-8. The half-open IKE SA paragraphs and the one-way message paragraph that follow carry no keyword and no row. |
| `2.2` | Message ID sequence numbers | 2 | reviewed | Message ID sequence numbers. Two keyword sites map to RFC7296-2.2-1 and RFC7296-2.2-2. The counter paragraph carries no keyword and states an obligation the capitalised scan cannot see: each endpoint maintains two INDEPENDENT current Message IDs. It is recorded as RFC7296-2.2-3 in unsourced-ids. The original-initiator paragraph carries no keyword and states no obligation. |
| `2.3` | Window size for overlapping requests | 9 | reviewed | Window size for overlapping requests. Six sites map to the Section 2.3 rows, two map to RFC7296-2.1-5 which cites Section 2.1 and Section 2.3, and one restates the window limit that site 2.3:4 maps. |
| `2.4` | not stated | 8 | reviewed | Walked the whole section: state loss after a crash, INITIAL_CONTACT, liveness detection, retransmission, and Child SA deletion. The eight sites carry every capitalised obligation. The empty INFORMATIONAL liveness exchange is described in indicative prose with no keyword. |
| `2.5` | not stated | 11 | reviewed | Walked the version number and forward compatibility rules, including the critical flag paragraph. Eleven sites carry the obligations. Two sentences each carry two obligations while deriving one site, so the second obligation of each has no site. |
| `2.6` | not stated | 4 | reviewed | Walked the SPI text, the cookie exchange, the worked cookie construction, and the terminology note. Four sites carry the obligations. The identification of an IKE SA by the SPI pair is stated in indicative prose in the first paragraph. |
| `2.6.1` | not stated | 1 | reviewed | Walked the interaction of COOKIE and INVALID_KE_PAYLOAD, including the three round trip diagram. The section states one obligation, in its closing sentence, and the site carries it. |
| `2.7` | not stated | 5 | reviewed | Walked the algorithm negotiation rules. The five sites state one rule set that the summary captures in two rows, so three sites restate obligations those rows already carry. |
| `2.8` | not stated | 4 | reviewed | Walked the rekeying section: lifetime expiry, rekey failure, IKE SA replacement, proactive rekey, and the window where the two ends disagree about an SA. Four sites carry the capitalised obligations. Independent lifetime policy is written as a difference from IKEv1 in indicative prose. |
| `2.8.1` | not stated | 1 | reviewed | Walked the simultaneous Child SA rekeying rules and both packet loss traces. The site carries the accept-on-either-SA obligation. The lowest-of-four-nonces collision rule is written as a SHOULD in this section, so it derives no MUST-level site. |
| `2.8.2` | not stated | 1 | reviewed | Walked the simultaneous IKE SA rekeying case, the TEMPORARY_FAILURE path, and the message trace. The site carries the one capitalised obligation, that the surviving IKE SA inherits the Child SAs. |
| `2.8.3` | not stated | 0 | reviewed | Walked the comparison of IKE SA rekeying against reauthentication. The section states what each mechanism does and how reauthentication is built from the existing exchanges, in indicative prose with no keyword, so it derives no site. Two of its sentences are the behaviour ze performs and are declared unsourced: a rekey does not authenticate the parties again (RFC7296-2.8.3-1, internal/component/ike/engine/rekey.go initiateIKERekey) and reauthentication creates a new IKE SA from scratch (RFC7296-2.8.3-2, internal/component/ike/engine/reauth_receive.go adoptPeerStartedSuccessor). |
| `2.9` | not stated | 1 | reviewed | Walked the traffic selector negotiation text, including the four narrowing bullets and the SINGLE_PAIR_REQUIRED discussion. One bullet carries a capitalised MUST and is mapped. The TS_UNACCEPTABLE bullet and the narrowing-not-widening rule are written in indicative prose. |
| `2.9.1` | not stated | 0 | reviewed | Walked the section on selectors that violate the initiator's own policy. It is a worked example of dropped traffic and closes with a general statement of the hazard. It imposes no obligation and derives no site. |
| `2.9.2` | not stated | 2 | reviewed | Walked the rekeying selector rules. The two sites carry the two prohibitions, one binding the new SA and one binding the responder. |
| `2.10` | not stated | 1 | reviewed | Walked the nonce section. One sentence carries three obligations and derives one site, so the two size floors have no site of their own. |
| `2.11` | not stated | 2 | reviewed | Walked the address and port agility section, four sentences long. It derives two sites. The first sentence carries two obligations, so the second has no site of its own. |
| `2.12` | not stated | 1 | reviewed | Walked the Diffie-Hellman exponential reuse section. Its one obligation is the forget-the-keys sentence, which the site carries. The reuse strategies are stated as choices that do not affect interoperability. |
| `2.13` | not stated | 4 | reviewed | Walked the keying material section through the prf+ definition and its 255-iteration limit. The four sites carry the key size and key derivation obligations. The prf+ construction is stated as a definition. |
| `2.14` | not stated | 1 | reviewed | The section derives SKEYSEED and the seven SK_ values with prf and prf+. Its one MUST-level sentence fixes the length of SK_d, SK_pi and SK_pr, and the summary carries that obligation as RFC7296-2.13-3, which cites both sections. |
| `2.15` | not stated | 2 | reviewed | The section defines the signed octets and the pre-shared-key AUTH computation. Its three MUST-level obligations sit in one management-interface passage that the extractor cut into two sites, so the null-terminator half has no site of its own and is recorded unsourced. |
| `2.16` | not stated | 8 | reviewed | Every MUST-level sentence of the EAP section derives a site, and the eight sites map one to one onto the eight requirement ids anchored to this section. The remaining text is the message diagram and SHOULD NOT or MAY guidance. |
| `2.17` | not stated | 2 | reviewed | The section gives KEYMAT and three ordering bullets. Both MUST-level sites map to the two §2.17 rows, and the first bullet's ordering rule is already inside the text of RFC7296-2.17-1. |
| `2.18` | not stated | 3 | reviewed | The section derives SKEYSEED for a rekeyed IKE SA and states two obligations: a new Diffie-Hellman exchange, and a message-counter reset. Both §2.18 rows are the target of a site. |
| `2.19` | Six MUST-level sentences | 6 | reviewed | Six MUST-level sentences. Two bind the IRAC (RFC7296-2.19-1 and RFC7296-2.19-4). The four Configuration payload obligations of the IRAS, which owner ruling D-1 had moved to plan/release/fixes/spec-ipsec-remote-access.md, returned with the responder that discharges them and map to RFC7296-2.19-5 to RFC7296-2.19-8. |
| `2.20` | not stated | 1 | reviewed | The section shows the APPLICATION_VERSION exchange. Its one MUST states what a peer that declines to give version information returns, and RFC7296-2.20-1 carries it. |
| `2.21` | not stated | 0 | reviewed | The section states the general error-handling rule in indicative prose and MAY constructions: a badly formatted or unacceptable request draws a Notify, and a bad response draws none. It derives no MUST-level site and no summary row cites §2.21. |
| `2.21.1` | not stated | 0 | reviewed | IKE_SA_INIT error handling is written with 'should' throughout, because every notification at that point is unauthenticated. The section derives no site and no summary row cites §2.21.1. |
| `2.21.2` | not stated | 3 | reviewed | Three MUST-level sentences and three rows: whole-message rejection, the initiator not failing authentication over a piggybacked error, and the limit on new error notifications defined by extension documents. |
| `2.21.3` | not stated | 1 | reviewed | The section's one MUST requires a response for every errored request once the IKE SA is authenticated. The rest is SHOULD NOT guidance against starting new exchanges to report errors. |
| `2.21.4` | not stated | 5 | reviewed | Five sites carry the out-of-SA rules for a message on port 500 or 4500 with no known IKE SA. Two of those sentences state two obligations each, so RFC7296-2.21.4-4 and -6 have no site of their own and are recorded unsourced. RFC7296-2.21.4-8, the SHOULD to send a protected Notify over an existing IKE SA after a suspicious message, is below the MUST-level scan, so it is recorded unsourced too. |
| `2.22` | not stated | 2 | reviewed | Both MUST-level sentences are IPComp obligations: where an IPCOMP_SUPPORTED notification can appear, and what an implementation accepts and compresses with. The 2026-07-31 owner ruling moved the four §2.22 rows to plan/spec-ipsec-ipcomp.md, so no id exists in rfc/short/rfc7296.md and both sites stay unclassified. |
| `2.23` | not stated | 10 | reviewed | Nine of the ten sites map to a summary row and one is the section's own applicability statement. RFC7296-2.23-3, the four zero octets prepended to a tunnelled IKE header, and RFC7296-2.23-12, the SPI rule that lets a receiver tell ESP from IKE on port 4500, are stated in indicative prose with no MUST-level keyword, so they are recorded unsourced. RFC7296-2.23-13, the SHOULD to adopt the address and port of an integrity-validated packet that arrives from a new endpoint, is below the MUST-level scan, so it is recorded unsourced too. |
| `2.23.1` | not stated | 3 | reviewed | Read the transport mode NAT traversal scenario and the client and responder rule lists. Three MUST sites, all mapped; every other rule in the section is SHOULD or MAY. |
| `2.24` | not stated | 1 | reviewed | Read the ECN section. Its one normative sentence carries two MUSTs and yields one site, so RFC7296-2.24-2 (the [IPSECARCH] encapsulation and decapsulation processing) has no site of its own. |
| `2.25` | not stated | 1 | reviewed | Read the exchange collision section. The TEMPORARY_FAILURE retry ban is its only MUST; the TEMPORARY_FAILURE and CHILD_SA_NOT_FOUND sending rules are SHOULD. |
| `2.25.1` | not stated | 0 | reviewed | Read the Child SA rekey and close collision rules. Every rule in the section is SHOULD, so the section holds no MUST-level site and no requirement row cites it. |
| `2.25.2` | not stated | 0 | reviewed | Read the IKE SA rekey and close collision rules. Every rule in the section is SHOULD, so the section holds no MUST-level site and no requirement row cites it. |
| `3` | not stated | 0 | reviewed | Read the section head. Its one normative sentence is a SHOULD NOT about items marked UNSPECIFIED, so the section holds no MUST-level site. |
| `3.1` | not stated | 13 | reviewed | Read the IKE header section and every field description. Two rows share a source sentence with the row mapped from the same site: RFC7296-3.1-2 (no Encrypted payload inside an Encrypted payload) sits in site 3.1:1, and RFC7296-3.1-8 (ignore X bits on receipt) sits in site 3.1:9. |
| `3.2` | not stated | 6 | reviewed | Read the generic payload header section, the payload type table and the Critical bit paragraph. All six sites map. Sites 3.2:1 and 3.2:2 state the sender obligations for the Critical bit; they were unextracted and are now carried by RFC7296-3.2-5 and RFC7296-3.2-6. |
| `3.3` | not stated | 7 | reviewed | Read the Security Association payload section, its nesting rules and its proposal example. RFC7296-3.3-1 (combined-mode ciphers and normal ciphers go in separate proposals) is written with a lowercase must, so it has no capitalised site. |
| `3.3.1` | not stated | 4 | reviewed | Read the proposal substructure and every field description. Four sites, all mapped, two of them to the RESERVED rows that cite this section. |
| `3.3.2` | not stated | 1 | reviewed | Read the transform substructure, the Transform Type table and the Transform ID tables. RFC7296-3.3.2-1 (an IKE SA proposal carries ENCR, PRF, INTEG and D-H) is read from the Used In column of that table, which carries no keyword. |
| `3.3.3` | not stated | 1 | reviewed | Read the valid Transform Types section and its mandatory and optional table. Its one MUST is mapped. |
| `3.3.4` | not stated | 5 | reviewed | Read the mandatory Transform IDs section. Three MUSTs bind the implementation and are mapped; two sentences use the keyword to describe other documents' suite specifications and are excluded. |
| `3.3.5` | not stated | 5 | reviewed | Read the transform attribute section, the attribute format figure and the Key Length rules. Five sites, all mapped; the interoperability note at the end is SHOULD. |
| `3.3.6` | not stated | 8 | reviewed | Read the whole section: the responder selection rules, the handling of an unknown Transform Type or Transform Attribute, and the three Diffie-Hellman negotiation paragraphs. Section 3.3.6 treats Diffie-Hellman negotiation in indicative prose; the mandate that an IKE proposal carries a D-H transform is the mandatory Transform Type table of Section 3.3.3, which RFC7296-3.3.2-1 carries (RFC7296-3.3.6-1, a duplicate of that span, was retired 2026-09-29). |
| `3.4` | not stated | 4 | reviewed | Read the Key Exchange payload section, the payload figure and the two paragraphs that follow it. All four sites map, and the INVALID_KE_PAYLOAD rejection maps to the row the summary anchors at Section 1.3. |
| `3.5` | not stated | 5 | reviewed | Read the Identification payload section, the ID Type table and the interoperability paragraph. RFC7296-3.5-3 has no site of its own: one sentence carries the send obligation and the accept obligation together, and site 3.5:4 maps the send half. |
| `3.6` | not stated | 3 | reviewed | Read the Certificate payload section, the Certificate Encoding table, the CertBundle ASN.1 module and the two closing paragraphs. RFC7296-3.6-2 has no site of its own: one sentence carries the four-certificate obligation and the Hash and URL obligation together, and site 3.6:1 maps the first half. |
| `3.7` | not stated | 0 | reviewed | Read the Certificate Request payload section in full. It derives no site: its obligations are written at SHOULD and MAY level, such as CERTREQ payloads MAY be included and a certificate chain SHOULD be sent back to the requestor. The summary declares no requirement anchored at Section 3.7. |
| `3.8` | not stated | 1 | reviewed | Read the Authentication payload section and the Auth Method table. Its one site is the RESERVED field rule, which restates the forward compatibility rule of Section 2.5. The only summary row anchored at Section 3.8 is a SHOULD and never gates. |
| `3.9` | not stated | 2 | reviewed | Read the Nonce payload section. Both sites map: the 16 to 256 octet size range, and the ban on reusing a nonce value. |
| `3.10` | not stated | 3 | reviewed | Read the Notify payload section and its field list. All three sites map to the Protocol ID and SPI Size rules that the field descriptions state. |
| `3.10.1` | not stated | 4 | reviewed | Read the Notify Message Types section, including the error type table and the status type table. Three sites map to the error handling paragraph and the INVALID_SYNTAX entry, and the fourth repeats the ignore rule for status types. |
| `3.11` | not stated | 3 | reviewed | Read the Delete payload section and its field list. Two sites carry the same one-protocol-per-payload rule, and the third carries the SPI Size rule. |
| `3.12` | not stated | 3 | reviewed | Read the Vendor ID payload section. All three sites map: the critical bit rule, the ignore rule for an unfamiliar Vendor ID, and the obligation on writers of documents that extend the protocol. |
| `3.13` | not stated | 1 | reviewed | Read the Traffic Selector payload section, its field list and the TSi/TSr matching example. Its one site is the RESERVED field rule of Section 2.5. The summary declares no requirement anchored at Section 3.13. |
| `3.13.1` | not stated | 4 | reviewed | Read the Traffic Selector substructure section, the Start Port and End Port descriptions, and the ANY and OPAQUE paragraph. Three sites map and one restates the port encoding that the first two carry. |
| `3.14` | not stated | 6 | reviewed | Read the Encrypted payload section, its field list, and the padding and checksum rules. RFC7296-3.14-3 has no site of its own: one sentence binds the sender to a new unpredictable IV and the recipient to accept any value, and site 3.14:3 maps the sender half. |
| `3.15` | Configuration payload header | 1 | reviewed | Configuration payload header. The one site is the 3-octet RESERVED field; the rest of the section names payload type 47, lists the four CFG Type values and says the attribute list can be empty. |
| `3.15.1` | not stated | 8 | reviewed | Configuration Attribute format, the attribute-type table, the per-attribute entries and the CFG_REQUEST/CFG_REPLY and CFG_SET/CFG_ACK paragraphs. Eight sites, all mapped: the Reserved bit to RFC7296-2.5-7, the netmask rules to RFC7296-3.15.1-2 and RFC7296-3.15.1-8, SUPPORTED_ATTRIBUTES to RFC7296-3.15.1-9, unrecognized attributes to RFC7296-3.15.1-10, and the CFG_ACK paragraph to RFC7296-3.15.1-5 to RFC7296-3.15.1-7. |
| `3.15.2` | not stated | 0 | reviewed | The meaning of INTERNAL_IP4_SUBNET and INTERNAL_IP6_SUBNET, given as four worked CFG_REPLY examples. It says what a gateway conveys with the attribute and closes by saying the attribute cannot be used reliably in a CFG_REQUEST. No sentence obliges a speaker. |
| `3.15.3` | Configuration payloads for IPv6 | 0 | reviewed | Configuration payloads for IPv6. One worked exchange, the gateway's address-selection behavior at MAY level, and the limitation that an IKEv2 tunnel is not a full IPv6 interface. No obligation is stated. |
| `3.15.4` | Address assignment failures | 0 | reviewed | Address assignment failures. The section states in indicative prose that a responder which cannot assign an address during the processing of a Configuration payload responds with INTERNAL_ADDRESS_FAILURE. That sentence carries no capitalised keyword, so RFC7296-3.15.4-1 is listed unsourced. The rest is the partial-failure case and initiator retry behavior at MAY level. |
| `3.16` | The EAP payload and the EAP message format | 4 | reviewed | The EAP payload and the EAP message format. Four sites, one per field rule: Identifier, Length, Type presence and Type value. Each has its own row. |
| `4` | Conformance requirements | 10 | reviewed | Conformance requirements. Ten sites: the section opener, the two payload-handling rules, the minimal-implementation paragraph, the three Configuration payload conditionals (the IRAC one mapped to RFC7296-2.19-1, the two IRAS ones to RFC7296-4-6 and RFC7296-4-7) and the configurable-authentication list. RFC7296-3.2-3 is listed unsourced because Section 4 states it in the same sentence as site 4:2, which is mapped to RFC7296-2.5-8. |
| `5` | Security considerations | 3 | reviewed | Security considerations. Three capitalised sites: the PRF output floor, the ban on NONE and ENCR_NULL inside the IKE SA, and public-key authentication of the server before EAP starts. The rest of the section is analysis and SHOULD-level advice. |
| `5.1` | Traffic selector authorization | 0 | reviewed | Traffic selector authorization. It describes the Peer Authorization Database of [IPSECARCH] and reads an assigned inner address as a temporary PAD entry. The constraints it names belong to that document; the section states none of its own. |
| `6` | IANA considerations | 0 | skipped (iana) | IANA considerations. It records that IANA registered the IKEv2 types and values in [IKEV2IANA], deprecated the Raw RSA Key certificate encoding and repointed the RFC 5996 references. |
| `7` | References heading | 0 | skipped (references) | References heading. |
| `7.1` | Normative references | 0 | skipped (references) | Normative references. |
| `7.2` | Informative references | 0 | skipped (references) | Informative references. |
| `A` | Summary of changes from IKEv1 | 0 | skipped (appendix-non-normative) | Summary of changes from IKEv1. Twelve numbered goals of the revision, written as a design record. It obliges no implementation. |
| `B` | Diffie-Hellman groups | 0 | reviewed | Diffie-Hellman groups. It defines two groups for use in IKE and says group 1 is kept for historic reasons. The prime and generator it carries are data, not a sentence that binds a speaker, so the section yields no site. |
| `B.1` | not stated | 0 | reviewed | Group 1, 768-bit MODP: the assigned id, the prime and the generator 2. Constants only. |
| `B.2` | not stated | 0 | reviewed | Group 2, 1024-bit MODP: the assigned id, the prime and the generator 2. Constants only. |
| `C` | Exchanges and payloads | 0 | skipped (appendix-non-normative) | Exchanges and payloads. The appendix says of itself that it is purely informative, and that the body of the document is correct wherever the two disagree. |
| `C.1` | not stated | 0 | skipped (appendix-non-normative) | IKE_SA_INIT payload diagram: request, normal response, cookie response and the INVALID_KE_PAYLOAD response. Diagram only, under Appendix C's informative statement. |
| `C.2` | not stated | 0 | skipped (appendix-non-normative) | IKE_AUTH without EAP: request, response and the Child SA error response. Diagram only, under Appendix C's informative statement. |
| `C.3` | not stated | 0 | skipped (appendix-non-normative) | IKE_AUTH with EAP: first pair, the repeated EAP pair and the last pair. Diagram only, under Appendix C's informative statement. |
| `C.4` | not stated | 0 | skipped (appendix-non-normative) | CREATE_CHILD_SA for creating or rekeying Child SAs, with the error and INVALID_KE_PAYLOAD responses. Diagram only, under Appendix C's informative statement. |
| `C.5` | not stated | 0 | skipped (appendix-non-normative) | CREATE_CHILD_SA for rekeying the IKE SA, where KEi and KEr are mandatory. Diagram only, under Appendix C's informative statement. |
| `C.6` | not stated | 0 | skipped (appendix-non-normative) | INFORMATIONAL exchange: notify, delete and Configuration payloads in request and response. Diagram only, under Appendix C's informative statement. |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `1.3:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The sentence restates the one before it from the side of the KEi: the group the initiator expects the responder to accept is the group set it proposes, which the parenthesis about additional groups confirms. Site 1.3:1 maps RFC7296-1.3-1. | The Diffie-Hellman group of the KEi MUST be an element of the group the initiator expects the responder to accept (additional Diffie-Hellman groups can be proposed). |
| `1.7:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | The sentence reports what IKEv2 developers observed about RFC 4306. The keyword names a class of requirement in that earlier document and imposes nothing. | They also have noted that there are MUST- level requirements that are not related to interoperability. |
| `1.7:2` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | The sentence sets how a reader interprets the lower-case words should and must in this document. It is a reading convention, and the keyword is the word being defined. | All non-capitalized uses of the words SHOULD and MUST now mean their normal English sense, not the interoperability sense of [MUSTSHOULD]. |
| `1.7:5` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The sentence quotes the Section 1.3.2 change that turned the KEi payload from SHOULD to MUST. Site 1.3.2:1 maps RFC7296-1.3.3-1, which is that obligation. | In Section 1.3.2, "The KEi payload SHOULD be included" was changed to be "The KEi payload MUST be included". |
| `2.3:5` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The RFC opens this sentence with 'In other words' and restates the window limit as a wait for the responses up through request X-N. Site 2.3:4 maps RFC7296-2.3-4. | In other words, if the responder stated its window size is N, then when the initiator needs to make a request X, it MUST wait until it has received responses to all requests up through request X-N. |
| `2.7:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | This sentence introduces the negotiation rules that follow it, and each of those rules restates the single-suite obligation with its own site. RFC7296-2.7-1 carries it, mapped from the exactly-one-transform-per-type site. | The responder MUST choose a single suite, which may be any subset of the SA proposal following the rules below. |
| `2.7:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Accepting one proposal or rejecting them all with an error is the second half of RFC7296-2.7-1, whose first half the exactly-one-transform-per-type site maps. | The responder MUST accept a single proposal or reject them all and return an error. |
| `2.7:5` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The sentence opens with 'For example' and applies the preceding rule to a named ESP proposal. It states no obligation the preceding sentence does not, and RFC7296-2.7-1 carries that obligation. | For example: if an ESP proposal includes transforms ENCR_3DES, ENCR_AES w/keysize 128, ENCR_AES w/keysize 256, AUTH_HMAC_MD5, and AUTH_HMAC_SHA, the accepted suite MUST contain one of the ENCR_ transforms and one of the AUTH_ transforms. |
| `2.13:2` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | The sentence binds the specification of a cryptographic transform: the transform's defining document must state how keys are derived from arbitrary values, and no implementation fills that role. Ze implements no transform the condition names either: encryptionRegistry (`internal/component/ike/crypto/transform.go`) holds AES CBC, GCM and CCM only, for which every value of the fixed size is a valid key. Row RFC7296-2.13-2 was retired on 2026-09-30. | For algorithms for which not all values are valid keys (such as DES or 3DES with key parity), the algorithm by which keys are derived from arbitrary values MUST be specified by the cryptographic transform. |
| `2.22:1` | `relocated-to-spec` (Ze owes it): the obligation is real and unbuilt, and a named spec owes it | The obligation, IPComp association negotiation, was moved out of rfc/short/rfc7296.md by owner ruling D-1 (2026-07-31) and is reserved as RFC7296-2.22-1 in plan/spec-ipsec-ipcomp.md. It is gated at that destination, so nothing is dropped: this site records where the obligation went, and the tripwire reds if that spec or that id disappears. (relocated to plan/spec-ipsec-ipcomp.md as RFC7296-2.22-1) | These payloads MUST NOT occur in messages that do not contain SA payloads. |
| `2.22:2` | `relocated-to-spec` (Ze owes it): the obligation is real and unbuilt, and a named spec owes it | The obligation, IPComp CPI handling, was moved out of rfc/short/rfc7296.md by owner ruling D-1 (2026-07-31) and is reserved as RFC7296-2.22-2 in plan/spec-ipsec-ipcomp.md. It is gated at that destination, so nothing is dropped: this site records where the obligation went, and the tripwire reds if that spec or that id disappears. (relocated to plan/spec-ipsec-ipcomp.md as RFC7296-2.22-2) | Although there has been discussion of allowing multiple compression algorithms to be accepted and to have different compression algorithms available for the two directions of a Child SA, implementations of this specification MUST NOT accept an IPComp algorithm that was not proposed, MUST NOT accept more than one, and MUST NOT compress using an algorithm other than one proposed and accepted in the setup of the Child SA. |
| `2.23:6` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | An applicability statement, not an obligation: it tells the reader that the MUSTs in the bullet list below bind only implementations that support NAT traversal, which the preceding sentence calls optional. | In this section only, requirements listed as MUST apply only to implementations supporting NAT traversal. |
| `3.1:5` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | The sentence sets the major version for implementations of previous IKE versions and of ISAKMP. Ze implements IKEv2 only, so the obligation binds an IKEv1 or ISAKMP implementation. The producer that would act as it if ze did is the IKE header codec, which writes and reads the version octet: `MajorVersion` (`internal/component/ike/wire/header.go`) is encoded at byte 17 and ze sets it for IKEv2 alone, so no IKEv1 or ISAKMP exchange exists here to carry the obligation. | Implementations based on previous versions of IKE and ISAKMP MUST set the major version to 1. |
| `3.3.4:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | The keywords name the suite specifications that were removed from this document. The sentence records an editorial change and binds no implementation. | The specification of suites that MUST and SHOULD be supported for interoperability has been removed from this document because they are likely to change more rapidly than this document evolves. |
| `3.3.4:5` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | The sentence removes an expectation: a suite that another document makes mandatory to implement need not sit in local policy. The keyword names that other document's obligation, not one this sentence imposes. | Note that cryptographic suites that MUST be implemented need not be configured as acceptable to local policy. |
| `3.3.6:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The sentence narrows the same selection rule to the proposal level. Site 3.3.6:1 maps RFC7296-2.7-1, which already binds the responder to one proposal or a rejection of all of them. | If there are multiple proposals, the responder MUST choose a single proposal. |
| `3.3.6:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The sentence narrows the same selection rule to one transform per Transform Type. Section 2.7 states it as the accepted suite containing exactly one transform of each type, which RFC7296-2.7-1 captures. | If the selected proposal has multiple transforms with the same type, the responder MUST choose a single one. |
| `3.10.1:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The paragraph on status types repeats the ignore rule of the preceding paragraph. Site 3.10.1:2 maps RFC7296-3.10.1-2, whose text already covers an unrecognized status type in a request or a response. | Notify payloads with status types MAY be added to any message and MUST be ignored if not recognized. |
| `3.11:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The mixing ban is the same obligation as the preceding sentence, written as a prohibition. Site 3.11:1 maps RFC7296-3.11-1, whose text carries both sentences. | Mixing of protocol identifiers MUST NOT be performed in the Delete payload. |
| `3.13.1:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | ANY ports means start port 0 and end port 65535, which is the port encoding the two field descriptions already state. Site 3.13.1:1 maps RFC7296-3.13.1-1 and site 3.13.1:2 maps RFC7296-3.13.1-2. | Systems that are complying with [IPSECARCH] that wish to indicate "ANY" ports MUST set the start port to 0 and the end port to 65535; note that according to [IPSECARCH], "ANY" includes "OPAQUE". |
| `4:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | The opening sentence of Section 4, which describes what the section contains. Its capitalised words sit inside the quoted phrase "MUST support", naming the class of requirements that follow. It binds nobody. | In order to assure that all implementations of IKEv2 can interoperate, there are "MUST support" requirements in addition to those listed elsewhere. |

## Superseded

No document obsoletes RFC 7296, so its obligations are stated where they were written.
