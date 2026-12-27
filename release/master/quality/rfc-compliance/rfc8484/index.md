# RFC 8484 - DNS Queries over HTTPS (DoH)

DNS Queries over HTTPS (DoH). Every requirement listed for RFC 8484, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 6 | of 16 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 4 | of 16 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 16 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 16 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 14 | 14 of 18 tests linked to requirements, 4 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 5 | of 16 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 16 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 1 | of 16 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 16 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 16 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 16 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 16 | of 27 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 16 mandatory requirements: they add up to 16. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | DNS Queries over HTTPS (DoH) |
| Automatic checks | Included |
| Requirements | 27 |
| Mandatory requirements (MUST level) | 16 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 5 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 18 |
| Tests linked to requirements | 18 |
| Recorded audit verdicts | 1 |
| Fault test records | 14 |
| Summary | `standards/rfc/short/rfc8484.md` |
| Requirement table | `standards/rfc/requirements/rfc8484.md` |
| RFC text | `standards/rfc/full/rfc8484.txt` |

## Automatic checks

Included in automatic checks: DNS Queries over HTTPS / DoH (RFC 8484): ze is a DoH server and a DNS client that speaks no DoH (the dnsresolver forwarder, UDP and TCP upstream, and the resolve/dns stub, UDP). 5 MET (POST+GET, process application/dns-message, media type, base64url dns var, no padding) + 4 single-polarity positive (https-only, freshness<=smallest-TTL, ignore EDNS UDP size, POST body used directly) + 6 gaps (NODATA freshness not capped at SOA MINIMUM; four DoH client MUSTs binding ze's DNS clients, which implement no DoH; the other-media-type rule, which holds by construction with no test) + 1 not-applicable (4.1-1 binds the authors of future media-type specifications)

## Published support status

**Area:** DNS Queries over HTTPS (DoH)

**Test verification:** 10 of 16 MUST proven

**Evidence:** unit 10

**Unmet:** RFC8484-3-1, RFC8484-4.1-3, RFC8484-5.1-3, RFC8484-5.3-1, RFC8484-5.4-2


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 6 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 10 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **16** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (6):** [`RFC8484-4.1-2`](#rfc8484-4.1-2), [`RFC8484-4.2-1`](#rfc8484-4.2-1), [`RFC8484-5.1-2`](#rfc8484-5.1-2), [`RFC8484-5.4-1`](#rfc8484-5.4-1), [`RFC8484-6-2`](#rfc8484-6-2), [`RFC8484-6-3`](#rfc8484-6-3)

**Annotated (including scoped evidence) (10):** [`RFC8484-3-1`](#rfc8484-3-1), [`RFC8484-4.1-1`](#rfc8484-4.1-1), [`RFC8484-4.1-3`](#rfc8484-4.1-3), [`RFC8484-5-1`](#rfc8484-5-1), [`RFC8484-5.1-1`](#rfc8484-5.1-1), [`RFC8484-5.1-3`](#rfc8484-5.1-3), [`RFC8484-5.3-1`](#rfc8484-5.3-1), [`RFC8484-5.4-2`](#rfc8484-5.4-2), [`RFC8484-6-1`](#rfc8484-6-1), [`RFC8484-6-4`](#rfc8484-6-4)

## Figures

- **MUST bar**: Ze verified 10, Not built 5
- **Overview bar**: Ze MUST verified 10, Not owed 1, Not assessed 11, Not built 5

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 16 |
| MUST rows kept (the MUST bar) | 15 |
| Ze verified | 10 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 5 |
| MUST rows not owed | 1 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 1 |
| SHOULD / MAY rows | 11 |
| SHOULD verified | 0 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 11 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc8484.json](../../../../../data/rfc/rfc8484.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC8484-3-1` | A DoH client MUST NOT use a different URI simply because it was discovered outside of the client's configuration (such as through HTTP/2 server push) or because a server offers an unsolicited response that appears to be a valid answer to a DNS query. (§3) | MUST NOT | 3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze is a DNS client that implements no DoH: the dnsresolver forwarder sends its upstream queries over plain UDP and TCP only (exchange in internal/plugins/dnsresolver/forward.go) and the stub resolver queries over UDP (internal/component/resolve/dns/resolver.go), and ze's only DoH code is the server (bindDoH in internal/core/dnsserver/secure.go); no owner decision declines a DoH client, so no ze client selects a DoH URI |
| `RFC8484-4.1-1` | Future specifications for new media types for DoH MUST define the variables used for URI Template processing with this protocol. (§4.1) | MUST | 4.1 | **positive:** no positive test. **negative:** no negative test. **{not-applicable}:** "Future specifications for new media types for DoH MUST define the variables used for URI Template processing with this protocol."; binds future specifications for new media types for DoH; ze writes no specification and defines no DoH media type: its DoH server serves only application/dns-message (dohContentType in internal/core/dnsserver/secure.go) |
| `RFC8484-4.1-2` | DoH servers MUST implement both the POST and GET methods (§4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestDoHListener`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L126). **negative:** `unit/verify` [`TestDoHMethodNotAllowed`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L233) |
| `RFC8484-4.1-3` | Irrespective of the value of the Accept request header field, the client MUST be prepared to process "application/dns-message" (as described in Section 6) responses (§4.1) | MUST | 4.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze is a DNS client that implements no DoH: the dnsresolver forwarder sends its upstream queries over plain UDP and TCP only (exchange in internal/plugins/dnsresolver/forward.go) and the stub resolver queries over UDP (internal/component/resolve/dns/resolver.go), and ze's only DoH code is the server (bindDoH in internal/core/dnsserver/secure.go); no owner decision declines a DoH client, so no ze client processes an application/dns-message response |
| `RFC8484-4.2-1` | A DoH server MUST be able to process "application/dns-message" request messages (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestDoHListener`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L143). **negative:** `unit/verify` [`TestDoHRejectsWrongContentType`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L490) |
| `RFC8484-5-1` | This protocol MUST be used with the https URI scheme (§5) | MUST | 5 | **positive:** `unit/verify` [`TestDoHListener`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L127). **negative:** no negative test. **{single-polarity}:** DoH is bound only on a TLS listener and a code guard refuses to start a secure listener without certificate material, so ze serves DoH exclusively over TLS with no cleartext-request rejection to test as a negative (internal/core/dnsserver/secure.go:341, :92-97) |
| `RFC8484-5.1-1` | The assigned freshness lifetime of a DoH HTTP response MUST be less than or equal to the smallest TTL in the Answer section of the DNS response (§5.1) | MUST | 5.1 | **positive:** `unit/verify` [`TestDoHCacheControlMatchesSmallestTTL`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L552). **negative:** no negative test. **{single-polarity}:** the handler sets Cache-Control max-age to exactly the smallest Answer-section TTL, so the assigned freshness equals (hence never exceeds) that minimum (internal/core/dnsserver/secure.go dohHandler, dohFreshness, minAnswerTTL) |
| `RFC8484-5.1-2` | If the DNS response has no records in the Answer section, and the DNS response has an SOA record in the Authority section, the response freshness lifetime MUST NOT be greater than the MINIMUM field from that SOA record (see [RFC2308]). (§5.1) | MUST NOT | 5.1 | **positive:** `unit/verify` [`TestDoHNegativeFreshnessCappedBySOAMinimum`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc8484_negative_freshness_test.go#L53). **negative:** `unit/verify` [`TestDoHAnswerFreshnessIgnoresSOAMinimum`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc8484_negative_freshness_test.go#L86) |
| `RFC8484-5.1-3` | DoH clients MUST account for the Age response header field's value [RFC7234] when calculating the DNS TTL of a response. (§5.1) | MUST | 5.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze is a DNS client that implements no DoH: the dnsresolver forwarder sends its upstream queries over plain UDP and TCP only (exchange in internal/plugins/dnsresolver/forward.go) and the stub resolver queries over UDP (internal/component/resolve/dns/resolver.go), and ze's only DoH code is the server (bindDoH in internal/core/dnsserver/secure.go); no owner decision declines a DoH client, so no ze client computes a DNS TTL from an Age header |
| `RFC8484-5.3-1` | Before using DoH response data for DNS resolution, the client MUST establish that the HTTP request URI can be used for the DoH query (§5.3) | MUST | 5.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze is a DNS client that implements no DoH: the dnsresolver forwarder sends its upstream queries over plain UDP and TCP only (exchange in internal/plugins/dnsresolver/forward.go) and the stub resolver queries over UDP (internal/component/resolve/dns/resolver.go), and ze's only DoH code is the server (bindDoH in internal/core/dnsserver/secure.go); no owner decision declines a DoH client, so no ze client validates a DoH request URI before using its response |
| `RFC8484-5.4-1` | DoH clients and DoH servers MUST support the "application/dns-message" media type (§5.4) | MUST | 5.4 | **positive:** `unit/verify` [`TestDoHListener`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L156). **negative:** `unit/verify` [`TestDoHRejectsWrongContentType`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L491) |
| `RFC8484-5.4-2` | Those media types MUST be flexible enough to express every DNS query that would normally be sent in DNS over UDP (including queries and responses that use DNS extensions, but not those that require multiple responses). (§5.4) | MUST | 5.4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** DoH media types other than application/dns-message are wanted after the first release (owner ruling 2026-11-20) and are not built today: ze's DoH server uses only application/dns-message (dohContentType in internal/core/dnsserver/secure.go), internal/core/dnsserver/secure.go::dohRequestBody answers a POST whose Content-Type is any other media type with 415 Unsupported Media Type, and internal/core/dnsserver/secure.go::Manager.dohHandler writes every response as application/dns-message, so no other media type exists to carry this obligation and no test is tagged to this row |
| `RFC8484-6-1` | DoH servers using this media type MUST ignore the value given for the EDNS UDP payload size in DNS requests (§6) | MUST | 6 | **positive:** `unit/verify` [`TestDoHIgnoresEDNSUDPSize`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L577). **negative:** no negative test. **{single-polarity}:** the handler packs the full reply and writes it over HTTP framing, never consulting the request's EDNS UDP payload size and never UDP-truncating, so the size is ignored by construction (internal/core/dnsserver/secure.go:410-422) |
| `RFC8484-6-2` | When using the GET method, the data payload for this media type MUST be encoded with base64url [RFC4648] and then provided as a variable named "dns" to the URI Template expansion. (§6) | MUST | 6 | **positive:** `unit/verify` [`TestDoHListener`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L160). **positive:** `unit/verify` [`TestRFC8484GetPayloadIsBase64URLInTheDNSVariable`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc8484_get_base64url_test.go#L46). **negative:** `unit/verify` [`TestDoHGetRejectsBadDNSParam`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L504). **negative:** `unit/verify` [`TestRFC8484GetPayloadIsBase64URLInTheDNSVariable`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc8484_get_base64url_test.go#L47) |
| `RFC8484-6-3` | Padding characters for base64url MUST NOT be included (§6) | MUST NOT | 6 | **positive:** `unit/verify` [`TestDoHListener`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L161). **negative:** `unit/verify` [`TestDoHGetRejectsPaddedDNSParam`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L531) |
| `RFC8484-6-4` | When using the POST method, the data payload for this media type MUST NOT be encoded and is used directly as the HTTP message body (§6) | MUST NOT | 6 | **positive:** `unit/verify` [`TestDoHListener`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L144). **negative:** no negative test. **{single-polarity}:** the POST branch reads the body raw and the handler unpacks it directly as the wire DNS message with no decoding step, so the only meaningful assertion is that the raw body is used directly (internal/core/dnsserver/secure.go:451, :396) |
| `RFC8484-4.1-4` | The DoH client SHOULD include an HTTP Accept request header field to indicate what type of content can be understood in response (§4.1) | SHOULD | 4.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8484-4.1-5` | DoH clients using media formats that include the ID field from the DNS message header, such as "application/dns-message", SHOULD use a DNS ID of 0 in every DNS request (§4.1) | SHOULD | 4.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8484-5.1-4` | In particular, DoH servers SHOULD assign an explicit HTTP freshness lifetime (see Section 4.2 of [RFC7234]) so that the DoH client is more likely to use fresh DNS data. (§5.1) | SHOULD | 5.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8484-5.1-5` | A freshness lifetime equal to the smallest TTL in the Answer section is RECOMMENDED (§5.1) | RECOMMENDED | 5.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8484-5.2-1` | HTTP/2 [RFC7540] is the minimum RECOMMENDED version of HTTP for use with DoH. (§5.2) | RECOMMENDED | 5.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC8484-8.2-1` | HTTP cookies SHOULD NOT be accepted by DOH clients unless they are explicitly required by a use case. (§8.2) | SHOULD NOT | 8.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC8484-10-1` | To mitigate the possibility of deadlock, the authentication given DoH servers SHOULD NOT rely on DNS-based references to external resources in the TLS handshake. (§10) | SHOULD NOT | 10 | **positive:** no positive test. **negative:** no negative test |
| `RFC8484-3-2` | DoH servers MAY support more than one URI Template (§3) | MAY | 3 | **positive:** no positive test. **negative:** no negative test |
| `RFC8484-4.1-6` | MAY also process other DNS- related media types it receives. (§4.1) | MAY | 4.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC8484-5.4-3` | Other media types MAY be used as defined by HTTP Content Negotiation (§5.4) | MAY | 5.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC8484-6-5` | DoH clients using this media type MAY have one or more Extension Mechanisms for DNS (EDNS) options [RFC6891] in the request. (§6) | MAY | 6 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC8484-3-1`](#rfc8484-3-1) A DoH client MUST NOT use a different URI simply because it was discovered outside of the client's configuration (such as through HTTP/2 server push) or because a server offers an unsolicited response that appears to be a valid answer to a DNS query. (§3) | {gap}, no test | ze is a DNS client that implements no DoH: the dnsresolver forwarder sends its upstream queries over plain UDP and TCP only (exchange in internal/plugins/dnsresolver/forward.go) and the stub resolver queries over UDP (internal/component/resolve/dns/resolver.go), and ze's only DoH code is the server (bindDoH in internal/core/dnsserver/secure.go); no owner decision declines a DoH client, so no ze client selects a DoH URI |
| [`RFC8484-4.1-1`](#rfc8484-4.1-1) Future specifications for new media types for DoH MUST define the variables used for URI Template processing with this protocol. (§4.1) | no test | no test carries this requirement id; annotated {not-applicable}: "Future specifications for new media types for DoH MUST define the variables used for URI Template processing with this protocol."; binds future specifications for new media types for DoH; ze writes no specification and defines no DoH media type: its DoH server serves only application/dns-message (dohContentType in internal/core/dnsserver/secure.go) |
| [`RFC8484-4.1-3`](#rfc8484-4.1-3) Irrespective of the value of the Accept request header field, the client MUST be prepared to process "application/dns-message" (as described in Section 6) responses (§4.1) | {gap}, no test | ze is a DNS client that implements no DoH: the dnsresolver forwarder sends its upstream queries over plain UDP and TCP only (exchange in internal/plugins/dnsresolver/forward.go) and the stub resolver queries over UDP (internal/component/resolve/dns/resolver.go), and ze's only DoH code is the server (bindDoH in internal/core/dnsserver/secure.go); no owner decision declines a DoH client, so no ze client processes an application/dns-message response |
| [`RFC8484-5.1-3`](#rfc8484-5.1-3) DoH clients MUST account for the Age response header field's value [RFC7234] when calculating the DNS TTL of a response. (§5.1) | {gap}, no test | ze is a DNS client that implements no DoH: the dnsresolver forwarder sends its upstream queries over plain UDP and TCP only (exchange in internal/plugins/dnsresolver/forward.go) and the stub resolver queries over UDP (internal/component/resolve/dns/resolver.go), and ze's only DoH code is the server (bindDoH in internal/core/dnsserver/secure.go); no owner decision declines a DoH client, so no ze client computes a DNS TTL from an Age header |
| [`RFC8484-5.3-1`](#rfc8484-5.3-1) Before using DoH response data for DNS resolution, the client MUST establish that the HTTP request URI can be used for the DoH query (§5.3) | {gap}, no test | ze is a DNS client that implements no DoH: the dnsresolver forwarder sends its upstream queries over plain UDP and TCP only (exchange in internal/plugins/dnsresolver/forward.go) and the stub resolver queries over UDP (internal/component/resolve/dns/resolver.go), and ze's only DoH code is the server (bindDoH in internal/core/dnsserver/secure.go); no owner decision declines a DoH client, so no ze client validates a DoH request URI before using its response |
| [`RFC8484-5.4-2`](#rfc8484-5.4-2) Those media types MUST be flexible enough to express every DNS query that would normally be sent in DNS over UDP (including queries and responses that use DNS extensions, but not those that require multiple responses). (§5.4) | {gap}, no test | DoH media types other than application/dns-message are wanted after the first release (owner ruling 2026-11-20) and are not built today: ze's DoH server uses only application/dns-message (dohContentType in internal/core/dnsserver/secure.go), internal/core/dnsserver/secure.go::dohRequestBody answers a POST whose Content-Type is any other media type with 415 Unsupported Media Type, and internal/core/dnsserver/secure.go::Manager.dohHandler writes every response as application/dns-message, so no other media type exists to carry this obligation and no test is tagged to this row |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC8484-3-1`](#rfc8484-3-1)

A DoH client MUST NOT use a different URI simply because it was discovered outside of the client's configuration (such as through HTTP/2 server push) or because a server offers an unsolicited response that appears to be a valid answer to a DNS query. (§3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8484-3-1, so there is no linked test.

### [`RFC8484-4.1-1`](#rfc8484-4.1-1)

Future specifications for new media types for DoH MUST define the variables used for URI Template processing with this protocol. (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8484-4.1-1, so there is no linked test.

### [`RFC8484-4.1-2`](#rfc8484-4.1-2)

DoH servers MUST implement both the POST and GET methods (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDoHMethodNotAllowed`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L233) | unit/verify | not verified |
| positive | [`TestDoHListener`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L126) | unit/verify | mutant, verified |

### [`RFC8484-4.1-3`](#rfc8484-4.1-3)

Irrespective of the value of the Accept request header field, the client MUST be prepared to process "application/dns-message" (as described in Section 6) responses (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8484-4.1-3, so there is no linked test.

### [`RFC8484-4.2-1`](#rfc8484-4.2-1)

A DoH server MUST be able to process "application/dns-message" request messages (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDoHRejectsWrongContentType`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L490) | unit/verify | not verified |
| positive | [`TestDoHListener`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L143) | unit/verify | mutant, verified |

### [`RFC8484-5-1`](#rfc8484-5-1)

This protocol MUST be used with the https URI scheme (§5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestDoHListener`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L127) | unit/verify | mutant, verified |

### [`RFC8484-5.1-1`](#rfc8484-5.1-1)

The assigned freshness lifetime of a DoH HTTP response MUST be less than or equal to the smallest TTL in the Answer section of the DNS response (§5.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestDoHCacheControlMatchesSmallestTTL`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L552) | unit/verify | mutant, verified |

### [`RFC8484-5.1-2`](#rfc8484-5.1-2)

If the DNS response has no records in the Answer section, and the DNS response has an SOA record in the Authority section, the response freshness lifetime MUST NOT be greater than the MINIMUM field from that SOA record (see [RFC2308]). (§5.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDoHAnswerFreshnessIgnoresSOAMinimum`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc8484_negative_freshness_test.go#L86) | unit/verify | mutant, verified |
| positive | [`TestDoHNegativeFreshnessCappedBySOAMinimum`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc8484_negative_freshness_test.go#L53) | unit/verify | mutant, verified |

### [`RFC8484-5.1-3`](#rfc8484-5.1-3)

DoH clients MUST account for the Age response header field's value [RFC7234] when calculating the DNS TTL of a response. (§5.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8484-5.1-3, so there is no linked test.

### [`RFC8484-5.3-1`](#rfc8484-5.3-1)

Before using DoH response data for DNS resolution, the client MUST establish that the HTTP request URI can be used for the DoH query (§5.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8484-5.3-1, so there is no linked test.

### [`RFC8484-5.4-1`](#rfc8484-5.4-1)

DoH clients and DoH servers MUST support the "application/dns-message" media type (§5.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDoHRejectsWrongContentType`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L491) | unit/verify | not verified |
| positive | [`TestDoHListener`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L156) | unit/verify | mutant, verified |

### [`RFC8484-5.4-2`](#rfc8484-5.4-2)

Those media types MUST be flexible enough to express every DNS query that would normally be sent in DNS over UDP (including queries and responses that use DNS extensions, but not those that require multiple responses). (§5.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC8484-5.4-2, so there is no linked test.

### [`RFC8484-6-1`](#rfc8484-6-1)

DoH servers using this media type MUST ignore the value given for the EDNS UDP payload size in DNS requests (§6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestDoHIgnoresEDNSUDPSize`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L577) | unit/verify | mutant, verified |

### [`RFC8484-6-2`](#rfc8484-6-2)

When using the GET method, the data payload for this media type MUST be encoded with base64url [RFC4648] and then provided as a variable named "dns" to the URI Template expansion. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. The DoH listener test still issues its DNS wire request via the dns query variable using unpadded URL-safe base64. It verifies the returned DNS answer. The tagged rejection cases still cover missing or malformed values. Moving the unrelated media-type tag to the caller leaves every RFC 8484 section 6 assertion intact.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC8484GetPayloadIsBase64URLInTheDNSVariable`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc8484_get_base64url_test.go#L47) | unit/verify | revert, verified |
| negative | [`TestDoHGetRejectsBadDNSParam`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L504) | unit/verify | revert, verified |
| positive | [`TestRFC8484GetPayloadIsBase64URLInTheDNSVariable`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc8484_get_base64url_test.go#L46) | unit/verify | revert, verified |
| positive | [`TestDoHListener`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L160) | unit/verify | revert, verified |

### [`RFC8484-6-3`](#rfc8484-6-3)

Padding characters for base64url MUST NOT be included (§6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDoHGetRejectsPaddedDNSParam`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L531) | unit/verify | mutant, verified |
| positive | [`TestDoHListener`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L161) | unit/verify | not verified |

### [`RFC8484-6-4`](#rfc8484-6-4)

When using the POST method, the data payload for this media type MUST NOT be encoded and is used directly as the HTTP message body (§6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestDoHListener`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/secure_test.go#L144) | unit/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-21 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc8484.txt |
| Source fingerprint | 43bd257016f67e75 |
| Record | standards/rfc/extraction/rfc8484.json |
| Mapped sentences | 16 |
| Declined as scope | 0 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | reviewed | not stated |
| `1` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `3` | not stated | 1 | reviewed | The MAY that a DoH server support more than one URI Template is advisory and the MUST-level scan does not raise it. |
| `4` | not stated | 0 | reviewed | not stated |
| `4.1` | not stated | 3 | reviewed | Three advisory directives carry no site: the SHOULD to send an Accept header, the SHOULD to use DNS ID 0, and the MAY to process other DNS-related media types (the second clause of site 4.1:3). |
| `4.1.1` | not stated | 0 | reviewed | not stated |
| `4.2` | not stated | 1 | reviewed | not stated |
| `4.2.1` | not stated | 0 | reviewed | not stated |
| `4.2.2` | not stated | 0 | reviewed | not stated |
| `5` | not stated | 1 | reviewed | not stated |
| `5.1` | not stated | 3 | reviewed | Two advisory directives carry no site: the SHOULD to assign an explicit freshness lifetime, and the RECOMMENDED freshness equal to the smallest Answer-section TTL. |
| `5.2` | not stated | 0 | reviewed | One advisory directive and no MUST-level site: "HTTP/2 [RFC7540] is the minimum RECOMMENDED version of HTTP for use with DoH". |
| `5.3` | not stated | 1 | reviewed | not stated |
| `5.4` | not stated | 2 | reviewed | The MAY that other media types be used as defined by HTTP Content Negotiation is advisory. |
| `6` | not stated | 4 | reviewed | The MAY that a DoH client include EDNS options in the request is advisory. |
| `7` | not stated | 0 | reviewed | not stated |
| `7.1` | not stated | 0 | reviewed | not stated |
| `8` | not stated | 0 | reviewed | not stated |
| `8.1` | not stated | 0 | reviewed | not stated |
| `8.2` | not stated | 0 | reviewed | The SHOULD NOT that DoH clients accept HTTP cookies is advisory. |
| `9` | not stated | 0 | reviewed | not stated |
| `10` | not stated | 0 | reviewed | The SHOULD NOT that DoH server authentication rely on DNS-based references in the TLS handshake is advisory. |
| `11` | not stated | 0 | reviewed | not stated |
| `11.1` | not stated | 0 | reviewed | not stated |
| `11.2` | not stated | 0 | reviewed | not stated |
| `A` | not stated | 0 | reviewed | not stated |
| `B` | not stated | 0 | reviewed | not stated |

### Excluded sentences

The review of RFC 8484 excluded no sentences: every sentence identified as an obligation is linked to a requirement.

## Superseded

No document obsoletes RFC 8484, so its obligations are stated where they were written.
