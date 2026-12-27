# RFC 4787 - Network Address Translation (NAT) Behavioral Requirements for Unicast UDP

NAT behavior for UDP. Every requirement listed for RFC 4787, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 0 | of 13 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 0 | of 13 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 13 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Partial test coverage | 0 | of 13 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Tests shown to detect a fault | 2 | 2 of 2 tests linked to requirements | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Declared gap or no test | 13 | of 13 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 13 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 13 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 0 | of 13 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 13 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 13 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 13 | of 29 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 13 mandatory requirements: they add up to 13. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | NAT behavior for UDP |
| Automatic checks | Included |
| Requirements | 29 |
| Mandatory requirements (MUST level) | 13 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 13 |
| Declared gaps a test demonstrates | 0 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 2 |
| Tests linked to requirements | 2 |
| Recorded audit verdicts | 0 |
| Fault test records | 2 |
| Summary | `standards/rfc/short/rfc4787.md` |
| Requirement table | `standards/rfc/requirements/rfc4787.md` |
| RFC text | `standards/rfc/full/rfc4787.txt` |

## Automatic checks

Included in automatic checks: NAT behavioral requirements for unicast UDP (BCP 127). Every MUST-level row is classified, and all 13 are {gap}: the behaviors neither ze nor the Linux defaults provide (endpoint-independent mapping, no port overloading, the two-minute UDP timer, hairpinning, deterministic translation, address-conflict handling), the four nf_conntrack performs on the kernel firewall backend (RFC4787-4.3-2, RFC4787-9-1, RFC4787-11-1, RFC4787-11-2), which stay unverified because an operator may select the vpp backend, whose VPP NAT44-ED path (internal/plugins/firewall/vpp/nat_linux.go, applyMasquerade, applySNAT, applyDNAT) no test or source reading has checked, and the two the Linux IPv4 forwarding path (ip_forward, ip_fragment, linux:CONFIG_INET) performs on the egress MTU ze sets (RFC4787-10-1, RFC4787-10-2), which stay unverified because on the vpp backend VPP forwards those packets.

## Published support status

**Area:** NAT behavior for UDP

**Test verification:** 0 of 13 MUST proven

**Evidence:** -

**Unmet:** RFC4787-10-1, RFC4787-10-2, RFC4787-11-1, RFC4787-11-2, RFC4787-4.1-1, RFC4787-4.2.1-1, RFC4787-4.3-1, RFC4787-4.3-2, RFC4787-4.4-1, RFC4787-6-1, RFC4787-6-2, RFC4787-8-1, RFC4787-9-1


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 0 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 13 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 0 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 0 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **13** | every mandatory requirement appears in exactly one group above |

**Annotated (including scoped evidence) (13):** [`RFC4787-4.1-1`](#rfc4787-4.1-1), [`RFC4787-4.2.1-1`](#rfc4787-4.2.1-1), [`RFC4787-4.3-1`](#rfc4787-4.3-1), [`RFC4787-4.3-2`](#rfc4787-4.3-2), [`RFC4787-4.4-1`](#rfc4787-4.4-1), [`RFC4787-6-1`](#rfc4787-6-1), [`RFC4787-6-2`](#rfc4787-6-2), [`RFC4787-8-1`](#rfc4787-8-1), [`RFC4787-9-1`](#rfc4787-9-1), [`RFC4787-10-1`](#rfc4787-10-1), [`RFC4787-10-2`](#rfc4787-10-2), [`RFC4787-11-1`](#rfc4787-11-1), [`RFC4787-11-2`](#rfc4787-11-2)

## Figures

- **MUST bar**: Not built 13
- **Overview bar**: SHOULD verified 2, Not assessed 14, Not built 13

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 13 |
| MUST rows kept (the MUST bar) | 13 |
| Ze verified | 0 |
| OS verified | 0 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 13 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 16 |
| SHOULD verified | 2 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 14 |
| SHOULD not built | 0 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc4787.json](../../../../../data/rfc/rfc4787.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC4787-4.1-1` | REQ-1: A NAT MUST have an "Endpoint-Independent Mapping" behavior. (§4.1) | MUST | 4.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** nf_nat preserves the internal source port only while the translated 5-tuple is unique and otherwise allocates another port for that destination, the masquerade random and fully-random flags ze lowers randomize per flow, and VPP NAT44-ED maps per endpoint; internal/plugins/firewall/nft/lower_linux.go lowerMasquerade |
| `RFC4787-4.2.1-1` | REQ-3: A NAT MUST NOT have a "Port assignment" behavior of "Port overloading". (§4.2.1) | MUST NOT | 4.2.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** nf_nat checks a candidate translation for collision on the full reply tuple (net/netfilter/nf_nat_core.c nf_nat_used_tuple inverts the tuple and asks nf_conntrack_tuple_taken), so two internal endpoints can be given one external address and port toward different remote endpoints, which is the port overloading Section 4.2.1 describes; internal/plugins/firewall/nft/lower_linux.go::lowerMasquerade and lowerSNAT install no option that keeps an external port to one internal endpoint, and the firewall backend leaf is operator-set, and on the vpp backend internal/plugins/firewall/vpp/nat_linux.go::applyMasquerade (with applySNAT and applyDNAT) programs VPP NAT44-ED instead, whose port assignment no test or source reading has verified |
| `RFC4787-4.3-1` | REQ-5: A NAT UDP mapping timer MUST NOT expire in less than two minutes, unless REQ-5a applies. (§4.3) | MUST NOT | 4.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** Ze writes a UDP conntrack timeout only when the operator sets `system conntrack timeout udp timeout`, which internal/component/config/system/conntrack.go::addUDPTimeouts writes to net.netfilter.nf_conntrack_udp_timeout from a leaf that accepts 1 to 604800 seconds; with the leaf unset a UDP flow seen in one direction expires after Linux's default of 30 seconds, and an operator value below 120 seconds is not refused; on the vpp backend the NAT44-ED session timeout is unverified |
| `RFC4787-4.3-2` | REQ-6: The NAT mapping Refresh Direction MUST have a "NAT Outbound refresh behavior" of "True". (§4.3) | MUST | 4.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** on the kernel firewall backend the kernel performs it: internal/plugins/firewall/nft/lower_linux.go::lowerMasquerade (with lowerSNAT and lowerDNAT) installs the NAT rule and Linux nf_conntrack (linux:CONFIG_NF_CONNTRACK) refreshes the entry's timeout on every packet of the flow, outbound included, in nf_conntrack_udp_packet (nf_conntrack_proto_udp.c, nf_ct_refresh_acct); the firewall backend leaf is operator-set, and on the vpp backend internal/plugins/firewall/vpp/nat_linux.go::applyMasquerade (with applySNAT and applyDNAT) programs VPP NAT44-ED instead, whose mapping refresh no test or source reading has verified |
| `RFC4787-4.4-1` | REQ-7: A NAT device whose external IP interface can be configured dynamically MUST either (1) automatically ensure that its internal network uses IP addresses that do not conflict with its external network, or (2) be able to translate and forward traffic between all internal nodes and all external nodes whose IP addresses numerically conflict with the internal network. (§4.4) | MUST | 4.4 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze neither checks a DHCP- or PPP-learned external address against the internal subnets nor translates traffic to a conflicting external range |
| `RFC4787-6-1` | REQ-9: A NAT MUST support "Hairpinning". (§6) | MUST | 6 | **positive:** no positive test. **negative:** no negative test. **{gap}:** ze generates no hairpin rule, and a packet from an internal host to another internal host's external mapping matches no conntrack reply tuple and is delivered to the NAT itself |
| `RFC4787-6-2` | a) A NAT Hairpinning behavior MUST be "External source IP address and port". (§6) | MUST | 6 | **positive:** no positive test. **negative:** no negative test. **{gap}:** no hairpinning exists (RFC4787-6-1), so there is no hairpin source to translate |
| `RFC4787-8-1` | REQ-11: A NAT MUST have deterministic behavior, i.e., it MUST NOT change the NAT translation (Section 4) or the Filtering (Section 5) Behavior at any point in time, or under any particular conditions. (§8) | MUST | 8 | **positive:** no positive test. **negative:** no negative test. **{gap}:** nf_nat preserves the port when it is free and switches to another port under contention, which changes the mapping behavior under load |
| `RFC4787-9-1` | Receipt of any sort of ICMP message MUST NOT destroy the NAT mapping. (§9) | MUST NOT | 9 | **positive:** no positive test. **negative:** no negative test. **{gap}:** on the kernel firewall backend the kernel performs it: internal/plugins/firewall/nft/lower_linux.go::lowerMasquerade (with lowerSNAT and lowerDNAT) installs the NAT rule and Linux nf_conntrack (linux:CONFIG_NF_CONNTRACK) classifies an ICMP error as RELATED to the entry without deleting it, in icmp_error_message (nf_conntrack_proto_icmp.c); the firewall backend leaf is operator-set, and on the vpp backend internal/plugins/firewall/vpp/nat_linux.go::applyMasquerade (with applySNAT and applyDNAT) programs VPP NAT44-ED instead, whose handling of a received ICMP message no test or source reading has verified |
| `RFC4787-10-1` | REQ-13: If the packet received on an internal IP address has DF=1, the NAT MUST send back an ICMP message "Fragmentation needed and DF set" to the host, as described in [RFC0792]. (§10) | MUST | 10 | **positive:** no positive test. **negative:** no negative test. **{gap}:** on the kernel firewall backend the kernel performs it: internal/component/iface/dispatch.go::SetMTU sets the egress MTU, and the Linux IPv4 forwarding path (ip_forward, linux:CONFIG_INET) answers a packet larger than that MTU with DF=1 with ICMP Fragmentation Needed; the firewall backend leaf is operator-set, and on the vpp backend (internal/plugins/firewall/vpp) VPP forwards the translated packet instead, whose DF=1 handling no test or source reading has verified |
| `RFC4787-10-2` | If the packet has DF=0, the NAT MUST fragment the packet and SHOULD send the fragments in order. (§10) | MUST | 10 | **positive:** no positive test. **negative:** no negative test. **{gap}:** on the kernel firewall backend the kernel performs it: internal/component/iface/dispatch.go::SetMTU sets the egress MTU, and the Linux IPv4 forwarding path (ip_forward, then ip_fragment, linux:CONFIG_INET) fragments a packet larger than that MTU with DF=0 and emits the fragments in order; the firewall backend leaf is operator-set, and on the vpp backend (internal/plugins/firewall/vpp) VPP forwards the translated packet instead, whose DF=0 fragmentation no test or source reading has verified |
| `RFC4787-11-1` | REQ-14: A NAT MUST support receiving in-order and out-of-order fragments, so it MUST have "Received Fragment Out of Order" behavior. (§11) | MUST | 11 | **positive:** no positive test. **negative:** no negative test. **{gap}:** on the kernel firewall backend the kernel performs it: internal/plugins/firewall/nft/lower_linux.go::lowerMasquerade (with lowerSNAT and lowerDNAT) installs the NAT rule and the defragmentation hook it loads, nf_defrag_ipv4 (linux:CONFIG_NF_CONNTRACK selects it), reassembles in ipv4_conntrack_defrag through ip_defrag, whose queue accepts fragments in any order; the firewall backend leaf is operator-set, and on the vpp backend internal/plugins/firewall/vpp/nat_linux.go::applyMasquerade (with applySNAT and applyDNAT) programs VPP NAT44-ED instead, whose fragment handling no test or source reading has verified |
| `RFC4787-11-2` | a) A NAT's out-of-order fragment processing mechanism MUST be designed so that fragmentation-based DoS attacks do not compromise the NAT's ability to process in-order and unfragmented IP packets. (§11) | MUST | 11 | **positive:** no positive test. **negative:** no negative test. **{gap}:** on the kernel firewall backend the kernel performs it: internal/plugins/firewall/nft/lower_linux.go::lowerMasquerade (with lowerSNAT and lowerDNAT) installs the NAT rule and nf_defrag_ipv4 (linux:CONFIG_NF_CONNTRACK selects it) reassembles through ip_defrag, which bounds reassembly memory with ipfrag_high_thresh and expires queues after ipfrag_time, neither of which Ze writes, while unfragmented packets bypass reassembly; the firewall backend leaf is operator-set, and on the vpp backend internal/plugins/firewall/vpp/nat_linux.go::applyMasquerade (with applySNAT and applyDNAT) programs VPP NAT44-ED instead, whose fragment handling under a fragmentation attack no test or source reading has verified |
| `RFC4787-4.1-2` | REQ-2: It is RECOMMENDED that a NAT have an "IP address pooling" behavior of "Paired". (§4.1) | RECOMMENDED | 4.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC4787-4.2.1-2` | If the host's source port was in the range 0-1023, it is RECOMMENDED the NAT's source port be in the same range. (§4.2.1) | RECOMMENDED | 4.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC4787-4.2.1-3` | If the host's source port was in the range 1024-65535, it is RECOMMENDED that the NAT's source port be in that range. (§4.2.1) | RECOMMENDED | 4.2.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC4787-4.2.2-1` | REQ-4: It is RECOMMENDED that a NAT have a "Port parity preservation" behavior of "Yes". (§4.2.2) | RECOMMENDED | 4.2.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC4787-4.3-5` | c) A default value of five minutes or more for the NAT UDP mapping timer is RECOMMENDED. (§4.3) | RECOMMENDED | 4.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC4787-5-1` | REQ-8: If application transparency is most important, it is RECOMMENDED that a NAT have an "Endpoint-Independent Filtering" behavior. (§5) | RECOMMENDED | 5 | **positive:** no positive test. **negative:** no negative test |
| `RFC4787-5-2` | If a more stringent filtering behavior is most important, it is RECOMMENDED that a NAT have an "Address-Dependent Filtering" behavior. (§5) | RECOMMENDED | 5 | **positive:** no positive test. **negative:** no negative test |
| `RFC4787-7-1` | To eliminate interference with UNSAF NAT traversal mechanisms and allow integrity protection of UDP communications, NAT ALGs for UDP-based protocols SHOULD be turned off. (§7) | SHOULD | 7 | **positive:** `unit/verify` [`TestConntrackHelperNotAssignedWhenUnlisted`](https://github.com/ze-software/ze/blob/main/internal/plugins/firewall/nft/rfc4787_conntrack_helpers_integration_linux_test.go#L160). **negative:** no negative test |
| `RFC4787-7-2` | a) If a NAT includes ALGs, it is RECOMMENDED that the NAT allow the NAT administrator to enable or disable each ALG separately. (§7) | RECOMMENDED | 7 | **positive:** `unit/verify` [`TestConntrackHelperNotAssignedWhenUnlisted`](https://github.com/ze-software/ze/blob/main/internal/plugins/firewall/nft/rfc4787_conntrack_helpers_integration_linux_test.go#L161). **negative:** no negative test |
| `RFC4787-9-2` | The NAT's default configuration SHOULD NOT filter ICMP messages based on their source IP address. (§9) | SHOULD NOT | 9 | **positive:** no positive test. **negative:** no negative test |
| `RFC4787-9-3` | Such ICMP messages SHOULD be rewritten by the NAT (specifically, the IP headers and the ICMP payload) and forwarded to the appropriate internal or external host. (§9) | SHOULD | 9 | **positive:** no positive test. **negative:** no negative test |
| `RFC4787-9-4` | b) It is RECOMMENDED that a NAT support ICMP Destination Unreachable messages. (§9) | RECOMMENDED | 9 | **positive:** no positive test. **negative:** no negative test |
| `RFC4787-4.3-3` | a) For specific destination ports in the well-known port range (ports 0-1023), a NAT MAY have shorter UDP mapping timers that are specific to the IANA-registered application running over that specific destination port. (§4.3) | MAY | 4.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC4787-4.3-4` | b) The value of the NAT UDP mapping timer MAY be configurable. (§4.3) | MAY | 4.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC4787-4.3-6` | a) The NAT mapping Refresh Direction MAY have a "NAT Inbound refresh behavior" of "True". (§4.3) | MAY | 4.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC4787-5-3` | a) The filtering behavior MAY be an option configurable by the administrator of the NAT. (§5) | MAY | 5 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC4787-4.1-1`](#rfc4787-4.1-1) REQ-1: A NAT MUST have an "Endpoint-Independent Mapping" behavior. (§4.1) | {gap}, no test | nf_nat preserves the internal source port only while the translated 5-tuple is unique and otherwise allocates another port for that destination, the masquerade random and fully-random flags ze lowers randomize per flow, and VPP NAT44-ED maps per endpoint; internal/plugins/firewall/nft/lower_linux.go lowerMasquerade |
| [`RFC4787-4.2.1-1`](#rfc4787-4.2.1-1) REQ-3: A NAT MUST NOT have a "Port assignment" behavior of "Port overloading". (§4.2.1) | {gap}, no test | nf_nat checks a candidate translation for collision on the full reply tuple (net/netfilter/nf_nat_core.c nf_nat_used_tuple inverts the tuple and asks nf_conntrack_tuple_taken), so two internal endpoints can be given one external address and port toward different remote endpoints, which is the port overloading Section 4.2.1 describes; internal/plugins/firewall/nft/lower_linux.go::lowerMasquerade and lowerSNAT install no option that keeps an external port to one internal endpoint, and the firewall backend leaf is operator-set, and on the vpp backend internal/plugins/firewall/vpp/nat_linux.go::applyMasquerade (with applySNAT and applyDNAT) programs VPP NAT44-ED instead, whose port assignment no test or source reading has verified |
| [`RFC4787-4.3-1`](#rfc4787-4.3-1) REQ-5: A NAT UDP mapping timer MUST NOT expire in less than two minutes, unless REQ-5a applies. (§4.3) | {gap}, no test | Ze writes a UDP conntrack timeout only when the operator sets `system conntrack timeout udp timeout`, which internal/component/config/system/conntrack.go::addUDPTimeouts writes to net.netfilter.nf_conntrack_udp_timeout from a leaf that accepts 1 to 604800 seconds; with the leaf unset a UDP flow seen in one direction expires after Linux's default of 30 seconds, and an operator value below 120 seconds is not refused; on the vpp backend the NAT44-ED session timeout is unverified |
| [`RFC4787-4.3-2`](#rfc4787-4.3-2) REQ-6: The NAT mapping Refresh Direction MUST have a "NAT Outbound refresh behavior" of "True". (§4.3) | {gap}, no test | on the kernel firewall backend the kernel performs it: internal/plugins/firewall/nft/lower_linux.go::lowerMasquerade (with lowerSNAT and lowerDNAT) installs the NAT rule and Linux nf_conntrack (linux:CONFIG_NF_CONNTRACK) refreshes the entry's timeout on every packet of the flow, outbound included, in nf_conntrack_udp_packet (nf_conntrack_proto_udp.c, nf_ct_refresh_acct); the firewall backend leaf is operator-set, and on the vpp backend internal/plugins/firewall/vpp/nat_linux.go::applyMasquerade (with applySNAT and applyDNAT) programs VPP NAT44-ED instead, whose mapping refresh no test or source reading has verified |
| [`RFC4787-4.4-1`](#rfc4787-4.4-1) REQ-7: A NAT device whose external IP interface can be configured dynamically MUST either (1) automatically ensure that its internal network uses IP addresses that do not conflict with its external network, or (2) be able to translate and forward traffic between all internal nodes and all external nodes whose IP addresses numerically conflict with the internal network. (§4.4) | {gap}, no test | ze neither checks a DHCP- or PPP-learned external address against the internal subnets nor translates traffic to a conflicting external range |
| [`RFC4787-6-1`](#rfc4787-6-1) REQ-9: A NAT MUST support "Hairpinning". (§6) | {gap}, no test | ze generates no hairpin rule, and a packet from an internal host to another internal host's external mapping matches no conntrack reply tuple and is delivered to the NAT itself |
| [`RFC4787-6-2`](#rfc4787-6-2) a) A NAT Hairpinning behavior MUST be "External source IP address and port". (§6) | {gap}, no test | no hairpinning exists (RFC4787-6-1), so there is no hairpin source to translate |
| [`RFC4787-8-1`](#rfc4787-8-1) REQ-11: A NAT MUST have deterministic behavior, i.e., it MUST NOT change the NAT translation (Section 4) or the Filtering (Section 5) Behavior at any point in time, or under any particular conditions. (§8) | {gap}, no test | nf_nat preserves the port when it is free and switches to another port under contention, which changes the mapping behavior under load |
| [`RFC4787-9-1`](#rfc4787-9-1) Receipt of any sort of ICMP message MUST NOT destroy the NAT mapping. (§9) | {gap}, no test | on the kernel firewall backend the kernel performs it: internal/plugins/firewall/nft/lower_linux.go::lowerMasquerade (with lowerSNAT and lowerDNAT) installs the NAT rule and Linux nf_conntrack (linux:CONFIG_NF_CONNTRACK) classifies an ICMP error as RELATED to the entry without deleting it, in icmp_error_message (nf_conntrack_proto_icmp.c); the firewall backend leaf is operator-set, and on the vpp backend internal/plugins/firewall/vpp/nat_linux.go::applyMasquerade (with applySNAT and applyDNAT) programs VPP NAT44-ED instead, whose handling of a received ICMP message no test or source reading has verified |
| [`RFC4787-10-1`](#rfc4787-10-1) REQ-13: If the packet received on an internal IP address has DF=1, the NAT MUST send back an ICMP message "Fragmentation needed and DF set" to the host, as described in [RFC0792]. (§10) | {gap}, no test | on the kernel firewall backend the kernel performs it: internal/component/iface/dispatch.go::SetMTU sets the egress MTU, and the Linux IPv4 forwarding path (ip_forward, linux:CONFIG_INET) answers a packet larger than that MTU with DF=1 with ICMP Fragmentation Needed; the firewall backend leaf is operator-set, and on the vpp backend (internal/plugins/firewall/vpp) VPP forwards the translated packet instead, whose DF=1 handling no test or source reading has verified |
| [`RFC4787-10-2`](#rfc4787-10-2) If the packet has DF=0, the NAT MUST fragment the packet and SHOULD send the fragments in order. (§10) | {gap}, no test | on the kernel firewall backend the kernel performs it: internal/component/iface/dispatch.go::SetMTU sets the egress MTU, and the Linux IPv4 forwarding path (ip_forward, then ip_fragment, linux:CONFIG_INET) fragments a packet larger than that MTU with DF=0 and emits the fragments in order; the firewall backend leaf is operator-set, and on the vpp backend (internal/plugins/firewall/vpp) VPP forwards the translated packet instead, whose DF=0 fragmentation no test or source reading has verified |
| [`RFC4787-11-1`](#rfc4787-11-1) REQ-14: A NAT MUST support receiving in-order and out-of-order fragments, so it MUST have "Received Fragment Out of Order" behavior. (§11) | {gap}, no test | on the kernel firewall backend the kernel performs it: internal/plugins/firewall/nft/lower_linux.go::lowerMasquerade (with lowerSNAT and lowerDNAT) installs the NAT rule and the defragmentation hook it loads, nf_defrag_ipv4 (linux:CONFIG_NF_CONNTRACK selects it), reassembles in ipv4_conntrack_defrag through ip_defrag, whose queue accepts fragments in any order; the firewall backend leaf is operator-set, and on the vpp backend internal/plugins/firewall/vpp/nat_linux.go::applyMasquerade (with applySNAT and applyDNAT) programs VPP NAT44-ED instead, whose fragment handling no test or source reading has verified |
| [`RFC4787-11-2`](#rfc4787-11-2) a) A NAT's out-of-order fragment processing mechanism MUST be designed so that fragmentation-based DoS attacks do not compromise the NAT's ability to process in-order and unfragmented IP packets. (§11) | {gap}, no test | on the kernel firewall backend the kernel performs it: internal/plugins/firewall/nft/lower_linux.go::lowerMasquerade (with lowerSNAT and lowerDNAT) installs the NAT rule and nf_defrag_ipv4 (linux:CONFIG_NF_CONNTRACK selects it) reassembles through ip_defrag, which bounds reassembly memory with ipfrag_high_thresh and expires queues after ipfrag_time, neither of which Ze writes, while unfragmented packets bypass reassembly; the firewall backend leaf is operator-set, and on the vpp backend internal/plugins/firewall/vpp/nat_linux.go::applyMasquerade (with applySNAT and applyDNAT) programs VPP NAT44-ED instead, whose fragment handling under a fragmentation attack no test or source reading has verified |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC4787-4.1-1`](#rfc4787-4.1-1)

REQ-1: A NAT MUST have an "Endpoint-Independent Mapping" behavior. (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC4787-4.1-1, so there is no linked test.

### [`RFC4787-4.2.1-1`](#rfc4787-4.2.1-1)

REQ-3: A NAT MUST NOT have a "Port assignment" behavior of "Port overloading". (§4.2.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC4787-4.2.1-1, so there is no linked test.

### [`RFC4787-4.3-1`](#rfc4787-4.3-1)

REQ-5: A NAT UDP mapping timer MUST NOT expire in less than two minutes, unless REQ-5a applies. (§4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC4787-4.3-1, so there is no linked test.

### [`RFC4787-4.3-2`](#rfc4787-4.3-2)

REQ-6: The NAT mapping Refresh Direction MUST have a "NAT Outbound refresh behavior" of "True". (§4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC4787-4.3-2, so there is no linked test.

### [`RFC4787-4.4-1`](#rfc4787-4.4-1)

REQ-7: A NAT device whose external IP interface can be configured dynamically MUST either (1) automatically ensure that its internal network uses IP addresses that do not conflict with its external network, or (2) be able to translate and forward traffic between all internal nodes and all external nodes whose IP addresses numerically conflict with the internal network. (§4.4)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC4787-4.4-1, so there is no linked test.

### [`RFC4787-6-1`](#rfc4787-6-1)

REQ-9: A NAT MUST support "Hairpinning". (§6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC4787-6-1, so there is no linked test.

### [`RFC4787-6-2`](#rfc4787-6-2)

a) A NAT Hairpinning behavior MUST be "External source IP address and port". (§6)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC4787-6-2, so there is no linked test.

### [`RFC4787-8-1`](#rfc4787-8-1)

REQ-11: A NAT MUST have deterministic behavior, i.e., it MUST NOT change the NAT translation (Section 4) or the Filtering (Section 5) Behavior at any point in time, or under any particular conditions. (§8)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC4787-8-1, so there is no linked test.

### [`RFC4787-9-1`](#rfc4787-9-1)

Receipt of any sort of ICMP message MUST NOT destroy the NAT mapping. (§9)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC4787-9-1, so there is no linked test.

### [`RFC4787-10-1`](#rfc4787-10-1)

REQ-13: If the packet received on an internal IP address has DF=1, the NAT MUST send back an ICMP message "Fragmentation needed and DF set" to the host, as described in [RFC0792]. (§10)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC4787-10-1, so there is no linked test.

### [`RFC4787-10-2`](#rfc4787-10-2)

If the packet has DF=0, the NAT MUST fragment the packet and SHOULD send the fragments in order. (§10)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC4787-10-2, so there is no linked test.

### [`RFC4787-11-1`](#rfc4787-11-1)

REQ-14: A NAT MUST support receiving in-order and out-of-order fragments, so it MUST have "Received Fragment Out of Order" behavior. (§11)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC4787-11-1, so there is no linked test.

### [`RFC4787-11-2`](#rfc4787-11-2)

a) A NAT's out-of-order fragment processing mechanism MUST be designed so that fragmentation-based DoS attacks do not compromise the NAT's ability to process in-order and unfragmented IP packets. (§11)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC4787-11-2, so there is no linked test.

### [`RFC4787-7-1`](#rfc4787-7-1)

To eliminate interference with UNSAF NAT traversal mechanisms and allow integrity protection of UDP communications, NAT ALGs for UDP-based protocols SHOULD be turned off. (§7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestConntrackHelperNotAssignedWhenUnlisted`](https://github.com/ze-software/ze/blob/main/internal/plugins/firewall/nft/rfc4787_conntrack_helpers_integration_linux_test.go#L160) | unit/verify | mutant, verified |

### [`RFC4787-7-2`](#rfc4787-7-2)

a) If a NAT includes ALGs, it is RECOMMENDED that the NAT allow the NAT administrator to enable or disable each ALG separately. (§7)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestConntrackHelperNotAssignedWhenUnlisted`](https://github.com/ze-software/ze/blob/main/internal/plugins/firewall/nft/rfc4787_conntrack_helpers_integration_linux_test.go#L161) | unit/verify | mutant, verified |

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-10-26 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc4787.txt |
| Source fingerprint | 5c0457a05afefb2c |
| Record | standards/rfc/extraction/rfc4787.json |
| Mapped sentences | 13 |
| Declined as scope | 15 |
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
| `4.1` | not stated | 1 | reviewed | not stated |
| `4.2` | not stated | 0 | reviewed | not stated |
| `4.2.1` | not stated | 1 | reviewed | not stated |
| `4.2.2` | not stated | 0 | reviewed | not stated |
| `4.2.3` | not stated | 0 | reviewed | not stated |
| `4.3` | not stated | 2 | reviewed | not stated |
| `4.4` | not stated | 1 | reviewed | not stated |
| `5` | not stated | 0 | reviewed | not stated |
| `6` | not stated | 2 | reviewed | not stated |
| `7` | not stated | 0 | reviewed | not stated |
| `8` | not stated | 1 | reviewed | not stated |
| `9` | not stated | 2 | reviewed | not stated |
| `10` | not stated | 2 | reviewed | not stated |
| `11` | not stated | 2 | reviewed | not stated |
| `12` | not stated | 14 | reviewed | not stated |
| `13` | not stated | 0 | reviewed | not stated |
| `14` | not stated | 0 | reviewed | not stated |
| `15` | not stated | 0 | reviewed | not stated |
| `16` | not stated | 0 | reviewed | not stated |
| `16.1` | not stated | 0 | reviewed | not stated |
| `16.2` | not stated | 0 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `9:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | REQ-12 restates the sentence two lines above it in the same section, which RFC4787-9-1 carries. | REQ-12: Receipt of any sort of ICMP message MUST NOT terminate the NAT mapping. |
| `12:1` | `not-a-requirement` (never bound Ze): the sentence states a fact or describes another document, and directs no implementation | Section 12 opens by defining what 'compliant with this specification' means; the MUST names the set of requirements and imposes none of its own. | A NAT that supports all the mandatory requirements of this specification (i.e., the "MUST"), is "compliant with this specification". |
| `12:2` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 12 summary repeats REQ-1 of Section 4.1. | REQ-1: A NAT MUST have an "Endpoint-Independent Mapping" behavior. |
| `12:3` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 12 summary repeats REQ-3 of Section 4.2.1. | REQ-3: A NAT MUST NOT have a "Port assignment" behavior of "Port overloading". |
| `12:4` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 12 summary repeats REQ-5 of Section 4.3. | REQ-5: A NAT UDP mapping timer MUST NOT expire in less than two minutes, unless REQ-5a applies. |
| `12:5` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 12 summary repeats REQ-6 of Section 4.3. | REQ-6: The NAT mapping Refresh Direction MUST have a "NAT Outbound refresh behavior" of "True". |
| `12:6` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 12 summary repeats REQ-7 of Section 4.4. | REQ-7 A NAT device whose external IP interface can be configured dynamically MUST either (1) Automatically ensure that its internal network uses IP addresses that do not conflict with its external network, or (2) Be able to translate and forward traffic between all internal nodes and all external nodes whose IP addresses numerically conflict with the internal network. |
| `12:7` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 12 summary repeats REQ-9 of Section 6. | REQ-9: A NAT MUST support "Hairpinning". |
| `12:8` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 12 summary repeats REQ-9a of Section 6. | a) A NAT Hairpinning behavior MUST be "External source IP address and port". |
| `12:9` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 12 summary repeats REQ-11 of Section 8. | REQ-11: A NAT MUST have deterministic behavior, i.e., it MUST NOT change the NAT translation (Section 4) or the Filtering (Section 5) Behavior at any point in time, or under any particular conditions. |
| `12:10` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 12 summary repeats REQ-12 of Section 9. | REQ-12: Receipt of any sort of ICMP message MUST NOT terminate the NAT mapping. |
| `12:11` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 12 summary repeats REQ-13 of Section 10. | REQ-13 If the packet received on an internal IP address has DF=1, the NAT MUST send back an ICMP message "Fragmentation needed and DF set" to the host, as described in [RFC0792]. |
| `12:12` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 12 summary repeats REQ-13a of Section 10. | a) If the packet has DF=0, the NAT MUST fragment the packet and SHOULD send the fragments in order. |
| `12:13` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 12 summary repeats REQ-14 of Section 11. | REQ-14: A NAT MUST support receiving in-order and out-of-order fragments, so it MUST have "Received Fragment Out of Order" behavior. |
| `12:14` | `duplicate-of` (never bound Ze): the same obligation is already captured under another requirement id | Section 12 summary repeats REQ-14a of Section 11. | a) A NAT's out-of-order fragment processing mechanism MUST be designed so that fragmentation-based DoS attacks do not compromise the NAT's ability to process in-order and unfragmented IP packets. |

## Superseded

No document obsoletes RFC 4787, so its obligations are stated where they were written.
