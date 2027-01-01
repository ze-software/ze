# RFC 4632 - Classless Inter-domain Routing (CIDR): The Internet Address Assignment and Aggregation Plan

Classless prefixes and the discard route of an aggregate. Every requirement listed for RFC 4632, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 3 | of 4 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 1 | of 4 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 4 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 4 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 0 | of 4 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Tests shown to detect a fault | 7 | 7 of 7 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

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
| Mandatory requirements (MUST level) | 4 | of 6 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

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
| Public row | Classless prefixes and the discard route of an aggregate |
| Automatic checks | Included |
| Requirements | 6 |
| Mandatory requirements (MUST level) | 4 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 7 |
| Tests linked to requirements | 7 |
| Recorded audit verdicts | 0 |
| Fault test records | 7 |
| Summary | `standards/rfc/short/rfc4632.md` |
| Requirement table | `standards/rfc/requirements/rfc4632.md` |
| RFC text | `standards/rfc/full/rfc4632.txt` |

## Automatic checks

Included in automatic checks: Owner decision 2026-12-23, "RFC 4632 is obviously in scope, the internet can not work without it". Ze forms BGP aggregates, stores and forwards classless prefixes and filters on them, so Sections 5, 5.1 and 5.3 bind it.

## Published support status

**Area:** Classless prefixes and the discard route of an aggregate

**Test verification:** 4 of 4 MUST proven

**Evidence:** unit 4

**Unmet:** -


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 3 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 1 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **4** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (3):** [`RFC4632-5-1`](#rfc4632-5-1), [`RFC4632-5.1-1`](#rfc4632-5.1-1), [`RFC4632-5.3-1`](#rfc4632-5.3-1)

**Annotated (including scoped evidence) (1):** [`RFC4632-5.1-2`](#rfc4632-5.1-2)

## Figures

- **MUST bar**: Ze verified 4
- **Overview bar**: Ze MUST verified 4, Not assessed 2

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
| SHOULD / MAY rows | 2 |
| SHOULD verified | 0 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 2 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc4632.json](../../../../../data/rfc/rfc4632.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC4632-5-1` | Similarly, routing and forwarding tables in layer-3 network equipment must be organized to store both prefix and prefix length or mask. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC4632EachPrefixLengthIsItsOwnRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4632_cidr_test.go#L17). **negative:** `unit/verify` [`TestRFC4632EachPrefixLengthIsItsOwnRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4632_cidr_test.go#L18) |
| `RFC4632-5.1-1` | A router that generates an aggregate route for multiple, more-specific routes must discard packets that match the aggregate route, but not any of the more-specific routes. (§5.1) | MUST | 5.1 | **positive:** `unit/verify` [`TestAggregateIsADiscardRouteOnThisRouter`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4632_aggregate_discard_test.go#L50). **negative:** `unit/verify` [`TestAggregateIsADiscardRouteOnThisRouter`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4632_aggregate_discard_test.go#L51) |
| `RFC4632-5.1-2` | Note that the degenerate route to prefix 0.0.0.0/0 is used as a default route and MUST be accepted by all implementations. (§5.1) | MUST | 5.1 | **positive:** `unit/verify` [`TestRFC4632EachPrefixLengthIsItsOwnRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4632_cidr_test.go#L19). **negative:** no negative test. **{single-polarity}:** the obligation is to ACCEPT one route, so there is no non-conformant input to refuse, and a negative case could only assert the absence of an error |
| `RFC4632-5.3-1` | Implementations that filter route advertisements must allow masks or prefix lengths in filter elements. (§5.3) | MUST | 5.3 | **positive:** `unit/verify` [`TestMatchesPrefix`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_prefix/rfc4632_match_test.go#L18). **negative:** `unit/verify` [`TestMatchesPrefix`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_prefix/rfc4632_match_test.go#L19) |
| `RFC4632-5.1-3` | An implementation following these rules should also be generalized, so that an arbitrary network number and mask are accepted for all routing destinations. (§5.1) | SHOULD | 5.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC4632-5.1-4` | Further, to protect against accidental advertisements of this route via the inter-domain protocol, this route should only be advertised to another routing domain when a router is explicitly configured to do so, never as a non-configured, "default" option. (§5.1) | SHOULD | 5.1 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

RFC 4632 lists no missing behavior, and every mandatory requirement included in automatic checks has a linked test.

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC4632-5-1`](#rfc4632-5-1)

Similarly, routing and forwarding tables in layer-3 network equipment must be organized to store both prefix and prefix length or mask. (§5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC4632EachPrefixLengthIsItsOwnRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4632_cidr_test.go#L18) | unit/verify | mutant, verified |
| positive | [`TestRFC4632EachPrefixLengthIsItsOwnRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4632_cidr_test.go#L17) | unit/verify | mutant, verified |

### [`RFC4632-5.1-1`](#rfc4632-5.1-1)

A router that generates an aggregate route for multiple, more-specific routes must discard packets that match the aggregate route, but not any of the more-specific routes. (§5.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestAggregateIsADiscardRouteOnThisRouter`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4632_aggregate_discard_test.go#L51) | unit/verify | mutant, verified |
| positive | [`TestAggregateIsADiscardRouteOnThisRouter`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4632_aggregate_discard_test.go#L50) | unit/verify | mutant, verified |

### [`RFC4632-5.1-2`](#rfc4632-5.1-2)

Note that the degenerate route to prefix 0.0.0.0/0 is used as a default route and MUST be accepted by all implementations. (§5.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC4632EachPrefixLengthIsItsOwnRoute`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/rib/rfc4632_cidr_test.go#L19) | unit/verify | mutant, verified |

### [`RFC4632-5.3-1`](#rfc4632-5.3-1)

Implementations that filter route advertisements must allow masks or prefix lengths in filter elements. (§5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestMatchesPrefix`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_prefix/rfc4632_match_test.go#L19) | unit/verify | mutant, verified |
| positive | [`TestMatchesPrefix`](https://github.com/ze-software/ze/blob/main/internal/component/bgp/plugins/filter_prefix/rfc4632_match_test.go#L18) | unit/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | main session, bgp aggregate work |
| Signed off | 2026-12-23 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc4632.txt |
| Source fingerprint | 51da37252f4521f5 |
| Record | standards/rfc/extraction/rfc4632.json |
| Mapped sentences | 1 |
| Declined as scope | 0 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | skipped (front-matter) | Title block, status, copyright notice, abstract and table of contents. They state scope and bind nobody. |
| `1` | Introduction: what CIDR is for | 0 | reviewed | Introduction: what CIDR is for. No obligation. |
| `2` | History of the address exhaustion and routing table growth | 0 | reviewed | History of the address exhaustion and routing table growth. No obligation. |
| `3` | Defines classless addressing as the solution | 0 | reviewed | Defines classless addressing as the solution. Descriptive. |
| `3.1` | Defines the prefix/length notation and tabulates the lengths | 0 | reviewed | Defines the prefix/length notation and tabulates the lengths. Descriptive. |
| `4` | How address blocks are assigned to registries and providers | 0 | reviewed | How address blocks are assigned to registries and providers. It binds registries and providers, not a router. |
| `4.1` | not stated | 0 | reviewed | How aggregation follows address assignment, and which prefixes of a multi-homed or renumbered site are announced. It binds the organizations that announce them. |
| `4.2` | Distribution of blocks by the registries | 0 | reviewed | Distribution of blocks by the registries. It binds no router. |
| `5` | not stated | 0 | reviewed | The lowercase must on routing and forwarding tables binds equipment and is RFC4632-5-1. The sentence that prefix lengths must be carried in routing protocols binds the protocols, and names BGP-4, OSPF and IS-IS as meeting it. |
| `5.1` | not stated | 1 | reviewed | Rule 2 binds a router that generates an aggregate and is RFC4632-5.1-1; it is a lowercase must, so the derivation sees no site. The capitalized MUST is RFC4632-5.1-2. Rule 1 binds the domains that announce a multi-homed network. The two should sentences are RFC4632-5.1-3 and RFC4632-5.1-4. |
| `5.2` | Explains why the two rules of Section 5.1 work | 0 | reviewed | Explains why the two rules of Section 5.1 work. Its "must not follow" sentences restate rule 2, RFC4632-5.1-1, for a child network and for the default route. |
| `5.3` | not stated | 0 | reviewed | The lowercase must on filter elements binds an implementation that filters and is RFC4632-5.3-1. The sentence on verifying announcements states the purpose of that filter. |
| `5.4` | not stated | 0 | reviewed | Who is responsible for aggregation, and advice on proxy aggregation and on route flapping. It binds the operator who configures an aggregate. |
| `5.5` | not stated | 0 | reviewed | Transit networks must use iBGP to carry routes learned from other providers. It binds the design of a network, not an implementation. |
| `6` | Heading of the worked example | 0 | reviewed | Heading of the worked example. |
| `6.1` | Worked example of address delegation | 0 | reviewed | Worked example of address delegation. |
| `6.2` | Worked example of the announcements that follow | 0 | reviewed | Worked example of the announcements that follow. Its musts apply Section 5.1 rule 1 to the example. |
| `7` | not stated | 0 | reviewed | Domain name service considerations for delegating reverse zones. It binds zone operators. |
| `8` | Transition to a longest-match Internet, as history | 0 | reviewed | Transition to a longest-match Internet, as history. |
| `9` | Analysis of the effect on global routing state | 0 | reviewed | Analysis of the effect on global routing state. Descriptive. |
| `10` | not stated | 0 | reviewed | Conclusions and recommendations on address assignment and announcement policy. It binds registries and providers. |
| `11` | not stated | 0 | reviewed | Status of the CIDR documents this one updates or makes historic. No obligation. |
| `12` | Security considerations | 0 | reviewed | Security considerations. Descriptive, no obligation of an implementation. |
| `13` | Acknowledgements | 0 | skipped (acknowledgements) | Acknowledgements. They bind nobody. |
| `14` | Reference list | 0 | skipped (references) | Reference list. It binds nobody. |
| `14.1` | Reference list | 0 | skipped (references) | Reference list. It binds nobody. |
| `14.2` | Reference list | 0 | skipped (references) | Reference list. It binds nobody. |

### Excluded sentences

The review of RFC 4632 excluded no sentences: every sentence identified as an obligation is linked to a requirement.

## Superseded

No document obsoletes RFC 4632, so its obligations are stated where they were written.
