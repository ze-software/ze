# RFC 9111 - HTTP Caching

No entry in the public support list. Every requirement listed for RFC 9111, the tests linked to it, and their recorded reviews. This summary is excluded from automatic compliance checks.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 0 | of 62 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 62 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 62 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 62 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 0 | 0 of 0 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 62 | of 62 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 62 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 62 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 62 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 62 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 62 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level), not checked | 62 | of 66 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements listed in this summary. This RFC is excluded from automatic checks (out-of-scope), so these requirements are not checked. The counts above show what the summary records. |

The 9 counts marked as a part above are the whole of the 62 mandatory requirements: they add up to 62. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Requirements | 66 |
| Mandatory requirements (MUST level), not checked | 62 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 0 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 62 |
| Nightly-only evidence | 0 |
| Test tags | 0 |
| Tests linked to requirements | 0 |
| Recorded audit verdicts | 0 |
| Fault test records | 0 |
| Summary | `standards/rfc/short/rfc9111.md` |
| Requirement table | `standards/rfc/requirements/rfc9111.md` |
| RFC text | `standards/rfc/full/rfc9111.txt` |

## Automatic checks

Excluded from automatic checks (out-of-scope, the requirements ARE extracted and the owner decided not to offer the feature for now, so the absence is a scope decision rather than a conformance gap): OUT OF SCOPE as a reference by owner decision, 2026-12-11 (commit 3da9855e63, ai/META-DECISIONS-SITUATIONAL.md, "Protocol and RFC scope", the rule "RFC validation scope does not grow"): HTTP and HTTPS are a protocol Ze uses but does not implement itself, since they come from Go's standard library, so this summary is kept as a reference, binds Ze to none of its requirements and counts in no conformance figure. The requirement rows are every MUST-level site `./le rfc extraction create stem rfc9111` derives from standards/rfc/full/rfc9111.txt (58 sites, 62 MUST-level rows once the sentences stating two obligations are split into one row each, the split also giving one MAY row), plus RFC9111-4.3.1-2 (SHOULD), RFC9111-4.3.1-3 and RFC9111-4.3.3-2 (MAY), which other documents cite by id. The other SHOULD- and MAY-level sentences are not extracted. No extraction sign-off is filed under standards/rfc/extraction/, so no rollup counts a row of this summary.

## Published support status

No entry in the public support list, so its summary declares `| Support | - |` and docs/features/rfc-status.md carries no row for RFC 9111.

## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 0 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 0 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 62 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level), not checked** | **62** | every mandatory requirement appears in exactly one group above |

**No test and no annotation (62):** [`RFC9111-1.2.2-1`](#rfc9111-1.2.2-1), [`RFC9111-3-1`](#rfc9111-3-1), [`RFC9111-3.1-1`](#rfc9111-3.1-1), [`RFC9111-3.1-2`](#rfc9111-3.1-2), [`RFC9111-3.1-3`](#rfc9111-3.1-3), [`RFC9111-3.2-1`](#rfc9111-3.2-1), [`RFC9111-3.3-1`](#rfc9111-3.3-1), [`RFC9111-3.3-2`](#rfc9111-3.3-2), [`RFC9111-3.3-3`](#rfc9111-3.3-3), [`RFC9111-3.4-1`](#rfc9111-3.4-1), [`RFC9111-3.5-1`](#rfc9111-3.5-1), [`RFC9111-4-1`](#rfc9111-4-1), [`RFC9111-4-2`](#rfc9111-4-2), [`RFC9111-4-3`](#rfc9111-4-3), [`RFC9111-4-4`](#rfc9111-4-4), [`RFC9111-4-5`](#rfc9111-4-5), [`RFC9111-4.1-1`](#rfc9111-4.1-1), [`RFC9111-4.2-1`](#rfc9111-4.2-1), [`RFC9111-4.2-2`](#rfc9111-4.2-2), [`RFC9111-4.2.2-1`](#rfc9111-4.2.2-1), [`RFC9111-4.2.3-1`](#rfc9111-4.2.3-1), [`RFC9111-4.2.4-1`](#rfc9111-4.2.4-1), [`RFC9111-4.2.4-2`](#rfc9111-4.2.4-2), [`RFC9111-4.3.1-1`](#rfc9111-4.3.1-1), [`RFC9111-4.3.2-1`](#rfc9111-4.3.2-1), [`RFC9111-4.3.2-2`](#rfc9111-4.3.2-2), [`RFC9111-4.3.2-3`](#rfc9111-4.3.2-3), [`RFC9111-4.3.3-1`](#rfc9111-4.3.3-1), [`RFC9111-4.3.4-1`](#rfc9111-4.3.4-1), [`RFC9111-4.3.4-2`](#rfc9111-4.3.4-2), [`RFC9111-4.3.5-1`](#rfc9111-4.3.5-1), [`RFC9111-4.4-1`](#rfc9111-4.4-1), [`RFC9111-4.4-2`](#rfc9111-4.4-2), [`RFC9111-5.2-1`](#rfc9111-5.2-1), [`RFC9111-5.2.1.1-1`](#rfc9111-5.2.1.1-1), [`RFC9111-5.2.1.2-1`](#rfc9111-5.2.1.2-1), [`RFC9111-5.2.1.3-1`](#rfc9111-5.2.1.3-1), [`RFC9111-5.2.1.5-1`](#rfc9111-5.2.1.5-1), [`RFC9111-5.2.1.5-2`](#rfc9111-5.2.1.5-2), [`RFC9111-5.2.1.5-3`](#rfc9111-5.2.1.5-3), [`RFC9111-5.2.2-1`](#rfc9111-5.2.2-1), [`RFC9111-5.2.2.1-1`](#rfc9111-5.2.2.1-1), [`RFC9111-5.2.2.2-1`](#rfc9111-5.2.2.2-1), [`RFC9111-5.2.2.2-2`](#rfc9111-5.2.2.2-2), [`RFC9111-5.2.2.2-3`](#rfc9111-5.2.2.2-3), [`RFC9111-5.2.2.4-1`](#rfc9111-5.2.2.4-1), [`RFC9111-5.2.2.5-1`](#rfc9111-5.2.2.5-1), [`RFC9111-5.2.2.5-2`](#rfc9111-5.2.2.5-2), [`RFC9111-5.2.2.5-3`](#rfc9111-5.2.2.5-3), [`RFC9111-5.2.2.5-4`](#rfc9111-5.2.2.5-4), [`RFC9111-5.2.2.6-1`](#rfc9111-5.2.2.6-1), [`RFC9111-5.2.2.7-1`](#rfc9111-5.2.2.7-1), [`RFC9111-5.2.2.7-2`](#rfc9111-5.2.2.7-2), [`RFC9111-5.2.2.8-1`](#rfc9111-5.2.2.8-1), [`RFC9111-5.2.2.10-1`](#rfc9111-5.2.2.10-1), [`RFC9111-5.2.2.10-2`](#rfc9111-5.2.2.10-2), [`RFC9111-5.2.3-1`](#rfc9111-5.2.3-1), [`RFC9111-5.2.4-1`](#rfc9111-5.2.4-1), [`RFC9111-5.3-1`](#rfc9111-5.3-1), [`RFC9111-5.3-2`](#rfc9111-5.3-2), [`RFC9111-5.3-3`](#rfc9111-5.3-3), [`RFC9111-5.3-4`](#rfc9111-5.3-4)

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

Source: [data/rfc/rfc9111.json](../../../../../data/rfc/rfc9111.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC9111-1.2.2-1` | If a cache receives a delta-seconds value greater than the greatest integer it can represent, or if any of its subsequent calculations overflows, the cache MUST consider the value to be 2147483648 (2^31) or the greatest positive integer it can conveniently represent. (§1.2.2) | MUST | 1.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-3-1` | A cache MUST NOT store a response to a request unless: (§3) | MUST NOT | 3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-3.1-1` | Caches MUST include all received response header fields -- including unrecognized ones -- when storing a response; this assures that new HTTP header fields can be successfully deployed. (§3.1) | MUST | 3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-3.1-2` | Header fields that are specific to the proxy that a cache uses when forwarding a request MUST NOT be stored, unless the cache incorporates the identity of the proxy into the cache key. (§3.1) | MUST NOT | 3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-3.1-3` | Caches MUST NOT combine trailer fields with header fields. (§3.1) | MUST NOT | 3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-3.2-1` | When doing so, the cache MUST add each header field in the provided response to the stored response, replacing field values that are already present, with the following exceptions: (§3.2) | MUST | 3.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-3.3-1` | However, a cache MUST NOT store incomplete or partial-content responses if it does not support the Range and Content-Range header fields or if it does not understand the range units used in those fields. (§3.3) | MUST NOT | 3.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-3.3-2` | A cache MUST NOT use an incomplete response to answer requests unless the response has been made complete, or the request is partial and specifies a range wholly within the incomplete response. (§3.3) | MUST NOT | 3.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-3.3-3` | A cache MUST NOT send a partial response to a client without explicitly marking it using the 206 (Partial Content) status code. (§3.3) | MUST NOT | 3.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-3.4-1` | When combining the new response with one or more stored responses, a cache MUST update the stored response header fields using the header fields provided in the new response, as per Section 3.2. (§3.4) | MUST | 3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-3.5-1` | A shared cache MUST NOT use a cached response to a request with an Authorization header field (Section 11.6.2 of [HTTP]) to satisfy any subsequent request unless the response contains a Cache-Control field with a response directive (Section 5.2.2) that allows it to be stored by a shared cache, and the cache conforms to the requirements of that directive for that response. (§3.5) | MUST NOT | 3.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4-1` | When presented with a request, a cache MUST NOT reuse a stored response unless: (§4) | MUST NOT | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4-2` | When a stored response is used to satisfy a request without validation, a cache MUST generate an Age header field (Section 5.1), replacing any present in the response with a value equal to the stored response's current_age; see Section 4.2.3. (§4) | MUST | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4-3` | A cache MUST write through requests with methods that are unsafe (Section 9.2.1 of [HTTP]) to the origin server; i.e., a cache is not allowed to generate a reply to such a request before having forwarded the request and having received a corresponding response. (§4) | MUST | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4-4` | When more than one suitable response is stored, a cache MUST use the most recent one (as determined by the Date header field). (§4) | MUST | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4-5` | A cache without a clock (Section 5.6.7 of [HTTP]) MUST revalidate stored responses upon every use. (§4) | MUST | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4.1-1` | When a cache receives a request that can be satisfied by a stored response and that stored response contains a Vary header field (Section 12.5.5 of [HTTP]), the cache MUST NOT use that stored response without revalidation unless all the presented request header fields nominated by that Vary field value match those fields in the original request (i.e., the request that caused the cached response to be stored). (§4.1) | MUST NOT | 4.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4.2-1` | If a cache recipient's internal implementation of time has less resolution than the value of an HTTP-date, the recipient MUST internally represent a parsed Expires date as the nearest time equal to or earlier than the received value. (§4.2) | MUST | 4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4.2-2` | A cache recipient MUST NOT allow local time zones to influence the calculation or comparison of an age or expiration time. (§4.2) | MUST NOT | 4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4.2.2-1` | A cache MUST NOT use heuristics to determine freshness when an explicit expiration time is present in the stored response. (§4.2.2) | MUST NOT | 4.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4.2.3-1` | A cache MUST interpret this value relative to the time the request was initiated, not the time that the response was received. (§4.2.3) | MUST | 4.2.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4.2.4-1` | A cache MUST NOT generate a stale response if it is prohibited by an explicit in-protocol directive (e.g., by a no-cache response directive, a must-revalidate response directive, or an applicable s-maxage or proxy-revalidate response directive; see Section 5.2.2). (§4.2.4) | MUST NOT | 4.2.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4.2.4-2` | A cache MUST NOT generate a stale response unless it is disconnected or doing so is explicitly permitted by the client or origin server (e.g., by the max-stale request directive in Section 5.2.1, extension directives such as those defined in [RFC5861], or configuration in accordance with an out-of-band contract). (§4.2.4) | MUST NOT | 4.2.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4.3.1-1` | MUST send the relevant entity tags (using If-Match, If-None-Match, or If-Range) if the entity tags were provided in the stored response(s) being validated. (§4.3.1) | MUST | 4.3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4.3.2-1` | A cache MUST NOT evaluate conditional header fields that only apply to an origin server, occur in a request with semantics that cannot be satisfied with a cached response, or occur in a request with a target resource for which it has no stored responses; such preconditions are likely intended for some other (inbound) server. (§4.3.2) | MUST NOT | 4.3.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4.3.2-2` | If a stored response contains only partial content, the cache MUST NOT include its entity tag in the union unless the request is for a range that would be fully satisfied by that partial stored response. (§4.3.2) | MUST NOT | 4.3.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4.3.2-3` | If the response to the forwarded request is 304 (Not Modified) and has an ETag field value with an entity tag that is not in the client's list, the cache MUST generate a 200 (OK) response for the client by reusing its corresponding stored response, as updated by the 304 response metadata (Section 4.3.4). (§4.3.2) | MUST | 4.3.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4.3.3-1` | Instead, the cache MUST use the full response to satisfy the request. (§4.3.3) | MUST | 4.3.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4.3.4-1` | If none of the initial set contains at least one of the same strong validators, then the cache MUST NOT use the new response to update any stored responses. (§4.3.4) | MUST NOT | 4.3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4.3.4-2` | For each stored response identified, the cache MUST update its header fields with the header fields provided in the 304 (Not Modified) response, as per Section 3.2. (§4.3.4) | MUST | 4.3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4.3.5-1` | If a cache updates a stored response with the metadata provided in a HEAD response, the cache MUST use the header fields provided in the HEAD response to update the stored response (see Section 3.2). (§4.3.5) | MUST | 4.3.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4.4-1` | A cache MUST invalidate the target URI (Section 7.1 of [HTTP]) when it receives a non-error status code in response to an unsafe request method (including methods whose safety is unknown). (§4.4) | MUST | 4.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4.4-2` | However, a cache MUST NOT trigger an invalidation under these conditions if the origin (Section 4.3.1 of [HTTP]) of the URI to be invalidated differs from that of the target URI (Section 7.1 of [HTTP]). (§4.4) | MUST NOT | 4.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2-1` | A proxy, whether or not it implements a cache, MUST pass cache directives through in forwarded messages, regardless of their significance to that application, since the directives might apply to all recipients along the request/response chain. (§5.2) | MUST | 5.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.1.1-1` | A sender MUST NOT generate the quoted-string form. (§5.2.1.1) | MUST NOT | 5.2.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.1.2-1` | A sender MUST NOT generate the quoted-string form. (§5.2.1.2) | MUST NOT | 5.2.1.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.1.3-1` | A sender MUST NOT generate the quoted-string form. (§5.2.1.3) | MUST NOT | 5.2.1.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.1.5-1` | The no-store request directive indicates that a cache MUST NOT store any part of either this request or any response to it. (§5.2.1.5) | MUST NOT | 5.2.1.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.1.5-2` | "MUST NOT store" in this context means that the cache MUST NOT intentionally store the information in non-volatile storage (§5.2.1.5) | MUST NOT | 5.2.1.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.1.5-3` | MUST make a best- effort attempt to remove the information from volatile storage as promptly as possible after forwarding it. (§5.2.1.5) | MUST | 5.2.1.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.2-1` | A cache MUST obey the Cache-Control directives defined in this section. (§5.2.2) | MUST | 5.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.2.1-1` | A sender MUST NOT generate the quoted-string form. (§5.2.2.1) | MUST NOT | 5.2.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.2.2-1` | The must-revalidate response directive indicates that once the response has become stale, a cache MUST NOT reuse that response to satisfy another request until it has been successfully validated by the origin, as defined by Section 4.3. (§5.2.2.2) | MUST NOT | 5.2.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.2.2-2` | In all circumstances, a cache MUST NOT ignore the must-revalidate directive (§5.2.2.2) | MUST NOT | 5.2.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.2.2-3` | in particular, if a cache is disconnected, the cache MUST generate an error response rather than reuse the stale response. (§5.2.2.2) | MUST | 5.2.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.2.4-1` | The no-cache response directive, in its unqualified form (without an argument), indicates that the response MUST NOT be used to satisfy any other request without forwarding it for validation and receiving a successful response; see Section 4.3. (§5.2.2.4) | MUST NOT | 5.2.2.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.2.5-1` | The no-store response directive indicates that a cache MUST NOT store any part of either the immediate request or the response (§5.2.2.5) | MUST NOT | 5.2.2.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.2.5-2` | MUST NOT use the response to satisfy any other request. (§5.2.2.5) | MUST NOT | 5.2.2.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.2.5-3` | "MUST NOT store" in this context means that the cache MUST NOT intentionally store the information in non-volatile storage (§5.2.2.5) | MUST NOT | 5.2.2.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.2.5-4` | MUST make a best- effort attempt to remove the information from volatile storage as promptly as possible after forwarding it. (§5.2.2.5) | MUST | 5.2.2.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.2.6-1` | The no-transform response directive indicates that an intermediary (regardless of whether it implements a cache) MUST NOT transform the content, as defined in Section 7.7 of [HTTP]. (§5.2.2.6) | MUST NOT | 5.2.2.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.2.7-1` | The unqualified private response directive indicates that a shared cache MUST NOT store the response (i.e., the response is intended for a single user). (§5.2.2.7) | MUST NOT | 5.2.2.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.2.7-2` | If a qualified private response directive is present, with an argument that lists one or more field names, then only the listed header fields are limited to a single user: a shared cache MUST NOT store the listed header fields if they are present in the original response (§5.2.2.7) | MUST NOT | 5.2.2.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.2.8-1` | The proxy-revalidate response directive indicates that once the response has become stale, a shared cache MUST NOT reuse that response to satisfy another request until it has been successfully validated by the origin, as defined by Section 4.3. (§5.2.2.8) | MUST NOT | 5.2.2.8 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.2.10-1` | A shared cache MUST NOT reuse a stale response with s-maxage to satisfy another request until it has been successfully validated by the origin, as defined by Section 4.3. (§5.2.2.10) | MUST NOT | 5.2.2.10 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.2.10-2` | A sender MUST NOT generate the quoted-string form. (§5.2.2.10) | MUST NOT | 5.2.2.10 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.3-1` | A cache MUST ignore unrecognized cache directives. (§5.2.3) | MUST | 5.2.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.4-1` | A registration MUST include the following fields: (§5.2.4) | MUST | 5.2.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.3-1` | A cache recipient MUST interpret invalid date formats, especially the value "0", as representing a time in the past (i.e., "already expired"). (§5.3) | MUST | 5.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.3-2` | If a response includes a Cache-Control header field with the max-age directive (Section 5.2.2.1), a recipient MUST ignore the Expires header field. (§5.3) | MUST | 5.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.3-3` | Likewise, if a response includes the s-maxage directive (Section 5.2.2.10), a shared cache recipient MUST ignore the Expires header field. (§5.3) | MUST | 5.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.3-4` | An origin server without a clock (Section 5.6.7 of [HTTP]) MUST NOT generate an Expires header field unless its value represents a fixed time in the past (always expired) or its value has been associated with the resource by a system with a clock. (§5.3) | MUST NOT | 5.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4.3.1-2` | SHOULD send the Last-Modified value (using If-Modified-Since) if the request is not for a subrange, a single stored response is being validated, and that response contains a Last-Modified value. (§4.3.1) | SHOULD | 4.3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4.3.1-3` | MAY send the Last-Modified value (using If-Unmodified-Since or If- Range) if the request is for a subrange, a single stored response is being validated, and that response contains only a Last- Modified value (not an entity tag). (§4.3.1) | MAY | 4.3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-4.3.3-2` | The cache MAY store such a full response, subject to its constraints (see Section 3). (§4.3.3) | MAY | 4.3.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC9111-5.2.2.7-3` | MAY store the remainder of the response message without those header fields, subject the constraints defined in Section 3. (§5.2.2.7) | MAY | 5.2.2.7 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC9111-1.2.2-1`](#rfc9111-1.2.2-1) If a cache receives a delta-seconds value greater than the greatest integer it can represent, or if any of its subsequent calculations overflows, the cache MUST consider the value to be 2147483648 (2^31) or the greatest positive integer it can conveniently represent. (§1.2.2) | no test | no test carries this requirement id |
| [`RFC9111-3-1`](#rfc9111-3-1) A cache MUST NOT store a response to a request unless: (§3) | no test | no test carries this requirement id |
| [`RFC9111-3.1-1`](#rfc9111-3.1-1) Caches MUST include all received response header fields -- including unrecognized ones -- when storing a response; this assures that new HTTP header fields can be successfully deployed. (§3.1) | no test | no test carries this requirement id |
| [`RFC9111-3.1-2`](#rfc9111-3.1-2) Header fields that are specific to the proxy that a cache uses when forwarding a request MUST NOT be stored, unless the cache incorporates the identity of the proxy into the cache key. (§3.1) | no test | no test carries this requirement id |
| [`RFC9111-3.1-3`](#rfc9111-3.1-3) Caches MUST NOT combine trailer fields with header fields. (§3.1) | no test | no test carries this requirement id |
| [`RFC9111-3.2-1`](#rfc9111-3.2-1) When doing so, the cache MUST add each header field in the provided response to the stored response, replacing field values that are already present, with the following exceptions: (§3.2) | no test | no test carries this requirement id |
| [`RFC9111-3.3-1`](#rfc9111-3.3-1) However, a cache MUST NOT store incomplete or partial-content responses if it does not support the Range and Content-Range header fields or if it does not understand the range units used in those fields. (§3.3) | no test | no test carries this requirement id |
| [`RFC9111-3.3-2`](#rfc9111-3.3-2) A cache MUST NOT use an incomplete response to answer requests unless the response has been made complete, or the request is partial and specifies a range wholly within the incomplete response. (§3.3) | no test | no test carries this requirement id |
| [`RFC9111-3.3-3`](#rfc9111-3.3-3) A cache MUST NOT send a partial response to a client without explicitly marking it using the 206 (Partial Content) status code. (§3.3) | no test | no test carries this requirement id |
| [`RFC9111-3.4-1`](#rfc9111-3.4-1) When combining the new response with one or more stored responses, a cache MUST update the stored response header fields using the header fields provided in the new response, as per Section 3.2. (§3.4) | no test | no test carries this requirement id |
| [`RFC9111-3.5-1`](#rfc9111-3.5-1) A shared cache MUST NOT use a cached response to a request with an Authorization header field (Section 11.6.2 of [HTTP]) to satisfy any subsequent request unless the response contains a Cache-Control field with a response directive (Section 5.2.2) that allows it to be stored by a shared cache, and the cache conforms to the requirements of that directive for that response. (§3.5) | no test | no test carries this requirement id |
| [`RFC9111-4-1`](#rfc9111-4-1) When presented with a request, a cache MUST NOT reuse a stored response unless: (§4) | no test | no test carries this requirement id |
| [`RFC9111-4-2`](#rfc9111-4-2) When a stored response is used to satisfy a request without validation, a cache MUST generate an Age header field (Section 5.1), replacing any present in the response with a value equal to the stored response's current_age; see Section 4.2.3. (§4) | no test | no test carries this requirement id |
| [`RFC9111-4-3`](#rfc9111-4-3) A cache MUST write through requests with methods that are unsafe (Section 9.2.1 of [HTTP]) to the origin server; i.e., a cache is not allowed to generate a reply to such a request before having forwarded the request and having received a corresponding response. (§4) | no test | no test carries this requirement id |
| [`RFC9111-4-4`](#rfc9111-4-4) When more than one suitable response is stored, a cache MUST use the most recent one (as determined by the Date header field). (§4) | no test | no test carries this requirement id |
| [`RFC9111-4-5`](#rfc9111-4-5) A cache without a clock (Section 5.6.7 of [HTTP]) MUST revalidate stored responses upon every use. (§4) | no test | no test carries this requirement id |
| [`RFC9111-4.1-1`](#rfc9111-4.1-1) When a cache receives a request that can be satisfied by a stored response and that stored response contains a Vary header field (Section 12.5.5 of [HTTP]), the cache MUST NOT use that stored response without revalidation unless all the presented request header fields nominated by that Vary field value match those fields in the original request (i.e., the request that caused the cached response to be stored). (§4.1) | no test | no test carries this requirement id |
| [`RFC9111-4.2-1`](#rfc9111-4.2-1) If a cache recipient's internal implementation of time has less resolution than the value of an HTTP-date, the recipient MUST internally represent a parsed Expires date as the nearest time equal to or earlier than the received value. (§4.2) | no test | no test carries this requirement id |
| [`RFC9111-4.2-2`](#rfc9111-4.2-2) A cache recipient MUST NOT allow local time zones to influence the calculation or comparison of an age or expiration time. (§4.2) | no test | no test carries this requirement id |
| [`RFC9111-4.2.2-1`](#rfc9111-4.2.2-1) A cache MUST NOT use heuristics to determine freshness when an explicit expiration time is present in the stored response. (§4.2.2) | no test | no test carries this requirement id |
| [`RFC9111-4.2.3-1`](#rfc9111-4.2.3-1) A cache MUST interpret this value relative to the time the request was initiated, not the time that the response was received. (§4.2.3) | no test | no test carries this requirement id |
| [`RFC9111-4.2.4-1`](#rfc9111-4.2.4-1) A cache MUST NOT generate a stale response if it is prohibited by an explicit in-protocol directive (e.g., by a no-cache response directive, a must-revalidate response directive, or an applicable s-maxage or proxy-revalidate response directive; see Section 5.2.2). (§4.2.4) | no test | no test carries this requirement id |
| [`RFC9111-4.2.4-2`](#rfc9111-4.2.4-2) A cache MUST NOT generate a stale response unless it is disconnected or doing so is explicitly permitted by the client or origin server (e.g., by the max-stale request directive in Section 5.2.1, extension directives such as those defined in [RFC5861], or configuration in accordance with an out-of-band contract). (§4.2.4) | no test | no test carries this requirement id |
| [`RFC9111-4.3.1-1`](#rfc9111-4.3.1-1) MUST send the relevant entity tags (using If-Match, If-None-Match, or If-Range) if the entity tags were provided in the stored response(s) being validated. (§4.3.1) | no test | no test carries this requirement id |
| [`RFC9111-4.3.2-1`](#rfc9111-4.3.2-1) A cache MUST NOT evaluate conditional header fields that only apply to an origin server, occur in a request with semantics that cannot be satisfied with a cached response, or occur in a request with a target resource for which it has no stored responses; such preconditions are likely intended for some other (inbound) server. (§4.3.2) | no test | no test carries this requirement id |
| [`RFC9111-4.3.2-2`](#rfc9111-4.3.2-2) If a stored response contains only partial content, the cache MUST NOT include its entity tag in the union unless the request is for a range that would be fully satisfied by that partial stored response. (§4.3.2) | no test | no test carries this requirement id |
| [`RFC9111-4.3.2-3`](#rfc9111-4.3.2-3) If the response to the forwarded request is 304 (Not Modified) and has an ETag field value with an entity tag that is not in the client's list, the cache MUST generate a 200 (OK) response for the client by reusing its corresponding stored response, as updated by the 304 response metadata (Section 4.3.4). (§4.3.2) | no test | no test carries this requirement id |
| [`RFC9111-4.3.3-1`](#rfc9111-4.3.3-1) Instead, the cache MUST use the full response to satisfy the request. (§4.3.3) | no test | no test carries this requirement id |
| [`RFC9111-4.3.4-1`](#rfc9111-4.3.4-1) If none of the initial set contains at least one of the same strong validators, then the cache MUST NOT use the new response to update any stored responses. (§4.3.4) | no test | no test carries this requirement id |
| [`RFC9111-4.3.4-2`](#rfc9111-4.3.4-2) For each stored response identified, the cache MUST update its header fields with the header fields provided in the 304 (Not Modified) response, as per Section 3.2. (§4.3.4) | no test | no test carries this requirement id |
| [`RFC9111-4.3.5-1`](#rfc9111-4.3.5-1) If a cache updates a stored response with the metadata provided in a HEAD response, the cache MUST use the header fields provided in the HEAD response to update the stored response (see Section 3.2). (§4.3.5) | no test | no test carries this requirement id |
| [`RFC9111-4.4-1`](#rfc9111-4.4-1) A cache MUST invalidate the target URI (Section 7.1 of [HTTP]) when it receives a non-error status code in response to an unsafe request method (including methods whose safety is unknown). (§4.4) | no test | no test carries this requirement id |
| [`RFC9111-4.4-2`](#rfc9111-4.4-2) However, a cache MUST NOT trigger an invalidation under these conditions if the origin (Section 4.3.1 of [HTTP]) of the URI to be invalidated differs from that of the target URI (Section 7.1 of [HTTP]). (§4.4) | no test | no test carries this requirement id |
| [`RFC9111-5.2-1`](#rfc9111-5.2-1) A proxy, whether or not it implements a cache, MUST pass cache directives through in forwarded messages, regardless of their significance to that application, since the directives might apply to all recipients along the request/response chain. (§5.2) | no test | no test carries this requirement id |
| [`RFC9111-5.2.1.1-1`](#rfc9111-5.2.1.1-1) A sender MUST NOT generate the quoted-string form. (§5.2.1.1) | no test | no test carries this requirement id |
| [`RFC9111-5.2.1.2-1`](#rfc9111-5.2.1.2-1) A sender MUST NOT generate the quoted-string form. (§5.2.1.2) | no test | no test carries this requirement id |
| [`RFC9111-5.2.1.3-1`](#rfc9111-5.2.1.3-1) A sender MUST NOT generate the quoted-string form. (§5.2.1.3) | no test | no test carries this requirement id |
| [`RFC9111-5.2.1.5-1`](#rfc9111-5.2.1.5-1) The no-store request directive indicates that a cache MUST NOT store any part of either this request or any response to it. (§5.2.1.5) | no test | no test carries this requirement id |
| [`RFC9111-5.2.1.5-2`](#rfc9111-5.2.1.5-2) "MUST NOT store" in this context means that the cache MUST NOT intentionally store the information in non-volatile storage (§5.2.1.5) | no test | no test carries this requirement id |
| [`RFC9111-5.2.1.5-3`](#rfc9111-5.2.1.5-3) MUST make a best- effort attempt to remove the information from volatile storage as promptly as possible after forwarding it. (§5.2.1.5) | no test | no test carries this requirement id |
| [`RFC9111-5.2.2-1`](#rfc9111-5.2.2-1) A cache MUST obey the Cache-Control directives defined in this section. (§5.2.2) | no test | no test carries this requirement id |
| [`RFC9111-5.2.2.1-1`](#rfc9111-5.2.2.1-1) A sender MUST NOT generate the quoted-string form. (§5.2.2.1) | no test | no test carries this requirement id |
| [`RFC9111-5.2.2.2-1`](#rfc9111-5.2.2.2-1) The must-revalidate response directive indicates that once the response has become stale, a cache MUST NOT reuse that response to satisfy another request until it has been successfully validated by the origin, as defined by Section 4.3. (§5.2.2.2) | no test | no test carries this requirement id |
| [`RFC9111-5.2.2.2-2`](#rfc9111-5.2.2.2-2) In all circumstances, a cache MUST NOT ignore the must-revalidate directive (§5.2.2.2) | no test | no test carries this requirement id |
| [`RFC9111-5.2.2.2-3`](#rfc9111-5.2.2.2-3) in particular, if a cache is disconnected, the cache MUST generate an error response rather than reuse the stale response. (§5.2.2.2) | no test | no test carries this requirement id |
| [`RFC9111-5.2.2.4-1`](#rfc9111-5.2.2.4-1) The no-cache response directive, in its unqualified form (without an argument), indicates that the response MUST NOT be used to satisfy any other request without forwarding it for validation and receiving a successful response; see Section 4.3. (§5.2.2.4) | no test | no test carries this requirement id |
| [`RFC9111-5.2.2.5-1`](#rfc9111-5.2.2.5-1) The no-store response directive indicates that a cache MUST NOT store any part of either the immediate request or the response (§5.2.2.5) | no test | no test carries this requirement id |
| [`RFC9111-5.2.2.5-2`](#rfc9111-5.2.2.5-2) MUST NOT use the response to satisfy any other request. (§5.2.2.5) | no test | no test carries this requirement id |
| [`RFC9111-5.2.2.5-3`](#rfc9111-5.2.2.5-3) "MUST NOT store" in this context means that the cache MUST NOT intentionally store the information in non-volatile storage (§5.2.2.5) | no test | no test carries this requirement id |
| [`RFC9111-5.2.2.5-4`](#rfc9111-5.2.2.5-4) MUST make a best- effort attempt to remove the information from volatile storage as promptly as possible after forwarding it. (§5.2.2.5) | no test | no test carries this requirement id |
| [`RFC9111-5.2.2.6-1`](#rfc9111-5.2.2.6-1) The no-transform response directive indicates that an intermediary (regardless of whether it implements a cache) MUST NOT transform the content, as defined in Section 7.7 of [HTTP]. (§5.2.2.6) | no test | no test carries this requirement id |
| [`RFC9111-5.2.2.7-1`](#rfc9111-5.2.2.7-1) The unqualified private response directive indicates that a shared cache MUST NOT store the response (i.e., the response is intended for a single user). (§5.2.2.7) | no test | no test carries this requirement id |
| [`RFC9111-5.2.2.7-2`](#rfc9111-5.2.2.7-2) If a qualified private response directive is present, with an argument that lists one or more field names, then only the listed header fields are limited to a single user: a shared cache MUST NOT store the listed header fields if they are present in the original response (§5.2.2.7) | no test | no test carries this requirement id |
| [`RFC9111-5.2.2.8-1`](#rfc9111-5.2.2.8-1) The proxy-revalidate response directive indicates that once the response has become stale, a shared cache MUST NOT reuse that response to satisfy another request until it has been successfully validated by the origin, as defined by Section 4.3. (§5.2.2.8) | no test | no test carries this requirement id |
| [`RFC9111-5.2.2.10-1`](#rfc9111-5.2.2.10-1) A shared cache MUST NOT reuse a stale response with s-maxage to satisfy another request until it has been successfully validated by the origin, as defined by Section 4.3. (§5.2.2.10) | no test | no test carries this requirement id |
| [`RFC9111-5.2.2.10-2`](#rfc9111-5.2.2.10-2) A sender MUST NOT generate the quoted-string form. (§5.2.2.10) | no test | no test carries this requirement id |
| [`RFC9111-5.2.3-1`](#rfc9111-5.2.3-1) A cache MUST ignore unrecognized cache directives. (§5.2.3) | no test | no test carries this requirement id |
| [`RFC9111-5.2.4-1`](#rfc9111-5.2.4-1) A registration MUST include the following fields: (§5.2.4) | no test | no test carries this requirement id |
| [`RFC9111-5.3-1`](#rfc9111-5.3-1) A cache recipient MUST interpret invalid date formats, especially the value "0", as representing a time in the past (i.e., "already expired"). (§5.3) | no test | no test carries this requirement id |
| [`RFC9111-5.3-2`](#rfc9111-5.3-2) If a response includes a Cache-Control header field with the max-age directive (Section 5.2.2.1), a recipient MUST ignore the Expires header field. (§5.3) | no test | no test carries this requirement id |
| [`RFC9111-5.3-3`](#rfc9111-5.3-3) Likewise, if a response includes the s-maxage directive (Section 5.2.2.10), a shared cache recipient MUST ignore the Expires header field. (§5.3) | no test | no test carries this requirement id |
| [`RFC9111-5.3-4`](#rfc9111-5.3-4) An origin server without a clock (Section 5.6.7 of [HTTP]) MUST NOT generate an Expires header field unless its value represents a fixed time in the past (always expired) or its value has been associated with the resource by a system with a clock. (§5.3) | no test | no test carries this requirement id |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC9111-1.2.2-1`](#rfc9111-1.2.2-1)

If a cache receives a delta-seconds value greater than the greatest integer it can represent, or if any of its subsequent calculations overflows, the cache MUST consider the value to be 2147483648 (2^31) or the greatest positive integer it can conveniently represent. (§1.2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-1.2.2-1, so there is no linked test.

### [`RFC9111-3-1`](#rfc9111-3-1)

A cache MUST NOT store a response to a request unless: (§3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-3-1, so there is no linked test.

### [`RFC9111-3.1-1`](#rfc9111-3.1-1)

Caches MUST include all received response header fields -- including unrecognized ones -- when storing a response; this assures that new HTTP header fields can be successfully deployed. (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-3.1-1, so there is no linked test.

### [`RFC9111-3.1-2`](#rfc9111-3.1-2)

Header fields that are specific to the proxy that a cache uses when forwarding a request MUST NOT be stored, unless the cache incorporates the identity of the proxy into the cache key. (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-3.1-2, so there is no linked test.

### [`RFC9111-3.1-3`](#rfc9111-3.1-3)

Caches MUST NOT combine trailer fields with header fields. (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-3.1-3, so there is no linked test.

### [`RFC9111-3.2-1`](#rfc9111-3.2-1)

When doing so, the cache MUST add each header field in the provided response to the stored response, replacing field values that are already present, with the following exceptions: (§3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-3.2-1, so there is no linked test.

### [`RFC9111-3.3-1`](#rfc9111-3.3-1)

However, a cache MUST NOT store incomplete or partial-content responses if it does not support the Range and Content-Range header fields or if it does not understand the range units used in those fields. (§3.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-3.3-1, so there is no linked test.

### [`RFC9111-3.3-2`](#rfc9111-3.3-2)

A cache MUST NOT use an incomplete response to answer requests unless the response has been made complete, or the request is partial and specifies a range wholly within the incomplete response. (§3.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-3.3-2, so there is no linked test.

### [`RFC9111-3.3-3`](#rfc9111-3.3-3)

A cache MUST NOT send a partial response to a client without explicitly marking it using the 206 (Partial Content) status code. (§3.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-3.3-3, so there is no linked test.

### [`RFC9111-3.4-1`](#rfc9111-3.4-1)

When combining the new response with one or more stored responses, a cache MUST update the stored response header fields using the header fields provided in the new response, as per Section 3.2. (§3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-3.4-1, so there is no linked test.

### [`RFC9111-3.5-1`](#rfc9111-3.5-1)

A shared cache MUST NOT use a cached response to a request with an Authorization header field (Section 11.6.2 of [HTTP]) to satisfy any subsequent request unless the response contains a Cache-Control field with a response directive (Section 5.2.2) that allows it to be stored by a shared cache, and the cache conforms to the requirements of that directive for that response. (§3.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-3.5-1, so there is no linked test.

### [`RFC9111-4-1`](#rfc9111-4-1)

When presented with a request, a cache MUST NOT reuse a stored response unless: (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-4-1, so there is no linked test.

### [`RFC9111-4-2`](#rfc9111-4-2)

When a stored response is used to satisfy a request without validation, a cache MUST generate an Age header field (Section 5.1), replacing any present in the response with a value equal to the stored response's current_age; see Section 4.2.3. (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-4-2, so there is no linked test.

### [`RFC9111-4-3`](#rfc9111-4-3)

A cache MUST write through requests with methods that are unsafe (Section 9.2.1 of [HTTP]) to the origin server; i.e., a cache is not allowed to generate a reply to such a request before having forwarded the request and having received a corresponding response. (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-4-3, so there is no linked test.

### [`RFC9111-4-4`](#rfc9111-4-4)

When more than one suitable response is stored, a cache MUST use the most recent one (as determined by the Date header field). (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-4-4, so there is no linked test.

### [`RFC9111-4-5`](#rfc9111-4-5)

A cache without a clock (Section 5.6.7 of [HTTP]) MUST revalidate stored responses upon every use. (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-4-5, so there is no linked test.

### [`RFC9111-4.1-1`](#rfc9111-4.1-1)

When a cache receives a request that can be satisfied by a stored response and that stored response contains a Vary header field (Section 12.5.5 of [HTTP]), the cache MUST NOT use that stored response without revalidation unless all the presented request header fields nominated by that Vary field value match those fields in the original request (i.e., the request that caused the cached response to be stored). (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-4.1-1, so there is no linked test.

### [`RFC9111-4.2-1`](#rfc9111-4.2-1)

If a cache recipient's internal implementation of time has less resolution than the value of an HTTP-date, the recipient MUST internally represent a parsed Expires date as the nearest time equal to or earlier than the received value. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-4.2-1, so there is no linked test.

### [`RFC9111-4.2-2`](#rfc9111-4.2-2)

A cache recipient MUST NOT allow local time zones to influence the calculation or comparison of an age or expiration time. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-4.2-2, so there is no linked test.

### [`RFC9111-4.2.2-1`](#rfc9111-4.2.2-1)

A cache MUST NOT use heuristics to determine freshness when an explicit expiration time is present in the stored response. (§4.2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-4.2.2-1, so there is no linked test.

### [`RFC9111-4.2.3-1`](#rfc9111-4.2.3-1)

A cache MUST interpret this value relative to the time the request was initiated, not the time that the response was received. (§4.2.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-4.2.3-1, so there is no linked test.

### [`RFC9111-4.2.4-1`](#rfc9111-4.2.4-1)

A cache MUST NOT generate a stale response if it is prohibited by an explicit in-protocol directive (e.g., by a no-cache response directive, a must-revalidate response directive, or an applicable s-maxage or proxy-revalidate response directive; see Section 5.2.2). (§4.2.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-4.2.4-1, so there is no linked test.

### [`RFC9111-4.2.4-2`](#rfc9111-4.2.4-2)

A cache MUST NOT generate a stale response unless it is disconnected or doing so is explicitly permitted by the client or origin server (e.g., by the max-stale request directive in Section 5.2.1, extension directives such as those defined in [RFC5861], or configuration in accordance with an out-of-band contract). (§4.2.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-4.2.4-2, so there is no linked test.

### [`RFC9111-4.3.1-1`](#rfc9111-4.3.1-1)

MUST send the relevant entity tags (using If-Match, If-None-Match, or If-Range) if the entity tags were provided in the stored response(s) being validated. (§4.3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-4.3.1-1, so there is no linked test.

### [`RFC9111-4.3.2-1`](#rfc9111-4.3.2-1)

A cache MUST NOT evaluate conditional header fields that only apply to an origin server, occur in a request with semantics that cannot be satisfied with a cached response, or occur in a request with a target resource for which it has no stored responses; such preconditions are likely intended for some other (inbound) server. (§4.3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-4.3.2-1, so there is no linked test.

### [`RFC9111-4.3.2-2`](#rfc9111-4.3.2-2)

If a stored response contains only partial content, the cache MUST NOT include its entity tag in the union unless the request is for a range that would be fully satisfied by that partial stored response. (§4.3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-4.3.2-2, so there is no linked test.

### [`RFC9111-4.3.2-3`](#rfc9111-4.3.2-3)

If the response to the forwarded request is 304 (Not Modified) and has an ETag field value with an entity tag that is not in the client's list, the cache MUST generate a 200 (OK) response for the client by reusing its corresponding stored response, as updated by the 304 response metadata (Section 4.3.4). (§4.3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-4.3.2-3, so there is no linked test.

### [`RFC9111-4.3.3-1`](#rfc9111-4.3.3-1)

Instead, the cache MUST use the full response to satisfy the request. (§4.3.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-4.3.3-1, so there is no linked test.

### [`RFC9111-4.3.4-1`](#rfc9111-4.3.4-1)

If none of the initial set contains at least one of the same strong validators, then the cache MUST NOT use the new response to update any stored responses. (§4.3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-4.3.4-1, so there is no linked test.

### [`RFC9111-4.3.4-2`](#rfc9111-4.3.4-2)

For each stored response identified, the cache MUST update its header fields with the header fields provided in the 304 (Not Modified) response, as per Section 3.2. (§4.3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-4.3.4-2, so there is no linked test.

### [`RFC9111-4.3.5-1`](#rfc9111-4.3.5-1)

If a cache updates a stored response with the metadata provided in a HEAD response, the cache MUST use the header fields provided in the HEAD response to update the stored response (see Section 3.2). (§4.3.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-4.3.5-1, so there is no linked test.

### [`RFC9111-4.4-1`](#rfc9111-4.4-1)

A cache MUST invalidate the target URI (Section 7.1 of [HTTP]) when it receives a non-error status code in response to an unsafe request method (including methods whose safety is unknown). (§4.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-4.4-1, so there is no linked test.

### [`RFC9111-4.4-2`](#rfc9111-4.4-2)

However, a cache MUST NOT trigger an invalidation under these conditions if the origin (Section 4.3.1 of [HTTP]) of the URI to be invalidated differs from that of the target URI (Section 7.1 of [HTTP]). (§4.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-4.4-2, so there is no linked test.

### [`RFC9111-5.2-1`](#rfc9111-5.2-1)

A proxy, whether or not it implements a cache, MUST pass cache directives through in forwarded messages, regardless of their significance to that application, since the directives might apply to all recipients along the request/response chain. (§5.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2-1, so there is no linked test.

### [`RFC9111-5.2.1.1-1`](#rfc9111-5.2.1.1-1)

A sender MUST NOT generate the quoted-string form. (§5.2.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.1.1-1, so there is no linked test.

### [`RFC9111-5.2.1.2-1`](#rfc9111-5.2.1.2-1)

A sender MUST NOT generate the quoted-string form. (§5.2.1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.1.2-1, so there is no linked test.

### [`RFC9111-5.2.1.3-1`](#rfc9111-5.2.1.3-1)

A sender MUST NOT generate the quoted-string form. (§5.2.1.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.1.3-1, so there is no linked test.

### [`RFC9111-5.2.1.5-1`](#rfc9111-5.2.1.5-1)

The no-store request directive indicates that a cache MUST NOT store any part of either this request or any response to it. (§5.2.1.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.1.5-1, so there is no linked test.

### [`RFC9111-5.2.1.5-2`](#rfc9111-5.2.1.5-2)

"MUST NOT store" in this context means that the cache MUST NOT intentionally store the information in non-volatile storage (§5.2.1.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.1.5-2, so there is no linked test.

### [`RFC9111-5.2.1.5-3`](#rfc9111-5.2.1.5-3)

MUST make a best- effort attempt to remove the information from volatile storage as promptly as possible after forwarding it. (§5.2.1.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.1.5-3, so there is no linked test.

### [`RFC9111-5.2.2-1`](#rfc9111-5.2.2-1)

A cache MUST obey the Cache-Control directives defined in this section. (§5.2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.2-1, so there is no linked test.

### [`RFC9111-5.2.2.1-1`](#rfc9111-5.2.2.1-1)

A sender MUST NOT generate the quoted-string form. (§5.2.2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.2.1-1, so there is no linked test.

### [`RFC9111-5.2.2.2-1`](#rfc9111-5.2.2.2-1)

The must-revalidate response directive indicates that once the response has become stale, a cache MUST NOT reuse that response to satisfy another request until it has been successfully validated by the origin, as defined by Section 4.3. (§5.2.2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.2.2-1, so there is no linked test.

### [`RFC9111-5.2.2.2-2`](#rfc9111-5.2.2.2-2)

In all circumstances, a cache MUST NOT ignore the must-revalidate directive (§5.2.2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.2.2-2, so there is no linked test.

### [`RFC9111-5.2.2.2-3`](#rfc9111-5.2.2.2-3)

in particular, if a cache is disconnected, the cache MUST generate an error response rather than reuse the stale response. (§5.2.2.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.2.2-3, so there is no linked test.

### [`RFC9111-5.2.2.4-1`](#rfc9111-5.2.2.4-1)

The no-cache response directive, in its unqualified form (without an argument), indicates that the response MUST NOT be used to satisfy any other request without forwarding it for validation and receiving a successful response; see Section 4.3. (§5.2.2.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.2.4-1, so there is no linked test.

### [`RFC9111-5.2.2.5-1`](#rfc9111-5.2.2.5-1)

The no-store response directive indicates that a cache MUST NOT store any part of either the immediate request or the response (§5.2.2.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.2.5-1, so there is no linked test.

### [`RFC9111-5.2.2.5-2`](#rfc9111-5.2.2.5-2)

MUST NOT use the response to satisfy any other request. (§5.2.2.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.2.5-2, so there is no linked test.

### [`RFC9111-5.2.2.5-3`](#rfc9111-5.2.2.5-3)

"MUST NOT store" in this context means that the cache MUST NOT intentionally store the information in non-volatile storage (§5.2.2.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.2.5-3, so there is no linked test.

### [`RFC9111-5.2.2.5-4`](#rfc9111-5.2.2.5-4)

MUST make a best- effort attempt to remove the information from volatile storage as promptly as possible after forwarding it. (§5.2.2.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.2.5-4, so there is no linked test.

### [`RFC9111-5.2.2.6-1`](#rfc9111-5.2.2.6-1)

The no-transform response directive indicates that an intermediary (regardless of whether it implements a cache) MUST NOT transform the content, as defined in Section 7.7 of [HTTP]. (§5.2.2.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.2.6-1, so there is no linked test.

### [`RFC9111-5.2.2.7-1`](#rfc9111-5.2.2.7-1)

The unqualified private response directive indicates that a shared cache MUST NOT store the response (i.e., the response is intended for a single user). (§5.2.2.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.2.7-1, so there is no linked test.

### [`RFC9111-5.2.2.7-2`](#rfc9111-5.2.2.7-2)

If a qualified private response directive is present, with an argument that lists one or more field names, then only the listed header fields are limited to a single user: a shared cache MUST NOT store the listed header fields if they are present in the original response (§5.2.2.7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.2.7-2, so there is no linked test.

### [`RFC9111-5.2.2.8-1`](#rfc9111-5.2.2.8-1)

The proxy-revalidate response directive indicates that once the response has become stale, a shared cache MUST NOT reuse that response to satisfy another request until it has been successfully validated by the origin, as defined by Section 4.3. (§5.2.2.8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.2.8-1, so there is no linked test.

### [`RFC9111-5.2.2.10-1`](#rfc9111-5.2.2.10-1)

A shared cache MUST NOT reuse a stale response with s-maxage to satisfy another request until it has been successfully validated by the origin, as defined by Section 4.3. (§5.2.2.10)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.2.10-1, so there is no linked test.

### [`RFC9111-5.2.2.10-2`](#rfc9111-5.2.2.10-2)

A sender MUST NOT generate the quoted-string form. (§5.2.2.10)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.2.10-2, so there is no linked test.

### [`RFC9111-5.2.3-1`](#rfc9111-5.2.3-1)

A cache MUST ignore unrecognized cache directives. (§5.2.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.3-1, so there is no linked test.

### [`RFC9111-5.2.4-1`](#rfc9111-5.2.4-1)

A registration MUST include the following fields: (§5.2.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.2.4-1, so there is no linked test.

### [`RFC9111-5.3-1`](#rfc9111-5.3-1)

A cache recipient MUST interpret invalid date formats, especially the value "0", as representing a time in the past (i.e., "already expired"). (§5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.3-1, so there is no linked test.

### [`RFC9111-5.3-2`](#rfc9111-5.3-2)

If a response includes a Cache-Control header field with the max-age directive (Section 5.2.2.1), a recipient MUST ignore the Expires header field. (§5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.3-2, so there is no linked test.

### [`RFC9111-5.3-3`](#rfc9111-5.3-3)

Likewise, if a response includes the s-maxage directive (Section 5.2.2.10), a shared cache recipient MUST ignore the Expires header field. (§5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.3-3, so there is no linked test.

### [`RFC9111-5.3-4`](#rfc9111-5.3-4)

An origin server without a clock (Section 5.6.7 of [HTTP]) MUST NOT generate an Expires header field unless its value represents a fixed time in the past (always expired) or its value has been associated with the resource by a system with a clock. (§5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC9111-5.3-4, so there is no linked test.

## Requirement list review

No requirement list review is recorded for RFC 9111, so there is no recorded check of its requirements against the original RFC, sentence by sentence.

## Superseded

No document obsoletes RFC 9111, so its obligations are stated where they were written.
