# RFC 3948 - UDP Encapsulation of IPsec ESP Packets

UDP encapsulation of ESP. Every requirement listed for RFC 3948, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 7 | of 11 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 2 | of 11 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 11 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Tests shown to detect a fault | 80 | 80 of 88 tests linked to requirements, 7 with no fault record, 1 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Partial test coverage | 1 | of 11 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 1 | of 11 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Audit verdicts | 10 | of 11 mandatory requirements reviewed | 1 weak, wrong or unimplemented, 5 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 11 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 11 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 11 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 11 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 11 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 11 | of 16 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 11 mandatory requirements: they add up to 11. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | UDP encapsulation of ESP |
| Automatic checks | Included |
| Requirements | 16 |
| Mandatory requirements (MUST level) | 11 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 1 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 88 |
| Tests linked to requirements | 88 |
| Recorded audit verdicts | 10 |
| Fault test records | 81 |
| Summary | `standards/rfc/short/rfc3948.md` |
| Requirement table | `standards/rfc/requirements/rfc3948.md` |
| RFC text | `standards/rfc/full/rfc3948.txt` |

## Automatic checks

Included in automatic checks: UDP Encapsulation of IPsec ESP Packets (NAT-Traversal): eleven MUST-level requirements. Eight are met with tags in internal/component/ike: 2.1-1 (the ESP SPI is never zero), 2.1-3 (demultiplex on port 4500 -- a four-zero-byte marker is IKE, a single 0xFF byte is a NAT keepalive, otherwise ESP), 2.2-1 (the non-ESP marker of four zero bytes is prepended to IKE), 1-1 (a tunnel-mode client supports tunnel mode: every Child SA that negotiated no USE_TRANSPORT_MODE installs as tunnel, and a peer request the operator did not configure cannot change that), and 4-3 (a received NAT-keepalive reaches no SA, so it is never read as evidence the connection is live) carry positive+negative tags; 2.1-2 (the ESP SA's UDP-encapsulation ports are the ports the IKE SA uses: the peer's authenticated IKE port and this node's NAT-T socket port), 4-1 (NAT keepalives are sent at a conservative sub-binding-timeout interval) and 2.3-2 (the keepalive payload is one octet of 0xFF) are {single-polarity: positive} with new tests. The last three ids were extracted by the 2026-08-31 extraction sign-off, which found their sites unmapped. 3.1.2-1 (the inner checksum after a transport-mode decapsulation) and 3.1.2-2 (tunnel-mode TCP checksums are verified) are performed by the kernel via XFRM_ENCAP_ESPINUDP, in the mode Ze installs; 3.1.2-1 is {partial}, because Linux does for TCP what the section allows and leaves a UDP checksum as the peer wrote it. 2.1-4 (do not depend on a zero UDP checksum) is a gap: VPP v26.06 tunnel-mode UDP-encapsulated ESP receipt with both non-zero and zero IPv4 UDP checksums is verified live (e1b8e94eef, ./le test deployment vpp scenario ipsec), while on Linux ze's IKE never inspects the UDP checksum and the kernel verifies a nonzero one with no test over the socket ze opens.

## Published support status

**Area:** UDP encapsulation of ESP

**Test verification:** 9 of 11 MUST proven

**Evidence:** interop 1, unit 8

**Unmet:** RFC3948-2.1-4, RFC3948-3.1.2-1


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 7 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 4 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 1 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **11** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (7):** [`RFC3948-2.1-1`](#rfc3948-2.1-1), [`RFC3948-2.1-2`](#rfc3948-2.1-2), [`RFC3948-3.1.2-2`](#rfc3948-3.1.2-2), [`RFC3948-1-1`](#rfc3948-1-1), [`RFC3948-4-3`](#rfc3948-4-3), [`RFC3948-5.1-1`](#rfc3948-5.1-1), [`RFC3948-5.2-1`](#rfc3948-5.2-1)

**Annotated (including scoped evidence) (4):** [`RFC3948-3.1.2-1`](#rfc3948-3.1.2-1), [`RFC3948-2.1-4`](#rfc3948-2.1-4), [`RFC3948-2.3-2`](#rfc3948-2.3-2), [`RFC3948-3.1.1-1`](#rfc3948-3.1.1-1)

**Partial test coverage (subset of annotated; zero whole-requirement credit) (1):** [`RFC3948-3.1.2-1`](#rfc3948-3.1.2-1)

## Figures

- **MUST bar**: Ze verified 9, Not built 2
- **Overview bar**: Ze MUST verified 9, SHOULD verified 2, Not assessed 3, Not built 2

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 11 |
| MUST rows kept (the MUST bar) | 11 |
| Ze verified | 9 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 2 |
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

Source: [data/rfc/rfc3948.json](../../../../../data/rfc/rfc3948.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC3948-2.1-1` | The SPI field in the ESP header MUST NOT be a zero value. (S2.1) | MUST NOT | 2.1 - UDP-Encapsulated ESP Header Format | **positive:** `unit/verify` [`TestChildRekeyRequestUsesPeerSPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc4303_peer_spi_test.go#L321). **positive:** `unit/verify` [`TestChildRekeyResponseUsesPeerSPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc4303_peer_spi_test.go#L377). **positive:** `unit/verify` [`TestGenerateESPSPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/child_test.go#L257). **positive:** `unit/verify` [`TestRFC3948GeneratedESPSPIIsNeverZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_spi_test.go#L28). **positive:** `unit/verify` [`TestRFC3948OutboundESPSPIIsNeverZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_spi_test.go#L72). **positive:** `unit/verify` [`TestResponderUsesPeerSPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc4303_peer_spi_test.go#L228). **negative:** `unit/verify` [`TestChildRekeyRequestRefusesPeerSPIZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc4303_peer_spi_test.go#L295). **negative:** `unit/verify` [`TestChildRekeyResponseRefusesPeerSPIZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc4303_peer_spi_test.go#L349). **negative:** `unit/verify` [`TestGenerateESPSPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/child_test.go#L271). **negative:** `unit/verify` [`TestRFC3948GeneratedESPSPIIsNeverZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_spi_test.go#L29). **negative:** `unit/verify` [`TestRFC3948OutboundESPSPIIsNeverZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_spi_test.go#L73). **negative:** `unit/verify` [`TestResponderRefusesPeerSPIZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc4303_peer_spi_test.go#L192) |
| `RFC3948-2.1-2` | the Source Port and Destination Port MUST be the same as that used by IKE traffic (S2.1) | MUST | 2.1 - UDP-Encapsulated ESP Header Format | **positive:** `unit/verify` [`TestChildSANATTEncapPorts`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/child_test.go#L294). **positive:** `unit/verify` [`TestRFC3948ChildSAFollowsANATMappedPeerPort500`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_encap_port_test.go#L110). **positive:** `unit/verify` [`TestRFC3948EAPResponderChildSAEncapsulatesToTheIKEPeerPort`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_encap_port_test.go#L326). **positive:** `unit/verify` [`TestRFC3948RebindMigratesTunnelChildSAs`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_rebind_test.go#L231). **positive:** `unit/verify` [`TestRFC3948RebindRekeysTransportChildSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_rebind_test.go#L297). **positive:** `unit/verify` [`TestRFC3948RebindRekeysWithoutAMigrator`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_rebind_test.go#L274). **positive:** `unit/verify` [`TestRFC3948ResponderChildSAEncapsulatesToTheIKEPeerPort`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_encap_port_test.go#L302). **negative:** `unit/verify` [`TestRFC3948ChildSARefusesEncapWithoutAnIKEPort`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_encap_port_test.go#L173). **negative:** `unit/verify` [`TestRFC3948RebindNotRunWithoutAnAdoptedMove`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_rebind_test.go#L368) |
| `RFC3948-3.1.2-1` | Depending on local policy, one of the following MUST be done: 1. If the protocol header after the ESP header is a TCP/UDP header and the peer's real source and destination IP address have been received according to [RFC3947], incrementally recompute the TCP/UDP checksum: * Subtract the IP source address in the received packet from the checksum. * Add the real IP source address received via IKE to the checksum (obtained from the NAT-OA) * Subtract the IP destination address in the received packet from the checksum. * Add the real IP destination address received via IKE to the checksum (obtained from the NAT-OA). Note: If the received and real address are the same for a given address (e.g., say the source address), the operations cancel and don't need to be performed. 2. If the protocol header after the ESP header is a TCP/UDP header, recompute the checksum field in the TCP/UDP header. 3. If the protocol header after the ESP header is a UDP header, set the checksum field to zero in the UDP header. If the protocol after the ESP header is a TCP header, and if there is an option to flag to the stack that the TCP checksum does not need to be computed, then that flag MAY be used. (S3.1.2) | MUST | 3.1.2 - Transport Mode Decapsulation NAT Procedure | **positive:** `unit/verify` [`TestRFC3948TransportChildInstallsTransportStateOverUDP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_checksum_mode_integration_linux_test.go#L115). **negative:** `unit/verify` [`TestRFC3948TunnelChildInstallsTunnelStateOverUDP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_checksum_mode_integration_linux_test.go#L137). **positive:** `interop/nightly` [`checkNATTTransportInnerChecksum`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/ipsec/checkers.go#L1841). **negative:** `interop/nightly` [`checkNATTTunnelInnerChecksum`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/ipsec/checkers.go#L1890). **{partial}:** tested "If the protocol after the ESP header is a TCP header, and if there is an option to flag to the stack that the TCP checksum does not need to be computed, then that flag MAY be used."; gap "If the protocol header after the ESP header is a UDP header, set the checksum field to zero in the UDP header."; internal/component/ike/dataplane/xfrm_linux.go::xfrmStateFromParams installs the transport-mode state with its ESP-in-UDP template, and Linux then decapsulates. It takes the third procedure for TCP only: it flags its stack to skip the inner checksum, for UDP too, and neither recomputes a UDP checksum nor sets the field to zero, so a UDP header keeps the value the peer computed over its address behind the NAT (Linux limitation LL-XFRM-ESPINUDP-UDP-CHECKSUM). The payload is still delivered to a UDP socket. **Partial test coverage:** Tests and fault test records cover only the part marked Tested; they do not verify the whole requirement. weak (the tests pass over code that does not enforce the requirement), shifted: internal/component/ike/engine/rfc3948_inner_checksum_mode_integration_linux_test.go::TestRFC3948TransportChildInstallsTransportStateOverUDP, internal/component/ike/engine/rfc3948_inner_checksum_mode_integration_linux_test.go::TestRFC3948TunnelChildInstallsTunnelStateOverUDP, internal/le/interoplab/ipsec/checkers.go::checkNATTTransportInnerChecksum, internal/le/interoplab/ipsec/checkers.go::checkNATTTunnelInnerChecksum moved. RFC 3948 Section 3.1.2. TCP is observed: 'If the protocol after the ESP header is a TCP header, and if there is an option to flag to the stack that the TCP checksum does not need to be computed, then that flag MAY be used.' checkNATTTransportInnerChecksum sends a TCP segment with a corrupt inner checksum over a transport-mode ESP-in-UDP Child SA, and Ze's host answers it with a reset and counts no checksum error. checkNATTTunnelInnerChecksum sends the same segment in tunnel mode, where it is counted in Tcp.InCsumErrors and draws no reset. TestRFC3948TransportChildInstallsTransportStateOverUDP and TestRFC3948TunnelChildInstallsTunnelStateOverUDP show that the kernel holds the mode Ze negotiated, with the ESP-in-UDP template, and each has a recorded break of createFirstChildSA. UDP is the gap: 'If the protocol header after the ESP header is a UDP header, set the checksum field to zero in the UDP header.' TestEncapTransportLeavesInnerUDPChecksum read the field after decapsulation as 0x4a3d, the value sent, where 0xde4c is right for the addresses, so Linux neither recomputes the checksum nor sets the field to zero. The verdict is weak and not partial because checkNATTTunnelInnerChecksum has no record of a break that proves it: its record is a foreign-producer escape. |
| `RFC3948-3.1.2-2` | Tunnel mode TCP checksums MUST be verified (S3.1.2) | MUST | 3.1.2 - Transport Mode Decapsulation NAT Procedure | **positive:** `unit/verify` [`TestRFC3948TunnelChildInstallsTunnelStateOverUDP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_checksum_mode_integration_linux_test.go#L133). **negative:** `unit/verify` [`TestRFC3948TransportChildInstallsTransportStateOverUDP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_checksum_mode_integration_linux_test.go#L119). **positive:** `interop/nightly` [`checkNATTTunnelInnerChecksum`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/ipsec/checkers.go#L1887). **negative:** `interop/nightly` [`checkNATTTransportInnerChecksum`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/ipsec/checkers.go#L1844) |
| `RFC3948-2.1-4` | receivers MUST NOT depend on the UDP checksum being a zero value (S2.1) | MUST NOT | 2.1 - UDP-Encapsulated ESP Header Format | **positive:** no positive test. **negative:** no negative test. **{gap}:** on VPP v26.06 (internal/component/ike/dataplane/vpp.go), tunnel-mode UDP-encapsulated ESP receipt with both non-zero and zero IPv4 UDP checksums is verified live (e1b8e94eef, ./le test deployment vpp scenario ipsec, probe-esp-udp4500-decrypted and probe-esp-udp4500-zero-csum); the Linux socket half remains a gap because ze's IKE reads port 4500 through the OS UDP socket (internal/component/ike/engine/register.go::runEngine) and never inspects the UDP checksum, and Linux ESP-in-UDP decapsulation verifies a nonzero checksum without depending on zero, but no test over the socket ze opens asserts it |
| `RFC3948-4-1` | A peer SHOULD send a NAT-keepalive packet if a need for it is detected according to [RFC3947] and if no other packet to the peer has been sent in M seconds. (S4) | SHOULD | 4 - NAT Keepalive Procedure | **positive:** `unit/verify` [`TestNATKeepalive`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/rfc3948_keepalive_test.go#L17). **positive:** `unit/verify` [`TestRFC3948KeepaliveIdleWindowNeverExceedsM`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/rfc3948_keepalive_window_test.go#L13). **positive:** `unit/verify` [`TestRFC3948KeepaliveStartsWhenNATDetected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_keepalive_need_test.go#L76). **positive:** `unit/verify` [`TestRFC3948MobikeKeepaliveWhenNATDetected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_keepalive_need_test.go#L120). **negative:** `unit/verify` [`TestRFC3948MobikeNoKeepaliveWithoutDetectedNAT`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_keepalive_need_test.go#L137). **negative:** `unit/verify` [`TestRFC3948NoKeepaliveWithoutDetectedNAT`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_keepalive_need_test.go#L99). **negative:** `unit/verify` [`TestRFC3948UnsetKeepaliveIntervalFallsBackToM`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/rfc3948_keepalive_window_test.go#L68) |
| `RFC3948-1-1` | IPsec tunnel mode clients MUST support tunnel mode (S1) | MUST | 1 - Introduction | **positive:** `unit/verify` [`TestChildSAInstallsInDataplane`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/child_test.go#L197). **positive:** `unit/verify` [`TestTunnelModeIsTheChildSADefault`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/child_test.go#L486). **negative:** `unit/verify` [`TestTunnelModeIsTheChildSADefault`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/child_test.go#L527) |
| `RFC3948-2.3-2` | The sender MUST use a one-octet-long payload with the value 0xFF. (S2.3) | MUST | 2.3 - NAT-Keepalive Packet Format | **positive:** `unit/verify` [`TestNATKeepalive`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/rfc3948_keepalive_test.go#L20). **negative:** no negative test. **{single-polarity}:** the keepalive payload is a fixed one-octet constant (internal/component/ike/transport/keepalive.go:14,48) that no input can vary, so there is no non-conforming sender case to drive |
| `RFC3948-4-3` | Reception of NAT-keepalive packets MUST NOT be used to detect whether a connection is live (S4) | MUST NOT | 4 - NAT Keepalive Procedure | **positive:** `unit/verify` [`TestNATKeepaliveReachesNoSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_test.go#L666). **negative:** `unit/verify` [`TestNATKeepaliveIsNeverDeliveredToASession`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/rfc3948_keepalive_test.go#L84). **negative:** `unit/verify` [`TestNATKeepaliveReachesNoSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_test.go#L675) |
| `RFC3948-3.1.1-1` | Depending on local policy, one of the following MUST be done: 1. If a valid source IP address space has been defined in the policy for the encapsulated packets from the peer, check that the source IP address of the inner packet is valid according to the policy. 2. If an address has been assigned for the remote peer, check that the source IP address used in the inner packet is the assigned IP address. 3. NAT is performed for the packet, making it suitable for transport in the local network. (S3.1.1) | MUST | 3.1.1 - Tunnel Mode Decapsulation NAT Procedure | **positive:** `unit/verify` [`TestChildInboundPolicyDefinesTheValidInnerSourceSpace`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_source_policy_test.go#L29). **positive:** `unit/verify` [`TestChildSAInboundPolicyUsesNegotiatedTS`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/child_test.go#L441). **negative:** no negative test. **{single-polarity}:** ze takes the first option by installing the inbound policy with the negotiated remote traffic selector as its source selector (childPolicies, internal/component/ike/engine/child.go), and the drop of a mismatched inner packet is the kernel's, so ze holds no rejecting branch |
| `RFC3948-5.1-1` | Because SGW will now see two possible SAs that lead to 10.1.2.3, it can become confused about where to send packets coming from Suzy's server. Implementors MUST devise ways of preventing this from occurring. (S5.1) | MUST | 5.1 - Tunnel Mode Conflict | **positive:** `unit/verify` [`TestRFC3948OrderedTransportBesideFullTunnelServed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_ordered_transport_test.go#L44). **positive:** `unit/verify` [`TestRFC3948TwoUnboundPeersDistinctInnerAddressesServed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_test.go#L141). **positive:** `unit/verify` [`TestRFC3948ZeInitiatedRekeyNamesOnlyTheLease`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_virtual_ip_rekey_test.go#L122). **positive:** `unit/verify` [`TestTwoPeersSameRequestedAddressDistinctLeases`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L330). **negative:** `unit/verify` [`TestInnerSelectorInitiatorInstallRefusedInstallsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_test.go#L543). **negative:** `unit/verify` [`TestInnerSelectorInstallBackstopRefusesSecond`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_test.go#L345). **negative:** `unit/verify` [`TestNoChildSAWithoutLeaseOnBoundPeer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L366). **negative:** `unit/verify` [`TestRFC3948ConcurrentInstallsHoldOneInnerAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_audit_gaps_test.go#L73). **negative:** `unit/verify` [`TestRFC3948ConfiguredOverlapEqualPriorityRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_test.go#L231). **negative:** `unit/verify` [`TestRFC3948ConfiguredOverlapNarrowedByPeerRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_test.go#L169). **negative:** `unit/verify` [`TestRFC3948ConfiguredSelectorNarrowedOnLocalPortRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_audit_gaps_test.go#L194). **negative:** `unit/verify` [`TestRFC3948ConfiguredSelectorNarrowedOnLocalPrefixRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_audit_gaps_test.go#L216). **negative:** `unit/verify` [`TestRFC3948FailedPolicyRemovalKeepsRecord`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_test.go#L573). **negative:** `unit/verify` [`TestRFC3948FixedAgainstPeerChosenDistinctPriorityRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_transport_test.go#L182). **negative:** `unit/verify` [`TestRFC3948InitiatorSessionRefusesHeldInnerAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_wiring_test.go#L264). **negative:** `unit/verify` [`TestRFC3948NarrowedByPeerDistinctPriorityRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_transport_test.go#L155). **negative:** `unit/verify` [`TestRFC3948NarrowedPortDistinctPriorityRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_transport_test.go#L228). **negative:** `unit/verify` [`TestRFC3948NarrowedProtocolDistinctPriorityRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_transport_test.go#L220). **negative:** `unit/verify` [`TestRFC3948OrderedTransportEqualPriorityRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_ordered_transport_test.go#L74). **negative:** `unit/verify` [`TestRFC3948OrderedTransportLocalHalfNarrowedRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_local_half_test.go#L31). **negative:** `unit/verify` [`TestRFC3948OrderedTransportNarrowedToPortRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_ordered_transport_test.go#L156). **negative:** `unit/verify` [`TestRFC3948PeerChosenAgainstFixedDistinctPriorityRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_transport_test.go#L173). **negative:** `unit/verify` [`TestRFC3948PeerIKERekeyKeepsInnerRegistry`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_wiring_test.go#L249). **negative:** `unit/verify` [`TestRFC3948RekeyedChildKeepsInnerAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_rekey_test.go#L61). **negative:** `unit/verify` [`TestRFC3948ResponderSAInitRefusesHeldInnerAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_wiring_test.go#L229). **negative:** `unit/verify` [`TestRFC3948ResponderSessionsShareInnerRegistry`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_wiring_test.go#L171). **negative:** `unit/verify` [`TestRFC3948StrandedRecordRefusesOverlap`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_stranded_refusal_test.go#L23). **negative:** `unit/verify` [`TestRFC3948TransportPeerChosenHostBesideConfiguredTunnelRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_audit_gaps_test.go#L32). **negative:** `unit/verify` [`TestRFC3948TunnelAroundTransportPeerInstallBackstop`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_transport_test.go#L109). **negative:** `unit/verify` [`TestRFC3948TunnelAroundTransportPeerRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_transport_test.go#L69). **negative:** `unit/verify` [`TestRFC3948TunnelPeerOwnHostPairBesideFullTunnelRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_audit_gaps_test.go#L164). **negative:** `unit/verify` [`TestRFC3948TwoUnboundPeersSameInnerAddressSecondRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_test.go#L118). **negative:** `unit/verify` [`TestRFC3948ZeIKERekeyKeepsInnerRegistry`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_wiring_test.go#L238). **negative:** `unit/verify` [`TestRFC3948ZeInitiatedRekeyNamesOnlyTheLease`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_virtual_ip_rekey_test.go#L123) |
| `RFC3948-5.2-1` | Implementations MUST handle this situation, either by disallowing conflicting connections, or by other means. (S5.2) | MUST | 5.2 - Transport Mode Conflict | **positive:** `unit/verify` [`TestPolicyOwnerSeparatesDistinctSelectors`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc3948_policy_owner_test.go#L262). **positive:** `unit/verify` [`TestRFC3948TransportClientsAtDifferentAddressesAreAdmitted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc3948_transport_conflict_test.go#L142). **positive:** `unit/verify` [`TestRFC3948TransportDisjointConnectionsAreAdmitted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc3948_transport_conflict_test.go#L104). **negative:** `unit/verify` [`TestPolicyOwnerRefusesASecondPeerOnOneSelector`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc3948_policy_owner_test.go#L40). **negative:** `unit/verify` [`TestRFC3948TransportConflictingConnectionIsDisallowed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc3948_transport_conflict_test.go#L55) |
| `RFC3948-2.1-5` | the IPv4 UDP Checksum SHOULD be transmitted as a zero value (S2.1) | SHOULD | 2.1 - UDP-Encapsulated ESP Header Format | **positive:** no positive test. **negative:** no negative test |
| `RFC3948-2.3-1` | The receiver SHOULD ignore a received NAT-keepalive packet. (S2.3) | SHOULD | 2.3 - NAT-Keepalive Packet Format | **positive:** `unit/verify` [`TestIsNATKeepalive`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/nat_test.go#L122). **positive:** `unit/verify` [`TestRFC3948KeepaliveAheadOfIKEIsIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/rfc3948_keepalive_receive_test.go#L45). **negative:** `unit/verify` [`TestIsNATKeepalive`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/nat_test.go#L128). **negative:** `unit/verify` [`TestRFC3948KeepaliveIsNotHandedOn`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/rfc3948_keepalive_receive_test.go#L72) |
| `RFC3948-3.1.2-3` | If the protocol after the ESP header is a TCP header, and if there is an option to flag to the stack that the TCP checksum does not need to be computed, then that flag MAY be used. This SHOULD only be done for transport mode, and if the packet is integrity protected. (S3.1.2) | MAY | 3.1.2 - Transport Mode Decapsulation NAT Procedure | **positive:** no positive test. **negative:** no negative test |
| `RFC3948-4-2` | M is a locally configurable parameter with a default value of 20 seconds. (S4) | MAY | 4 - NAT Keepalive Procedure | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC3948-3.1.2-1`](#rfc3948-3.1.2-1) Depending on local policy, one of the following MUST be done: 1. If the protocol header after the ESP header is a TCP/UDP header and the peer's real source and destination IP address have been received according to [RFC3947], incrementally recompute the TCP/UDP checksum: * Subtract the IP source address in the received packet from the checksum. * Add the real IP source address received via IKE to the checksum (obtained from the NAT-OA) * Subtract the IP destination address in the received packet from the checksum. * Add the real IP destination address received via IKE to the checksum (obtained from the NAT-OA). Note: If the received and real address are the same for a given address (e.g., say the source address), the operations cancel and don't need to be performed. 2. If the protocol header after the ESP header is a TCP/UDP header, recompute the checksum field in the TCP/UDP header. 3. If the protocol header after the ESP header is a UDP header, set the checksum field to zero in the UDP header. If the protocol after the ESP header is a TCP header, and if there is an option to flag to the stack that the TCP checksum does not need to be computed, then that flag MAY be used. (S3.1.2) | {partial}, Partial test coverage | tested "If the protocol after the ESP header is a TCP header, and if there is an option to flag to the stack that the TCP checksum does not need to be computed, then that flag MAY be used."; gap "If the protocol header after the ESP header is a UDP header, set the checksum field to zero in the UDP header."; internal/component/ike/dataplane/xfrm_linux.go::xfrmStateFromParams installs the transport-mode state with its ESP-in-UDP template, and Linux then decapsulates. It takes the third procedure for TCP only: it flags its stack to skip the inner checksum, for UDP too, and neither recomputes a UDP checksum nor sets the field to zero, so a UDP header keeps the value the peer computed over its address behind the NAT (Linux limitation LL-XFRM-ESPINUDP-UDP-CHECKSUM). The payload is still delivered to a UDP socket |
| [`RFC3948-2.1-4`](#rfc3948-2.1-4) receivers MUST NOT depend on the UDP checksum being a zero value (S2.1) | {gap}, no test | on VPP v26.06 (internal/component/ike/dataplane/vpp.go), tunnel-mode UDP-encapsulated ESP receipt with both non-zero and zero IPv4 UDP checksums is verified live (e1b8e94eef, ./le test deployment vpp scenario ipsec, probe-esp-udp4500-decrypted and probe-esp-udp4500-zero-csum); the Linux socket half remains a gap because ze's IKE reads port 4500 through the OS UDP socket (internal/component/ike/engine/register.go::runEngine) and never inspects the UDP checksum, and Linux ESP-in-UDP decapsulation verifies a nonzero checksum without depending on zero, but no test over the socket ze opens asserts it |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC3948-2.1-1`](#rfc3948-2.1-1)

The SPI field in the ESP header MUST NOT be a zero value. (S2.1)

Audit verdict: enforced (the tests do what the requirement demands), stale-unit: internal/component/ike/engine/rfc4303_peer_spi_test.go::TestChildRekeyRequestRefusesPeerSPIZero, internal/component/ike/engine/rfc4303_peer_spi_test.go::TestResponderRefusesPeerSPIZero moved. Re-judged 2026-11-08 (independent auditor) after 67700fd37e. The only change in TestRFC3948OutboundESPSPIIsNeverZero is that initiatorFirstChildSA no longer takes the peer config (it reads sa.PeerCfg); the outbound ESP state must still carry exactly the peer's non-zero SPI, and an SAr2 with SPI 0 must still leave the initiator un-established with no SA installed. Records are current. Prior judgement: Re-judged 2026-10-10 against RFC 3948 S2.1 "The SPI field in the ESP header MUST NOT be a zero value." after e2e724cf57 changed TestResponderRefusesPeerSPIZero. Its negative no longer asserts the IKE SA stays down (RFC 7296 S2.21.2 lets it stay up childless); it asserts no first Child SA on the session, an IKE_AUTH response sent, no SA payload in it and a NO_PROPOSAL_CHOSEN refusal. That is still the SPI obligation: the only route to an ESP header carrying the peer's 0 is a Child SA built on it, and the SAi2 edit is the only difference from TestResponderUsesPeerSPI, which pins outbound SPI 0x0a0b0c0d. Removing both refusals (selectAuthChildSA's ChildOutboundSPI==0 and createFirstChildSA's) creates the Child SA and reddens it. Unchanged units: own SPI TestRFC3948GeneratedESPSPIIsNeverZero (five scripted zero draws discarded), initiator SAr2 TestRFC3948OutboundESPSPIIsNeverZero (no establish, no ESP state), rekey request and response refuse 0 with no Child SA and no ESP state and install 0x0a0b0c0d. Records revert the producers (whole-body, reach); discrimination judged from the exact assertions. Caveat: TestGenerateESPSPI (random draws) cannot fail on its own and is redundant.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestGenerateESPSPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/child_test.go#L271) | unit/verify | revert, verified |
| negative | [`TestRFC3948GeneratedESPSPIIsNeverZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_spi_test.go#L29) | unit/verify | revert, verified |
| negative | [`TestRFC3948OutboundESPSPIIsNeverZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_spi_test.go#L73) | unit/verify | revert, verified |
| negative | [`TestChildRekeyRequestRefusesPeerSPIZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc4303_peer_spi_test.go#L295) | unit/verify | revert, verified |
| negative | [`TestChildRekeyResponseRefusesPeerSPIZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc4303_peer_spi_test.go#L349) | unit/verify | revert, verified |
| negative | [`TestResponderRefusesPeerSPIZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc4303_peer_spi_test.go#L192) | unit/verify | revert, verified |
| positive | [`TestGenerateESPSPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/child_test.go#L257) | unit/verify | revert, verified |
| positive | [`TestRFC3948GeneratedESPSPIIsNeverZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_spi_test.go#L28) | unit/verify | revert, verified |
| positive | [`TestRFC3948OutboundESPSPIIsNeverZero`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_spi_test.go#L72) | unit/verify | revert, verified |
| positive | [`TestChildRekeyRequestUsesPeerSPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc4303_peer_spi_test.go#L321) | unit/verify | revert, verified |
| positive | [`TestChildRekeyResponseUsesPeerSPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc4303_peer_spi_test.go#L377) | unit/verify | revert, verified |
| positive | [`TestResponderUsesPeerSPI`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc4303_peer_spi_test.go#L228) | unit/verify | revert, verified |

### [`RFC3948-2.1-2`](#rfc3948-2.1-2)

the Source Port and Destination Port MUST be the same as that used by IKE traffic (S2.1)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/component/ike/engine/child_test.go::TestChildSANATTEncapPorts moved. Re-judged 2026-10-15 after b457ba88cf (Child SA encap ports come from the IKE SA) rewrote TestChildSANATTEncapPorts, the test this verdict found wrong, and, with 8233b4e305 and 4fecbbd82a, added eight tagged units: TestRFC3948ChildSAFollowsANATMappedPeerPort500 and TestRFC3948ChildSARefusesEncapWithoutAnIKEPort (b457ba88cf), TestRFC3948ResponderChildSAEncapsulatesToTheIKEPeerPort and TestRFC3948EAPResponderChildSAEncapsulatesToTheIKEPeerPort (8233b4e305), and the four TestRFC3948Rebind units (4fecbbd82a). RFC 3948 Section 2.1: "the Source Port and Destination Port MUST be the same as that used by IKE traffic,". Producer: childEncapPorts (create_child.go) answers remote = the peer's authenticated IKE endpoint port and local = the bound NAT-T socket port (MOBIKE: its local path), refuses with errChildEncapPort when no endpoint exists, and installChildSA no longer defaults to 4500. Positive: TestChildSANATTEncapPorts and TestRFC3948ChildSAFollowsANATMappedPeerPort500 assert exact (sport, dport) on both installed states with the peer on 14500 (or a NAT-mapped 500) and the local socket on a kernel-picked port, so the 4500 constant cannot pass; TestRFC3948ResponderChildSAEncapsulatesToTheIKEPeerPort calls handleAuthRequest directly with the PSK IKE_AUTH from source port 14500, and TestRFC3948EAPResponderChildSAEncapsulatesToTheIKEPeerPort drives the EAP exchange through handleInbound from the same port; both assert the installed pair; TestRFC3948RebindMigratesTunnelChildSAs, TestRFC3948RebindRekeysWithoutAMigrator and TestRFC3948RebindRekeysTransportChildSA assert the migrated or rekeyed states carry the moved IKE port. Negative: TestRFC3948ChildSARefusesEncapWithoutAnIKEPort asserts errChildEncapPort naming the peer and zero installed states (with and without MOBIKE, and a rekey that leaves only the old pair); TestRFC3948RebindNotRunWithoutAnAdoptedMove asserts the ports do not change without an adopted move. Both source and destination port are asserted in both directions, so the whole sentence is covered. Proven at the dataplane.SAParams boundary through mockDP; the kernel read-back (rfc3948_encap_port_integration_linux_test.go) is untagged and has not run. The engine tests ran green 2026-10-15 (./le job run, -run 'TestRFC3948|TestChildSANATTEncapPorts'). rfc/discrimination/rfc3948.json holds a RFC3948-2.1-2 record for each of the nine tagged units: three written by b7b658f27d (TestChildSANATTEncapPorts, TestRFC3948ChildSAFollowsANATMappedPeerPort500, TestRFC3948ChildSARefusesEncapWithoutAnIKEPort), two by 8233b4e305 and four by 4fecbbd82a, each with the commit that added its unit.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3948ChildSARefusesEncapWithoutAnIKEPort`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_encap_port_test.go#L173) | unit/verify | revert, verified |
| negative | [`TestRFC3948RebindNotRunWithoutAnAdoptedMove`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_rebind_test.go#L368) | unit/verify | revert, verified |
| positive | [`TestChildSANATTEncapPorts`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/child_test.go#L294) | unit/verify | revert, verified |
| positive | [`TestRFC3948ChildSAFollowsANATMappedPeerPort500`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_encap_port_test.go#L110) | unit/verify | revert, verified |
| positive | [`TestRFC3948EAPResponderChildSAEncapsulatesToTheIKEPeerPort`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_encap_port_test.go#L326) | unit/verify | revert, verified |
| positive | [`TestRFC3948ResponderChildSAEncapsulatesToTheIKEPeerPort`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_encap_port_test.go#L302) | unit/verify | revert, verified |
| positive | [`TestRFC3948RebindMigratesTunnelChildSAs`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_rebind_test.go#L231) | unit/verify | revert, verified |
| positive | [`TestRFC3948RebindRekeysTransportChildSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_rebind_test.go#L297) | unit/verify | revert, verified |
| positive | [`TestRFC3948RebindRekeysWithoutAMigrator`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_rebind_test.go#L274) | unit/verify | revert, verified |

### [`RFC3948-3.1.2-1`](#rfc3948-3.1.2-1)

Depending on local policy, one of the following MUST be done: 1. If the protocol header after the ESP header is a TCP/UDP header and the peer's real source and destination IP address have been received according to [RFC3947], incrementally recompute the TCP/UDP checksum: * Subtract the IP source address in the received packet from the checksum. * Add the real IP source address received via IKE to the checksum (obtained from the NAT-OA) * Subtract the IP destination address in the received packet from the checksum. * Add the real IP destination address received via IKE to the checksum (obtained from the NAT-OA). Note: If the received and real address are the same for a given address (e.g., say the source address), the operations cancel and don't need to be performed. 2. If the protocol header after the ESP header is a TCP/UDP header, recompute the checksum field in the TCP/UDP header. 3. If the protocol header after the ESP header is a UDP header, set the checksum field to zero in the UDP header. If the protocol after the ESP header is a TCP header, and if there is an option to flag to the stack that the TCP checksum does not need to be computed, then that flag MAY be used. (S3.1.2)

Records cover only part of this requirement: tested "If the protocol after the ESP header is a TCP header, and if there is an option to flag to the stack that the TCP checksum does not need to be computed, then that flag MAY be used."; gap "If the protocol header after the ESP header is a UDP header, set the checksum field to zero in the UDP header."; internal/component/ike/dataplane/xfrm_linux.go::xfrmStateFromParams installs the transport-mode state with its ESP-in-UDP template, and Linux then decapsulates. It takes the third procedure for TCP only: it flags its stack to skip the inner checksum, for UDP too, and neither recomputes a UDP checksum nor sets the field to zero, so a UDP header keeps the value the peer computed over its address behind the NAT (Linux limitation LL-XFRM-ESPINUDP-UDP-CHECKSUM). The payload is still delivered to a UDP socket; they do not verify the whole requirement.

Audit verdict: weak (the tests pass over code that does not enforce the requirement), shifted: internal/component/ike/engine/rfc3948_inner_checksum_mode_integration_linux_test.go::TestRFC3948TransportChildInstallsTransportStateOverUDP, internal/component/ike/engine/rfc3948_inner_checksum_mode_integration_linux_test.go::TestRFC3948TunnelChildInstallsTunnelStateOverUDP, internal/le/interoplab/ipsec/checkers.go::checkNATTTransportInnerChecksum, internal/le/interoplab/ipsec/checkers.go::checkNATTTunnelInnerChecksum moved. RFC 3948 Section 3.1.2. TCP is observed: 'If the protocol after the ESP header is a TCP header, and if there is an option to flag to the stack that the TCP checksum does not need to be computed, then that flag MAY be used.' checkNATTTransportInnerChecksum sends a TCP segment with a corrupt inner checksum over a transport-mode ESP-in-UDP Child SA, and Ze's host answers it with a reset and counts no checksum error. checkNATTTunnelInnerChecksum sends the same segment in tunnel mode, where it is counted in Tcp.InCsumErrors and draws no reset. TestRFC3948TransportChildInstallsTransportStateOverUDP and TestRFC3948TunnelChildInstallsTunnelStateOverUDP show that the kernel holds the mode Ze negotiated, with the ESP-in-UDP template, and each has a recorded break of createFirstChildSA. UDP is the gap: 'If the protocol header after the ESP header is a UDP header, set the checksum field to zero in the UDP header.' TestEncapTransportLeavesInnerUDPChecksum read the field after decapsulation as 0x4a3d, the value sent, where 0xde4c is right for the addresses, so Linux neither recomputes the checksum nor sets the field to zero. The verdict is weak and not partial because checkNATTTunnelInnerChecksum has no record of a break that proves it: its record is a foreign-producer escape.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3948TunnelChildInstallsTunnelStateOverUDP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_checksum_mode_integration_linux_test.go#L137) | unit/verify | mutant, verified |
| negative | [`checkNATTTunnelInnerChecksum`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/ipsec/checkers.go#L1890) | interop/nightly | no-break without a fault test (foreign-producer), so fault detection has not been verified, verified |
| positive | [`TestRFC3948TransportChildInstallsTransportStateOverUDP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_checksum_mode_integration_linux_test.go#L115) | unit/verify | mutant, verified |
| positive | [`checkNATTTransportInnerChecksum`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/ipsec/checkers.go#L1841) | interop/nightly | mutant, verified |

### [`RFC3948-3.1.2-2`](#rfc3948-3.1.2-2)

Tunnel mode TCP checksums MUST be verified (S3.1.2)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/component/ike/engine/rfc3948_inner_checksum_mode_integration_linux_test.go::TestRFC3948TransportChildInstallsTransportStateOverUDP, internal/component/ike/engine/rfc3948_inner_checksum_mode_integration_linux_test.go::TestRFC3948TunnelChildInstallsTunnelStateOverUDP, internal/le/interoplab/ipsec/checkers.go::checkNATTTransportInnerChecksum, internal/le/interoplab/ipsec/checkers.go::checkNATTTunnelInnerChecksum moved. Re-judged 2026-12-21 (independent judge) against RFC 3948 Section 3.1.2 in standards/rfc/full/rfc3948.txt: 'Tunnel mode TCP checksums MUST be verified.' checkNATTTunnelInnerChecksum observes the behaviour: with inbound tunnel-mode ESP-in-UDP state, a correct SYN to a closed port draws a reset, and a corrupt one raises Tcp.InCsumErrors and draws none. checkNATTTransportInnerChecksum sends the same corrupt SYN in transport mode, where it is accepted, so the corruption is real and the check is tied to the mode. The new tests prove Ze's part, the value the kernel reads: TestRFC3948TunnelChildInstallsTunnelStateOverUDP requires the kernel to hold the inbound state of a Child SA that negotiated no transport mode in tunnel mode with an ESP-in-UDP template, and TestRFC3948TransportChildInstallsTransportStateOverUDP requires transport mode when that was negotiated, so the mode follows the negotiation and is not fixed. Their recorded breaks supply the break of Ze's own code the earlier note said was missing.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3948TransportChildInstallsTransportStateOverUDP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_checksum_mode_integration_linux_test.go#L119) | unit/verify | mutant, verified |
| negative | [`checkNATTTransportInnerChecksum`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/ipsec/checkers.go#L1844) | interop/nightly | not verified |
| positive | [`TestRFC3948TunnelChildInstallsTunnelStateOverUDP`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_checksum_mode_integration_linux_test.go#L133) | unit/verify | mutant, verified |
| positive | [`checkNATTTunnelInnerChecksum`](https://github.com/ze-software/ze/blob/main/internal/le/interoplab/ipsec/checkers.go#L1887) | interop/nightly | not verified |

### [`RFC3948-2.1-4`](#rfc3948-2.1-4)

receivers MUST NOT depend on the UDP checksum being a zero value (S2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC3948-2.1-4, so there is no linked test.

### [`RFC3948-4-1`](#rfc3948-4-1)

A peer SHOULD send a NAT-keepalive packet if a need for it is detected according to [RFC3947] and if no other packet to the peer has been sent in M seconds. (S4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Closure rejudge 2026-10-02: the tag on transport TestKeepaliveDefaultInterval was removed (it asserts only the DefaultKeepaliveInterval constant and could never carry a record); its comment now says so and names TestRFC3948UnsetKeepaliveIntervalFallsBackToM, which closes the rewording the 2026-09-30 note left owed. Need clause unchanged: the non-MOBIKE gate startNATKeepalive held by TestRFC3948KeepaliveStartsWhenNATDetected (+) and TestRFC3948NoKeepaliveWithoutDetectedNAT (-), the MOBIKE gate serviceMobike by TestRFC3948MobikeKeepaliveWhenNATDetected (+) and TestRFC3948MobikeNoKeepaliveWithoutDetectedNAT (-); each reads the peer socket. M-second clause held by TestRFC3948KeepaliveIdleWindowNeverExceedsM (+, on Run), TestRFC3948UnsetKeepaliveIntervalFallsBackToM (-, on NewKeepalive) and TestNATKeepalive (+, on Run). All seven carry observed-red records.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC3948MobikeNoKeepaliveWithoutDetectedNAT`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_keepalive_need_test.go#L137) | unit/verify | revert, verified |
| negative | [`TestRFC3948NoKeepaliveWithoutDetectedNAT`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_keepalive_need_test.go#L99) | unit/verify | revert, verified |
| negative | [`TestRFC3948UnsetKeepaliveIntervalFallsBackToM`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/rfc3948_keepalive_window_test.go#L68) | unit/verify | revert, verified |
| positive | [`TestRFC3948KeepaliveStartsWhenNATDetected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_keepalive_need_test.go#L76) | unit/verify | revert, verified |
| positive | [`TestRFC3948MobikeKeepaliveWhenNATDetected`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_keepalive_need_test.go#L120) | unit/verify | revert, verified |
| positive | [`TestNATKeepalive`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/rfc3948_keepalive_test.go#L17) | unit/verify | revert, verified |
| positive | [`TestRFC3948KeepaliveIdleWindowNeverExceedsM`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/rfc3948_keepalive_window_test.go#L13) | unit/verify | revert, verified |

### [`RFC3948-1-1`](#rfc3948-1-1)

IPsec tunnel mode clients MUST support tunnel mode (S1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestTunnelModeIsTheChildSADefault`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/child_test.go#L527) | unit/verify | mutant, verified |
| positive | [`TestChildSAInstallsInDataplane`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/child_test.go#L197) | unit/verify | not verified |
| positive | [`TestTunnelModeIsTheChildSADefault`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/child_test.go#L486) | unit/verify | not verified |

### [`RFC3948-2.3-2`](#rfc3948-2.3-2)

The sender MUST use a one-octet-long payload with the value 0xFF. (S2.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden behaviour: a NAT-keepalive whose payload is longer than one octet or not 0xFF. TestNATKeepalive runs Keepalive.Run against a real UDP socket and fails unless the datagram read is exactly n == 1 and buf[0] == 0xFF, so both clauses (one octet, value 0xFF) go red on a change of keepaliveByte or of the write length. Single-polarity marker present.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestNATKeepalive`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/rfc3948_keepalive_test.go#L20) | unit/verify | mutant, verified |

### [`RFC3948-4-3`](#rfc3948-4-3)

Reception of NAT-keepalive packets MUST NOT be used to detect whether a connection is live (S4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNATKeepaliveReachesNoSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_test.go#L675) | unit/verify | not verified |
| negative | [`TestNATKeepaliveIsNeverDeliveredToASession`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/rfc3948_keepalive_test.go#L84) | unit/verify | mutant, verified |
| positive | [`TestNATKeepaliveReachesNoSA`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc7296_natt_test.go#L666) | unit/verify | not verified |

### [`RFC3948-3.1.1-1`](#rfc3948-3.1.1-1)

Depending on local policy, one of the following MUST be done: 1. If a valid source IP address space has been defined in the policy for the encapsulated packets from the peer, check that the source IP address of the inner packet is valid according to the policy. 2. If an address has been assigned for the remote peer, check that the source IP address used in the inner packet is the assigned IP address. 3. NAT is performed for the packet, making it suitable for transport in the local network. (S3.1.1)

Audit verdict: enforced (the tests do what the requirement demands), shifted: internal/component/ike/engine/child_test.go::TestChildSAInboundPolicyUsesNegotiatedTS moved. Re-judged 2026-10-20 (independent judge, after 13c1b058ed, f9d98e8ab1, 6f87487816 and the rename to rfc4301_child_multi_pair_test.go). Section 3.1.1: "Depending on local policy, one of the following MUST be done:" and option 1: "If a valid source IP address space has been defined in the policy for the encapsulated packets from the peer, check that the source IP address of the inner packet is valid according to the policy." TestChildInboundPolicyDefinesTheValidInnerSourceSpace changed only in its comment, which now matches installChildSA (one inbound policy per pair, one here), closing the prior judge's stale-comment finding; it still drives createFirstChildSA and asserts the protect inbound policy Src is the negotiated remote selector. In transport mode the inbound state selector is now exactly that one pair, so the defined source space is no longer widened by a cover. TestChildSAInboundPolicyUsesNegotiatedTS unchanged. Both PASS at HEAD. Verdict stands.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestChildSAInboundPolicyUsesNegotiatedTS`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/child_test.go#L441) | unit/verify | not verified |
| positive | [`TestChildInboundPolicyDefinesTheValidInnerSourceSpace`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_source_policy_test.go#L29) | unit/verify | revert, verified |

### [`RFC3948-5.1-1`](#rfc3948-5.1-1)

Because SGW will now see two possible SAs that lead to 10.1.2.3, it can become confused about where to send packets coming from Suzy's server. Implementors MUST devise ways of preventing this from occurring. (S5.1)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-11-20 by an independent agent after df3221e7b8 changed TestRFC3948InitiatorSessionRefusesHeldInnerAddress. RFC 3948 Section 5.1: "Because SGW will now see two possible SAs that lead to 10.1.2.3, it can become confused about where to send packets coming from Suzy's server.  Implementors MUST devise ways of preventing this from occurring." The only change is the startPeerSession call, which now takes a sessionSockets value in place of the separate socket arguments; the peers, the held inner address and the asserted refusal are unchanged, so the initiator session is still refused a Child SA whose inner pair another peer already holds. Every other tagged unit of the cross-peer inner-selector registry (dropForeignInnerOverlaps at narrowing, innerSelectorRegistry.beginInstall at install) is as the 2026-10-31 verdict judged it. Verdict stands.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestNoChildSAWithoutLeaseOnBoundPeer`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L366) | unit/verify | mutant, verified |
| negative | [`TestRFC3948ConcurrentInstallsHoldOneInnerAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_audit_gaps_test.go#L73) | unit/verify | mutant, verified |
| negative | [`TestRFC3948ConfiguredSelectorNarrowedOnLocalPortRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_audit_gaps_test.go#L194) | unit/verify | mutant, verified |
| negative | [`TestRFC3948ConfiguredSelectorNarrowedOnLocalPrefixRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_audit_gaps_test.go#L216) | unit/verify | mutant, verified |
| negative | [`TestRFC3948TransportPeerChosenHostBesideConfiguredTunnelRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_audit_gaps_test.go#L32) | unit/verify | mutant, verified |
| negative | [`TestRFC3948TunnelPeerOwnHostPairBesideFullTunnelRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_audit_gaps_test.go#L164) | unit/verify | mutant, verified |
| negative | [`TestRFC3948OrderedTransportLocalHalfNarrowedRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_local_half_test.go#L31) | unit/verify | mutant, verified |
| negative | [`TestRFC3948OrderedTransportEqualPriorityRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_ordered_transport_test.go#L74) | unit/verify | mutant, verified |
| negative | [`TestRFC3948OrderedTransportNarrowedToPortRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_ordered_transport_test.go#L156) | unit/verify | mutant, verified |
| negative | [`TestRFC3948RekeyedChildKeepsInnerAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_rekey_test.go#L61) | unit/verify | mutant, verified |
| negative | [`TestInnerSelectorInitiatorInstallRefusedInstallsNothing`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_test.go#L543) | unit/verify | mutant, verified |
| negative | [`TestInnerSelectorInstallBackstopRefusesSecond`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_test.go#L345) | unit/verify | mutant, verified |
| negative | [`TestRFC3948ConfiguredOverlapEqualPriorityRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_test.go#L231) | unit/verify | mutant, verified |
| negative | [`TestRFC3948ConfiguredOverlapNarrowedByPeerRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_test.go#L169) | unit/verify | mutant, verified |
| negative | [`TestRFC3948FailedPolicyRemovalKeepsRecord`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_test.go#L573) | unit/verify | mutant, verified |
| negative | [`TestRFC3948TwoUnboundPeersSameInnerAddressSecondRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_test.go#L118) | unit/verify | mutant, verified |
| negative | [`TestRFC3948FixedAgainstPeerChosenDistinctPriorityRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_transport_test.go#L182) | unit/verify | mutant, verified |
| negative | [`TestRFC3948NarrowedByPeerDistinctPriorityRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_transport_test.go#L155) | unit/verify | mutant, verified |
| negative | [`TestRFC3948NarrowedPortDistinctPriorityRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_transport_test.go#L228) | unit/verify | mutant, verified |
| negative | [`TestRFC3948NarrowedProtocolDistinctPriorityRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_transport_test.go#L220) | unit/verify | mutant, verified |
| negative | [`TestRFC3948PeerChosenAgainstFixedDistinctPriorityRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_transport_test.go#L173) | unit/verify | mutant, verified |
| negative | [`TestRFC3948TunnelAroundTransportPeerInstallBackstop`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_transport_test.go#L109) | unit/verify | mutant, verified |
| negative | [`TestRFC3948TunnelAroundTransportPeerRefused`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_transport_test.go#L69) | unit/verify | mutant, verified |
| negative | [`TestRFC3948InitiatorSessionRefusesHeldInnerAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_wiring_test.go#L264) | unit/verify | mutant, verified |
| negative | [`TestRFC3948PeerIKERekeyKeepsInnerRegistry`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_wiring_test.go#L249) | unit/verify | mutant, verified |
| negative | [`TestRFC3948ResponderSAInitRefusesHeldInnerAddress`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_wiring_test.go#L229) | unit/verify | mutant, verified |
| negative | [`TestRFC3948ResponderSessionsShareInnerRegistry`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_wiring_test.go#L171) | unit/verify | mutant, verified |
| negative | [`TestRFC3948ZeIKERekeyKeepsInnerRegistry`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_wiring_test.go#L238) | unit/verify | mutant, verified |
| negative | [`TestRFC3948StrandedRecordRefusesOverlap`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_stranded_refusal_test.go#L23) | unit/verify | mutant, verified |
| negative | [`TestRFC3948ZeInitiatedRekeyNamesOnlyTheLease`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_virtual_ip_rekey_test.go#L123) | unit/verify | mutant, verified |
| positive | [`TestTwoPeersSameRequestedAddressDistinctLeases`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/cp_test.go#L330) | unit/verify | mutant, verified |
| positive | [`TestRFC3948OrderedTransportBesideFullTunnelServed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_ordered_transport_test.go#L44) | unit/verify | mutant, verified |
| positive | [`TestRFC3948TwoUnboundPeersDistinctInnerAddressesServed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_inner_selector_test.go#L141) | unit/verify | mutant, verified |
| positive | [`TestRFC3948ZeInitiatedRekeyNamesOnlyTheLease`](https://github.com/ze-software/ze/blob/main/internal/component/ike/engine/rfc3948_virtual_ip_rekey_test.go#L122) | unit/verify | mutant, verified |

### [`RFC3948-5.2-1`](#rfc3948-5.2-1)

Implementations MUST handle this situation, either by disallowing conflicting connections, or by other means. (S5.2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Ze disallows the conflicting connection (policyOwners.claim, dataplane/policy_owner.go): a transport-mode claim is refused when a DIFFERENT owner holds a transport-mode selector that overlaps it (same dir/if_id, overlapping prefixes, protocol any-or-equal, masked ports agreeing). Owner is the configured peer name and a peer holds one live IKE SA (a second client on one peer config replaces the first), so two concurrent clients behind one NAT are two owners. Negative TestRFC3948TransportConflictingConnectionIsDisallowed: second client's overlapping transport claim (any vs tcp/80, tcp/80 vs any, inbound tcp-any vs tcp/80) at one NAT address refused with TransportSelectorConflictError naming both, no record kept; red at HEAD by reading (identical-key check only). Positive TestRFC3948TransportDisjointConnectionsAreAdmitted: disjoint descriptions (tcp/80 vs tcp/443, tcp vs udp) admitted, same client's overlap admitted. Supplementary: TestPolicyOwnerRefusesASecondPeerOnOneSelector (identical selector refused) and TestPolicyOwnerSeparatesDistinctSelectors (tunnel-mode identity bounded by selector), prose now narrowed to what they assert. Pass 2: TestRFC3948TransportClientsAtDifferentAddressesAreAdmitted admits clients at a different NAT address with overlapping descriptions both directions; judge forced prefixesOverlap to true (go test -overlay) and both subtests went red. Tunnel mode not being compared is not exercised and is not the obligation. Records are whole-body panic breaks of claim.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestPolicyOwnerRefusesASecondPeerOnOneSelector`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc3948_policy_owner_test.go#L40) | unit/verify | revert, verified |
| negative | [`TestRFC3948TransportConflictingConnectionIsDisallowed`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc3948_transport_conflict_test.go#L55) | unit/verify | revert, verified |
| positive | [`TestPolicyOwnerSeparatesDistinctSelectors`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc3948_policy_owner_test.go#L262) | unit/verify | revert, verified |
| positive | [`TestRFC3948TransportClientsAtDifferentAddressesAreAdmitted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc3948_transport_conflict_test.go#L142) | unit/verify | revert, verified |
| positive | [`TestRFC3948TransportDisjointConnectionsAreAdmitted`](https://github.com/ze-software/ze/blob/main/internal/component/ike/dataplane/rfc3948_transport_conflict_test.go#L104) | unit/verify | revert, verified |

### [`RFC3948-2.3-1`](#rfc3948-2.3-1)

The receiver SHOULD ignore a received NAT-keepalive packet. (S2.3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Rejudged 2026-09-30 (transport judge). Producer: UDPTransport.Run (transport/udp.go) drops every datagram shorter than the 28-octet IKE header, so a one-octet 0xFF keepalive never reaches Recv; the engine's IsNATKeepalive continue in dispatchNATTInbound is a second layer the transport makes unreachable and is not separately proven. Positive TestRFC3948KeepaliveAheadOfIKEIsIgnored: keepalive then an IKE datagram on one NAT-T socket, the first delivered packet is the IKE datagram byte for byte (ignored and the receive path unaffected). Negative TestRFC3948KeepaliveIsNotHandedOn: a lone keepalive never reaches Recv in 200ms (the non-compliant receiver hands it on). Removing the n<28 floor would turn both red (the keepalive is delivered first / at all); both carry observed-red revert records on udp.go::Run. TestIsNATKeepalive (+/-) proves the classification only and is supplementary.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestIsNATKeepalive`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/nat_test.go#L128) | unit/verify | revert, verified |
| negative | [`TestRFC3948KeepaliveIsNotHandedOn`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/rfc3948_keepalive_receive_test.go#L72) | unit/verify | revert, verified |
| positive | [`TestIsNATKeepalive`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/nat_test.go#L122) | unit/verify | revert, verified |
| positive | [`TestRFC3948KeepaliveAheadOfIKEIsIgnored`](https://github.com/ze-software/ze/blob/main/internal/component/ike/transport/rfc3948_keepalive_receive_test.go#L45) | unit/verify | revert, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | ze-work agent, spec-rfcgate-6 phase 2, rfc3948 |
| Signed off | 2026-08-31 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc3948.txt |
| Source fingerprint | 70b3d9d30da1c716 |
| Record | standards/rfc/extraction/rfc3948.json |
| Mapped sentences | 10 |
| Declined as scope | 5 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | skipped (front-matter) | Title block, Status of this Memo, Copyright Notice, Abstract and Table of Contents. The Abstract says what the document defines and binds no speaker. |
| `1` | Introduction | 3 | reviewed | Introduction. Scope, the shared-port rationale, the two mode-support sentences, the zero-SPI ban, the IPv6 note, the exclusion of AH and of manual keying, and the RFC 2119 key-words paragraph. Its three sites are classified below. |
| `2` | Packet Formats | 0 | reviewed | Packet Formats. A heading with no text of its own; every sentence belongs to 2.1, 2.2 or 2.3. |
| `2.1` | UDP-Encapsulated ESP Header Format | 2 | reviewed | UDP-Encapsulated ESP Header Format. The wire diagram, the three UDP-header bullets and the zero-SPI ban. The splitter fuses the three bullets into one site, so only the first of them has a site of its own. The other two are listed below. The demultiplexing rule once filed here is RFC 7296 Section 2.23, and lives in that summary. |
| `2.2` | IKE Header Format for Port 4500 | 0 | reviewed | IKE Header Format for Port 4500. The marker is stated in the indicative, 'A Non-ESP Marker is 4 zero-valued bytes aligning with the SPI field of an ESP packet', so the keyword scan sees no site. The obligation to prepend it is stated by RFC 7296 Section 2.23, whose own row RFC7296-2.23-3 carries it, so no row of this summary claims it. The section states no checksum rule of its own and defers the checksum to RFC 3947. |
| `2.3` | NAT-Keepalive Packet Format | 2 | reviewed | NAT-Keepalive Packet Format. The diagram, the three UDP-header bullets repeated from 2.1, the sender payload rule and the receiver's SHOULD. The SHOULD sentence carries no MUST-level keyword, so it makes no site and is listed below as RFC3948-2.3-1, which is advisory and gates nothing. |
| `3` | Encapsulation and Decapsulation Procedures | 0 | reviewed | Encapsulation and Decapsulation Procedures. A heading with no text of its own. |
| `3.1` | Auxiliary Procedures | 0 | reviewed | Auxiliary Procedures. A heading with no text of its own. |
| `3.1.1` | Tunnel Mode Decapsulation NAT Procedure | 1 | reviewed | Tunnel Mode Decapsulation NAT Procedure. One MUST opening a three-way choice about the inner packet's addresses. Its site is mapped below to RFC3948-3.1.1-1: ze takes the first choice by defining the valid source address space in the inbound Security Policy it installs, and the kernel checks each decapsulated packet against it. |
| `3.1.2` | Transport Mode Decapsulation NAT Procedure | 2 | reviewed | Transport Mode Decapsulation NAT Procedure. Two sites, both mapped. The third choice carries a MAY about skipping the TCP checksum, and the section closes with 'an implementation MAY fix any contained protocols'. Both are advisory, make no site, and are listed below as RFC3948-3.1.2-3. |
| `3.2` | Transport Mode ESP Encapsulation | 0 | reviewed | Transport Mode ESP Encapsulation. A before-and-after diagram and three numbered steps written in the indicative (ordinary ESP, insert the UDP header, edit Total Length, Protocol and Header Checksum). No keyword, and no obligation the mapped sections do not already carry. |
| `3.3` | Transport Mode ESP Decapsulation | 0 | reviewed | Transport Mode ESP Decapsulation. Four numbered steps in the indicative, the last of which invokes the Section 3.1.2 procedure. No keyword, and no requirement id is read from it. |
| `3.4` | Tunnel Mode ESP Encapsulation | 0 | reviewed | Tunnel Mode ESP Encapsulation. A before-and-after diagram and three numbered steps in the indicative, the same shape as Section 3.2 with a new outer header. No keyword, and no requirement id is read from it. |
| `3.5` | Tunnel Mode ESP Decapsulation | 0 | reviewed | Tunnel Mode ESP Decapsulation. Four numbered steps in the indicative, the last of which invokes the Section 3.1.1 procedure. No keyword, and no requirement id is read from it. |
| `4` | NAT Keepalive Procedure | 1 | reviewed | NAT Keepalive Procedure. One MUST NOT site, mapped below. The sending rules are a MAY over N minutes and a SHOULD over M seconds, with locally configurable defaults of 5 minutes and 20 seconds, neither of which makes a site, so the two interval rows the summary reads from them are listed below: RFC3948-4-2 carries the intervals, and RFC3948-4-1 is read from the section's indicative opening. |
| `5` | Security Considerations | 0 | reviewed | Security Considerations. A heading with no text of its own. |
| `5.1` | Tunnel Mode Conflict | 1 | reviewed | Tunnel Mode Conflict. The overlapping-inner-address hazard at a security gateway, one MUST and one RECOMMENDED remedy. Its site is mapped below to RFC3948-5.1-1, which the summary carries as partial: ze is the security gateway of the diagram, it prevents the overlap for a peer bound to a virtual-IP pool, and nothing it holds prevents it for a tunnel-mode peer bound to no pool. |
| `5.2` | Transport Mode Conflict | 2 | reviewed | Transport Mode Conflict. The same hazard for two transport-mode clients behind one NAT, with a worked policy example. Two sites, both excluded below. |
| `6` | IAB Considerations | 0 | reviewed | IAB Considerations. One sentence handing the UNSAF questions of RFC 3424 to RFC 3715. It directs no implementation. |
| `7` | Acknowledgments | 0 | skipped (acknowledgements) | Acknowledgments. |
| `8` | References heading | 0 | skipped (references) | References heading. |
| `8.1` | not stated | 0 | skipped (references) | Normative References: RFC 768, RFC 2119, RFC 2401, RFC 2406, RFC 2409, RFC 3947. |
| `8.2` | not stated | 0 | skipped (references) | Informative References: RFC 1122, RFC 3193, RFC 3424, RFC 3715 and the IKEv2 draft. |
| `A` | not stated | 1 | reviewed | Appendix A, Clarification of Potential NAT Multiple Client Solutions. Non-normative by its own statement: the subject is 'not a matter of wire protocol, but a matter local implementation' and the mechanisms 'do not belong in the protocol specification itself'. It lists implementation options Tr1 to Tr5 and Tn1 to Tn4. It is walked rather than skipped because its one site is classified below. |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `1:1` | `cross-document` (never bound Ze): the obligation belongs to another document that this one only cites | The modes this sentence mandates are defined by RFC 3193, Securing L2TP using IPsec, which the sentence cites by name. RFC 3948 states none of them, so the obligation is owed against that document rather than against this summary. Ze's L2TP component (internal/component/l2tp) is an LAC/LNS for PPP subscriber access and never runs a session inside IPsec, and no file in the tree implements RFC 3193. | L2TP/IPsec clients MUST support the modes as defined in [RFC3193]. |
| `1:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | The Introduction restates for the IKE implementation the zero-SPI ban that Section 2.1 states for the packet in its own right, because a zero SPI there is the non-ESP marker. Site 2.1:2 is the sentence RFC3948-2.1-1 maps. | An IKE implementation supporting this protocol specification MUST NOT use the ESP SPI field zero for ESP packets. |
| `2.3:1` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 2.3 repeats Section 2.1's three UDP-header bullets for the keepalive packet, and its first bullet points back at Section 2.1 by name. The port rule is RFC3948-2.1-2, which site 2.1:1 maps; the checksum pair is RFC3948-2.1-5 and RFC3948-2.1-4, both recorded on section 2.1. | o the Source Port and Destination Port MUST be the same as used by UDP-ESP encapsulation of Section 2.1, o the IPv4 UDP Checksum SHOULD be transmitted as a zero value, and o receivers MUST NOT depend upon the UDP checksum being a zero value. |
| `5.2:2` | `advisory-in-context` (never bound Ze): the sentence advises on applying a rule stated elsewhere and adds no obligation of its own | The splitter cut this MUST NOT away from the sentence that completes it. The enclosing construction is 'For security guarantees, the above problematic scenario MUST NOT be allowed on servers.  For best effort security, this scenario MAY be used.' The pair states an either-or the operator picks between when writing the server's security policy, not an obligation the implementation can meet or fail. | For security guarantees, the above problematic scenario MUST NOT be allowed on servers. |
| `A:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | A description of what Sections 5.1 and 5.2 say, reported inside Appendix A. The same paragraph states that the subject is 'not a matter of wire protocol, but a matter local implementation' and that the mechanisms 'do not belong in the protocol specification itself', so the keyword is a report of another section rather than a directive of its own. | Sections 5.1 and 5.2 say that you MUST avoid this problem. |

## Superseded

No document obsoletes RFC 3948, so its obligations are stated where they were written.
