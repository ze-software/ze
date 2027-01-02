# RFC 2131 - Dynamic Host Configuration Protocol

DHCPv4. Every requirement listed for RFC 2131, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 29 | of 71 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 6 | of 71 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 71 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Tests shown to detect a fault | 73 | 73 of 96 tests linked to requirements, 23 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Partial test coverage | 2 | of 71 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 26 | of 71 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Audit verdicts | 21 | of 71 mandatory requirements reviewed | 2 weak, wrong or unimplemented, 0 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 71 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 71 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 8 | of 71 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 71 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 71 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 71 | of 109 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 71 mandatory requirements: they add up to 71. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

A color names what the measure MEANS, not how well Ze scores on it. Green is a good outcome at any value, red is a bad one, and neither a population nor a scope count is an outcome, so both take no color. The number under the label is what says how far Ze has got. An outlined card with no colored edge, under Totals, is a total the other cards are counted against, not a measure.

| Card | Tone here | Why that color |
|---|---|---|
| Out of scope | neutral | no color: an obligation that never bound Ze is neither an achievement nor a failure, and counting it either way would be a claim |
| Tested both ways | ok | green at every value: a test pair is the outcome this gate exists to produce, and the count under the label is what says how far Ze has got |
| One polarity plus reason | ok | green at every value: where no counter-case exists, one polarity IS the complete answer, and a recorded reason is what the gate demands beside it |
| One polarity, unexcused | ok | green at zero, RED above it: one test direction is missing without a recorded reason |
| Partial test coverage | bad | green at zero, RED above it: testing one clause does not verify the whole requirement |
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
| Public row | DHCPv4 |
| Automatic checks | Included |
| Requirements | 109 |
| Mandatory requirements (MUST level) | 71 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 26 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 98 |
| Tests linked to requirements | 96 |
| Recorded audit verdicts | 21 |
| Fault test records | 73 |
| Summary | `standards/rfc/short/rfc2131.md` |
| Requirement table | `standards/rfc/requirements/rfc2131.md` |
| RFC text | `standards/rfc/full/rfc2131.txt` |

## Automatic checks

Included in automatic checks: Dynamic Host Configuration Protocol

## Published support status

**Area:** DHCPv4

**Test verification:** 43 of 71 MUST proven

**Evidence:** unit 35, os 8

**Unmet:** RFC2131-2-1, RFC2131-3.1-3, RFC2131-3.1-4, RFC2131-3.1-6, RFC2131-3.1-7, RFC2131-3.2-1, RFC2131-3.2-3, RFC2131-3.4-1, RFC2131-4.1-15, RFC2131-4.1-4, RFC2131-4.1-5, RFC2131-4.1-7, RFC2131-4.1-8, RFC2131-4.2-1, RFC2131-4.3.1-1, RFC2131-4.3.1-10, RFC2131-4.3.1-3, RFC2131-4.3.1-5, RFC2131-4.3.1-7, RFC2131-4.3.2-2, RFC2131-4.3.3-1, RFC2131-4.3.5-1, RFC2131-4.4-1, RFC2131-4.4-2, RFC2131-4.4-3, RFC2131-4.4.2-1, RFC2131-4.4.2-2, RFC2131-4.4.3-1


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 29 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 42 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 2 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **71** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (29):** [`RFC2131-4.3-4`](#rfc2131-4.3-4), [`RFC2131-4.3-5`](#rfc2131-4.3-5), [`RFC2131-4.3-6`](#rfc2131-4.3-6), [`RFC2131-4.3-7`](#rfc2131-4.3-7), [`RFC2131-4.3-8`](#rfc2131-4.3-8), [`RFC2131-4.3-9`](#rfc2131-4.3-9), [`RFC2131-4.3.2-1`](#rfc2131-4.3.2-1), [`RFC2131-3.2-4`](#rfc2131-3.2-4), [`RFC2131-4.3.2-3`](#rfc2131-4.3.2-3), [`RFC2131-4.1-1`](#rfc2131-4.1-1), [`RFC2131-4.1-2`](#rfc2131-4.1-2), [`RFC2131-4.2-2`](#rfc2131-4.2-2), [`RFC2131-2-2`](#rfc2131-2-2), [`RFC2131-3.1-5`](#rfc2131-3.1-5), [`RFC2131-4.4.5-1`](#rfc2131-4.4.5-1), [`RFC2131-3-1`](#rfc2131-3-1), [`RFC2131-4.1-3`](#rfc2131-4.1-3), [`RFC2131-4.1-6`](#rfc2131-4.1-6), [`RFC2131-4.1-10`](#rfc2131-4.1-10), [`RFC2131-2-3`](#rfc2131-2-3), [`RFC2131-4.4.5-2`](#rfc2131-4.4.5-2), [`RFC2131-4.4.5-3`](#rfc2131-4.4.5-3), [`RFC2131-4.3.1-2`](#rfc2131-4.3.1-2), [`RFC2131-4.3.1-4`](#rfc2131-4.3.1-4), [`RFC2131-4.3.1-6`](#rfc2131-4.3.1-6), [`RFC2131-4.3.2-5`](#rfc2131-4.3.2-5), [`RFC2131-4.4.5-5`](#rfc2131-4.4.5-5), [`RFC2131-4.4.5-6`](#rfc2131-4.4.5-6), [`RFC2131-4.4.5-7`](#rfc2131-4.4.5-7)

**Annotated (including scoped evidence) (42):** [`RFC2131-4.3-1`](#rfc2131-4.3-1), [`RFC2131-4.3-2`](#rfc2131-4.3-2), [`RFC2131-4.3-3`](#rfc2131-4.3-3), [`RFC2131-4.3.5-1`](#rfc2131-4.3.5-1), [`RFC2131-4.3.2-2`](#rfc2131-4.3.2-2), [`RFC2131-4.3.3-1`](#rfc2131-4.3.3-1), [`RFC2131-4.2-1`](#rfc2131-4.2-1), [`RFC2131-2-1`](#rfc2131-2-1), [`RFC2131-3.1-1`](#rfc2131-3.1-1), [`RFC2131-3.1-2`](#rfc2131-3.1-2), [`RFC2131-3.1-3`](#rfc2131-3.1-3), [`RFC2131-3.1-4`](#rfc2131-3.1-4), [`RFC2131-3.2-1`](#rfc2131-3.2-1), [`RFC2131-3.1-6`](#rfc2131-3.1-6), [`RFC2131-3.1-7`](#rfc2131-3.1-7), [`RFC2131-4.1-4`](#rfc2131-4.1-4), [`RFC2131-4.1-5`](#rfc2131-4.1-5), [`RFC2131-4.1-7`](#rfc2131-4.1-7), [`RFC2131-4.1-15`](#rfc2131-4.1-15), [`RFC2131-4.1-8`](#rfc2131-4.1-8), [`RFC2131-4.1-9`](#rfc2131-4.1-9), [`RFC2131-3.4-1`](#rfc2131-3.4-1), [`RFC2131-2-4`](#rfc2131-2-4), [`RFC2131-3.5-1`](#rfc2131-3.5-1), [`RFC2131-3.1-8`](#rfc2131-3.1-8), [`RFC2131-4.3.1-1`](#rfc2131-4.3.1-1), [`RFC2131-4.3.1-3`](#rfc2131-4.3.1-3), [`RFC2131-4.3.1-5`](#rfc2131-4.3.1-5), [`RFC2131-4.3.1-7`](#rfc2131-4.3.1-7), [`RFC2131-4.4.1-1`](#rfc2131-4.4.1-1), [`RFC2131-4.4.2-1`](#rfc2131-4.4.2-1), [`RFC2131-4.4.2-2`](#rfc2131-4.4.2-2), [`RFC2131-4.4.3-1`](#rfc2131-4.4.3-1), [`RFC2131-3.2-3`](#rfc2131-3.2-3), [`RFC2131-4.4-1`](#rfc2131-4.4-1), [`RFC2131-4.4-2`](#rfc2131-4.4-2), [`RFC2131-4.4-3`](#rfc2131-4.4-3), [`RFC2131-3-2`](#rfc2131-3-2), [`RFC2131-3.6-1`](#rfc2131-3.6-1), [`RFC2131-4.1-16`](#rfc2131-4.1-16), [`RFC2131-4.4.1-4`](#rfc2131-4.4.1-4), [`RFC2131-4.3.1-10`](#rfc2131-4.3.1-10)

**Partial test coverage (subset of annotated; zero whole-requirement credit) (2):** [`RFC2131-4.1-7`](#rfc2131-4.1-7), [`RFC2131-4.1-15`](#rfc2131-4.1-15)

## Figures

- **MUST bar**: Ze verified 35, OS verified 8, Not built 28
- **Overview bar**: Ze MUST verified 35, OS verified 8, SHOULD verified 3, Not assessed 35, Not built 28

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 71 |
| MUST rows kept (the MUST bar) | 71 |
| Ze verified | 35 |
| OS verified | 8 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 28 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 38 |
| SHOULD verified | 3 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 35 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc2131.json](../../../../../data/rfc/rfc2131.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC2131-4.3-1` | Server identifier MUST MUST MUST (§4.3) | MUST | 4.3 | **positive:** `unit/verify` [`TestServerIdentifierInEveryReply`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L171). **negative:** no negative test. **{single-polarity}:** every reply path appends option 54 unconditionally -- buildReply at internal/plugins/dhcpserver/handler.go:122 and buildNak at handler.go:237 -- so no input suppresses the server identifier and there is no omission to assert negatively |
| `RFC2131-4.3-2` | IP address lease time MUST (§4.3) | MUST | 4.3 | **positive:** `unit/verify` [`TestLeaseTimeInOfferAndAck`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L196). **negative:** no negative test. **{single-polarity}:** the lease time is appended to every OFFER and ACK unconditionally (buildReply internal/plugins/dhcpserver/handler.go:271-273, inside the OFFER/ACK branch opened at handler.go:248), so no input yields a DHCPOFFER without option 51 to assert negatively |
| `RFC2131-4.3-3` | IP address lease time MUST MUST (DHCPREQUEST) (§4.3) | MUST | 4.3 | **positive:** `unit/verify` [`TestLeaseTimeInOfferAndAck`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L200). **negative:** no negative test. **{single-polarity}:** the lease time is appended to every OFFER and ACK unconditionally (buildReply internal/plugins/dhcpserver/handler.go:271-273, inside the OFFER/ACK branch opened at handler.go:248), so no DHCPREQUEST yields a DHCPACK without option 51 to assert negatively |
| `RFC2131-4.3-4` | IP address lease time MUST MUST (DHCPREQUEST) MUST NOT (§4.3) | MUST NOT | 4.3 | **positive:** `unit/verify` [`TestReplyOmitsClientOnlyOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L247). **negative:** `unit/verify` [`TestReplyDoesNotEchoClientOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L335) |
| `RFC2131-4.3-5` | Requested IP address MUST NOT MUST NOT MUST NOT (§4.3) | MUST NOT | 4.3 | **positive:** `unit/verify` [`TestReplyOmitsClientOnlyOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L226). **negative:** `unit/verify` [`TestReplyDoesNotEchoClientOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L314) |
| `RFC2131-4.3-6` | Client identifier MUST NOT MUST NOT (§4.3) | MUST NOT | 4.3 | **positive:** `unit/verify` [`TestReplyOmitsClientOnlyOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L241). **negative:** `unit/verify` [`TestReplyDoesNotEchoClientOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L329) |
| `RFC2131-4.3-7` | Parameter request list MUST NOT MUST NOT MUST NOT (§4.3) | MUST NOT | 4.3 | **positive:** `unit/verify` [`TestReplyOmitsClientOnlyOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L230). **negative:** `unit/verify` [`TestReplyDoesNotEchoClientOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L318) |
| `RFC2131-4.3-8` | Maximum message size MUST NOT MUST NOT MUST NOT (§4.3) | MUST NOT | 4.3 | **positive:** `unit/verify` [`TestReplyOmitsClientOnlyOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L234). **negative:** `unit/verify` [`TestReplyDoesNotEchoClientOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L322) |
| `RFC2131-4.3-9` | All others MAY MAY MUST NOT (§4.3) | MUST NOT | 4.3 | **positive:** `unit/verify` [`TestReplyOmitsClientOnlyOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L251). **negative:** `unit/verify` [`TestReplyDoesNotEchoClientOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L339) |
| `RFC2131-4.3.5-1` | The server MUST NOT send a lease expiration time to the client (§4.3.5) | MUST NOT | 4.3.5 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze's server answers no DHCPINFORM, though RFC 2131 Section 4.3.5 has the server respond to one with a DHCPACK -- handle (internal/plugins/dhcpserver/handler.go) dispatches DISCOVER, REQUEST, RELEASE and DECLINE, and msgInform falls to the default branch, which returns nil; this stays an open gap until the server answers DHCPINFORM and a test shows that DHCPACK carries no lease time (option 51) |
| `RFC2131-4.3.2-1` | If 'giaddr' is 0x0 in the DHCPREQUEST message, the client is on the same subnet as the server. The server MUST broadcast the DHCPNAK message to the 0xffffffff broadcast address (§4.3.2) | MUST | 4.3.2 | **positive:** `unit/verify` [`TestNakBroadcastWhenGiaddrZero`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_delivery_test.go#L25). **negative:** `unit/verify` [`TestNakBroadcastWhenGiaddrZero`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_delivery_test.go#L26) |
| `RFC2131-4.3.2-2` | If 'giaddr' is set in the DHCPREQUEST message, the client is on a different subnet. The server MUST set the broadcast bit in the DHCPNAK, so that the relay agent will broadcast the DHCPNAK to the client (§4.3.2) | MUST | 4.3.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** buildNak copies the client's flags word verbatim (internal/plugins/dhcpserver/handler.go:339) and never forces the BROADCAST bit, so a DHCPNAK relayed through a non-zero giaddr leaves the server with the broadcast bit clear whenever the client left it clear |
| `RFC2131-3.2-4` | Otherwise, the server MUST send the DHCPNAK message to the IP address of the BOOTP relay agent, as recorded in 'giaddr'. (§3.2) | MUST | 3.2 | **positive:** `unit/verify` [`TestNakDeliveredToRelayAgent`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_nak_relay_test.go#L19). **negative:** `unit/verify` [`TestNakDeliveredToRelayAgent`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_nak_relay_test.go#L20) |
| `RFC2131-4.3.2-3` | If the DHCP server has no record of this client, then it MUST remain silent (§4.3.2) | MUST | 4.3.2 | **positive:** `unit/verify` [`TestInitRebootNoRecordSilent`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L897). **negative:** `unit/verify` [`TestInitRebootNoRecordSilent`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L905) |
| `RFC2131-4.3.3-1` | The server MUST mark the network address as not available (§4.3.3) | MUST | 4.3.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** markUnavailable sets the pool bit and the static set for the declined address (internal/plugins/dhcpserver/pool.go:144-163), but the declining client's MAC-to-address cache entry survives -- pool.release returns early for a staticSet address (pool.go:174-177) -- so pool.allocate hands that same declined address back to that client on its next DISCOVER (pool.go:68-72) |
| `RFC2131-4.1-1` | A server with multiple network addresses MUST be prepared to to accept any of its network addresses as identifying that server in a DHCP message. (§4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestSelectingAcceptsAnyOwnAddress`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_identity_options_test.go#L352). **negative:** `unit/verify` [`TestSelectingAcceptsAnyOwnAddress`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_identity_options_test.go#L363) |
| `RFC2131-4.1-2` | To accommodate potentially incomplete network connectivity, a server MUST choose an address as a 'server identifier' that, to the best of the server's knowledge, is reachable from the client. (§4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestServerIdentifierIsSegmentAddress`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_identity_options_test.go#L291). **negative:** `unit/verify` [`TestServerIdentifierIsSegmentAddress`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_identity_options_test.go#L314) |
| `RFC2131-4.2-1` | If the client supplies a 'client identifier', the client MUST use the same 'client identifier' in all subsequent messages, and the server MUST use that identifier to identify the client. (§4.2) | MUST | 4.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze never reads the client identifier -- option 61 is absent from the option codes at internal/plugins/dhcpserver/handler.go:41-61 and no parse call asks for it -- and keys every binding on the hardware address instead (extractMAC handler.go:456, leaseTable byMAC lease.go:23, pool.macToAddr pool.go:22), so a client that supplies a client identifier is still identified by chaddr |
| `RFC2131-4.2-2` | If the client does not provide a 'client identifier' option, the server MUST use the contents of the 'chaddr' field to identify the client. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestChaddrIdentifiesClientWithoutClientIdentifier`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L368). **positive:** `unit/verify` [`TestRFC2131ChaddrContentsIdentifyTheClient`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_identity_options_test.go#L38). **negative:** `unit/verify` [`TestRFC2131ChaddrContentsIdentifyTheClient`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_identity_options_test.go#L53) |
| `RFC2131-2-1` | The 'client identifier' chosen by a DHCP client MUST be unique to that client within the subnet to which the client is attached. (§2) | MUST | 2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze's client emits the operator-configured client identifier verbatim and nothing derives or checks it -- v4RequestModifiers appends OptClientIdentifier([]byte(c.config.ClientID)) (internal/plugins/iface/dhcp/dhcp_v4_linux.go) from the config leaf read into ClientID in internal/component/iface/config.go and carried to the client factory in internal/component/iface/register.go, and no validator constrains the value, so two units on one subnet configured with the same client-id emit colliding identifiers |
| `RFC2131-2-2` | If the client uses a 'client identifier' in one message, it MUST use that same identifier in all subsequent messages, to ensure that all servers correctly identify the client. (§2) | MUST | 2 | **positive:** `unit/verify` [`TestDHCPv4RenewCarriesClientID`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L459). **negative:** `unit/verify` [`TestDHCPv4ExtendIgnoresServerEchoesOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L512) |
| `RFC2131-3.1-1` | The client broadcasts a DHCPREQUEST message that MUST include the 'server identifier' option to indicate which server it has selected (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC2131SelectingFramesOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_client_frames_integration_linux_test.go#L80). **negative:** no negative test. **{lower-layer}:** vendored insomniacslk/dhcp dhcpv4 and nclient4, vendor/github.com/insomniacslk/dhcp; internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::nclient4Exchanger.acquire calls client.RequestFromOffer, and the library's NewRequestFromOffer (vendor/github.com/insomniacslk/dhcp/dhcpv4/dhcpv4packet.go) copies option 54 from the OFFER with WithOptionCopied; the modifiers ze passes (internal/plugins/iface/dhcp/dhcp_v4_linux.go::DHCPClient.v4RequestModifiers: reserved flags, hostname, client-id) never touch option 54, so no value ze writes decides it |
| `RFC2131-3.1-2` | The 'requested IP address' option MUST be set to the value of 'yiaddr' in the DHCPOFFER message from the server. (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC2131SelectingFramesOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_client_frames_integration_linux_test.go#L87). **negative:** no negative test. **{lower-layer}:** vendored insomniacslk/dhcp dhcpv4 and nclient4, vendor/github.com/insomniacslk/dhcp; internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::nclient4Exchanger.acquire calls client.RequestFromOffer, and the library's NewRequestFromOffer (vendor/github.com/insomniacslk/dhcp/dhcpv4/dhcpv4packet.go) sets option 50 to the OFFER's yiaddr with OptRequestedIPAddress; the modifiers ze passes (internal/plugins/iface/dhcp/dhcp_v4_linux.go::DHCPClient.v4RequestModifiers: reserved flags, hostname, client-id) never touch option 50, so no value ze writes decides it |
| `RFC2131-3.1-3` | 'requested IP address' option MUST be filled in with client's notion of its previously assigned address. (§4.3.2) | MUST | 4.3.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze's DHCPv4 client never enters INIT-REBOOT, which RFC 2131 Section 3.2 leaves to the client ('a client may choose to omit some of the steps described in the previous section') -- acquireV4 always runs a full DORA through nclient4Exchanger.acquire (internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go) and every lease extension is built from the held ACK by v4ExtendRequest (internal/plugins/iface/dhcp/dhcp_v4_linux.go), so no ze path sends an INIT-REBOOT DHCPREQUEST; no owner decision declines INIT-REBOOT, so this stays an open gap until the client reuses a remembered address and a test shows this field |
| `RFC2131-3.1-4` | DHCPREQUEST generated during INIT-REBOOT state: 'server identifier' MUST NOT be filled in (§4.3.2) | MUST NOT | 4.3.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze's DHCPv4 client never enters INIT-REBOOT, which RFC 2131 Section 3.2 leaves to the client ('a client may choose to omit some of the steps described in the previous section') -- acquireV4 always runs a full DORA through nclient4Exchanger.acquire (internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go) and every lease extension is built from the held ACK by v4ExtendRequest (internal/plugins/iface/dhcp/dhcp_v4_linux.go), so no ze path sends an INIT-REBOOT DHCPREQUEST; no owner decision declines INIT-REBOOT, so this stays an open gap until the client reuses a remembered address and a test shows this field |
| `RFC2131-3.1-5` | 'server identifier' MUST NOT be filled in, 'requested IP address' option MUST NOT be filled in (§4.3.2) | MUST NOT | 4.3.2 | **positive:** `unit/verify` [`TestDHCPv4RebindAcceptsAnyServerOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L386). **negative:** `unit/verify` [`TestDHCPv4ExtendIgnoresServerEchoesOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L507) |
| `RFC2131-3.2-1` | As the client has not received its network address, it MUST NOT fill in the 'ciaddr' field. (§3.2) | MUST NOT | 3.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze's DHCPv4 client never enters INIT-REBOOT, which RFC 2131 Section 3.2 leaves to the client ('a client may choose to omit some of the steps described in the previous section') -- acquireV4 always runs a full DORA through nclient4Exchanger.acquire (internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go) and every lease extension is built from the held ACK by v4ExtendRequest (internal/plugins/iface/dhcp/dhcp_v4_linux.go), so no ze path sends an INIT-REBOOT DHCPREQUEST; no owner decision declines INIT-REBOOT, so this stays an open gap until the client reuses a remembered address and a test shows this field |
| `RFC2131-3.1-6` | If the client used a 'client identifier' when it obtained the lease, it MUST use the same 'client identifier' in the DHCPRELEASE message. (§3.1, §3.2) | MUST | 3.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze's DHCPv4 client sends no DHCPRELEASE, which RFC 2131 Section 3.1 leaves to the client ('The client may choose to relinquish its lease on a network address by sending a DHCPRELEASE message to the server') -- teardownV4 (internal/plugins/iface/dhcp/dhcp_v4_linux.go) ends a lease by removing the address and default route locally, and nclient4's Release is called nowhere in ze; no owner decision declines DHCPRELEASE, so this stays an open gap until the client releases a lease and a test shows the client identifier it carries |
| `RFC2131-3.1-7` | If the client detects that the address is already in use (e.g., through the use of ARP), the client MUST send a DHCPDECLINE message to the server and restarts the configuration process. (§3.1, §3.2) | MUST | 3.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze's client installs the ACKed address without checking it is free and has no DHCPDECLINE path -- installV4Lease goes straight from the ACK to ReplaceAddressWithLifetime (internal/plugins/iface/dhcp/dhcp_v4_linux.go) with no probe of the address, and neither ze nor the vendored nclient4 client contains a DECLINE producer, so an address found in use is kept rather than declined |
| `RFC2131-4.4.5-1` | If the lease expires before the client receives a DHCPACK, the client moves to INIT state, MUST immediately stop any other network processing and requests network initialization parameters as if the client were uninitialized. (§4.4.5) | MUST | 4.4.5 | **positive:** `unit/verify` [`TestDHCPv4RenewsRepeatedlyOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L325). **negative:** `unit/verify` [`TestDHCPv4ExpiresOnTimeOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L543) |
| `RFC2131-3-1` | The first four octets of the 'options' field of the DHCP message contain the (decimal) values 99, 130, 83 and 99, respectively (§3) | MUST | 3 | **positive:** `unit/verify` [`TestMagicCookieRequiredAndEmitted`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L426). **negative:** `unit/verify` [`TestMagicCookieRequiredAndEmitted`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L434) |
| `RFC2131-4.1-3` | The last option must always be the 'end' option. (§4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestReplyOptionsTerminatedByEnd`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L456). **negative:** `unit/verify` [`TestReplyOptionsTerminatedByEnd`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L474) |
| `RFC2131-4.1-4` | If the options in a DHCP message extend into the 'sname' and 'file' fields, the 'option overload' option MUST appear in the 'options' field, with value 1, 2 or 3, as specified in RFC 1533. (§4.1) | MUST | 4.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze puts no option in sname or file, so the condition does not arise on any path traced -- the server's buildReply and buildNak (internal/plugins/dhcpserver/handler.go) leave both fields zero and write every option through safeAppendOption inside the options field, and the client's messages are serialised by the vendored dhcpv4 library, which holds no option overload writer -- but no test asserts that a ze reply carries no option in sname or file, so this is a gap in testing until one does |
| `RFC2131-4.1-5` | The options in the 'sname' and 'file' fields (if in use as indicated by the 'options overload' option) MUST begin with the first octet of the field, MUST be terminated by an 'end' option, and MUST be followed by 'pad' options to fill the remainder of the field. (§4.1) | MUST | 4.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze puts no option in sname or file, so the condition does not arise on any path traced -- the server's buildReply and buildNak (internal/plugins/dhcpserver/handler.go) leave both fields zero and write every option through safeAppendOption inside the options field, and the client's messages are serialised by the vendored dhcpv4 library, which holds no option overload writer -- but no test asserts that a ze reply carries no option in sname or file, so this is a gap in testing until one does |
| `RFC2131-4.1-6` | Any individual option in the 'options', 'sname' and 'file' fields MUST be entirely contained in that field. (§4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestOptionsContainedWithinTheirField`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L495). **positive:** `unit/verify` [`TestRFC2131EveryReplyOptionContainedInItsField`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_identity_options_test.go#L90). **negative:** `unit/verify` [`TestOptionsContainedWithinTheirField`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L518). **negative:** `unit/verify` [`TestRFC2131EveryReplyOptionContainedInItsField`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_identity_options_test.go#L110) |
| `RFC2131-4.1-7` | The options in the 'options' field MUST be interpreted first, so that any 'option overload' options may be interpreted. (§4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestOverloadFieldsCarryOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_overload_test.go#L102). **positive:** `unit/verify` [`TestOverloadInterpretationOrder`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_overload_test.go#L134). **negative:** `unit/verify` [`TestOverloadInterpretationOrder`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_overload_test.go#L153). **{partial}:** tested "The options in the 'options' field MUST be interpreted first"; gap "so that any 'option overload' options may be interpreted"; the client reads the options field first but never honours option overload: internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::acquire hands each reply to the vendored nclient4, whose dhcpv4 FromBytes reads sname and file as strings and never consults option 52, so an option a server places in an overloaded field is lost. The server meets the whole sentence, proven by the tags, through internal/plugins/dhcpserver/options.go::findOption. **Partial test coverage:** Tests and fault test records cover only the part marked Tested; they do not verify the whole requirement. partial (the tests enforce only the declared tested scope; the whole requirement remains unmet), fresh. Re-judged 2027-01-01 (independent auditor, derived from RFC 2131 Section 4.1 before the summary, tests and code were read) after 45026561aa changed nclient4Exchanger.acquire. The change puts one 90 second window (v4Window, v4AcquireWindow) on the context of DiscoverOffer and RequestFromOffer and adds nothing that reads a reply: acquire still returns the vendored client's lease.ACK as it was decoded. Re-read: nclient4 receiveLoop decodes every datagram with dhcpv4 FromBytes, which keeps sname and file as strings up to the first zero octet, parses only the options field, and never consults option 52. The sentence binds any receiver of a DHCP message, so the client owes it as the server does, and the client gap blocks enforced. Server: findOption walks the options field first and takes the overload value from that field alone. TestOverloadFieldsCarryOptions (option 52 in options opens the field that holds 53 and 50, and the request draws the DHCPACK) and the negative in TestOverloadInterpretationOrder (a 52 inside file opens no sname) prove the order by its stated purpose. The same-option-in-several-fields assertions of TestOverloadInterpretationOrder observe the order through first-copy-wins, which is findOption's choice and not an RFC rule (Section 4.1 says an option appears once unless otherwise specified); they are a probe of the order, not the sole proof. Three mutant records verified by ./le rfc discriminate. Tested: "The options in the 'options' field MUST be interpreted first". Gap: "so that any 'option overload' options may be interpreted", Producer internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::acquire. Partial stands. Prior judgement: Re-judged 2026-11-08 (independent auditor) after 10e9995d31 and 47f14d5ede moved DHCP serving into segment.serve (segment.go) and turned dhcpHandler.handle into a test shim (segment_test.go) that builds a one-subnet segment whose device holds serverAddr(h) and calls segment.serve, the same function serveRequests and serveMulti call (register.go). TestOverloadFieldsCarryOptions gained only a setup step: it reserves and binds the requested address for the client before sending the overloaded INIT-REBOOT, because segment.initReboot now stays silent for a client with no record (RFC 2131 Section 4.3.2). The assertions are unchanged: message type 53 and requested address 50 placed in file and/or sname under option 52 values 1, 2 and 3 must be found, and the request must draw a DHCPACK for that address. The binding does not make the positive pass without reading the overloaded fields: with 53 unread parseMsgType answers 0 and serve returns nil. The {partial} scope, its Tested and Gap spans and the client-side gap (internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::acquire, nclient4 never consulting option 52) are unchanged, and records on options.go::findOption are current. Partial stands. Prior judgement: Rejudged 2026-10-30 (independent auditor) after the row gained a {partial} scope. RFC 2131 Section 4.1: "The options in the 'options' field MUST be interpreted first, so that any 'option overload' options may be interpreted." Tested: The options in the 'options' field MUST be interpreted first. Server: findOption walks the options field before file and sname; TestOverloadInterpretationOrder (positive, options copy wins under 52=3), TestOverloadFieldsCarryOptions (positive, 52 honoured) and the negative (a 52 inside file opens no sname) discriminate it, with revert records on every cover and the earlier overlay mutants. Client: FromBytes reads only the options field for options, so the order clause holds there too. Gap: so that any 'option overload' options may be interpreted. Producer internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::acquire passes each reply to vendored nclient4, whose dhcpv4 FromBytes reads sname and file as strings and never consults option 52 (no build-time patch), so the client loses options a server places in an overloaded field. |
| `RFC2131-4.1-15` | The 'file' field MUST be interpreted next (if the 'option overload' option indicates that the 'file' field contains DHCP options), followed by the 'sname' field. (§4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestOverloadFieldsCarryOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_overload_test.go#L95). **positive:** `unit/verify` [`TestOverloadInterpretationOrder`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_overload_test.go#L142). **negative:** `unit/verify` [`TestOverloadAbsentFieldsIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_overload_test.go#L176). **{partial}:** tested "The 'file' field MUST be interpreted next"; gap "followed by the 'sname' field"; the split is by role, not by clause: the client meets neither clause, because internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::acquire hands each reply to the vendored nclient4, whose dhcpv4 FromBytes reads sname and file as strings and never consults option 52. The tested span is proven for the server role only, through internal/plugins/dhcpserver/options.go::findOption, which interprets file and then sname as option overload indicates. **Partial test coverage:** Tests and fault test records cover only the part marked Tested; they do not verify the whole requirement. partial (the tests enforce only the declared tested scope; the whole requirement remains unmet), fresh. Re-judged 2027-01-01 (independent auditor, derived from RFC 2131 Section 4.1 before the summary, tests and code were read) after 45026561aa changed nclient4Exchanger.acquire. The change puts one 90 second window (v4Window, v4AcquireWindow) on the context of DiscoverOffer and RequestFromOffer and adds nothing that reads a reply: acquire still returns the vendored client's lease.ACK as it was decoded. Re-read: nclient4 receiveLoop decodes every datagram with dhcpv4 FromBytes, which keeps sname and file as strings up to the first zero octet, parses only the options field, and never consults option 52. The sentence binds any receiver of a DHCP message, so the client owes it as the server does, and the client gap blocks enforced. Server: findOption reads file under option 52 values 1 and 3, then sname under 2 and 3. TestOverloadFieldsCarryOptions proves each field is read when declared, and TestOverloadAbsentFieldsIgnored proves it is not read when 52 is absent or names the other field. The same-option-in-several-fields assertions of TestOverloadInterpretationOrder observe the order through first-copy-wins, which is findOption's choice and not an RFC rule (Section 4.1 says an option appears once unless otherwise specified); they are a probe of the order, not the sole proof. Three mutant records verified by ./le rfc discriminate. Tested: "The 'file' field MUST be interpreted next". Gap: "followed by the 'sname' field", Producer internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::acquire. The split is still by role and not by clause: the server meets both clauses, the client neither. Partial stands. Prior judgement: Re-judged 2026-11-08 (independent auditor) after 10e9995d31 and 47f14d5ede moved DHCP serving into segment.serve (segment.go) and turned dhcpHandler.handle into a test shim (segment_test.go) that builds a one-subnet segment whose device holds serverAddr(h) and calls segment.serve, the same function serveRequests and serveMulti call (register.go). TestOverloadFieldsCarryOptions gained only the reservation and binding setup an INIT-REBOOT now needs (segment.initReboot is silent for a client with no record); its assertions that file is read under 52=1/3 and sname under 2/3 are unchanged, and TestOverloadInterpretationOrder and TestOverloadAbsentFieldsIgnored are untouched. The {partial} scope (Tested 'The file field MUST be interpreted next', Gap 'followed by the sname field', server role only through options.go::findOption; the client meets neither clause through dhcp_v4_exchange_linux.go::acquire) is unchanged, and records on findOption are current. Partial stands. Prior judgement: Rejudged 2026-10-30 (independent auditor) after the row gained a {partial} scope. RFC 2131 Section 4.1: "The 'file' field MUST be interpreted next (if the 'option overload' option indicates that the 'file' field contains DHCP options), followed by the 'sname' field." Tested: The 'file' field MUST be interpreted next, proven for the server role only: findOption reads file under 52=1/3 then sname under 2/3; positives TestOverloadFieldsCarryOptions and TestOverloadInterpretationOrder (file copy wins over sname under 52=3), negatives TestOverloadAbsentFieldsIgnored (no 52, 52=1 leaves sname, 52=2 leaves file unread), revert records on every cover. Gap: followed by the 'sname' field, and per the reason the client meets neither clause: the split is by role, not clause, a limit of the selector model owned by journal row field-carries-two-meanings. Producer internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::acquire passes each reply to vendored nclient4, whose dhcpv4 FromBytes never consults option 52. partial is the only verdict the gate allows that is true: enforced is refused on a partial row, unimplemented needs a {gap} that forbids the server tags, and weak/wrong would misdescribe tests that discriminate. Zero whole-requirement credit. |
| `RFC2131-4.1-8` | The client MUST adopt a retransmission strategy that incorporates a randomized exponential backoff algorithm to determine the delay between retransmissions. (§4.1) | MUST | 4.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze's client retransmits on a doubling timeout with no randomization -- the acquiring exchange builds its client with no ClientOpt (internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go, nclient4Exchanger.acquire), so DORA runs the vendored defaults of a 5 second timeout over 3 tries (vendor/github.com/insomniacslk/dhcp/dhcpv4/nclient4/client.go:32, 35, 183) through retryFn, which only doubles the timeout between tries (client.go:649-669); the extending DHCPREQUEST is outside this gap, sent once per attempt on the section 4.4.5 schedule (internal/plugins/iface/dhcp/dhcp_v4_linux.go, v4NextAttempt) |
| `RFC2131-4.1-9` | A DHCP client MUST choose 'xid's in such a way as to minimize the chance of using an 'xid' identical to one used by another client. (§4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestRFC2131AcquisitionsDrawDistinctXidsOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_client_frames_integration_linux_test.go#L183). **negative:** no negative test. **{lower-layer}:** vendored insomniacslk/dhcp dhcpv4 and nclient4, vendor/github.com/insomniacslk/dhcp; internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::nclient4Exchanger.acquire and internal/plugins/iface/dhcp/dhcp_v4_linux.go::DHCPClient.v4ExtendRequest build every client message through the library's dhcpv4.New, which draws the xid from GenerateTransactionIDWithContext (vendor/github.com/insomniacslk/dhcp/dhcpv4/dhcpv4packet.go, random bytes from the vendored u-root uio/rand); ze writes no xid |
| `RFC2131-4.1-10` | DHCP clients MUST use the IP address provided in the 'server identifier' option for any unicast requests to the DHCP server. (§4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestDHCPv4RenewIsUnicastToServer`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L419). **negative:** `unit/verify` [`TestDHCPv4ExtendIgnoresServerEchoesOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L489) |
| `RFC2131-3.4-1` | The server SHOULD check the network address in a DHCPINFORM message for consistency, but MUST NOT check for an existing lease. (§3.4) | MUST NOT | 3.4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze's server answers no DHCPINFORM, though RFC 2131 Section 4.3.5 has the server respond to one with a DHCPACK -- handle (internal/plugins/dhcpserver/handler.go) dispatches DISCOVER, REQUEST, RELEASE and DECLINE, and msgInform falls to the default branch, which returns nil; this stays an open gap until the server answers DHCPINFORM and a test shows the answer is built without consulting the lease table |
| `RFC2131-2-3` | The remaining bits of the flags field are reserved for future use. They MUST be set to zero by clients and ignored by servers and relay agents. (§2) | MUST | 2 | **positive:** `unit/verify` [`TestFlagsReservedBitsIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L552). **positive:** `unit/verify` [`TestRFC2131ClientSetsReservedFlagsBitsToZero`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_flags_integration_linux_test.go#L52). **negative:** `unit/verify` [`TestFlagsReservedBitsIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L563). **negative:** `unit/verify` [`TestRFC2131ClientRenewalSetsReservedFlagsBitsToZero`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_flags_integration_linux_test.go#L164). **negative:** `unit/verify` [`TestRFC2131ClientSetsReservedFlagsBitsToZero`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_flags_integration_linux_test.go#L77) |
| `RFC2131-2-4` | A DHCP client must be prepared to receive DHCP messages with an 'options' field of at least length 312 octets. (§2) | MUST | 2 | **positive:** `unit/verify` [`TestRFC2131Reads312OctetOptionsFieldOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_client_frames_integration_linux_test.go#L207). **negative:** no negative test. **{lower-layer}:** vendored insomniacslk/dhcp dhcpv4 and nclient4, vendor/github.com/insomniacslk/dhcp; internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::nclient4Exchanger.acquire and the RENEWING path's internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::v4UnicastConn.ReadFrom hand every datagram to the library's receiveLoop, which reads it into a MaxMessageSize (1500 octet) buffer (vendor/github.com/insomniacslk/dhcp/dhcpv4/nclient4/client.go); ze sizes no receive buffer |
| `RFC2131-3.5-1` | If the client includes a list of parameters in a DHCPDISCOVER message, it MUST include that list in any subsequent DHCPREQUEST messages. (§3.5) | MUST | 3.5 | **positive:** `unit/verify` [`TestRFC2131ParameterListIsRepeatedOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_client_frames_integration_linux_test.go#L152). **negative:** no negative test. **{single-polarity}:** the client builds every message from the same two parts, the library's fixed list (1, 3, 15, 6) and the option 42 that internal/plugins/iface/dhcp/dhcp_v4_linux.go::DHCPClient.v4RequestModifiers adds, and reads no input that could make a DHCPREQUEST leave the list out, so there is no violating case to drive |
| `RFC2131-4.4.5-2` | T1 MUST be earlier than T2 (§4.4.5) | MUST | 4.4.5 | **positive:** `unit/verify` [`TestRenewalTimersOrderedWithinLease`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L623). **positive:** `unit/verify` [`TestV4ServerTimersHonoredWhenOrdered`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_v4_timers_linux_test.go#L82). **negative:** `unit/verify` [`TestShortLeaseTimeRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L650). **negative:** `unit/verify` [`TestV4ServerTimersHonoredWhenOrdered`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_v4_timers_linux_test.go#L83) |
| `RFC2131-4.4.5-3` | T2, which, in turn, MUST be earlier than the time at which the client's lease will expire. (§4.4.5) | MUST | 4.4.5 | **positive:** `unit/verify` [`TestRenewalTimersOrderedWithinLease`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L627). **positive:** `unit/verify` [`TestV4ServerTimersHonoredWhenOrdered`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_v4_timers_linux_test.go#L84). **negative:** `unit/verify` [`TestShortLeaseTimeRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L655). **negative:** `unit/verify` [`TestV4ServerTimersHonoredWhenOrdered`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_v4_timers_linux_test.go#L85) |
| `RFC2131-3.1-8` | To help ensure that any BOOTP relay agents forward the DHCPREQUEST message to the same set of DHCP servers that received the original DHCPDISCOVER message, the DHCPREQUEST message MUST use the same value in the DHCP message header's 'secs' field and be sent to the same IP broadcast address as the original DHCPDISCOVER message. (§3.1) | MUST | 3.1 | **positive:** `unit/verify` [`TestRFC2131SelectingFramesOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_client_frames_integration_linux_test.go#L91). **negative:** no negative test. **{lower-layer}:** vendored insomniacslk/dhcp dhcpv4 and nclient4, vendor/github.com/insomniacslk/dhcp; internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::nclient4Exchanger.acquire sends the DHCPDISCOVER and the SELECTING DHCPREQUEST through one nclient4 client on its broadcast raw socket, and the library's newDHCPv4 leaves secs zero in both (vendor/github.com/insomniacslk/dhcp/dhcpv4/dhcpv4packet.go); the modifiers ze passes (internal/plugins/iface/dhcp/dhcp_v4_linux.go::DHCPClient.v4RequestModifiers) touch neither secs nor the destination |
| `RFC2131-3.1-9` | When allocating a new address, servers SHOULD check that the offered network address is not already in use; e.g., the server may probe the offered address with an ICMP Echo Request. (§3.1) | SHOULD | 3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-4.3.4-1` | The server SHOULD retain a record of the client's initialization parameters for possible reuse in response to subsequent requests from the client. (§4.3.4) | SHOULD | 4.3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-3.1-10` | The server SHOULD mark an address offered to a client in a DHCPOFFER message as available if the server receives no DHCPREQUEST message from that client. (§3.1) | SHOULD | 3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-4.3.2-4` | If the DHCP server detects that the client is on the wrong net (i.e., the result of applying the local subnet mask or remote subnet mask (if 'giaddr' is not zero) to 'requested IP address' option value doesn't match reality), then the server SHOULD send a DHCPNAK message to the client. (§4.3.2) | SHOULD | 4.3.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-4.3.3-2` | SHOULD notify the local system administrator of a possible configuration problem. (§4.3.3) | SHOULD | 4.3.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-4.3.5-2` | SHOULD NOT fill in 'yiaddr'. (§4.3.5) | SHOULD NOT | 4.3.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-3.4-2` | The servers SHOULD unicast the DHCPACK reply to the address given in the 'ciaddr' field of the DHCPINFORM message. (§3.4) | SHOULD | 3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-3.4-3` | The server SHOULD check the network address in a DHCPINFORM message for consistency (§3.4) | SHOULD | 3.4 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-3.1-11` | Any configuration parameters in the DHCPACK message SHOULD NOT conflict with those in the earlier DHCPOFFER message to which the client is responding. (§3.1) | SHOULD NOT | 3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-3.1-12` | The server SHOULD NOT check the offered network address at this point. (§3.1) | SHOULD NOT | 3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-3.1-13` | The client SHOULD perform a final check on the parameters (e.g., ARP for allocated network address) (§3.1) | SHOULD | 3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-3.1-14` | The client SHOULD wait a minimum of ten seconds before restarting the configuration process to avoid excessive network traffic in case of looping. (§3.1) | SHOULD | 3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-3.1-15` | The client SHOULD notify the user that the initialization process has failed and is restarting. (§3.1) | SHOULD | 3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-3.5-2` | The client SHOULD include the 'maximum DHCP message size' option to let the server know how large the server may make its DHCP messages. (§3.5) | SHOULD | 3.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-3.7-1` | A client SHOULD use DHCP to reacquire or verify its IP address and network parameters whenever the local network parameters may have changed; e.g., at system boot time or after a disconnection from the local network, as the local network configuration may change without the client's or user's knowledge. (§3.7) | SHOULD | 3.7 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-2-5` | The TCP/IP software SHOULD accept and forward to the IP layer any IP packets delivered to the client's hardware address before the IP address is configured (§2) | SHOULD | 2 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-4.1-11` | A client that cannot receive unicast IP datagrams until its protocol software has been configured with an IP address SHOULD set the BROADCAST bit in the 'flags' field to 1 in any DHCPDISCOVER or DHCPREQUEST messages that client sends. (§4.1) | SHOULD | 4.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-4.1-12` | A server or relay agent sending or relaying a DHCP message directly to a DHCP client (i.e., not to a relay agent specified in the 'giaddr' field) SHOULD examine the BROADCAST bit in the 'flags' field. If this bit is set to 1, the DHCP message SHOULD be sent as an IP broadcast using an IP broadcast address (preferably 0xffffffff) as the IP destination address and the link-layer broadcast address as the link-layer destination address. (§4.1) | SHOULD | 4.1 | **positive:** `unit/verify` [`TestOfferReachesClientHardware`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_delivery_test.go#L97). **negative:** `unit/verify` [`TestOfferReachesClientHardware`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_delivery_test.go#L98) |
| `RFC2131-4.4.5-4` | Times T1 and T2 SHOULD be chosen with some random "fuzz" around a fixed value, to avoid synchronization of client reacquisition. (§4.4.5) | SHOULD | 4.4.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-4.1-13` | the delay before the first retransmission SHOULD be 4 seconds randomized by the value of a uniform random number chosen from the range -1 to +1. Clients with clocks that provide resolution granularity of less than one second may choose a non-integer randomization value. The delay before the next retransmission SHOULD be 8 seconds randomized by the value of a uniform number chosen from the range -1 to +1. The retransmission delay SHOULD be doubled with subsequent retransmissions up to a maximum of 64 seconds. (§4.1) | SHOULD | 4.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-2.2-1` | As a consistency check, the allocating server SHOULD probe the reused address before allocating the address, e.g., with an ICMP echo request (§2.2) | SHOULD | 2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-2.2-2` | the client SHOULD probe the newly received address, e.g., with ARP. (§2.2) | SHOULD | 2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-3.1-16` | The DHCPDISCOVER message MAY include options that suggest values for the network address and lease duration. (§3.1) | MAY | 3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-3.1-17` | A server MAY choose to mark addresses offered to clients in DHCPOFFER messages as unavailable. (§3.1) | MAY | 3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-4.2-3` | a server MAY, for administrative reasons, assign an address other than the one requested, or may refuse to allocate an address to a particular client even though free addresses are available. (§4.3.1) | MAY | 4.3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-4.1-14` | A server with multiple network address (e.g., a multi-homed host) MAY use any of its network addresses in outgoing DHCP messages. (§4.1) | MAY | 4.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-3.2-2` | If the client receives neither a DHCPACK or a DHCPNAK message after employing the retransmission algorithm, the client MAY choose to use the previously allocated network address and configuration parameters for the remainder of the unexpired lease. (§3.2) | MAY | 3.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-4.3.1-1` | The configuration parameters MUST be selected by applying the following rules in the order given below. (§4.3.1) | MUST | 4.3.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze applies no parameter-selection procedure -- buildReply emits one fixed option set in one fixed order (internal/plugins/dhcpserver/handler.go:245-285) and the parameter request list is never parsed (optParamReqList is defined at handler.go:52 and read nowhere in production), so the ordered rules of Section 4.3.1 govern no ze code path |
| `RFC2131-4.3.1-2` | -- IF the server has been explicitly configured with a default value for the parameter, the server MUST include that value in an appropriate option in the 'option' field, ELSE (§4.3.1) | MUST | 4.3.1 | **positive:** `unit/verify` [`TestRFC2131ConfiguredParameterValuesReturned`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_identity_options_test.go#L170). **positive:** `unit/verify` [`TestUnconfiguredParametersOmitted`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L717). **negative:** `unit/verify` [`TestRFC2131ConfiguredParameterValuesReturned`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_identity_options_test.go#L185) |
| `RFC2131-4.3.1-3` | -- IF the server recognizes the parameter as a parameter defined in the Host Requirements Document, the server MUST include the default value for that parameter as given in the Host Requirements Document in an appropriate option in the 'option' field, ELSE (§4.3.1) | MUST | 4.3.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze returns only the values its own subnet configuration holds (buildReply internal/plugins/dhcpserver/handler.go:245-285); it reads no parameter request list (optParamReqList handler.go:52 is parsed nowhere in production) and carries no Host Requirements defaults, so a recognized parameter the client requests draws no default value |
| `RFC2131-4.3.1-4` | The server MUST NOT return a value for that parameter, (§4.3.1) | MUST NOT | 4.3.1 | **positive:** `unit/verify` [`TestUnconfiguredParametersOmitted`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L688). **negative:** `unit/verify` [`TestUnconfiguredParametersOmitted`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L702) |
| `RFC2131-4.3.1-5` | The server MUST supply as many of the requested parameters as possible and MUST omit any parameters it cannot provide. (§4.3.1) | MUST | 4.3.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the parameter request list is never parsed (optParamReqList internal/plugins/dhcpserver/handler.go:52 is read nowhere in production), so ze supplies its fixed configured option set (buildReply handler.go:245-285) rather than as many of the client's requested parameters as it can |
| `RFC2131-4.3.1-6` | The server MUST include each requested parameter only once unless explicitly allowed in the DHCP Options and BOOTP Vendor Extensions document. (§4.3.1) | MUST | 4.3.1 | **positive:** `unit/verify` [`TestEachParameterEmittedOnce`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L743). **negative:** `unit/verify` [`TestEachParameterEmittedOnce`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L764) |
| `RFC2131-4.3.1-7` | o Any parameters specific to this client's class (as identified by the contents of the 'vendor class identifier' option in the DHCPDISCOVER or DHCPREQUEST message), e.g., as configured by the network administrator; the parameters MUST be identified by an exact match between the client's vendor class identifiers and the client's classes identified in the server, (§4.3.1) | MUST | 4.3.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze identifies the vendor class by a ten-octet prefix comparison against the string PXEClient: (isPXEClient internal/plugins/dhcpserver/handler.go:493-496) rather than by an exact match against a configured class identifier, and that prefix match is what selects the class-specific options appended at handler.go:292-330 |
| `RFC2131-4.4.1-1` | The client MUST include its hardware address in the 'chaddr' field, if necessary for delivery of DHCP reply messages. (§4.4.1) | MUST | 4.4.1 | **positive:** `unit/verify` [`TestRFC2131SelectingFramesOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_client_frames_integration_linux_test.go#L100). **negative:** no negative test. **{lower-layer}:** vendored insomniacslk/dhcp dhcpv4 and nclient4, vendor/github.com/insomniacslk/dhcp; internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::nclient4Exchanger.acquire names only the kernel device; nclient4.New resolves that interface's hardware address and the library's NewDiscovery and NewRequestFromOffer set chaddr from it with WithHwAddr (vendor/github.com/insomniacslk/dhcp/dhcpv4/dhcpv4packet.go), so no value ze writes decides chaddr |
| `RFC2131-4.4.2-1` | The client MUST insert its known network address as a 'requested IP address' option in the DHCPREQUEST message. (§4.4.2) | MUST | 4.4.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze's DHCPv4 client never enters INIT-REBOOT, which RFC 2131 Section 3.2 leaves to the client ('a client may choose to omit some of the steps described in the previous section') -- acquireV4 always runs a full DORA through nclient4Exchanger.acquire (internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go) and every lease extension is built from the held ACK by v4ExtendRequest (internal/plugins/iface/dhcp/dhcp_v4_linux.go), so no ze path sends an INIT-REBOOT DHCPREQUEST; no owner decision declines INIT-REBOOT, so this stays an open gap until the client reuses a remembered address and a test shows this field |
| `RFC2131-4.4.2-2` | The client MUST NOT include a 'server identifier' in the DHCPREQUEST message. (§4.4.2) | MUST NOT | 4.4.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze's DHCPv4 client never enters INIT-REBOOT, which RFC 2131 Section 3.2 leaves to the client ('a client may choose to omit some of the steps described in the previous section') -- acquireV4 always runs a full DORA through nclient4Exchanger.acquire (internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go) and every lease extension is built from the held ACK by v4ExtendRequest (internal/plugins/iface/dhcp/dhcp_v4_linux.go), so no ze path sends an INIT-REBOOT DHCPREQUEST; no owner decision declines INIT-REBOOT, so this stays an open gap until the client reuses a remembered address and a test shows this field |
| `RFC2131-4.4.3-1` | DHCPINFORM messages MUST be directed to the 'DHCP server' UDP port (§4.4.3) | MUST | 4.4.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze's DHCPv4 client sends no DHCPINFORM, which RFC 2131 Section 3.4 offers a client whose address came by other means ('it may use a DHCPINFORM request message to obtain other local configuration parameters') -- the exchanger calls only DiscoverOffer, RequestFromOffer and SendAndRead (nclient4Exchanger, internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go) and nclient4's Inform is called nowhere; no owner decision declines DHCPINFORM, so this stays an open gap until the client sends one and a test shows its destination port |
| `RFC2131-4.3.2-5` | This message MUST be broadcast to the 0xffffffff IP broadcast address. (§4.3.2) | MUST | 4.3.2 | **positive:** `unit/verify` [`TestDHCPv4RebindAcceptsAnyServerOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L372). **negative:** `unit/verify` [`TestDHCPv4ExtendIgnoresServerEchoesOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L499) |
| `RFC2131-4.4.5-5` | If the client is given a new network address, it MUST NOT continue using the previous network address (§4.4.5) | MUST NOT | 4.4.5 | **positive:** `unit/verify` [`TestDHCPv4RenewalMovesToNewAddressOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L569). **negative:** `unit/verify` [`TestDHCPv4RenewsRepeatedlyOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L324) |
| `RFC2131-4.4.5-6` | The client MUST NOT include a 'server identifier' in the DHCPREQUEST message. (§4.4.5) | MUST NOT | 4.4.5 | **positive:** `unit/verify` [`TestDHCPv4RenewIsUnicastToServer`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L432). **negative:** `unit/verify` [`TestDHCPv4ExtendIgnoresServerEchoesOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L493) |
| `RFC2131-4.4.5-7` | The client MUST NOT include a 'server identifier' in the DHCPREQUEST message. (§4.4.5) | MUST NOT | 4.4.5 | **positive:** `unit/verify` [`TestDHCPv4RebindAcceptsAnyServerOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L382). **negative:** `unit/verify` [`TestDHCPv4ExtendIgnoresServerEchoesOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L503) |
| `RFC2131-3.2-3` | As the client has not received its network address, it MUST NOT fill in the 'ciaddr' field. (§3.2) | MUST NOT | 3.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze's DHCPv4 client never enters INIT-REBOOT, which RFC 2131 Section 3.2 leaves to the client ('a client may choose to omit some of the steps described in the previous section') -- acquireV4 always runs a full DORA through nclient4Exchanger.acquire (internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go) and every lease extension is built from the held ACK by v4ExtendRequest (internal/plugins/iface/dhcp/dhcp_v4_linux.go), so no ze path sends an INIT-REBOOT DHCPREQUEST; no owner decision declines INIT-REBOOT, so this stays an open gap until the client reuses a remembered address and a test shows this field |
| `RFC2131-4.4-1` | Vendor class identifier MAY MAY MUST NOT (§4.4) | MUST NOT | 4.4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze's DHCPv4 client sends neither of the messages this column governs: no DHCPDECLINE (the DHCPDECLINE that RFC2131-3.1-7 already records as owed; installV4Lease in internal/plugins/iface/dhcp/dhcp_v4_linux.go installs the ACKed address with no in-use check) and no DHCPRELEASE (teardownV4 removes the lease locally, and RFC 2131 Section 3.1 makes the release a client choice no owner decision declines); open until both messages exist and a test shows neither carries option 60 |
| `RFC2131-4.4-2` | Requested IP address MAY MUST (in MUST (DISCOVER) SELECTING or (DHCPDECLINE), (§4.4) | MUST | 4.4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the DHCPREQUEST cells are met below ze for SELECTING (NewRequestFromOffer in vendor/github.com/insomniacslk/dhcp/dhcpv4/dhcpv4packet.go sets option 50 from yiaddr) and for RENEWING (NewRenewFromAck sets none), but ze never enters INIT-REBOOT and sends no DHCPDECLINE (the DHCPDECLINE that RFC2131-3.1-7 already records as owed), so the INIT-REBOOT and DHCPDECLINE cells are produced by no path; no owner decision declines INIT-REBOOT, and this stays an open gap until both exist with a test of option 50 in each |
| `RFC2131-4.4-3` | Server identifier MUST NOT MUST (after MUST SELECTING) (§4.4) | MUST | 4.4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the DHCPDISCOVER and SELECTING DHCPREQUEST cells are met below ze (the vendored NewDiscovery sets no option 54 and NewRequestFromOffer copies the OFFER's, vendor/github.com/insomniacslk/dhcp/dhcpv4/dhcpv4packet.go), but the DHCPDECLINE and DHCPRELEASE cells this row's MUST also governs are produced by no path -- ze sends no DHCPDECLINE (the DHCPDECLINE that RFC2131-3.1-7 already records as owed) and no DHCPRELEASE (teardownV4 in internal/plugins/iface/dhcp/dhcp_v4_linux.go removes the lease locally); open until both messages exist and a test shows each carries option 54 |
| `RFC2131-4.4.3-2` | The client SHOULD NOT request lease time parameters. (§4.4.3) | SHOULD NOT | 4.4.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-4.4.1-2` | The client SHOULD wait a random time between one and ten seconds to desynchronize the use of DHCP at startup. (§4.4.1) | SHOULD | 4.4.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-4.4.1-3` | The client SHOULD broadcast an ARP reply to announce the client's new IP address and clear any outdated ARP cache entries in hosts on the client's subnet. (§4.4.1) | SHOULD | 4.4.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-4.3.2-6` | The DHCP server SHOULD check 'ciaddr' for correctness before replying to the DHCPREQUEST. (§4.3.2) | SHOULD | 4.3.2 | **positive:** `unit/verify` [`TestRebindingChecksCiaddr`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L862). **negative:** `unit/verify` [`TestRebindingChecksCiaddr`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L874) |
| `RFC2131-4.2-4` | The client implementation of DHCP SHOULD provide a mechanism for the user to select directly the 'vendor class identifier' values. (§4.2) | SHOULD | 4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-4.4.5-8` | In both RENEWING and REBINDING states, if the client receives no response to its DHCPREQUEST message, the client SHOULD wait one-half of the remaining time until T2 (in RENEWING state) and one-half of the remaining lease time (in REBINDING state), down to a minimum of 60 seconds, before retransmitting the DHCPREQUEST message. (§4.4.5) | SHOULD | 4.4.5 | **positive:** `unit/verify` [`TestV4RetransmitSchedule`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_v4_timers_linux_test.go#L32). **negative:** `unit/verify` [`TestV4RetransmitSchedule`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_v4_timers_linux_test.go#L36) |
| `RFC2131-4.4.5-9` | If the client then receives a DHCPACK allocating that client its previous network address, the client SHOULD continue network processing. (§4.4.5) | SHOULD | 4.4.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-4.4.5-10` | If the client is given a new network address, it MUST NOT continue using the previous network address and SHOULD notify the local users of the problem. (§4.4.5) | SHOULD | 4.4.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-3.5-3` | If a server receives a DHCPREQUEST message with an invalid 'requested IP address', the server SHOULD respond to the client with a DHCPNAK message (§3.5) | SHOULD | 3.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-4.3.1-8` | If an address is available, the new address SHOULD be chosen as follows: (§4.3.1) | SHOULD | 4.3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-3-2` | One particular option - the "DHCP message type" option - must be included in every DHCP message. (§3) | MUST | 3 | **positive:** `unit/verify` [`TestMessageTypeInEveryReply`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_msgtype_test.go#L28). **negative:** no negative test. **{single-polarity}:** every server reply path writes option 53 first and unconditionally -- buildReply and buildNak in internal/plugins/dhcpserver/handler.go each call safeAppendOption with optMessageType before any other option -- so no input yields a reply without the message type and there is no omission to assert negatively; ze's client messages are built by the vendored dhcpv4 builders, each of which sets option 53 (NewDiscovery and NewRequestFromOffer through client.DiscoverOffer and client.RequestFromOffer in dhcp_v4_exchange_linux.go, NewRenewFromAck through v4ExtendRequest in dhcp_v4_linux.go) |
| `RFC2131-3.6-1` | A client with multiple network interfaces must use DHCP through each interface independently to obtain configuration information parameters for those separate interfaces. (§3.6) | MUST | 3.6 | **positive:** `unit/verify` [`TestRFC2131ClientRunsDHCPOnEachInterfaceIndependently`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_multiiface_integration_linux_test.go#L63). **negative:** no negative test. **{single-polarity}:** ze builds one DHCPClient for each configured interface unit (newDHCPClient in internal/plugins/iface/dhcp/dhcp_linux.go), and each runs its own exchange on an nclient4 socket bound to that interface and installs its lease on that interface only (runV4 and installV4Lease in dhcp_v4_linux.go); no input reaches one client from another, so there is no shared-exchange input to refuse and assert negatively |
| `RFC2131-4.1-16` | DHCP messages broadcast by a client prior to that client obtaining its IP address must have the source address field in the IP header set to 0. (§4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestRFC2131SelectingFramesOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_client_frames_integration_linux_test.go#L104). **negative:** no negative test. **{lower-layer}:** vendored insomniacslk/dhcp dhcpv4 and nclient4, vendor/github.com/insomniacslk/dhcp; internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::nclient4Exchanger.acquire opens the client with nclient4.New, whose NewRawUDPConn binds a UDP address with no IP and whose BroadcastRawUDPConn.WriteTo builds the IPv4 header from that bound address through udp4pkt (vendor/github.com/insomniacslk/dhcp/dhcpv4/nclient4/conn_unix.go); ze writes no IP header |
| `RFC2131-4.4.1-4` | If the 'xid' of an arriving DHCPOFFER message does not match the 'xid' of the most recent DHCPDISCOVER message, the DHCPOFFER message must be silently discarded. Any arriving DHCPACK messages must be silently discarded. (§4.4.1) | MUST | 4.4.1 | **positive:** `unit/verify` [`TestRFC2131SelectingDiscardsStrayAnswersOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_client_frames_integration_linux_test.go#L243). **negative:** `unit/verify` [`TestRFC2131SelectingDiscardsStrayAnswersOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_client_frames_integration_linux_test.go#L244). **{lower-layer}:** vendored insomniacslk/dhcp dhcpv4 and nclient4, vendor/github.com/insomniacslk/dhcp; internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::nclient4Exchanger.acquire reads the DISCOVER answer through client.DiscoverOffer, whose receiveLoop delivers a message only to the pending exchange keyed by its TransactionID and whose IsMessageType(dhcpv4.MessageTypeOffer) matcher skips any other type (vendor/github.com/insomniacslk/dhcp/dhcpv4/nclient4/client.go); ze reads no reply bytes in SELECTING |
| `RFC2131-4.3.1-9` | the server SHOULD NOT reuse the selected network address before the client responds to the server's DHCPOFFER message. (§4.3.1) | SHOULD NOT | 4.3.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC2131-4.3.1-10` | The server must also choose an expiration time for the lease, as follows: (§4.3.1) | MUST | 4.3.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the first rule of the list is not followed -- a DHCPDISCOVER from a client that already holds a binding and requests no lease time is answered by handleDiscover through buildReply (internal/plugins/dhcpserver/handler.go), which writes the configured subnet LeaseTimeSec into option 51 rather than the expiration time previously assigned to that address, so every OFFER restarts the lease duration |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC2131-4.3.5-1`](#rfc2131-4.3.5-1) The server MUST NOT send a lease expiration time to the client (§4.3.5) | {gap}, no test | ze's server answers no DHCPINFORM, though RFC 2131 Section 4.3.5 has the server respond to one with a DHCPACK -- handle (internal/plugins/dhcpserver/handler.go) dispatches DISCOVER, REQUEST, RELEASE and DECLINE, and msgInform falls to the default branch, which returns nil; this stays an open gap until the server answers DHCPINFORM and a test shows that DHCPACK carries no lease time (option 51) |
| [`RFC2131-4.3.2-2`](#rfc2131-4.3.2-2) If 'giaddr' is set in the DHCPREQUEST message, the client is on a different subnet. The server MUST set the broadcast bit in the DHCPNAK, so that the relay agent will broadcast the DHCPNAK to the client (§4.3.2) | {gap}, no test | buildNak copies the client's flags word verbatim (internal/plugins/dhcpserver/handler.go:339) and never forces the BROADCAST bit, so a DHCPNAK relayed through a non-zero giaddr leaves the server with the broadcast bit clear whenever the client left it clear |
| [`RFC2131-4.3.3-1`](#rfc2131-4.3.3-1) The server MUST mark the network address as not available (§4.3.3) | {gap}, no test | markUnavailable sets the pool bit and the static set for the declined address (internal/plugins/dhcpserver/pool.go:144-163), but the declining client's MAC-to-address cache entry survives -- pool.release returns early for a staticSet address (pool.go:174-177) -- so pool.allocate hands that same declined address back to that client on its next DISCOVER (pool.go:68-72) |
| [`RFC2131-4.2-1`](#rfc2131-4.2-1) If the client supplies a 'client identifier', the client MUST use the same 'client identifier' in all subsequent messages, and the server MUST use that identifier to identify the client. (§4.2) | {gap}, no test | ze never reads the client identifier -- option 61 is absent from the option codes at internal/plugins/dhcpserver/handler.go:41-61 and no parse call asks for it -- and keys every binding on the hardware address instead (extractMAC handler.go:456, leaseTable byMAC lease.go:23, pool.macToAddr pool.go:22), so a client that supplies a client identifier is still identified by chaddr |
| [`RFC2131-2-1`](#rfc2131-2-1) The 'client identifier' chosen by a DHCP client MUST be unique to that client within the subnet to which the client is attached. (§2) | {gap}, no test | ze's client emits the operator-configured client identifier verbatim and nothing derives or checks it -- v4RequestModifiers appends OptClientIdentifier([]byte(c.config.ClientID)) (internal/plugins/iface/dhcp/dhcp_v4_linux.go) from the config leaf read into ClientID in internal/component/iface/config.go and carried to the client factory in internal/component/iface/register.go, and no validator constrains the value, so two units on one subnet configured with the same client-id emit colliding identifiers |
| [`RFC2131-3.1-3`](#rfc2131-3.1-3) 'requested IP address' option MUST be filled in with client's notion of its previously assigned address. (§4.3.2) | {gap}, no test | ze's DHCPv4 client never enters INIT-REBOOT, which RFC 2131 Section 3.2 leaves to the client ('a client may choose to omit some of the steps described in the previous section') -- acquireV4 always runs a full DORA through nclient4Exchanger.acquire (internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go) and every lease extension is built from the held ACK by v4ExtendRequest (internal/plugins/iface/dhcp/dhcp_v4_linux.go), so no ze path sends an INIT-REBOOT DHCPREQUEST; no owner decision declines INIT-REBOOT, so this stays an open gap until the client reuses a remembered address and a test shows this field |
| [`RFC2131-3.1-4`](#rfc2131-3.1-4) DHCPREQUEST generated during INIT-REBOOT state: 'server identifier' MUST NOT be filled in (§4.3.2) | {gap}, no test | ze's DHCPv4 client never enters INIT-REBOOT, which RFC 2131 Section 3.2 leaves to the client ('a client may choose to omit some of the steps described in the previous section') -- acquireV4 always runs a full DORA through nclient4Exchanger.acquire (internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go) and every lease extension is built from the held ACK by v4ExtendRequest (internal/plugins/iface/dhcp/dhcp_v4_linux.go), so no ze path sends an INIT-REBOOT DHCPREQUEST; no owner decision declines INIT-REBOOT, so this stays an open gap until the client reuses a remembered address and a test shows this field |
| [`RFC2131-3.2-1`](#rfc2131-3.2-1) As the client has not received its network address, it MUST NOT fill in the 'ciaddr' field. (§3.2) | {gap}, no test | ze's DHCPv4 client never enters INIT-REBOOT, which RFC 2131 Section 3.2 leaves to the client ('a client may choose to omit some of the steps described in the previous section') -- acquireV4 always runs a full DORA through nclient4Exchanger.acquire (internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go) and every lease extension is built from the held ACK by v4ExtendRequest (internal/plugins/iface/dhcp/dhcp_v4_linux.go), so no ze path sends an INIT-REBOOT DHCPREQUEST; no owner decision declines INIT-REBOOT, so this stays an open gap until the client reuses a remembered address and a test shows this field |
| [`RFC2131-3.1-6`](#rfc2131-3.1-6) If the client used a 'client identifier' when it obtained the lease, it MUST use the same 'client identifier' in the DHCPRELEASE message. (§3.1, §3.2) | {gap}, no test | ze's DHCPv4 client sends no DHCPRELEASE, which RFC 2131 Section 3.1 leaves to the client ('The client may choose to relinquish its lease on a network address by sending a DHCPRELEASE message to the server') -- teardownV4 (internal/plugins/iface/dhcp/dhcp_v4_linux.go) ends a lease by removing the address and default route locally, and nclient4's Release is called nowhere in ze; no owner decision declines DHCPRELEASE, so this stays an open gap until the client releases a lease and a test shows the client identifier it carries |
| [`RFC2131-3.1-7`](#rfc2131-3.1-7) If the client detects that the address is already in use (e.g., through the use of ARP), the client MUST send a DHCPDECLINE message to the server and restarts the configuration process. (§3.1, §3.2) | {gap}, no test | ze's client installs the ACKed address without checking it is free and has no DHCPDECLINE path -- installV4Lease goes straight from the ACK to ReplaceAddressWithLifetime (internal/plugins/iface/dhcp/dhcp_v4_linux.go) with no probe of the address, and neither ze nor the vendored nclient4 client contains a DECLINE producer, so an address found in use is kept rather than declined |
| [`RFC2131-4.1-4`](#rfc2131-4.1-4) If the options in a DHCP message extend into the 'sname' and 'file' fields, the 'option overload' option MUST appear in the 'options' field, with value 1, 2 or 3, as specified in RFC 1533. (§4.1) | {gap}, no test | ze puts no option in sname or file, so the condition does not arise on any path traced -- the server's buildReply and buildNak (internal/plugins/dhcpserver/handler.go) leave both fields zero and write every option through safeAppendOption inside the options field, and the client's messages are serialised by the vendored dhcpv4 library, which holds no option overload writer -- but no test asserts that a ze reply carries no option in sname or file, so this is a gap in testing until one does |
| [`RFC2131-4.1-5`](#rfc2131-4.1-5) The options in the 'sname' and 'file' fields (if in use as indicated by the 'options overload' option) MUST begin with the first octet of the field, MUST be terminated by an 'end' option, and MUST be followed by 'pad' options to fill the remainder of the field. (§4.1) | {gap}, no test | ze puts no option in sname or file, so the condition does not arise on any path traced -- the server's buildReply and buildNak (internal/plugins/dhcpserver/handler.go) leave both fields zero and write every option through safeAppendOption inside the options field, and the client's messages are serialised by the vendored dhcpv4 library, which holds no option overload writer -- but no test asserts that a ze reply carries no option in sname or file, so this is a gap in testing until one does |
| [`RFC2131-4.1-7`](#rfc2131-4.1-7) The options in the 'options' field MUST be interpreted first, so that any 'option overload' options may be interpreted. (§4.1) | {partial}, Partial test coverage | tested "The options in the 'options' field MUST be interpreted first"; gap "so that any 'option overload' options may be interpreted"; the client reads the options field first but never honours option overload: internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::acquire hands each reply to the vendored nclient4, whose dhcpv4 FromBytes reads sname and file as strings and never consults option 52, so an option a server places in an overloaded field is lost. The server meets the whole sentence, proven by the tags, through internal/plugins/dhcpserver/options.go::findOption |
| [`RFC2131-4.1-15`](#rfc2131-4.1-15) The 'file' field MUST be interpreted next (if the 'option overload' option indicates that the 'file' field contains DHCP options), followed by the 'sname' field. (§4.1) | {partial}, Partial test coverage | tested "The 'file' field MUST be interpreted next"; gap "followed by the 'sname' field"; the split is by role, not by clause: the client meets neither clause, because internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::acquire hands each reply to the vendored nclient4, whose dhcpv4 FromBytes reads sname and file as strings and never consults option 52. The tested span is proven for the server role only, through internal/plugins/dhcpserver/options.go::findOption, which interprets file and then sname as option overload indicates |
| [`RFC2131-4.1-8`](#rfc2131-4.1-8) The client MUST adopt a retransmission strategy that incorporates a randomized exponential backoff algorithm to determine the delay between retransmissions. (§4.1) | {gap}, no test | ze's client retransmits on a doubling timeout with no randomization -- the acquiring exchange builds its client with no ClientOpt (internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go, nclient4Exchanger.acquire), so DORA runs the vendored defaults of a 5 second timeout over 3 tries (vendor/github.com/insomniacslk/dhcp/dhcpv4/nclient4/client.go:32, 35, 183) through retryFn, which only doubles the timeout between tries (client.go:649-669); the extending DHCPREQUEST is outside this gap, sent once per attempt on the section 4.4.5 schedule (internal/plugins/iface/dhcp/dhcp_v4_linux.go, v4NextAttempt) |
| [`RFC2131-3.4-1`](#rfc2131-3.4-1) The server SHOULD check the network address in a DHCPINFORM message for consistency, but MUST NOT check for an existing lease. (§3.4) | {gap}, no test | ze's server answers no DHCPINFORM, though RFC 2131 Section 4.3.5 has the server respond to one with a DHCPACK -- handle (internal/plugins/dhcpserver/handler.go) dispatches DISCOVER, REQUEST, RELEASE and DECLINE, and msgInform falls to the default branch, which returns nil; this stays an open gap until the server answers DHCPINFORM and a test shows the answer is built without consulting the lease table |
| [`RFC2131-4.3.1-1`](#rfc2131-4.3.1-1) The configuration parameters MUST be selected by applying the following rules in the order given below. (§4.3.1) | {gap}, no test | ze applies no parameter-selection procedure -- buildReply emits one fixed option set in one fixed order (internal/plugins/dhcpserver/handler.go:245-285) and the parameter request list is never parsed (optParamReqList is defined at handler.go:52 and read nowhere in production), so the ordered rules of Section 4.3.1 govern no ze code path |
| [`RFC2131-4.3.1-3`](#rfc2131-4.3.1-3) -- IF the server recognizes the parameter as a parameter defined in the Host Requirements Document, the server MUST include the default value for that parameter as given in the Host Requirements Document in an appropriate option in the 'option' field, ELSE (§4.3.1) | {gap}, no test | ze returns only the values its own subnet configuration holds (buildReply internal/plugins/dhcpserver/handler.go:245-285); it reads no parameter request list (optParamReqList handler.go:52 is parsed nowhere in production) and carries no Host Requirements defaults, so a recognized parameter the client requests draws no default value |
| [`RFC2131-4.3.1-5`](#rfc2131-4.3.1-5) The server MUST supply as many of the requested parameters as possible and MUST omit any parameters it cannot provide. (§4.3.1) | {gap}, no test | the parameter request list is never parsed (optParamReqList internal/plugins/dhcpserver/handler.go:52 is read nowhere in production), so ze supplies its fixed configured option set (buildReply handler.go:245-285) rather than as many of the client's requested parameters as it can |
| [`RFC2131-4.3.1-7`](#rfc2131-4.3.1-7) o Any parameters specific to this client's class (as identified by the contents of the 'vendor class identifier' option in the DHCPDISCOVER or DHCPREQUEST message), e.g., as configured by the network administrator; the parameters MUST be identified by an exact match between the client's vendor class identifiers and the client's classes identified in the server, (§4.3.1) | {gap}, no test | ze identifies the vendor class by a ten-octet prefix comparison against the string PXEClient: (isPXEClient internal/plugins/dhcpserver/handler.go:493-496) rather than by an exact match against a configured class identifier, and that prefix match is what selects the class-specific options appended at handler.go:292-330 |
| [`RFC2131-4.4.2-1`](#rfc2131-4.4.2-1) The client MUST insert its known network address as a 'requested IP address' option in the DHCPREQUEST message. (§4.4.2) | {gap}, no test | ze's DHCPv4 client never enters INIT-REBOOT, which RFC 2131 Section 3.2 leaves to the client ('a client may choose to omit some of the steps described in the previous section') -- acquireV4 always runs a full DORA through nclient4Exchanger.acquire (internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go) and every lease extension is built from the held ACK by v4ExtendRequest (internal/plugins/iface/dhcp/dhcp_v4_linux.go), so no ze path sends an INIT-REBOOT DHCPREQUEST; no owner decision declines INIT-REBOOT, so this stays an open gap until the client reuses a remembered address and a test shows this field |
| [`RFC2131-4.4.2-2`](#rfc2131-4.4.2-2) The client MUST NOT include a 'server identifier' in the DHCPREQUEST message. (§4.4.2) | {gap}, no test | ze's DHCPv4 client never enters INIT-REBOOT, which RFC 2131 Section 3.2 leaves to the client ('a client may choose to omit some of the steps described in the previous section') -- acquireV4 always runs a full DORA through nclient4Exchanger.acquire (internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go) and every lease extension is built from the held ACK by v4ExtendRequest (internal/plugins/iface/dhcp/dhcp_v4_linux.go), so no ze path sends an INIT-REBOOT DHCPREQUEST; no owner decision declines INIT-REBOOT, so this stays an open gap until the client reuses a remembered address and a test shows this field |
| [`RFC2131-4.4.3-1`](#rfc2131-4.4.3-1) DHCPINFORM messages MUST be directed to the 'DHCP server' UDP port (§4.4.3) | {gap}, no test | ze's DHCPv4 client sends no DHCPINFORM, which RFC 2131 Section 3.4 offers a client whose address came by other means ('it may use a DHCPINFORM request message to obtain other local configuration parameters') -- the exchanger calls only DiscoverOffer, RequestFromOffer and SendAndRead (nclient4Exchanger, internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go) and nclient4's Inform is called nowhere; no owner decision declines DHCPINFORM, so this stays an open gap until the client sends one and a test shows its destination port |
| [`RFC2131-3.2-3`](#rfc2131-3.2-3) As the client has not received its network address, it MUST NOT fill in the 'ciaddr' field. (§3.2) | {gap}, no test | ze's DHCPv4 client never enters INIT-REBOOT, which RFC 2131 Section 3.2 leaves to the client ('a client may choose to omit some of the steps described in the previous section') -- acquireV4 always runs a full DORA through nclient4Exchanger.acquire (internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go) and every lease extension is built from the held ACK by v4ExtendRequest (internal/plugins/iface/dhcp/dhcp_v4_linux.go), so no ze path sends an INIT-REBOOT DHCPREQUEST; no owner decision declines INIT-REBOOT, so this stays an open gap until the client reuses a remembered address and a test shows this field |
| [`RFC2131-4.4-1`](#rfc2131-4.4-1) Vendor class identifier MAY MAY MUST NOT (§4.4) | {gap}, no test | ze's DHCPv4 client sends neither of the messages this column governs: no DHCPDECLINE (the DHCPDECLINE that RFC2131-3.1-7 already records as owed; installV4Lease in internal/plugins/iface/dhcp/dhcp_v4_linux.go installs the ACKed address with no in-use check) and no DHCPRELEASE (teardownV4 removes the lease locally, and RFC 2131 Section 3.1 makes the release a client choice no owner decision declines); open until both messages exist and a test shows neither carries option 60 |
| [`RFC2131-4.4-2`](#rfc2131-4.4-2) Requested IP address MAY MUST (in MUST (DISCOVER) SELECTING or (DHCPDECLINE), (§4.4) | {gap}, no test | the DHCPREQUEST cells are met below ze for SELECTING (NewRequestFromOffer in vendor/github.com/insomniacslk/dhcp/dhcpv4/dhcpv4packet.go sets option 50 from yiaddr) and for RENEWING (NewRenewFromAck sets none), but ze never enters INIT-REBOOT and sends no DHCPDECLINE (the DHCPDECLINE that RFC2131-3.1-7 already records as owed), so the INIT-REBOOT and DHCPDECLINE cells are produced by no path; no owner decision declines INIT-REBOOT, and this stays an open gap until both exist with a test of option 50 in each |
| [`RFC2131-4.4-3`](#rfc2131-4.4-3) Server identifier MUST NOT MUST (after MUST SELECTING) (§4.4) | {gap}, no test | the DHCPDISCOVER and SELECTING DHCPREQUEST cells are met below ze (the vendored NewDiscovery sets no option 54 and NewRequestFromOffer copies the OFFER's, vendor/github.com/insomniacslk/dhcp/dhcpv4/dhcpv4packet.go), but the DHCPDECLINE and DHCPRELEASE cells this row's MUST also governs are produced by no path -- ze sends no DHCPDECLINE (the DHCPDECLINE that RFC2131-3.1-7 already records as owed) and no DHCPRELEASE (teardownV4 in internal/plugins/iface/dhcp/dhcp_v4_linux.go removes the lease locally); open until both messages exist and a test shows each carries option 54 |
| [`RFC2131-4.3.1-10`](#rfc2131-4.3.1-10) The server must also choose an expiration time for the lease, as follows: (§4.3.1) | {gap}, no test | the first rule of the list is not followed -- a DHCPDISCOVER from a client that already holds a binding and requests no lease time is answered by handleDiscover through buildReply (internal/plugins/dhcpserver/handler.go), which writes the configured subnet LeaseTimeSec into option 51 rather than the expiration time previously assigned to that address, so every OFFER restarts the lease duration |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC2131-4.3-1`](#rfc2131-4.3-1)

Server identifier MUST MUST MUST (§4.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-08 (independent auditor) after 10e9995d31 and 47f14d5ede moved DHCP serving into segment.serve (segment.go) and turned dhcpHandler.handle into a test shim (segment_test.go) that builds a one-subnet segment whose device holds serverAddr(h) and calls segment.serve, the same function serveRequests and serveMulti call (register.go). RFC 2131 Table 3 marks the server identifier MUST in DHCPOFFER, DHCPACK and DHCPNAK. The only change in TestServerIdentifierInEveryReply is want = serverAddr(h) instead of h.serverIP; it still requires option 54 in OFFER, ACK and NAK to equal the device address, four octets. buildReply and buildNak still append option 54 unconditionally (safeAppendOption at handler.go:148 and :253), and segment.serverID withholds the whole reply rather than sending one without 54, so {single-polarity} still holds. Annotation finding (not a verdict change): its line references handler.go:246 and handler.go:349 are stale, buildReply is now at handler.go:122 and buildNak at handler.go:237. Prior judgement: single-polarity positive: option 54 in OFFER, ACK and NAK must equal the server address, so omitting or mis-setting it goes red

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestServerIdentifierInEveryReply`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L171) | unit/verify | mutant, verified |

### [`RFC2131-4.3-2`](#rfc2131-4.3-2)

IP address lease time MUST (§4.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. single-polarity positive: the OFFER's option 51 must be four octets equal to the configured lease seconds

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestLeaseTimeInOfferAndAck`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L196) | unit/verify | mutant, verified |

### [`RFC2131-4.3-3`](#rfc2131-4.3-3)

IP address lease time MUST MUST (DHCPREQUEST) (§4.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. single-polarity positive: the ACK answering a DHCPREQUEST must carry option 51 equal to the configured lease seconds

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestLeaseTimeInOfferAndAck`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L200) | unit/verify | mutant, verified |

### [`RFC2131-4.3-4`](#rfc2131-4.3-4)

IP address lease time MUST MUST (DHCPREQUEST) MUST NOT (§4.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-08 (independent auditor) after 10e9995d31 and 47f14d5ede moved DHCP serving into segment.serve (segment.go) and turned dhcpHandler.handle into a test shim (segment_test.go) that builds a one-subnet segment whose device holds serverAddr(h) and calls segment.serve, the same function serveRequests and serveMulti call (register.go). Only serverAddr(h) replaces h.serverIP in the SELECTING request; every assertion is unchanged. The NAK request (ciaddr 192.168.1.50, requested 10.9.9.9, no server identifier) now reaches segment.initReboot, not a ciaddr path, and an address in no subnet of the segment still draws a DHCPNAK, which the test asserts by message type before checking option 51 is absent. Stale comment (not a verdict change): 'ciaddr places the client on our subnet' no longer describes why the server NAKs. Prior judgement: positive: the NAK's option walk holds no 51; negative: a REQUEST carrying option 51 that is NAKed still yields a NAK without 51

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestReplyDoesNotEchoClientOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L335) | unit/verify | not verified |
| positive | [`TestReplyOmitsClientOnlyOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L247) | unit/verify | mutant, verified |

### [`RFC2131-4.3-5`](#rfc2131-4.3-5)

Requested IP address MUST NOT MUST NOT MUST NOT (§4.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-08 (independent auditor) after 10e9995d31 and 47f14d5ede moved DHCP serving into segment.serve (segment.go) and turned dhcpHandler.handle into a test shim (segment_test.go) that builds a one-subnet segment whose device holds serverAddr(h) and calls segment.serve, the same function serveRequests and serveMulti call (register.go). Only serverAddr(h) replaces h.serverIP; OFFER, ACK and NAK are still walked for option 50 after requests that carry it, and TestReplyOmitsClientOnlyOptions keeps the bare-request positive. Prior judgement: positive: no OFFER/ACK/NAK carries option 50; negative: requests carrying option 50 still draw OFFER/ACK/NAK without it

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestReplyDoesNotEchoClientOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L314) | unit/verify | not verified |
| positive | [`TestReplyOmitsClientOnlyOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L226) | unit/verify | mutant, verified |

### [`RFC2131-4.3-6`](#rfc2131-4.3-6)

Client identifier MUST NOT MUST NOT (§4.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-08 (independent auditor) after 10e9995d31 and 47f14d5ede moved DHCP serving into segment.serve (segment.go) and turned dhcpHandler.handle into a test shim (segment_test.go) that builds a one-subnet segment whose device holds serverAddr(h) and calls segment.serve, the same function serveRequests and serveMulti call (register.go). Only serverAddr(h) replaces h.serverIP; OFFER and ACK are still required to carry no option 61 after requests that carry it, and the NAK (Table 3: MAY) is still correctly left unasserted. Prior judgement: positive: neither OFFER nor ACK carries option 61; negative: requests carrying option 61 still draw OFFER/ACK without it. The NAK column (MAY) is correctly left unasserted

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestReplyDoesNotEchoClientOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L329) | unit/verify | not verified |
| positive | [`TestReplyOmitsClientOnlyOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L241) | unit/verify | mutant, verified |

### [`RFC2131-4.3-7`](#rfc2131-4.3-7)

Parameter request list MUST NOT MUST NOT MUST NOT (§4.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-08 (independent auditor) after 10e9995d31 and 47f14d5ede moved DHCP serving into segment.serve (segment.go) and turned dhcpHandler.handle into a test shim (segment_test.go) that builds a one-subnet segment whose device holds serverAddr(h) and calls segment.serve, the same function serveRequests and serveMulti call (register.go). Only serverAddr(h) replaces h.serverIP; no OFFER, ACK or NAK may carry option 55, after a bare request and after one carrying 55. Prior judgement: positive: no OFFER/ACK/NAK carries option 55; negative: requests carrying option 55 still draw replies without it

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestReplyDoesNotEchoClientOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L318) | unit/verify | not verified |
| positive | [`TestReplyOmitsClientOnlyOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L230) | unit/verify | mutant, verified |

### [`RFC2131-4.3-8`](#rfc2131-4.3-8)

Maximum message size MUST NOT MUST NOT MUST NOT (§4.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-08 (independent auditor) after 10e9995d31 and 47f14d5ede moved DHCP serving into segment.serve (segment.go) and turned dhcpHandler.handle into a test shim (segment_test.go) that builds a one-subnet segment whose device holds serverAddr(h) and calls segment.serve, the same function serveRequests and serveMulti call (register.go). Only serverAddr(h) replaces h.serverIP; no OFFER, ACK or NAK may carry option 57, after a bare request and after one carrying 57. Prior judgement: positive: no OFFER/ACK/NAK carries option 57; negative: requests carrying option 57 still draw replies without it

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestReplyDoesNotEchoClientOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L322) | unit/verify | not verified |
| positive | [`TestReplyOmitsClientOnlyOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L234) | unit/verify | mutant, verified |

### [`RFC2131-4.3-9`](#rfc2131-4.3-9)

All others MAY MAY MUST NOT (§4.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-08 (independent auditor) after 10e9995d31 and 47f14d5ede moved DHCP serving into segment.serve (segment.go) and turned dhcpHandler.handle into a test shim (segment_test.go) that builds a one-subnet segment whose device holds serverAddr(h) and calls segment.serve, the same function serveRequests and serveMulti call (register.go). Only serverAddr(h) replaces h.serverIP; both polarities still require every NAK option code to be 53 or 54, which goes red on any 'All others' option (and is stricter than Table 3 on 56, 60 and 61, as recorded before). Prior judgement: positive and negative both require every NAK option code to be 53 or 54, so any option Table 3 marks 'All others' goes red. The assertion is stricter than Table 3: it would also go red on the Message option (56, SHOULD), Client identifier (61, MAY) and Vendor class identifier (60, MAY), which Table 3 allows in a DHCPNAK

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestReplyDoesNotEchoClientOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L339) | unit/verify | not verified |
| positive | [`TestReplyOmitsClientOnlyOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L251) | unit/verify | mutant, verified |

### [`RFC2131-4.3.5-1`](#rfc2131-4.3.5-1)

The server MUST NOT send a lease expiration time to the client (§4.3.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-4.3.5-1, so there is no linked test.

### [`RFC2131-4.3.2-1`](#rfc2131-4.3.2-1)

If 'giaddr' is 0x0 in the DHCPREQUEST message, the client is on the same subnet as the server. The server MUST broadcast the DHCPNAK message to the 0xffffffff broadcast address (§4.3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNakBroadcastWhenGiaddrZero`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_delivery_test.go#L26) | unit/verify | mutant, verified |
| positive | [`TestNakBroadcastWhenGiaddrZero`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_delivery_test.go#L25) | unit/verify | mutant, verified |

### [`RFC2131-4.3.2-2`](#rfc2131-4.3.2-2)

If 'giaddr' is set in the DHCPREQUEST message, the client is on a different subnet. The server MUST set the broadcast bit in the DHCPNAK, so that the relay agent will broadcast the DHCPNAK to the client (§4.3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-4.3.2-2, so there is no linked test.

### [`RFC2131-3.2-4`](#rfc2131-3.2-4)

Otherwise, the server MUST send the DHCPNAK message to the IP address of the BOOTP relay agent, as recorded in 'giaddr'. (§3.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-08 (independent auditor) after 10e9995d31 and 47f14d5ede moved DHCP serving into segment.serve (segment.go) and turned dhcpHandler.handle into a test shim (segment_test.go) that builds a one-subnet segment whose device holds serverAddr(h) and calls segment.serve, the same function serveRequests and serveMulti call (register.go). RFC 2131 Section 3.2: 'Otherwise, the server MUST send the DHCPNAK message to the IP address of the BOOTP relay agent, as recorded in giaddr.' TestNakDeliveredToRelayAgent changed only serverAddr(h) for h.serverIP in its two REQUESTs. The relayed SELECTING REQUEST with no requested address reaches segment.selecting, whose owner is the shim device address, and draws a NAK; responseAddr must send it to 192.168.1.254:67, and the same NAK with giaddr zero must not go to a relay. Records on register.go::responseAddr (positive and negative) are current. Prior judgement: positive relays a SELECTING REQUEST with giaddr 192.168.1.254 and asserts responseAddr gives 192.168.1.254:67 for the resulting NAK; negative asserts the same NAK with giaddr zero goes to 255.255.255.255:68, not to a relay

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNakDeliveredToRelayAgent`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_nak_relay_test.go#L20) | unit/verify | mutant, verified |
| positive | [`TestNakDeliveredToRelayAgent`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_nak_relay_test.go#L19) | unit/verify | mutant, verified |

### [`RFC2131-4.3.2-3`](#rfc2131-4.3.2-3)

If the DHCP server has no record of this client, then it MUST remain silent (§4.3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestInitRebootNoRecordSilent`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L905) | unit/verify | mutant, verified |
| positive | [`TestInitRebootNoRecordSilent`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L897) | unit/verify | mutant, verified |

### [`RFC2131-4.3.3-1`](#rfc2131-4.3.3-1)

The server MUST mark the network address as not available (§4.3.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-4.3.3-1, so there is no linked test.

### [`RFC2131-4.1-1`](#rfc2131-4.1-1)

A server with multiple network addresses MUST be prepared to to accept any of its network addresses as identifying that server in a DHCP message. (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestSelectingAcceptsAnyOwnAddress`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_identity_options_test.go#L363) | unit/verify | mutant, verified |
| positive | [`TestSelectingAcceptsAnyOwnAddress`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_identity_options_test.go#L352) | unit/verify | mutant, verified |

### [`RFC2131-4.1-2`](#rfc2131-4.1-2)

To accommodate potentially incomplete network connectivity, a server MUST choose an address as a 'server identifier' that, to the best of the server's knowledge, is reachable from the client. (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestServerIdentifierIsSegmentAddress`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_identity_options_test.go#L314) | unit/verify | mutant, verified |
| positive | [`TestServerIdentifierIsSegmentAddress`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_identity_options_test.go#L291) | unit/verify | mutant, verified |

### [`RFC2131-4.2-1`](#rfc2131-4.2-1)

If the client supplies a 'client identifier', the client MUST use the same 'client identifier' in all subsequent messages, and the server MUST use that identifier to identify the client. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-4.2-1, so there is no linked test.

### [`RFC2131-4.2-2`](#rfc2131-4.2-2)

If the client does not provide a 'client identifier' option, the server MUST use the contents of the 'chaddr' field to identify the client. (§4.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-08 (independent auditor) after 10e9995d31 and 47f14d5ede moved DHCP serving into segment.serve (segment.go) and turned dhcpHandler.handle into a test shim (segment_test.go) that builds a one-subnet segment whose device holds serverAddr(h) and calls segment.serve, the same function serveRequests and serveMulti call (register.go). RFC 2131 Section 4.2: 'If the client does not provide a client identifier option, the server MUST use the contents of the chaddr field to identify the client.' The cited producer handler.go::handle no longer exists: segment.serve calls extractMAC (pkt[28:28+hlen]) once and keys discover, request, release and decline on it, and no path reads option 61. The two tagged units are unchanged in their assertions: one chaddr with a different xid and flags draws the same offered address, chaddrs differing in the first or last octet draw different ones. Records on extractMAC are current for both units. Code map moved from handler.go::handle to segment.go::serve. Prior judgement: Re-judged 2026-10-18 (independent auditor, after ef8666639d). RFC 2131 Section 4.2: "If the client does not provide a 'client identifier' option, the server MUST use the contents of the 'chaddr' field to identify the client." ef8666639d only deletes the stale comment line above TestRFC2131ChaddrContentsIdentifyTheClient that the previous verdict asked removed; no assertion changed. The server reads no option 61 and handle keys every message type on extractMAC (pkt[28:28+hlen]). Overlay mutants on handler.go extractMAC, run under ./le job run: keying on xid reds TestRFC2131ChaddrContentsIdentifyTheClient and TestChaddrIdentifiesClientWithoutClientIdentifier; keying on all but the last chaddr octet reds TestRFC2131ChaddrContentsIdentifyTheClient. Positive (same chaddr, different xid and flags, one client) and negative (one chaddr octet differs, two clients) are distinct assertions.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2131ChaddrContentsIdentifyTheClient`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_identity_options_test.go#L53) | unit/verify | mutant, verified |
| positive | [`TestRFC2131ChaddrContentsIdentifyTheClient`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_identity_options_test.go#L38) | unit/verify | mutant, verified |
| positive | [`TestChaddrIdentifiesClientWithoutClientIdentifier`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L368) | unit/verify | mutant, verified |

### [`RFC2131-2-1`](#rfc2131-2-1)

The 'client identifier' chosen by a DHCP client MUST be unique to that client within the subnet to which the client is attached. (§2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-2-1, so there is no linked test.

### [`RFC2131-2-2`](#rfc2131-2-2)

If the client uses a 'client identifier' in one message, it MUST use that same identifier in all subsequent messages, to ensure that all servers correctly identify the client. (§2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDHCPv4ExtendIgnoresServerEchoesOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L512) | unit/verify | mutant, verified |
| positive | [`TestDHCPv4RenewCarriesClientID`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L459) | unit/verify | mutant, verified |

### [`RFC2131-3.1-1`](#rfc2131-3.1-1)

The client broadcasts a DHCPREQUEST message that MUST include the 'server identifier' option to indicate which server it has selected (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2131SelectingFramesOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_client_frames_integration_linux_test.go#L80) | unit/verify | not verified |

### [`RFC2131-3.1-2`](#rfc2131-3.1-2)

The 'requested IP address' option MUST be set to the value of 'yiaddr' in the DHCPOFFER message from the server. (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2131SelectingFramesOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_client_frames_integration_linux_test.go#L87) | unit/verify | not verified |

### [`RFC2131-3.1-3`](#rfc2131-3.1-3)

'requested IP address' option MUST be filled in with client's notion of its previously assigned address. (§4.3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-3.1-3, so there is no linked test.

### [`RFC2131-3.1-4`](#rfc2131-3.1-4)

DHCPREQUEST generated during INIT-REBOOT state: 'server identifier' MUST NOT be filled in (§4.3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-3.1-4, so there is no linked test.

### [`RFC2131-3.1-5`](#rfc2131-3.1-5)

'server identifier' MUST NOT be filled in, 'requested IP address' option MUST NOT be filled in (§4.3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDHCPv4ExtendIgnoresServerEchoesOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L507) | unit/verify | mutant, verified |
| positive | [`TestDHCPv4RebindAcceptsAnyServerOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L386) | unit/verify | mutant, verified |

### [`RFC2131-3.2-1`](#rfc2131-3.2-1)

As the client has not received its network address, it MUST NOT fill in the 'ciaddr' field. (§3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-3.2-1, so there is no linked test.

### [`RFC2131-3.1-6`](#rfc2131-3.1-6)

If the client used a 'client identifier' when it obtained the lease, it MUST use the same 'client identifier' in the DHCPRELEASE message. (§3.1, §3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-3.1-6, so there is no linked test.

### [`RFC2131-3.1-7`](#rfc2131-3.1-7)

If the client detects that the address is already in use (e.g., through the use of ARP), the client MUST send a DHCPDECLINE message to the server and restarts the configuration process. (§3.1, §3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-3.1-7, so there is no linked test.

### [`RFC2131-4.4.5-1`](#rfc2131-4.4.5-1)

If the lease expires before the client receives a DHCPACK, the client moves to INIT state, MUST immediately stop any other network processing and requests network initialization parameters as if the client were uninitialized. (§4.4.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDHCPv4ExpiresOnTimeOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L543) | unit/verify | mutant, verified |
| positive | [`TestDHCPv4RenewsRepeatedlyOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L325) | unit/verify | mutant, verified |

### [`RFC2131-3-1`](#rfc2131-3-1)

The first four octets of the 'options' field of the DHCP message contain the (decimal) values 99, 130, 83 and 99, respectively (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. positive reads octets 236..239 of OFFER, ACK and NAK and pins 0x63825363; negative replaces the cookie with 0xDEADBEEF and asserts h.handle returns nil

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestMagicCookieRequiredAndEmitted`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L434) | unit/verify | not verified |
| positive | [`TestMagicCookieRequiredAndEmitted`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L426) | unit/verify | mutant, verified |

### [`RFC2131-4.1-3`](#rfc2131-4.1-3)

The last option must always be the 'end' option. (§4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. positive walks each OFFER/ACK/NAK option by its length octets and requires reaching End (255); negative fills a request's options with 0x01 so it carries no End, and requires the reply to be End-terminated

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestReplyOptionsTerminatedByEnd`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L474) | unit/verify | not verified |
| positive | [`TestReplyOptionsTerminatedByEnd`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L456) | unit/verify | mutant, verified |

### [`RFC2131-4.1-4`](#rfc2131-4.1-4)

If the options in a DHCP message extend into the 'sname' and 'file' fields, the 'option overload' option MUST appear in the 'options' field, with value 1, 2 or 3, as specified in RFC 1533. (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-4.1-4, so there is no linked test.

### [`RFC2131-4.1-5`](#rfc2131-4.1-5)

The options in the 'sname' and 'file' fields (if in use as indicated by the 'options overload' option) MUST begin with the first octet of the field, MUST be terminated by an 'end' option, and MUST be followed by 'pad' options to fill the remainder of the field. (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-4.1-5, so there is no linked test.

### [`RFC2131-4.1-6`](#rfc2131-4.1-6)

Any individual option in the 'options', 'sname' and 'file' fields MUST be entirely contained in that field. (§4.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-08 (independent auditor) after 10e9995d31 and 47f14d5ede moved DHCP serving into segment.serve (segment.go) and turned dhcpHandler.handle into a test shim (segment_test.go) that builds a one-subnet segment whose device holds serverAddr(h) and calls segment.serve, the same function serveRequests and serveMulti call (register.go). Only serverAddr(h) replaces h.serverIP in the truncated-request case of TestOptionsContainedWithinTheirField; the OFFER/ACK walk and the receiver-side overrun refusal are unchanged. Records on safeAppendOption and parseOptionAddr are current. Prior judgement: positive: TestRFC2131EveryReplyOptionContainedInItsField walks OFFER, ACK and the separately built DHCPNAK by length octets to End inside the options field and requires sname/file all zero with no option 52; TestOptionsContainedWithinTheirField keeps the OFFER/ACK walk. negative: a 300-octet bootfile; judge overlay removing the 255 guard in safeAppendOption reddens it ('option code 98 at offset 555 declares length 98, overrunning the options field'). Receiver side: TestOptionsContainedWithinTheirField negative, an overrunning received option is not read past the field. Config refuses bootfile-bios/uefi over 255 (TestParsePXEConfigInvalid)

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2131EveryReplyOptionContainedInItsField`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_identity_options_test.go#L110) | unit/verify | mutant, verified |
| negative | [`TestOptionsContainedWithinTheirField`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L518) | unit/verify | mutant, verified |
| positive | [`TestRFC2131EveryReplyOptionContainedInItsField`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_identity_options_test.go#L90) | unit/verify | mutant, verified |
| positive | [`TestOptionsContainedWithinTheirField`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L495) | unit/verify | mutant, verified |

### [`RFC2131-4.1-7`](#rfc2131-4.1-7)

The options in the 'options' field MUST be interpreted first, so that any 'option overload' options may be interpreted. (§4.1)

Records cover only part of this requirement: tested "The options in the 'options' field MUST be interpreted first"; gap "so that any 'option overload' options may be interpreted"; the client reads the options field first but never honours option overload: internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::acquire hands each reply to the vendored nclient4, whose dhcpv4 FromBytes reads sname and file as strings and never consults option 52, so an option a server places in an overloaded field is lost. The server meets the whole sentence, proven by the tags, through internal/plugins/dhcpserver/options.go::findOption; they do not verify the whole requirement.

Audit verdict: partial (the tests enforce only the declared tested scope; the whole requirement remains unmet), fresh. Re-judged 2027-01-01 (independent auditor, derived from RFC 2131 Section 4.1 before the summary, tests and code were read) after 45026561aa changed nclient4Exchanger.acquire. The change puts one 90 second window (v4Window, v4AcquireWindow) on the context of DiscoverOffer and RequestFromOffer and adds nothing that reads a reply: acquire still returns the vendored client's lease.ACK as it was decoded. Re-read: nclient4 receiveLoop decodes every datagram with dhcpv4 FromBytes, which keeps sname and file as strings up to the first zero octet, parses only the options field, and never consults option 52. The sentence binds any receiver of a DHCP message, so the client owes it as the server does, and the client gap blocks enforced. Server: findOption walks the options field first and takes the overload value from that field alone. TestOverloadFieldsCarryOptions (option 52 in options opens the field that holds 53 and 50, and the request draws the DHCPACK) and the negative in TestOverloadInterpretationOrder (a 52 inside file opens no sname) prove the order by its stated purpose. The same-option-in-several-fields assertions of TestOverloadInterpretationOrder observe the order through first-copy-wins, which is findOption's choice and not an RFC rule (Section 4.1 says an option appears once unless otherwise specified); they are a probe of the order, not the sole proof. Three mutant records verified by ./le rfc discriminate. Tested: "The options in the 'options' field MUST be interpreted first". Gap: "so that any 'option overload' options may be interpreted", Producer internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::acquire. Partial stands. Prior judgement: Re-judged 2026-11-08 (independent auditor) after 10e9995d31 and 47f14d5ede moved DHCP serving into segment.serve (segment.go) and turned dhcpHandler.handle into a test shim (segment_test.go) that builds a one-subnet segment whose device holds serverAddr(h) and calls segment.serve, the same function serveRequests and serveMulti call (register.go). TestOverloadFieldsCarryOptions gained only a setup step: it reserves and binds the requested address for the client before sending the overloaded INIT-REBOOT, because segment.initReboot now stays silent for a client with no record (RFC 2131 Section 4.3.2). The assertions are unchanged: message type 53 and requested address 50 placed in file and/or sname under option 52 values 1, 2 and 3 must be found, and the request must draw a DHCPACK for that address. The binding does not make the positive pass without reading the overloaded fields: with 53 unread parseMsgType answers 0 and serve returns nil. The {partial} scope, its Tested and Gap spans and the client-side gap (internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::acquire, nclient4 never consulting option 52) are unchanged, and records on options.go::findOption are current. Partial stands. Prior judgement: Rejudged 2026-10-30 (independent auditor) after the row gained a {partial} scope. RFC 2131 Section 4.1: "The options in the 'options' field MUST be interpreted first, so that any 'option overload' options may be interpreted." Tested: The options in the 'options' field MUST be interpreted first. Server: findOption walks the options field before file and sname; TestOverloadInterpretationOrder (positive, options copy wins under 52=3), TestOverloadFieldsCarryOptions (positive, 52 honoured) and the negative (a 52 inside file opens no sname) discriminate it, with revert records on every cover and the earlier overlay mutants. Client: FromBytes reads only the options field for options, so the order clause holds there too. Gap: so that any 'option overload' options may be interpreted. Producer internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::acquire passes each reply to vendored nclient4, whose dhcpv4 FromBytes reads sname and file as strings and never consults option 52 (no build-time patch), so the client loses options a server places in an overloaded field.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOverloadInterpretationOrder`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_overload_test.go#L153) | unit/verify | mutant, verified |
| positive | [`TestOverloadFieldsCarryOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_overload_test.go#L102) | unit/verify | mutant, verified |
| positive | [`TestOverloadInterpretationOrder`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_overload_test.go#L134) | unit/verify | mutant, verified |

### [`RFC2131-4.1-15`](#rfc2131-4.1-15)

The 'file' field MUST be interpreted next (if the 'option overload' option indicates that the 'file' field contains DHCP options), followed by the 'sname' field. (§4.1)

Records cover only part of this requirement: tested "The 'file' field MUST be interpreted next"; gap "followed by the 'sname' field"; the split is by role, not by clause: the client meets neither clause, because internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::acquire hands each reply to the vendored nclient4, whose dhcpv4 FromBytes reads sname and file as strings and never consults option 52. The tested span is proven for the server role only, through internal/plugins/dhcpserver/options.go::findOption, which interprets file and then sname as option overload indicates; they do not verify the whole requirement.

Audit verdict: partial (the tests enforce only the declared tested scope; the whole requirement remains unmet), fresh. Re-judged 2027-01-01 (independent auditor, derived from RFC 2131 Section 4.1 before the summary, tests and code were read) after 45026561aa changed nclient4Exchanger.acquire. The change puts one 90 second window (v4Window, v4AcquireWindow) on the context of DiscoverOffer and RequestFromOffer and adds nothing that reads a reply: acquire still returns the vendored client's lease.ACK as it was decoded. Re-read: nclient4 receiveLoop decodes every datagram with dhcpv4 FromBytes, which keeps sname and file as strings up to the first zero octet, parses only the options field, and never consults option 52. The sentence binds any receiver of a DHCP message, so the client owes it as the server does, and the client gap blocks enforced. Server: findOption reads file under option 52 values 1 and 3, then sname under 2 and 3. TestOverloadFieldsCarryOptions proves each field is read when declared, and TestOverloadAbsentFieldsIgnored proves it is not read when 52 is absent or names the other field. The same-option-in-several-fields assertions of TestOverloadInterpretationOrder observe the order through first-copy-wins, which is findOption's choice and not an RFC rule (Section 4.1 says an option appears once unless otherwise specified); they are a probe of the order, not the sole proof. Three mutant records verified by ./le rfc discriminate. Tested: "The 'file' field MUST be interpreted next". Gap: "followed by the 'sname' field", Producer internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::acquire. The split is still by role and not by clause: the server meets both clauses, the client neither. Partial stands. Prior judgement: Re-judged 2026-11-08 (independent auditor) after 10e9995d31 and 47f14d5ede moved DHCP serving into segment.serve (segment.go) and turned dhcpHandler.handle into a test shim (segment_test.go) that builds a one-subnet segment whose device holds serverAddr(h) and calls segment.serve, the same function serveRequests and serveMulti call (register.go). TestOverloadFieldsCarryOptions gained only the reservation and binding setup an INIT-REBOOT now needs (segment.initReboot is silent for a client with no record); its assertions that file is read under 52=1/3 and sname under 2/3 are unchanged, and TestOverloadInterpretationOrder and TestOverloadAbsentFieldsIgnored are untouched. The {partial} scope (Tested 'The file field MUST be interpreted next', Gap 'followed by the sname field', server role only through options.go::findOption; the client meets neither clause through dhcp_v4_exchange_linux.go::acquire) is unchanged, and records on findOption are current. Partial stands. Prior judgement: Rejudged 2026-10-30 (independent auditor) after the row gained a {partial} scope. RFC 2131 Section 4.1: "The 'file' field MUST be interpreted next (if the 'option overload' option indicates that the 'file' field contains DHCP options), followed by the 'sname' field." Tested: The 'file' field MUST be interpreted next, proven for the server role only: findOption reads file under 52=1/3 then sname under 2/3; positives TestOverloadFieldsCarryOptions and TestOverloadInterpretationOrder (file copy wins over sname under 52=3), negatives TestOverloadAbsentFieldsIgnored (no 52, 52=1 leaves sname, 52=2 leaves file unread), revert records on every cover. Gap: followed by the 'sname' field, and per the reason the client meets neither clause: the split is by role, not clause, a limit of the selector model owned by journal row field-carries-two-meanings. Producer internal/plugins/iface/dhcp/dhcp_v4_exchange_linux.go::acquire passes each reply to vendored nclient4, whose dhcpv4 FromBytes never consults option 52. partial is the only verdict the gate allows that is true: enforced is refused on a partial row, unimplemented needs a {gap} that forbids the server tags, and weak/wrong would misdescribe tests that discriminate. Zero whole-requirement credit.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOverloadAbsentFieldsIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_overload_test.go#L176) | unit/verify | mutant, verified |
| positive | [`TestOverloadFieldsCarryOptions`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_overload_test.go#L95) | unit/verify | mutant, verified |
| positive | [`TestOverloadInterpretationOrder`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_overload_test.go#L142) | unit/verify | mutant, verified |

### [`RFC2131-4.1-8`](#rfc2131-4.1-8)

The client MUST adopt a retransmission strategy that incorporates a randomized exponential backoff algorithm to determine the delay between retransmissions. (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-4.1-8, so there is no linked test.

### [`RFC2131-4.1-9`](#rfc2131-4.1-9)

A DHCP client MUST choose 'xid's in such a way as to minimize the chance of using an 'xid' identical to one used by another client. (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2131AcquisitionsDrawDistinctXidsOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_client_frames_integration_linux_test.go#L183) | unit/verify | not verified |

### [`RFC2131-4.1-10`](#rfc2131-4.1-10)

DHCP clients MUST use the IP address provided in the 'server identifier' option for any unicast requests to the DHCP server. (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDHCPv4ExtendIgnoresServerEchoesOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L489) | unit/verify | mutant, verified |
| positive | [`TestDHCPv4RenewIsUnicastToServer`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L419) | unit/verify | mutant, verified |

### [`RFC2131-3.4-1`](#rfc2131-3.4-1)

The server SHOULD check the network address in a DHCPINFORM message for consistency, but MUST NOT check for an existing lease. (§3.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-3.4-1, so there is no linked test.

### [`RFC2131-2-3`](#rfc2131-2-3)

The remaining bits of the flags field are reserved for future use. They MUST be set to zero by clients and ignored by servers and relay agents. (§2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-30 by an independent auditor (authored none of the userns spec commits d8427e4380, b00e3c6710, 68b723ec4f, 7d11a51269). userns.Enter (internal/test/userns/userns_linux.go) re-executes the one test in a new user+net+mount namespace and returns false in the parent only after the child's own PASS line; a child failure, a zero-exit failure or a child that selected nothing fails the parent, and a child skip skips it, so the guard cannot turn a red into a green. Section 2: "The remaining bits of the flags field are reserved for future use.  They MUST be set to zero by clients and ignored by servers and relay agents." Both client units changed only by the guard and the build tag (integration dropped); sfSetupLab and the assertions are unchanged. TestRFC2131ClientSetsReservedFlagsBitsToZero reads the real client's DISCOVER (positive, bits 1-15 zero) and, after an OFFER with flags 0xffff, the REQUEST with the same xid (negative, bits 1-15 zero). TestRFC2131ClientRenewalSetsReservedFlagsBitsToZero binds from an ACK with flags 0xffff, identifies the renewing REQUEST by ciaddr == the bound address, and asserts bits 1-15 zero. Server side unchanged: TestFlagsReservedBitsIgnored (flags 0 vs 0x7fff, reply unicast to yiaddr:68 either way). Every clause covered on both producer paths; records against clearReservedFlags, v4ExtendRequest and responseAddr are panic reverts, current per the gate.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestFlagsReservedBitsIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L563) | unit/verify | mutant, verified |
| negative | [`TestRFC2131ClientRenewalSetsReservedFlagsBitsToZero`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_flags_integration_linux_test.go#L164) | unit/verify | mutant, verified |
| negative | [`TestRFC2131ClientSetsReservedFlagsBitsToZero`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_flags_integration_linux_test.go#L77) | unit/verify | mutant, verified |
| positive | [`TestFlagsReservedBitsIgnored`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L552) | unit/verify | mutant, verified |
| positive | [`TestRFC2131ClientSetsReservedFlagsBitsToZero`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_flags_integration_linux_test.go#L52) | unit/verify | mutant, verified |

### [`RFC2131-2-4`](#rfc2131-2-4)

A DHCP client must be prepared to receive DHCP messages with an 'options' field of at least length 312 octets. (§2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2131Reads312OctetOptionsFieldOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_client_frames_integration_linux_test.go#L207) | unit/verify | not verified |

### [`RFC2131-3.5-1`](#rfc2131-3.5-1)

If the client includes a list of parameters in a DHCPDISCOVER message, it MUST include that list in any subsequent DHCPREQUEST messages. (§3.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2131ParameterListIsRepeatedOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_client_frames_integration_linux_test.go#L152) | unit/verify | mutant, verified |

### [`RFC2131-4.4.5-2`](#rfc2131-4.4.5-2)

T1 MUST be earlier than T2 (§4.4.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestShortLeaseTimeRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L650) | unit/verify | not verified |
| negative | [`TestV4ServerTimersHonoredWhenOrdered`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_v4_timers_linux_test.go#L83) | unit/verify | mutant, verified |
| positive | [`TestRenewalTimersOrderedWithinLease`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L623) | unit/verify | not verified |
| positive | [`TestV4ServerTimersHonoredWhenOrdered`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_v4_timers_linux_test.go#L82) | unit/verify | mutant, verified |

### [`RFC2131-4.4.5-3`](#rfc2131-4.4.5-3)

T2, which, in turn, MUST be earlier than the time at which the client's lease will expire. (§4.4.5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-09 (independent auditor) after ae8ad2d589 (D-9: offerDNS lowers dnsOffer.leaseSec to shortLeaseSec 60 while the subnet's dns-source list reaches received with nothing usable) and 728c515223 (test edit). RFC 2131 Section 4.4.5: "T1 MUST be earlier than T2, which, in turn, MUST be earlier than the time at which the client's lease will expire." Server: buildOfferedReply writes option 51 from offer.leaseSec and T2 = offer.leaseSec*7/8 from the same value. TestRenewalTimersOrderedWithinLease now gives each of the 60/3600/86400/604800 cases an explicit configured-only dns-source list, pins option 51 to that lease (leaseOf, Fatalf on mismatch), and asserts T2 strictly below the lease the OFFER actually carries rather than the configured input; a fifth D-9 case (configured 86400, default list) pins option 51 to 60 and asserts T2 < 60, so a T2 computed from the configured lease while option 51 is shortened goes red. Negative unchanged: TestShortLeaseTimeRejected requires parseConfig to refuse lease-time 0 (config bound 60..604800, and D-9 only lowers a lease above 60, so no reply can carry a lease of 0). Client half (TestV4ServerTimersHonoredWhenOrdered over v4LeaseTimers: server T2 99 s and 95 s in a 100 s lease used, T2 at 100 s falls back to lease - lease/8) is unchanged and its revert records are current.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestShortLeaseTimeRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L655) | unit/verify | not verified |
| negative | [`TestV4ServerTimersHonoredWhenOrdered`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_v4_timers_linux_test.go#L85) | unit/verify | mutant, verified |
| positive | [`TestRenewalTimersOrderedWithinLease`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L627) | unit/verify | not verified |
| positive | [`TestV4ServerTimersHonoredWhenOrdered`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_v4_timers_linux_test.go#L84) | unit/verify | mutant, verified |

### [`RFC2131-3.1-8`](#rfc2131-3.1-8)

To help ensure that any BOOTP relay agents forward the DHCPREQUEST message to the same set of DHCP servers that received the original DHCPDISCOVER message, the DHCPREQUEST message MUST use the same value in the DHCP message header's 'secs' field and be sent to the same IP broadcast address as the original DHCPDISCOVER message. (§3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2131SelectingFramesOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_client_frames_integration_linux_test.go#L91) | unit/verify | not verified |

### [`RFC2131-4.1-12`](#rfc2131-4.1-12)

A server or relay agent sending or relaying a DHCP message directly to a DHCP client (i.e., not to a relay agent specified in the 'giaddr' field) SHOULD examine the BROADCAST bit in the 'flags' field. If this bit is set to 1, the DHCP message SHOULD be sent as an IP broadcast using an IP broadcast address (preferably 0xffffffff) as the IP destination address and the link-layer broadcast address as the link-layer destination address. (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOfferReachesClientHardware`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_delivery_test.go#L98) | unit/verify | mutant, verified |
| positive | [`TestOfferReachesClientHardware`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_delivery_test.go#L97) | unit/verify | mutant, verified |

### [`RFC2131-4.3.1-1`](#rfc2131-4.3.1-1)

The configuration parameters MUST be selected by applying the following rules in the order given below. (§4.3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-4.3.1-1, so there is no linked test.

### [`RFC2131-4.3.1-2`](#rfc2131-4.3.1-2)

-- IF the server has been explicitly configured with a default value for the parameter, the server MUST include that value in an appropriate option in the 'option' field, ELSE (§4.3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-08 (independent auditor) after 10e9995d31 and 47f14d5ede moved DHCP serving into segment.serve (segment.go) and turned dhcpHandler.handle into a test shim (segment_test.go) that builds a one-subnet segment whose device holds serverAddr(h) and calls segment.serve, the same function serveRequests and serveMulti call (register.go). Only newDHCPHandler lost its server-address argument in TestUnconfiguredParametersOmitted; the configured-value positive tag in it and TestRFC2131ConfiguredParameterValuesReturned (positive and negative, records on buildReply current) are unchanged. Prior judgement: positive: requested subnet mask, router, DNS and domain name each equal the configured bytes exactly (DNS now byte for byte, closing the length-only gap); negative: a request suggesting other values for all four still gets the configured ones, so a server echoing client-suggested values goes red. {single-polarity} correctly removed from the row

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2131ConfiguredParameterValuesReturned`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_identity_options_test.go#L185) | unit/verify | mutant, verified |
| positive | [`TestRFC2131ConfiguredParameterValuesReturned`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_identity_options_test.go#L170) | unit/verify | mutant, verified |
| positive | [`TestUnconfiguredParametersOmitted`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L717) | unit/verify | mutant, verified |

### [`RFC2131-4.3.1-3`](#rfc2131-4.3.1-3)

-- IF the server recognizes the parameter as a parameter defined in the Host Requirements Document, the server MUST include the default value for that parameter as given in the Host Requirements Document in an appropriate option in the 'option' field, ELSE (§4.3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-4.3.1-3, so there is no linked test.

### [`RFC2131-4.3.1-4`](#rfc2131-4.3.1-4)

The server MUST NOT return a value for that parameter, (§4.3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-08 (independent auditor) after 10e9995d31 and 47f14d5ede moved DHCP serving into segment.serve (segment.go) and turned dhcpHandler.handle into a test shim (segment_test.go) that builds a one-subnet segment whose device holds serverAddr(h) and calls segment.serve, the same function serveRequests and serveMulti call (register.go). Only newDHCPHandler lost its server-address argument; the bare handler still has no router, DNS or domain name, and both polarities (bare DISCOVER, and one whose parameter request list names 3, 6 and 15) still require no such option in the OFFER. Prior judgement: Forbidden: returning a value for a parameter the server has no value for (neither configured nor a Host Requirements default). TestUnconfiguredParametersOmitted builds a handler with no router, DNS or domain name configured; the negative tag sends a DISCOVER whose parameter request list explicitly names optRouter, optDNS and optDomainName and asserts askedCodes[code] is false for each, so any emitted option for them (including an empty or zero-valued one, since replyOptionCodes records presence by code) goes red. The positive tag asserts the same absence for an unrequested DISCOVER. None of the three has a Host Requirements default, so the ELSE branch applies.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestUnconfiguredParametersOmitted`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L702) | unit/verify | not verified |
| positive | [`TestUnconfiguredParametersOmitted`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L688) | unit/verify | mutant, verified |

### [`RFC2131-4.3.1-5`](#rfc2131-4.3.1-5)

The server MUST supply as many of the requested parameters as possible and MUST omit any parameters it cannot provide. (§4.3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-4.3.1-5, so there is no linked test.

### [`RFC2131-4.3.1-6`](#rfc2131-4.3.1-6)

The server MUST include each requested parameter only once unless explicitly allowed in the DHCP Options and BOOTP Vendor Extensions document. (§4.3.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: a requested parameter included more than once in a reply (no option ze emits is one the options document allows to repeat). TestEachParameterEmittedOnce counts every option code in the OFFER and ACK with replyOptionCounts and fails on n != 1 (positive); the negative tag sends a DISCOVER whose parameter request list repeats router, DNS and subnet mask, carries a second PRL and an echoed router option, to both a plain and a PXE server, and fails on any option count other than 1, so a duplicated parameter goes red.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestEachParameterEmittedOnce`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L764) | unit/verify | not verified |
| positive | [`TestEachParameterEmittedOnce`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L743) | unit/verify | mutant, verified |

### [`RFC2131-4.3.1-7`](#rfc2131-4.3.1-7)

o Any parameters specific to this client's class (as identified by the contents of the 'vendor class identifier' option in the DHCPDISCOVER or DHCPREQUEST message), e.g., as configured by the network administrator; the parameters MUST be identified by an exact match between the client's vendor class identifiers and the client's classes identified in the server, (§4.3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-4.3.1-7, so there is no linked test.

### [`RFC2131-4.4.1-1`](#rfc2131-4.4.1-1)

The client MUST include its hardware address in the 'chaddr' field, if necessary for delivery of DHCP reply messages. (§4.4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2131SelectingFramesOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_client_frames_integration_linux_test.go#L100) | unit/verify | not verified |

### [`RFC2131-4.4.2-1`](#rfc2131-4.4.2-1)

The client MUST insert its known network address as a 'requested IP address' option in the DHCPREQUEST message. (§4.4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-4.4.2-1, so there is no linked test.

### [`RFC2131-4.4.2-2`](#rfc2131-4.4.2-2)

The client MUST NOT include a 'server identifier' in the DHCPREQUEST message. (§4.4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-4.4.2-2, so there is no linked test.

### [`RFC2131-4.4.3-1`](#rfc2131-4.4.3-1)

DHCPINFORM messages MUST be directed to the 'DHCP server' UDP port (§4.4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-4.4.3-1, so there is no linked test.

### [`RFC2131-4.3.2-5`](#rfc2131-4.3.2-5)

This message MUST be broadcast to the 0xffffffff IP broadcast address. (§4.3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDHCPv4ExtendIgnoresServerEchoesOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L499) | unit/verify | mutant, verified |
| positive | [`TestDHCPv4RebindAcceptsAnyServerOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L372) | unit/verify | mutant, verified |

### [`RFC2131-4.4.5-5`](#rfc2131-4.4.5-5)

If the client is given a new network address, it MUST NOT continue using the previous network address (§4.4.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDHCPv4RenewsRepeatedlyOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L324) | unit/verify | mutant, verified |
| positive | [`TestDHCPv4RenewalMovesToNewAddressOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L569) | unit/verify | mutant, verified |

### [`RFC2131-4.4.5-6`](#rfc2131-4.4.5-6)

The client MUST NOT include a 'server identifier' in the DHCPREQUEST message. (§4.4.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDHCPv4ExtendIgnoresServerEchoesOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L493) | unit/verify | mutant, verified |
| positive | [`TestDHCPv4RenewIsUnicastToServer`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L432) | unit/verify | mutant, verified |

### [`RFC2131-4.4.5-7`](#rfc2131-4.4.5-7)

The client MUST NOT include a 'server identifier' in the DHCPREQUEST message. (§4.4.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDHCPv4ExtendIgnoresServerEchoesOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L503) | unit/verify | mutant, verified |
| positive | [`TestDHCPv4RebindAcceptsAnyServerOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_lease_maintenance_integration_linux_test.go#L382) | unit/verify | mutant, verified |

### [`RFC2131-3.2-3`](#rfc2131-3.2-3)

As the client has not received its network address, it MUST NOT fill in the 'ciaddr' field. (§3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-3.2-3, so there is no linked test.

### [`RFC2131-4.4-1`](#rfc2131-4.4-1)

Vendor class identifier MAY MAY MUST NOT (§4.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-4.4-1, so there is no linked test.

### [`RFC2131-4.4-2`](#rfc2131-4.4-2)

Requested IP address MAY MUST (in MUST (DISCOVER) SELECTING or (DHCPDECLINE), (§4.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-4.4-2, so there is no linked test.

### [`RFC2131-4.4-3`](#rfc2131-4.4-3)

Server identifier MUST NOT MUST (after MUST SELECTING) (§4.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-4.4-3, so there is no linked test.

### [`RFC2131-4.3.2-6`](#rfc2131-4.3.2-6)

The DHCP server SHOULD check 'ciaddr' for correctness before replying to the DHCPREQUEST. (§4.3.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRebindingChecksCiaddr`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L874) | unit/verify | mutant, verified |
| positive | [`TestRebindingChecksCiaddr`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_test.go#L862) | unit/verify | mutant, verified |

### [`RFC2131-4.4.5-8`](#rfc2131-4.4.5-8)

In both RENEWING and REBINDING states, if the client receives no response to its DHCPREQUEST message, the client SHOULD wait one-half of the remaining time until T2 (in RENEWING state) and one-half of the remaining lease time (in REBINDING state), down to a minimum of 60 seconds, before retransmitting the DHCPREQUEST message. (§4.4.5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestV4RetransmitSchedule`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_v4_timers_linux_test.go#L36) | unit/verify | mutant, verified |
| positive | [`TestV4RetransmitSchedule`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_v4_timers_linux_test.go#L32) | unit/verify | mutant, verified |

### [`RFC2131-3-2`](#rfc2131-3-2)

One particular option - the "DHCP message type" option - must be included in every DHCP message. (§3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestMessageTypeInEveryReply`](https://github.com/ze-software/ze/blob/main/internal/plugins/dhcpserver/rfc2131_msgtype_test.go#L28) | unit/verify | mutant, verified |

### [`RFC2131-3.6-1`](#rfc2131-3.6-1)

A client with multiple network interfaces must use DHCP through each interface independently to obtain configuration information parameters for those separate interfaces. (§3.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2131ClientRunsDHCPOnEachInterfaceIndependently`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_dhcp_multiiface_integration_linux_test.go#L63) | unit/verify | mutant, verified |

### [`RFC2131-4.1-16`](#rfc2131-4.1-16)

DHCP messages broadcast by a client prior to that client obtaining its IP address must have the source address field in the IP header set to 0. (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC2131SelectingFramesOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_client_frames_integration_linux_test.go#L104) | unit/verify | not verified |

### [`RFC2131-4.4.1-4`](#rfc2131-4.4.1-4)

If the 'xid' of an arriving DHCPOFFER message does not match the 'xid' of the most recent DHCPDISCOVER message, the DHCPOFFER message must be silently discarded. Any arriving DHCPACK messages must be silently discarded. (§4.4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC2131SelectingDiscardsStrayAnswersOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_client_frames_integration_linux_test.go#L244) | unit/verify | not verified |
| positive | [`TestRFC2131SelectingDiscardsStrayAnswersOnVeth`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc2131_client_frames_integration_linux_test.go#L243) | unit/verify | not verified |

### [`RFC2131-4.3.1-10`](#rfc2131-4.3.1-10)

The server must also choose an expiration time for the lease, as follows: (§4.3.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC2131-4.3.1-10, so there is no linked test.

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-29 |
| Register | prose |
| Source | standards/rfc/full/rfc2131.txt |
| Source fingerprint | 034052024822fc6a |
| Record | standards/rfc/extraction/rfc2131.json |
| Mapped sentences | 59 |
| Declined as scope | 31 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | reviewed | not stated |
| `1` | not stated | 0 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `1.2` | not stated | 0 | reviewed | not stated |
| `1.3` | not stated | 2 | reviewed | not stated |
| `1.4` | not stated | 3 | reviewed | not stated |
| `1.5` | not stated | 0 | reviewed | not stated |
| `1.6` | not stated | 7 | reviewed | not stated |
| `2` | not stated | 6 | reviewed | not stated |
| `2.1` | not stated | 0 | reviewed | not stated |
| `2.2` | not stated | 0 | reviewed | not stated |
| `3` | not stated | 2 | reviewed | not stated |
| `3.1` | not stated | 5 | reviewed | not stated |
| `3.2` | not stated | 6 | reviewed | not stated |
| `3.3` | not stated | 0 | reviewed | not stated |
| `3.4` | not stated | 1 | reviewed | not stated |
| `3.5` | not stated | 2 | reviewed | not stated |
| `3.6` | not stated | 1 | reviewed | not stated |
| `3.7` | not stated | 1 | reviewed | not stated |
| `4` | not stated | 0 | reviewed | not stated |
| `4.1` | not stated | 13 | reviewed | not stated |
| `4.2` | not stated | 3 | reviewed | not stated |
| `4.3` | not stated | 0 | reviewed | not stated |
| `4.3.1` | not stated | 10 | reviewed | not stated |
| `4.3.2` | not stated | 10 | reviewed | not stated |
| `4.3.3` | not stated | 1 | reviewed | not stated |
| `4.3.4` | not stated | 0 | reviewed | not stated |
| `4.3.5` | not stated | 1 | reviewed | not stated |
| `4.3.6` | not stated | 1 | reviewed | not stated |
| `4.4` | not stated | 0 | reviewed | not stated |
| `4.4.1` | not stated | 7 | reviewed | not stated |
| `4.4.2` | not stated | 2 | reviewed | not stated |
| `4.4.3` | not stated | 1 | reviewed | not stated |
| `4.4.4` | not stated | 0 | reviewed | not stated |
| `4.4.5` | not stated | 5 | reviewed | not stated |
| `4.4.6` | not stated | 0 | reviewed | not stated |
| `5` | not stated | 0 | reviewed | not stated |
| `6` | not stated | 0 | reviewed | not stated |
| `7` | not stated | 0 | reviewed | not stated |
| `8` | not stated | 0 | reviewed | not stated |
| `A` | not stated | 0 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `1.3:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | section 1.3 describes which parameters a newly initialized client needs; the lowercase 'required' states a fact and directs no implementation | Not all of these parameters are required for a newly initialized client. |
| `1.3:2` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | a permission ('may negotiate') reached only through the lowercase 'required'; it directs no behavior | A client and server may negotiate for the transmission of only those parameters required by the client or specific to a particular subnet. |
| `1.4:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | the bullet heading of the RFC 2119 keyword glossary, quoting the word itself rather than stating an obligation | o "MUST" |
| `1.4:2` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | RFC 2119 boilerplate defining what the word MUST means in this document | This word or the adjective "REQUIRED" means that the item is an absolute requirement of this specification. |
| `1.4:3` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | the bullet heading of the RFC 2119 keyword glossary, quoting the words MUST NOT rather than stating an obligation | o "MUST NOT" |
| `1.6:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | section 1.6 introduces this list as 'general design goals for DHCP'; the lowercase must states a goal of the protocol design that sections 3 and 4 turn into obligations, and directs no implementation by itself | DHCP must allow local system administrators control over configuration parameters where desired; e.g., local system administrators should be able to enforce local policies concerning allocation and access to local resources where desired. o Clients should require no manual configuration. |
| `1.6:2` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | section 1.6 introduces this list as 'general design goals for DHCP'; working across routers is a goal the relay rules of sections 4.1 and 4.3 realize, and the sentence directs no implementation by itself | To allow for scale and economy, DHCP must work across routers or through the intervention of BOOTP relay agents. |
| `1.6:3` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | section 1.6 introduces this list as 'general design goals for DHCP'; the client's handling of several DHCPOFFERs is specified in sections 3.1 and 4.4.1, and this goal directs no implementation by itself | o A DHCP client must be prepared to receive multiple responses to a request for configuration parameters. |
| `1.6:4` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | section 1.6 introduces this list as 'general design goals for DHCP'; coexistence with static hosts is a design goal and directs no implementation | o DHCP must coexist with statically configured, non-participating hosts and with existing network protocol implementations. |
| `1.6:5` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | section 1.6 introduces this list as 'general design goals for DHCP'; relay interoperation is a design goal whose obligations belong to RFC 951 and RFC 1542 and to the section 4 relay rules | o DHCP must interoperate with the BOOTP relay agent behavior as described by RFC 951 and by RFC 1542 [21]. |
| `1.6:6` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | section 1.6 introduces this list as 'general design goals for DHCP'; BOOTP client service is a design goal whose obligations are in section 4 and RFC 1534 | o DHCP must provide service to existing BOOTP clients. |
| `1.6:7` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | the lead-in 'DHCP must:' to the section 1.6 list of 'design goals specific to the transmission of the network layer parameters'; it states protocol design goals and directs no implementation | DHCP must: |
| `2:4` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | the sentence opens 'This requirement implies' and restates the 312-octet options obligation as a 576-octet message; site 2:3 maps it | This requirement implies that a DHCP client must be prepared to receive a message of up to 576 octets, the minimum IP datagram size an IP host must be prepared to accept [3]. |
| `2:6` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | the figure legend for the 'flags' field restates the same obligation as the section 2 sentence 'They MUST be set to zero by clients and ignored by servers and relay agents' | MBZ: MUST BE ZERO (reserved for future use) |
| `3:2` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | the sentence points at the per-message option tables of sections 4.3.1 and 4.4.1, whose rows RFC2131-4.3-1 to 4.3-9 and RFC2131-4.4-1 to 4.4-3 carry the obligations; it states none of its own | Additional options may be allowed, required, or not allowed, depending on the DHCP message type. |
| `3.2:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | section 3.2 restates for the INIT-REBOOT DHCPREQUEST the section 2 obligation that a client which uses a 'client identifier' in one message uses that same identifier in all subsequent messages | If the client used a 'client identifier' to obtain its address, the client MUST use the same 'client identifier' in the DHCPREQUEST message. |
| `3.2:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | section 3.2 and section 4.3.2 carry the same sentence word for word; site 4.3.2:6 maps it | The server MUST broadcast the DHCPNAK message to the 0xffffffff broadcast address because the client may not have a correct network address or subnet mask, and the client may not be answering ARP requests. |
| `3.2:5` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | section 3.2 restates the section 3.1 obligation to send a DHCPDECLINE when the client detects the assigned address is already in use; site 3.1:4 maps it | If the client detects that the IP address in the DHCPACK message is already in use, the client MUST send a DHCPDECLINE message to the server and restarts the configuration process by requesting a new network address. |
| `3.2:6` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | section 3.2 makes reuse of a remembered address optional: "If a client remembers and wishes to reuse a previously allocated network address, a client may choose to omit some of the steps described in the previous section." ze's DHCPv4 client never enters INIT-REBOOT (every acquisition is a full DORA through client.Request in internal/plugins/iface/dhcp/dhcp_v4_linux.go), so it never holds the remembered address this DHCPNAK rule withdraws; the Support remaining row discloses the absent state | It must instead request a new address by restarting the configuration process, this time using the (non-abbreviated) procedure described in section 3.1. |
| `3.5:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | the parenthetical places the option overload flags in the 'options' field, which section 4.1 states as the 'option overload' option appearing in the 'options' field; site 4.1:6 maps it | In this case, two additional options flags (which must appear in the 'options' field of the message) indicate that the 'file' and 'sname' fields are to be used for options. |
| `3.7:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | section 3.7 restates for a client that cannot reach a server the section 4.4.5 obligation that a client whose lease expires with no DHCPACK stops using the address at once; site 4.4.5:4 maps it | If the lease expires before the client can contact a DHCP server, the client must immediately discontinue use of the previous network address and may inform local users of the problem. |
| `4.2:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | 'DHCP servers are not required to respond' grants a server discretion and directs no behavior | DHCP servers are not required to respond to every DHCPDISCOVER and DHCPREQUEST message they receive. |
| `4.3.1:5` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | 'The server MUST return to the client:' is the lead-in to the ordered selection rules the previous sentence already binds; site 4.3.1:4 maps it | The server MUST return to the client: |
| `4.3.2:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | section 4.3.2 restates the section 2 'same client identifier in all subsequent messages' obligation; site 2:2 maps it | If the client uses a 'client identifier' in a DHCPREQUEST message, it MUST use that same 'client identifier' in all subsequent messages. |
| `4.3.2:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | section 4.3.2 restates the section 3.5 obligation to carry the requested-parameter list into subsequent messages; site 3.5:1 maps it | If the client included a list of requested parameters in a DHCPDISCOVER message, it MUST include that list in all subsequent messages. |
| `4.3.2:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | the SELECTING row of the section 4.3.2 field list restates Table 4, whose SELECTING obligations RFC2131-3.1-1 and RFC2131-3.1-2 already carry, and whose 'ciaddr MUST be zero' clause RFC2131-3.2-1 carries | Client inserts the address of the selected server in 'server identifier', 'ciaddr' MUST be zero, 'requested IP address' MUST be filled in with the yiaddr value from the chosen DHCPOFFER. |
| `4.3.2:9` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | the REBINDING row repeats the RENEWING row word for word; site 4.3.2:8 maps it | 'server identifier' MUST NOT be filled in, 'requested IP address' option MUST NOT be filled in, 'ciaddr' MUST be filled in with client's IP address. |
| `4.3.6:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Table 4 itself, whose per-state obligations RFC2131-3.1-1 through RFC2131-3.1-5 already carry | --------------------------------------------------------------------- \| \|INIT-REBOOT \|SELECTING \|RENEWING \|REBINDING \| --------------------------------------------------------------------- \|broad/unicast \|broadcast \|broadcast \|unicast \|broadcast \| \|server-ip \|MUST NOT \|MUST \|MUST NOT \|MUST NOT \| \|requested-ip \|MUST \|MUST \|MUST NOT \|MUST NOT \| \|ciaddr \|zero \|zero \|IP address \|IP address\| --------------------------------------------------------------------- |
| `4.4.1:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | section 4.4.1 restates the section 3.5 obligation to carry the requested-parameter list into subsequent messages; site 3.5:1 maps it | If the client included a list of requested parameters in a DHCPDISCOVER message, it MUST include that list in all subsequent messages. |
| `4.4.1:6` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | section 4.4.1 makes the ARP request optional: "if the client is on a network that supports ARP, the client may issue an ARP request for the suggested request." ze's client issues none (handleV4Lease in internal/plugins/iface/dhcp/dhcp_v4_linux.go installs the ACKed address directly), so the rule for the ARP request's sender fields governs no code path; the Support remaining row discloses the absent probe | When broadcasting an ARP request for the suggested address, the client must fill in its own hardware address as the sender's hardware address, and 0 as the sender's IP address, to avoid confusing ARP caches in other hosts on the same subnet. |
| `4.4.1:7` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | section 4.4.1 restates the section 3.1 obligation to send a DHCPDECLINE when the address appears to be in use; site 3.1:4 maps it | If the network address appears to be in use, the client MUST send a DHCPDECLINE message to the server. |

## Superseded

No document obsoletes RFC 2131, so its obligations are stated where they were written.
