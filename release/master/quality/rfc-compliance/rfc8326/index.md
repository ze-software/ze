# RFC 8326 - Graceful BGP Session Shutdown

Graceful BGP Session Shutdown. Every requirement listed for RFC 8326, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 0 | of 0 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 0 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 0 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 0 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 0 | of 0 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Tests shown to detect a fault | 1 | 1 of 1 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |
| Audit verdicts | 0 | of 0 mandatory requirements reviewed | 0 weak, wrong or unimplemented, 0 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 0 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 0 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 0 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 0 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 0 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 0 | of 6 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

No card above is a part of a population, so there is nothing to add up.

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
| Audit verdicts | ok | RED on the first weak, wrong or unimplemented verdict, amber while a verdict is no longer current or a mandatory requirement is unreviewed, green when every one is judged sound and current |
| Mandatory requirements (MUST level) | outlined | outlined, with no colored edge: it is the total the other cards are counted against, not a measure, and a larger one is neither good news nor bad |

## At a glance

| Field | Value |
|---|---|
| Public row | Graceful BGP Session Shutdown |
| Automatic checks | Included |
| Requirements | 6 |
| Mandatory requirements (MUST level) | 0 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 2 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 1 |
| Tests linked to requirements | 1 |
| Recorded audit verdicts | 0 |
| Fault test records | 1 |
| Summary | `standards/rfc/short/rfc8326.md` |
| Requirement table | `standards/rfc/requirements/rfc8326.md` |
| RFC text | `standards/rfc/full/rfc8326.txt` |

## Automatic checks

Included in automatic checks: Graceful BGP Session Shutdown (Q-4 (a), owner 2026-10-13): Standards Track with BCP 14 key-words paragraph at §1 and zero MUST-level obligations outside that paragraph. All six normative RFC 2119 statements are advisory (three SHOULD, one RECOMMENDED, two MAY), walked and bounded by standards/rfc/extraction/rfc8326.json (manual-walk). Sender side is implemented for whole-router stop drain (`bgp drain-on-shutdown`), with Q-10 owner-approved deviation on RFC8326-x-1 (§4 SHOULD: egress LOCAL_PREF 0 on iBGP copies, Ze's own Loc-RIB unchanged, not counted conformant), partial gap on RFC8326-4.3-1 (per-neighbour maintenance knob tracked in plan/post-release/features/spec-runtime-drain-and-undrain.md), and receiver gap on §4.1 inbound LOCAL_PREF on received GRACEFUL_SHUTDOWN.

## Published support status

**Area:** Graceful BGP Session Shutdown

**Test verification:** no MUST rows

**Evidence:** -

**Unmet:** RFC8326-4-1, RFC8326-x-1


## Coverage

RFC 8326 lists no mandatory requirements for these checks, so nothing is counted here.

## Figures

- **MUST bar**: no rows
- **Overview bar**: SHOULD verified 1, Not owed 2, Not assessed 1, Not built 2

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | complete |
| MUST rows | 0 |
| MUST rows kept (the MUST bar) | 0 |
| Ze verified | 0 |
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
| SHOULD / MAY rows | 6 |
| SHOULD verified | 1 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 2 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 2 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 1 |
| SHOULD not built | 2 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc8326.json](../../../../../data/rfc/rfc8326.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC8326-x-1` | The LOCAL_PREF value SHOULD be lower than any of the alternative paths. (§4) | SHOULD | 4 - Procedure for EBGP Graceful Shutdown | **positive:** no positive test. **negative:** no negative test. **{gap}:** owner-approved deviation (Q-10, 2026-10-13): egress LOCAL_PREF 0 is set on every tagged iBGP copy (internal/component/bgp/drainverdict/verdict.go::judgeMatrix), while Ze's own Loc-RIB keeps the path's LOCAL_PREF instead of applying Section 4.2's inbound policy (not counted conformant); Section 4.1 receiver inbound LOCAL_PREF on received GRACEFUL_SHUTDOWN is also unimplemented (Q-4 (a)) |
| `RFC8326-4-1` | The RECOMMENDED value is 0. (§4) | RECOMMENDED | 4 - Procedure for EBGP Graceful Shutdown | **positive:** no positive test. **negative:** no negative test. **{gap}:** sender sets LOCAL_PREF 0 on every tagged iBGP copy (internal/component/bgp/drainverdict/verdict.go::judgeMatrix); Section 4.1 receiver inbound LOCAL_PREF 0 on received GRACEFUL_SHUTDOWN is unimplemented (Q-4 (a)) |
| `RFC8326-4.3-1` | BGP Implementers SHOULD provide configuration knobs that utilize the GRACEFUL_SHUTDOWN community to inform BGP neighbors in preparation for an impending neighbor shutdown. (§4.3) | SHOULD | 4.3 - BGP Implementation Support for Graceful Shutdown | **positive:** `interop/nightly` [`checkBGPGracefulShutdownDrainFRR`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_drain.go#L110). **negative:** no negative test. **nightly-only:** every test bound to this requirement runs in the scheduled workflow alone, so these tests are not run as part of the checks before integration |
| `RFC8326-6-1` | If this behavior is not tolerated by the ISP, it SHOULD monitor the use of the graceful shutdown community. (§6) | SHOULD | 6 - Security Considerations | **positive:** no positive test. **negative:** no negative test. **{not-applicable}:** "If this behavior is not tolerated by the ISP, it SHOULD monitor the use of the graceful shutdown community."; binds an operator; monitoring a peer's operational use of the graceful shutdown community is an ISP policy and operations responsibility rather than a protocol speaker requirement |
| `RFC8326-C.2.1-1` | A BGP speaker implementation MAY avoid such losses by ensuring that third-party NEXT_HOPs are resolved before installing paths using these NEXT_HOPs in the RIB. (§C.2.1) | MAY | C.2.1 - Unreachability Local to the ASBR | **positive:** no positive test. **negative:** no negative test |
| `RFC8326-C.2.1-2` | Alternatively, the operator (script) MAY ping third-party NEXT_HOPs that are expected to be used prior to establishing the session. (§C.2.1) | MAY | C.2.1 - Unreachability Local to the ASBR | **positive:** no positive test. **negative:** no negative test. **{not-applicable}:** "Alternatively, the operator (script) MAY ping third-party NEXT_HOPs that are expected to be used prior to establishing the session."; binds an operator; pre-pinging third-party NEXT_HOPs prior to session establishment is an operator maintenance script action rather than protocol speaker behavior |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC8326-x-1`](#rfc8326-x-1) The LOCAL_PREF value SHOULD be lower than any of the alternative paths. (§4) | {gap} | owner-approved deviation (Q-10, 2026-10-13): egress LOCAL_PREF 0 is set on every tagged iBGP copy (internal/component/bgp/drainverdict/verdict.go::judgeMatrix), while Ze's own Loc-RIB keeps the path's LOCAL_PREF instead of applying Section 4.2's inbound policy (not counted conformant); Section 4.1 receiver inbound LOCAL_PREF on received GRACEFUL_SHUTDOWN is also unimplemented (Q-4 (a)) |
| [`RFC8326-4-1`](#rfc8326-4-1) The RECOMMENDED value is 0. (§4) | {gap} | sender sets LOCAL_PREF 0 on every tagged iBGP copy (internal/component/bgp/drainverdict/verdict.go::judgeMatrix); Section 4.1 receiver inbound LOCAL_PREF 0 on received GRACEFUL_SHUTDOWN is unimplemented (Q-4 (a)) |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC8326-4.3-1`](#rfc8326-4.3-1)

BGP Implementers SHOULD provide configuration knobs that utilize the GRACEFUL_SHUTDOWN community to inform BGP neighbors in preparation for an impending neighbor shutdown. (§4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`checkBGPGracefulShutdownDrainFRR`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/bgp/check_drain.go#L110) | interop/nightly | revert, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | ze-work agent, spec-daemon-drain-before-stop Q-4, rfc8326 |
| Signed off | 2026-12-02 |
| Register | manual-walk |
| Source | standards/rfc/full/rfc8326.txt |
| Source fingerprint | ee4a14e2ca39d098 |
| Record | standards/rfc/extraction/rfc8326.json |
| Mapped sentences | 0 |
| Declined as scope | 2 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | Front matter | 1 | skipped (front-matter) | Front matter. Title block, Abstract, Status of This Memo, Copyright Notice and Table of Contents. The Abstract summarizes the GRACEFUL_SHUTDOWN community and operational procedures and directs no speaker. Its one site is the Copyright Notice boilerplate, excluded below. |
| `1` | Introduction | 0 | reviewed | Introduction. Motivates planned maintenance graceful shutdown, references RFC 1997 and RFC 6198, scopes out IBGP session shutdown and EBGP session establishment (deferred to informational Appendix C), and carries the BCP 14 (RFC 2119 / RFC 8174) key-words paragraph excluded by the scanner. No obligation on a speaker. |
| `2` | Terminology | 0 | reviewed | Terminology. Defines 'graceful shutdown initiator' and 'graceful shutdown receiver'. Pure definitions with no RFC 2119 keywords. |
| `3` | Packet Loss upon Manual EBGP Session Shutdown | 0 | reviewed | Packet Loss upon Manual EBGP Session Shutdown. Explains two causes of transient packet loss on EBGP shutdown (hidden alternate paths when RFC 7911 is unused, and transient FIB inconsistency) and states that RFC 8326 addresses only the first. Descriptive prose with no RFC 2119 keywords. |
| `4` | Procedure for EBGP Graceful Shutdown | 0 | reviewed | Procedure for EBGP Graceful Shutdown. States the goal of retaining paths with a lower LOCAL_PREF rather than withdrawing them, and carries two advisory BCP 14 statements: the LOCAL_PREF SHOULD (RFC8326-x-1) and the RECOMMENDED value 0 (RFC8326-4-1). Both are advisory and below the MUST-level scanner threshold, so both are declared unsourced here. |
| `4.1` | Pre-configuration | 0 | reviewed | Pre-configuration. Describes the receiver-side inbound EBGP route policy matching GRACEFUL_SHUTDOWN and setting LOCAL_PREF to a low value, referencing informational examples in Appendix B. Indicative operational procedure with no RFC 2119 keywords; the normative LOCAL_PREF strength sits in Section 4. |
| `4.2` | Operations at Maintenance Time | 0 | reviewed | Operations at Maintenance Time. Describes the initiator-side operational steps (outbound tag on the EBGP session, inbound tag with low LOCAL_PREF, wait for re-advertisement and convergence, session shutdown optionally using RFC 8203) and whole-router shutdown (tagging originated routes with low LOCAL_PREF). Indicative operational procedure with no RFC 2119 keywords. |
| `4.3` | BGP Implementation Support for Graceful Shutdown | 0 | reviewed | BGP Implementation Support for Graceful Shutdown. Carries one advisory SHOULD recommending that BGP implementers provide configuration knobs utilizing GRACEFUL_SHUTDOWN (RFC8326-4.3-1), and states that implementation details are outside scope. Advisory level, declared unsourced here. |
| `5` | IANA Considerations | 0 | skipped (iana) | IANA Considerations. Records that IANA renamed 'planned-shut' (0xFFFF0000) to 'GRACEFUL_SHUTDOWN' in the BGP Well-known Communities registry and updated the reference to RFC 8326. Binds IANA, not a speaker. |
| `6` | Security Considerations | 0 | reviewed | Security Considerations. Analyses inbound traffic-engineering abuse by a neighboring AS and carries one operator-bound SHOULD recommending that an ISP monitor use of the graceful shutdown community if abuse is not tolerated (RFC8326-6-1). Advisory level, declared unsourced here. |
| `7` | References | 0 | skipped (references) | References. Parent heading for sections 7.1 and 7.2. |
| `7.1` | Normative References: RFC 1997, RFC 2119, RFC 6198, RFC 8174 | 0 | skipped (references) | Normative References: RFC 1997, RFC 2119, RFC 6198, RFC 8174. |
| `7.2` | Informative References: BEST-EXTERNAL, RFC 7911, RFC 8203 | 0 | skipped (references) | Informative References: BEST-EXTERNAL, RFC 7911, RFC 8203. |
| `A` | Alternative Techniques with Limited Applicability | 0 | skipped (appendix-non-normative) | Alternative Techniques with Limited Applicability. Informative parent appendix introducing rejected alternatives referenced from Section 4. |
| `A.1` | Multi-Exit Discriminator Tweaking | 0 | skipped (appendix-non-normative) | Multi-Exit Discriminator Tweaking. Informative explanation of why MED tweaking has limited applicability. No RFC 2119 keywords. |
| `A.2` | IGP Distance Poisoning | 0 | skipped (appendix-non-normative) | IGP Distance Poisoning. Informative explanation of why IGP distance poisoning has limited applicability. No RFC 2119 keywords. |
| `B` | Configuration Examples | 0 | skipped (appendix-non-normative) | Configuration Examples. Explicitly states 'This appendix is non-normative.' Introduces routing policy examples. |
| `B.1` | Cisco IOS XR | 0 | skipped (appendix-non-normative) | Cisco IOS XR. Non-normative configuration example. |
| `B.2` | BIRD | 0 | skipped (appendix-non-normative) | BIRD. Non-normative configuration example. |
| `B.3` | OpenBGPD | 0 | skipped (appendix-non-normative) | OpenBGPD. Non-normative configuration example. |
| `C` | Beyond EBGP Graceful Shutdown | 0 | skipped (appendix-non-normative) | Beyond EBGP Graceful Shutdown. Informative parent appendix; Section 1 states that IBGP shutdown and EBGP establishment are out of scope and briefly discussed here for informational purposes. |
| `C.1` | IBGP Graceful Shutdown | 1 | reviewed | IBGP Graceful Shutdown. Informative discussion of IBGP session shutdown. Walked because the prose scan attributes one site here (C.1:1 on lowercase 'required'), which states the absence of any graceful shutdown requirement and is excluded below. |
| `C.2` | EBGP Session Establishment | 0 | skipped (appendix-non-normative) | EBGP Session Establishment. Informative introduction to the two causes of transient packet loss on EBGP establishment. |
| `C.2.1` | Unreachability Local to the ASBR | 0 | reviewed | Unreachability Local to the ASBR. Informative discussion of unresolved third-party NEXT_HOP MAC addresses containing two capitalised MAY statements: speaker-side NEXT_HOP resolution (RFC8326-C.2.1-1) and operator script pre-pinging (RFC8326-C.2.1-2). Both are advisory and declared unsourced here. |
| `C.2.2` | IBGP Convergence | 0 | skipped (appendix-non-normative) | IBGP Convergence. Informative Route Reflector convergence corner case, followed by Acknowledgments and Authors' Addresses (which have no numbered headings and fall under this section). |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `front:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | IETF Trust Copyright Notice boilerplate raised only by the case-insensitive prose scan on lowercase 'must'. It binds a person extracting Code Components from the document to retain Simplified BSD License text and directs no BGP protocol behavior. | Code Components extracted from this document must include Simplified BSD License text as described in Section 4.e of the Trust Legal Provisions and are provided without warranty as described in the Simplified BSD License. |
| `C.1:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Indicative descriptive prose in informational Appendix C.1, raised only by the case-insensitive prose scan on lowercase 'required'. Section 1 states that IBGP session shutdown is out of scope and Appendix C is informational; this sentence states that no graceful shutdown action is required rather than imposing an obligation. | As a consequence, no specific graceful shutdown action is required. |

## Superseded

No document obsoletes RFC 8326, so its obligations are stated where they were written.
