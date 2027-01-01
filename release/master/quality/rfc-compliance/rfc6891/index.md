# RFC 6891 - Extension Mechanisms for DNS (EDNS(0))

EDNS(0). Every requirement listed for RFC 6891, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 8 | of 22 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 4 | of 22 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 22 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 22 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 22 | 22 of 24 tests linked to requirements, 2 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 7 | of 22 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 22 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 22 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 3 | of 22 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 22 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 22 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 22 | of 42 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 22 mandatory requirements: they add up to 22. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | EDNS(0) |
| Automatic checks | Included |
| Requirements | 42 |
| Mandatory requirements (MUST level) | 22 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 7 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 25 |
| Tests linked to requirements | 24 |
| Recorded audit verdicts | 0 |
| Fault test records | 22 |
| Summary | `standards/rfc/short/rfc6891.md` |
| Requirement table | `standards/rfc/requirements/rfc6891.md` |
| RFC text | `standards/rfc/full/rfc6891.txt` |

## Automatic checks

Included in automatic checks: Ze speaks EDNS(0) as an authoritative responder (geodns and as112 through internal/core/dnsserver Authoritative), as a recursive responder (the dnsresolver caching forwarder through dnsserver Recursive), and as a requestor (dnsresolver's upstream queries and the router's stub resolver). Every MUST-level site of the text is walked in standards/rfc/extraction/rfc6891.json. The authoritative responder's divergences (no OPT in its replies, no FORMERR for a second OPT, no BADVERS, no OPT in an OPT-processing FORMERR or a truncated reply) are {gap} rows owned by plan/release/fixes/spec-network-services-one-off-defects.md, AC-8. The other rows are tested on the recursive responder and its forwarder, or name the library that performs them; the same spec's AC-8 owes RFC6891-6.1.1-3 and RFC6891-7-1 tests on the authoritative path too.

## Published support status

**Area:** EDNS(0)

**Test verification:** 15 of 22 MUST proven

**Evidence:** unit 12, os 3

**Unmet:** RFC6891-6.1.1-1, RFC6891-6.1.1-4, RFC6891-6.1.3-1, RFC6891-7-3, RFC6891-7-5, RFC6891-7-6, RFC6891-7-7


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 8 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 14 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **22** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (8):** [`RFC6891-6.1.1-2`](#rfc6891-6.1.1-2), [`RFC6891-6.1.1-3`](#rfc6891-6.1.1-3), [`RFC6891-6.2.3-1`](#rfc6891-6.2.3-1), [`RFC6891-6.2.3-2`](#rfc6891-6.2.3-2), [`RFC6891-6.2.6-1`](#rfc6891-6.2.6-1), [`RFC6891-6.2.6-2`](#rfc6891-6.2.6-2), [`RFC6891-6.2.6-3`](#rfc6891-6.2.6-3), [`RFC6891-7-1`](#rfc6891-7-1)

**Annotated (including scoped evidence) (14):** [`RFC6891-5-1`](#rfc6891-5-1), [`RFC6891-6.1.1-1`](#rfc6891-6.1.1-1), [`RFC6891-6.1.1-4`](#rfc6891-6.1.1-4), [`RFC6891-6.1.2-1`](#rfc6891-6.1.2-1), [`RFC6891-6.1.2-2`](#rfc6891-6.1.2-2), [`RFC6891-6.1.2-3`](#rfc6891-6.1.2-3), [`RFC6891-6.1.3-1`](#rfc6891-6.1.3-1), [`RFC6891-6.1.3-2`](#rfc6891-6.1.3-2), [`RFC6891-7-2`](#rfc6891-7-2), [`RFC6891-7-3`](#rfc6891-7-3), [`RFC6891-7-4`](#rfc6891-7-4), [`RFC6891-7-5`](#rfc6891-7-5), [`RFC6891-7-6`](#rfc6891-7-6), [`RFC6891-7-7`](#rfc6891-7-7)

## Figures

- **MUST bar**: Ze verified 12, OS verified 3, Not built 7
- **Overview bar**: Ze MUST verified 12, OS verified 3, Not assessed 20, Not built 7

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 22 |
| MUST rows kept (the MUST bar) | 22 |
| Ze verified | 12 |
| OS verified | 3 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 7 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 20 |
| SHOULD verified | 0 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 20 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc6891.json](../../../../../data/rfc/rfc6891.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC6891-5-1` | Finally, implementations MUST NOT generate or pass Binary Labels in their communications, as they are now deprecated. (§5) | MUST NOT | 5 | **positive:** `unit/verify` [`TestRFC6891_BinaryLabelsAreNotPassed`](https://github.com/ze-software/ze/blob/main/internal/plugins/dnsresolver/rfc6891_binary_label_test.go#L111). **negative:** no negative test. **{lower-layer}:** vendored miekg/dns message codec, vendor/github.com/miekg/dns; internal/plugins/dnsresolver/forward.go::exchangeWireInDevice unpacks every upstream reply through the library's Msg.Unpack, whose UnpackDomainName (vendor/github.com/miekg/dns/msg.go) refuses the 0x40 label type that carries a binary label, and Ze builds every query and reply as names Msg.Pack writes with ordinary labels |
| `RFC6891-6.1.1-1` | If an OPT record is present in a received request, compliant responders MUST include an OPT record in their respective responses. (§6.1.1) | MUST | 6.1.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the authoritative responder omits it: internal/core/dnsserver/handler.go::Authoritative never reads the request's OPT and adds none, internal/plugins/as112 adds none, and internal/plugins/geodns adds one only through internal/core/dnsserver/client.go::EchoSubnet when the query carried a well-formed client-subnet option; the recursive responder meets it through internal/core/dnsserver/recursive.go::setReplyOPT; plan/release/fixes/spec-network-services-one-off-defects.md AC-8 |
| `RFC6891-6.1.1-2` | OPT RRs MUST NOT be cached, forwarded, or stored in or loaded from master files. (§6.1.1) | MUST NOT | 6.1.1 | **positive:** `unit/verify` [`TestRFC6891_OPTIsNeitherForwardedNorCached`](https://github.com/ze-software/ze/blob/main/internal/plugins/dnsresolver/rfc6891_resolver_test.go#L69). **negative:** `unit/verify` [`TestRFC6891_OPTIsNeitherForwardedNorCached`](https://github.com/ze-software/ze/blob/main/internal/plugins/dnsresolver/rfc6891_resolver_test.go#L89) |
| `RFC6891-6.1.1-3` | When an OPT RR is included within any DNS message, it MUST be the only OPT RR in that message. (§6.1.1) | MUST | 6.1.1 | **positive:** `unit/verify` [`TestRFC6891_ReplyCarriesOneRootOPTOrNone`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L82). **negative:** `unit/verify` [`TestRFC6891_TwoOPTQueryIsNotAnswered`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L129) |
| `RFC6891-6.1.1-4` | If a query message with more than one OPT RR is received, a FORMERR (RCODE=1) MUST be returned. (§6.1.1) | MUST | 6.1.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** internal/core/dnsserver/handler.go::Authoritative never counts OPT RRs and answers such a query as any other, so geodns and as112 return no FORMERR; internal/core/dnsserver/recursive.go::Recursive returns it; plan/release/fixes/spec-network-services-one-off-defects.md AC-8 |
| `RFC6891-6.1.2-1` | NAME \| domain name \| MUST be 0 (root domain) (§6.1.2) | MUST | 6.1.2 | **positive:** `unit/verify` [`TestRFC6891_ReplyCarriesOneRootOPTOrNone`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L91). **negative:** no negative test. **{single-polarity}:** the obligation is on the OPT RR Ze writes, whose owner is always the root, so no input exists for which another owner is correct |
| `RFC6891-6.1.2-2` | Each option MUST be treated as a bit field. (§6.1.2) | MUST | 6.1.2 | **positive:** `unit/verify` [`TestRFC6891_OptionsAreReadAsBits`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_option_octets_test.go#L98). **negative:** no negative test. **{lower-layer}:** vendored miekg/dns option codec, vendor/github.com/miekg/dns; internal/core/dnsserver/client.go::querySubnet reads the client-subnet option and no other, and the library's EDNS0_LOCAL (vendor/github.com/miekg/dns/edns.go) keeps the data of an option code it does not know as the octets received |
| `RFC6891-6.1.2-3` | Any OPTION-CODE values not understood by a responder or requestor MUST be ignored. (§6.1.2) | MUST | 6.1.2 | **positive:** `unit/verify` [`TestRFC6891_UnknownOptionIsIgnored`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L149). **negative:** no negative test. **{single-polarity}:** every unknown option code is ignored, so no unknown code exists that a conformant responder acts on |
| `RFC6891-6.1.3-1` | If a responder does not implement the VERSION level of the request, then it MUST respond with RCODE=BADVERS. (§6.1.3) | MUST | 6.1.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** internal/core/dnsserver/handler.go::Authoritative never reads the OPT VERSION, so geodns and as112 answer a version 1 query as a version 0 one; internal/core/dnsserver/recursive.go::Recursive returns BADVERS; plan/release/fixes/spec-network-services-one-off-defects.md AC-8 |
| `RFC6891-6.1.3-2` | All responses MUST be limited in format to the VERSION level of the request (§6.1.3) | MUST | 6.1.3 | **positive:** `unit/verify` [`TestRFC6891_ReplyStaysWithinTheQuerysVersion`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L176). **negative:** no negative test. **{single-polarity}:** Ze implements version 0 alone, the lowest there is, so no request exists that a reply in its format exceeds |
| `RFC6891-6.2.3-1` | Values lower than 512 MUST be treated as equal to 512. (§6.2.3) | MUST | 6.2.3 | **positive:** `unit/verify` [`TestRFC6891_OfferBelow512IsReadAs512`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L200). **negative:** `unit/verify` [`TestRFC6891_OfferBelow512IsReadAs512`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L214) |
| `RFC6891-6.2.3-2` | It MUST NOT be cached for use beyond the transaction in which it is advertised. (§6.2.3) | MUST NOT | 6.2.3 | **positive:** `unit/verify` [`TestRFC6891_OfferLastsOneTransaction`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L250). **negative:** `unit/verify` [`TestRFC6891_OfferLastsOneTransaction`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L240) |
| `RFC6891-6.2.6-1` | Conformant middleboxes MUST NOT limit DNS messages over UDP to 512 bytes. (§6.2.6) | MUST NOT | 6.2.6 | **positive:** `unit/verify` [`TestRFC6891_OfferLastsOneTransaction`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L239). **negative:** `unit/verify` [`TestRFC6891_OfferLastsOneTransaction`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L251) |
| `RFC6891-6.2.6-2` | Middleboxes that simply forward requests to a recursive resolver MUST NOT modify and MUST NOT delete the OPT record contents in either direction. (§6.2.6) | MUST NOT | 6.2.6 | **positive:** `unit/verify` [`TestRFC6891_PassedThroughOPTIsUnchanged`](https://github.com/ze-software/ze/blob/main/internal/plugins/dnsresolver/rfc6891_resolver_test.go#L130). **negative:** `unit/verify` [`TestRFC6891_OPTIsNeitherForwardedNorCached`](https://github.com/ze-software/ze/blob/main/internal/plugins/dnsresolver/rfc6891_resolver_test.go#L76) |
| `RFC6891-6.2.6-3` | These middleboxes MUST consider the incoming request and any outgoing requests as separate transactions if the characteristics of the messages are different. (§6.2.6) | MUST | 6.2.6 | **positive:** `unit/verify` [`TestRFC6891_OPTIsNeitherForwardedNorCached`](https://github.com/ze-software/ze/blob/main/internal/plugins/dnsresolver/rfc6891_resolver_test.go#L70). **negative:** `unit/verify` [`TestRFC6891_PassedThroughOPTIsUnchanged`](https://github.com/ze-software/ze/blob/main/internal/plugins/dnsresolver/rfc6891_resolver_test.go#L131) |
| `RFC6891-7-1` | Lack of presence of an OPT record in a request MUST be taken as an indication that the requestor does not implement any part of this specification and that the responder MUST NOT include an OPT record in its response. (§7) | MUST NOT | 7 | **positive:** `unit/verify` [`TestRFC6891_ReplyCarriesOneRootOPTOrNone`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L104). **negative:** `unit/verify` [`TestRFC6891_ReplyCarriesOneRootOPTOrNone`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L83) |
| `RFC6891-7-2` | Extended agents MUST be prepared for handling interactions with unextended clients in the face of new protocol elements and fall back gracefully to unextended DNS when needed. (§7) | MUST | 7 | **positive:** `unit/verify` [`TestRFC6891_UnextendedClientGetsPlainDNS`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L266). **negative:** no negative test. **{single-polarity}:** the obligation is to serve a client that sends no OPT, so no unextended client exists that a conformant agent refuses for it |
| `RFC6891-7-3` | Responders that choose not to implement the protocol extensions defined in this document MUST respond with a return code (RCODE) of FORMERR to messages containing an OPT record in the additional section and MUST NOT include an OPT record in the response. (§7) | MUST | 7 | **positive:** no positive test. **negative:** no negative test. **{gap}:** internal/core/dnsserver/handler.go::Authoritative implements no part of EDNS for as112 and none but the client-subnet echo for geodns, yet answers a query carrying an OPT normally rather than with FORMERR; AC-8 makes Authoritative implement EDNS, which takes every Ze responder out of this sentence's condition; plan/release/fixes/spec-network-services-one-off-defects.md AC-8 |
| `RFC6891-7-4` | If there is a problem with processing the OPT record itself, such as an option value that is badly formatted or that includes out-of-range values, a FORMERR MUST be returned. (§7) | MUST | 7 | **positive:** `unit/verify` [`TestRFC6891_MalformedOPTDrawsFormErr`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L310). **negative:** `unit/verify` [`TestRFC6891_MalformedOPTDrawsFormErr`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L314). **{lower-layer}:** miekg/dns wire unpacker, vendor/github.com/miekg/dns; internal/core/dnsserver/recursive.go::Recursive receives unpacked DNS messages from miekg/dns, which unpacks the OPT record and returns FORMERR before invoking Ze's handler whenever an option length exceeds its octets; internal/core/dnsserver/rfc6891_recursive_test.go::TestRFC6891_MalformedOPTDrawsFormErr observes FORMERR on the wire for a malformed OPT option in positive polarity while its negative polarity is proven against Recursive directly. Recorded finding, approved by the owner on 2026-12-30 |
| `RFC6891-7-5` | If this occurs, the response MUST include an OPT record. (§7) | MUST | 7 | **positive:** no positive test. **negative:** no negative test. **{gap}:** internal/plugins/geodns/server.go::answerQuery answers a malformed client-subnet option with FORMERR and adds no OPT, and internal/core/dnsserver/handler.go::Authoritative adds none after it; plan/release/fixes/spec-network-services-one-off-defects.md AC-8 |
| `RFC6891-7-6` | The minimal response MUST be the DNS header, question section, and an OPT record. (§7) | MUST | 7 | **positive:** no positive test. **negative:** no negative test. **{gap}:** a reply of internal/core/dnsserver/handler.go::Authoritative to a query that carried an OPT has no OPT unless geodns echoed a client subnet, so as112's minimal reply is the header and question alone; plan/release/fixes/spec-network-services-one-off-defects.md AC-8 |
| `RFC6891-7-7` | This MUST also occur when a truncated response (using the DNS header's TC bit) is returned. (§7) | MUST | 7 | **positive:** no positive test. **negative:** no negative test. **{gap}:** internal/core/dnsserver/handler.go::send truncates the authoritative datagram reply, which carries no OPT to keep unless geodns echoed a client subnet; plan/release/fixes/spec-network-services-one-off-defects.md AC-8 |
| `RFC6891-1-1` | their use in the future SHOULD only be considered after careful evaluation of the deployment hindrances. (§1) | SHOULD | 1 | **positive:** no positive test. **negative:** no negative test |
| `RFC6891-3-1` | Flags SHOULD be used only when necessary for DNS resolution to function. (§3) | SHOULD | 3 | **positive:** no positive test. **negative:** no negative test |
| `RFC6891-5-2` | As such, proposals that contemplate extended labels SHOULD weigh this deployment cost against the possibility of implementing functionality in other ways. (§5) | SHOULD | 5 | **positive:** no positive test. **negative:** no negative test |
| `RFC6891-6.1.3-3` | but the VERSION of each response SHOULD be the highest implementation level of the responder. (§6.1.3) | SHOULD | 6.1.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC6891-6.2.2-4` | Implementers SHOULD analyse this choice and the impact on both endpoints. (§6.2.2) | SHOULD | 6.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC6891-6.2.3-3` | The requestor SHOULD place a value in this field that it can actually receive. (§6.2.3) | SHOULD | 6.2.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC6891-6.2.3-4` | For example, if a requestor sits behind a firewall that will block fragmented IP packets, a requestor SHOULD NOT choose a value that will cause fragmentation. (§6.2.3) | SHOULD NOT | 6.2.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC6891-6.2.3-5` | Where fragmentation is not a concern, use of bigger values SHOULD be considered by implementers. (§6.2.3) | SHOULD | 6.2.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC6891-6.2.3-6` | Implementations SHOULD use their largest configured or implemented values as a starting point in an EDNS transaction in the absence of previous knowledge about the destination server. (§6.2.3) | SHOULD | 6.2.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC6891-6.2.5-2` | A requestor SHOULD choose to use a fallback mechanism that begins with a large size, such as 4096. (§6.2.5) | SHOULD | 6.2.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC6891-6.2.5-3` | If that fails, a fallback around the range of 1280-1410 bytes SHOULD be tried, as it has a reasonable chance to fit within a single Ethernet frame. (§6.2.5) | SHOULD | 6.2.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC6891-6.2.6-4` | Middleboxes that have additional functionality, such as answering queries or acting as intelligent forwarders, SHOULD be able to process the OPT record and act based on its contents. (§6.2.6) | SHOULD | 6.2.6 | **positive:** no positive test. **negative:** no negative test |
| `RFC6891-6.1.1-5` | An OPT pseudo-RR (sometimes called a meta-RR) MAY be added to the additional data section of a request. (§6.1.1) | MAY | 6.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC6891-6.1.1-6` | The OPT RR MAY be placed anywhere within the additional data section. (§6.1.1) | MAY | 6.1.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC6891-6.1.3-4` | A requestor's version numbering strategy MAY ideally be a run-time configuration option. (§6.1.3) | MAY | 6.1.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC6891-6.2.2-1` | If a requestor detects that the remote end does not support EDNS(0), it MAY issue queries without an OPT record. (§6.2.2) | MAY | 6.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC6891-6.2.2-2` | It MAY cache this knowledge for a brief time in order to avoid fallback delays in the future. (§6.2.2) | MAY | 6.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC6891-6.2.2-3` | If an implementation detects that some servers for the zone support EDNS(0) while others would force the use of TCP to fetch all data, preference MAY be given to servers that support EDNS(0). (§6.2.2) | MAY | 6.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC6891-6.2.5-1` | A requestor MAY choose to implement a fallback to smaller advertised sizes to work around firewall or other network limitations. (§6.2.5) | MAY | 6.2.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC6891-6.2.5-4` | Failing that, a requestor MAY choose a 512-byte packet, which with large answers may cause a TCP retry. (§6.2.5) | MAY | 6.2.5 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC6891-6.1.1-1`](#rfc6891-6.1.1-1) If an OPT record is present in a received request, compliant responders MUST include an OPT record in their respective responses. (§6.1.1) | {gap}, no test | the authoritative responder omits it: internal/core/dnsserver/handler.go::Authoritative never reads the request's OPT and adds none, internal/plugins/as112 adds none, and internal/plugins/geodns adds one only through internal/core/dnsserver/client.go::EchoSubnet when the query carried a well-formed client-subnet option; the recursive responder meets it through internal/core/dnsserver/recursive.go::setReplyOPT; plan/release/fixes/spec-network-services-one-off-defects.md AC-8 |
| [`RFC6891-6.1.1-4`](#rfc6891-6.1.1-4) If a query message with more than one OPT RR is received, a FORMERR (RCODE=1) MUST be returned. (§6.1.1) | {gap}, no test | internal/core/dnsserver/handler.go::Authoritative never counts OPT RRs and answers such a query as any other, so geodns and as112 return no FORMERR; internal/core/dnsserver/recursive.go::Recursive returns it; plan/release/fixes/spec-network-services-one-off-defects.md AC-8 |
| [`RFC6891-6.1.3-1`](#rfc6891-6.1.3-1) If a responder does not implement the VERSION level of the request, then it MUST respond with RCODE=BADVERS. (§6.1.3) | {gap}, no test | internal/core/dnsserver/handler.go::Authoritative never reads the OPT VERSION, so geodns and as112 answer a version 1 query as a version 0 one; internal/core/dnsserver/recursive.go::Recursive returns BADVERS; plan/release/fixes/spec-network-services-one-off-defects.md AC-8 |
| [`RFC6891-7-3`](#rfc6891-7-3) Responders that choose not to implement the protocol extensions defined in this document MUST respond with a return code (RCODE) of FORMERR to messages containing an OPT record in the additional section and MUST NOT include an OPT record in the response. (§7) | {gap}, no test | internal/core/dnsserver/handler.go::Authoritative implements no part of EDNS for as112 and none but the client-subnet echo for geodns, yet answers a query carrying an OPT normally rather than with FORMERR; AC-8 makes Authoritative implement EDNS, which takes every Ze responder out of this sentence's condition; plan/release/fixes/spec-network-services-one-off-defects.md AC-8 |
| [`RFC6891-7-5`](#rfc6891-7-5) If this occurs, the response MUST include an OPT record. (§7) | {gap}, no test | internal/plugins/geodns/server.go::answerQuery answers a malformed client-subnet option with FORMERR and adds no OPT, and internal/core/dnsserver/handler.go::Authoritative adds none after it; plan/release/fixes/spec-network-services-one-off-defects.md AC-8 |
| [`RFC6891-7-6`](#rfc6891-7-6) The minimal response MUST be the DNS header, question section, and an OPT record. (§7) | {gap}, no test | a reply of internal/core/dnsserver/handler.go::Authoritative to a query that carried an OPT has no OPT unless geodns echoed a client subnet, so as112's minimal reply is the header and question alone; plan/release/fixes/spec-network-services-one-off-defects.md AC-8 |
| [`RFC6891-7-7`](#rfc6891-7-7) This MUST also occur when a truncated response (using the DNS header's TC bit) is returned. (§7) | {gap}, no test | internal/core/dnsserver/handler.go::send truncates the authoritative datagram reply, which carries no OPT to keep unless geodns echoed a client subnet; plan/release/fixes/spec-network-services-one-off-defects.md AC-8 |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC6891-5-1`](#rfc6891-5-1)

Finally, implementations MUST NOT generate or pass Binary Labels in their communications, as they are now deprecated. (§5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC6891_BinaryLabelsAreNotPassed`](https://github.com/ze-software/ze/blob/main/internal/plugins/dnsresolver/rfc6891_binary_label_test.go#L111) | unit/verify | not verified |

### [`RFC6891-6.1.1-1`](#rfc6891-6.1.1-1)

If an OPT record is present in a received request, compliant responders MUST include an OPT record in their respective responses. (§6.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6891-6.1.1-1, so there is no linked test.

### [`RFC6891-6.1.1-2`](#rfc6891-6.1.1-2)

OPT RRs MUST NOT be cached, forwarded, or stored in or loaded from master files. (§6.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC6891_OPTIsNeitherForwardedNorCached`](https://github.com/ze-software/ze/blob/main/internal/plugins/dnsresolver/rfc6891_resolver_test.go#L89) | unit/verify | mutant, verified |
| positive | [`TestRFC6891_OPTIsNeitherForwardedNorCached`](https://github.com/ze-software/ze/blob/main/internal/plugins/dnsresolver/rfc6891_resolver_test.go#L69) | unit/verify | mutant, verified |

### [`RFC6891-6.1.1-3`](#rfc6891-6.1.1-3)

When an OPT RR is included within any DNS message, it MUST be the only OPT RR in that message. (§6.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC6891_TwoOPTQueryIsNotAnswered`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L129) | unit/verify | mutant, verified |
| positive | [`TestRFC6891_ReplyCarriesOneRootOPTOrNone`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L82) | unit/verify | mutant, verified |

### [`RFC6891-6.1.1-4`](#rfc6891-6.1.1-4)

If a query message with more than one OPT RR is received, a FORMERR (RCODE=1) MUST be returned. (§6.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6891-6.1.1-4, so there is no linked test.

### [`RFC6891-6.1.2-1`](#rfc6891-6.1.2-1)

NAME | domain name | MUST be 0 (root domain) (§6.1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC6891_ReplyCarriesOneRootOPTOrNone`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L91) | unit/verify | mutant, verified |

### [`RFC6891-6.1.2-2`](#rfc6891-6.1.2-2)

Each option MUST be treated as a bit field. (§6.1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC6891_OptionsAreReadAsBits`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_option_octets_test.go#L98) | unit/verify | not verified |

### [`RFC6891-6.1.2-3`](#rfc6891-6.1.2-3)

Any OPTION-CODE values not understood by a responder or requestor MUST be ignored. (§6.1.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC6891_UnknownOptionIsIgnored`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L149) | unit/verify | mutant, verified |

### [`RFC6891-6.1.3-1`](#rfc6891-6.1.3-1)

If a responder does not implement the VERSION level of the request, then it MUST respond with RCODE=BADVERS. (§6.1.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6891-6.1.3-1, so there is no linked test.

### [`RFC6891-6.1.3-2`](#rfc6891-6.1.3-2)

All responses MUST be limited in format to the VERSION level of the request (§6.1.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC6891_ReplyStaysWithinTheQuerysVersion`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L176) | unit/verify | mutant, verified |

### [`RFC6891-6.2.3-1`](#rfc6891-6.2.3-1)

Values lower than 512 MUST be treated as equal to 512. (§6.2.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC6891_OfferBelow512IsReadAs512`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L214) | unit/verify | mutant, verified |
| positive | [`TestRFC6891_OfferBelow512IsReadAs512`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L200) | unit/verify | mutant, verified |

### [`RFC6891-6.2.3-2`](#rfc6891-6.2.3-2)

It MUST NOT be cached for use beyond the transaction in which it is advertised. (§6.2.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC6891_OfferLastsOneTransaction`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L240) | unit/verify | mutant, verified |
| positive | [`TestRFC6891_OfferLastsOneTransaction`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L250) | unit/verify | mutant, verified |

### [`RFC6891-6.2.6-1`](#rfc6891-6.2.6-1)

Conformant middleboxes MUST NOT limit DNS messages over UDP to 512 bytes. (§6.2.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC6891_OfferLastsOneTransaction`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L251) | unit/verify | mutant, verified |
| positive | [`TestRFC6891_OfferLastsOneTransaction`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L239) | unit/verify | mutant, verified |

### [`RFC6891-6.2.6-2`](#rfc6891-6.2.6-2)

Middleboxes that simply forward requests to a recursive resolver MUST NOT modify and MUST NOT delete the OPT record contents in either direction. (§6.2.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC6891_OPTIsNeitherForwardedNorCached`](https://github.com/ze-software/ze/blob/main/internal/plugins/dnsresolver/rfc6891_resolver_test.go#L76) | unit/verify | mutant, verified |
| positive | [`TestRFC6891_PassedThroughOPTIsUnchanged`](https://github.com/ze-software/ze/blob/main/internal/plugins/dnsresolver/rfc6891_resolver_test.go#L130) | unit/verify | mutant, verified |

### [`RFC6891-6.2.6-3`](#rfc6891-6.2.6-3)

These middleboxes MUST consider the incoming request and any outgoing requests as separate transactions if the characteristics of the messages are different. (§6.2.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC6891_PassedThroughOPTIsUnchanged`](https://github.com/ze-software/ze/blob/main/internal/plugins/dnsresolver/rfc6891_resolver_test.go#L131) | unit/verify | mutant, verified |
| positive | [`TestRFC6891_OPTIsNeitherForwardedNorCached`](https://github.com/ze-software/ze/blob/main/internal/plugins/dnsresolver/rfc6891_resolver_test.go#L70) | unit/verify | mutant, verified |

### [`RFC6891-7-1`](#rfc6891-7-1)

Lack of presence of an OPT record in a request MUST be taken as an indication that the requestor does not implement any part of this specification and that the responder MUST NOT include an OPT record in its response. (§7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC6891_ReplyCarriesOneRootOPTOrNone`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L83) | unit/verify | mutant, verified |
| positive | [`TestRFC6891_ReplyCarriesOneRootOPTOrNone`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L104) | unit/verify | mutant, verified |

### [`RFC6891-7-2`](#rfc6891-7-2)

Extended agents MUST be prepared for handling interactions with unextended clients in the face of new protocol elements and fall back gracefully to unextended DNS when needed. (§7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC6891_UnextendedClientGetsPlainDNS`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L266) | unit/verify | mutant, verified |

### [`RFC6891-7-3`](#rfc6891-7-3)

Responders that choose not to implement the protocol extensions defined in this document MUST respond with a return code (RCODE) of FORMERR to messages containing an OPT record in the additional section and MUST NOT include an OPT record in the response. (§7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6891-7-3, so there is no linked test.

### [`RFC6891-7-4`](#rfc6891-7-4)

If there is a problem with processing the OPT record itself, such as an option value that is badly formatted or that includes out-of-range values, a FORMERR MUST be returned. (§7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC6891_MalformedOPTDrawsFormErr`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L314) | unit/verify | mutant, verified |
| positive | [`TestRFC6891_MalformedOPTDrawsFormErr`](https://github.com/ze-software/ze/blob/main/internal/core/dnsserver/rfc6891_recursive_test.go#L310) | unit/verify | revert, verified |

### [`RFC6891-7-5`](#rfc6891-7-5)

If this occurs, the response MUST include an OPT record. (§7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6891-7-5, so there is no linked test.

### [`RFC6891-7-6`](#rfc6891-7-6)

The minimal response MUST be the DNS header, question section, and an OPT record. (§7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6891-7-6, so there is no linked test.

### [`RFC6891-7-7`](#rfc6891-7-7)

This MUST also occur when a truncated response (using the DNS header's TC bit) is returned. (§7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC6891-7-7, so there is no linked test.

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | design agent of spec-network-services-one-off-defects (session 128cb340) |
| Signed off | 2026-12-07 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc6891.txt |
| Source fingerprint | f6b9cfbffb4918e7 |
| Record | standards/rfc/extraction/rfc6891.json |
| Mapped sentences | 22 |
| Declined as scope | 4 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | reviewed | not stated |
| `1` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `3` | not stated | 0 | reviewed | not stated |
| `4` | not stated | 0 | reviewed | not stated |
| `4.1` | not stated | 0 | reviewed | not stated |
| `4.2` | not stated | 0 | reviewed | not stated |
| `4.3` | not stated | 0 | reviewed | not stated |
| `5` | not stated | 1 | reviewed | not stated |
| `6` | not stated | 0 | reviewed | not stated |
| `6.1` | not stated | 0 | reviewed | not stated |
| `6.1.1` | not stated | 4 | reviewed | not stated |
| `6.1.2` | not stated | 5 | reviewed | not stated |
| `6.1.3` | not stated | 2 | reviewed | not stated |
| `6.1.4` | not stated | 0 | reviewed | not stated |
| `6.2` | not stated | 0 | reviewed | not stated |
| `6.2.1` | not stated | 1 | reviewed | not stated |
| `6.2.2` | not stated | 0 | reviewed | not stated |
| `6.2.3` | not stated | 2 | reviewed | not stated |
| `6.2.4` | not stated | 0 | reviewed | not stated |
| `6.2.5` | not stated | 1 | reviewed | not stated |
| `6.2.6` | not stated | 3 | reviewed | not stated |
| `7` | not stated | 7 | reviewed | not stated |
| `8` | not stated | 0 | reviewed | not stated |
| `9` | not stated | 0 | reviewed | not stated |
| `9.1` | not stated | 0 | reviewed | not stated |
| `10` | not stated | 0 | reviewed | not stated |
| `10.1` | not stated | 0 | reviewed | not stated |
| `10.2` | not stated | 0 | reviewed | not stated |
| `A` | not stated | 0 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `6.1.2:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The OPTION-DATA field description repeats for the data part of an option the obligation the paragraph above states for the whole option, which this walk maps at 6.1.2:2: 'Each option MUST be treated as a bit field.' OPTION-DATA is part of each option, so RFC6891-6.1.2-2 already carries it. | MUST be treated as a bit field. |
| `6.1.2:5` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | The sentence opens with 'For example, an option specification might say' and describes what a future option specification could require of its own option XYZ. It directs no implementation of this document; any such obligation belongs to the option's own specification (RFC 7871 Section 7.2.1 is the one Ze implements, in standards/rfc/short/rfc7871.md). | For example, an option specification might say that if a responder sees and supports option XYZ, it MUST include option XYZ in its response. |
| `6.2.1:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Restates in the Cache Behaviour section the prohibition section 6.1.1 already states and this walk maps at 6.1.1:2: 'OPT RRs MUST NOT be cached, forwarded, or stored in or loaded from master files.' RFC6891-6.1.1-2 carries the caching half. | The OPT record MUST NOT be cached. |
| `6.2.5:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Restates in Payload Size Selection the floor section 6.2.3 states and this walk maps at 6.2.3:1: 'Values lower than 512 MUST be treated as equal to 512.' Both sentences bind the same advertised payload size value, so RFC6891-6.2.3-1 carries it. | Values of less than 512 bytes MUST be treated as equal to 512 bytes. |

## Superseded

No document obsoletes RFC 6891, so its obligations are stated where they were written.
