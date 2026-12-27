# RFC 7166 - Supporting Authentication Trailer for OSPFv3

OSPFv3 authentication trailer. Every requirement listed for RFC 7166, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 0 | of 17 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 17 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 17 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 17 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 0 | 0 of 0 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 17 | of 17 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Audit verdicts | 2 | of 17 mandatory requirements reviewed | 2 weak, wrong or unimplemented, 0 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 17 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 17 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 17 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 17 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 17 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 17 | of 34 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 17 mandatory requirements: they add up to 17. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Audit verdicts | bad | RED on the first weak, wrong or unimplemented verdict, amber while a verdict is no longer current or a mandatory requirement is unreviewed, green when every one is judged sound and current |
| Mandatory requirements (MUST level) | outlined | outlined, with no colored edge: it is the total the other cards are counted against, not a measure, and a larger one is neither good news nor bad |

## At a glance

| Field | Value |
|---|---|
| Public row | OSPFv3 authentication trailer |
| Automatic checks | Included |
| Requirements | 34 |
| Mandatory requirements (MUST level) | 17 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 19 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 0 |
| Tests linked to requirements | 0 |
| Recorded audit verdicts | 2 |
| Fault test records | 0 |
| Summary | `standards/rfc/short/rfc7166.md` |
| Requirement table | `standards/rfc/requirements/rfc7166.md` |
| RFC text | `standards/rfc/full/rfc7166.txt` |

## Automatic checks

Included in automatic checks: Supporting Authentication Trailer for OSPFv3 (RFC 7166): all 17 MUST/MUST NOT are gap -- the OSPFv3 Authentication Trailer is unimplemented (no AT-bit in v3 Options, no SA-ID/64-bit-sequence/HMAC trailer, no IPv6-source-bound digest, no receive-side verification). OSPFv3 ships only transmit checksum-omission hooks; cryptographic auth is the separate OSPFv2 path (RFC 2328/5709/7474). rfc-status row Unsupported; each gap cites its absence producer

## Published support status

**Area:** OSPFv3 authentication trailer

**Test verification:** 0 of 17 MUST proven

**Evidence:** -

**Unmet:** RFC7166-2.1-1, RFC7166-3-3, RFC7166-3-6, RFC7166-4.1-2, RFC7166-4.1-3, RFC7166-4.1-4, RFC7166-4.1-5, RFC7166-4.1.1-1, RFC7166-4.2-3, RFC7166-4.2-4, RFC7166-4.3-1, RFC7166-4.3-4, RFC7166-4.4-1, RFC7166-4.6-1, RFC7166-4.6-3, RFC7166-4.6-4, RFC7166-4.6-5, RFC7166-4.6-6, RFC7166-4.6-7


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 0 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 17 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **17** | every mandatory requirement appears in exactly one group above |

**Annotated (including scoped evidence) (17):** [`RFC7166-2.1-1`](#rfc7166-2.1-1), [`RFC7166-3-3`](#rfc7166-3-3), [`RFC7166-3-6`](#rfc7166-3-6), [`RFC7166-4.1-2`](#rfc7166-4.1-2), [`RFC7166-4.1-3`](#rfc7166-4.1-3), [`RFC7166-4.1-4`](#rfc7166-4.1-4), [`RFC7166-4.1-5`](#rfc7166-4.1-5), [`RFC7166-4.1.1-1`](#rfc7166-4.1.1-1), [`RFC7166-4.2-3`](#rfc7166-4.2-3), [`RFC7166-4.2-4`](#rfc7166-4.2-4), [`RFC7166-4.3-1`](#rfc7166-4.3-1), [`RFC7166-4.3-4`](#rfc7166-4.3-4), [`RFC7166-4.4-1`](#rfc7166-4.4-1), [`RFC7166-4.6-1`](#rfc7166-4.6-1), [`RFC7166-4.6-3`](#rfc7166-4.6-3), [`RFC7166-4.6-5`](#rfc7166-4.6-5), [`RFC7166-4.6-6`](#rfc7166-4.6-6)

## Figures

- **MUST bar**: Not built 17
- **Overview bar**: Not assessed 15, Not built 19

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 17 |
| MUST rows kept (the MUST bar) | 17 |
| Ze verified | 0 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 17 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 17 |
| SHOULD verified | 0 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 15 |
| SHOULD not built | 2 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc7166.json](../../../../../data/rfc/rfc7166.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC7166-2.1-1` | OSPFv3 routers MUST set the AT-bit in OSPFv3 Hello and Database Description packets to indicate that all the packets on this link will include an Authentication Trailer. (§2.1) | MUST | 2.1 - AT-Bit | **positive:** no positive test. **negative:** no negative test. **{gap}:** no AT-bit exists in the OSPFv3 Options bitset -- internal/plugins/ospf/v3/types/options.go:14-23 defines only V6/E/N/R/AF, and the Hello/DD encoders internal/plugins/ospf/v3/packet/hello.go:88 and dbdesc.go:73 never set one, so no Authentication Trailer is emitted |
| `RFC7166-3-3` | When a new key replaces an old key, the KeyStartGenerate time for the new key MUST be less than or equal to the KeyStopGenerate time of the old key. (§3) | MUST | 3 - OSPFv3 Security Association | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze has no OSPFv3 Security Association carrying the RFC 7166 KeyStartAccept/KeyStartGenerate/KeyStopGenerate/KeyStopAccept lifetimes -- the only key model is the OSPFv2 send-lifetime pair in internal/plugins/ospf/auth_keystore.go:29-32, and refuseRolloverGap internal/plugins/ospf/config_auth.go:292 orders OSPFv2 send-lifetimes only |
| `RFC7166-3-6` | In the event that the last key associated with an interface expires, the network operator SHOULD be notified, and the OSPFv3 packet MUST NOT be transmitted unauthenticated. (§3) | MUST NOT | 3 - OSPFv3 Security Association | **positive:** no positive test. **negative:** no negative test. **{gap}:** no OSPFv3 Authentication Trailer is ever produced -- internal/plugins/ospf/auth_wiring.go:28 signPacket appends the OSPFv2 trailer via internal/plugins/ospf/packet/auth_verify.go:157, so there is no OSPFv3 authenticated-transmit path whose key expiry this could govern; the never-revert selection in auth_keystore.go:281-286 is OSPFv2-only |
| `RFC7166-4.1-2` | This field is reserved. It SHOULD be set to 0 when sending protocol packets and MUST be ignored when receiving protocol packets. (§4.1) | MUST | 4.1 - Authentication Trailer fields | **positive:** no positive test. **negative:** no negative test. **{gap}:** no OSPFv3 trailer decoder exists -- the only receive-side auth verify internal/plugins/ospf/auth_wiring.go:56 verifyPacket delegates to internal/plugins/ospf/auth_keystore.go:330 which decodes an OSPFv2 common header, so an OSPFv3 trailer Reserved field is never parsed |
| `RFC7166-4.1-3` | The 64-bit sequence number MUST be incremented for every OSPFv3 packet sent by the OSPFv3 router. (§4.1) | MUST | 4.1 - Authentication Trailer fields | **positive:** no positive test. **negative:** no negative test. **{gap}:** the 64-bit ESN counter in internal/plugins/ospf/auth_keystore.go:304-314 feeds the OSPFv2 packet.Sign trailer, not an OSPFv3 trailer; no OSPFv3 Cryptographic Sequence Number field is ever written |
| `RFC7166-4.1-4` | Upon reception, the sequence number MUST be greater than the sequence number in the last accepted OSPFv3 packet of the same OSPFv3 packet type from the sending OSPFv3 neighbor. (§4.1) | MUST | 4.1 - Authentication Trailer fields | **positive:** no positive test. **negative:** no negative test. **{gap}:** the per-packet-type strictly-greater replay check internal/plugins/ospf/auth_keystore.go:352-361 runs only inside the OSPFv2 verify path; there is no OSPFv3 trailer receive path to which it applies |
| `RFC7166-4.1-5` | OSPFv3 routers implementing this specification MUST use available mechanisms to preserve the sequence number's strictly increasing property for the deployed life of the OSPFv3 router (including cold restarts). (§4.1) | MUST | 4.1 - Authentication Trailer fields | **positive:** no positive test. **negative:** no negative test. **{gap}:** the persisted boot-count mechanism internal/plugins/ospf/auth_keystore.go:115 loadOSPFBootCount seeds the OSPFv2 ESN sequence only; no OSPFv3 trailer sequence is emitted for it to protect |
| `RFC7166-4.1.1-1` | If by some chance the OSPFv3 router is deployed long enough that there is a possibility that the 64-bit sequence number may wrap, all keys, independent of their key distribution mechanism, MUST be reset to avoid the possibility of replay attacks. (§4.1.1) | MUST | 4.1.1 - Sequence Number Wrap | **positive:** no positive test. **negative:** no negative test. **{gap}:** no OSPFv3 trailer or its 64-bit sequence exists to wrap -- internal/plugins/ospf/auth_keystore.go:311-314 only bumps bootCount on the OSPFv2 ESN low-word wrap and performs no key reset |
| `RFC7166-4.2-3` | o For received OSPFv3 packets including an OSPFv3 Authentication Trailer, OSPFv3 header checksum verification MUST be omitted. (§4.2) | MUST | 4.2 - Checksum handling | **positive:** no positive test. **negative:** no negative test. **{gap}:** the receive path never detects an OSPFv3 Authentication Trailer, so it cannot conditionally omit header-checksum verification; only the transmit-side checksum-omission hook exists at internal/plugins/ospf/v3/packet/checksum.go:165-167 and internal/plugins/ospf/v3/packet/header.go:277-280 |
| `RFC7166-4.2-4` | o For received OSPFv3 packets including an LLS data block and OSPFv3 Authentication Trailer, LLS data block checksum verification MUST be omitted. (§4.2) | MUST | 4.2 - Checksum handling | **positive:** no positive test. **negative:** no negative test. **{gap}:** the OSPFv3 codec implements no LLS data block -- there is no LLS type under internal/plugins/ospf/v3/packet/ -- and no trailer receive path, so there is no LLS checksum to conditionally omit |
| `RFC7166-4.3-1` | implementations of this specification MUST include support for at least HMAC-SHA-256 (§4.3) | MUST | 4.3 - Cryptographic Authentication algorithms | **positive:** no positive test. **negative:** no negative test. **{gap}:** the HMAC-SHA-256 primitive exists only for the OSPFv2 trailer at internal/plugins/ospf/packet/auth_verify.go:69 and :120; no OSPFv3 Authentication Trailer wires any algorithm |
| `RFC7166-4.3-4` | Implementations of this specification MUST use HMAC-SHA-256 as the default authentication algorithm. (§4.3) | MUST | 4.3 - Cryptographic Authentication algorithms | **positive:** no positive test. **negative:** no negative test. **{gap}:** no OSPFv3 trailer means no OSPFv3 default algorithm; the OSPFv2 keychain algorithm is operator-selected per key at internal/plugins/ospf/auth_keystore.go:239-252 with no HMAC-SHA-256 default |
| `RFC7166-4.4-1` | In order to prevent cross-protocol replay attacks for protocols sharing common keys, the two-octet OSPFv3 Cryptographic Protocol ID is appended to the Authentication Key prior to use. Other protocols using Cryptographic Authentication as specified herein MUST similarly append their respective Cryptographic Protocol IDs to their keys in this step. (§4.4) | MUST | 4.4 - Cryptographic Authentication procedure | **positive:** no positive test. **negative:** no negative test. **{gap}:** only the OSPFv2 Cryptographic Protocol ID 0x0001 is appended, and only for the OSPFv2 AuType-3 trailer at internal/plugins/ospf/packet/auth_verify.go:38 and :195; there is no OSPFv3 Cryptographic Protocol ID constant or OSPFv3 trailer to apply it to |
| `RFC7166-4.6-1` | Due to the placement of the AT following the LLS data block and the fact that the LLS data block is included in the Cryptographic Authentication computation, OSPFv3 routers supporting this specification MUST minimally support examining the L-bit in the OSPFv3 options and using the length in the LLS data block to access the AT. (§4.6) | MUST | 4.6 - Packet reception | **positive:** no positive test. **negative:** no negative test. **{gap}:** the OSPFv3 codec parses no LLS block, defines no L-bit in internal/plugins/ospf/v3/types/options.go:14-23, and defines no trailer, so it cannot locate an Authentication Trailer past an LLS block |
| `RFC7166-4.6-3` | If the cryptographic sequence number in the AT is less than or equal to the last sequence number in the last OSPFv3 packet of the same OSPFv3 type successfully received from the neighbor, the OSPFv3 packet MUST be dropped (§4.6) | MUST | 4.6 - Packet reception | **positive:** no positive test. **negative:** no negative test. **{gap}:** the seq<=last drop at internal/plugins/ospf/auth_keystore.go:357-359 is reached only via the OSPFv2 verify path; no OSPFv3 trailer receive path exists |
| `RFC7166-4.6-5` | The calculated data is compared with the received authentication data in the Authentication Trailer. If the two do not match, the packet MUST be discarded (§4.6) | MUST | 4.6 - Packet reception | **positive:** no positive test. **negative:** no negative test. **{gap}:** the constant-time digest compare at internal/plugins/ospf/packet/auth_verify.go:242 and :263 verifies the OSPFv2 trailer only; there is no OSPFv3 trailer digest to verify |
| `RFC7166-4.6-6` | After the OSPFv3 packet has been successfully authenticated, implementations MUST store the 64-bit cryptographic sequence number for each OSPFv3 packet type received from the neighbor. (§4.6) | MUST | 4.6 - Packet reception | **positive:** no positive test. **negative:** no negative test. **{gap}:** the recvSeq high-water store keyed by packet type at internal/plugins/ospf/auth_keystore.go:352-361 records OSPFv2-trailer sequences only; no OSPFv3 trailer sequence is ever received to store |
| `RFC7166-3-1` | In order to achieve smooth key transition, KeyStartAccept SHOULD be less than KeyStartGenerate (§3) | SHOULD | 3 - OSPFv3 Security Association | **positive:** no positive test. **negative:** no negative test |
| `RFC7166-3-2` | KeyStopGenerate SHOULD be less than KeyStopAccept (§3) | SHOULD | 3 - OSPFv3 Security Association | **positive:** no positive test. **negative:** no negative test |
| `RFC7166-3-4` | Key storage SHOULD persist across a system restart, warm or cold, to avoid operational issues. (§3) | SHOULD | 3 - OSPFv3 Security Association | **positive:** no positive test. **negative:** no negative test |
| `RFC7166-3-5` | In the event that the last key associated with an interface expires, the network operator SHOULD be notified (§3) | SHOULD | 3 - OSPFv3 Security Association | **positive:** no positive test. **negative:** no negative test |
| `RFC7166-4.1-1` | This field is reserved. It SHOULD be set to 0 when sending protocol packets (§4.1) | SHOULD | 4.1 - Authentication Trailer fields | **positive:** no positive test. **negative:** no negative test |
| `RFC7166-4.2-1` | the OSPFv3 header checksum SHOULD be set to 0 prior to computation of the OSPFv3 Authentication Trailer message digest (§4.2) | SHOULD | 4.2 - Checksum handling | **positive:** no positive test. **negative:** no negative test |
| `RFC7166-4.2-2` | the OSPFv3 LLS data block checksum SHOULD be set to 0 prior to computation of the OSPFv3 Authentication Trailer message digest (§4.2) | SHOULD | 4.2 - Checksum handling | **positive:** no positive test. **negative:** no negative test |
| `RFC7166-4.3-2` | SHOULD include support for HMAC-SHA-1 (§4.3) | SHOULD | 4.3 - Cryptographic Authentication algorithms | **positive:** no positive test. **negative:** no negative test |
| `RFC7166-4.6-2` | It is RECOMMENDED that OSPFv3 routers supporting this specification fully support OSPFv3 Link-Local Signaling (§4.6) | RECOMMENDED | 4.6 - Packet reception | **positive:** no positive test. **negative:** no negative test |
| `RFC7166-4.6-4` | If the cryptographic sequence number in the AT is less than or equal to the last sequence number in the last OSPFv3 packet of the same OSPFv3 type successfully received from the neighbor, the OSPFv3 packet MUST be dropped, and an error event SHOULD be logged. (§4.6) | SHOULD | 4.6 - Packet reception | **positive:** no positive test. **negative:** no negative test. **{gap}:** no OSPFv3 Authentication Trailer is received, so no sequence-number drop happens and no error event is logged for one. internal/plugins/ospf/auth_wiring.go::installAuthHooks returns before installing the verifier on an engine whose codec is not v4Codec, and the drop it guards, internal/plugins/ospf/auth_keystore.go::replayedSequence, serves the OSPFv2 trailer only |
| `RFC7166-4.6-7` | If the two do not match, the packet MUST be discarded, and an error event SHOULD be logged. (§4.6) | SHOULD | 4.6 - Packet reception | **positive:** no positive test. **negative:** no negative test. **{gap}:** no OSPFv3 Authentication Trailer digest is computed or compared, so no mismatch is detected and no error event is logged for one. internal/plugins/ospf/auth_wiring.go::installAuthHooks returns before installing the verifier on an engine whose codec is not v4Codec, and internal/plugins/ospf/packet/auth_verify.go compares the OSPFv2 trailer digest only |
| `RFC7166-5-1` | All OSPFv3 routers participating on a link SHOULD be migrated to OSPFv3 authentication at the same time. (§5) | SHOULD | 5 - Migration | **positive:** no positive test. **negative:** no negative test |
| `RFC7166-6-1` | Deployments SHOULD use sufficiently long and random values for the Authentication Key so that guessing and other cryptographic attacks on the key are not feasible in their environments. (§6) | SHOULD | 6 - Security Considerations | **positive:** no positive test. **negative:** no negative test |
| `RFC7166-6-2` | it is RECOMMENDED that Authentication Keys incorporate at least 128 pseudorandom bits to minimize the risk of such attacks (§6) | RECOMMENDED | 6 - Security Considerations | **positive:** no positive test. **negative:** no negative test |
| `RFC7166-6-3` | management systems SHOULD support hexadecimal input of Authentication Keys (§6) | SHOULD | 6 - Security Considerations | **positive:** no positive test. **negative:** no negative test |
| `RFC7166-4.3-3` | MAY also include support for HMAC-SHA-384 and HMAC-SHA-512 (§4.3) | MAY | 4.3 - Cryptographic Authentication algorithms | **positive:** no positive test. **negative:** no negative test |
| `RFC7166-5-2` | an OSPFv3 router implementing this specification MAY implement a transition mode where it includes the Authentication Trailer in transmitted packets but does not verify this information in received packets (§5) | MAY | 5 - Migration | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC7166-2.1-1`](#rfc7166-2.1-1) OSPFv3 routers MUST set the AT-bit in OSPFv3 Hello and Database Description packets to indicate that all the packets on this link will include an Authentication Trailer. (§2.1) | {gap}, no test | no AT-bit exists in the OSPFv3 Options bitset -- internal/plugins/ospf/v3/types/options.go:14-23 defines only V6/E/N/R/AF, and the Hello/DD encoders internal/plugins/ospf/v3/packet/hello.go:88 and dbdesc.go:73 never set one, so no Authentication Trailer is emitted |
| [`RFC7166-3-3`](#rfc7166-3-3) When a new key replaces an old key, the KeyStartGenerate time for the new key MUST be less than or equal to the KeyStopGenerate time of the old key. (§3) | {gap}, no test | ze has no OSPFv3 Security Association carrying the RFC 7166 KeyStartAccept/KeyStartGenerate/KeyStopGenerate/KeyStopAccept lifetimes -- the only key model is the OSPFv2 send-lifetime pair in internal/plugins/ospf/auth_keystore.go:29-32, and refuseRolloverGap internal/plugins/ospf/config_auth.go:292 orders OSPFv2 send-lifetimes only |
| [`RFC7166-3-6`](#rfc7166-3-6) In the event that the last key associated with an interface expires, the network operator SHOULD be notified, and the OSPFv3 packet MUST NOT be transmitted unauthenticated. (§3) | {gap}, no test | no OSPFv3 Authentication Trailer is ever produced -- internal/plugins/ospf/auth_wiring.go:28 signPacket appends the OSPFv2 trailer via internal/plugins/ospf/packet/auth_verify.go:157, so there is no OSPFv3 authenticated-transmit path whose key expiry this could govern; the never-revert selection in auth_keystore.go:281-286 is OSPFv2-only |
| [`RFC7166-4.1-2`](#rfc7166-4.1-2) This field is reserved. It SHOULD be set to 0 when sending protocol packets and MUST be ignored when receiving protocol packets. (§4.1) | {gap}, no test | no OSPFv3 trailer decoder exists -- the only receive-side auth verify internal/plugins/ospf/auth_wiring.go:56 verifyPacket delegates to internal/plugins/ospf/auth_keystore.go:330 which decodes an OSPFv2 common header, so an OSPFv3 trailer Reserved field is never parsed |
| [`RFC7166-4.1-3`](#rfc7166-4.1-3) The 64-bit sequence number MUST be incremented for every OSPFv3 packet sent by the OSPFv3 router. (§4.1) | {gap}, no test | the 64-bit ESN counter in internal/plugins/ospf/auth_keystore.go:304-314 feeds the OSPFv2 packet.Sign trailer, not an OSPFv3 trailer; no OSPFv3 Cryptographic Sequence Number field is ever written |
| [`RFC7166-4.1-4`](#rfc7166-4.1-4) Upon reception, the sequence number MUST be greater than the sequence number in the last accepted OSPFv3 packet of the same OSPFv3 packet type from the sending OSPFv3 neighbor. (§4.1) | {gap}, no test | the per-packet-type strictly-greater replay check internal/plugins/ospf/auth_keystore.go:352-361 runs only inside the OSPFv2 verify path; there is no OSPFv3 trailer receive path to which it applies |
| [`RFC7166-4.1-5`](#rfc7166-4.1-5) OSPFv3 routers implementing this specification MUST use available mechanisms to preserve the sequence number's strictly increasing property for the deployed life of the OSPFv3 router (including cold restarts). (§4.1) | {gap}, no test | the persisted boot-count mechanism internal/plugins/ospf/auth_keystore.go:115 loadOSPFBootCount seeds the OSPFv2 ESN sequence only; no OSPFv3 trailer sequence is emitted for it to protect |
| [`RFC7166-4.1.1-1`](#rfc7166-4.1.1-1) If by some chance the OSPFv3 router is deployed long enough that there is a possibility that the 64-bit sequence number may wrap, all keys, independent of their key distribution mechanism, MUST be reset to avoid the possibility of replay attacks. (§4.1.1) | {gap}, no test | no OSPFv3 trailer or its 64-bit sequence exists to wrap -- internal/plugins/ospf/auth_keystore.go:311-314 only bumps bootCount on the OSPFv2 ESN low-word wrap and performs no key reset |
| [`RFC7166-4.2-3`](#rfc7166-4.2-3) o For received OSPFv3 packets including an OSPFv3 Authentication Trailer, OSPFv3 header checksum verification MUST be omitted. (§4.2) | {gap}, no test | the receive path never detects an OSPFv3 Authentication Trailer, so it cannot conditionally omit header-checksum verification; only the transmit-side checksum-omission hook exists at internal/plugins/ospf/v3/packet/checksum.go:165-167 and internal/plugins/ospf/v3/packet/header.go:277-280 |
| [`RFC7166-4.2-4`](#rfc7166-4.2-4) o For received OSPFv3 packets including an LLS data block and OSPFv3 Authentication Trailer, LLS data block checksum verification MUST be omitted. (§4.2) | {gap}, no test | the OSPFv3 codec implements no LLS data block -- there is no LLS type under internal/plugins/ospf/v3/packet/ -- and no trailer receive path, so there is no LLS checksum to conditionally omit |
| [`RFC7166-4.3-1`](#rfc7166-4.3-1) implementations of this specification MUST include support for at least HMAC-SHA-256 (§4.3) | {gap}, no test | the HMAC-SHA-256 primitive exists only for the OSPFv2 trailer at internal/plugins/ospf/packet/auth_verify.go:69 and :120; no OSPFv3 Authentication Trailer wires any algorithm |
| [`RFC7166-4.3-4`](#rfc7166-4.3-4) Implementations of this specification MUST use HMAC-SHA-256 as the default authentication algorithm. (§4.3) | {gap}, no test | no OSPFv3 trailer means no OSPFv3 default algorithm; the OSPFv2 keychain algorithm is operator-selected per key at internal/plugins/ospf/auth_keystore.go:239-252 with no HMAC-SHA-256 default |
| [`RFC7166-4.4-1`](#rfc7166-4.4-1) In order to prevent cross-protocol replay attacks for protocols sharing common keys, the two-octet OSPFv3 Cryptographic Protocol ID is appended to the Authentication Key prior to use. Other protocols using Cryptographic Authentication as specified herein MUST similarly append their respective Cryptographic Protocol IDs to their keys in this step. (§4.4) | {gap}, no test | only the OSPFv2 Cryptographic Protocol ID 0x0001 is appended, and only for the OSPFv2 AuType-3 trailer at internal/plugins/ospf/packet/auth_verify.go:38 and :195; there is no OSPFv3 Cryptographic Protocol ID constant or OSPFv3 trailer to apply it to |
| [`RFC7166-4.6-1`](#rfc7166-4.6-1) Due to the placement of the AT following the LLS data block and the fact that the LLS data block is included in the Cryptographic Authentication computation, OSPFv3 routers supporting this specification MUST minimally support examining the L-bit in the OSPFv3 options and using the length in the LLS data block to access the AT. (§4.6) | {gap}, no test | the OSPFv3 codec parses no LLS block, defines no L-bit in internal/plugins/ospf/v3/types/options.go:14-23, and defines no trailer, so it cannot locate an Authentication Trailer past an LLS block |
| [`RFC7166-4.6-3`](#rfc7166-4.6-3) If the cryptographic sequence number in the AT is less than or equal to the last sequence number in the last OSPFv3 packet of the same OSPFv3 type successfully received from the neighbor, the OSPFv3 packet MUST be dropped (§4.6) | {gap}, no test | the seq<=last drop at internal/plugins/ospf/auth_keystore.go:357-359 is reached only via the OSPFv2 verify path; no OSPFv3 trailer receive path exists |
| [`RFC7166-4.6-5`](#rfc7166-4.6-5) The calculated data is compared with the received authentication data in the Authentication Trailer. If the two do not match, the packet MUST be discarded (§4.6) | {gap}, no test | the constant-time digest compare at internal/plugins/ospf/packet/auth_verify.go:242 and :263 verifies the OSPFv2 trailer only; there is no OSPFv3 trailer digest to verify |
| [`RFC7166-4.6-6`](#rfc7166-4.6-6) After the OSPFv3 packet has been successfully authenticated, implementations MUST store the 64-bit cryptographic sequence number for each OSPFv3 packet type received from the neighbor. (§4.6) | {gap}, no test | the recvSeq high-water store keyed by packet type at internal/plugins/ospf/auth_keystore.go:352-361 records OSPFv2-trailer sequences only; no OSPFv3 trailer sequence is ever received to store |
| [`RFC7166-4.6-4`](#rfc7166-4.6-4) If the cryptographic sequence number in the AT is less than or equal to the last sequence number in the last OSPFv3 packet of the same OSPFv3 type successfully received from the neighbor, the OSPFv3 packet MUST be dropped, and an error event SHOULD be logged. (§4.6) | {gap} | no OSPFv3 Authentication Trailer is received, so no sequence-number drop happens and no error event is logged for one. internal/plugins/ospf/auth_wiring.go::installAuthHooks returns before installing the verifier on an engine whose codec is not v4Codec, and the drop it guards, internal/plugins/ospf/auth_keystore.go::replayedSequence, serves the OSPFv2 trailer only |
| [`RFC7166-4.6-7`](#rfc7166-4.6-7) If the two do not match, the packet MUST be discarded, and an error event SHOULD be logged. (§4.6) | {gap} | no OSPFv3 Authentication Trailer digest is computed or compared, so no mismatch is detected and no error event is logged for one. internal/plugins/ospf/auth_wiring.go::installAuthHooks returns before installing the verifier on an engine whose codec is not v4Codec, and internal/plugins/ospf/packet/auth_verify.go compares the OSPFv2 trailer digest only |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC7166-2.1-1`](#rfc7166-2.1-1)

OSPFv3 routers MUST set the AT-bit in OSPFv3 Hello and Database Description packets to indicate that all the packets on this link will include an Authentication Trailer. (§2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7166-2.1-1, so there is no linked test.

### [`RFC7166-3-3`](#rfc7166-3-3)

When a new key replaces an old key, the KeyStartGenerate time for the new key MUST be less than or equal to the KeyStopGenerate time of the old key. (§3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7166-3-3, so there is no linked test.

### [`RFC7166-3-6`](#rfc7166-3-6)

In the event that the last key associated with an interface expires, the network operator SHOULD be notified, and the OSPFv3 packet MUST NOT be transmitted unauthenticated. (§3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7166-3-6, so there is no linked test.

### [`RFC7166-4.1-2`](#rfc7166-4.1-2)

This field is reserved. It SHOULD be set to 0 when sending protocol packets and MUST be ignored when receiving protocol packets. (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7166-4.1-2, so there is no linked test.

### [`RFC7166-4.1-3`](#rfc7166-4.1-3)

The 64-bit sequence number MUST be incremented for every OSPFv3 packet sent by the OSPFv3 router. (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7166-4.1-3, so there is no linked test.

### [`RFC7166-4.1-4`](#rfc7166-4.1-4)

Upon reception, the sequence number MUST be greater than the sequence number in the last accepted OSPFv3 packet of the same OSPFv3 packet type from the sending OSPFv3 neighbor. (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7166-4.1-4, so there is no linked test.

### [`RFC7166-4.1-5`](#rfc7166-4.1-5)

OSPFv3 routers implementing this specification MUST use available mechanisms to preserve the sequence number's strictly increasing property for the deployed life of the OSPFv3 router (including cold restarts). (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7166-4.1-5, so there is no linked test.

### [`RFC7166-4.1.1-1`](#rfc7166-4.1.1-1)

If by some chance the OSPFv3 router is deployed long enough that there is a possibility that the 64-bit sequence number may wrap, all keys, independent of their key distribution mechanism, MUST be reset to avoid the possibility of replay attacks. (§4.1.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7166-4.1.1-1, so there is no linked test.

### [`RFC7166-4.2-3`](#rfc7166-4.2-3)

o For received OSPFv3 packets including an OSPFv3 Authentication Trailer, OSPFv3 header checksum verification MUST be omitted. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7166-4.2-3, so there is no linked test.

### [`RFC7166-4.2-4`](#rfc7166-4.2-4)

o For received OSPFv3 packets including an LLS data block and OSPFv3 Authentication Trailer, LLS data block checksum verification MUST be omitted. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7166-4.2-4, so there is no linked test.

### [`RFC7166-4.3-1`](#rfc7166-4.3-1)

implementations of this specification MUST include support for at least HMAC-SHA-256 (§4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7166-4.3-1, so there is no linked test.

### [`RFC7166-4.3-4`](#rfc7166-4.3-4)

Implementations of this specification MUST use HMAC-SHA-256 as the default authentication algorithm. (§4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7166-4.3-4, so there is no linked test.

### [`RFC7166-4.4-1`](#rfc7166-4.4-1)

In order to prevent cross-protocol replay attacks for protocols sharing common keys, the two-octet OSPFv3 Cryptographic Protocol ID is appended to the Authentication Key prior to use. Other protocols using Cryptographic Authentication as specified herein MUST similarly append their respective Cryptographic Protocol IDs to their keys in this step. (§4.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7166-4.4-1, so there is no linked test.

### [`RFC7166-4.6-1`](#rfc7166-4.6-1)

Due to the placement of the AT following the LLS data block and the fact that the LLS data block is included in the Cryptographic Authentication computation, OSPFv3 routers supporting this specification MUST minimally support examining the L-bit in the OSPFv3 options and using the length in the LLS data block to access the AT. (§4.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7166-4.6-1, so there is no linked test.

### [`RFC7166-4.6-3`](#rfc7166-4.6-3)

If the cryptographic sequence number in the AT is less than or equal to the last sequence number in the last OSPFv3 packet of the same OSPFv3 type successfully received from the neighbor, the OSPFv3 packet MUST be dropped (§4.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7166-4.6-3, so there is no linked test.

### [`RFC7166-4.6-5`](#rfc7166-4.6-5)

The calculated data is compared with the received authentication data in the Authentication Trailer. If the two do not match, the packet MUST be discarded (§4.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7166-4.6-5, so there is no linked test.

### [`RFC7166-4.6-6`](#rfc7166-4.6-6)

After the OSPFv3 packet has been successfully authenticated, implementations MUST store the 64-bit cryptographic sequence number for each OSPFv3 packet type received from the neighbor. (§4.6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7166-4.6-6, so there is no linked test.

### [`RFC7166-4.6-4`](#rfc7166-4.6-4)

If the cryptographic sequence number in the AT is less than or equal to the last sequence number in the last OSPFv3 packet of the same OSPFv3 type successfully received from the neighbor, the OSPFv3 packet MUST be dropped, and an error event SHOULD be logged. (§4.6)

Audit verdict: unimplemented (no code path enforces the requirement), fresh. Rejudged 2026-12-20 after 624f6bf675 moved installAuthHooks' version test into signsPackets(), which answers true only for a v4Codec dispatch. Re-read RFC 7166 Section 4.6: 'If the cryptographic sequence number in the AT is less than or equal to the last sequence number ... the OSPFv3 packet MUST be dropped, and an error event SHOULD be logged.' Still absent: installAuthHooks returns when signsPackets() is false, so an OSPFv3 engine gets neither the signer nor dispatch.authOK; it remains the only setter of authOK, and the v3 packet and transport code only leaves the checksum zero when a trailer is used and never parses or verifies one. No sequence check, no drop, no log.

No test carries RFC7166-4.6-4, so there is no linked test.

### [`RFC7166-4.6-7`](#rfc7166-4.6-7)

If the two do not match, the packet MUST be discarded, and an error event SHOULD be logged. (§4.6)

Audit verdict: unimplemented (no code path enforces the requirement), fresh. Rejudged 2026-12-20 after 624f6bf675 moved installAuthHooks' version test into signsPackets(), which answers true only for a v4Codec dispatch. Re-read RFC 7166 Section 4.6: 'If the two do not match, the packet MUST be discarded, and an error event SHOULD be logged.' Still absent: the verifier is installed only on OSPFv2 engines and packet/auth_verify.go compares the OSPFv2 trailer digest only, so no OSPFv3 trailer digest is computed or compared and no mismatch event exists.

No test carries RFC7166-4.6-7, so there is no linked test.

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-21 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc7166.txt |
| Source fingerprint | 619d0a7d4824469d |
| Record | standards/rfc/extraction/rfc7166.json |
| Mapped sentences | 17 |
| Declined as scope | 1 |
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
| `2.1` | AT-Bit | 2 | reviewed | AT-Bit. Two MUST-level sites stating one obligation; the second restates the first and is excluded as its duplicate. |
| `2.2` | not stated | 0 | reviewed | not stated |
| `2.3` | not stated | 0 | reviewed | not stated |
| `3` | OSPFv3 Security Association | 2 | reviewed | OSPFv3 Security Association. Two sites: the MUST ordering KeyStartGenerate of a new key against KeyStopGenerate of the old (3-3), and the MUST NOT transmitting an OSPFv3 packet unauthenticated once the last key expires (3-6). Four advisory directives carry no MUST-level site and are declared unsourced: KeyStartAccept before KeyStartGenerate (3-1), KeyStopGenerate before KeyStopAccept (3-2), key storage persisting across warm or cold restart (3-4), and notifying the network operator on last-key expiry (3-5, the first clause of site 3:2). |
| `4` | not stated | 0 | reviewed | not stated |
| `4.1` | Authentication Trailer fields | 4 | reviewed | Authentication Trailer fields. Four sites mapped to 4.1-2, 4.1-3, 4.1-4 and 4.1-5. The SHOULD to set the Reserved field to 0 when sending is the first clause of site 4.1:1 and is declared unsourced as 4.1-1. |
| `4.1.1` | Sequence Number Wrap | 1 | reviewed | Sequence Number Wrap. One site, mapped to 4.1.1-1. |
| `4.2` | Checksum handling | 2 | reviewed | Checksum handling. Two receive-side MUST sites mapped to 4.2-3 and 4.2-4. The two transmit-side SHOULDs, setting the OSPFv3 header checksum and the LLS data block checksum to 0 before the digest computation, carry no MUST-level site and are declared unsourced as 4.2-1 and 4.2-2. |
| `4.3` | Cryptographic Authentication algorithms | 2 | reviewed | Cryptographic Authentication algorithms. Two sites mapped to 4.3-1 and 4.3-4. Site 4.3:1 carries two further levels in the same sentence, the SHOULD for HMAC-SHA-1 (4.3-2) and the MAY for HMAC-SHA-384 and HMAC-SHA-512 (4.3-3), declared unsourced here. |
| `4.4` | Cryptographic Authentication procedure | 1 | reviewed | Cryptographic Authentication procedure. One site, mapped to 4.4-1, which carries both the OSPFv3 Cryptographic Protocol ID appended to the Authentication Key and the same step for other protocols sharing the key. |
| `4.5` | Packet transmission | 0 | reviewed | Packet transmission. The section describes how the trailer is appended and the digest computed; it carries no 2119 keyword and states no separate obligation. |
| `4.6` | Packet reception | 4 | reviewed | Packet reception. Four sites mapped to 4.6-1, 4.6-3, 4.6-5 and 4.6-6. Three advisory directives are declared unsourced: the RECOMMENDED full support of OSPFv3 Link-Local Signaling (4.6-2), the SHOULD to log an error event on a packet dropped for its sequence number (4.6-4, the trailing clause of site 4.6:2), and the SHOULD to log an error event on a packet discarded for a digest mismatch (4.6-7, the trailing clause of site 4.6:3). |
| `5` | Migration | 0 | reviewed | Migration. No MUST-level site. Two advisory directives declared unsourced: the SHOULD that all routers on a link migrate together (5-1) and the MAY transition mode that adds the trailer without verifying received packets (5-2). |
| `6` | Security Considerations | 0 | reviewed | Security Considerations. No MUST-level site. Three advisory directives declared unsourced: the SHOULD for long random Authentication Key values (6-1), the RECOMMENDED 128 pseudorandom bits (6-2) and the SHOULD that management systems support hexadecimal key input (6-3). |
| `7` | not stated | 0 | reviewed | not stated |
| `8` | not stated | 0 | reviewed | not stated |
| `8.1` | not stated | 0 | reviewed | not stated |
| `8.2` | not stated | 0 | reviewed | not stated |
| `A` | not stated | 0 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `2.1:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The sentence restates the obligation site 2.1:1 already carries. Site 2.1:1 introduces the AT-bit and says OSPFv3 routers MUST set it in Hello and Database Description packets; this one repeats it against the figure, "The AT-bit, as shown in the figure above, MUST be set in all OSPFv3 Hello and Database Description packets that contain an Authentication Trailer." RFC7166-2.1-1 is worded from this restatement and covers both. | The AT-bit, as shown in the figure above, MUST be set in all OSPFv3 Hello and Database Description packets that contain an Authentication Trailer. |

## Superseded

No document obsoletes RFC 7166, so its obligations are stated where they were written.
