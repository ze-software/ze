# RFC 8522 - Looking Glass Command Set

Looking Glass command set API. Every requirement listed for RFC 8522, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 11 | of 18 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 7 | of 18 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 18 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 18 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 0 | of 18 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Tests shown to detect a fault | 38 | 38 of 38 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test, its stated claim, and the relevant code are checked against the saved record for changes; the deliberate fault is not run again. Having both positive and negative tests verifies a requirement only after both tests have been shown to detect a fault |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Audit verdicts | 23 | of 18 mandatory requirements reviewed | 5 weak, wrong or unimplemented, 0 no longer current. Each is named below under its own requirement id |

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
| Audit verdicts | bad | RED on the first weak, wrong or unimplemented verdict, amber while a verdict is no longer current or a mandatory requirement is unreviewed, green when every one is judged sound and current |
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
| Test tags | 38 |
| Tests linked to requirements | 38 |
| Recorded audit verdicts | 23 |
| Fault test records | 38 |
| Summary | `standards/rfc/short/rfc8522.md` |
| Requirement table | `standards/rfc/requirements/rfc8522.md` |
| RFC text | `standards/rfc/full/rfc8522.txt` |

## Automatic checks

Included in automatic checks: The document cites neither RFC 2119 nor BCP 14 and uses no capitalised keyword, but it specifies an HTTP API with obligations in lower-case "must" and "mandatory" sentences, so it is walked at register prose and its server obligations are gated at MUST level. 18 gated rows: 16 sourced from a "must" site and two unsourced ("Implementation of the ping command is mandatory." in Section 3.1.1 and the same for "show route" in Section 3.2.1, which the modal inventory cannot see). All 18 gated rows and 5 advisory rows are implemented in Ze's looking glass HTTP server under /.well-known/looking-glass/v1/ (internal/component/lg/handler_rfc8522.go, server.go, auth.go) with strict JSend envelopes, HTTPS enforcement, per-IP rate limiting, mandatory ping/show-route/organizational commands, and optional traceroute/BGP commands. Site 2:1 binds the API client and is excluded as binds-another-role. The walk is recorded in standards/rfc/extraction/rfc8522.json at register prose. Enrolled 2026-10-26.

## Published support status

**Area:** Looking Glass command set API

**Test verification:** 18 of 18 MUST proven

**Evidence:** unit 18

**Unmet:** RFC8522-2.3.3-3


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 11 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 7 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **18** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (11):** [`RFC8522-2-1`](#rfc8522-2-1), [`RFC8522-2-2`](#rfc8522-2-2), [`RFC8522-2-3`](#rfc8522-2-3), [`RFC8522-2.3.1-1`](#rfc8522-2.3.1-1), [`RFC8522-2.3.2-1`](#rfc8522-2.3.2-1), [`RFC8522-2.3.3-1`](#rfc8522-2.3.3-1), [`RFC8522-3.1.1-1`](#rfc8522-3.1.1-1), [`RFC8522-3.2.1-1`](#rfc8522-3.2.1-1), [`RFC8522-3.3-1`](#rfc8522-3.3-1), [`RFC8522-3.3.2-1`](#rfc8522-3.3.2-1), [`RFC8522-6-1`](#rfc8522-6-1)

**Annotated (including scoped evidence) (7):** [`RFC8522-2.2-1`](#rfc8522-2.2-1), [`RFC8522-2.3-1`](#rfc8522-2.3-1), [`RFC8522-2.3-2`](#rfc8522-2.3-2), [`RFC8522-2.3.1-2`](#rfc8522-2.3.1-2), [`RFC8522-2.3.1-3`](#rfc8522-2.3.1-3), [`RFC8522-2.3.1-4`](#rfc8522-2.3.1-4), [`RFC8522-2.3.1-5`](#rfc8522-2.3.1-5)

## Figures

- **MUST bar**: Ze verified 18
- **Overview bar**: Ze MUST verified 18, SHOULD verified 4, Not built 1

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
| SHOULD verified | 4 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 0 |
| SHOULD not built | 1 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. Behavior provided by the operating system or a library is OS verified when a test checks it using the settings Ze installs and has also been shown to detect a deliberate fault; until then, it is an OS testing gap. Tests awaiting verification counts requirements a tagged test covers that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc8522.json](../../../data/rfc/rfc8522.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC8522-2-1` | The path component of the resource URI must use the prefix of ".well- known/looking-glass" (see Section 5.1) to stay namespace neutral. (§2) | MUST | 2 | **positive:** `unit/verify` [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L232). **negative:** `unit/verify` [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L233) |
| `RFC8522-2-2` | The client must not be able to execute random commands on the targeting router. (§2) | MUST NOT | 2 | **positive:** `unit/verify` [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L234). **negative:** `unit/verify` [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L235) |
| `RFC8522-2-3` | There must not be any direct communication between the client and the router. (§2) | MUST NOT | 2 | **positive:** `unit/verify` [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L236). **negative:** `unit/verify` [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L237) |
| `RFC8522-2.2-1` | The server must ignore its value. (§2.2) | MUST | 2.2 | **positive:** `unit/verify` [`TestRFC8522RandomParameterIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L342). **negative:** no negative test. **{single-polarity}:** the server unconditionally ignores the cache-buster random query parameter in parseRFC8522Query (internal/component/lg/handler_rfc8522.go) so no value of random is invalid or rejected; positive verifies empty, alphanumeric, and special-character values dispatch the identical command and return identical data to a baseline request without random |
| `RFC8522-2.3-1` | The response text must comply with the JSON syntax specification JSend, which is briefly explained in Appendix A. (§2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L393). **negative:** no negative test. **{single-polarity}:** this is a server output-format invariant whose only emitters (writeRFC8522Success, writeRFC8522Fail, writeRFC8522Error in internal/component/lg/handler_rfc8522.go and the 401 branch in auth.go) always write JSend JSON with Content-Type application/json; there is no non-JSend branch to trigger negatively |
| `RFC8522-2.3-2` | Consequently, every response must contain a "status" field of either "success", "fail", or "error" as explained in the following sections. (§2.3) | MUST | 2.3 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L394). **negative:** no negative test. **{single-polarity}:** all RFC 8522 emitters set status from the closed three-value set ("success", "fail", "error") with no code path that omits or alters status |
| `RFC8522-2.3.1-1` | A successful response must set the "status" field to "success". (§2.3.1) | MUST | 2.3.1 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L395). **negative:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L396) |
| `RFC8522-2.3.1-2` | It must also contain a "data" object including the following information: (§2.3.1) | MUST | 2.3.1 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L397). **negative:** no negative test. **{single-polarity}:** writeRFC8522Success and rfc8522BaseData (internal/component/lg/handler_rfc8522.go) unconditionally emit a non-null data object on every successful response, leaving no non-conformant input path to reject |
| `RFC8522-2.3.1-3` | Combined date and time in UTC ISO 8601 [iso8601] indicating when the operation finished. This information must be present. (§2.3.1) | MUST | 2.3.1 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L398). **negative:** no negative test. **{single-polarity}:** rfc8522BaseData (internal/component/lg/handler_rfc8522.go) always stamps performed_at with time.Now().UTC().Format(time.RFC3339) at command completion, with no input that can omit or non-UTC-format it |
| `RFC8522-2.3.1-4` | Amount of seconds (wallclock) used to run the command. This information must be present. (§2.3.1) | MUST | 2.3.1 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L399). **negative:** no negative test. **{single-polarity}:** rfc8522BaseData (internal/component/lg/handler_rfc8522.go) always computes runtime from time.Since(start).Seconds() with no input that omits it; positive verifies real elapsed wallclock duration on a 15ms delayed command |
| `RFC8522-2.3.1-5` | Adding more information to the response is permitted and must be placed inside the "data" object. (§2.3.1) | MUST | 2.3.1 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L400). **negative:** no negative test. **{single-polarity}:** writeRFC8522Success and writeRFC8522Fail accept only a data map and emit a fixed two-key top-level object with "status" and "data", so no code path emits extra top-level keys |
| `RFC8522-2.3.2-1` | The response message must set the "status" field to "fail" and must contain the "data" object with command-specific content listed in Section 2.3.1. (§2.3.2) | MUST | 2.3.2 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L403). **negative:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L404) |
| `RFC8522-2.3.3-1` | The response message must set the "status" field to "error" and must contain the "message" key, which keeps a meaningful message, explaining what went wrong. (§2.3.3) | MUST | 2.3.3 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L405). **negative:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L406) |
| `RFC8522-3.1.1-1` | Implementation of the ping command is mandatory. (§3.1.1) | REQUIRED | 3.1.1 | **positive:** `unit/verify` [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L628). **negative:** `unit/verify` [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L629) |
| `RFC8522-3.2.1-1` | Implementation of the "show route" command is mandatory. (§3.2.1) | REQUIRED | 3.2.1 | **positive:** `unit/verify` [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L630). **negative:** `unit/verify` [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L631) |
| `RFC8522-3.3-1` | The following organizational commands must be included in the implementation. (§3.3) | MUST | 3.3 | **positive:** `unit/verify` [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L632). **negative:** `unit/verify` [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L633) |
| `RFC8522-3.3.2-1` | The response must contain the router's hostname and router index. (§3.3.2) | MUST | 3.3.2 | **positive:** `unit/verify` [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L634). **negative:** `unit/verify` [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L635) |
| `RFC8522-6-1` | The use of HTTPS is required to ensure a high level of security, privacy, and confidentiality during transit. (§6) | REQUIRED | 6 | **positive:** `unit/verify` [`TestRFC8522RequiresHTTPS`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L868). **negative:** `unit/verify` [`TestRFC8522RequiresHTTPS`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L869) |
| `RFC8522-2.3.1-6` | The HTTP status code should be 200. (§2.3.1) | SHOULD | 2.3.1 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L401). **negative:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L402) |
| `RFC8522-2.3.3-3` | The HTTP status code should be 400 in case of a client-side error, 500 in case of a server-side error, or 502 for errors occurring on the target router. (§2.3.3) | SHOULD | 2.3.3 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L408). **negative:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L409). **{partial}:** tested "500 in case of a server-side error, or 502 for errors occurring on the target router"; gap "400 in case of a client-side error"; on the assessed default path, with no looking-glass token configured, internal/component/lg/handler_rfc8522.go::LGServer.handleRFC8522 answers a client over the per-IP request rate (rfc8522RateLimiter.allow) with HTTP 429 in the JSend error envelope and sets no Retry-After header, where this clause would have 400. The limiter runs in every mode and is the abuse mitigation of RFC8522-6.1-1, answered with 429 Too Many Requests, as docs/guide/looking-glass.md documents and TestRFC8522RateLimiting asserts, rather than the 400 this clause names; every other client-side error the handler refuses (no TLS, an Upgrade header, a method other than GET, a bad query, an unknown path or command) answers 400. The 429 on the default path is a gap plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md owns: this spec changes it to 400. Today a configured token, which an operator selects, makes internal/component/lg/auth.go bearerAuth answer a missing or refused credential with 401 in the JSend envelope and a Bearer challenge. plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md (Data Flow, RFC 8522 status codes) proposes, as its open choice C-3, the operator-selected departure: in auth-mode token and user the API under /.well-known/looking-glass/v1/ answers 401 with its challenge, 403 for an RBAC denial and 429 with Retry-After for the refused-login limit, all in the JSend envelope, because rfc/short/rfc7235.md RFC7235-2.1-2 (a SHOULD that RFC 9110 Section 11.4 keeps word for word) asks that a request for a protected resource that omits credentials or carries refused ones be answered 401 with a challenge, and a client must tell the three causes apart. In those modes two SHOULDs therefore pull against each other: this clause names 400 for a client-side error, RFC7235-2.1-2 names 401 for a missing or refused credential, and C-3 decides which of the two gives way; auth-mode open adds none of them. Those modes are explicitly selected extensions outside the assessed default. **Partial test coverage:** Tests and fault test records cover only the part marked Tested; they do not verify the whole requirement. partial (the tests enforce only the declared tested scope; the whole requirement remains unmet), fresh. Re-judged against the rewritten requirement Reason, which now cites rfc/short/rfc7235.md RFC7235-2.1-2 and C-3; the unit change (only the ListenAddrs literal type of authSrv) moves no assertion. Tested "500 in case of a server-side error, or 502 for errors occurring on the target router": TestRFC8522JSendEnvelopeAndTiming asserts exactly 500 from writeRFC8522JSON's marshal-failure fallback (called directly; it is the only 500 in handler_rfc8522.go and no request reaches a marshal failure) and exactly 502 from a non-context dispatch error through handleRFC8522 and writeRFC8522EngineFailure, kept apart from the 504 timeout branch; the negative asserts 200 on success. Gap "400 in case of a client-side error": Producer internal/component/lg/handler_rfc8522.go::LGServer.handleRFC8522 answers a client over the per-IP rate (rfc8522RateLimiter.allow, built in every mode by NewLGServer, default 60 per minute) with writeRFC8522Error(StatusTooManyRequests), 429 in the JSend envelope with no Retry-After, on the default no-token path; every other client error the handler and its sub-handlers refuse answers 400. A configured token adds 401 with a Bearer challenge from auth.go bearerAuth. Re-read at source, the Reason holds: RFC7235-2.1-2 is a SHOULD naming 401 for omitted or refused credentials; plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md owns the default-path 429 (AC-25 makes it 400, spec status design) and C-3 covers only the token and user mode statuses. The positive tag's claim 'client errors return HTTP 400' is wider than its body, which asserts 400 for one invalid ping host, and false for the rate-limit refusal; the claim sits outside the Tested scope and the spec plans its correction (TestRFC8522JSendEnvelopeAndTiming, claim corrected, under AC-25). Verdict stays partial. |
| `RFC8522-2.3.3-4` | Code 504 should be used when a command timed out. (§2.3.3) | SHOULD | 2.3.3 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L410). **negative:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L411) |
| `RFC8522-6.1-1` | It is recommended that implementers of the Looking Glass API take steps to mitigate the above described abuse. (§6.1) | RECOMMENDED | 6.1 | **positive:** `unit/verify` [`TestRFC8522RateLimiting`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L921). **negative:** `unit/verify` [`TestRFC8522RateLimiting`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L922) |
| `RFC8522-2.3.3-2` | The response may contain the "data" key with required values listed in Section 2.3.1. (§2.3.3) | MAY | 2.3.3 | **positive:** `unit/verify` [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L407). **negative:** no negative test. **{single-polarity}:** optional permission to include data with performed_at and runtime on error responses; positive verifies router-failure and timeout error responses include valid performed_at and elapsed runtime |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC8522-2.3.3-3`](#rfc8522-2.3.3-3) The HTTP status code should be 400 in case of a client-side error, 500 in case of a server-side error, or 502 for errors occurring on the target router. (§2.3.3) | {partial}, Partial test coverage | tested "500 in case of a server-side error, or 502 for errors occurring on the target router"; gap "400 in case of a client-side error"; on the assessed default path, with no looking-glass token configured, internal/component/lg/handler_rfc8522.go::LGServer.handleRFC8522 answers a client over the per-IP request rate (rfc8522RateLimiter.allow) with HTTP 429 in the JSend error envelope and sets no Retry-After header, where this clause would have 400. The limiter runs in every mode and is the abuse mitigation of RFC8522-6.1-1, answered with 429 Too Many Requests, as docs/guide/looking-glass.md documents and TestRFC8522RateLimiting asserts, rather than the 400 this clause names; every other client-side error the handler refuses (no TLS, an Upgrade header, a method other than GET, a bad query, an unknown path or command) answers 400. The 429 on the default path is a gap plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md owns: this spec changes it to 400. Today a configured token, which an operator selects, makes internal/component/lg/auth.go bearerAuth answer a missing or refused credential with 401 in the JSend envelope and a Bearer challenge. plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md (Data Flow, RFC 8522 status codes) proposes, as its open choice C-3, the operator-selected departure: in auth-mode token and user the API under /.well-known/looking-glass/v1/ answers 401 with its challenge, 403 for an RBAC denial and 429 with Retry-After for the refused-login limit, all in the JSend envelope, because rfc/short/rfc7235.md RFC7235-2.1-2 (a SHOULD that RFC 9110 Section 11.4 keeps word for word) asks that a request for a protected resource that omits credentials or carries refused ones be answered 401 with a challenge, and a client must tell the three causes apart. In those modes two SHOULDs therefore pull against each other: this clause names 400 for a client-side error, RFC7235-2.1-2 names 401 for a missing or refused credential, and C-3 decides which of the two gives way; auth-mode open adds none of them. Those modes are explicitly selected extensions outside the assessed default |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior.

### [`RFC8522-2-1`](#rfc8522-2-1)

The path component of the resource URI must use the prefix of ".well- known/looking-glass" (see Section 5.1) to stay namespace neutral. (§2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC8522WellKnownPrefixAndRejections isolates the well-known prefix in both polarities: positive GET /.well-known/looking-glass/v1/routers over TLS asserts StatusOK and jsendSuccess, and negative GET /looking-glass/v1/routers (recOutside) asserts StatusNotFound.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L233) | unit/verify | revert, verified |
| positive | [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L232) | unit/verify | revert, verified |

### [`RFC8522-2-2`](#rfc8522-2-2)

The client must not be able to execute random commands on the targeting router. (§2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC8522WellKnownPrefixAndRejections proves both polarities: positive recPing verifies allowlisted GET /.well-known/looking-glass/v1/ping/192.0.2.1 returns StatusOK and dispatches exact router command "show ping 192.0.2.1", while negative rejected cases (unknown commands, POST, shell/pipe/space injection) return StatusBadRequest with jsendError and len(calls) == 0.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L235) | unit/verify | revert, verified |
| positive | [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L234) | unit/verify | revert, verified |

### [`RFC8522-2-3`](#rfc8522-2-3)

There must not be any direct communication between the client and the router. (§2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC8522WellKnownPrefixAndRejections proves both polarities: positive recPing dispatches exclusively through CommandDispatcher with no Location redirect and recErr verifies backend errors return StatusBadGateway without leaking errRFC8522TestEngineFailed; negative upRec rejects Upgrade: websocket with StatusBadRequest, jsendError, and len(calls) == 0.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L237) | unit/verify | revert, verified |
| positive | [`TestRFC8522WellKnownPrefixAndRejections`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L236) | unit/verify | revert, verified |

### [`RFC8522-2.2-1`](#rfc8522-2.2-1)

The server must ignore its value. (§2.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC8522RandomParameterIgnored verifies empty, alphanumeric, and special-character random/RANDOM values return StatusOK, jsendSuccess, identical payload fields via reflect.DeepEqual against baseData, and exact "show ping 192.0.2.1" dispatch; {single-polarity: positive} is justified because parseRFC8522Query ignores all values of random unconditionally.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8522RandomParameterIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L342) | unit/verify | revert, verified |

### [`RFC8522-2.3-1`](#rfc8522-2.3-1)

The response text must comply with the JSON syntax specification JSend, which is briefly explained in Appendix A. (§2.3)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), fresh. Re-read after the unit change (b243c9221b changed only the ListenAddrs literal type of the authSrv LGConfig; every request and assertion is unchanged). For every branch it drives the positive holds: decodeJSend pins Content-Type application/json and a JSON body, and assertJSendKeys the strict JSend key set, on ping and show route success, routers, routers/0, ping and route fail, the 400 bad ping host, the auth.go 401, the writeRFC8522JSON marshal-failure 500, the 502 and the 504, all through srv.server.Handler (securityHeaders, errorfragment.Middleware, which rewrites only text/plain 4xx and 5xx, bearerAuth, mux). The {single-polarity} argument that no non-JSend branch exists is false, and the requirement binds every response: net/http ServeMux.findHandler (Go 1.27.4 src/net/http/server.go) cleans the escaped path of every non-CONNECT request and, when the cleaned path differs (a repeated slash or a . or .. segment, e.g. GET /.well-known/looking-glass//v1/routers), answers through RedirectHandler with HTTP 307, Content-Type text/html and an HTML body before handleRFC8522 runs; with no token bearerAuth passes it through. No tagged test sends such a path, so the test cannot fail on this reachable non-compliance on the default path. Owed: route a path under the well-known prefix to handleRFC8522 before mux canonicalization so it answers in JSend, a negative case for a non-canonical path, and a corrected annotation.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L393) | unit/verify | revert, verified |

### [`RFC8522-2.3-2`](#rfc8522-2.3-2)

Consequently, every response must contain a "status" field of either "success", "fail", or "error" as explained in the following sections. (§2.3)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), fresh. Re-read after the unit change (only the ListenAddrs literal type changed). assertJSendKeys pins the exact status string (success, fail or error) on every response the test drives, so a writer that dropped or misspelled status goes red. The {single-polarity} argument that no code path omits status is false for the same reachable branch as RFC8522-2.3-1: net/http ServeMux.findHandler answers a non-canonical path under /.well-known/looking-glass/ (repeated slash, . or .. segment) with RedirectHandler's HTTP 307 text/html body, which carries no status field, before handleRFC8522 runs. No tagged test sends such a path, so the test cannot fail on this non-compliance. Owed: the same handler fix and negative case as RFC8522-2.3-1.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L394) | unit/verify | revert, verified |

### [`RFC8522-2.3.1-1`](#rfc8522-2.3.1-1)

A successful response must set the "status" field to "success". (§2.3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-read after the unit change (b243c9221b changed only the ListenAddrs literal type; requests and assertions unchanged). Positive: recOK (ping 192.0.2.1, 5/5 replies) and recRouteOK (show route found) assert HTTP 200 and the exact status success through assertJSendKeys, so a misspelled or missing success status goes red. Negative, the case just outside the clause: recFail (0 of 5 replies) and recMiss (route absent) are commands that ran and did not succeed and must not claim success; they assert the exact status fail, so a handler that reports every executed command as success goes red. The error cases assert status error. Isolated: each request passes TLS, no Upgrade, the 60 per minute default limiter, GET and query parsing before reaching the handler under test.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L396) | unit/verify | revert, verified |
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L395) | unit/verify | revert, verified |

### [`RFC8522-2.3.1-2`](#rfc8522-2.3.1-2)

It must also contain a "data" object including the following information: (§2.3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-read after the unit change (only the ListenAddrs literal type changed). assertJSendKeys requires data to be a JSON object on recOK, recRouteOK, recRouters and recDetails, so a nil map (data null) or a dropped data key goes red; recOK also asserts performed_at, runtime, router, format and a non-empty output line array inside data. {single-polarity} holds at source: every writeRFC8522Success caller in handler_rfc8522.go passes a map built by rfc8522BaseData, so no input reaches a success without a data object.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L397) | unit/verify | revert, verified |

### [`RFC8522-2.3.1-3`](#rfc8522-2.3.1-3)

Combined date and time in UTC ISO 8601 [iso8601] indicating when the operation finished. This information must be present. (§2.3.1)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), fresh. Re-read after the unit change (only the ListenAddrs literal type changed). assertRequiredDataFields proves performed_at is present, ends in Z, parses as RFC 3339 and lies in [start truncated to the second, end plus 1 s] on recOK, recSlow, recFail, recMiss, recRouter and recTimeout, so a dropped field, another layout or a constant timestamp goes red. The clause also says the time indicates when the operation finished, and the test cannot tell finish from start: every command lasts milliseconds and the field has one-second precision, so rfc8522BaseData stamping performed_at from start while computing runtime from now passes every assertion, and would be up to 30 s wrong on a long traceroute. The UTC clause is discriminated only on a host whose local zone is not UTC: with time.Local UTC, dropping .UTC() still prints Z. Owed to raise it: a dispatch that returns after a second boundary has passed, asserting performed_at is not before that second, and a pinned non-UTC time.Local for the zone. The tag's claim (UTC ISO 8601 within the execution window) states no more than the body checks.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L398) | unit/verify | revert, verified |

### [`RFC8522-2.3.1-4`](#rfc8522-2.3.1-4)

Amount of seconds (wallclock) used to run the command. This information must be present. (§2.3.1)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), fresh. Re-read after the unit change (only the ListenAddrs literal type changed). The body asserts runtime is a number, >= 0 everywhere, >= 0.01 on recSlow (15 ms dispatch) and >= 0.015 on recTimeout (runtime=0.02 query); these are lower bounds only. An implementation that echoes the requested runtime limit (the query default 30, or 0.02 on the timeout case), reports milliseconds instead of seconds (15 for 15 ms), or writes any constant >= 0.015 passes every assertion, so the test cannot fail on a runtime that is not the wallclock seconds the command used. The tag's claim 'data.runtime measures actual wallclock seconds used to execute the command' and the annotation's 'positive verifies real elapsed wallclock duration' are wider than the body. Owed to raise it: an upper bound, runtime <= the measured request duration plus the 1 ms rounding, on recSlow and recTimeout; the claim change then needs ze-test-judge and ./le rfc record.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L399) | unit/verify | revert, verified |

### [`RFC8522-2.3.1-5`](#rfc8522-2.3.1-5)

Adding more information to the response is permitted and must be placed inside the "data" object. (§2.3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-read after the unit change (only the ListenAddrs literal type changed). recOK asserts min, avg, max and rate inside data and absent from the top level, recRouters asserts data.routers, recDetails data.id and data.name, and assertJSendKeys fails any success or fail body whose top level holds more than status and data, so an extra field written beside data goes red. {single-polarity} holds at source: writeRFC8522Success and writeRFC8522Fail build a fixed two-key top-level map from a data map.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L400) | unit/verify | revert, verified |

### [`RFC8522-2.3.2-1`](#rfc8522-2.3.2-1)

The response message must set the "status" field to "fail" and must contain the "data" object with command-specific content listed in Section 2.3.1. (§2.3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-read after the unit change (only the ListenAddrs literal type changed). Positive: recFail (ping run, 0 of 5 replies) and recMiss (show route run, no route) assert HTTP 200, the exact status fail, a data object with in-window performed_at and runtime, format text/plain and a non-empty output, and assertJSendKeys refuses any other top-level key; the router field the section lists is a may. Negative: recOK and recRouteOK, commands that succeeded, assert status success, so a handler that reports every executed command as fail goes red, and the engine-failure cases (command not executed) assert error rather than fail.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L404) | unit/verify | revert, verified |
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L403) | unit/verify | revert, verified |

### [`RFC8522-2.3.3-1`](#rfc8522-2.3.3-1)

The response message must set the "status" field to "error" and must contain the "message" key, which keeps a meaningful message, explaining what went wrong. (§2.3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-read after the unit change (only the ListenAddrs literal type changed). Positive: recClient (message names host), recAuth (unauthorized), recRouter (engine error, raw backend error redacted), recTimeout (timed out) and the writeRFC8522JSON 500 assert the exact status error and, through assertJSendKeys, a non-empty string message with no top-level key outside status, message, code and data; the cause-specific substrings make a constant or empty message go red. Negative: success and fail responses assert status success or fail, never error. The claim's 'client errors' is one sampled bad ping host, and the claim holds for the other client refusals (all go through writeRFC8522Error, the 429 included), so it is not false for this row.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L406) | unit/verify | revert, verified |
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L405) | unit/verify | revert, verified |

### [`RFC8522-3.1.1-1`](#rfc8522-3.1.1-1)

Implementation of the ping command is mandatory. (§3.1.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC8522MandatoryCommands proves both polarities: positive pingCases executes IPv4, IPv6 (protocol=2,1), and DNS hostname (example.com) asserting StatusOK, jsendSuccess, exact min/avg/max, rate 100, and non-empty rfc8522OutputText; negative badPing rejects protocol mismatch and invalid host with StatusBadRequest and jsendError.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L629) | unit/verify | revert, verified |
| positive | [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L628) | unit/verify | revert, verified |

### [`RFC8522-3.2.1-1`](#rfc8522-3.2.1-1)

Implementation of the "show route" command is mandatory. (§3.2.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC8522MandatoryCommands proves both polarities: positive recRoute4, recRoute6, and recLookup assert StatusOK, jsendSuccess, and route prefix/gateway in rfc8522OutputText, while recMissing and recLookupMissing return jsendFail; negative badRoute rejects malformed address and protocol mismatch with StatusBadRequest and jsendError.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L631) | unit/verify | revert, verified |
| positive | [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L630) | unit/verify | revert, verified |

### [`RFC8522-3.3-1`](#rfc8522-3.3-1)

The following organizational commands must be included in the implementation. (§3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC8522MandatoryCommands proves both polarities: positive recRouters, recDetails (routers/0), and recCmd (asserting command, href, description, arguments on every cmdList entry plus ping and show route) return StatusOK and jsendSuccess; negative badRouter rejects /v1/routers/1, /v1/routers/abc, /v1/routers/0/extra, and /v1/cmd/extra with StatusBadRequest and jsendError.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L633) | unit/verify | revert, verified |
| positive | [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L632) | unit/verify | revert, verified |

### [`RFC8522-3.3.2-1`](#rfc8522-3.3.2-1)

The response must contain the router's hostname and router index. (§3.3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC8522MandatoryCommands proves both polarities: positive recDetails (GET /v1/routers/0) asserts StatusOK, jsendSuccess, detailsData["name"] == testRFC8522Hostname, and detailsData["id"] == 0; negative badRouter rejects /v1/routers/1, /v1/routers/abc, and /v1/routers/0/extra with StatusBadRequest and jsendError.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L635) | unit/verify | revert, verified |
| positive | [`TestRFC8522MandatoryCommands`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L634) | unit/verify | revert, verified |

### [`RFC8522-6-1`](#rfc8522-6-1)

The use of HTTPS is required to ensure a high level of security, privacy, and confidentiality during transit. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC8522RequiresHTTPS exercises real TCP listeners in both polarities on the identical path /.well-known/looking-glass/v1/routers: positive startTLSTestServer over HTTPS asserts StatusOK and jsendSuccess; negative startTestServer over plaintext HTTP asserts StatusBadRequest, jsendError, and an error message naming HTTPS.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522RequiresHTTPS`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L869) | unit/verify | revert, verified |
| positive | [`TestRFC8522RequiresHTTPS`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L868) | unit/verify | revert, verified |

### [`RFC8522-2.3.1-6`](#rfc8522-2.3.1-6)

The HTTP status code should be 200. (§2.3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-read after the unit change (only the ListenAddrs literal type changed). Positive: recOK, recRouteOK, recSlow, recFail and recMiss assert exactly HTTP 200, so a success writer using another 2xx goes red. Negative: recClient (400), recRouter (502) and recTimeout (504) assert their exact non-200 code, so an implementation answering 200 to everything goes red.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L402) | unit/verify | revert, verified |
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L401) | unit/verify | revert, verified |

### [`RFC8522-2.3.3-3`](#rfc8522-2.3.3-3)

The HTTP status code should be 400 in case of a client-side error, 500 in case of a server-side error, or 502 for errors occurring on the target router. (§2.3.3)

Records cover only part of this requirement: tested "500 in case of a server-side error, or 502 for errors occurring on the target router"; gap "400 in case of a client-side error"; on the assessed default path, with no looking-glass token configured, internal/component/lg/handler_rfc8522.go::LGServer.handleRFC8522 answers a client over the per-IP request rate (rfc8522RateLimiter.allow) with HTTP 429 in the JSend error envelope and sets no Retry-After header, where this clause would have 400. The limiter runs in every mode and is the abuse mitigation of RFC8522-6.1-1, answered with 429 Too Many Requests, as docs/guide/looking-glass.md documents and TestRFC8522RateLimiting asserts, rather than the 400 this clause names; every other client-side error the handler refuses (no TLS, an Upgrade header, a method other than GET, a bad query, an unknown path or command) answers 400. The 429 on the default path is a gap plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md owns: this spec changes it to 400. Today a configured token, which an operator selects, makes internal/component/lg/auth.go bearerAuth answer a missing or refused credential with 401 in the JSend envelope and a Bearer challenge. plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md (Data Flow, RFC 8522 status codes) proposes, as its open choice C-3, the operator-selected departure: in auth-mode token and user the API under /.well-known/looking-glass/v1/ answers 401 with its challenge, 403 for an RBAC denial and 429 with Retry-After for the refused-login limit, all in the JSend envelope, because rfc/short/rfc7235.md RFC7235-2.1-2 (a SHOULD that RFC 9110 Section 11.4 keeps word for word) asks that a request for a protected resource that omits credentials or carries refused ones be answered 401 with a challenge, and a client must tell the three causes apart. In those modes two SHOULDs therefore pull against each other: this clause names 400 for a client-side error, RFC7235-2.1-2 names 401 for a missing or refused credential, and C-3 decides which of the two gives way; auth-mode open adds none of them. Those modes are explicitly selected extensions outside the assessed default; they do not verify the whole requirement.

Audit verdict: partial (the tests enforce only the declared tested scope; the whole requirement remains unmet), fresh. Re-judged against the rewritten requirement Reason, which now cites rfc/short/rfc7235.md RFC7235-2.1-2 and C-3; the unit change (only the ListenAddrs literal type of authSrv) moves no assertion. Tested "500 in case of a server-side error, or 502 for errors occurring on the target router": TestRFC8522JSendEnvelopeAndTiming asserts exactly 500 from writeRFC8522JSON's marshal-failure fallback (called directly; it is the only 500 in handler_rfc8522.go and no request reaches a marshal failure) and exactly 502 from a non-context dispatch error through handleRFC8522 and writeRFC8522EngineFailure, kept apart from the 504 timeout branch; the negative asserts 200 on success. Gap "400 in case of a client-side error": Producer internal/component/lg/handler_rfc8522.go::LGServer.handleRFC8522 answers a client over the per-IP rate (rfc8522RateLimiter.allow, built in every mode by NewLGServer, default 60 per minute) with writeRFC8522Error(StatusTooManyRequests), 429 in the JSend envelope with no Retry-After, on the default no-token path; every other client error the handler and its sub-handlers refuse answers 400. A configured token adds 401 with a Bearer challenge from auth.go bearerAuth. Re-read at source, the Reason holds: RFC7235-2.1-2 is a SHOULD naming 401 for omitted or refused credentials; plan/release/fixes/spec-login-identity-for-looking-glass-and-gnmi.md owns the default-path 429 (AC-25 makes it 400, spec status design) and C-3 covers only the token and user mode statuses. The positive tag's claim 'client errors return HTTP 400' is wider than its body, which asserts 400 for one invalid ping host, and false for the rate-limit refusal; the claim sits outside the Tested scope and the spec plans its correction (TestRFC8522JSendEnvelopeAndTiming, claim corrected, under AC-25). Verdict stays partial.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L409) | unit/verify | revert, verified |
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L408) | unit/verify | revert, verified |

### [`RFC8522-2.3.3-4`](#rfc8522-2.3.3-4)

Code 504 should be used when a command timed out. (§2.3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-read after the unit change (only the ListenAddrs literal type changed). Positive: recTimeout (dispatch blocks until the runtime=0.02 deadline) asserts exactly HTTP 504, status error and a message naming timed out. Negative, the case just outside the clause: recRouter, a router failure that is not a timeout, asserts exactly 502, so an implementation that answers 504 to every engine failure, or ignores the timed-out flag, goes red.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L411) | unit/verify | revert, verified |
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L410) | unit/verify | revert, verified |

### [`RFC8522-6.1-1`](#rfc8522-6.1-1)

It is recommended that implementers of the Looking Glass API take steps to mitigate the above described abuse. (§6.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC8522RateLimiting proves both polarities and per-client-IP isolation: positive rfc8522RequestFrom confirms requests within the per-IP limit and from a distinct client IP (recOther) return StatusOK and jsendSuccess; negative rec3 confirms the 3rd request from the throttled IP returns StatusTooManyRequests (429) with jsendError.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8522RateLimiting`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L922) | unit/verify | revert, verified |
| positive | [`TestRFC8522RateLimiting`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L921) | unit/verify | revert, verified |

### [`RFC8522-2.3.3-2`](#rfc8522-2.3.3-2)

The response may contain the "data" key with required values listed in Section 2.3.1. (§2.3.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-read after the unit change (only the ListenAddrs literal type changed). The permission is exercised and its content checked: recRouter (502) and recTimeout (504) carry a data object on which assertRequiredDataFields asserts present, UTC RFC 3339 and in-window performed_at and a numeric runtime, plus runtime >= 0.015 on the timeout. {single-polarity} fits a may. The value of runtime is bounded below only, a limit judged under RFC8522-2.3.1-4.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC8522JSendEnvelopeAndTiming`](https://github.com/ze-software/ze/blob/main/internal/component/lg/handler_rfc8522_test.go#L407) | unit/verify | revert, verified |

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
