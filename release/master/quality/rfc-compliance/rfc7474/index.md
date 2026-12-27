# RFC 7474 - Security Extensions for OSPFv2 when Using Manual Key Management

OSPFv2 manual-key security extension. Every requirement listed for RFC 7474, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 9 | of 12 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 2 | of 12 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 12 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 12 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 33 | 33 of 35 tests linked to requirements, 2 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 1 | of 12 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 12 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 12 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 12 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 12 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 12 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 12 | of 17 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 12 mandatory requirements: they add up to 12. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | OSPFv2 manual-key security extension |
| Automatic checks | Included |
| Requirements | 17 |
| Mandatory requirements (MUST level) | 12 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 1 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 36 |
| Tests linked to requirements | 35 |
| Recorded audit verdicts | 11 |
| Fault test records | 33 |
| Summary | `standards/rfc/short/rfc7474.md` |
| Requirement table | `standards/rfc/requirements/rfc7474.md` |
| RFC text | `standards/rfc/full/rfc7474.txt` |

## Automatic checks

Included in automatic checks: OSPFv2 manual-key security extension (AuType 3), including durable boot counts, packet-type replay protection, source-bound Apad, protocol-ID key derivation and zero-padding Ko to the hash block size. Section 8 also requires replacement of authentication keys after non-volatile storage loss or router replacement.

## Published support status

**Area:** OSPFv2 manual-key security extension

**Test verification:** 11 of 12 MUST proven

**Evidence:** unit 11

**Unmet:** RFC7474-8-1


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 9 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 3 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **12** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (9):** [`RFC7474-2-1`](#rfc7474-2-1), [`RFC7474-2-4`](#rfc7474-2-4), [`RFC7474-2-5`](#rfc7474-2-5), [`RFC7474-2-6`](#rfc7474-2-6), [`RFC7474-3-1`](#rfc7474-3-1), [`RFC7474-5-1`](#rfc7474-5-1), [`RFC7474-5-2`](#rfc7474-5-2), [`RFC7474-6-1`](#rfc7474-6-1), [`RFC7474-6-2`](#rfc7474-6-2)

**Annotated (including scoped evidence) (3):** [`RFC7474-2-2`](#rfc7474-2-2), [`RFC7474-2-3`](#rfc7474-2-3), [`RFC7474-8-1`](#rfc7474-8-1)

## Figures

- **MUST bar**: Ze verified 11, Not built 1
- **Overview bar**: Ze MUST verified 11, SHOULD verified 2, Not assessed 3, Not built 1

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 12 |
| MUST rows kept (the MUST bar) | 12 |
| Ze verified | 11 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 1 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 5 |
| SHOULD verified | 2 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 3 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc7474.json](../../../../../data/rfc/rfc7474.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC7474-2-1` | Since there is no room in the OSPFv2 packet for a 64-bit sequence number, it will occupy the 8 octets following the OSPFv2 packet and MUST be included when calculating the OSPFv2 packet digest. (§2) | MUST | 2 | **positive:** `unit/verify` [`TestOSPFAuthType3SequenceTrailer`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/auth_verify_test.go#L183). **positive:** `unit/verify` [`TestRFC7474SequenceIncludedInDigest`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/rfc5709_rfc7474_digest_test.go#L102). **negative:** `unit/verify` [`TestRFC7474SequenceChangeBreaksDigest`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/rfc5709_rfc7474_digest_test.go#L142) |
| `RFC7474-2-2` | the OSPFv2 sequence number is expanded to 64 bits with the least significant 32-bit value containing a strictly increasing sequence number and the most significant 32-bit value containing the boot count (§2) | MUST | 2 | **positive:** `unit/verify` [`TestSetBootCountSeedsSequence`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/auth_keystore_test.go#L464). **negative:** no negative test. **{single-polarity}:** the 64-bit composition (boot count in the high word, per-packet counter in the low word) is a numeric construction property with no violating input to feed a negative test |
| `RFC7474-2-3` | The lower-order 32-bit sequence number MUST be incremented for every OSPF packet sent by the OSPF router. (§2) | MUST | 2 | **positive:** `unit/verify` [`TestOSPFAuthESNCounterWrapAdvancesBootCount`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/auth_keystore_test.go#L492). **positive:** `unit/verify` [`TestRFC7474EverySentPacketIncrementsSequence`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_replay_test.go#L147). **negative:** no negative test. **{single-polarity}:** a monotonic send-side counter increment has no observable violating case, since every sent crypto packet advances it (and bumps the boot word on wrap) |
| `RFC7474-2-4` | OSPF routers implementing this specification MUST use available mechanisms to preserve the sequence number's strictly increasing property for the deployed life of the OSPFv2 router (including cold restarts). (§2) | MUST | 2 | **positive:** `unit/verify` [`TestBootCountMonotonicAcrossRestart`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/auth_keystore_test.go#L428). **positive:** `unit/verify` [`TestOSPFESNWrapPersistsBeforeRestart`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_state_store_gate_test.go#L334). **negative:** `unit/verify` [`TestOSPFESNWrapFailureRefusesPackets`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_state_store_gate_test.go#L410) |
| `RFC7474-2-5` | Upon reception, the sequence number MUST be greater than the sequence number in the last OSPF packet of that type accepted from the sending OSPF neighbor. (§2) | MUST | 2 | **positive:** `unit/verify` [`TestRFC7474GreaterExtendedSequenceAccepted`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_replay_test.go#L70). **negative:** `unit/verify` [`TestOSPFAuthReplayEqualSequenceByAuType`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/auth_keystore_test.go#L185). **negative:** `unit/verify` [`TestRFC7474NotGreaterExtendedSequenceDropped`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_replay_test.go#L83) |
| `RFC7474-2-6` | Upon reception, the sequence number MUST be greater than the sequence number in the last OSPF packet of that type accepted from the sending OSPF neighbor. Otherwise, the OSPF packet is considered a replayed packet and dropped. OSPF packets of different types may arrive out of order if they are prioritized as recommended in [RFC4222]. (§2) | MUST | 2 | **positive:** `unit/verify` [`TestRFC7474ReplayMarkPerNeighborAndType`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_replay_test.go#L97). **negative:** `unit/verify` [`TestRFC7474ReplayedPacketDropped`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_replay_test.go#L111) |
| `RFC7474-3-1` | The sequence number is removed and the Key ID is extended to 32 bits and moved to the former position of the sequence number. Additionally, the 64-bit sequence number is moved to the first 64 bits following the OSPFv2 packet and is protected by the authentication digest. These additional 64 bits or 8 octets are included in the IP header length but not the OSPF header packet length. Finally, the 0 field at the start of the OSPFv2 header authentication is extended from 16 bits to 24 bits. (§3) | MUST | 3 | **positive:** `unit/verify` [`TestOSPFAuthType3SequenceTrailer`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/auth_verify_test.go#L167). **positive:** `unit/verify` [`TestRFC7474SequenceIncludedInDigest`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/rfc5709_rfc7474_digest_test.go#L106). **negative:** `unit/verify` [`TestOSPFAuthCryptoRejectsExtraTrailerBytes`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/auth_verify_test.go#L234). **negative:** `unit/verify` [`TestOSPFAuthCryptoRejectsKeyIDMismatch`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/auth_verify_test.go#L262). **negative:** `unit/verify` [`TestRFC7474SequenceChangeBreaksDigest`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/rfc5709_rfc7474_digest_test.go#L145) |
| `RFC7474-5-1` | the 64-bit sequence number will be included in the First-Hash along with the Authentication Trailer and OSPF packet (§5) | MUST | 5 | **positive:** `unit/verify` [`TestOSPFAuthType3SequenceTrailer`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/auth_verify_test.go#L184). **negative:** `unit/verify` [`TestOSPFAuthType3SequenceTamperRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/auth_verify_test.go#L294) |
| `RFC7474-5-2` | OSPF routers sending OSPF packets must initialize the first 4 octets of Apad to the value of the IP source address that would be used when sending the OSPFv2 packet. The remainder of Apad will contain the value 0x878FE1F3 repeated (L - 4)/4 times, where L is the length of the hash, measured in octets. The basic idea is to incorporate the IP source address from the IP header in the cryptographic authentication computation so that any change of IP source address in a replayed packet can be detected. When an OSPF packet is received, implementations MUST initialize the first 4 octets of Apad to the IP source address from the IP header of the incoming OSPFv2 packet. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestOSPFAuthType3SourceBinding`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/auth_verify_test.go#L208). **positive:** `unit/verify` [`TestRFC7474ReceiveApadFromIPHeaderSource`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_apad_source_test.go#L278). **positive:** `unit/verify` [`TestRFC7474SentApadIsInterfaceSource`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_apad_source_test.go#L228). **negative:** `unit/verify` [`TestOSPFAuthType3SourceBinding`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/auth_verify_test.go#L204). **negative:** `unit/verify` [`TestRFC7474ReceiveApadOtherThanIPHeaderSourceDropped`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_apad_source_test.go#L287). **negative:** `unit/verify` [`TestRFC7474SentApadNotRouterIDOrZero`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_apad_source_test.go#L238) |
| `RFC7474-6-1` | In order to prevent cross-protocol replay attacks for protocols sharing common keys, the two-octet OSPFv2 Cryptographic Protocol ID is appended to the authentication key prior to use. (§6) | MUST | 6 | **positive:** `unit/verify` [`TestOSPFAuthType3SequenceTrailer`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/auth_verify_test.go#L185). **negative:** `unit/verify` [`TestOSPFAuthType3RequiresProtocolIDSuffix`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/auth_verify_test.go#L330) |
| `RFC7474-6-2` | When XORing Ko and Ipad of Opad, Ko MUST be padded with zeros to the length of Ipad or Opad (§6) | MUST | 6 | **positive:** `unit/verify` [`TestRFC7474KoZeroPaddedToBlockSize`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/rfc7474_auth_test.go#L52). **negative:** `unit/verify` [`TestRFC7474KoNonZeroPadRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/rfc7474_auth_test.go#L80) |
| `RFC7474-8-1` | If the non-volatile storage is ever repaired or upgraded such that the contents are lost or the OSPFv2 router is replaced, the authentication keys MUST be changed to prevent replay attacks (§8) | MUST | 8 | **positive:** no positive test. **negative:** no negative test. **{gap}:** startup does not rotate or refuse the configured shared secrets when the durable boot count is lost; internal/plugins/ospf/auth_keystore.go::loadOSPFBootCount restarts an absent counter at one, which cannot be told apart from first use. Disclosed by its own annotation, which the derived ledger lists under Unmet |
| `RFC7474-4-1` | For packet reception, the key validity interval as defined by AcceptLifetimeStart and AcceptLifetimeEnd must include the current time. (§4) | SHOULD | 4 | **positive:** `unit/verify` [`TestVerifyRejectsOutsideAcceptLifetime`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/auth_keystore_test.go#L541). **negative:** `unit/verify` [`TestVerifyRejectsOutsideAcceptLifetime`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/auth_keystore_test.go#L535) |
| `RFC7474-4-2` | For packet transmission, the key validity interval as defined by SendLifetimeStart and SendLifetimeEnd must include the current time. (§4) | SHOULD | 4 | **positive:** `unit/verify` [`TestNoPacketLeavesBeforeTheSendLifetimeStarts`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_send_lifetime_test.go#L72). **negative:** `unit/verify` [`TestNoPacketLeavesBeforeTheSendLifetimeStarts`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_send_lifetime_test.go#L84) |
| `RFC7474-4.1-1` | If there are still multiple keys that match, the key with the most recent SendLifetimeStart will be selected. This will facilitate graceful key rollover. (§4.1) | SHOULD | 4.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7474-2-7` | This is achieved by maintaining a boot count in non- volatile storage and incrementing it each time the OSPF router loses its prior sequence number state. The SNMPv3 snmpEngineBoots variable [RFC3414] MAY be used for this purpose. However, maintaining a separate boot count solely for OSPF sequence numbers has the advantage of decoupling SNMP reinitialization and OSPF reinitialization. Also, in the rare event that the lower-order 32-bit sequence number wraps, the boot count can be incremented to preserve the strictly increasing property of the aggregate sequence number. Hence, a separate OSPF boot count is RECOMMENDED. (§2) | RECOMMENDED | 2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7474-2-8` | This is achieved by maintaining a boot count in non- volatile storage and incrementing it each time the OSPF router loses its prior sequence number state. The SNMPv3 snmpEngineBoots variable [RFC3414] MAY be used for this purpose. However, maintaining a separate boot count solely for OSPF sequence numbers has the advantage of decoupling SNMP reinitialization and OSPF reinitialization. Also, in the rare event that the lower-order 32-bit sequence number wraps, the boot count can be incremented to preserve the strictly increasing property of the aggregate sequence number. (§2) | RECOMMENDED | 2 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC7474-8-1`](#rfc7474-8-1) If the non-volatile storage is ever repaired or upgraded such that the contents are lost or the OSPFv2 router is replaced, the authentication keys MUST be changed to prevent replay attacks (§8) | {gap}, no test | startup does not rotate or refuse the configured shared secrets when the durable boot count is lost; internal/plugins/ospf/auth_keystore.go::loadOSPFBootCount restarts an absent counter at one, which cannot be told apart from first use. Disclosed by its own annotation, which the derived ledger lists under Unmet |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC7474-2-1`](#rfc7474-2-1)

Since there is no room in the OSPFv2 packet for a 64-bit sequence number, it will occupy the 8 octets following the OSPFv2 packet and MUST be included when calculating the OSPFv2 packet digest. (§2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-10-21 over the current tags, units and records. Strengthened positive: TestOSPFAuthType3SequenceTrailer and TestRFC7474SequenceIncludedInDigest compare Sign's trailer with an independent HMAC-SHA-256 over packet || 8 sequence octets || Apad, so a Sign that left the sequence out of the hash fails where a round trip would not. The negative TestRFC7474SequenceChangeBreaksDigest flips one sequence octet with packet and digest untouched, and the packet is refused while the control verifies.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7474SequenceChangeBreaksDigest`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/rfc5709_rfc7474_digest_test.go#L142) | unit/verify | revert, verified |
| positive | [`TestOSPFAuthType3SequenceTrailer`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/auth_verify_test.go#L183) | unit/verify | revert, verified |
| positive | [`TestRFC7474SequenceIncludedInDigest`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/rfc5709_rfc7474_digest_test.go#L102) | unit/verify | revert, verified |

### [`RFC7474-2-2`](#rfc7474-2-2)

the OSPFv2 sequence number is expanded to 64 bits with the least significant 32-bit value containing a strictly increasing sequence number and the most significant 32-bit value containing the boot count (§2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: boot count and per-packet counter swapped or merged. TestSetBootCountSeedsSequence asserts signKey's seq == 0x1234<<32|1 after setBootCount(0x1234), red on any other composition. Single-polarity marker: a construction property with no violating input.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestSetBootCountSeedsSequence`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/auth_keystore_test.go#L464) | unit/verify | mutant, verified |

### [`RFC7474-2-3`](#rfc7474-2-3)

The lower-order 32-bit sequence number MUST be incremented for every OSPF packet sent by the OSPF router. (§2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent source rejudgment after host-independent fixture repair; runtime renewal is not claimed here. RFC 7474 section 2: 'The lower-order 32-bit sequence number MUST be incremented for every OSPF packet sent by the OSPF router.' Read the full RFC, current checklist, derived row and both current positive carriers. internal/plugins/ospf/rfc7474_replay_test.go::TestRFC7474EverySentPacketIncrementsSequence installs installOSPFAddressBackend before rfc7474Store configures its key chain, calls engine.signPacket three times, and asserts the verified wire sequences are exactly 7<<32|1, 7<<32|2 and 7<<32|3. rfc7474SentSequence verifies against the fixture's explicit 192.0.2.1, not cached signer state, and separately rejects zero and 192.0.2.2, eliminating the prior host-source confound without weakening the counter assertion. internal/plugins/ospf/auth_keystore_test.go::TestOSPFAuthESNCounterWrapAdvancesBootCount independently seeds low word 0xffffffff and durable boot 0x1234, then asserts 0x1235<<32 followed by 0x1235<<32|1 and strict increase. Producer internal/plugins/ospf/auth_keystore.go::signKey computes c = s.sendSeq[iface] + 1, durably advances the boot count on wrap, composes the two words and stores c; auth_wiring.go::signPacket signs that sequence. installAuthHooks installs the same signer, and transport.go::SendPacket and SendPacketRouted both invoke it without packet-type branching. Four questions: the oracle is the RFC's exact increment, not an inequality accepting skipped increments; a frozen or repeated low word fails the exact-value assertions; the fixture isolates address acquisition before configuration and uses a valid explicit source; ordinary and wrap increments cover this row's complete obligation at the shared signer boundary. Scope remains the historical AuType-3 signing/counter claim: the tagged send test invokes the signer with three Hellos, not a five-packet-type transport or external-peer integration test. Two positive tagged units, no negative; the existing single-polarity annotation is justified as a send-side construction with no violating input to submit, not as an assertion that a broken counter is unobservable. The existing native record disables the whole signKey body and proves reachability only; renew its exact tagged unit after a clean baseline and separately observe a targeted counter-increment break before treating that break as runtime proof. No source, protocol, tag or requirement change is proposed.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestOSPFAuthESNCounterWrapAdvancesBootCount`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/auth_keystore_test.go#L492) | unit/verify | revert, verified |
| positive | [`TestRFC7474EverySentPacketIncrementsSequence`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_replay_test.go#L147) | unit/verify | revert, verified |

### [`RFC7474-2-4`](#rfc7474-2-4)

OSPF routers implementing this specification MUST use available mechanisms to preserve the sequence number's strictly increasing property for the deployed life of the OSPFv2 router (including cold restarts). (§2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-12-20 after 624f6bf675 moved the boot-count save to one worker per engine so no start waits on the disk; both tagged units changed and were RFC-approved in that commit. Re-read RFC 7474 Section 2: routers 'MUST use available mechanisms to preserve the sequence number's strictly increasing property for the deployed life of the OSPFv2 router (including cold restarts).' TestOSPFESNWrapPersistsBeforeRestart (positive) signs across a low-word wrap and requires the wrapped packet to verify at sequence 2<<32, the store to hold boot count 2 (4 bytes), the successor to be +1, and a second engine on the same store to start at 3<<32|1, strictly above the first engine's final packet; it now also waits for the save before signing. TestOSPFESNWrapFailureRefusesPackets (negative) first proves the engine signs before the wrap, then for unavailable, corrupt, persist-failed, exhausted, missing-increment and non-increasing durable state requires three wrap attempts to emit nothing, a further refusal until the worker saves the new count, and (except exhausted) signing to resume at exactly 2<<32. A signer that advanced only in memory, reused the low word, or emitted unsigned packets fails one of them. Lost storage remains the separate RFC7474-8-1 gap.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFESNWrapFailureRefusesPackets`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_state_store_gate_test.go#L410) | unit/verify | mutant, verified |
| positive | [`TestBootCountMonotonicAcrossRestart`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/auth_keystore_test.go#L428) | unit/verify | mutant, verified |
| positive | [`TestOSPFESNWrapPersistsBeforeRestart`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_state_store_gate_test.go#L334) | unit/verify | mutant, verified |

### [`RFC7474-2-5`](#rfc7474-2-5)

Upon reception, the sequence number MUST be greater than the sequence number in the last OSPF packet of that type accepted from the sending OSPF neighbor. (§2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-21. The AuType 2 tags flagged last round are gone from TestOSPFAuthReplay (now RFC 2328 rows). Split confirmed against the texts: RFC 7474 Section 2 'MUST be greater than the sequence number in the last OSPF packet of that type accepted from the sending OSPF neighbor' binds AuType 3; RFC 2328 D.5.3 (2) discards only 'less than the cryptographic sequence number recorded in the sending neighbor's data structure' (one field per neighbour, D.3). replayedSequence returns seq <= last for AuTypeCryptographicESN. Positive TestRFC7474GreaterExtendedSequenceAccepted accepts boot 2 low 1 after boot 1 low 6; negative TestRFC7474NotGreaterExtendedSequenceDropped drops smaller-boot, smaller and equal with reason replay; TestOSPFAuthReplayEqualSequenceByAuType drops an equal AuType 3 sequence. Replacing <= by < or comparing the low word only reddens a named assertion.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFAuthReplayEqualSequenceByAuType`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/auth_keystore_test.go#L185) | unit/verify | revert, verified |
| negative | [`TestRFC7474NotGreaterExtendedSequenceDropped`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_replay_test.go#L83) | unit/verify | revert, verified |
| positive | [`TestRFC7474GreaterExtendedSequenceAccepted`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_replay_test.go#L70) | unit/verify | revert, verified |

### [`RFC7474-2-6`](#rfc7474-2-6)

Upon reception, the sequence number MUST be greater than the sequence number in the last OSPF packet of that type accepted from the sending OSPF neighbor. Otherwise, the OSPF packet is considered a replayed packet and dropped. OSPF packets of different types may arrive out of order if they are prioritized as recommended in [RFC4222]. (§2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-10-21. AuType 2 tags removed from TestOSPFAuthReplay and TestOSPFAuthReplayPerType; only AuType 3 units remain. replaySlotFor keys AuType 3 by iface, neighbour and packet type, AuType 2 by neighbour only, matching RFC 7474 Section 2 ('of that type ... from the sending OSPF neighbor') and RFC 2328 D.5.3/D.3. Positive TestRFC7474ReplayMarkPerNeighborAndType: after 2.2.2.2 Hello 100, 3.3.3.3 Hello 5 and 2.2.2.2 LS Ack 5 are accepted, so a mark shared across neighbours or types reddens. Negative TestRFC7474ReplayedPacketDropped: 2.2.2.2 Hello 99 and 3.3.3.3 Hello 5 again are dropped as replay, 3.3.3.3 Hello 6 accepted. The positive record is a whole-body revert of verify; the slot discrimination was judged by reading.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7474ReplayedPacketDropped`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_replay_test.go#L111) | unit/verify | revert, verified |
| positive | [`TestRFC7474ReplayMarkPerNeighborAndType`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_replay_test.go#L97) | unit/verify | revert, verified |

### [`RFC7474-3-1`](#rfc7474-3-1)

The sequence number is removed and the Key ID is extended to 32 bits and moved to the former position of the sequence number. Additionally, the 64-bit sequence number is moved to the first 64 bits following the OSPFv2 packet and is protected by the authentication digest. These additional 64 bits or 8 octets are included in the IP header length but not the OSPF header packet length. Finally, the 0 field at the start of the OSPFv2 header authentication is extended from 16 bits to 24 bits. (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-10-21 over the current tags, units and records. Positive asserts the literal auth field 00 00 00 28 01 02 03 04 and the Packet Length excluding the 8 sequence octets. The negatives are strict framing (an extra byte after seq+digest refused), a 32-bit Key ID mismatch whose IDs share the low octet so only a full 32-bit compare rejects it, and a changed sequence refused.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFAuthCryptoRejectsExtraTrailerBytes`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/auth_verify_test.go#L234) | unit/verify | revert, verified |
| negative | [`TestOSPFAuthCryptoRejectsKeyIDMismatch`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/auth_verify_test.go#L262) | unit/verify | revert, verified |
| negative | [`TestRFC7474SequenceChangeBreaksDigest`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/rfc5709_rfc7474_digest_test.go#L145) | unit/verify | revert, verified |
| positive | [`TestOSPFAuthType3SequenceTrailer`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/auth_verify_test.go#L167) | unit/verify | revert, verified |
| positive | [`TestRFC7474SequenceIncludedInDigest`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/rfc5709_rfc7474_digest_test.go#L106) | unit/verify | revert, verified |

### [`RFC7474-5-1`](#rfc7474-5-1)

the 64-bit sequence number will be included in the First-Hash along with the Authentication Trailer and OSPF packet (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-10-21 over the current tags, units and records. The positive unit now holds the independent digest over packet || sequence || Apad, which is the First-Hash content, beside the round trip; the negative refuses a tampered sequence octet.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFAuthType3SequenceTamperRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/auth_verify_test.go#L294) | unit/verify | not verified |
| positive | [`TestOSPFAuthType3SequenceTrailer`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/auth_verify_test.go#L184) | unit/verify | mutant, verified |

### [`RFC7474-5-2`](#rfc7474-5-2)

OSPF routers sending OSPF packets must initialize the first 4 octets of Apad to the value of the IP source address that would be used when sending the OSPFv2 packet. The remainder of Apad will contain the value 0x878FE1F3 repeated (L - 4)/4 times, where L is the length of the hash, measured in octets. The basic idea is to incorporate the IP source address from the IP header in the cryptographic authentication computation so that any change of IP source address in a replayed packet can be detected. When an OSPF packet is received, implementations MUST initialize the first 4 octets of Apad to the IP source address from the IP header of the incoming OSPFv2 packet. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Independent semantic rejudgment of the extracted fixture dependency, not a claim that unchanged tagged bodies became stale-unit. RFC 7474 section 5: 'OSPF routers sending OSPF packets must initialize the first 4 octets of Apad to the value of the IP source address that would be used when sending the OSPFv2 packet. The remainder of Apad will contain the value 0x878FE1F3 repeated (L - 4)/4 times, where L is the length of the hash, measured in octets. The basic idea is to incorporate the IP source address from the IP header in the cryptographic authentication computation so that any change of IP source address in a replayed packet can be detected. When an OSPF packet is received, implementations MUST initialize the first 4 octets of Apad to the IP source address from the IP header of the incoming OSPFv2 packet.' The immediately following RFC sentence also requires the same repeated remainder on reception. Read every current carrier: internal/plugins/ospf/rfc7474_apad_source_test.go::TestRFC7474SentApadIsInterfaceSource, TestRFC7474SentApadNotRouterIDOrZero, TestRFC7474ReceiveApadFromIPHeaderSource and TestRFC7474ReceiveApadOtherThanIPHeaderSourceDropped; internal/plugins/ospf/packet/auth_verify_test.go::TestOSPFAuthType3SourceBinding supplies both additional polarities with distinct matching-source and spoofed-source assertions. The shared installOSPFAddressBackend now registers/loads eth0 192.0.2.1/24, asserts address and mask through production lookup, and restores the prior backend after engine shutdown; rfc7474ApadEngine calls it before setConfig/openInterfaces. This helper is semantically relevant even though the four tagged bodies are unchanged and their file movement is machine-level SHIFTED under the audit's enclosing-unit model. Send positive compares the captured production-transport Hello digest with independent HMAC-SHA-256 over wire packet, eight-byte sequence, and literal source plus seven remainder words. Send negative independently rejects router ID 10.0.0.1, zero source and zero remainder. Receive positive sends a valid /24 backbone Hello bound to IP-header source 192.0.2.2 and asserts zero dispatcher drops plus one neighbor; receive negative changes only digest-bound Apad source to 192.0.2.3, local 192.0.2.1 or zero, retaining actual source 192.0.2.2, and asserts one drop plus no neighbor using fresh engines/replay stores. Producer auth_keystore.go::configure obtains the source via interfaceIPv4Address; signPacket passes it to packet.Sign; verifyPacket obtains rp.Src and authStore.verify passes it to packet.Verify. packet/auth_verify.go::apadSrc initializes the common remainder and overwrites its first four bytes; both Sign and Verify use it. Four questions: literal RFC source/remainder oracles rather than mere self-round-trip; wrong-source or wrong-remainder output fails independent assertions; mask, area, key, packet framing and actual receive source remain conforming so neighboring guards do not explain rejection; send source, common remainder and receive source obligations are covered collectively at these shared producers. Three positive and three negative tags, five distinct test functions; the packet-level pair is two different assertions, not one assertion counted twice. Historical capability scope remains HMAC-SHA-256 engine fixtures plus the shared Apad implementation; no new all-algorithm, routed-source or dynamic-address integration claim. No semantic regression from the extraction was found. Existing revert records prove only their named producer disables, not source-substitution sensitivity or current runtime success; helper-dependent clean runs and any chosen renewed red observations remain the parent's work.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFAuthType3SourceBinding`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/auth_verify_test.go#L204) | unit/verify | revert, verified |
| negative | [`TestRFC7474ReceiveApadOtherThanIPHeaderSourceDropped`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_apad_source_test.go#L287) | unit/verify | revert, verified |
| negative | [`TestRFC7474SentApadNotRouterIDOrZero`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_apad_source_test.go#L238) | unit/verify | revert, verified |
| positive | [`TestOSPFAuthType3SourceBinding`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/auth_verify_test.go#L208) | unit/verify | revert, verified |
| positive | [`TestRFC7474ReceiveApadFromIPHeaderSource`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_apad_source_test.go#L278) | unit/verify | revert, verified |
| positive | [`TestRFC7474SentApadIsInterfaceSource`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_apad_source_test.go#L228) | unit/verify | revert, verified |

### [`RFC7474-6-1`](#rfc7474-6-1)

In order to prevent cross-protocol replay attacks for protocols sharing common keys, the two-octet OSPFv2 Cryptographic Protocol ID is appended to the authentication key prior to use. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-10-21 over the current tags, units and records. The positive unit's independent reference digest appends Protocol ID 00 01 to the key and must equal Sign's trailer, so a missing suffix fails it; the negative rejects a digest made from the bare key.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestOSPFAuthType3RequiresProtocolIDSuffix`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/auth_verify_test.go#L330) | unit/verify | not verified |
| positive | [`TestOSPFAuthType3SequenceTrailer`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/auth_verify_test.go#L185) | unit/verify | mutant, verified |

### [`RFC7474-6-2`](#rfc7474-6-2)

When XORing Ko and Ipad of Opad, Ko MUST be padded with zeros to the length of Ipad or Opad (§6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7474KoNonZeroPadRejected`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/rfc7474_auth_test.go#L80) | unit/verify | revert, verified |
| positive | [`TestRFC7474KoZeroPaddedToBlockSize`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/packet/rfc7474_auth_test.go#L52) | unit/verify | revert, verified |

### [`RFC7474-8-1`](#rfc7474-8-1)

If the non-volatile storage is ever repaired or upgraded such that the contents are lost or the OSPFv2 router is replaced, the authentication keys MUST be changed to prevent replay attacks (§8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7474-8-1, so there is no linked test.

### [`RFC7474-4-1`](#rfc7474-4-1)

For packet reception, the key validity interval as defined by AcceptLifetimeStart and AcceptLifetimeEnd must include the current time. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-09-30 (continuation 8, judge): TestVerifyRejectsOutsideAcceptLifetime verifies identical bytes at three clocks: refused accept-lifetime before the window opens (negative), accepted inside (positive), refused after it closes while successor Key ID 2 is live (negative). The successor was added because RFC 5709 s3.2 (row RFC5709-3.2-5) now keeps an expired LAST key; the closed-window refusal of a non-last key is exactly this row. Revert records on acceptsAt re-observed red for both polarities.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestVerifyRejectsOutsideAcceptLifetime`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/auth_keystore_test.go#L535) | unit/verify | revert, verified |
| positive | [`TestVerifyRejectsOutsideAcceptLifetime`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/auth_keystore_test.go#L541) | unit/verify | revert, verified |

### [`RFC7474-4-2`](#rfc7474-4-2)

For packet transmission, the key validity interval as defined by SendLifetimeStart and SendLifetimeEnd must include the current time. (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNoPacketLeavesBeforeTheSendLifetimeStarts`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_send_lifetime_test.go#L84) | unit/verify | mutant, verified |
| positive | [`TestNoPacketLeavesBeforeTheSendLifetimeStarts`](https://github.com/ze-software/ze/blob/main/internal/plugins/ospf/rfc7474_send_lifetime_test.go#L72) | unit/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-21 |
| Register | prose |
| Source | standards/rfc/full/rfc7474.txt |
| Source fingerprint | c360bb0c18ef9cb4 |
| Record | standards/rfc/extraction/rfc7474.json |
| Mapped sentences | 9 |
| Declined as scope | 8 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 1 | reviewed | not stated |
| `1` | not stated | 2 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 5 | reviewed | not stated |
| `3` | not stated | 0 | reviewed | not stated |
| `4` | not stated | 2 | reviewed | not stated |
| `4.1` | not stated | 2 | reviewed | not stated |
| `4.2` | not stated | 0 | reviewed | not stated |
| `4.3` | not stated | 0 | reviewed | not stated |
| `5` | not stated | 3 | reviewed | not stated |
| `6` | not stated | 1 | reviewed | not stated |
| `7` | not stated | 0 | reviewed | not stated |
| `8` | not stated | 1 | reviewed | not stated |
| `9` | not stated | 0 | reviewed | not stated |
| `10` | not stated | 0 | reviewed | not stated |
| `10.1` | not stated | 0 | reviewed | not stated |
| `10.2` | not stated | 0 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `front:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | IETF Trust Legal Provisions boilerplate in the front matter. It binds the extractor of code components to a licence text and carries no protocol obligation. | Code Components extracted from this document must include Simplified BSD License text as described in Section 4.e of the Trust Legal Provisions and are provided without warranty as described in the Simplified BSD License. |
| `1:1` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | The sentence quotes RFC 2328, which it cites: the keyed MD5 obligation belongs to RFC 2328 Appendix D. RFC 7474 reports it as background for the replay problem it goes on to fix. | [RFC2328] states that implementations MUST offer keyed MD5 authentication. |
| `1:2` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | The algorithm requirement belongs to RFC 6094, which the sentence cites; RFC 7474 only predicts that MD5 will be deprecated in favour of the RFC 5709 algorithms. | It is likely that this will be deprecated in favor of the stronger algorithms described in [RFC5709] and required in [RFC6094]. |
| `2:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Restates in lowercase the boot-count mechanism of the MUST at site 2:5. The same section says of that MUST: 'This is achieved by maintaining a boot count in non-volatile storage and incrementing it each time the OSPF router loses its prior sequence number state.' | OSPFv2 implementations are required to retain the boot count in non-volatile storage for the deployment life of the OSPF router. |
| `4.1:1` | `advisory-in-context` (never bound Ze): the sentence advises on applying a rule stated elsewhere and adds no obligation of its own | A lead-in to the virtual-link key-selection list, which the same paragraph opens as 'Hence, the key should satisfy the following requirements:'. The obligation is carried by that SHOULD list, whose Peers-field bullet names the transit area ID and the virtual endpoint's router ID. | When R1 and R2 are connected to a virtual link, the Peers field must identify the virtual endpoint rather than the virtual link. |
| `4.1:2` | `advisory-in-context` (never bound Ze): the sentence advises on applying a rule stated elsewhere and adds no obligation of its own | The second half of the same lead-in, inside the same construction: 'Hence, the key should satisfy the following requirements:'. The transit area ID requirement is stated by the Peers-field bullet of that SHOULD list. | Since there may be virtual links to the same router, the transit area ID must be part of the identifier. |
| `5:1` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | The computation obligation belongs to RFC 5709 Section 3.3, which the sentence cites. RFC 7474 changes only what this section then lists: the 64-bit sequence number in the First-Hash and the Apad value. | RFC 5709, Section 3.3 describes how the cryptographic authentication must be computed. |
| `5:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The receive-side half of the Apad initialization the send-side sentence at site 5:2 already states. RFC7474-5-2 declares one obligation for both directions: initialize the first 4 octets of Apad to the packet's IP source address on send and on receive. | When an OSPF packet is received, implementations MUST initialize the first 4 octets of Apad to the IP source address from the IP header of the incoming OSPFv2 packet. |

## Superseded

No document obsoletes RFC 7474, so its obligations are stated where they were written.
