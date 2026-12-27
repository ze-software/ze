# RFC 6585 - Additional HTTP Status Codes

HTTP status codes 429 and 431: the refused-login limit of the web UI, the looking glass, MCP and Prometheus, the web UI monitor controls and the Go net/http header limit. Every requirement listed for RFC 6585, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 0 | of 4 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 1 | of 4 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 4 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 4 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 2 | 2 of 2 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 3 | of 4 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |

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
| Mandatory requirements (MUST level) | 4 | of 12 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 4 mandatory requirements: they add up to 4. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Mandatory requirements (MUST level) | outlined | outlined, with no colored edge: it is the total the other cards are counted against, not a measure, and a larger one is neither good news nor bad |

## At a glance

| Field | Value |
|---|---|
| Public row | HTTP status codes 429 and 431: the refused-login limit of the web UI, the looking glass, MCP and Prometheus, the web UI monitor controls and the Go net/http header limit |
| Automatic checks | Included |
| Requirements | 12 |
| Mandatory requirements (MUST level) | 4 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 3 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 2 |
| Tests linked to requirements | 2 |
| Recorded audit verdicts | 0 |
| Fault test records | 2 |
| Summary | `standards/rfc/short/rfc6585.md` |
| Requirement table | `standards/rfc/requirements/rfc6585.md` |
| RFC text | `standards/rfc/full/rfc6585.txt` |

## Automatic checks

Included in automatic checks: Defines the status codes 428, 429, 431 and 511. Ze is an origin server that sends 429: the refused-login limit of the web UI (internal/component/web/auth.go), the looking glass (internal/component/lg/auth.go), MCP (internal/component/mcp/streamable.go) and the Prometheus exporter (internal/component/telemetry/exporter/server.go), and the monitor control queue of the web UI (internal/component/web/cli_view.go). Go's net/http server, under every Ze HTTP listener, sends 431 for an oversized request header. Ze sends no 428 and no 511. The four MUST-level sentences, one per status code, bind a cache in the passive voice, which the not-applicable evidence rule refuses, and no sentence of their sections scopes them to a role; Ze runs no HTTP cache, and the three remaining cache rows (428, 431, 511) are recorded as gaps that owe a test while 429 is proven on the origin-server side via Cache-Control: no-store. The walk is recorded in standards/rfc/extraction/rfc6585.json. Enrolled 2026-11-29.

## Published support status

**Area:** HTTP status codes 429 and 431: the refused-login limit of the web UI, the looking glass, MCP and Prometheus, the web UI monitor controls and the Go net/http header limit

**Test verification:** 1 of 4 MUST proven

**Evidence:** unit 1

**Unmet:** RFC6585-3-1, RFC6585-5-1, RFC6585-6-1


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 0 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 4 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **4** | every mandatory requirement appears in exactly one group above |

**Annotated (including scoped evidence) (4):** [`RFC6585-3-1`](#rfc6585-3-1), [`RFC6585-4-1`](#rfc6585-4-1), [`RFC6585-5-1`](#rfc6585-5-1), [`RFC6585-6-1`](#rfc6585-6-1)

## Figures

- **MUST bar**: Ze verified 1, Not built 3
- **Overview bar**: Ze MUST verified 1, Not assessed 8, Not built 3

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 4 |
| MUST rows kept (the MUST bar) | 4 |
| Ze verified | 1 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 3 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 8 |
| SHOULD verified | 0 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 8 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc6585.json](../../../../../data/rfc/rfc6585.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC6585-3-1` | Responses with the 428 status code MUST NOT be stored by a cache. (§3) | MUST NOT | 3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the row binds a cache in the passive voice, which the not-applicable evidence rule refuses, and no sentence of Section 3 scopes it to a role, so it is recorded and owes a test; Ze sends no 428 and no Ze package is an HTTP cache, which no test shows yet; docs/contributing/rfc-conformance-gates.md |
| `RFC6585-4-1` | Responses with the 429 status code MUST NOT be stored by a cache. (§4) | MUST NOT | 4 | **positive:** `unit/verify` [`TestLGRefusedLoginLimitAnswerIsNoStore`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc6585_auth_test.go#L35). **positive:** `unit/verify` [`TestWebCLIViewQueueFullAnswerIsNoStore`](https://github.com/ze-software/ze/blob/main/internal/component/web/rfc6585_cli_view_http_test.go#L21). **negative:** no negative test. **{single-polarity}:** no Ze package is an HTTP cache, so the origin server's Cache-Control: no-store directive is the one testable side; every Ze 429 carries Cache-Control: no-store — the web UI 429 from internal/component/web/cli_view.go::CLIViewTransport.action via internal/component/web/auth.go::addSecurityHeaders under both AuthMiddlewareWithAudit and InsecureMiddleware (proven by internal/component/web/rfc6585_cli_view_http_test.go), and every refused-login 429 (looking glass, web UI, MCP, Prometheus) from internal/core/authlimit/http.go::SetRefusalHeaders (proven on the looking glass across secret mode, user Basic Auth, and POST /lg/login by internal/component/lg/rfc6585_auth_test.go) |
| `RFC6585-5-1` | Responses with the 431 status code MUST NOT be stored by a cache. (§5) | MUST NOT | 5 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the row binds a cache in the passive voice, which the not-applicable evidence rule refuses, and no sentence of Section 5 scopes it to a role, so it is recorded and owes a test; the Go net/http server sends the 431 under every Ze HTTP listener and no Ze package is an HTTP cache, which no test shows yet; docs/contributing/rfc-conformance-gates.md |
| `RFC6585-6-1` | Responses with the 511 status code MUST NOT be stored by a cache. (§6) | MUST NOT | 6 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the row binds a cache in the passive voice, which the not-applicable evidence rule refuses, and no sentence of Section 6 scopes it to a role, so it is recorded and owes a test; Ze sends no 511 and no Ze package is an HTTP cache, which no test shows yet; docs/contributing/rfc-conformance-gates.md |
| `RFC6585-3-2` | Responses using this status code SHOULD explain how to resubmit the request successfully. (§3) | SHOULD | 3 | **positive:** no positive test. **negative:** no negative test |
| `RFC6585-4-2` | The response representations SHOULD include details explaining the condition (§4) | SHOULD | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC6585-5-2` | In the latter case, the response representation SHOULD specify which header field was too large. (§5) | SHOULD | 5 | **positive:** no positive test. **negative:** no negative test |
| `RFC6585-6-2` | The response representation SHOULD contain a link to a resource that allows the user to submit credentials (e.g., with an HTML form). (§6) | SHOULD | 6 | **positive:** no positive test. **negative:** no negative test |
| `RFC6585-6-3` | Note that the 511 response SHOULD NOT contain a challenge or the login interface itself, because browsers would show the login interface as being associated with the originally requested URL, which may cause confusion. (§6) | SHOULD NOT | 6 | **positive:** no positive test. **negative:** no negative test |
| `RFC6585-6-4` | The 511 status SHOULD NOT be generated by origin servers; it is intended for use by intercepting proxies that are interposed as a means of controlling access to the network. (§6) | SHOULD NOT | 6 | **positive:** no positive test. **negative:** no negative test |
| `RFC6585-4-3` | MAY include a Retry-After header indicating how long to wait before making a new request. (§4) | MAY | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC6585-5-3` | The request MAY be resubmitted after reducing the size of the request header fields. (§5) | MAY | 5 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC6585-3-1`](#rfc6585-3-1) Responses with the 428 status code MUST NOT be stored by a cache. (§3) | {gap}, no test | the row binds a cache in the passive voice, which the not-applicable evidence rule refuses, and no sentence of Section 3 scopes it to a role, so it is recorded and owes a test; Ze sends no 428 and no Ze package is an HTTP cache, which no test shows yet; docs/contributing/rfc-conformance-gates.md |
| [`RFC6585-5-1`](#rfc6585-5-1) Responses with the 431 status code MUST NOT be stored by a cache. (§5) | {gap}, no test | the row binds a cache in the passive voice, which the not-applicable evidence rule refuses, and no sentence of Section 5 scopes it to a role, so it is recorded and owes a test; the Go net/http server sends the 431 under every Ze HTTP listener and no Ze package is an HTTP cache, which no test shows yet; docs/contributing/rfc-conformance-gates.md |
| [`RFC6585-6-1`](#rfc6585-6-1) Responses with the 511 status code MUST NOT be stored by a cache. (§6) | {gap}, no test | the row binds a cache in the passive voice, which the not-applicable evidence rule refuses, and no sentence of Section 6 scopes it to a role, so it is recorded and owes a test; Ze sends no 511 and no Ze package is an HTTP cache, which no test shows yet; docs/contributing/rfc-conformance-gates.md |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC6585-3-1`](#rfc6585-3-1)

Responses with the 428 status code MUST NOT be stored by a cache. (§3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6585-3-1, so there is no linked test.

### [`RFC6585-4-1`](#rfc6585-4-1)

Responses with the 429 status code MUST NOT be stored by a cache. (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestLGRefusedLoginLimitAnswerIsNoStore`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc6585_auth_test.go#L35) | unit/verify | revert, verified |
| positive | [`TestWebCLIViewQueueFullAnswerIsNoStore`](https://github.com/ze-software/ze/blob/main/internal/component/web/rfc6585_cli_view_http_test.go#L21) | unit/verify | revert, verified |

### [`RFC6585-5-1`](#rfc6585-5-1)

Responses with the 431 status code MUST NOT be stored by a cache. (§5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6585-5-1, so there is no linked test.

### [`RFC6585-6-1`](#rfc6585-6-1)

Responses with the 511 status code MUST NOT be stored by a cache. (§6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6585-6-1, so there is no linked test.

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-11-29 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc6585.txt |
| Source fingerprint | cbd9b0d018cabd07 |
| Record | standards/rfc/extraction/rfc6585.json |
| Mapped sentences | 4 |
| Declined as scope | 0 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | reviewed | not stated |
| `1` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `3` | not stated | 1 | reviewed | not stated |
| `4` | not stated | 1 | reviewed | not stated |
| `5` | not stated | 1 | reviewed | not stated |
| `6` | not stated | 1 | reviewed | not stated |
| `6.1` | not stated | 0 | reviewed | not stated |
| `7` | not stated | 0 | reviewed | not stated |
| `7.1` | not stated | 0 | reviewed | not stated |
| `7.2` | not stated | 0 | reviewed | not stated |
| `7.3` | not stated | 0 | reviewed | not stated |
| `7.4` | not stated | 0 | reviewed | not stated |
| `8` | not stated | 0 | skipped (iana) | IANA Considerations: registers 428, 429, 431 and 511 in the HTTP Status Codes registry; no implementer obligation. |
| `9` | References heading only | 0 | skipped (references) | References heading only. |
| `9.1` | Normative references: RFC 2119 and RFC 2616 | 0 | skipped (references) | Normative references: RFC 2119 and RFC 2616. |
| `9.2` | Informative references only | 0 | skipped (references) | Informative references only. |
| `A` | Acknowledgements only | 0 | skipped (acknowledgements) | Acknowledgements only. |
| `B` | not stated | 0 | skipped (appendix-non-normative) | Issues raised by captive portals: a description with no RFC 2119 keyword. |

### Excluded sentences

The review of RFC 6585 excluded no sentences: every sentence identified as an obligation is linked to a requirement.

## Superseded

No document obsoletes RFC 6585, so its obligations are stated where they were written.
