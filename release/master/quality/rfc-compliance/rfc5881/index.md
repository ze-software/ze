# RFC 5881 - Bidirectional Forwarding Detection (BFD) for IPv4 and IPv6 (Single Hop)

BFD single-hop. Every requirement listed for RFC 5881, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 14 | of 23 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 1 | of 23 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 23 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 23 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 49 | 49 of 53 tests linked to requirements, 4 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 8 | of 23 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 23 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 23 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 23 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 23 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 23 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 23 | of 33 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 23 mandatory requirements: they add up to 23. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | BFD single-hop |
| Automatic checks | Included |
| Requirements | 33 |
| Mandatory requirements (MUST level) | 23 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 8 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 53 |
| Tests linked to requirements | 53 |
| Recorded audit verdicts | 15 |
| Fault test records | 49 |
| Summary | `standards/rfc/short/rfc5881.md` |
| Requirement table | `standards/rfc/requirements/rfc5881.md` |
| RFC text | `standards/rfc/full/rfc5881.txt` |

## Automatic checks

Included in automatic checks: BFD for IPv4/IPv6 Single Hop (RFC 5881): 12 MET (Control 3784 / Echo 3785 ports, TTL=255 transmit + GTSM receive gate, first-packet + Your-Discriminator demux, Active role, per-protocol sessions, stable transmit destination) + 3 single-polarity positive (fixed single-socket source port, echo reaches remote, on-subnet transmit destination) + 6 gap (source port 3784 not ephemeral 49152-65535, echo uses application reflection not self-addressed/forward-back/redirect-avoiding, point-to-point any-source initial demux unmodelled) + 2 not-applicable (separate L3 path is operator topology, Echo ingress-filtering is host policy)

## Published support status

**Area:** BFD single-hop

**Test verification:** 15 of 23 MUST proven

**Evidence:** unit 15

**Unmet:** RFC5881-2-1, RFC5881-2-3, RFC5881-2-4, RFC5881-4-2, RFC5881-4-6, RFC5881-4-7, RFC5881-6-3, RFC5881-6-4


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 14 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 9 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **23** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (14):** [`RFC5881-2-2`](#rfc5881-2-2), [`RFC5881-3-1`](#rfc5881-3-1), [`RFC5881-3-2`](#rfc5881-3-2), [`RFC5881-4-1`](#rfc5881-4-1), [`RFC5881-4-4`](#rfc5881-4-4), [`RFC5881-4-5`](#rfc5881-4-5), [`RFC5881-4-8`](#rfc5881-4-8), [`RFC5881-5-1`](#rfc5881-5-1), [`RFC5881-5-2`](#rfc5881-5-2), [`RFC5881-5-3`](#rfc5881-5-3), [`RFC5881-6-1`](#rfc5881-6-1), [`RFC5881-6-2`](#rfc5881-6-2), [`RFC5881-6-5`](#rfc5881-6-5), [`RFC5881-6-6`](#rfc5881-6-6)

**Annotated (including scoped evidence) (9):** [`RFC5881-2-1`](#rfc5881-2-1), [`RFC5881-2-3`](#rfc5881-2-3), [`RFC5881-2-4`](#rfc5881-2-4), [`RFC5881-4-2`](#rfc5881-4-2), [`RFC5881-4-3`](#rfc5881-4-3), [`RFC5881-4-6`](#rfc5881-4-6), [`RFC5881-4-7`](#rfc5881-4-7), [`RFC5881-6-3`](#rfc5881-6-3), [`RFC5881-6-4`](#rfc5881-6-4)

## Figures

- **MUST bar**: Ze verified 15, Not built 8
- **Overview bar**: Ze MUST verified 15, Not assessed 10, Not built 8

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 23 |
| MUST rows kept (the MUST bar) | 23 |
| Ze verified | 15 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 8 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 10 |
| SHOULD verified | 0 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 10 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc5881.json](../../../../../data/rfc/rfc5881.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC5881-2-1` | Each BFD session between a pair of systems MUST traverse a separate network-layer path in both directions. (§2) | MUST | 2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** api.Key (internal/component/bfd/api/events.go:165) dedups sessions on Peer, Local, Interface, VRF and Mode, and a single-hop session binds its socket to its interface with SO_BINDTODEVICE, so two sessions to one system already differ by interface, VRF or hop mode. What remains is two sessions that differ only by local address: ze hands their datagrams to the kernel FIB (internal/component/bfd/transport/udp.go, WriteToUDP), which may route both over the same path, and no test asserts that sessions to a pair of systems traverse separate paths |
| `RFC5881-2-2` | If BFD is to be used in conjunction with both IPv4 and IPv6 on a particular path, a separate BFD session MUST be established for each protocol (and thus encapsulated by that protocol) over that link. (§2) | MUST | 2 | **positive:** `unit/verify` [`TestRFC5881EachProtocolSessionEncapsulatedInItsProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_per_protocol_wire_linux_test.go#L66). **positive:** `unit/verify` [`TestRFC5881PerProtocolSessions`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_test.go#L277). **negative:** `unit/verify` [`TestRFC5881SamePeerCoalesces`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_test.go#L319) |
| `RFC5881-2-3` | Implementations that support the Echo function MUST ensure that ingress filtering is not used on an interface that employs the Echo function or make an exception for ingress filtering Echo packets. (§2) | MUST | 2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze supports the Echo function (internal/component/bfd/bfd.go::newEchoTransport) yet neither disables ingress filtering on the interface nor exempts Echo packets: the operator's rp_filter sysctl, or a firewall rule, can drop the looped Echo packets with nothing refusing the combination, and no test asserts Echo survives on an interface ze runs it on |
| `RFC5881-2-4` | A system implementing the Echo function MUST be capable of sending packets to its own address, which will typically require bypassing the normal forwarding lookup. (§2) | MUST | 2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze's echo does not address packets to its own address; sendEchoLocked (internal/component/bfd/engine/echo.go:96) sets the datagram destination to the peer (To: PeerAddr) and relies on the peer's application-level ZEEC reflection (internal/component/bfd/engine/echo.go:203), so the RFC 5881 self-addressed echo is unimplemented |
| `RFC5881-3-1` | both sides of a session MUST take the "Active" role (§3) | MUST | 3 | **positive:** `unit/verify` [`TestRFC5881ClientMultiHopPassiveProfileAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/enabled_test.go#L214). **positive:** `unit/verify` [`TestRFC5881SingleHopActiveProfileAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/rfc5881_test.go#L117). **positive:** `unit/verify` [`TestRFC5881SingleHopTakesActiveRole`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/session/rfc5881_test.go#L37). **negative:** `unit/verify` [`TestRFC5881ClientSingleHopPassiveProfileRefused`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/enabled_test.go#L199). **negative:** `unit/verify` [`TestRFC5881NonActiveStaysSilent`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/session/rfc5881_test.go#L52). **negative:** `unit/verify` [`TestRFC5881SingleHopPassiveProfileRejected`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/rfc5881_test.go#L105) |
| `RFC5881-3-2` | any BFD packet from the remote machine with a zero value of Your Discriminator MUST be associated with the session bound to the remote system, interface, and protocol. (§3) | MUST | 3 | **positive:** `unit/verify` [`TestFirstPacketSelectsALinkLocalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_link_local_first_packet_test.go#L57). **positive:** `unit/verify` [`TestFirstPacketTakesTheLinkFromTheZone`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_link_local_first_packet_test.go#L79). **positive:** `unit/verify` [`TestRFC5881FirstPacketBoundToRemoteInterfaceAndProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_first_packet_binding_test.go#L17). **positive:** `unit/verify` [`TestRFC5881FirstPacketMatchesByTuple`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_test.go#L128). **positive:** `unit/verify` [`TestTwoLinkLocalSessionsStayApart`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_link_local_first_packet_test.go#L103). **negative:** `unit/verify` [`TestRFC5881FirstPacketBoundToRemoteInterfaceAndProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_first_packet_binding_test.go#L21). **negative:** `unit/verify` [`TestRFC5881FirstPacketWrongSourceDropped`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_test.go#L152) |
| `RFC5881-4-1` | BFD Control packets MUST be transmitted in UDP packets with destination port 3784, within an IPv4 or IPv6 packet. (§4) | MUST | 4 | **positive:** `unit/verify` [`TestRFC5881ControlSentToPort3784OnTheWire`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/rfc5881_wire_port_linux_test.go#L129). **negative:** `unit/verify` [`TestRFC5881EchoTransportNeverAddressesControlPort`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/rfc5881_wire_port_linux_test.go#L146) |
| `RFC5881-4-2` | The source port MUST be in the range 49152 through 65535. (§4) | MUST | 4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the control transport binds one UDP socket to port 3784 (internal/component/bfd/bfd.go:356,360) and reuses it for TX (internal/component/bfd/transport/udp.go:225, conn.WriteToUDP), so the source port of transmitted Control packets is 3784, not a value in the ephemeral 49152-65535 range |
| `RFC5881-4-3` | The same UDP source port number MUST be used for all BFD Control packets associated with a particular session. (§4) | MUST | 4 | **positive:** `unit/verify` [`TestRFC5881ControlSourcePortFixedOnTheWire`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/rfc5881_wire_port_linux_test.go#L194). **negative:** no negative test. **{single-polarity}:** every Control packet in a session leaves from the one UDP socket the (vrf,mode) loop binds (internal/component/bfd/bfd.go newUDPTransport and newUDPTransport6 build that socket's transport, internal/component/bfd/transport/udp.go UDP.Send writes every packet through its u.conn), so the source port is a fixed socket property; there is no per-packet source-port selection that could vary it, hence no negative state to exercise |
| `RFC5881-4-4` | but ultimately the mechanisms in [BFD] MUST be used to demultiplex incoming packets to the proper session. (§4) | MUST | 4 | **positive:** `unit/verify` [`TestRFC5881DiscriminatorDemuxDelivers`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_test.go#L176). **negative:** `unit/verify` [`TestRFC5881DiscriminatorDemuxUnknownDropped`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_test.go#L199) |
| `RFC5881-4-5` | BFD Echo packets MUST be transmitted in UDP packets with destination UDP port 3785 in an IPv4 or IPv6 packet. (§4) | MUST | 4 | **positive:** `unit/verify` [`TestRFC5881EchoSentToPort3785OnTheWire`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/rfc5881_wire_port_linux_test.go#L163). **negative:** `unit/verify` [`TestRFC5881ControlTransportNeverAddressesEchoPort`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/rfc5881_wire_port_linux_test.go#L177) |
| `RFC5881-4-6` | The destination address MUST be chosen in such a way as to cause the remote system to forward the packet back to the local system. (§4) | MUST | 4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the echo destination is the peer address (internal/component/bfd/engine/echo.go:96, To: PeerAddr), reflected by the peer's ze application (internal/component/bfd/engine/echo.go:203), not an address chosen so the peer's forwarding plane loops the packet back, so the RFC 5881 echo dest-addressing rule is unimplemented |
| `RFC5881-4-7` | The source address MUST be chosen in such a way as to preclude the remote system from generating ICMP or Neighbor Discovery Redirect messages. (§4) | MUST | 4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** sendEchoLocked (internal/component/bfd/engine/echo.go:83-101) sets no source address on the echo datagram (the kernel selects it) and applies no redirect-avoidance, because ze's echo is peer-addressed and application-reflected rather than looped by the peer's forwarding plane |
| `RFC5881-4-8` | BFD Echo packets MUST be transmitted in such a way as to ensure that they are received by the remote system. On multiaccess media, for example, this requires that the destination datalink address corresponds to the remote system. (§4) | MUST | 4 | **positive:** `unit/verify` [`TestEchoRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_echo_test.go#L73). **positive:** `unit/verify` [`TestRFC5881EchoFrameAddressedToTheRemoteSystem`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_echo_link_linux_test.go#L103). **negative:** `unit/verify` [`TestRFC5881EchoNeverSentWhereTheRemoteCannotReceiveIt`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_echo_link_linux_test.go#L123) |
| `RFC5881-5-1` | If BFD authentication is not in use on a session, all BFD Control packets for the session MUST be sent with a Time to Live (TTL) or Hop Limit value of 255. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC5881ControlLeavesWithTTL255OnTheWire`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_ttl_wire_linux_test.go#L76). **positive:** `unit/verify` [`TestUDPSetOutboundTTL255`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_udp_ttl_linux_test.go#L25). **negative:** `unit/verify` [`TestRFC5881UnauthenticatedControlBelow255IsDiscardedOffTheWire`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_ttl_wire_linux_test.go#L224) |
| `RFC5881-5-2` | All received BFD Control packets that are demultiplexed to the session MUST be discarded if the received TTL or Hop Limit is not equal to 255. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC5881TTL255ReachesTheSessionOnBothDemuxPaths`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_ttl_demux_test.go#L24). **positive:** `unit/verify` [`TestTTLGateSingleHop`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_ttl_test.go#L16). **negative:** `unit/verify` [`TestRFC5881TTLNot255DiscardedOnBothDemuxPaths`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_ttl_demux_test.go#L46). **negative:** `unit/verify` [`TestTTLGateSingleHop`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_ttl_test.go#L20) |
| `RFC5881-5-3` | If BFD authentication is in use on a session, all BFD Control packets MUST be sent with a TTL or Hop Limit value of 255. (§5) | MUST | 5 | **positive:** `unit/verify` [`TestRFC5881ControlLeavesWithTTL255OnTheWire`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_ttl_wire_linux_test.go#L79). **positive:** `unit/verify` [`TestUDPSetOutboundTTL255`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_udp_ttl_linux_test.go#L28). **negative:** `unit/verify` [`TestRFC5881AuthenticatedControlBelow255IsDiscardedOffTheWire`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_ttl_wire_linux_test.go#L238) |
| `RFC5881-6-1` | Implementations MUST ensure that all BFD Control packets are transmitted over the one-hop path being protected by BFD. (§6) | MUST | 6 | **positive:** `unit/verify` [`TestRFC5881ControlLeavesOnTheProtectedLink`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_one_hop_path_linux_test.go#L181). **negative:** `unit/verify` [`TestRFC5881ControlNeverFollowsARouteOffTheProtectedLink`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_one_hop_path_linux_test.go#L196). **negative:** `unit/verify` [`TestRFC5881IPv6ControlNeverFollowsARouteOffTheSessionLink`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_one_hop_path_v6_linux_test.go#L99). **negative:** `unit/verify` [`TestRFC5881UnboundLoopControlLeavesOnTheSessionLink`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_one_hop_path_linux_test.go#L217) |
| `RFC5881-6-2` | On a multiaccess network, BFD Control packets MUST be transmitted with source and destination addresses that are part of the subnet (addressed from and to interfaces on the subnet). (§6) | MUST | 6 | **positive:** `unit/verify` [`TestRFC5881ControlAddressedFromAndToTheSubnet`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_echo_link_linux_test.go#L148). **positive:** `unit/verify` [`TestRFC5881SubnetCheckAllowsOnSubnetAndExemptPeers`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_subnet_exemption_test.go#L25). **positive:** `unit/verify` [`TestRFC5881TransmitDestinationStable`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_test.go#L225). **negative:** `unit/verify` [`TestRFC5881ControlNeverAddressedOffTheSubnet`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_subnet_destination_linux_test.go#L21). **negative:** `unit/verify` [`TestRFC5881ControlNeverAddressedToAnIPv4LinkLocalOffTheSubnet`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_subnet_link_local_v4_linux_test.go#L21). **negative:** `unit/verify` [`TestRFC5881ControlNeverSourcedOffTheSubnet`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_echo_link_linux_test.go#L170). **negative:** `unit/verify` [`TestRFC5881SubnetCheckRefusesIPv4LinkLocalOffTheSubnet`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_subnet_exemption_test.go#L57) |
| `RFC5881-6-3` | On a point-to-point link, the source address of a BFD Control packet MUST NOT be used to identify the session. (§6) | MUST NOT | 6 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze does not model point-to-point links separately; the first-packet demux keys firstPacketKey on the source address in.From (internal/component/bfd/engine/loop.go:88), so an initial packet whose source differs from the configured peer is not associated with the session, whereas RFC 5881 forbids using the source to identify a point-to-point session |
| `RFC5881-6-4` | This means that the initial BFD packet MUST be accepted with any source address (§6) | MUST | 6 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the first-packet demux requires the source to equal the configured peer (internal/component/bfd/engine/loop.go:88-94, byKey lookup on in.From), so ze does not accept a point-to-point initial packet bearing an arbitrary source address; once a discriminator is learned, subsequent packets are demuxed by Your Discriminator alone (internal/component/bfd/engine/loop.go:82) as RFC5881-6-5 requires |
| `RFC5881-6-5` | and that subsequent BFD packets MUST be demultiplexed solely by the Your Discriminator field (§6) | MUST | 6 | **positive:** `unit/verify` [`TestRFC5881DiscriminatorAloneSelectsTheSession`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_demux_solely_test.go#L34). **positive:** `unit/verify` [`TestRFC5881DiscriminatorDemuxDelivers`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_test.go#L178). **negative:** `unit/verify` [`TestRFC5881AddressingNeverOverridesTheDiscriminator`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_demux_solely_test.go#L51). **negative:** `unit/verify` [`TestRFC5881DiscriminatorDemuxUnknownDropped`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_test.go#L201) |
| `RFC5881-6-6` | If the received source address changes, the local system MUST NOT use that address as the destination in outgoing BFD Control packets; rather, it MUST continue to use the address configured at session creation. (§6) | MUST NOT | 6 | **positive:** `unit/verify` [`TestRFC5881TransmitDestinationStable`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_test.go#L218). **negative:** `unit/verify` [`TestRFC5881TransmitDestinationIgnoresChangedSource`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_test.go#L253) |
| `RFC5881-4-9` | The source port number SHOULD be unique among all BFD sessions on the system. (§4) | SHOULD | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC5881-4-10` | In particular, the source address SHOULD NOT be part of the subnet bound to the interface over which the BFD Echo packet is being transmitted (§4) | SHOULD NOT | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC5881-4-11` | and it SHOULD NOT be an IPv6 link-local address, unless it is known by other means that the remote system will not send Redirects. (§4) | SHOULD NOT | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC5881-7-1` | The BFD authentication mechanism SHOULD be used and is strongly encouraged. (§7) | SHOULD | 7 | **positive:** no positive test. **negative:** no negative test |
| `RFC5881-5-4` | All received BFD Control packets that are demultiplexed to the session MAY be discarded if the received TTL or Hop Limit is not equal to 255. (§5) | MAY | 5 | **positive:** no positive test. **negative:** no negative test |
| `RFC5881-5-5` | If the TTL/Hop Limit check is made, it MAY be done before any cryptographic authentication takes place if this will avoid unnecessary calculation that would be detrimental to the receiving system. (§5) | MAY | 5 | **positive:** no positive test. **negative:** no negative test |
| `RFC5881-4-12` | If more than 16384 BFD sessions are simultaneously active, UDP source port numbers MAY be reused on multiple sessions (§4) | MAY | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC5881-4-13` | but the number of distinct uses of the same UDP source port number SHOULD be minimized. (§4) | SHOULD | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC5881-4-14` | An implementation MAY use the UDP port source number to aid in demultiplexing incoming BFD Control packets (§4) | MAY | 4 | **positive:** no positive test. **negative:** no negative test |
| `RFC5881-6-7` | An implementation MAY notify the application that the neighbor's source address has changed, so that the application might choose to change the destination address or take some other action. (§6) | MAY | 6 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC5881-2-1`](#rfc5881-2-1) Each BFD session between a pair of systems MUST traverse a separate network-layer path in both directions. (§2) | {gap}, no test | api.Key (internal/component/bfd/api/events.go:165) dedups sessions on Peer, Local, Interface, VRF and Mode, and a single-hop session binds its socket to its interface with SO_BINDTODEVICE, so two sessions to one system already differ by interface, VRF or hop mode. What remains is two sessions that differ only by local address: ze hands their datagrams to the kernel FIB (internal/component/bfd/transport/udp.go, WriteToUDP), which may route both over the same path, and no test asserts that sessions to a pair of systems traverse separate paths |
| [`RFC5881-2-3`](#rfc5881-2-3) Implementations that support the Echo function MUST ensure that ingress filtering is not used on an interface that employs the Echo function or make an exception for ingress filtering Echo packets. (§2) | {gap}, no test | ze supports the Echo function (internal/component/bfd/bfd.go::newEchoTransport) yet neither disables ingress filtering on the interface nor exempts Echo packets: the operator's rp_filter sysctl, or a firewall rule, can drop the looped Echo packets with nothing refusing the combination, and no test asserts Echo survives on an interface ze runs it on |
| [`RFC5881-2-4`](#rfc5881-2-4) A system implementing the Echo function MUST be capable of sending packets to its own address, which will typically require bypassing the normal forwarding lookup. (§2) | {gap}, no test | ze's echo does not address packets to its own address; sendEchoLocked (internal/component/bfd/engine/echo.go:96) sets the datagram destination to the peer (To: PeerAddr) and relies on the peer's application-level ZEEC reflection (internal/component/bfd/engine/echo.go:203), so the RFC 5881 self-addressed echo is unimplemented |
| [`RFC5881-4-2`](#rfc5881-4-2) The source port MUST be in the range 49152 through 65535. (§4) | {gap}, no test | the control transport binds one UDP socket to port 3784 (internal/component/bfd/bfd.go:356,360) and reuses it for TX (internal/component/bfd/transport/udp.go:225, conn.WriteToUDP), so the source port of transmitted Control packets is 3784, not a value in the ephemeral 49152-65535 range |
| [`RFC5881-4-6`](#rfc5881-4-6) The destination address MUST be chosen in such a way as to cause the remote system to forward the packet back to the local system. (§4) | {gap}, no test | the echo destination is the peer address (internal/component/bfd/engine/echo.go:96, To: PeerAddr), reflected by the peer's ze application (internal/component/bfd/engine/echo.go:203), not an address chosen so the peer's forwarding plane loops the packet back, so the RFC 5881 echo dest-addressing rule is unimplemented |
| [`RFC5881-4-7`](#rfc5881-4-7) The source address MUST be chosen in such a way as to preclude the remote system from generating ICMP or Neighbor Discovery Redirect messages. (§4) | {gap}, no test | sendEchoLocked (internal/component/bfd/engine/echo.go:83-101) sets no source address on the echo datagram (the kernel selects it) and applies no redirect-avoidance, because ze's echo is peer-addressed and application-reflected rather than looped by the peer's forwarding plane |
| [`RFC5881-6-3`](#rfc5881-6-3) On a point-to-point link, the source address of a BFD Control packet MUST NOT be used to identify the session. (§6) | {gap}, no test | ze does not model point-to-point links separately; the first-packet demux keys firstPacketKey on the source address in.From (internal/component/bfd/engine/loop.go:88), so an initial packet whose source differs from the configured peer is not associated with the session, whereas RFC 5881 forbids using the source to identify a point-to-point session |
| [`RFC5881-6-4`](#rfc5881-6-4) This means that the initial BFD packet MUST be accepted with any source address (§6) | {gap}, no test | the first-packet demux requires the source to equal the configured peer (internal/component/bfd/engine/loop.go:88-94, byKey lookup on in.From), so ze does not accept a point-to-point initial packet bearing an arbitrary source address; once a discriminator is learned, subsequent packets are demuxed by Your Discriminator alone (internal/component/bfd/engine/loop.go:82) as RFC5881-6-5 requires |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC5881-2-1`](#rfc5881-2-1)

Each BFD session between a pair of systems MUST traverse a separate network-layer path in both directions. (§2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5881-2-1, so there is no linked test.

### [`RFC5881-2-2`](#rfc5881-2-2)

If BFD is to be used in conjunction with both IPv4 and IPv6 on a particular path, a separate BFD session MUST be established for each protocol (and thus encapsulated by that protocol) over that link. (§2)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judge 2026-09-30 (rejudge, netns+pinning). §2 "a separate BFD session MUST be established for each protocol (and thus encapsulated by that protocol) over that link". The missing encapsulation clause is now observed on the wire: TestRFC5881EachProtocolSessionEncapsulatedInItsProtocol (rootless netns) runs one Loop over a real transport.Dual with a v4 and a v6 session on lo, distinct discriminators; the peer's IPv4 socket gets the v4 session's Control and never the v6's, the IPv6 socket the v6's and never the v4's. With TestRFC5881PerProtocolSessions (+) and TestRFC5881SamePeerCoalesces (-) for separation. Revert record on dual.go::Send observed red; overlay routing every peer to V4 reds the IPv6 clause (author pin-ov3). This unit also exercises the IPV6_PKTINFO pin on send (Interface lo, unbound Dual).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5881SamePeerCoalesces`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_test.go#L319) | unit/verify | mutant, verified |
| positive | [`TestRFC5881EachProtocolSessionEncapsulatedInItsProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_per_protocol_wire_linux_test.go#L66) | unit/verify | mutant, verified |
| positive | [`TestRFC5881PerProtocolSessions`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_test.go#L277) | unit/verify | mutant, verified |

### [`RFC5881-2-3`](#rfc5881-2-3)

Implementations that support the Echo function MUST ensure that ingress filtering is not used on an interface that employs the Echo function or make an exception for ingress filtering Echo packets. (§2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5881-2-3, so there is no linked test.

### [`RFC5881-2-4`](#rfc5881-2-4)

A system implementing the Echo function MUST be capable of sending packets to its own address, which will typically require bypassing the normal forwarding lookup. (§2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5881-2-4, so there is no linked test.

### [`RFC5881-3-1`](#rfc5881-3-1)

both sides of a session MUST take the "Active" role (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. RA-BFD strict re-read 2026-09-27 (stale after DF-BFD-4). One clause: both sides of a single-hop session MUST take the Active role. Forbidden: a single-hop session created in the Passive role. The only producer of SessionRequest.Passive is profileConfig.applyTo (OSPF, BGP and static requests set none), and every entry passes profileConfig.permitsMode: pluginConfig.validate for a pinned session, resolveProfile from pluginService.EnsureSession for a client request, checkClientProfile at commit. Red: TestRFC5881SingleHopPassiveProfileRejected Fatal when validate returns nil for a passive single-hop profile (its positive twin differs only in the passive bit); TestRFC5881ClientSingleHopPassiveProfileRefused Fatal when EnsureSession returns a handle or lacks the `sets passive` refusal. Positive: TestRFC5881SingleHopActiveProfileAccepted (passive unset validates and yields Passive false), TestRFC5881SingleHopTakesActiveRole (Init takes RoleActive and arms TX at creation), TestRFC5881ClientMultiHopPassiveProfileAccepted (scope: a blanket refusal fails). TestRFC5881NonActiveStaysSilent proves the Passive-role semantics of RFC5880-6.8.7-5, not this row; session.Init itself accepts Passive in either mode, so the guard is the config layer.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5881ClientSingleHopPassiveProfileRefused`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/enabled_test.go#L199) | unit/verify | mutant, verified |
| negative | [`TestRFC5881SingleHopPassiveProfileRejected`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/rfc5881_test.go#L105) | unit/verify | mutant, verified |
| negative | [`TestRFC5881NonActiveStaysSilent`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/session/rfc5881_test.go#L52) | unit/verify | not verified |
| positive | [`TestRFC5881ClientMultiHopPassiveProfileAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/enabled_test.go#L214) | unit/verify | mutant, verified |
| positive | [`TestRFC5881SingleHopActiveProfileAccepted`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/rfc5881_test.go#L117) | unit/verify | mutant, verified |
| positive | [`TestRFC5881SingleHopTakesActiveRole`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/session/rfc5881_test.go#L37) | unit/verify | not verified |

### [`RFC5881-3-2`](#rfc5881-3-2)

any BFD packet from the remote machine with a zero value of Your Discriminator MUST be associated with the session bound to the remote system, interface, and protocol. (§3)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judge 2026-10-15 (rejudge, three link-local positives added). §3 "any BFD packet from the remote machine with a zero value of Your Discriminator MUST be associated with the session bound to the remote system, interface, and protocol". Unchanged since the 2026-09-30 verdict: TestRFC5881FirstPacketBoundToRemoteInterfaceAndProtocol (+/-) varies interface and protocol against one remote, TestRFC5881FirstPacketMatchesByTuple (+) and TestRFC5881FirstPacketWrongSourceDropped (-) the remote address; revert records on loop.go::handleInbound. Added: rfc5881_link_local_first_packet_test.go, the same association for an IPv6 link-local remote whose packet source carries the kernel's zone while the configured peer has none. TestFirstPacketSelectsALinkLocalPeer asserts the exact RemoteDiscriminator on the session bound to fe80::1 on eth0; TestFirstPacketTakesTheLinkFromTheZone (transport reports no ingress interface, the zone names the link) and TestTwoLinkLocalSessionsStayApart (one address on two links) each assert the exact value on the session bound to the packet's link and zero on the session bound to the same remote on the other link. Each input is a conforming YD=0 first packet and nothing else in handleInbound's first-packet path can reject it, so the buffer isolates the rule. Tagged positive only: one packet reaches at most one byKey entry, so no keying break makes one packet set both sessions and the other-link assertion cannot fire alone. Mutant records (reconcileZone, zone != "" -> false, the peer keeps its zone) observed all three red.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5881FirstPacketBoundToRemoteInterfaceAndProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_first_packet_binding_test.go#L21) | unit/verify | mutant, verified |
| negative | [`TestRFC5881FirstPacketWrongSourceDropped`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_test.go#L152) | unit/verify | mutant, verified |
| positive | [`TestRFC5881FirstPacketBoundToRemoteInterfaceAndProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_first_packet_binding_test.go#L17) | unit/verify | mutant, verified |
| positive | [`TestFirstPacketSelectsALinkLocalPeer`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_link_local_first_packet_test.go#L57) | unit/verify | mutant, verified |
| positive | [`TestFirstPacketTakesTheLinkFromTheZone`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_link_local_first_packet_test.go#L79) | unit/verify | mutant, verified |
| positive | [`TestTwoLinkLocalSessionsStayApart`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_link_local_first_packet_test.go#L103) | unit/verify | mutant, verified |
| positive | [`TestRFC5881FirstPacketMatchesByTuple`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_test.go#L128) | unit/verify | mutant, verified |

### [`RFC5881-4-1`](#rfc5881-4-1)

BFD Control packets MUST be transmitted in UDP packets with destination port 3784, within an IPv4 or IPv6 packet. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judge 2026-09-30 (rejudge, netns+pinning). Units now run in a rootless user+net namespace (userns.Enter), which removes the prior weak reason (fixed host ports colliding with a running ze or a parallel run); the judge ran them: each child ran and passed, none skipped. §4 "BFD Control packets MUST be transmitted in UDP packets with destination port 3784". + TestRFC5881ControlSentToPort3784OnTheWire (IPv4 and IPv6), - TestRFC5881EchoTransportNeverAddressesControlPort (echo at 3785, silence at 3784). Revert records on udp.go::destination (+) and bfd.go::newEchoTransport (-) observed red.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5881EchoTransportNeverAddressesControlPort`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/rfc5881_wire_port_linux_test.go#L146) | unit/verify | mutant, verified |
| positive | [`TestRFC5881ControlSentToPort3784OnTheWire`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/rfc5881_wire_port_linux_test.go#L129) | unit/verify | mutant, verified |

### [`RFC5881-4-2`](#rfc5881-4-2)

The source port MUST be in the range 49152 through 65535. (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5881-4-2, so there is no linked test.

### [`RFC5881-4-3`](#rfc5881-4-3)

The same UDP source port number MUST be used for all BFD Control packets associated with a particular session. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judge 2026-09-30 (rejudge, 6-2 + rest). Unit TestRFC5881ControlSourcePortFixedOnTheWire unchanged: five datagrams observed with one source AddrPort in a rootless user+net namespace, ran and passed. Its producer UDP.Send changed twice (pinning 637aa9c186 and the reaches fix); the revert record was re-observed red against the current Send (sub2-rec-43). The {single-polarity: positive} marker still holds: every Control packet leaves through the one socket the loop binds, so no per-packet source-port choice exists to exercise.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC5881ControlSourcePortFixedOnTheWire`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/rfc5881_wire_port_linux_test.go#L194) | unit/verify | mutant, verified |

### [`RFC5881-4-4`](#rfc5881-4-4)

but ultimately the mechanisms in [BFD] MUST be used to demultiplex incoming packets to the proper session. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: demultiplexing a subsequent packet by something other than the RFC 5880 discriminator. (a) a packet with an unallocated Your Discriminator from the configured peer's source being associated: TestRFC5881DiscriminatorDemuxUnknownDropped reds (RemoteDiscriminator != 0), catching a source-address fallback; (b) a packet with the right discriminator from another source not delivered: TestRFC5881DiscriminatorDemuxDelivers reds (RemoteDiscriminator != peerMyDiscr). Producer loop.go handleInbound byDiscr.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5881DiscriminatorDemuxUnknownDropped`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_test.go#L199) | unit/verify | not verified |
| positive | [`TestRFC5881DiscriminatorDemuxDelivers`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_test.go#L176) | unit/verify | mutant, verified |

### [`RFC5881-4-5`](#rfc5881-4-5)

BFD Echo packets MUST be transmitted in UDP packets with destination UDP port 3785 in an IPv4 or IPv6 packet. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judge 2026-09-30 (rejudge, netns+pinning). Units now run in a rootless user+net namespace (userns.Enter), which removes the prior weak reason (fixed host ports colliding with a running ze or a parallel run); the judge ran them: each child ran and passed, none skipped. §4 "BFD Echo packets MUST be transmitted in UDP packets with destination UDP port 3785". + TestRFC5881EchoSentToPort3785OnTheWire, - TestRFC5881ControlTransportNeverAddressesEchoPort. Revert records on destination (+) and bfd.go::newUDPTransport (-) observed red.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5881ControlTransportNeverAddressesEchoPort`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/rfc5881_wire_port_linux_test.go#L177) | unit/verify | mutant, verified |
| positive | [`TestRFC5881EchoSentToPort3785OnTheWire`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/rfc5881_wire_port_linux_test.go#L163) | unit/verify | mutant, verified |

### [`RFC5881-4-6`](#rfc5881-4-6)

The destination address MUST be chosen in such a way as to cause the remote system to forward the packet back to the local system. (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5881-4-6, so there is no linked test.

### [`RFC5881-4-7`](#rfc5881-4-7)

The source address MUST be chosen in such a way as to preclude the remote system from generating ICMP or Neighbor Discovery Redirect messages. (§4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5881-4-7, so there is no linked test.

### [`RFC5881-4-8`](#rfc5881-4-8)

BFD Echo packets MUST be transmitted in such a way as to ensure that they are received by the remote system. On multiaccess media, for example, this requires that the destination datalink address corresponds to the remote system. (§4)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judge 2026-09-30 (rejudge, netns+pinning). §4 "BFD Echo packets MUST be transmitted in such a way as to ensure that they are received by the remote system. On multiaccess media ... the destination datalink address corresponds to the remote system." Over veth pairs in a rootless netns with AF_PACKET capture: + TestRFC5881EchoFrameAddressedToTheRemoteSystem (echo bound p0, frame on p1 with Ethernet dst == remote MAC); - TestRFC5881EchoNeverSentWhereTheRemoteCannotReceiveIt (unbound, /32 via o0 where the remote is not: nothing on o1, frame on p1 with the remote's MAC). {single-polarity} marker removed. Revert records on udp.go::destination (+) and udp.go::pinsToLink (-) observed red; pinsToLink-false overlay reds only the negative (author pin-ov2).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5881EchoNeverSentWhereTheRemoteCannotReceiveIt`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_echo_link_linux_test.go#L123) | unit/verify | mutant, verified |
| positive | [`TestEchoRoundTrip`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_echo_test.go#L73) | unit/verify | mutant, verified |
| positive | [`TestRFC5881EchoFrameAddressedToTheRemoteSystem`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_echo_link_linux_test.go#L103) | unit/verify | mutant, verified |

### [`RFC5881-5-1`](#rfc5881-5-1)

If BFD authentication is not in use on a session, all BFD Control packets for the session MUST be sent with a Time to Live (TTL) or Hop Limit value of 255. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-29 (independent auditor) after 0cea65275a. RFC 5881 Section 5: without authentication, all Control packets MUST be sent with TTL or Hop Limit 255. TestUDPSetOutboundTTL255 used to read a socket option and send nothing; it now also sends a Control packet with the A bit clear through the single-hop IPv4 transport and requires TTL 255 in the IP_TTL control message of a separate plain UDP socket, over the exact octets sent. TestRFC5881ControlLeavesWithTTL255OnTheWire covers IPv4 and IPv6. Records: IP_TTL 254 in applySocketOptions turns both red. Negative, on reception: three packets at 254 leave the session Down with no RemoteDiscr in both families, and the same packet at 255 moves it to Init. Limit: both senders name no interface or source, so they leave through WriteToUDP; a session that names one leaves through WriteMsgUDP on the same socket, whose TTL is the same option.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5881UnauthenticatedControlBelow255IsDiscardedOffTheWire`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_ttl_wire_linux_test.go#L224) | unit/verify | mutant, verified |
| positive | [`TestRFC5881ControlLeavesWithTTL255OnTheWire`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_ttl_wire_linux_test.go#L76) | unit/verify | mutant, verified |
| positive | [`TestUDPSetOutboundTTL255`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_udp_ttl_linux_test.go#L25) | unit/verify | mutant, verified |

### [`RFC5881-5-2`](#rfc5881-5-2)

All received BFD Control packets that are demultiplexed to the session MUST be discarded if the received TTL or Hop Limit is not equal to 255. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judge 2026-09-30. §5 "All received BFD Control packets that are demultiplexed to the session MUST be discarded if the received TTL or Hop Limit is not equal to 255." Through handleInbound (loop.go passesTTLGate after the session lookup, so both demux paths): TestRFC5881TTL255ReachesTheSessionOnBothDemuxPaths - a TTL 255 first packet installs RemoteDiscr and Init, a discriminator-demuxed TTL 255 packet reaches Up; TestRFC5881TTLNot255DiscardedOnBothDemuxPaths - first packets at TTL 254/128/1/0 leave RemoteDiscr 0 and Down, and a discriminator-demuxed TTL 254 packet leaves Init. Buffers isolated: the packets differ only in TTL from the accepted ones. Author's overlay removing the handleInbound gate call reddens the new negative; revert records on passesTTLGate verify. Predicate units in ttl_test.go stay as supplementary.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5881TTLNot255DiscardedOnBothDemuxPaths`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_ttl_demux_test.go#L46) | unit/verify | mutant, verified |
| negative | [`TestTTLGateSingleHop`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_ttl_test.go#L20) | unit/verify | mutant, verified |
| positive | [`TestRFC5881TTL255ReachesTheSessionOnBothDemuxPaths`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_ttl_demux_test.go#L24) | unit/verify | mutant, verified |
| positive | [`TestTTLGateSingleHop`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_ttl_test.go#L16) | unit/verify | mutant, verified |

### [`RFC5881-5-3`](#rfc5881-5-3)

If BFD authentication is in use on a session, all BFD Control packets MUST be sent with a TTL or Hop Limit value of 255. (§5)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Re-judged 2026-12-29 (independent auditor) after 0cea65275a. RFC 5881 Section 5: with authentication, all Control packets MUST be sent with TTL or Hop Limit 255. The old TestUDPSetOutboundTTL255 inferred this from a socket option; it now sends a Control packet with the A bit set and a Simple Password section and requires TTL 255 at a separate plain UDP socket. TestRFC5881ControlLeavesWithTTL255OnTheWire does so in IPv4 and IPv6. Both records break Send for packets with the A bit alone, so they show the authenticated case is judged apart from RFC5881-5-1. Negative, on reception: signed Keyed SHA1 packets at 254 leave the session Down with no RemoteDiscr, and the signed packet at 255 moves it to Init. The RFC permits that discard (MAY) and does not require it; the test asserts Ze's choice and does not claim an obligation.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5881AuthenticatedControlBelow255IsDiscardedOffTheWire`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_ttl_wire_linux_test.go#L238) | unit/verify | mutant, verified |
| positive | [`TestRFC5881ControlLeavesWithTTL255OnTheWire`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_ttl_wire_linux_test.go#L79) | unit/verify | mutant, verified |
| positive | [`TestUDPSetOutboundTTL255`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_udp_ttl_linux_test.go#L28) | unit/verify | mutant, verified |

### [`RFC5881-6-1`](#rfc5881-6-1)

Implementations MUST ensure that all BFD Control packets are transmitted over the one-hop path being protected by BFD. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judge 2026-09-30 (rejudge, subnet). §6 "Implementations MUST ensure that all BFD Control packets are transmitted over the one-hop path being protected by BFD." UDP.Send pins single-hop packets on a device-less socket with an IP_PKTINFO/IPV6_PKTINFO ifindex cmsg (pinsToLink, egressLinkOf, pktinfoPin). + TestRFC5881ControlLeavesOnTheProtectedLink; - TestRFC5881ControlNeverFollowsARouteOffTheProtectedLink, - TestRFC5881UnboundLoopControlLeavesOnTheSessionLink (IPv4 /32 detour via o0), and now - TestRFC5881IPv6ControlNeverFollowsARouteOffTheSessionLink (unbound [::], /128 via o0: no frame on o1, one on p1), closing the IPv4-only residual. The Send record went stale with the subnet change and was re-recorded by the judge (observed red); the v6 record reverts pinsToLink. Send failures now Warn once a minute per session (warnSendFailedLocked).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5881ControlNeverFollowsARouteOffTheProtectedLink`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_one_hop_path_linux_test.go#L196) | unit/verify | mutant, verified |
| negative | [`TestRFC5881UnboundLoopControlLeavesOnTheSessionLink`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_one_hop_path_linux_test.go#L217) | unit/verify | mutant, verified |
| negative | [`TestRFC5881IPv6ControlNeverFollowsARouteOffTheSessionLink`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_one_hop_path_v6_linux_test.go#L99) | unit/verify | mutant, verified |
| positive | [`TestRFC5881ControlLeavesOnTheProtectedLink`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_one_hop_path_linux_test.go#L181) | unit/verify | mutant, verified |

### [`RFC5881-6-2`](#rfc5881-6-2)

On a multiaccess network, BFD Control packets MUST be transmitted with source and destination addresses that are part of the subnet (addressed from and to interfaces on the subnet). (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judge 2026-09-30 (rejudge, 6-2 + rest). Section 6: 'On a multiaccess network, BFD Control packets MUST be transmitted with source and destination addresses that are part of the subnet'. Source half unchanged and proven (+ TestRFC5881ControlAddressedFromAndToTheSubnet, - TestRFC5881ControlNeverSourcedOffTheSubnet, records on destination/pinsToLink). Destination half: the D-8 defect named in the prior verdict is fixed at the producer, egressLink.reaches (transport/udp.go), which now exempts only target.Is6() && IsLinkLocalUnicast, with the RFC 4291 Section 2.5.6 quote verified verbatim in rfc/full/rfc4291.txt; netip also answers IsLinkLocalUnicast for IPv4 169.254/16, which carries no zone and can leave by a gateway. - TestRFC5881ControlNeverAddressedOffTheSubnet (global peer via gateway: errUDPOffSubnet, no frame), NEW - TestRFC5881SubnetCheckRefusesIPv4LinkLocalOffTheSubnet (169.254.5.2, ::ffff:169.254.5.2, 10.58.3.2 refused on a link without 169.254; 169.254.5.2 reaches when the link holds 169.254.5.0/24), NEW netns - TestRFC5881ControlNeverAddressedToAnIPv4LinkLocalOffTheSubnet (Send returns errUDPOffSubnet, no frame via the p0 gateway); both new negatives observed red against the pre-fix reaches (job-bfd-red-08cba9d4). NEW + TestRFC5881SubnetCheckAllowsOnSubnetAndExemptPeers covers both exemptions: on-subnet v4/v6, fe80::2, and an off-subnet peer on a point-to-point link (the RFC's 'On a multiaccess network'). Judge ran all netns units in a user+net namespace: none skipped. Records: revert reaches observed red for each new unit. Residual, not counted against the verdict: engine TestRFC5881TransmitDestinationStable carries an unrecorded supplementary + (unproven); the 30 s ifNameTTL subnet cache bounds how late an address change is seen.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5881ControlNeverSourcedOffTheSubnet`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_echo_link_linux_test.go#L170) | unit/verify | mutant, verified |
| negative | [`TestRFC5881ControlNeverAddressedOffTheSubnet`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_subnet_destination_linux_test.go#L21) | unit/verify | mutant, verified |
| negative | [`TestRFC5881SubnetCheckRefusesIPv4LinkLocalOffTheSubnet`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_subnet_exemption_test.go#L57) | unit/verify | mutant, verified |
| negative | [`TestRFC5881ControlNeverAddressedToAnIPv4LinkLocalOffTheSubnet`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_subnet_link_local_v4_linux_test.go#L21) | unit/verify | mutant, verified |
| positive | [`TestRFC5881TransmitDestinationStable`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_test.go#L225) | unit/verify | mutant, verified |
| positive | [`TestRFC5881ControlAddressedFromAndToTheSubnet`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_echo_link_linux_test.go#L148) | unit/verify | mutant, verified |
| positive | [`TestRFC5881SubnetCheckAllowsOnSubnetAndExemptPeers`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/transport/rfc5881_subnet_exemption_test.go#L25) | unit/verify | mutant, verified |

### [`RFC5881-6-3`](#rfc5881-6-3)

On a point-to-point link, the source address of a BFD Control packet MUST NOT be used to identify the session. (§6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5881-6-3, so there is no linked test.

### [`RFC5881-6-4`](#rfc5881-6-4)

This means that the initial BFD packet MUST be accepted with any source address (§6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC5881-6-4, so there is no linked test.

### [`RFC5881-6-5`](#rfc5881-6-5)

and that subsequent BFD packets MUST be demultiplexed solely by the Your Discriminator field (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Judge 2026-09-30 (rejudge, netns+pinning). §6 "subsequent BFD packets MUST be demultiplexed solely by the Your Discriminator field". The missing dimensions are now varied: + TestRFC5881DiscriminatorAloneSelectsTheSession (source, local address and ingress interface all differ from the session: delivered); - TestRFC5881AddressingNeverOverridesTheDiscriminator (session 1's exact tuple with session 2's YD goes to 2, 1 untouched). Old source-dimension tags kept. Revert records on loop.go::handleInbound observed red; overlays byDiscr-also-requiring-iface and byKey-before-byDiscr red the new + and - respectively (author e4-ov9a/b).

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5881AddressingNeverOverridesTheDiscriminator`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_demux_solely_test.go#L51) | unit/verify | mutant, verified |
| negative | [`TestRFC5881DiscriminatorDemuxUnknownDropped`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_test.go#L201) | unit/verify | mutant, verified |
| positive | [`TestRFC5881DiscriminatorAloneSelectsTheSession`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_demux_solely_test.go#L34) | unit/verify | mutant, verified |
| positive | [`TestRFC5881DiscriminatorDemuxDelivers`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_test.go#L178) | unit/verify | mutant, verified |

### [`RFC5881-6-6`](#rfc5881-6-6)

If the received source address changes, the local system MUST NOT use that address as the destination in outgoing BFD Control packets; rather, it MUST continue to use the address configured at session creation. (§6)

Audit verdict: enforced (the tests do what the requirement demands), fresh. Forbidden: after a changed received source, using it as the transmit destination, or not using the configured address. After handleInbound from 198.51.100.7 by discriminator, TestRFC5881TransmitDestinationStable reds if PeerAddr drifts or ct.last.To != configured peer (MUST continue to use configured), and TestRFC5881TransmitDestinationIgnoresChangedSource reds if ct.last.To == changed source (MUST NOT use that address). Producer loop.go sendLocked To: PeerAddr().

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC5881TransmitDestinationIgnoresChangedSource`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_test.go#L253) | unit/verify | not verified |
| positive | [`TestRFC5881TransmitDestinationStable`](https://github.com/ze-software/ze/blob/main/internal/component/bfd/engine/rfc5881_test.go#L218) | unit/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-09-21 |
| Register | prose |
| Source | standards/rfc/full/rfc5881.txt |
| Source fingerprint | 68a1ce86b6d3d042 |
| Record | standards/rfc/extraction/rfc5881.json |
| Mapped sentences | 22 |
| Declined as scope | 2 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 1 | reviewed | not stated |
| `1` | not stated | 0 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 5 | reviewed | not stated |
| `3` | not stated | 2 | reviewed | not stated |
| `4` | not stated | 8 | reviewed | not stated |
| `5` | not stated | 3 | reviewed | not stated |
| `6` | not stated | 5 | reviewed | not stated |
| `7` | not stated | 0 | reviewed | not stated |
| `8` | not stated | 0 | reviewed | not stated |
| `9` | not stated | 0 | reviewed | not stated |
| `10` | not stated | 0 | reviewed | not stated |
| `10.1` | not stated | 0 | reviewed | not stated |
| `10.2` | not stated | 0 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `front:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | IETF Trust copyright boilerplate in the Status of This Memo section: it binds the extraction of code components from the document, not a BFD speaker, and the keyword is lowercase 'must'. | Code Components extracted from this document must include Simplified BSD License text as described in Section 4.e of the Trust Legal Provisions and are provided without warranty as described in the Simplified BSD License. |
| `2:5` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Section 2 Applicability is descriptive deployment guidance addressed to the operator ('it is required that the operator correctly provision the rates'), with a lowercase keyword and no obligation on a BFD implementation; the implementation-side congestion obligation is RFC 5880 Section 7. | In these scenarios it is required that the operator correctly provision the rates at which BFD is transmitted to avoid congestion (e.g link, I/O, CPU) and false failure detection. |

## Superseded

No document obsoletes RFC 5881, so its obligations are stated where they were written.
