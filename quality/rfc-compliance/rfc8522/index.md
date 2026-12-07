# RFC 8522 - Looking Glass Command Set

Looking Glass command set API. Every requirement listed for RFC 8522, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 13 | of 18 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 5 | of 18 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 18 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 18 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 0 | of 18 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Tests shown to detect a fault | 41 | 41 of 41 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test, its stated claim, and the relevant code are checked against the saved record for changes; the deliberate fault is not run again. Having both positive and negative tests verifies a requirement only after both tests have been shown to detect a fault |
| Audit verdicts | 23 | of 18 mandatory requirements reviewed | 0 weak, wrong or unimplemented, 0 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 18 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 18 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 18 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified: it is OS verified once a tagged test checks that layer's behavior on the state Ze installs, with a recorded break, and an OS testing gap until then |
| Optional feature declined | 0 | of 18 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 18 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 18 | of 23 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 18 mandatory requirements: they add up to 18. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | Looking Glass command set API |
| Automatic checks | Included |
| Requirements | 23 |
| Mandatory requirements (MUST level) | 18 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 41 |
| Tests linked to requirements | 41 |
| Recorded audit verdicts | 23 |
| Fault test records | 41 |
| Summary | `standards/rfc/short/rfc8522.md` |
| Requirement table | `standards/rfc/requirements/rfc8522.md` |
| RFC text | `standards/rfc/full/rfc8522.txt` |

## Automatic checks

Included in automatic checks: The document cites neither RFC 2119 nor BCP 14 and uses no capitalised keyword, but it specifies an HTTP API with obligations in lower-case "must" and "mandatory" sentences, so it is walked at register prose and its server obligations are gated at MUST level. 18 gated rows: 16 sourced from a "must" site and two unsourced ("Implementation of the ping command is mandatory." in Section 3.1.1 and the same for "show route" in Section 3.2.1, which the modal inventory cannot see). All 18 gated rows and 5 advisory rows are implemented in Ze's looking glass HTTP server under /.well-known/looking-glass/v1/ (internal/component/lg/handler_rfc8522.go, server.go, auth.go) with strict JSend envelopes, HTTPS by default (with operator-selected tls false permitted in open mode), per-IP rate limiting, mandatory ping/show-route/organizational commands, and optional traceroute/BGP commands. Site 2:1 binds the API client and is excluded as binds-another-role. The walk is recorded in standards/rfc/extraction/rfc8522.json at register prose. Enrolled 2026-10-26.

## Published support status

**Area:** Looking Glass command set API

**Test verification:** 18 of 18 MUST proven

**Evidence:** unit 18

**Unmet:** -


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 13 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 5 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **18** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (13):** [`RFC8522-2-1`](#rfc8522-2-1), [`RFC8522-2-2`](#rfc8522-2-2), [`RFC8522-2-3`](#rfc8522-2-3), [`RFC8522-2.3-1`](#rfc8522-2.3-1), [`RFC8522-2.3-2`](#rfc8522-2.3-2), [`RFC8522-2.3.1-1`](#rfc8522-2.3.1-1), [`RFC8522-2.3.2-1`](#rfc8522-2.3.2-1), [`RFC8522-2.3.3-1`](#rfc8522-2.3.3-1), [`RFC8522-3.1.1-1`](#rfc8522-3.1.1-1), [`RFC8522-3.2.1-1`](#rfc8522-3.2.1-1), [`RFC8522-3.3-1`](#rfc8522-3.3-1), [`RFC8522-3.3.2-1`](#rfc8522-3.3.2-1), [`RFC8522-6-1`](#rfc8522-6-1)

**Annotated (including scoped evidence) (5):** [`RFC8522-2.2-1`](#rfc8522-2.2-1), [`RFC8522-2.3.1-2`](#rfc8522-2.3.1-2), [`RFC8522-2.3.1-3`](#rfc8522-2.3.1-3), [`RFC8522-2.3.1-4`](#rfc8522-2.3.1-4), [`RFC8522-2.3.1-5`](#rfc8522-2.3.1-5)

## Figures

- **MUST bar**: Ze verified 18
- **Overview bar**: Ze MUST verified 18, SHOULD verified 5

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | complete |
| MUST rows | 18 |
| MUST rows kept (the MUST bar) | 18 |
| Ze verified | 18 |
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
| SHOULD verified | 5 |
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

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. Behavior provided by the operating system or a library is OS verified when a test checks it using the settings Ze installs and has also been shown to detect a deliberate fault; until then, it is an OS testing gap. Tests awaiting verification counts requirements a tagged test covers that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc8522.json](../../../data/rfc/rfc8522.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC8522-2-1` | The path component of the resource URI must use the prefix of ".well- known/looking-glass" (see Section 5.1) to stay namespace neutral. (§2) | MUST | 2 | **positive:** `unit/verify` [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L234). **negative:** `unit/verify` [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L235) |
| `RFC8522-2-2` | The client must not be able to execute random commands on the targeting router. (§2) | MUST NOT | 2 | **positive:** `unit/verify` [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L236). **negative:** `unit/verify` [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L237) |
| `RFC8522-2-3` | There must not be any direct communication between the client and the router. (§2) | MUST NOT | 2 | **positive:** `unit/verify` [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L238). **negative:** `unit/verify` [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L239) |
| `RFC8522-2.2-1` | The server must ignore its value. (§2.2) | MUST | 2.2 | **positive:** `unit/verify` [`TestRFC8522RandomParameterIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L344). **negative:** no negative test. **{single-polarity}:** the server unconditionally ignores the cache-buster random query parameter in parseRFC8522Query (internal/component/lg/handler_rfc8522.go) so no value of random is invalid or rejected; positive verifies empty, alphanumeric, and special-character values dispatch the identical command and return identical data to a baseline request without random |
| `RFC8522-2.3-1` | The response text must comply with the JSON syntax specification JSend, which is briefly explained in Appendix A. (§2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L397). **negative:** `unit/verify` [`TestRFC8522NonCanonicalPathAnswersJSend`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L1114) |
| `RFC8522-2.3-2` | Consequently, every response must contain a "status" field of either "success", "fail", or "error" as explained in the following sections. (§2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L398). **negative:** `unit/verify` [`TestRFC8522NonCanonicalPathAnswersJSend`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L1115) |
| `RFC8522-2.3.1-1` | A successful response must set the "status" field to "success". (§2.3.1) | MUST | 2.3.1 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L399). **negative:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L400) |
| `RFC8522-2.3.1-2` | It must also contain a "data" object including the following information: (§2.3.1) | MUST | 2.3.1 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L401). **negative:** no negative test. **{single-polarity}:** writeRFC8522Success and rfc8522BaseData (internal/component/lg/handler_rfc8522.go) unconditionally emit a non-null data object on every successful response, leaving no non-conformant input path to reject |
| `RFC8522-2.3.1-3` | Combined date and time in UTC ISO 8601 [iso8601] indicating when the operation finished. This information must be present. (§2.3.1) | MUST | 2.3.1 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L402). **negative:** no negative test. **{single-polarity}:** rfc8522BaseData (internal/component/lg/handler_rfc8522.go) always stamps performed_at with time.Now().UTC().Format(time.RFC3339) at command completion, with no input that can omit or non-UTC-format it |
| `RFC8522-2.3.1-4` | Amount of seconds (wallclock) used to run the command. This information must be present. (§2.3.1) | MUST | 2.3.1 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L403). **negative:** no negative test. **{single-polarity}:** rfc8522BaseData (internal/component/lg/handler_rfc8522.go) always computes runtime from now.Sub(start).Seconds() rounded to milliseconds with no input that omits it; positive verifies data.runtime is bounded between its lower bound and the measured request duration plus 1ms on delayed and timed-out commands |
| `RFC8522-2.3.1-5` | Adding more information to the response is permitted and must be placed inside the "data" object. (§2.3.1) | MUST | 2.3.1 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L404). **negative:** no negative test. **{single-polarity}:** writeRFC8522Success and writeRFC8522Fail accept only a data map and emit a fixed two-key top-level object with "status" and "data", so no code path emits extra top-level keys |
| `RFC8522-2.3.2-1` | The response message must set the "status" field to "fail" and must contain the "data" object with command-specific content listed in Section 2.3.1. (§2.3.2) | MUST | 2.3.2 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L407). **negative:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L408) |
| `RFC8522-2.3.3-1` | The response message must set the "status" field to "error" and must contain the "message" key, which keeps a meaningful message, explaining what went wrong. (§2.3.3) | MUST | 2.3.3 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L409). **negative:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L410) |
| `RFC8522-3.1.1-1` | Implementation of the ping command is mandatory. (§3.1.1) | REQUIRED | 3.1.1 | **positive:** `unit/verify` [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L667). **negative:** `unit/verify` [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L668) |
| `RFC8522-3.2.1-1` | Implementation of the "show route" command is mandatory. (§3.2.1) | REQUIRED | 3.2.1 | **positive:** `unit/verify` [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L669). **negative:** `unit/verify` [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L670) |
| `RFC8522-3.3-1` | The following organizational commands must be included in the implementation. (§3.3) | MUST | 3.3 | **positive:** `unit/verify` [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L671). **negative:** `unit/verify` [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L672) |
| `RFC8522-3.3.2-1` | The response must contain the router's hostname and router index. (§3.3.2) | MUST | 3.3.2 | **positive:** `unit/verify` [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L673). **negative:** `unit/verify` [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L674) |
| `RFC8522-6-1` | The use of HTTPS is required to ensure a high level of security, privacy, and confidentiality during transit. (§6) | REQUIRED | 6 | **positive:** `unit/verify` [`TestRFC8522ServesHTTPSAndConfiguredPlaintext`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L915). **negative:** `unit/verify` [`TestRFC8522ServesHTTPSAndConfiguredPlaintext`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L916) |
| `RFC8522-2.3.1-6` | The HTTP status code should be 200. (§2.3.1) | SHOULD | 2.3.1 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L405). **negative:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L406) |
| `RFC8522-2.3.3-3` | The HTTP status code should be 400 in case of a client-side error, 500 in case of a server-side error, or 502 for errors occurring on the target router. (§2.3.3) | SHOULD | 2.3.3 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L412). **positive:** `unit/verify` [`TestRFC8522RateLimiting`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L1074). **negative:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L413) |
| `RFC8522-2.3.3-4` | Code 504 should be used when a command timed out. (§2.3.3) | SHOULD | 2.3.3 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L414). **negative:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L415) |
| `RFC8522-6.1-1` | It is recommended that implementers of the Looking Glass API take steps to mitigate the above described abuse. (§6.1) | RECOMMENDED | 6.1 | **positive:** `unit/verify` [`TestRFC8522RateLimiting`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L1072). **negative:** `unit/verify` [`TestRFC8522RateLimiting`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L1073) |
| `RFC8522-2.3.3-2` | The response may contain the "data" key with required values listed in Section 2.3.1. (§2.3.3) | MAY | 2.3.3 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L411). **negative:** no negative test. **{single-polarity}:** optional permission to include data with performed_at and runtime on error responses; positive verifies router-failure and timeout error responses include valid performed_at and elapsed runtime |

## Gaps and untested MUSTs

RFC 8522 lists no missing behavior, and every mandatory requirement included in automatic checks has a linked test.

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior.

### [`RFC8522-2-1`](#rfc8522-2-1)

The path component of the resource URI must use the prefix of ".well- known/looking-glass" (see Section 5.1) to stay namespace neutral. (§2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-audited against RFC 8522 Section 2 after commit 8951ded4f9 dropped the always-true useTLS arg on rfc8522Request (which still populates req.TLS via rfc8522RequestFrom(..., true)). TestRFC8522WellKnownPrefixAndRejections isolates the /.well-known/looking-glass prefix in both polarities: positive GET /.well-known/looking-glass/v1/routers asserts HTTP 200, no Location redirect, and jsendSuccess; negative GET /looking-glass/v1/routers asserts HTTP 404.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L235) | unit/verify | revert, verified |
| positive | [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L234) | unit/verify | revert, verified |

### [`RFC8522-2-2`](#rfc8522-2-2)

The client must not be able to execute random commands on the targeting router. (§2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-audited against RFC 8522 Section 2 after commit 8951ded4f9 dropped the always-true useTLS arg on rfc8522Request. TestRFC8522WellKnownPrefixAndRejections proves both polarities: positive allowlisted GET /.well-known/looking-glass/v1/ping/192.0.2.1 returns HTTP 200 and dispatches exact "show ping 192.0.2.1", while negative unknown commands, POST method, shell/pipe/space injection payloads, and unknown router/routerindex return HTTP 400 JSend error with len(calls) == 0.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L237) | unit/verify | revert, verified |
| positive | [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L236) | unit/verify | revert, verified |

### [`RFC8522-2-3`](#rfc8522-2-3)

There must not be any direct communication between the client and the router. (§2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-audited against RFC 8522 Section 2 after commit 8951ded4f9 dropped the always-true useTLS arg on rfc8522Request. TestRFC8522WellKnownPrefixAndRejections proves both polarities: positive recPing dispatches solely through CommandDispatcher with empty Location header and recErr returns HTTP 502 without leaking errRFC8522TestEngineFailed; negative Upgrade: websocket request returns HTTP 400 JSend error with len(calls) == 0.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L239) | unit/verify | revert, verified |
| positive | [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L238) | unit/verify | revert, verified |

### [`RFC8522-2.2-1`](#rfc8522-2.2-1)

The server must ignore its value. (§2.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-audited against RFC 8522 Section 2.2 after commit 8951ded4f9 dropped the always-true useTLS arg on rfc8522Request. TestRFC8522RandomParameterIgnored compares empty, alphanumeric, and case-insensitive special-character random/RANDOM queries against a baseline ping request, asserting HTTP 200, jsendSuccess, identical payload fields via reflect.DeepEqual, and exact "show ping 192.0.2.1" dispatch. {single-polarity: positive} holds against parseRFC8522Query unconditionally ignoring random.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8522RandomParameterIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L344) | unit/verify | revert, verified |

### [`RFC8522-2.3-1`](#rfc8522-2.3-1)

The response text must comply with the JSON syntax specification JSend, which is briefly explained in Appendix A. (§2.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-audited against RFC 8522 Section 2.3 and Appendix A after commit 8951ded4f9 dropped the always-true useTLS arg on rfc8522Request. Positive TestRFC8522JSendEnvelopeAndTiming verifies Content-Type application/json via decodeJSend and exact Appendix A top-level keys via assertJSendKeys across success, fail, 400, 401, 500, 502, and 504 responses. Negative TestRFC8522NonCanonicalPathAnswersJSend proves five non-canonical paths under /.well-known/looking-glass/ are intercepted by routeRFC8522 ahead of ServeMux and return HTTP 400 JSend JSON with no Location header or HTML body, while /lg//peers retains ServeMux 307 redirect.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522NonCanonicalPathAnswersJSend`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L1114) | unit/verify | revert, verified |
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L397) | unit/verify | revert, verified |

### [`RFC8522-2.3-2`](#rfc8522-2.3-2)

Consequently, every response must contain a "status" field of either "success", "fail", or "error" as explained in the following sections. (§2.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-audited against RFC 8522 Section 2.3 after commit 8951ded4f9 dropped the always-true useTLS arg on rfc8522Request. Positive TestRFC8522JSendEnvelopeAndTiming asserts exact status values ("success", "fail", "error") via assertJSendKeys across every response class. Negative TestRFC8522NonCanonicalPathAnswersJSend proves non-canonical paths under /.well-known/looking-glass/ return JSend JSON with status "error" instead of a ServeMux redirect lacking a status field.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522NonCanonicalPathAnswersJSend`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L1115) | unit/verify | revert, verified |
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L398) | unit/verify | revert, verified |

### [`RFC8522-2.3.1-1`](#rfc8522-2.3.1-1)

A successful response must set the "status" field to "success". (§2.3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-audited against RFC 8522 Section 2.3.1 after commit 8951ded4f9 dropped the always-true useTLS arg on rfc8522Request. Positive TestRFC8522JSendEnvelopeAndTiming asserts exact status "success" on reachable ping, found show route, routers, and routers/0. Negative checks assert operational failures (0% ping, missing route) return "fail" and error responses (400, 401, 500, 502, 504) return "error", never "success".

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L400) | unit/verify | revert, verified |
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L399) | unit/verify | revert, verified |

### [`RFC8522-2.3.1-2`](#rfc8522-2.3.1-2)

It must also contain a "data" object including the following information: (§2.3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-audited against RFC 8522 Section 2.3.1 after commit 8951ded4f9 dropped the always-true useTLS arg on rfc8522Request. Positive TestRFC8522JSendEnvelopeAndTiming asserts a non-null JSON data object via assertJSendKeys on recOK, recRouteOK, recRouters, and recDetails, and checks performed_at, runtime, router, format, and non-empty output inside data. {single-polarity: positive} holds because writeRFC8522Success and rfc8522BaseData unconditionally emit a non-nil data object.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L401) | unit/verify | revert, verified |

### [`RFC8522-2.3.1-3`](#rfc8522-2.3.1-3)

Combined date and time in UTC ISO 8601 [iso8601] indicating when the operation finished. This information must be present. (§2.3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-audited against RFC 8522 Section 2.3.1 after commit 8951ded4f9 dropped the always-true useTLS arg on rfc8522Request. Positive TestRFC8522JSendEnvelopeAndTiming pins time.Local to TEST+02 to catch missing .UTC(), asserts UTC ISO 8601 Z-suffix and RFC3339 parse within [before, after], and uses boundarySrv sleeping past a UTC second boundary to prove performed_at reflects completion time rather than start time. {single-polarity: positive} holds against rfc8522BaseData.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L402) | unit/verify | revert, verified |

### [`RFC8522-2.3.1-4`](#rfc8522-2.3.1-4)

Amount of seconds (wallclock) used to run the command. This information must be present. (§2.3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-audited against RFC 8522 Section 2.3.1 after commit 8951ded4f9 dropped the always-true useTLS arg on rfc8522Request. Positive TestRFC8522JSendEnvelopeAndTiming verifies numeric data.runtime >= 0 and bounds wallclock seconds in [0.01, measured+1ms] on a 15ms dispatch and [0.015, measured+1ms] on a 20ms timeout. {single-polarity: positive} holds against rfc8522BaseData unconditionally computing now.Sub(start).Seconds().

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L403) | unit/verify | revert, verified |

### [`RFC8522-2.3.1-5`](#rfc8522-2.3.1-5)

Adding more information to the response is permitted and must be placed inside the "data" object. (§2.3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-audited against RFC 8522 Section 2.3.1 after commit 8951ded4f9 dropped the always-true useTLS arg on rfc8522Request. Positive TestRFC8522JSendEnvelopeAndTiming asserts extra fields (min, avg, max, rate, routers, id, name) reside inside data and never leak to top level, and assertJSendKeys enforces exactly two top-level keys (status, data) on success and fail. {single-polarity: positive} holds against writeRFC8522Success and writeRFC8522Fail.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L404) | unit/verify | revert, verified |

### [`RFC8522-2.3.2-1`](#rfc8522-2.3.2-1)

The response message must set the "status" field to "fail" and must contain the "data" object with command-specific content listed in Section 2.3.1. (§2.3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-audited against RFC 8522 Section 2.3.2 after commit 8951ded4f9 dropped the always-true useTLS arg on rfc8522Request. Positive TestRFC8522JSendEnvelopeAndTiming asserts 0% ping (recFail) and missing route (recMiss) return HTTP 200, exact status "fail", strict two-key JSend envelope, performed_at, runtime, format, non-empty output, and rate 0 on ping. Negative reachable ping and found route assert status "success", not "fail".

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L408) | unit/verify | revert, verified |
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L407) | unit/verify | revert, verified |

### [`RFC8522-2.3.3-1`](#rfc8522-2.3.3-1)

The response message must set the "status" field to "error" and must contain the "message" key, which keeps a meaningful message, explaining what went wrong. (§2.3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-audited against RFC 8522 Section 2.3.3 after commit 8951ded4f9 dropped the always-true useTLS arg on rfc8522Request. Positive TestRFC8522JSendEnvelopeAndTiming asserts exact status "error", strict JSend error keys, and cause-specific non-empty messages across 400 (host), 401 (unauthorized), 500 (non-empty), 502 (redacted engine error), and 504 (timed out). Negative success and fail responses assert "success" or "fail", never "error".

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L410) | unit/verify | revert, verified |
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L409) | unit/verify | revert, verified |

### [`RFC8522-3.1.1-1`](#rfc8522-3.1.1-1)

Implementation of the ping command is mandatory. (§3.1.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-audited against RFC 8522 Section 3.1.1 after commit 8951ded4f9 dropped the always-true useTLS arg on rfc8522Request. TestRFC8522MandatoryCommands proves both polarities: positive pingCases executes IPv4, IPv6 (protocol=2,1), and DNS hostname targets asserting HTTP 200, jsendSuccess, exact min/avg/max, rate 100, and non-empty output; negative badPing rejects protocol mismatch and invalid host with HTTP 400 JSend error.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L668) | unit/verify | revert, verified |
| positive | [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L667) | unit/verify | revert, verified |

### [`RFC8522-3.2.1-1`](#rfc8522-3.2.1-1)

Implementation of the "show route" command is mandatory. (§3.2.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-audited against RFC 8522 Section 3.2.1 after commit 8951ded4f9 dropped the always-true useTLS arg on rfc8522Request. TestRFC8522MandatoryCommands proves both polarities: positive IPv4/IPv6 CIDR and bare IP lookups assert HTTP 200, jsendSuccess, and expected prefix/gateway in output while missing routes return jsendFail; negative malformed address and protocol mismatch return HTTP 400 JSend error.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L670) | unit/verify | revert, verified |
| positive | [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L669) | unit/verify | revert, verified |

### [`RFC8522-3.3-1`](#rfc8522-3.3-1)

The following organizational commands must be included in the implementation. (§3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-audited against RFC 8522 Section 3.3 after commit 8951ded4f9 dropped the always-true useTLS arg on rfc8522Request. TestRFC8522MandatoryCommands proves both polarities: positive routers, routers/0, and cmd (verifying command, href, description, arguments on every entry plus mandatory ping and show route) return HTTP 200 JSend success; negative /v1/routers/1, /v1/routers/abc, /v1/routers/0/extra, and /v1/cmd/extra return HTTP 400 JSend error.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L672) | unit/verify | revert, verified |
| positive | [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L671) | unit/verify | revert, verified |

### [`RFC8522-3.3.2-1`](#rfc8522-3.3.2-1)

The response must contain the router's hostname and router index. (§3.3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-audited against RFC 8522 Section 3.3.2 after commit 8951ded4f9 dropped the always-true useTLS arg on rfc8522Request. TestRFC8522MandatoryCommands proves both polarities: positive GET /.well-known/looking-glass/v1/routers/0 asserts HTTP 200, jsendSuccess, data.name == testRFC8522Hostname, and data.id == 0; negative /v1/routers/1, /v1/routers/abc, and /v1/routers/0/extra return HTTP 400 JSend error.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L674) | unit/verify | revert, verified |
| positive | [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L673) | unit/verify | revert, verified |

### [`RFC8522-6-1`](#rfc8522-6-1)

The use of HTTPS is required to ensure a high level of security, privacy, and confidentiality during transit. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Both polarities are proven on the assessed default configuration path with {single-polarity} removed from standards/rfc/short/rfc8522.md: Positive (TestRFC8522ServesHTTPSAndConfiguredPlaintext) parses a default looking-glass config (tls leaf omitted) through zeconfig.YANGSchema, ResolveEffectiveLG, and PlanLGEndpoints (with LGStorePresent), asserts len(plan.Bindings) == 1 && plan.Bindings[0].TLS == true, starts a live LGServer from that planned binding, and asserts live HTTPS GET /.well-known/looking-glass/v1/routers returns HTTP 200 JSend success. Negative sends a live plaintext HTTP GET /.well-known/looking-glass/v1/routers to that same default TLS listener (tlsSrv.Address()) and asserts it is rejected by transportListener (transport error or HTTP 400 TLS mismatch, never HTTP 200 JSend). Operator-selected AC-31 plaintext HTTP modes (open and loopback secret) are verified separately in the same test.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522ServesHTTPSAndConfiguredPlaintext`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L916) | unit/verify | revert, verified |
| positive | [`TestRFC8522ServesHTTPSAndConfiguredPlaintext`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L915) | unit/verify | revert, verified |

### [`RFC8522-2.3.1-6`](#rfc8522-2.3.1-6)

The HTTP status code should be 200. (§2.3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-audited against RFC 8522 Section 2.3.1 after commit 8951ded4f9 dropped the always-true useTLS arg on rfc8522Request. Positive TestRFC8522JSendEnvelopeAndTiming asserts exact HTTP 200 on success and operational-fail responses (recOK, recRouteOK, recSlow, recBoundary, recFail, recMiss). Negative error paths assert exact non-200 status codes (400, 401, 500, 502, 504).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L406) | unit/verify | revert, verified |
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L405) | unit/verify | revert, verified |

### [`RFC8522-2.3.3-3`](#rfc8522-2.3.3-3)

The HTTP status code should be 400 in case of a client-side error, 500 in case of a server-side error, or 502 for errors occurring on the target router. (§2.3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged against RFC 8522 Section 2.3.3 ('The HTTP status code should be 400 in case of a client-side error, 500 in case of a server-side error, or 502 for errors occurring on the target router.') after commit 571440bec9 removed the always-true useTLS bool parameter from helper rfc8522RequestFrom and its three call sites in TestRFC8522RateLimiting (pure unparam lint fix; req.TLS remains unconditionally populated with TLS 1.3). Read standards/rfc/full/rfc8522.txt Section 2.3.3, standards/rfc/short/rfc8522.md, handler_rfc8522.go, and TestRFC8522RateLimiting. On the assessed default path (auth-mode open), TestRFC8522JSendEnvelopeAndTiming (unchanged) asserts HTTP 400/500/502 on errors and 200 on success, and TestRFC8522RateLimiting asserts HTTP 400 JSend error on per-IP rate limit exceeded.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L413) | unit/verify | revert, verified |
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L412) | unit/verify | revert, verified |
| positive | [`TestRFC8522RateLimiting`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L1074) | unit/verify | revert, verified |

### [`RFC8522-2.3.3-4`](#rfc8522-2.3.3-4)

Code 504 should be used when a command timed out. (§2.3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-audited against RFC 8522 Section 2.3.3 after commit 8951ded4f9 dropped the always-true useTLS arg on rfc8522Request. Positive TestRFC8522JSendEnvelopeAndTiming asserts exact HTTP 504 with JSend error and "timed out" message on command timeout (runtime=0.02). Negative non-timeout router dispatch error (recRouter) asserts exact HTTP 502 rather than 504.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L415) | unit/verify | revert, verified |
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L414) | unit/verify | revert, verified |

### [`RFC8522-6.1-1`](#rfc8522-6.1-1)

It is recommended that implementers of the Looking Glass API take steps to mitigate the above described abuse. (§6.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged against RFC 8522 Section 6.1 ('It is recommended that implementers of the Looking Glass API take steps to mitigate the above described abuse.') after commit 571440bec9 removed the always-true useTLS bool parameter from helper rfc8522RequestFrom and its three call sites in TestRFC8522RateLimiting (pure unparam lint fix; req.TLS remains unconditionally populated with TLS 1.3). Read standards/rfc/full/rfc8522.txt Section 6.1, standards/rfc/short/rfc8522.md, handler_rfc8522.go (rfc8522RateLimiter.allow), and TestRFC8522RateLimiting. All assertions are unchanged: requests within the per-minute limit from client A and a request from distinct client B while client A is throttled return HTTP 200 JSend success (positive); the 3rd request from client A (different ephemeral port) returns HTTP 400 JSend error naming rate limit (negative).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522RateLimiting`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L1073) | unit/verify | revert, verified |
| positive | [`TestRFC8522RateLimiting`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L1072) | unit/verify | revert, verified |

### [`RFC8522-2.3.3-2`](#rfc8522-2.3.3-2)

The response may contain the "data" key with required values listed in Section 2.3.1. (§2.3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-audited against RFC 8522 Section 2.3.3 after commit 8951ded4f9 dropped the always-true useTLS arg on rfc8522Request. Positive TestRFC8522JSendEnvelopeAndTiming verifies optional MAY data on 502 router error and 504 timeout error responses includes valid UTC ISO 8601 performed_at and numeric elapsed runtime. {single-polarity: positive} fits an optional MAY permission.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc8522_handler_test.go#L411) | unit/verify | revert, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude (spec-rfc-profile-declared-membership phase 1) |
| Signed off | 2026-10-26 |
| Register | prose |
| Source | standards/rfc/full/rfc8522.txt |
| Source fingerprint | 4dc3cf63cfe82351 |
| Record | standards/rfc/extraction/rfc8522.json |
| Mapped sentences | 17 |
| Declined as scope | 5 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | Title page, abstract, status, copyright and contents | 0 | skipped (front-matter) | Title page, abstract, status, copyright and contents |
| `1` | not stated | 0 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `1.2` | not stated | 0 | reviewed | not stated |
| `1.3` | not stated | 1 | reviewed | not stated |
| `2` | not stated | 4 | reviewed | not stated |
| `2.1` | not stated | 0 | reviewed | not stated |
| `2.2` | not stated | 1 | reviewed | not stated |
| `2.3` | not stated | 2 | reviewed | not stated |
| `2.3.1` | not stated | 5 | reviewed | not stated |
| `2.3.2` | not stated | 1 | reviewed | not stated |
| `2.3.3` | not stated | 2 | reviewed | not stated |
| `3` | not stated | 0 | reviewed | not stated |
| `3.1` | not stated | 0 | reviewed | not stated |
| `3.1.1` | not stated | 0 | reviewed | not stated |
| `3.1.2` | not stated | 0 | reviewed | not stated |
| `3.2` | not stated | 0 | reviewed | not stated |
| `3.2.1` | not stated | 0 | reviewed | not stated |
| `3.2.2` | not stated | 0 | reviewed | not stated |
| `3.2.3` | not stated | 0 | reviewed | not stated |
| `3.2.4` | not stated | 0 | reviewed | not stated |
| `3.3` | not stated | 1 | reviewed | not stated |
| `3.3.1` | not stated | 0 | reviewed | not stated |
| `3.3.2` | not stated | 1 | reviewed | not stated |
| `3.3.3` | not stated | 0 | reviewed | not stated |
| `3.4` | not stated | 0 | reviewed | not stated |
| `4` | not stated | 0 | reviewed | not stated |
| `5` | Well-Known URI registration | 0 | skipped (iana) | Well-Known URI registration |
| `5.1` | Well-Known URI registration | 0 | skipped (iana) | Well-Known URI registration |
| `6` | not stated | 1 | reviewed | not stated |
| `6.1` | not stated | 0 | reviewed | not stated |
| `6.2` | not stated | 0 | reviewed | not stated |
| `6.3` | not stated | 0 | reviewed | not stated |
| `7` | References | 0 | skipped (references) | References |
| `7.1` | Normative references | 0 | skipped (references) | Normative references |
| `7.2` | Informative references | 0 | skipped (references) | Informative references |
| `A` | not stated | 3 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `1.3:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Descriptive: says the examples in the document omit some required parameters; it states nothing an implementation does | The examples skip some required parameters for reasons of simplicity. |
| `2:1` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the looking-glass API client, the HTTP caller that sends the request ('The client must present all necessary parameters'). Ze is the server; the client is outside Ze, and Ze holds no looking-glass API client code | The client must present all necessary parameters for the server to execute the command on the selected router. |
| `A:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Restates the status-key obligation of Section 2.3 for JSend in general; the 'should contain' part is advisory and keyed to the status value, which Sections 2.3.1 to 2.3.3 state per status | A basic JSend-compliant response must contain a "status" key and should contain "data", "message", and "code" keys dependent on the status value. |
| `A:2` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Descriptive: introduces Table 1; 'required' names a column of the table | The following table lists the required and optional keys. |
| `A:3` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Table 1 of JSend keys; its Required column restates the per-status obligations of Sections 2.3.1, 2.3.2 and 2.3.3, which are mapped there | +---------+-----------------+---------------+ \| Type \| Required keys \| Optional keys \| +---------+-----------------+---------------+ \| success \| status, data \| \| \| fail \| status, data \| \| \| error \| status, message \| code, data \| +---------+-----------------+---------------+ |

## Superseded

No document obsoletes RFC 8522, so its obligations are stated where they were written.
