# RFC 1350 - The TFTP Protocol (Revision 2)

TFTP. Every requirement listed for RFC 1350, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 6 | of 11 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 2 | of 11 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 11 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 11 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 33 | 33 of 33 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test, its stated claim, and the relevant code are checked against the saved record for changes; the deliberate fault is not run again. Having both positive and negative tests verifies a requirement only after both tests have been shown to detect a fault |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 3 | of 11 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 11 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 11 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 11 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified: it is OS verified once a tagged test checks that layer's behavior on the state Ze installs, with a recorded break, and an OS testing gap until then |
| Optional feature declined | 0 | of 11 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 11 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 11 | of 15 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 11 mandatory requirements: they add up to 11. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | TFTP |
| Automatic checks | Included |
| Requirements | 15 |
| Mandatory requirements (MUST level) | 11 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 3 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 33 |
| Tests linked to requirements | 33 |
| Recorded audit verdicts | 10 |
| Fault test records | 33 |
| Summary | `rfc/short/rfc1350.md` |
| Requirement table | `rfc/requirements/rfc1350.md` |
| RFC text | `rfc/full/rfc1350.txt` |

## Automatic checks

Included in automatic checks: The TFTP Protocol (revision 2), base TFTP read-only server: eleven MUST-level requirements. Eight are met -- 2-1 (512-octet blocks with a short block ending the transfer) and 4-1 (block numbers start at 1 and increment) are {single-polarity: positive} since ze is the DATA sender with no reject path; 4-3 (a fresh transfer TID distinct from port 69) and 5-3 (an exact-multiple file ends with a zero-length DATA block) are proven on the server's side positively and on the client's side both ways; 2-2 (lockstep, advance only after ACK), 2-3 (a duplicate ACK triggers no DATA, the Sorcerer's Apprentice fix in windowSender.awaitACK, internal/plugins/tftpserver/window_send.go), 6-1 (retransmit the last DATA until it is acknowledged) and 7-1 (the ACK timeout ends the transfer of a gone peer) carry positive+negative tags. 5-1 (netascii translation on received data), 4-2 (WRQ acknowledged with an ACK for block 0) and 5-5 (a received octet file returned identical, extraction site 5:2) are gaps: ze is a read-only server that rejects WRQ and accepts only octet mode, and no owner decision declines either. On 2026-10-31 Thomas put TFTP uploads (write requests) in scope for Ze's TFTP server, so all three are owed work, owned by plan/post-release/features/spec-tftp-server-uploads.md. 5-5 restates the obligation of the retired 5-2 under a fresh ordinal, because that retirement was wrong (rfc/corrections/rfc1350.md, 2026-11-14). Ze's TFTP client (the tftp scheme of ze init --from, internal/core/fetch/tftp.go) meets the SHOULDs 4-4 (DATA from another TID draws ERROR 5 and is not written, TestRFC1350ClientRefusesStrangerTID) and 6-2 (it dallies and acknowledges a resent final block, TestRFC1350ClientDallies). The client also carries the receiver's side of 4-3 (it keeps its own TID and sends nothing more to the request port, TestRFC1350ClientKeepsItsTID), 5-3 (a DATA of 0 to 511 octets ends the transfer and a 512-octet one does not, TestRFC1350ClientDataLengthEndsTheTransfer), 7-1 (a lost request is sent again after a timeout and a silent server is an error, TestRFC1350ClientTimeouts) and 2-3 (every DATA is acknowledged, an ERROR is not), so 4-3 and 5-3 carry both polarities.

## Published support status

**Area:** TFTP

**Test verification:** 8 of 11 MUST proven

**Evidence:** unit 8

**Unmet:** RFC1350-4-2, RFC1350-5-1, RFC1350-5-5


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 6 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 5 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **11** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (6):** [`RFC1350-2-2`](#rfc1350-2-2), [`RFC1350-6-1`](#rfc1350-6-1), [`RFC1350-4-3`](#rfc1350-4-3), [`RFC1350-7-1`](#rfc1350-7-1), [`RFC1350-2-3`](#rfc1350-2-3), [`RFC1350-5-3`](#rfc1350-5-3)

**Annotated (including scoped evidence) (5):** [`RFC1350-2-1`](#rfc1350-2-1), [`RFC1350-5-1`](#rfc1350-5-1), [`RFC1350-4-1`](#rfc1350-4-1), [`RFC1350-4-2`](#rfc1350-4-2), [`RFC1350-5-5`](#rfc1350-5-5)

## Figures

- **MUST bar**: Ze verified 8, Not built 3
- **Overview bar**: Ze MUST verified 8, SHOULD verified 2, Not assessed 2, Not built 3

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 11 |
| MUST rows kept (the MUST bar) | 11 |
| Ze verified | 8 |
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
| SHOULD / MAY rows | 4 |
| SHOULD verified | 2 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 2 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. Behavior provided by the operating system or a library is OS verified when a test checks it using the settings Ze installs and has also been shown to detect a deliberate fault; until then, it is an OS testing gap. Tests awaiting verification counts requirements a tagged test covers that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc1350.json](../../../data/rfc/rfc1350.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC1350-2-1` | the file is sent in fixed length blocks of 512 bytes (§2) | MUST | 2 - Overview of the Protocol | **positive:** `unit/verify` [`TestTFTPReadExact512`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/handler_test.go#L455). **positive:** `unit/verify` [`TestTFTPReadLargeFile`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/handler_test.go#L375). **negative:** no negative test. **{single-polarity}:** ze is the DATA sender and always frames output at the block size, ending on a short or zero block (handler.go:360, 373, 379), so no client input can make it emit a non-conforming block and there is no reject path for a negative |
| `RFC1350-2-2` | Each data packet contains one block of data, and must be acknowledged by an acknowledgment packet before the next packet can be sent. (Section 2) | MUST | 2 - Overview of the Protocol | **positive:** `unit/verify` [`TestRFC1350LockstepWaitsForTheACK`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/rfc1350_transfer_test.go#L155). **positive:** `unit/verify` [`TestTFTPReadLargeFile`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/handler_test.go#L378). **negative:** `unit/verify` [`TestRFC1350LockstepWaitsForTheACK`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/rfc1350_transfer_test.go#L157). **negative:** `unit/verify` [`TestTFTPConcurrentLimit`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/handler_test.go#L710) |
| `RFC1350-6-1` | The host sending the last DATA must retransmit it until the packet is acknowledged or the sending host times out. (Section 6) | MUST | 6 - Normal Termination | **positive:** `unit/verify` [`TestRFC1350LastDATARetransmittedUntilAcknowledged`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/rfc1350_transfer_test.go#L273). **positive:** `unit/verify` [`TestTFTPRetransmitOnTimeout`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/handler_test.go#L741). **negative:** `unit/verify` [`TestRFC1350LastDATARetransmittedUntilAcknowledged`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/rfc1350_transfer_test.go#L275) |
| `RFC1350-5-1` | A host which receives netascii mode data must translate the data to its own format. (Section 5) | MUST | 5 - TFTP Packets | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze implements no netascii mode and no owner decision declines it: internal/plugins/tftpserver/handler.go refuses any mode but octet (only octet mode supported) and rejects every WRQ (write not supported), and the client internal/core/fetch/tftp.go::parseTFTPURL refuses any mode but octet, so neither side ever receives netascii data to translate |
| `RFC1350-4-1` | block numbers are consecutive and begin with one (§4) | MUST | 4 - Initial Connection Protocol | **positive:** `unit/verify` [`TestTFTPReadLargeFile`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/handler_test.go#L381). **positive:** `unit/verify` [`TestTFTPReadRequest`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/handler_test.go#L319). **negative:** no negative test. **{single-polarity}:** the server assigns block numbers itself, starting at 1 and incrementing (handler.go:362, 382), so no input can make it emit a non-1-based or non-consecutive number and there is no reject path for a negative |
| `RFC1350-4-2` | Since the positive response to a write request is an acknowledgment packet, in this special case the block number will be zero. (§4) | MUST | 4 - Initial Connection Protocol | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze serves no write request and no owner decision declines writes: internal/plugins/tftpserver/handler.go answers every WRQ with an Illegal Operation error (write not supported), so no WRQ is acknowledged with block 0 |
| `RFC1350-4-3` | each end of the connection chooses a TID for itself, to be used for the duration of that connection (§4) | MUST | 4 - Initial Connection Protocol | **positive:** `unit/verify` [`TestListenTFTPLoopbackRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/rfc1350_socket_integration_linux_test.go#L153). **positive:** `unit/verify` [`TestRFC1350ClientKeepsItsTID`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc1350_client_test.go#L290). **positive:** `unit/verify` [`TestRFC1350ServerChoosesOneTIDForTheTransfer`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/rfc1350_transfer_test.go#L204). **negative:** `unit/verify` [`TestRFC1350ClientKeepsItsTID`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc1350_client_test.go#L293) |
| `RFC1350-7-1` | Timeouts must also be used to detect errors. (Section 7) | MUST | 7 - Premature Termination | **positive:** `unit/verify` [`TestRFC1350ClientTimeouts`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc1350_client_test.go#L359). **positive:** `unit/verify` [`TestRFC1350TimeoutEndsTheTransferOfAGonePeer`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/rfc1350_transfer_test.go#L304). **positive:** `unit/verify` [`TestTFTPRetransmitOnTimeout`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/handler_test.go#L744). **negative:** `unit/verify` [`TestRFC1350ClientTimeouts`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc1350_client_test.go#L362). **negative:** `unit/verify` [`TestRFC1350TimeoutThenACKContinuesTheTransfer`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/rfc1350_transfer_test.go#L340) |
| `RFC1350-2-3` | All packets other than duplicate ACK's and those used for termination are acknowledged unless a timeout occurs [4]. Sending a DATA packet is an acknowledgment for the first ACK packet of the previous DATA packet. (§5) | MUST | 5 - TFTP Packets | **positive:** `unit/verify` [`TestRFC1350DuplicateACKTriggersNoDATA`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/rfc1350_transfer_test.go#L180). **positive:** `unit/verify` [`TestRFC7440ClientWindowOneIsLockstep`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc7440_client_test.go#L82). **negative:** `unit/verify` [`TestRFC1350ClientServerError`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc1350_client_test.go#L226). **negative:** `unit/verify` [`TestRFC1350DuplicateACKTriggersNoDATA`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/rfc1350_transfer_test.go#L182) |
| `RFC1350-5-3` | The data field is from zero to 512 bytes long. If it is 512 bytes long, the block is not the last block of data; if it is from zero to 511 bytes long, it signals the end of the transfer. (§5) | MUST | 5 - TFTP Packets | **positive:** `unit/verify` [`TestRFC1350ClientDataLengthEndsTheTransfer`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc1350_client_test.go#L322). **positive:** `unit/verify` [`TestRFC1350DataFieldLengthEndsTheTransfer`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/rfc1350_transfer_test.go#L233). **positive:** `unit/verify` [`TestTFTPReadEmptyFile`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/handler_test.go#L521). **positive:** `unit/verify` [`TestTFTPReadExact512`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/handler_test.go#L458). **negative:** `unit/verify` [`TestRFC1350ClientDataLengthEndsTheTransfer`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc1350_client_test.go#L325) |
| `RFC1350-5-5` | If a host receives a octet file and then returns it, the returned file must be identical to the original. (§5) | MUST | 5 - TFTP Packets | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze's TFTP server receives no file and no owner decision declines uploads: internal/plugins/tftpserver/handler.go::serveRequests answers every WRQ with an Illegal Operation error (write not supported), so the server never holds a received octet file to return, and the client internal/core/fetch/tftp.go::tftpGet only reads; TFTP uploads are in scope (ai/META-DECISIONS.md) and owed by plan/post-release/features/spec-tftp-server-uploads.md |
| `RFC1350-4-4` | If a source TID does not match, the packet should be discarded as erroneously sent from somewhere else. An error packet should be sent to the source of the incorrect packet, while not disturbing the transfer. (§4) | SHOULD | 4 - Initial Connection Protocol | **positive:** `unit/verify` [`TestRFC1350ClientRefusesStrangerTID`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc1350_client_test.go#L22). **negative:** `unit/verify` [`TestRFC1350ClientRefusesStrangerTID`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc1350_client_test.go#L25) |
| `RFC1350-4-5` | The TID's chosen for a connection should be randomly chosen (§4) | SHOULD | 4 - Initial Connection Protocol | **positive:** no positive test. **negative:** no negative test |
| `RFC1350-6-2` | dallying is encouraged. This means that the host sending the final ACK will wait for a while before terminating in order to retransmit the final ACK if it has been lost. (§6) | SHOULD | 6 - Normal Termination | **positive:** `unit/verify` [`TestRFC1350ClientDallies`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc1350_client_test.go#L74). **negative:** `unit/verify` [`TestRFC1350ClientDallies`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc1350_client_test.go#L77) |
| `RFC1350-5-4` | The error message is intended for human consumption, and should be in netascii. (§5) | SHOULD | 5 - TFTP Packets | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC1350-5-1`](#rfc1350-5-1) A host which receives netascii mode data must translate the data to its own format. (Section 5) | {gap}, no test | ze implements no netascii mode and no owner decision declines it: internal/plugins/tftpserver/handler.go refuses any mode but octet (only octet mode supported) and rejects every WRQ (write not supported), and the client internal/core/fetch/tftp.go::parseTFTPURL refuses any mode but octet, so neither side ever receives netascii data to translate |
| [`RFC1350-4-2`](#rfc1350-4-2) Since the positive response to a write request is an acknowledgment packet, in this special case the block number will be zero. (§4) | {gap}, no test | ze serves no write request and no owner decision declines writes: internal/plugins/tftpserver/handler.go answers every WRQ with an Illegal Operation error (write not supported), so no WRQ is acknowledged with block 0 |
| [`RFC1350-5-5`](#rfc1350-5-5) If a host receives a octet file and then returns it, the returned file must be identical to the original. (§5) | {gap}, no test | ze's TFTP server receives no file and no owner decision declines uploads: internal/plugins/tftpserver/handler.go::serveRequests answers every WRQ with an Illegal Operation error (write not supported), so the server never holds a received octet file to return, and the client internal/core/fetch/tftp.go::tftpGet only reads; TFTP uploads are in scope (ai/META-DECISIONS.md) and owed by plan/post-release/features/spec-tftp-server-uploads.md |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior.

### [`RFC1350-2-1`](#rfc1350-2-1)

the file is sent in fixed length blocks of 512 bytes (§2)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/plugins/tftpserver/handler_test.go::TestTFTPReadExact512, internal/plugins/tftpserver/handler_test.go::TestTFTPReadLargeFile moved. Re-judged 2026-10-31 by an independent auditor after the TFTP windowsize/timeout change: the tagged handler_test units changed only in their claim comments (producer references moved from handler.go line numbers to serveFile, windowSender.sendWindow, readBlock and awaitACK in window_send.go); every assertion is byte-identical. A request with no option is now served by the window sender at windowsize 1, which sends one block and waits in awaitACK, so the unchanged assertions still bind the same producer behaviour. TestTFTPReadExact512 requires block 1 of a 512-byte file to carry exactly 512 bytes and the transfer to continue; TestTFTPReadLargeFile requires three blocks 512,512,476 for 1500 bytes. Sender-only row; single-polarity marker holds.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestTFTPReadExact512`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/handler_test.go#L455) | unit/verify | revert, verified |
| positive | [`TestTFTPReadLargeFile`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/handler_test.go#L375) | unit/verify | revert, verified |

### [`RFC1350-2-2`](#rfc1350-2-2)

Each data packet contains one block of data, and must be acknowledged by an acknowledgment packet before the next packet can be sent. (Section 2)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/plugins/tftpserver/handler_test.go::TestTFTPConcurrentLimit, internal/plugins/tftpserver/handler_test.go::TestTFTPReadLargeFile moved. Re-judged 2026-10-31 by an independent auditor after the TFTP windowsize/timeout change: the tagged handler_test units changed only in their claim comments (producer references moved from handler.go line numbers to serveFile, windowSender.sendWindow, readBlock and awaitACK in window_send.go); every assertion is byte-identical. A request with no option is now served by the window sender at windowsize 1, which sends one block and waits in awaitACK, so the unchanged assertions still bind the same producer behaviour. The operative MUST is the sender waiting for the ACK: TestRFC1350LockstepWaitsForTheACK requires silence for 1 s with block 1 unacked, then block 2 after ACK 1; TestTFTPConcurrentLimit holds an unacked transfer in awaitACK so the second request is refused.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestTFTPConcurrentLimit`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/handler_test.go#L710) | unit/verify | mutant, verified |
| negative | [`TestRFC1350LockstepWaitsForTheACK`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/rfc1350_transfer_test.go#L157) | unit/verify | revert, verified |
| positive | [`TestTFTPReadLargeFile`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/handler_test.go#L378) | unit/verify | revert, verified |
| positive | [`TestRFC1350LockstepWaitsForTheACK`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/rfc1350_transfer_test.go#L155) | unit/verify | revert, verified |

### [`RFC1350-6-1`](#rfc1350-6-1)

The host sending the last DATA must retransmit it until the packet is acknowledged or the sending host times out. (Section 6)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/plugins/tftpserver/handler_test.go::TestTFTPRetransmitOnTimeout moved. Re-judged 2026-10-31 by an independent auditor after the TFTP windowsize/timeout change: the tagged handler_test units changed only in their claim comments (producer references moved from handler.go line numbers to serveFile, windowSender.sendWindow, readBlock and awaitACK in window_send.go); every assertion is byte-identical. A request with no option is now served by the window sender at windowsize 1, which sends one block and waits in awaitACK, so the unchanged assertions still bind the same producer behaviour. TestRFC1350LastDATARetransmittedUntilAcknowledged and TestTFTPRetransmitOnTimeout: the unacked last DATA is resent byte for byte after the timeout (serveFile resends the window from first on errNoACK), and after its ACK silence follows.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1350LastDATARetransmittedUntilAcknowledged`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/rfc1350_transfer_test.go#L275) | unit/verify | revert, verified |
| positive | [`TestTFTPRetransmitOnTimeout`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/handler_test.go#L741) | unit/verify | revert, verified |
| positive | [`TestRFC1350LastDATARetransmittedUntilAcknowledged`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/rfc1350_transfer_test.go#L273) | unit/verify | revert, verified |

### [`RFC1350-5-1`](#rfc1350-5-1)

A host which receives netascii mode data must translate the data to its own format. (Section 5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC1350-5-1, so there is no linked test.

### [`RFC1350-4-1`](#rfc1350-4-1)

block numbers are consecutive and begin with one (§4)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/plugins/tftpserver/handler_test.go::TestTFTPReadLargeFile, internal/plugins/tftpserver/handler_test.go::TestTFTPReadRequest moved. Re-judged 2026-10-31 by an independent auditor after the TFTP windowsize/timeout change: the tagged handler_test units changed only in their claim comments (producer references moved from handler.go line numbers to serveFile, windowSender.sendWindow, readBlock and awaitACK in window_send.go); every assertion is byte-identical. A request with no option is now served by the window sender at windowsize 1, which sends one block and waits in awaitACK, so the unchanged assertions still bind the same producer behaviour. Numbering is the sender's: TestTFTPReadRequest asserts block 1 first, TestTFTPReadLargeFile asserts 1,2,3 (serveFile starts first at 1, sendWindow writes first+sent). Single-polarity marker holds for the server.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestTFTPReadLargeFile`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/handler_test.go#L381) | unit/verify | revert, verified |
| positive | [`TestTFTPReadRequest`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/handler_test.go#L319) | unit/verify | revert, verified |

### [`RFC1350-4-2`](#rfc1350-4-2)

Since the positive response to a write request is an acknowledgment packet, in this special case the block number will be zero. (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC1350-4-2, so there is no linked test.

### [`RFC1350-4-3`](#rfc1350-4-3)

each end of the connection chooses a TID for itself, to be used for the duration of that connection (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Both ends are now tagged. Client: tftpPeer.read fails the test on any client packet whose source address or port differs from the RRQ's, so every client test checks that the client keeps its TID. TestRFC1350ClientKeepsItsTID also requires that nothing more reaches the request port for 300 ms once the server answered from its own TID. Server: TestListenTFTPLoopbackRoundTrip and TestRFC1350ServerChoosesOneTIDForTheTransfer are unchanged in substance; handleRRQ and runTransfer changed only by identifier renames.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1350ClientKeepsItsTID`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc1350_client_test.go#L293) | unit/verify | revert, verified |
| positive | [`TestRFC1350ClientKeepsItsTID`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc1350_client_test.go#L290) | unit/verify | revert, verified |
| positive | [`TestListenTFTPLoopbackRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/rfc1350_socket_integration_linux_test.go#L153) | unit/verify | revert, verified |
| positive | [`TestRFC1350ServerChoosesOneTIDForTheTransfer`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/rfc1350_transfer_test.go#L204) | unit/verify | revert, verified |

### [`RFC1350-7-1`](#rfc1350-7-1)

Timeouts must also be used to detect errors. (Section 7)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/plugins/tftpserver/handler_test.go::TestTFTPRetransmitOnTimeout moved. Re-judged 2026-10-31 by an independent auditor after the TFTP windowsize/timeout change: the tagged handler_test units changed only in their claim comments (producer references moved from handler.go line numbers to serveFile, windowSender.sendWindow, readBlock and awaitACK in window_send.go); every assertion is byte-identical. A request with no option is now served by the window sender at windowsize 1, which sends one block and waits in awaitACK, so the unchanged assertions still bind the same producer behaviour. Client half unchanged: TestRFC1350ClientTimeouts (lost RRQ resent after one timeout; a silent server fails with 'no answer'). Server half: TestTFTPRetransmitOnTimeout observes the retransmission the awaitACK deadline triggers, with TestRFC1350TimeoutEndsTheTransferOfAGonePeer and TestRFC1350TimeoutThenACKContinuesTheTransfer.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1350ClientTimeouts`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc1350_client_test.go#L362) | unit/verify | revert, verified |
| negative | [`TestRFC1350TimeoutThenACKContinuesTheTransfer`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/rfc1350_transfer_test.go#L340) | unit/verify | revert, verified |
| positive | [`TestRFC1350ClientTimeouts`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc1350_client_test.go#L359) | unit/verify | revert, verified |
| positive | [`TestTFTPRetransmitOnTimeout`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/handler_test.go#L744) | unit/verify | revert, verified |
| positive | [`TestRFC1350TimeoutEndsTheTransferOfAGonePeer`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/rfc1350_transfer_test.go#L304) | unit/verify | revert, verified |

### [`RFC1350-2-3`](#rfc1350-2-3)

All packets other than duplicate ACK's and those used for termination are acknowledged unless a timeout occurs [4]. Sending a DATA packet is an acknowledgment for the first ACK packet of the previous DATA packet. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Receiver half now tagged. Positive: TestRFC7440ClientWindowOneIsLockstep, where every DATA must draw its own ACK within tftpTimeout/2, before the server sends the next one. Negative: TestRFC1350ClientServerError, where an ERROR (a termination packet) must draw nothing for 300 ms and the fetch must fail naming code 1 and its message. Sender half unchanged: TestRFC1350DuplicateACKTriggersNoDATA, where a duplicate ACK draws no DATA for 1 s and a fresh ACK draws the next block.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1350ClientServerError`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc1350_client_test.go#L226) | unit/verify | revert, verified |
| negative | [`TestRFC1350DuplicateACKTriggersNoDATA`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/rfc1350_transfer_test.go#L182) | unit/verify | revert, verified |
| positive | [`TestRFC7440ClientWindowOneIsLockstep`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc7440_client_test.go#L82) | unit/verify | revert, verified |
| positive | [`TestRFC1350DuplicateACKTriggersNoDATA`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/rfc1350_transfer_test.go#L180) | unit/verify | revert, verified |

### [`RFC1350-5-3`](#rfc1350-5-3)

The data field is from zero to 512 bytes long. If it is 512 bytes long, the block is not the last block of data; if it is from zero to 511 bytes long, it signals the end of the transfer. (§5)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/plugins/tftpserver/handler_test.go::TestTFTPReadEmptyFile, internal/plugins/tftpserver/handler_test.go::TestTFTPReadExact512 moved. Re-judged 2026-10-31 by an independent auditor after the TFTP windowsize/timeout change: the tagged handler_test units changed only in their claim comments (producer references moved from handler.go line numbers to serveFile, windowSender.sendWindow, readBlock and awaitACK in window_send.go); every assertion is byte-identical. A request with no option is now served by the window sender at windowsize 1, which sends one block and waits in awaitACK, so the unchanged assertions still bind the same producer behaviour. Sender half: TestTFTPReadExact512 (512-byte file gives 512 then 0) and TestTFTPReadEmptyFile (one zero-length block 1 ends it); readBlock returns an empty block past EOF and sendWindow marks n < blksize final. Receiver half unchanged: TestRFC1350ClientDataLengthEndsTheTransfer.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1350ClientDataLengthEndsTheTransfer`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc1350_client_test.go#L325) | unit/verify | revert, verified |
| positive | [`TestRFC1350ClientDataLengthEndsTheTransfer`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc1350_client_test.go#L322) | unit/verify | revert, verified |
| positive | [`TestTFTPReadEmptyFile`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/handler_test.go#L521) | unit/verify | revert, verified |
| positive | [`TestTFTPReadExact512`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/handler_test.go#L458) | unit/verify | revert, verified |
| positive | [`TestRFC1350DataFieldLengthEndsTheTransfer`](https://github.com/ze-software/ze/blob/main/internal/plugins/tftpserver/rfc1350_transfer_test.go#L233) | unit/verify | revert, verified |

### [`RFC1350-5-5`](#rfc1350-5-5)

If a host receives a octet file and then returns it, the returned file must be identical to the original. (§5)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC1350-5-5, so there is no linked test.

### [`RFC1350-4-4`](#rfc1350-4-4)

If a source TID does not match, the packet should be discarded as erroneously sent from somewhere else. An error packet should be sent to the source of the incorrect packet, while not disturbing the transfer. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC1350ClientRefusesStrangerTID: mid-transfer, DATA block 2 'intruder' (8 octets, so it would be final) from another loopback port must draw ERROR code exactly 5 back to that port, and the transfer with the server's TID must continue to ACK 2 with the file holding only the server's 532 octets. A client that accepted the stranger ends on 'intruder' (red); one that only discarded it gets no ERROR (red). Only a different port is exercised, not a different address; fromPeer compares both.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1350ClientRefusesStrangerTID`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc1350_client_test.go#L25) | unit/verify | revert, verified |
| positive | [`TestRFC1350ClientRefusesStrangerTID`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc1350_client_test.go#L22) | unit/verify | revert, verified |

### [`RFC1350-6-2`](#rfc1350-6-2)

dallying is encouraged. This means that the host sending the final ACK will wait for a while before terminating in order to retransmit the final ACK if it has been lost. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. TestRFC1350ClientDallies now sets the new tftpDally (1 s) instead of tftpTimeout; the assertions are unchanged. After the final ACK 2, a resent final DATA 2 must draw ACK 2 again within tftpTimeout/2, so a client that exits at once is red. A resent older block 1 must draw nothing for 200 ms, so a dally that ACKs anything is red.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC1350ClientDallies`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc1350_client_test.go#L77) | unit/verify | revert, verified |
| positive | [`TestRFC1350ClientDallies`](https://github.com/ze-software/ze/blob/main/internal/core/fetch/rfc1350_client_test.go#L74) | unit/verify | revert, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | independent judge, spec-rfc-verdict-fix-services (session 869df689) |
| Signed off | 2026-09-30 |
| Register | prose |
| Source | rfc/full/rfc1350.txt |
| Source fingerprint | 37aca32d5dfaf1a8 |
| Record | rfc/extraction/rfc1350.json |
| Mapped sentences | 5 |
| Declined as scope | 5 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | skipped (front-matter) | Title block, Status of this Memo, Summary and Acknowlegements. The Summary restates the protocol in one paragraph and the Acknowlegements name the authors of the 1992 revision and the Sorcerer's Apprentice fix. Neither directs a TFTP speaker. |
| `1` | Purpose | 0 | reviewed | Purpose. Says what TFTP is, that it runs over UDP, that it lacks directory listing and user authentication, and that it passes 8-bit bytes. It names the three transfer modes: netascii, octet and mail. The one directive-shaped sentence is 'The mail mode is obsolete and should not be implemented or used', which is advisory and states no gated obligation; the mail-mode obligation itself is site 5:3, excluded below. Ze accepts only octet mode (parseRRQ callers reject any other mode in handleRRQ, internal/plugins/tftpserver/handler.go). No gated requirement of rfc/short/rfc1350.md is read from this section. |
| `2` | Overview of the Protocol | 1 | reviewed | Overview of the Protocol. Its one modal sentence is site 2:1, the lockstep obligation, mapped below. The rest is indicative and states two obligations rfc/short/rfc1350.md gates with no modal behind them. 'the connection is opened and the file is sent in fixed length blocks of 512 bytes' is where RFC1350-2-1 is read from, declared unsourced below. 'A data packet of less than 512 bytes signals termination of a transfer' is the framing rule RFC1350-5-3 turns into the exact-multiple terminator; the id names section 5, so it is declared there. The paragraph on error handling ('Most errors cause termination of the connection', 'TFTP recognizes only one error condition that does not cause termination, the source port of a received packet being incorrect') is indicative and its two obligations are stated normatively in sections 4 and 7. The duplicate-ACK exception this section's retransmission paragraph implies is stated in section 5 and RFC1350-2-3 is declared there. |
| `3` | Relation to other Protocols | 1 | reviewed | Relation to other Protocols. Describes the header stack (local medium, Internet, Datagram, TFTP) and says TFTP specifies no value in the Internet header while the Datagram source and destination ports carry the TIDs. Its one modal sentence is site 3:1, excluded below as a description of the datagram layer's port range. No gated requirement of rfc/short/rfc1350.md is read from this section. |
| `4` | Initial Connection Protocol | 0 | reviewed | Initial Connection Protocol. The section that carries the most gated obligations of the document and states every one of them in the indicative, so the modal scan sees none and derives zero sites here. 'Each data packet has associated with it a block number; block numbers are consecutive and begin with one' is RFC1350-4-1. 'Since the positive response to a write request is an acknowledgment packet, in this special case the block number will be zero' is RFC1350-4-2. 'In order to create a connection, each end of the connection chooses a TID for itself, to be used for the duration of that connection' is RFC1350-4-3. All three are declared unsourced below. The remaining normative material is advisory and ungated: the TIDs 'should be randomly chosen' (RFC1350-4-5) and a packet whose source TID does not match 'should be discarded' with an error packet sent to the wrong source 'while not disturbing the transfer' (RFC1350-4-4). The write-establishment example and the duplicated-request narrative that closes the section are worked examples and direct nobody. |
| `5` | TFTP Packets | 5 | reviewed | TFTP Packets. The wire-format section and the largest site cluster: five of the document's ten modal sentences sit here. Two are mapped (5:1 netascii translation, 5:2 octet round-trip identity) and three are excluded (5:3 mail mode, 5:4 the DEC-20 special-mode example, 5:5 the caution on defining new modes). Two further gated rows are read from indicative sentences of this section and declared unsourced below. RFC1350-5-3, the zero-length final DATA block, is read from 'The data field is from zero to 512 bytes long. If it is 512 bytes long, the block is not the last block of data; if it is from zero to 511 bytes long, it signals the end of the transfer.' RFC1350-2-3, the Sorcerer's Apprentice fix, is read from 'All packets other than duplicate ACK's and those used for termination are acknowledged unless a timeout occurs [4].' That sentence is the only place RFC 1350 states the duplicate-ACK exception the 1992 revision was written to add, and it carries no modal; the id names section 2 because the row once cited the overview and RFC 1123 Section 4.2; since f4a4cea195 rfc/short/rfc1350.md quotes this sentence and cites section 5, and the id keeps its old spelling (rfc/corrections/rfc1350.md, 2026-11-14), so the row is homed here on the section the sentence is in rather than on the section its id spells. The opcode table, the four packet figures, the case-insensitive mode string, the block-number and data-length rules of the DATA figure, and the ERROR packet's human-readable message (advisory, RFC1350-5-4) complete the section. |
| `6` | Normal Termination | 1 | reviewed | Normal Termination. Its one modal sentence is site 6:1, the last-DATA retransmission obligation, mapped below. The rest is the dallying paragraph, advisory and carried by RFC1350-6-2, plus the indicative statement that the end of a transfer is marked by a DATA packet of 0 to 511 bytes, which corroborates RFC1350-5-3 declared on section 5. |
| `7` | Premature Termination | 1 | reviewed | Premature Termination. Two sentences. The ERROR packet is 'only a courtesy since it will not be retransmitted or acknowledged', which is indicative, and 'Timeouts must also be used to detect errors', which is site 7:1, mapped below. |
| `I` | not stated | 1 | reviewed | Appendix, and everything the derivation folds under it: the header order figure, the four packet format figures, the read-establishment example, the error code table (values 0 to 7), the UDP header reproduced for convenience, the References, Security Considerations and the Author's Address. The figures and tables restate section 5's formats and section 4's establishment steps and direct nobody; the UDP header is reproduced with the RFC's own note that 'TFTP need not be implemented on top of the Internet User Datagram Protocol'. The one modal sentence is site I:1, in Security Considerations, excluded below as binding the administrator who grants rights to the server process. No gated requirement of rfc/short/rfc1350.md is read from this section. |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `3:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | A description of the datagram layer, not a directive to a TFTP speaker. The sentence derives a range from a property of the protocol underneath it: TIDs are handed to UDP to be used as ports, 'therefore they must be between 0 and 65,535'. The bound is the width of the UDP port field, so no TFTP implementation can violate it and none can be tested against it. Ze obtains its transfer TID from net.DialUDP in handleRRQ (internal/plugins/tftpserver/handler.go) and never chooses a port number itself. rfc/short/rfc1350.md declares no requirement for this sentence, and the TID obligation it does declare, RFC1350-4-3, is read from section 4 and declared unsourced there. | The transfer identifiers (TID's) used by TFTP are passed to the Datagram layer to be used as ports; therefore they must be between 0 and 65,535. |
| `5:3` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the mail-mode role, which RFC 1350 retires in its own section 1: 'mail, netascii characters sent to a user rather than a file. (The mail mode is obsolete and should not be implemented or used.)' The sentence tells a host that offers mail mode that such a transfer begins with a WRQ and names a recipient in place of a file. Ze plays no mail-mode role at all: handleRRQ accepts only 'octet' and the server rejects WRQ outright in serve (internal/plugins/tftpserver/handler.go). rfc/short/rfc1350.md declares no requirement for mail mode. | Mail mode uses the name of a mail recipient in place of a file and must begin with a WRQ. |
| `5:4` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | A worked example, not a directive. The sentence sits inside the DEC-20 narrative the section opens with 'One might create a special mode for such a machine which read all the bits in a word, but in which the receiver stored the information in 8-bit format', and the RFC closes the narrative by saying 'No such machine or application specific modes have been specified in TFTP'. The 'must' describes what such a hypothetical mode would need in order to be useful, and binds no speaker of the protocol as specified. rfc/short/rfc1350.md declares no requirement for it. | When such a file is retrieved from the storage site, it must be restored to its original form to be useful, so the reverse mode must also be implemented. |
| `5:5` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | A caution attached to a permission, naming no observable behavior. The enclosing construction is 'It is also possible to define other modes for cooperating pairs of hosts, although this must be done with care', and the two sentences after it say 'There is no requirement that any other hosts implement these. There is no central authority that will define these modes or assign them names.' Care is not a wire behavior a test can assert or a decoder can violate, and the RFC itself says the sentence creates no requirement. rfc/short/rfc1350.md declares none for it. | It is also possible to define other modes for cooperating pairs of hosts, although this must be done with care. |
| `I:1` | `binds-another-role` (never bound Ze): the obligation is addressed to a role Ze never acts as. Presumed wrong until justified: Ze rarely implements one side of a protocol, so the reason beside this row must name the role, show Ze never acts as it, and cite the producer that would. | Binds the system administrator who grants file system rights to the TFTP server process, a role RFC 1350 names in the sentence itself: 'care must be taken in the rights granted to a TFTP server process'. The obligation is a deployment decision made outside the protocol and outside ze, and the sentence after it describes the common deployment rather than requiring one: 'TFTP is often installed with controls such that only files that have public read access are available via TFTP and writing files via TFTP is disallowed.' Ze confines every transfer to the configured root through resolvePath (internal/plugins/tftpserver/handler.go) and serves reads only, which is the posture the sentence recommends to that administrator, but the rights on the files themselves are not ze's to grant. rfc/short/rfc1350.md declares no requirement for it. | Since TFTP includes no login or access control mechanisms, care must be taken in the rights granted to a TFTP server process so as not to violate the security of the server hosts file system. |

## Superseded

No document obsoletes RFC 1350, so its obligations are stated where they were written.
