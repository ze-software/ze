# RFC 7235 - Hypertext Transfer Protocol (HTTP/1.1): Authentication

HTTP authentication challenges: web UI, REST API, looking glass, MCP and the metrics exporter. Every requirement listed for RFC 7235, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 1 | of 7 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 2 | of 7 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 7 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 7 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 0 | of 7 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Tests shown to detect a fault | 8 | 8 of 8 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 7 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 4 | of 7 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 7 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 7 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 7 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 7 | of 15 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 7 mandatory requirements: they add up to 7. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | HTTP authentication challenges: web UI, REST API, looking glass, MCP and the metrics exporter |
| Automatic checks | Included |
| Requirements | 15 |
| Mandatory requirements (MUST level) | 7 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 8 |
| Tests linked to requirements | 8 |
| Recorded audit verdicts | 0 |
| Fault test records | 8 |
| Summary | `standards/rfc/short/rfc7235.md` |
| Requirement table | `standards/rfc/requirements/rfc7235.md` |
| RFC text | `standards/rfc/full/rfc7235.txt` |

## Automatic checks

Included in automatic checks: The HTTP authentication framework: the 401 challenge, the WWW-Authenticate and Authorization header fields, and the proxy counterparts. Ze is an origin server that answers 401 on the web UI, the REST API, the looking glass, MCP and the metrics exporter, and a user agent on its HTTP clients. RFC 9110 obsoletes this document and restates every obligation. standards/rfc/short/rfc9110.md is an out-of-scope reference summary (owner decision, 2026-12-11) that binds Ze to none of its rows, so every row here keeps an unextracted marker naming its RFC 9110 section and the obligations Ze owes stay in this summary. The reference carries a row for each MUST-level obligation, named in its marker, and none for the SHOULD- and MAY-level ones. Every MUST-level row is classified. RFC7235-3.1-1 is met on every HTTP 401 across web, REST, looking glass, MCP and the metrics exporter with tagged tests in `internal/component/{web,api/rest,lg}/rfc7235_auth_test.go`. RFC7235-2.1-1 is enforced by `internal/plugins/container/registry/auth.go` `parseChallenge` (case-insensitive parameter matching and duplicate parameter rejection) with tagged tests in `internal/plugins/container/registry/rfc7235_challenge_test.go`. RFC7235-2.2-1 (quoted-string `realm` generation) is met by Ze's challenge senders with tagged tests in `internal/component/telemetry/exporter/rfc7235_realm_test.go` and `internal/component/mcp/rfc7235_realm_test.go`. The proxy rows are not applicable: Ze runs no HTTP proxy.

## Published support status

**Area:** HTTP authentication challenges: web UI, REST API, looking glass, MCP and the metrics exporter

**Test verification:** 3 of 7 MUST proven

**Evidence:** unit 3

**Unmet:** -


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 1 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 6 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **7** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (1):** [`RFC7235-2.1-1`](#rfc7235-2.1-1)

**Annotated (including scoped evidence) (6):** [`RFC7235-2.2-1`](#rfc7235-2.2-1), [`RFC7235-3.1-1`](#rfc7235-3.1-1), [`RFC7235-3.2-1`](#rfc7235-3.2-1), [`RFC7235-4.1-1`](#rfc7235-4.1-1), [`RFC7235-4.2-1`](#rfc7235-4.2-1), [`RFC7235-4.3-1`](#rfc7235-4.3-1)

## Figures

- **MUST bar**: Ze verified 3
- **Overview bar**: Ze MUST verified 3, Not owed 4, Not assessed 8

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | complete |
| MUST rows | 7 |
| MUST rows kept (the MUST bar) | 3 |
| Ze verified | 3 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 0 |
| MUST rows not owed | 4 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 4 |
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

Source: [data/rfc/rfc7235.json](../../../../../data/rfc/rfc7235.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC7235-2.1-1` | Authentication parameters are name=value pairs, where the name token is matched case-insensitively, and each parameter name MUST only occur once per challenge. (§2.1) | MUST | 2.1 | **positive:** `unit/verify` [`TestRFC7235ChallengeParameterCaseAndUniqueness`](https://github.com/ze-software/ze/blob/main/internal/plugins/container/registry/rfc7235_challenge_test.go#L14). **negative:** `unit/verify` [`TestRFC7235ChallengeParameterCaseAndUniqueness`](https://github.com/ze-software/ze/blob/main/internal/plugins/container/registry/rfc7235_challenge_test.go#L15) |
| `RFC7235-2.2-1` | For historical reasons, a sender MUST only generate the quoted-string syntax. (§2.2) | MUST | 2.2 | **positive:** `unit/verify` [`TestRFC7235BasicChallengeUsesQuotedStringRealm`](https://github.com/ze-software/ze/blob/main/internal/component/telemetry/exporter/rfc7235_realm_test.go#L22). **positive:** `unit/verify` [`TestRFC7235MCPChallengeUsesQuotedStringRealm`](https://github.com/ze-software/ze/blob/main/internal/component/mcp/rfc7235_realm_test.go#L14). **negative:** no negative test. **{single-polarity}:** Ze acts as the HTTP challenge sender and always formats the realm parameter using quoted-string syntax with backslash and double-quote escaping (internal/component/telemetry/exporter/server.go::basicAuthChallenge, internal/component/mcp/auth.go::authError.WWWAuthenticate, internal/component/web/auth.go, internal/component/api/rest/auth.go, internal/component/lg/auth.go); RFC 7235 Section 2.2 explicitly allows recipients to accept both token and quoted-string syntax, so there is no rejecting input for a negative test |
| `RFC7235-3.1-1` | The server generating a 401 response MUST send a WWW-Authenticate header field (Section 4.1) containing at least one challenge applicable to the target resource. (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestLGUserBasicAuthAPIAndRFC8522`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc7235_auth_test.go#L289). **positive:** `unit/verify` [`TestLGUserLoginFormCookieAndLogout`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc7235_auth_test.go#L36). **positive:** `unit/verify` [`TestRESTUnauthorizedCarriesBearerChallenge`](https://github.com/ze-software/ze/blob/main/internal/component/api/rest/rfc7235_auth_test.go#L15). **positive:** `unit/verify` [`TestWebRefusalsCarryAChallenge`](https://github.com/ze-software/ze/blob/main/internal/component/web/rfc7235_auth_test.go#L19). **negative:** no negative test. **{single-polarity}:** Ze acts as the origin server generating 401 responses and every 401 carries a WWW-Authenticate challenge (Basic realm="ze web" on the web UI via internal/component/web/auth.go::AuthMiddlewareWithAudit and challenge401, Bearer realm="ze api" on REST via internal/component/api/rest/auth.go::withAuth, Bearer realm="looking glass" in secret mode and Basic realm="looking glass" in user mode on the looking glass via internal/component/lg/auth.go::writeUnauthorized, Bearer on MCP, Basic on the metrics exporter); no client input exists for an origin server to reject a missing WWW-Authenticate response header |
| `RFC7235-3.2-1` | The proxy MUST send a Proxy-Authenticate header field (Section 4.3) containing a challenge applicable to that proxy for the target resource. (§3.2) | MUST | 3.2 | **positive:** no positive test. **negative:** no negative test. **{not-applicable}:** "The proxy MUST send a Proxy-Authenticate header field (Section 4.3) containing a challenge applicable to that proxy for the target resource."; binds proxy; Ze runs no HTTP proxy and sends no 407, and its one forwarding handler, internal/component/gokrazy/gokrazy.go handlerWithAuth, is a gateway that answers as the origin server |
| `RFC7235-4.1-1` | A proxy forwarding a response MUST NOT modify any WWW-Authenticate fields in that response. (§4.1) | MUST NOT | 4.1 | **positive:** no positive test. **negative:** no negative test. **{not-applicable}:** "A proxy forwarding a response MUST NOT modify any WWW-Authenticate fields in that response."; binds a proxy forwarding a response; Ze runs no HTTP proxy, and its gokrazy gateway in internal/component/gokrazy/gokrazy.go answers as the origin server of Ze's own protection space |
| `RFC7235-4.2-1` | A proxy forwarding a request MUST NOT modify any Authorization fields in that request. (§4.2) | MUST NOT | 4.2 | **positive:** no positive test. **negative:** no negative test. **{not-applicable}:** "A proxy forwarding a request MUST NOT modify any Authorization fields in that request."; binds a proxy forwarding a request; Ze runs no HTTP proxy: internal/component/gokrazy/gokrazy.go handlerWithAuth is a gateway, the origin server of Ze's protection space, and replaces the browser's Ze credential with gokrazy's own on the inbound hop it originates |
| `RFC7235-4.3-1` | A proxy MUST send at least one Proxy-Authenticate header field in each 407 (Proxy Authentication Required) response that it generates. (§4.3) | MUST | 4.3 | **positive:** no positive test. **negative:** no negative test. **{not-applicable}:** "A proxy MUST send at least one Proxy-Authenticate header field in each 407 (Proxy Authentication Required) response that it generates."; binds proxy; Ze runs no HTTP proxy and no Ze code generates a 407 |
| `RFC7235-2.1-2` | Upon receipt of a request for a protected resource that omits credentials, contains invalid credentials (e.g., a bad password) or partial credentials (e.g., when the authentication scheme requires more than one round trip), an origin server SHOULD send a 401 (Unauthorized) response that contains a WWW-Authenticate header field with at least one (possibly new) challenge applicable to the requested resource. (§2.1) | SHOULD | 2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7235-2.1-3` | Likewise, upon receipt of a request that omits proxy credentials or contains invalid or partial proxy credentials, a proxy that requires authentication SHOULD generate a 407 (Proxy Authentication Required) response that contains a Proxy-Authenticate header field with at least one (possibly new) challenge applicable to the proxy. (§2.1) | SHOULD | 2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7235-3.1-2` | If the 401 response contains the same challenge as the prior response, and the user agent has already attempted authentication at least once, then the user agent SHOULD present the enclosed representation to the user, since it usually contains relevant diagnostic information. (§3.1) | SHOULD | 3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7235-2.2-2` | If a prior request has been authorized, the user agent MAY reuse the same credentials for all other requests within that protection space for a period of time determined by the authentication scheme, parameters, and/or user preferences (such as a configurable inactivity timeout). (§2.2) | MAY | 2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7235-3.1-3` | The user agent MAY repeat the request with a new or replaced Authorization header field (Section 4.2). (§3.1) | MAY | 3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7235-3.2-2` | The client MAY repeat the request with a new or replaced Proxy-Authorization header field (Section 4.4). (§3.2) | MAY | 3.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7235-4.1-2` | A server MAY generate a WWW-Authenticate header field in other response messages to indicate that supplying credentials (or different credentials) might affect the response. (§4.1) | MAY | 4.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7235-4.4-1` | A proxy MAY relay the credentials from the client request to the next proxy if that is the mechanism by which the proxies cooperatively authenticate a given request. (§4.4) | MAY | 4.4 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC7235-3.2-1`](#rfc7235-3.2-1) The proxy MUST send a Proxy-Authenticate header field (Section 4.3) containing a challenge applicable to that proxy for the target resource. (§3.2) | no test | no test carries this requirement id; annotated {not-applicable}: "The proxy MUST send a Proxy-Authenticate header field (Section 4.3) containing a challenge applicable to that proxy for the target resource."; binds proxy; Ze runs no HTTP proxy and sends no 407, and its one forwarding handler, internal/component/gokrazy/gokrazy.go handlerWithAuth, is a gateway that answers as the origin server |
| [`RFC7235-4.1-1`](#rfc7235-4.1-1) A proxy forwarding a response MUST NOT modify any WWW-Authenticate fields in that response. (§4.1) | no test | no test carries this requirement id; annotated {not-applicable}: "A proxy forwarding a response MUST NOT modify any WWW-Authenticate fields in that response."; binds a proxy forwarding a response; Ze runs no HTTP proxy, and its gokrazy gateway in internal/component/gokrazy/gokrazy.go answers as the origin server of Ze's own protection space |
| [`RFC7235-4.2-1`](#rfc7235-4.2-1) A proxy forwarding a request MUST NOT modify any Authorization fields in that request. (§4.2) | no test | no test carries this requirement id; annotated {not-applicable}: "A proxy forwarding a request MUST NOT modify any Authorization fields in that request."; binds a proxy forwarding a request; Ze runs no HTTP proxy: internal/component/gokrazy/gokrazy.go handlerWithAuth is a gateway, the origin server of Ze's protection space, and replaces the browser's Ze credential with gokrazy's own on the inbound hop it originates |
| [`RFC7235-4.3-1`](#rfc7235-4.3-1) A proxy MUST send at least one Proxy-Authenticate header field in each 407 (Proxy Authentication Required) response that it generates. (§4.3) | no test | no test carries this requirement id; annotated {not-applicable}: "A proxy MUST send at least one Proxy-Authenticate header field in each 407 (Proxy Authentication Required) response that it generates."; binds proxy; Ze runs no HTTP proxy and no Ze code generates a 407 |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC7235-2.1-1`](#rfc7235-2.1-1)

Authentication parameters are name=value pairs, where the name token is matched case-insensitively, and each parameter name MUST only occur once per challenge. (§2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7235ChallengeParameterCaseAndUniqueness`](https://github.com/ze-software/ze/blob/main/internal/plugins/container/registry/rfc7235_challenge_test.go#L15) | unit/verify | revert, verified |
| positive | [`TestRFC7235ChallengeParameterCaseAndUniqueness`](https://github.com/ze-software/ze/blob/main/internal/plugins/container/registry/rfc7235_challenge_test.go#L14) | unit/verify | revert, verified |

### [`RFC7235-2.2-1`](#rfc7235-2.2-1)

For historical reasons, a sender MUST only generate the quoted-string syntax. (§2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC7235MCPChallengeUsesQuotedStringRealm`](https://github.com/ze-software/ze/blob/main/internal/component/mcp/rfc7235_realm_test.go#L14) | unit/verify | revert, verified |
| positive | [`TestRFC7235BasicChallengeUsesQuotedStringRealm`](https://github.com/ze-software/ze/blob/main/internal/component/telemetry/exporter/rfc7235_realm_test.go#L22) | unit/verify | revert, verified |

### [`RFC7235-3.1-1`](#rfc7235-3.1-1)

The server generating a 401 response MUST send a WWW-Authenticate header field (Section 4.1) containing at least one challenge applicable to the target resource. (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRESTUnauthorizedCarriesBearerChallenge`](https://github.com/ze-software/ze/blob/main/internal/component/api/rest/rfc7235_auth_test.go#L15) | unit/verify | revert, verified |
| positive | [`TestLGUserBasicAuthAPIAndRFC8522`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc7235_auth_test.go#L289) | unit/verify | revert, verified |
| positive | [`TestLGUserLoginFormCookieAndLogout`](https://github.com/ze-software/ze/blob/main/internal/component/lg/rfc7235_auth_test.go#L36) | unit/verify | revert, verified |
| positive | [`TestWebRefusalsCarryAChallenge`](https://github.com/ze-software/ze/blob/main/internal/component/web/rfc7235_auth_test.go#L19) | unit/verify | revert, verified |

### [`RFC7235-3.2-1`](#rfc7235-3.2-1)

The proxy MUST send a Proxy-Authenticate header field (Section 4.3) containing a challenge applicable to that proxy for the target resource. (§3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7235-3.2-1, so there is no linked test.

### [`RFC7235-4.1-1`](#rfc7235-4.1-1)

A proxy forwarding a response MUST NOT modify any WWW-Authenticate fields in that response. (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7235-4.1-1, so there is no linked test.

### [`RFC7235-4.2-1`](#rfc7235-4.2-1)

A proxy forwarding a request MUST NOT modify any Authorization fields in that request. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7235-4.2-1, so there is no linked test.

### [`RFC7235-4.3-1`](#rfc7235-4.3-1)

A proxy MUST send at least one Proxy-Authenticate header field in each 407 (Proxy Authentication Required) response that it generates. (§4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7235-4.3-1, so there is no linked test.

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-11-29 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc7235.txt |
| Source fingerprint | 67988cc3a3f476d0 |
| Record | standards/rfc/extraction/rfc7235.json |
| Mapped sentences | 7 |
| Declined as scope | 4 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | reviewed | not stated |
| `1` | not stated | 0 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `1.2` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `2.1` | not stated | 1 | reviewed | not stated |
| `2.2` | not stated | 1 | reviewed | not stated |
| `3` | not stated | 0 | reviewed | not stated |
| `3.1` | not stated | 1 | reviewed | not stated |
| `3.2` | not stated | 1 | reviewed | not stated |
| `4` | not stated | 0 | reviewed | not stated |
| `4.1` | not stated | 2 | reviewed | not stated |
| `4.2` | not stated | 1 | reviewed | not stated |
| `4.3` | not stated | 1 | reviewed | not stated |
| `4.4` | not stated | 0 | reviewed | not stated |
| `5` | not stated | 0 | reviewed | not stated |
| `5.1` | not stated | 0 | reviewed | not stated |
| `5.1.1` | not stated | 1 | reviewed | not stated |
| `5.1.2` | not stated | 2 | reviewed | not stated |
| `5.2` | not stated | 0 | skipped (iana) | IANA Considerations: registers status codes 401 and 407 in the HTTP Status Code Registry; no implementer obligation. |
| `5.3` | not stated | 0 | skipped (iana) | IANA Considerations: registers the four header fields in the Message Header Field Registry; no implementer obligation. |
| `6` | not stated | 0 | reviewed | not stated |
| `6.1` | not stated | 0 | reviewed | not stated |
| `6.2` | not stated | 0 | reviewed | not stated |
| `6.3` | not stated | 0 | reviewed | not stated |
| `7` | Acknowledgments only | 0 | skipped (acknowledgements) | Acknowledgments only. |
| `8` | References heading only | 0 | skipped (references) | References heading only. |
| `8.1` | Normative References: citations only | 0 | skipped (references) | Normative References: citations only. |
| `8.2` | Informative References: citations only | 0 | skipped (references) | Informative References: citations only. |
| `A` | not stated | 0 | skipped (appendix-non-normative) | Changes from RFCs 2616 and 2617: a change log with no RFC 2119 keyword. |
| `B` | not stated | 0 | skipped (appendix-non-normative) | Imported ABNF: the core rules this document takes from RFC 5234 and RFC 7230; the syntax is summarised in rfc/short/rfc7235.md. |
| `C` | not stated | 0 | skipped (appendix-non-normative) | Collected ABNF: the grammar of Sections 2 and 4 gathered with list rules expanded; no obligation beyond those sections. |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `4.1:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Restates in the WWW-Authenticate section the 401 rule Section 3.1 states: 'The server generating a 401 response MUST send a WWW-Authenticate header field (Section 4.1) containing at least one challenge applicable to the target resource.' Captured once, at Section 3.1. | A server generating a 401 (Unauthorized) response MUST send a WWW-Authenticate header field containing at least one challenge. |
| `5.1.1:1` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the registrant of an HTTP authentication scheme and IANA, which keeps the Authentication Scheme Registry the section addresses: the sentence lists the fields a registration carries. Ze holds no code that acts as IANA or registers a scheme: the role is the registry itself, not a party on the HTTP wire. Ze's servers send and read the Basic and Bearer schemes the registry already holds. | Registrations MUST include the following fields: |
| `5.1.2:1` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the author of a new authentication scheme specification: the section is headed 'Considerations for New Authentication Schemes' and constrains how such a scheme is designed, so that the information to authenticate rides in each request. Ze defines no authentication scheme; its servers use Basic (RFC 7617) and Bearer (RFC 6750), which are already defined. The role is a specification author, and no Ze code could act as one. | o HTTP authentication is presumed to be stateless: all of the information necessary to authenticate a request MUST be provided in the request, rather than be dependent on the server remembering prior requests. |
| `5.1.2:2` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the author of a new authentication scheme specification: 'New schemes MUST NOT use it in a way incompatible with that definition' constrains how a new scheme defines the realm parameter. Ze defines no authentication scheme; its servers use Basic (RFC 7617) and Bearer (RFC 6750) with realm as Section 2.2 defines it. The role is a specification author, and no Ze code could act as one. | New schemes MUST NOT use it in a way incompatible with that definition. |

## Superseded

RFC 7235 is obsoleted by RFC 9110.

| Requirement | Disposition | Now stated at | Reason |
|---|---|---|---|
| [`RFC7235-2.1-1`](#rfc7235-2.1-1) Authentication parameters are name=value pairs, where the name token is matched case-insensitively, and each parameter name MUST only occur once per challenge. (§2.1) | unextracted | §11.2 | RFC 9110 Section 11.2 keeps the rule that each parameter name MUST only occur once per challenge. standards/rfc/short/rfc9110.md carries it as RFC9110-11.2-1, in an out-of-scope reference summary that binds Ze to none of its rows |
| [`RFC7235-2.2-1`](#rfc7235-2.2-1) For historical reasons, a sender MUST only generate the quoted-string syntax. (§2.2) | unextracted | §11.5 | RFC 9110 Section 11.5 keeps the sentence word for word for the realm parameter. standards/rfc/short/rfc9110.md carries it as RFC9110-11.5-1, in an out-of-scope reference summary that binds Ze to none of its rows |
| [`RFC7235-3.1-1`](#rfc7235-3.1-1) The server generating a 401 response MUST send a WWW-Authenticate header field (Section 4.1) containing at least one challenge applicable to the target resource. (§3.1) | unextracted | §15.5.2 | RFC 9110 Section 15.5.2 keeps the sentence, citing its Section 11.6.1 for the header field, that the server generating a 401 response MUST send a WWW-Authenticate header field containing at least one challenge applicable to the target resource, and Section 11.6.1 restates it. standards/rfc/short/rfc9110.md carries it as RFC9110-15.5.2-1 and RFC9110-11.6.1-1, in an out-of-scope reference summary that binds Ze to none of its rows |
| [`RFC7235-3.2-1`](#rfc7235-3.2-1) The proxy MUST send a Proxy-Authenticate header field (Section 4.3) containing a challenge applicable to that proxy for the target resource. (§3.2) | unextracted | §15.5.8 | RFC 9110 Section 15.5.8 keeps the rule that the proxy MUST send a Proxy-Authenticate header field containing a challenge applicable to that proxy. standards/rfc/short/rfc9110.md carries it as RFC9110-15.5.8-1, in an out-of-scope reference summary that binds Ze to none of its rows |
| [`RFC7235-4.1-1`](#rfc7235-4.1-1) A proxy forwarding a response MUST NOT modify any WWW-Authenticate fields in that response. (§4.1) | unextracted | §11.6.1 | RFC 9110 Section 11.6.1 keeps the rule, worded as any WWW-Authenticate header fields. standards/rfc/short/rfc9110.md carries it as RFC9110-11.6.1-2, in an out-of-scope reference summary that binds Ze to none of its rows |
| [`RFC7235-4.2-1`](#rfc7235-4.2-1) A proxy forwarding a request MUST NOT modify any Authorization fields in that request. (§4.2) | unextracted | §11.6.2 | RFC 9110 Section 11.6.2 keeps the rule, worded as any Authorization header field values. standards/rfc/short/rfc9110.md carries it as RFC9110-11.6.2-1, in an out-of-scope reference summary that binds Ze to none of its rows |
| [`RFC7235-4.3-1`](#rfc7235-4.3-1) A proxy MUST send at least one Proxy-Authenticate header field in each 407 (Proxy Authentication Required) response that it generates. (§4.3) | unextracted | §11.7.1 | RFC 9110 Section 11.7.1 keeps the sentence word for word. standards/rfc/short/rfc9110.md carries it as RFC9110-11.7.1-1, in an out-of-scope reference summary that binds Ze to none of its rows |
| [`RFC7235-2.1-2`](#rfc7235-2.1-2) Upon receipt of a request for a protected resource that omits credentials, contains invalid credentials (e.g., a bad password) or partial credentials (e.g., when the authentication scheme requires more than one round trip), an origin server SHOULD send a 401 (Unauthorized) response that contains a WWW-Authenticate header field with at least one (possibly new) challenge applicable to the requested resource. (§2.1) | unextracted | §11.4 | RFC 9110 Section 11.4 keeps the sentence word for word. standards/rfc/short/rfc9110.md declares no row for it |
| [`RFC7235-2.1-3`](#rfc7235-2.1-3) Likewise, upon receipt of a request that omits proxy credentials or contains invalid or partial proxy credentials, a proxy that requires authentication SHOULD generate a 407 (Proxy Authentication Required) response that contains a Proxy-Authenticate header field with at least one (possibly new) challenge applicable to the proxy. (§2.1) | unextracted | §11.4 | RFC 9110 Section 11.4 keeps the sentence word for word. standards/rfc/short/rfc9110.md declares no row for it |
| [`RFC7235-3.1-2`](#rfc7235-3.1-2) If the 401 response contains the same challenge as the prior response, and the user agent has already attempted authentication at least once, then the user agent SHOULD present the enclosed representation to the user, since it usually contains relevant diagnostic information. (§3.1) | unextracted | §15.5.2 | RFC 9110 Section 15.5.2 keeps the sentence word for word. standards/rfc/short/rfc9110.md declares no row for it |
| [`RFC7235-2.2-2`](#rfc7235-2.2-2) If a prior request has been authorized, the user agent MAY reuse the same credentials for all other requests within that protection space for a period of time determined by the authentication scheme, parameters, and/or user preferences (such as a configurable inactivity timeout). (§2.2) | unextracted | §11.5 | RFC 9110 Section 11.5 keeps the sentence word for word. standards/rfc/short/rfc9110.md declares no row for it |
| [`RFC7235-3.1-3`](#rfc7235-3.1-3) The user agent MAY repeat the request with a new or replaced Authorization header field (Section 4.2). (§3.1) | unextracted | §15.5.2 | RFC 9110 Section 15.5.2 keeps the sentence, pointing at its Section 11.6.2. standards/rfc/short/rfc9110.md declares no row for it |
| [`RFC7235-3.2-2`](#rfc7235-3.2-2) The client MAY repeat the request with a new or replaced Proxy-Authorization header field (Section 4.4). (§3.2) | unextracted | §15.5.8 | RFC 9110 Section 15.5.8 keeps the sentence, pointing at its Section 11.7.2. standards/rfc/short/rfc9110.md declares no row for it |
| [`RFC7235-4.1-2`](#rfc7235-4.1-2) A server MAY generate a WWW-Authenticate header field in other response messages to indicate that supplying credentials (or different credentials) might affect the response. (§4.1) | unextracted | §11.6.1 | RFC 9110 Section 11.6.1 keeps the sentence word for word. standards/rfc/short/rfc9110.md declares no row for it |
| [`RFC7235-4.4-1`](#rfc7235-4.4-1) A proxy MAY relay the credentials from the client request to the next proxy if that is the mechanism by which the proxies cooperatively authenticate a given request. (§4.4) | unextracted | §11.7.2 | RFC 9110 Section 11.7.2 keeps the sentence word for word. standards/rfc/short/rfc9110.md declares no row for it |
