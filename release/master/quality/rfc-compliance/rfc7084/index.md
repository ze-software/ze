# RFC 7084 - Basic Requirements for IPv6 Customer Edge Routers

IPv6 customer edge router. Every requirement listed for RFC 7084, the tests linked to it, and their recorded reviews. This summary is included in the automatic compliance check, ./le rfc check.

## Overview

### Positive

what Ze has

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Tested both ways | 5 | of 41 mandatory requirements | a positive test checks that Ze does what the requirement demands and a negative one checks that it refuses what the requirement forbids |
| One polarity plus reason | 14 | of 41 mandatory requirements | the requirement admits no counter-case, so one polarity plus a recorded reason supplies the complete test coverage required |
| One polarity, unexcused | 0 | of 41 mandatory requirements | one direction is tested, the other is neither tested nor excused, and nothing states which |
| Tests shown to detect a fault | 30 | 30 of 35 tests linked to requirements, 5 with no fault record, 0 with a recorded reason for having no fault test and 0 with outdated fault tests | each test was observed to fail when the code it checks was deliberately broken. The test and its stated claim are checked against the saved record for changes (changing the implementation code alone does not invalidate the record); the deliberate fault is not run again. A requirement Ze's own code performs counts as Ze verified once at least one linked test covering it has a current fault-detection record (while the compliance gate still requires both positive and negative tests unless annotated), unless the Linux kernel or a library Ze uses performs the behavior |

### Negative

what Ze owes

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Partial test coverage | 2 | of 41 mandatory requirements | scoped tests exist; the remaining obligation is unmet or unverified, with zero whole-requirement credit |
| Declared gap or no test | 15 | of 41 mandatory requirements | the requirements the summary declares a gap for, which say what Ze does not do yet, plus the ones no test carries and no annotation excuses. The at-a-glance table lists them apart: declared gaps (at every level), and mandatory requirements with no test and no annotation |
| Audit verdicts | 1 | of 41 mandatory requirements reviewed | 1 weak, wrong or unimplemented, 1 no longer current. Each is named below under its own requirement id |

### Neutral

measures that are neither good news nor bad

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Out of scope | 0 | of 41 mandatory requirements | an obligation that does not bind Ze, counted once its evidence passes. A {not-applicable} annotation says it never bound; a {feature-declined} annotation says its condition is an optional feature Ze does not offer, and quotes the RFC sentence that makes it optional. An annotation whose evidence fails is not counted here: the figures count it as exclusion unchecked. This classification records applicability and forms part of the total accounted for by the cards on this page |
| Not applicable | 0 | of 41 mandatory requirements | a {not-applicable} annotation says the obligation does not bind Ze. No test is owed only once its evidence passes; one whose evidence fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Met below Ze | 5 | of 41 mandatory requirements | a {lower-layer} annotation says a layer under Ze performs the behavior, on state Ze installs into that layer, and names the producer that installs it. The obligation binds Ze and stays in the MUST bar, outside Ze verified. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. |
| Optional feature declined | 0 | of 41 mandatory requirements | a {feature-declined} annotation says the obligation is conditional on a feature the RFC makes optional and Ze does not offer, and it quotes the sentence that makes it optional. The condition is false, so nothing is owed once that quote passes its evidence check; one whose quote fails stays owed, and the figures count it as exclusion unchecked. It remains in the total that these cards add up to |
| Linux cannot do this | 0 | of 41 mandatory requirements | Linux cannot provide the primitive this requirement needs. The obligation still binds Ze and stays unmet, but as a limit of the kernel, not of Ze's code: once its limit entry is verified, the row is not owed (OS blocked) and is left out of the MUST bar; one whose entry fails stays owed, and the figures count it as not built. It remains in the total that these cards add up to and earns no test verification credit |

### Totals

what the cards above are counted against

| Measure | Value | Count | What it means |
|---|---:|---|---|
| Mandatory requirements (MUST level) | 41 | of 68 requirements this summary lists, at all levels | The RFC's MUST, MUST NOT, SHALL, SHALL NOT and REQUIRED requirements included in the automatic checks: the compliance check (./le rfc check) holds Ze to each of them. This is the total being assessed; the counts above show the recorded status of those requirements. |

The 9 counts marked as a part above are the whole of the 41 mandatory requirements: they add up to 41. Tests shown to detect a fault counts individual tests rather than requirements, so its count is separate.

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
| Public row | IPv6 customer edge router |
| Automatic checks | Included |
| Requirements | 68 |
| Mandatory requirements (MUST level) | 41 |
| Not applicable, so out of scope | 0 |
| Declared gaps | 16 |
| Declared gaps a test demonstrates | 1 |
| Mandatory requirements with no test and no annotation | 0 |
| Nightly-only evidence | 0 |
| Test tags | 35 |
| Tests linked to requirements | 35 |
| Recorded audit verdicts | 1 |
| Fault test records | 30 |
| Summary | `standards/rfc/short/rfc7084.md` |
| Requirement table | `standards/rfc/requirements/rfc7084.md` |
| RFC text | `standards/rfc/full/rfc7084.txt` |

## Automatic checks

Included in automatic checks: Ze plays the IPv6 CE router of the fttx-edge use case: a DHCPv6 client that requests addresses and delegated prefixes on the WAN unit (internal/plugins/iface/dhcp), SLAAC and router discovery on the WAN through the kernel sysctls Ze writes (internal/component/iface/config_sysctl.go), and Router Advertisements on the LAN (internal/plugins/iface/ra, internal/core/ndp/ra.go). Walked site by site on 2026-10-26 (standards/rfc/extraction/rfc7084.json). Every MUST is classified: the Ethernet, Router Solicitation, L flag and weak host rows the Linux IPv6 stack performs are lower-layer; the two ICMPv6 rows are gaps, the point-to-point link row (4.1-2) because Linux forwards such a packet back onto the link, and the row on RFC 4443 as a whole (4.1-1) because that rule is one of its MUSTs; WAA-3 and L-1 roll up to rfc9915 and rfc4861; the CE glue between WAN provisioning and LAN advertisement (delegated prefix to LAN /64, Route Information Option, Router Lifetime tied to WAN state and prefixes, RA M/O flags starting DHCPv6, Reconfigure Accept, LAN DHCPv6 server, DNSSL, renumbering, ULA border filtering, IPv6 over PPP on the PPPoE client) is recorded as gaps; the remaining rows are Ze's and carry tagged tests with recorded discrimination. The 6rd and DS-Lite requirements are conditional on features this RFC makes SHOULD-level and Ze does not offer, and are excluded as feature-out-of-scope.

## Published support status

**Area:** IPv6 customer edge router

**Test verification:** 24 of 41 MUST proven

**Evidence:** unit 19, os 5

**Unmet:** RFC7084-4.1-1, RFC7084-4.1-2, RFC7084-4.1-3, RFC7084-4.2-14, RFC7084-4.2-15, RFC7084-4.2-16, RFC7084-4.2-20, RFC7084-4.2-22, RFC7084-4.2-9, RFC7084-4.3-10, RFC7084-4.3-11, RFC7084-4.3-12, RFC7084-4.3-14, RFC7084-4.3-19, RFC7084-4.3-2, RFC7084-4.3-3, RFC7084-4.3-5, RFC7084-4.3-6


## Coverage

| Bucket | Count | What it counts |
|---|---|---|
| Positive and negative tests | 5 | one part of the mandatory requirements |
| Annotated (including scoped evidence) | 36 | one part of the mandatory requirements |
| Only a positive or negative test | 0 | one part of the mandatory requirements |
| No test and no annotation | 0 | one part of the mandatory requirements |
| Partial test coverage (subset of annotated; zero whole-requirement credit) | 2 | also counted in one of the groups above |
| Evidence that runs nightly only | 0 | also counted in one of the groups above |
| Derived from other rows | 2 | excluded from the total: each summarizes the status of other requirements, which are already counted above |
| **Mandatory requirements (MUST level)** | **41** | every mandatory requirement appears in exactly one group above |

**Positive and negative tests (5):** [`RFC7084-4.1-4`](#rfc7084-4.1-4), [`RFC7084-4.1-5`](#rfc7084-4.1-5), [`RFC7084-4.2-10`](#rfc7084-4.2-10), [`RFC7084-4.3-7`](#rfc7084-4.3-7), [`RFC7084-4.3-13`](#rfc7084-4.3-13)

**Annotated (including scoped evidence) (36):** [`RFC7084-4.1-1`](#rfc7084-4.1-1), [`RFC7084-4.1-2`](#rfc7084-4.1-2), [`RFC7084-4.1-3`](#rfc7084-4.1-3), [`RFC7084-4.2-1`](#rfc7084-4.2-1), [`RFC7084-4.2-2`](#rfc7084-4.2-2), [`RFC7084-4.2-3`](#rfc7084-4.2-3), [`RFC7084-4.2-4`](#rfc7084-4.2-4), [`RFC7084-4.2-5`](#rfc7084-4.2-5), [`RFC7084-4.2-6`](#rfc7084-4.2-6), [`RFC7084-4.2-7`](#rfc7084-4.2-7), [`RFC7084-4.2-8`](#rfc7084-4.2-8), [`RFC7084-4.2-9`](#rfc7084-4.2-9), [`RFC7084-4.2-11`](#rfc7084-4.2-11), [`RFC7084-4.2-12`](#rfc7084-4.2-12), [`RFC7084-4.2-14`](#rfc7084-4.2-14), [`RFC7084-4.2-15`](#rfc7084-4.2-15), [`RFC7084-4.2-16`](#rfc7084-4.2-16), [`RFC7084-4.2-17`](#rfc7084-4.2-17), [`RFC7084-4.2-18`](#rfc7084-4.2-18), [`RFC7084-4.2-19`](#rfc7084-4.2-19), [`RFC7084-4.2-20`](#rfc7084-4.2-20), [`RFC7084-4.2-21`](#rfc7084-4.2-21), [`RFC7084-4.2-22`](#rfc7084-4.2-22), [`RFC7084-4.2-23`](#rfc7084-4.2-23), [`RFC7084-4.2-24`](#rfc7084-4.2-24), [`RFC7084-4.3-1`](#rfc7084-4.3-1), [`RFC7084-4.3-2`](#rfc7084-4.3-2), [`RFC7084-4.3-3`](#rfc7084-4.3-3), [`RFC7084-4.3-5`](#rfc7084-4.3-5), [`RFC7084-4.3-6`](#rfc7084-4.3-6), [`RFC7084-4.3-8`](#rfc7084-4.3-8), [`RFC7084-4.3-9`](#rfc7084-4.3-9), [`RFC7084-4.3-10`](#rfc7084-4.3-10), [`RFC7084-4.3-11`](#rfc7084-4.3-11), [`RFC7084-4.3-12`](#rfc7084-4.3-12), [`RFC7084-4.3-14`](#rfc7084-4.3-14)

**Partial test coverage (subset of annotated; zero whole-requirement credit) (2):** [`RFC7084-4.3-5`](#rfc7084-4.3-5), [`RFC7084-4.3-6`](#rfc7084-4.3-6)

**Derived from other rows (2):** [`RFC7084-4.2-13`](#rfc7084-4.2-13), [`RFC7084-4.3-4`](#rfc7084-4.3-4)

## Figures

- **MUST bar**: Ze verified 19, OS verified 5, Not built 17
- **Overview bar**: Ze MUST verified 19, OS verified 5, Not assessed 24, Not built 18

| Figure | Rows |
|---|---|
| RFCs | 1 |
| Requirements not reviewed | 0 |
| Mandatory requirements complete | not complete |
| MUST rows | 41 |
| MUST rows kept (the MUST bar) | 41 |
| Ze verified | 19 |
| OS verified | 5 |
| Tests awaiting verification | 0 |
| OS testing gap | 0 |
| Exclusion unchecked | 0 |
| Not assessed | 0 |
| Not built | 17 |
| MUST rows not owed | 0 |
| MUST not owed: feature-declined | 0 |
| MUST not owed: linux-limit | 0 |
| MUST not owed: not-applicable | 0 |
| SHOULD / MAY rows | 25 |
| SHOULD verified | 0 |
| SHOULD OS verified | 0 |
| SHOULD OS testing gap | 0 |
| SHOULD not owed | 0 |
| SHOULD not owed: feature-declined | 0 |
| SHOULD not owed: linux-limit | 0 |
| SHOULD not owed: not-applicable | 0 |
| SHOULD tests awaiting verification | 0 |
| SHOULD exclusion unchecked | 0 |
| SHOULD not assessed | 24 |
| SHOULD not built | 1 |

The MUST bar shows mandatory requirements (MUST, MUST NOT, REQUIRED, SHALL and SHALL NOT) that Ze and its operating system must meet. It includes only RFCs whose requirement lists have been checked against the original text. Ze verified means a test has been shown to fail when the required behavior is deliberately broken. When the Linux kernel or a library Ze uses performs the required behavior, the requirement is OS verified once a test sees that behavior happen with the settings Ze installs. That test does not have to detect a deliberate fault, because the behavior is not in Ze's own code. Until there is such a test, the requirement is an OS testing gap. Tests awaiting verification counts requirements on Ze's own code that a tagged test covers, that no deliberate fault has yet been shown to break and that nothing records as unmet. Exclusion unchecked counts requirements claimed not to apply to Ze whose evidence is still to be checked. Not assessed counts requirements no tagged test covers and that nothing records as unmet, so nothing yet says whether Ze meets them. Not built counts requirements the RFC summary or a test review says Ze does not meet, in full or in part. The overview bar adds optional requirements (MAY, NOT RECOMMENDED, OPTIONAL, RECOMMENDED, SHOULD and SHOULD NOT) and requirements that do not apply to Ze. An RFC marked requirements not reviewed is excluded from these figures because its requirement list has not been checked against the original text. Counts are loaded from the RFC data files.

Source: [data/rfc/rfc7084.json](../../../../../data/rfc/rfc7084.json).

## Requirements

| Requirement | Text | Level | Section | Tests |
|---|---|---|---|---|
| `RFC7084-4.1-1` | G-2: The IPv6 CE router MUST implement ICMPv6 according to [RFC4443]. (§4.1) | MUST | 4.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the row asks for all of RFC 4443, and one of its MUSTs is unmet, the point-to-point link rule of Section 3.1 that RFC7084-4.1-2 records; plan/post-release/features/spec-iface-ipv6-expired-source-and-p2p-return.md owns that work. The rest is Linux's (net/ipv6/icmp.c, with the datagram ping socket in net/ipv6/ping.c), from the addresses internal/plugins/iface/netlink/manage_linux.go::AddAddress installs, and internal/core/probe/socket_linux.go::listenDatagramICMP sends Ze's echo requests through that ping socket. TestRFC7084RouterImplementsICMPv6 (internal/component/iface/rfc7084_wan_kernel_integration_linux_test.go) shows part of it on Ze's kernel: the echo reply, Destination Unreachable with codes 0 and 4, Packet Too Big, Time Exceeded code 0 and Parameter Problem code 1. It carries no requirement tag, because it does not show the row met. The Router and Neighbor Advertisements Ze builds itself are judged by the RFC 4861 rows |
| `RFC7084-4.1-2` | In particular, point-to-point links MUST be handled as described in Section 3.1 of [RFC4443]. (§4.1) | MUST | 4.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** a packet that arrives on a point-to-point link for another address of the subnet of that link is forwarded back onto it, where Section 3.1 of RFC 4443 says it MUST NOT be and answers it with Destination Unreachable code 3; ip6_forward (net/ipv6/ip6_output.c) never asks whether the link is point-to-point (docs/architecture/linux-limitations.md, LL-IPV6-POINT-TO-POINT-RETURN); internal/plugins/iface/netlink/manage_linux.go::AddAddress installs the address that assigns the subnet to the link and nothing refuses the packet; Ze would have to install a forward rule on each such link that refuses a packet from the link to its own subnet with that code, owned by plan/post-release/features/spec-iface-ipv6-expired-source-and-p2p-return.md |
| `RFC7084-4.1-3` | G-3: The IPv6 CE router MUST NOT forward any IPv6 traffic between its LAN interface(s) and its WAN interface until the router has successfully completed the IPv6 address and the delegated prefix acquisition process. (§4.1) | MUST NOT | 4.1 | **positive:** no positive test. **negative:** no negative test. **{gap}:** IPv6 forwarding follows the operator's forwarding leaf alone and is never held off until the DHCPv6 address and delegated prefix are acquired; internal/component/iface/config_sysctl.go::applySysctl |
| `RFC7084-4.1-4` | G-4: By default, an IPv6 CE router that has no default router(s) on its WAN interface MUST NOT advertise itself as an IPv6 default router on its LAN interfaces. (§4.1) | MUST NOT | 4.1 | **positive:** `unit/verify` [`TestRFC7084RouterLifetimeMatrix`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/ra/rfc7084_router_lifetime_test.go#L72). **negative:** `unit/verify` [`TestRFC7084RouterLifetimeMatrix`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/ra/rfc7084_router_lifetime_test.go#L74) |
| `RFC7084-4.1-5` | G-5: By default, if the IPv6 CE router is an advertising router and loses its IPv6 default router(s) and/or detects loss of connectivity on the WAN interface, it MUST explicitly invalidate itself as an IPv6 default router on each of its advertising interfaces by immediately transmitting one or more Router Advertisement messages with the "Router Lifetime" field set to zero [RFC4861]. (§4.1) | MUST | 4.1 | **positive:** `unit/verify` [`TestRFC7084G5ImmediateZeroLifetime`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/ra/rfc7084_router_lifetime_test.go#L173). **negative:** `unit/verify` [`TestRFC7084G5ImmediateZeroLifetime`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/ra/rfc7084_router_lifetime_test.go#L176) |
| `RFC7084-4.2-1` | W-1: When the router is attached to the WAN interface link, it MUST act as an IPv6 host for the purposes of stateless [RFC4862] or stateful [RFC3315] interface address assignment. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC7084WANUnitTurnsOnSLAAC`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_ce_router_test.go#L29). **negative:** no negative test. **{single-polarity}:** the row asks for a capability, host address assignment on the WAN, and no input exists under which a conforming router declines it, so only its presence can be asserted |
| `RFC7084-4.2-2` | W-2: The IPv6 CE router MUST generate a link-local address and finish Duplicate Address Detection according to [RFC4862] prior to sending any Router Solicitations on the interface. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC7084SolicitsAfterDuplicateAddressDetection`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_wan_kernel_integration_linux_test.go#L135). **negative:** no negative test. **{lower-layer}:** Linux IPv6 address configuration (net/ipv6/addrconf.c, which sends the first Router Solicitation from addrconf_dad_completed once the link-local address has passed Duplicate Address Detection, sourced from that address), linux:CONFIG_IPV6; internal/component/iface/config_sysctl.go::applySysctl writes the accept_ra and autoconf values that decide whether solicitations are sent at all, and no value Ze writes decides their timing or source address |
| `RFC7084-4.2-3` | The source address used in the subsequent Router Solicitation MUST be the link-local address on the WAN interface. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC7084SolicitsAfterDuplicateAddressDetection`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_wan_kernel_integration_linux_test.go#L136). **negative:** no negative test. **{lower-layer}:** Linux IPv6 address configuration (net/ipv6/addrconf.c, which sends the first Router Solicitation from addrconf_dad_completed once the link-local address has passed Duplicate Address Detection, sourced from that address), linux:CONFIG_IPV6; internal/component/iface/config_sysctl.go::applySysctl writes the accept_ra and autoconf values that decide whether solicitations are sent at all, and no value Ze writes decides their timing or source address |
| `RFC7084-4.2-4` | W-3: Absent other routing information, the IPv6 CE router MUST use Router Discovery as specified in [RFC4861] to discover a default router(s) and install a default route(s) in its routing table with the discovered router's address as the next hop. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC7084DiscoveredRouterBecomesTheDefaultRoute`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_ce_router_test.go#L89). **negative:** no negative test. **{single-polarity}:** the row asks the router to install a default route from a discovered router, and no input exists under which a conforming router must refuse one |
| `RFC7084-4.2-5` | W-4: The router MUST act as a requesting router for the purposes of DHCPv6 prefix delegation ([RFC3633]). (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC7084RequestingRouterSolicitsIAPD`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc7084_dhcp_v6_ce_linux_test.go#L32). **negative:** no negative test. **{single-polarity}:** the row asks for a capability, acting as a requesting router, and no input exists under which a conforming router declines it |
| `RFC7084-4.2-6` | W-5: The IPv6 CE router MUST use a persistent DHCP Unique Identifier (DUID) for DHCPv6 messages. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestDHCPv6DefaultDUIDStable`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc9915_dhcp_v6_lease_linux_test.go#L622). **negative:** no negative test. **{single-polarity}:** the row asks for a persistent DUID, which only its use across messages and restarts can show |
| `RFC7084-4.2-7` | The DUID MUST NOT change between network-interface resets or IPv6 CE router reboots. (§4.2) | MUST NOT | 4.2 | **positive:** no positive test. **negative:** `unit/verify` [`TestDHCPv6DefaultDUIDStable`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc9915_dhcp_v6_lease_linux_test.go#L623). **{single-polarity}:** the row forbids a DUID change, which only the absence of a change across a restart can show |
| `RFC7084-4.2-8` | WLL-1: If the WAN interface supports Ethernet encapsulation, then the IPv6 CE router MUST support IPv6 over Ethernet [RFC2464]. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC7084IPv6OverEthernet`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_wan_kernel_integration_linux_test.go#L165). **negative:** no negative test. **{lower-layer}:** Linux IPv6 over Ethernet (net/ipv6 with the Ethernet interface identifier in net/ipv6/addrconf.c and address resolution in net/ipv6/ndisc.c), linux:CONFIG_IPV6; internal/plugins/iface/netlink/manage_linux.go::AddAddress installs the IPv6 addresses of the Ethernet interface, and Ze writes no frame and no value the encapsulation reads |
| `RFC7084-4.2-9` | WLL-2: If the WAN interface supports PPP encapsulation, the IPv6 CE router MUST support IPv6 over PPP [RFC5072]. (§4.2) | MUST | 4.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the PPPoE client runs IPV6CP beside IPCP (internal/component/l2tp/pppoeclient/ipv6cp_client.go clientIPv6CP, attached by dialer.go Dial through connectedSession.enableIPv6CP) and passes IPv6 on the unit once it opens, but its RFC 5072 support is not complete: RFC5072-4.1-8, RFC5072-4.1-10 and RFC5072-4.1-11 are open gaps and RFC5072-2-2 is untested, and no test tagged with this row proves IPv6 carried over the PPP WAN interface |
| `RFC7084-4.2-10` | WLL-3: If the WAN interface supports PPP encapsulation, in a dual- stack environment with IPCP and IPV6CP running over one PPP logical channel, the Network Control Protocols (NCPs) MUST be treated as independent of each other and start and terminate independently. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC7084WLL3IPCPIndependence`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc7084_ncp_independence_test.go#L216). **positive:** `unit/verify` [`TestRFC7084WLL3NCPIndependence`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc7084_ncp_independence_test.go#L62). **negative:** `unit/verify` [`TestRFC7084WLL3IPCPIndependence`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc7084_ncp_independence_test.go#L221) |
| `RFC7084-4.2-11` | WAA-1: The IPv6 CE router MUST support Stateless Address Autoconfiguration (SLAAC) [RFC4862]. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC7084WANUnitTurnsOnSLAAC`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_ce_router_test.go#L28). **negative:** no negative test. **{single-polarity}:** the row asks for SLAAC support, and no input exists under which a conforming router declines it |
| `RFC7084-4.2-12` | WAA-2: The IPv6 CE router MUST follow the recommendations in Section 4 of [RFC5942], and in particular the handling of the L flag in the Router Advertisement Prefix Information option. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC7084OnLinkOnlyFromLFlag`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_wan_kernel_integration_linux_test.go#L200). **negative:** no negative test. **{lower-layer}:** Linux IPv6 address configuration (net/ipv6/addrconf.c addrconf_prefix_rcv installs an on-link prefix route only for a Prefix Information option whose L flag is set, and forms an address from the A flag independently of it), linux:CONFIG_IPV6; internal/component/iface/config_sysctl.go::applySysctl writes the autoconf and accept_ra values, and no value Ze writes decides how the L flag is read |
| `RFC7084-4.2-13` | WAA-3: The IPv6 CE router MUST support DHCPv6 [RFC3315] client behavior. (§4.2) | MUST | 4.2 | **positive:** no positive test. **negative:** no negative test. **{rollup}:** rfc9915; WAA-3 asks for the DHCPv6 client behaviour of RFC 3315, which RFC 9915 now states, and asserts nothing of its own. **derived:** gap: RFC9915-10-1 is annotated {gap} |
| `RFC7084-4.2-14` | WAA-4: The IPv6 CE router MUST be able to support the following DHCPv6 options: Identity Association for Non-temporary Address (IA_NA), Reconfigure Accept [RFC3315], and DNS_SERVERS [RFC3646]. (§4.2) | MUST | 4.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the client sends IA_NA and asks for DNS_SERVERS (option 23), but never sends Reconfigure Accept and handles no Reconfigure message; internal/plugins/iface/dhcp/dhcp_v6_exchange_linux.go v6Worker.buildSolicit and requestOptions |
| `RFC7084-4.2-15` | WAA-6: If the IPv6 CE router receives a Router Advertisement message (described in [RFC4861]) with the M flag set to 1, the IPv6 CE router MUST do DHCPv6 address assignment (request an IA_NA option). (§4.2) | MUST | 4.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the DHCPv6 client starts from the dhcpv6 enabled leaf and never reads the M flag of a received Router Advertisement; internal/plugins/iface/dhcp/dhcp_v6_linux.go DHCPClient.runV6 |
| `RFC7084-4.2-16` | WAA-7: If the IPv6 CE router does not acquire a global IPv6 address(es) from either SLAAC or DHCPv6, then it MUST create a global IPv6 address(es) from its delegated prefix(es) and configure those on one of its internal virtual network interfaces, unless configured to require a global IPv6 address on the WAN interface. (§4.2) | MUST | 4.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** no global address is formed from a delegated prefix on any interface; internal/plugins/iface/dhcp/dhcp_v6_linux.go v6Worker.effect publishes each delegated prefix as a lease event on the WAN unit and nothing consumes it to address an interface |
| `RFC7084-4.2-17` | WAA-8: The CE router MUST support the SOL_MAX_RT option [RFC7083] and request the SOL_MAX_RT option in an Option Request Option (ORO). (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC7084SolMaxRTRequestedAndHonoured`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc7084_dhcp_v6_ce_linux_test.go#L55). **negative:** no negative test. **{single-polarity}:** the row asks for SOL_MAX_RT support and its request in the ORO, and no input exists under which a conforming client omits them |
| `RFC7084-4.2-18` | WAA-9: As a router, the IPv6 CE router MUST follow the weak host (Weak End System) model [RFC1122]. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC7084WeakHostModel`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_wan_kernel_integration_linux_test.go#L225). **negative:** no negative test. **{lower-layer}:** Linux IPv6 source address selection (net/ipv6/addrconf.c ipv6_dev_get_saddr, which takes a source address from another interface when the outgoing one has none of suitable scope), linux:CONFIG_IPV6; internal/plugins/iface/netlink/manage_linux.go::AddAddress installs the addresses it chooses from, and Ze sets no source selection policy |
| `RFC7084-4.2-19` | WPD-1: The IPv6 CE router MUST support DHCPv6 prefix delegation requesting router behavior as specified in [RFC3633] (Identity Association for Prefix Delegation (IA_PD) option). (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC7084RequestingRouterSolicitsIAPD`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc7084_dhcp_v6_ce_linux_test.go#L33). **negative:** no negative test. **{single-polarity}:** the row asks for IA_PD requesting router behaviour, and no input exists under which a conforming router declines it |
| `RFC7084-4.2-20` | If so, it MUST ask for a prefix large enough to assign one /64 for each of its interfaces, rounded up to the nearest nibble, and SHOULD be configurable to ask for more. (§4.2) | MUST | 4.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the prefix hint is the operator's pd length (48 to 64) sent unchanged, never derived from the number of interfaces and rounded up to a nibble; internal/plugins/iface/dhcp/dhcp_v6_exchange_linux.go v6Worker.emptyIAPD |
| `RFC7084-4.2-21` | WPD-3: The IPv6 CE router MUST be prepared to accept a delegated prefix size different from what is given in the hint. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC7084DelegatedPrefixOtherThanHintWithoutAddresses`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc7084_dhcp_v6_ce_linux_test.go#L73). **negative:** no negative test. **{single-polarity}:** the row asks the router to accept a delegated prefix of any length, and no length exists that a conforming router refuses on that ground |
| `RFC7084-4.2-22` | WPD-4: By default, the IPv6 CE router MUST initiate DHCPv6 prefix delegation when either the M or O flags are set to 1 in a received Router Advertisement (RA) message. (§4.2) | MUST | 4.2 | **positive:** no positive test. **negative:** no negative test. **{gap}:** prefix delegation starts from the configured pd container, never from the M or O flag of a received Router Advertisement; internal/plugins/iface/dhcp/dhcp_v6_exchange_linux.go v6Worker.emptyIAPD |
| `RFC7084-4.2-23` | WPD-6: If the IPv6 CE router requests both an IA_NA and an IA_PD option in DHCPv6, it MUST accept an IA_PD option in DHCPv6 Advertise/Reply messages, even if the message does not contain any addresses, unless configured to only obtain its WAN IPv6 address via DHCPv6; see [DHCPv6-STATEFUL-ISSUES]. (§4.2) | MUST | 4.2 | **positive:** `unit/verify` [`TestRFC7084DelegatedPrefixOtherThanHintWithoutAddresses`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc7084_dhcp_v6_ce_linux_test.go#L74). **negative:** no negative test. **{single-polarity}:** the row asks the router to accept an IA_PD without addresses, and no such Reply exists that a conforming router refuses on that ground |
| `RFC7084-4.2-24` | WPD-7: By default, an IPv6 CE router MUST NOT initiate any dynamic routing protocol on its WAN interface. (§4.2) | MUST NOT | 4.2 | **positive:** no positive test. **negative:** `unit/verify` [`TestRFC7084InterfaceOnlyConfigStartsNoRoutingProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/plugin/server/rfc7084_wan_routing_test.go#L26). **{single-polarity}:** the row forbids starting a routing protocol by default, which only the absence of one under a configuration that names none can show |
| `RFC7084-4.3-1` | ULA-2: An IPv6 CE router with a ULA prefix MUST maintain this prefix consistently across reboots. (§4.3) | MUST | 4.3 | **positive:** `unit/verify` [`TestRFC7084ULAPrefixComesFromTheConfigAlone`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_ce_router_test.go#L71). **negative:** no negative test. **{single-polarity}:** the row asks the router to keep its ULA prefix, which only the same prefix on each load of one configuration can show |
| `RFC7084-4.3-2` | ULA-4: By default, the IPv6 CE router MUST act as a site border router according to Section 4.3 of [RFC4193] and filter packets with local IPv6 source or destination addresses accordingly. (§4.3) | MUST | 4.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** no filter of ULA source or destination addresses at the site border is installed by default; such filtering exists only as firewall rules the operator writes |
| `RFC7084-4.3-3` | ULA-5: An IPv6 CE router MUST NOT advertise itself as a default router with a Router Lifetime greater than zero whenever all of its configured and delegated prefixes are ULA prefixes. (§4.3) | MUST NOT | 4.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the Router Lifetime does not depend on whether the advertised prefixes are all ULA prefixes; internal/component/iface/config_ra.go parseRAConfig takes router-lifetime from the operator (default 1800 seconds) and nothing lowers it |
| `RFC7084-4.3-4` | L-1: The IPv6 CE router MUST support router behavior according to Neighbor Discovery for IPv6 [RFC4861]. (§4.3) | MUST | 4.3 | **positive:** no positive test. **negative:** no negative test. **{rollup}:** rfc4861; L-1 asks for the router behaviour RFC 4861 states and asserts nothing of its own. **derived:** gap: RFC4861-2.3-1 is annotated {gap} |
| `RFC7084-4.3-5` | L-2: The IPv6 CE router MUST assign a separate /64 from its delegated prefix(es) (and ULA prefix if configured to provide ULA addressing) for each of its LAN interfaces. (§4.3) | MUST | 4.3 | **positive:** `unit/verify` [`TestDelegatedSubnetDerivation`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_delegated_prefix_test.go#L15). **negative:** `unit/verify` [`TestDelegatedPrefixVerify`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_delegated_prefix_test.go#L111). **{partial}:** tested "MUST assign a separate /64 from its delegated prefix"; gap "and ULA prefix if configured to provide ULA addressing"; Ze holds no ULA prefix of its own to number LAN interfaces from (ULA-1 generation is absent), so internal/component/iface/delegated_prefix.go::deriveDelegatedAddress takes each LAN /64 from a delegated prefix only. **Partial test coverage:** Tests and fault test records cover only the part marked Tested; they do not verify the whole requirement. not reviewed: no reviewer has checked whether these tests enforce the requirement |
| `RFC7084-4.3-6` | L-3: An IPv6 CE router MUST advertise itself as a router for the delegated prefix(es) (and ULA prefix if configured to provide ULA addressing) using the "Route Information Option" specified in Section 2.3 of [RFC4191]. (§4.3) | MUST | 4.3 | **positive:** `unit/verify` [`TestRFC7084L3RouteInformationOption`](https://github.com/ze-software/ze/blob/main/internal/core/ndp/rfc7084_rio_test.go#L14). **positive:** `unit/verify` [`TestRFC7084RouterLifetimeMatrix`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/ra/rfc7084_router_lifetime_test.go#L83). **negative:** `unit/verify` [`TestRFC7084L3DroppedDelegationRIO`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/ra/rfc7084_router_lifetime_test.go#L299). **{partial}:** tested "MUST advertise itself as a router for the delegated prefix"; gap "and ULA prefix if configured to provide ULA addressing"; internal/plugins/iface/ra/advertiser.go::advertiser.build adds a Route Information Option for each delegated prefix only, and none for a ULA prefix the unit advertises. **Partial test coverage:** Tests and fault test records cover only the part marked Tested; they do not verify the whole requirement. not reviewed: no reviewer has checked whether these tests enforce the requirement |
| `RFC7084-4.3-7` | L-4: An IPv6 CE router MUST NOT advertise itself as a default router with a Router Lifetime [RFC4861] greater than zero if it has no prefixes configured or delegated to it. (§4.3) | MUST NOT | 4.3 | **positive:** `unit/verify` [`TestRFC7084RouterLifetimeMatrix`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/ra/rfc7084_router_lifetime_test.go#L77). **negative:** `unit/verify` [`TestRFC7084RouterLifetimeMatrix`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/ra/rfc7084_router_lifetime_test.go#L80) |
| `RFC7084-4.3-8` | L-5: The IPv6 CE router MUST make each LAN interface an advertising interface according to [RFC4861]. (§4.3) | MUST | 4.3 | **positive:** `unit/verify` [`TestRFC4861OnlyAnAdvertisingInterfaceSends`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc4861_router_configuration_test.go#L101). **negative:** no negative test. **{single-polarity}:** the row asks that a LAN interface advertise, and no input exists under which a conforming router keeps a LAN interface silent |
| `RFC7084-4.3-9` | L-6: In Router Advertisement messages ([RFC4861]), the Prefix Information option's A and L flags MUST be set to 1 by default. (§4.3) | MUST | 4.3 | **positive:** `unit/verify` [`TestRAConfigParse`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_config_ra_test.go#L104). **negative:** no negative test. **{single-polarity}:** the row fixes a default, and no input exists under which a conforming default leaves A or L clear, so only the default itself can be asserted |
| `RFC7084-4.3-10` | L-8: The IPv6 CE router MUST support a DHCPv6 server capable of IPv6 address assignment according to [RFC3315] OR a stateless DHCPv6 server according to [RFC3736] on its LAN interfaces. (§4.3) | MUST | 4.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the DHCP server is IPv4 only and refuses an IPv6 subnet (internal/plugins/dhcpserver/config.go), and the DHCPv6 server on L2TP subscriber sessions only delegates prefixes (internal/component/l2tp/ppp/dhcpv6.go), so no LAN interface has a DHCPv6 address-assignment or stateless server |
| `RFC7084-4.3-11` | L-10: The IPv6 CE router MUST support providing DNS information in the DHCPv6 DNS_SERVERS and DOMAIN_LIST options [RFC3646]. (§4.3) | MUST | 4.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** no LAN-side DHCPv6 server exists to send DNS_SERVERS or DOMAIN_LIST (internal/plugins/dhcpserver/config.go refuses an IPv6 subnet) |
| `RFC7084-4.3-12` | L-11: The IPv6 CE router MUST support providing DNS information in the Router Advertisement Recursive DNS Server (RDNSS) and DNS Search List options. (§4.3) | MUST | 4.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** the RDNSS half is met: a unit's RDNSS follows its rdnss dns-source list, whose default reaches the received class when no rdnss server is set (internal/component/iface/ra_dns_source.go raSelectRDNSS); the Router Advertisement encoder has no DNS Search List option (internal/core/ndp/ra.go BuildRA), owned by plan/post-release/features/spec-router-advertisement-options-out-of-scope.md |
| `RFC7084-4.3-13` | L-13: If the delegated prefix changes, i.e., the current prefix is replaced with a new prefix without any overlapping time period, then the IPv6 CE router MUST immediately advertise the old prefix with a Preferred Lifetime of zero and a Valid Lifetime of either a) zero or b) the lower of the current Valid Lifetime and two hours (which must be decremented in real time) in a Router Advertisement message as described in Section 5.5.3, (e) of [RFC4862]. (§4.3) | MUST | 4.3 | **positive:** `unit/verify` [`TestRFC7084L13ReplacedDelegatedPrefix`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/ra/rfc7084_router_lifetime_test.go#L367). **negative:** `unit/verify` [`TestRFC7084L13RenewKeepsPrefix`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/ra/rfc7084_router_lifetime_test.go#L405) |
| `RFC7084-4.3-14` | L-14: The IPv6 CE router MUST send an ICMPv6 Destination Unreachable message, code 5 (Source address failed ingress/egress policy) for packets forwarded to it that use an address from a prefix that has been invalidated. (§4.3) | MUST | 4.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** no prefix is ever invalidated and nothing sends ICMPv6 Destination Unreachable code 5 for one |
| `RFC7084-4.2-25` | W-6: The WAN interface of the CE router SHOULD support a Port Control Protocol (PCP) client as specified in [RFC6887] for use by applications on the CE router. (§4.2) | SHOULD | 4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.2-26` | The PCP client SHOULD follow the procedure specified in Section 8.1 of [RFC6887] to discover its PCP server. (§4.2) | SHOULD | 4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.2-27` | The IPv6 CE router SHOULD be able to support the DNS Search List (DNSSL) option as specified in [RFC3646]. (§4.2) | SHOULD | 4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.2-28` | WAA-5: The IPv6 CE router SHOULD implement the Network Time Protocol (NTP) as specified in [RFC5905] to provide a time reference common to the service provider for other protocols, such as DHCPv6, to use. (§4.2) | SHOULD | 4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.2-29` | WAA-10: The IPv6 CE router SHOULD implement the Information Refresh Time option and associated client behavior as specified in [RFC4242]. (§4.2) | SHOULD | 4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.2-30` | and SHOULD be configurable to ask for more. (§4.2) | SHOULD | 4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.2-31` | If the delegated prefix is too small to address all of its interfaces, the IPv6 CE router SHOULD log a system management error. (§4.2) | SHOULD | 4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.2-32` | The IPv6 CE router SHOULD send an ICMPv6 Destination Unreachable message in accordance with Section 3.1 of [RFC4443] back to the source of the packet, if the packet is to be dropped due to this rule. (§4.2) | SHOULD | 4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.2-33` | WPD-8: The IPv6 CE router SHOULD support the [RFC6603] Prefix Exclude option. (§4.2) | SHOULD | 4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.3-15` | ULA-1: The IPv6 CE router SHOULD be capable of generating a ULA prefix [RFC4193]. (§4.3) | SHOULD | 4.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.3-16` | ULA-3: The value of the ULA prefix SHOULD be configurable. (§4.3) | SHOULD | 4.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.3-17` | L-7: The A and L flags' ([RFC4861]) settings SHOULD be user configurable. (§4.3) | SHOULD | 4.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.3-18` | L-9: Unless the IPv6 CE router is configured to support the DHCPv6 IA_NA option, it SHOULD set the M flag to zero and the O flag to 1 in its Router Advertisement messages [RFC4861]. (§4.3) | SHOULD | 4.3 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.3-19` | L-12: The IPv6 CE router SHOULD make available a subset of DHCPv6 options (as listed in Section 5.3 of [RFC3736]) received from the DHCPv6 client on its WAN interface to its LAN-side DHCPv6 server. (§4.3) | SHOULD | 4.3 | **positive:** no positive test. **negative:** no negative test. **{gap}:** no LAN-side DHCPv6 server exists to receive them (internal/plugins/dhcpserver/config.go refuses an IPv6 subnet; plan/post-release/features/spec-dhcpv6-server.md); the DNS servers a WAN DHCPv6 lease carries reach the LAN only through RA RDNSS (internal/component/iface/ra_dns_source.go raSelectRDNSS) |
| `RFC7084-4.4.1-1` | The CE router SHOULD support 6rd functionality. (§4.4.1) | SHOULD | 4.4.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.4.1-2` | If the CE router has obtained an IPv4 network address through some other means such as PPP, it SHOULD use the DHCPINFORM request message [RFC2131] to request the 6rd DHCPv4 Option. (§4.4.1) | SHOULD | 4.4.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.4.2-1` | The IPv6 CE router SHOULD implement DS-Lite functionality. (§4.4.2) | SHOULD | 4.4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.4.2-2` | DLW-3: If the IPv6 CE router is configured with an IPv4 address on its WAN interface, then the IPv6 CE router SHOULD disable the DS-Lite Basic Bridging BroadBand (B4) element. (§4.4.2) | SHOULD | 4.4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.5-1` | S-1: The IPv6 CE router SHOULD support [RFC6092]. (§4.5) | SHOULD | 4.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.5-2` | In particular, the IPv6 CE router SHOULD support functionality sufficient for implementing the set of recommendations in [RFC6092], Section 4. (§4.5) | SHOULD | 4.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.5-3` | S-2: The IPv6 CE router SHOULD support ingress filtering in accordance with BCP 38 [RFC2827]. (§4.5) | SHOULD | 4.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.5-4` | S-3: If the IPv6 CE router firewall is configured to filter incoming tunneled data, the firewall SHOULD provide the capability to filter decapsulated packets from a tunnel. (§4.5) | SHOULD | 4.5 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.2-34` | WPD-2: The IPv6 CE router MAY indicate as a hint to the delegating router the size of the prefix it requires. (§4.2) | MAY | 4.2 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.4.1-3` | The IPv6 CE router MAY use other mechanisms to configure 6rd parameters. (§4.4.1) | MAY | 4.4.1 | **positive:** no positive test. **negative:** no negative test |
| `RFC7084-4.4.2-3` | The IPv6 CE router MAY use other mechanisms to configure DS-Lite parameters. (§4.4.2) | MAY | 4.4.2 | **positive:** no positive test. **negative:** no negative test |

## Gaps and untested MUSTs

| Requirement | State | Reason |
|---|---|---|
| [`RFC7084-4.1-1`](#rfc7084-4.1-1) G-2: The IPv6 CE router MUST implement ICMPv6 according to [RFC4443]. (§4.1) | {gap}, no test | the row asks for all of RFC 4443, and one of its MUSTs is unmet, the point-to-point link rule of Section 3.1 that RFC7084-4.1-2 records; plan/post-release/features/spec-iface-ipv6-expired-source-and-p2p-return.md owns that work. The rest is Linux's (net/ipv6/icmp.c, with the datagram ping socket in net/ipv6/ping.c), from the addresses internal/plugins/iface/netlink/manage_linux.go::AddAddress installs, and internal/core/probe/socket_linux.go::listenDatagramICMP sends Ze's echo requests through that ping socket. TestRFC7084RouterImplementsICMPv6 (internal/component/iface/rfc7084_wan_kernel_integration_linux_test.go) shows part of it on Ze's kernel: the echo reply, Destination Unreachable with codes 0 and 4, Packet Too Big, Time Exceeded code 0 and Parameter Problem code 1. It carries no requirement tag, because it does not show the row met. The Router and Neighbor Advertisements Ze builds itself are judged by the RFC 4861 rows |
| [`RFC7084-4.1-2`](#rfc7084-4.1-2) In particular, point-to-point links MUST be handled as described in Section 3.1 of [RFC4443]. (§4.1) | {gap}, demonstrated by internal/component/iface/rfc7084_wan_kernel_integration_linux_test.go::TestRFC7084PointToPointLinkReturnsNothing | a packet that arrives on a point-to-point link for another address of the subnet of that link is forwarded back onto it, where Section 3.1 of RFC 4443 says it MUST NOT be and answers it with Destination Unreachable code 3; ip6_forward (net/ipv6/ip6_output.c) never asks whether the link is point-to-point (docs/architecture/linux-limitations.md, LL-IPV6-POINT-TO-POINT-RETURN); internal/plugins/iface/netlink/manage_linux.go::AddAddress installs the address that assigns the subnet to the link and nothing refuses the packet; Ze would have to install a forward rule on each such link that refuses a packet from the link to its own subnet with that code, owned by plan/post-release/features/spec-iface-ipv6-expired-source-and-p2p-return.md |
| [`RFC7084-4.1-3`](#rfc7084-4.1-3) G-3: The IPv6 CE router MUST NOT forward any IPv6 traffic between its LAN interface(s) and its WAN interface until the router has successfully completed the IPv6 address and the delegated prefix acquisition process. (§4.1) | {gap}, no test | IPv6 forwarding follows the operator's forwarding leaf alone and is never held off until the DHCPv6 address and delegated prefix are acquired; internal/component/iface/config_sysctl.go::applySysctl |
| [`RFC7084-4.2-9`](#rfc7084-4.2-9) WLL-2: If the WAN interface supports PPP encapsulation, the IPv6 CE router MUST support IPv6 over PPP [RFC5072]. (§4.2) | {gap}, no test | the PPPoE client runs IPV6CP beside IPCP (internal/component/l2tp/pppoeclient/ipv6cp_client.go clientIPv6CP, attached by dialer.go Dial through connectedSession.enableIPv6CP) and passes IPv6 on the unit once it opens, but its RFC 5072 support is not complete: RFC5072-4.1-8, RFC5072-4.1-10 and RFC5072-4.1-11 are open gaps and RFC5072-2-2 is untested, and no test tagged with this row proves IPv6 carried over the PPP WAN interface |
| [`RFC7084-4.2-13`](#rfc7084-4.2-13) WAA-3: The IPv6 CE router MUST support DHCPv6 [RFC3315] client behavior. (§4.2) | no test | no test carries this requirement id; annotated {rollup}: rfc9915; WAA-3 asks for the DHCPv6 client behaviour of RFC 3315, which RFC 9915 now states, and asserts nothing of its own |
| [`RFC7084-4.2-14`](#rfc7084-4.2-14) WAA-4: The IPv6 CE router MUST be able to support the following DHCPv6 options: Identity Association for Non-temporary Address (IA_NA), Reconfigure Accept [RFC3315], and DNS_SERVERS [RFC3646]. (§4.2) | {gap}, no test | the client sends IA_NA and asks for DNS_SERVERS (option 23), but never sends Reconfigure Accept and handles no Reconfigure message; internal/plugins/iface/dhcp/dhcp_v6_exchange_linux.go v6Worker.buildSolicit and requestOptions |
| [`RFC7084-4.2-15`](#rfc7084-4.2-15) WAA-6: If the IPv6 CE router receives a Router Advertisement message (described in [RFC4861]) with the M flag set to 1, the IPv6 CE router MUST do DHCPv6 address assignment (request an IA_NA option). (§4.2) | {gap}, no test | the DHCPv6 client starts from the dhcpv6 enabled leaf and never reads the M flag of a received Router Advertisement; internal/plugins/iface/dhcp/dhcp_v6_linux.go DHCPClient.runV6 |
| [`RFC7084-4.2-16`](#rfc7084-4.2-16) WAA-7: If the IPv6 CE router does not acquire a global IPv6 address(es) from either SLAAC or DHCPv6, then it MUST create a global IPv6 address(es) from its delegated prefix(es) and configure those on one of its internal virtual network interfaces, unless configured to require a global IPv6 address on the WAN interface. (§4.2) | {gap}, no test | no global address is formed from a delegated prefix on any interface; internal/plugins/iface/dhcp/dhcp_v6_linux.go v6Worker.effect publishes each delegated prefix as a lease event on the WAN unit and nothing consumes it to address an interface |
| [`RFC7084-4.2-20`](#rfc7084-4.2-20) If so, it MUST ask for a prefix large enough to assign one /64 for each of its interfaces, rounded up to the nearest nibble, and SHOULD be configurable to ask for more. (§4.2) | {gap}, no test | the prefix hint is the operator's pd length (48 to 64) sent unchanged, never derived from the number of interfaces and rounded up to a nibble; internal/plugins/iface/dhcp/dhcp_v6_exchange_linux.go v6Worker.emptyIAPD |
| [`RFC7084-4.2-22`](#rfc7084-4.2-22) WPD-4: By default, the IPv6 CE router MUST initiate DHCPv6 prefix delegation when either the M or O flags are set to 1 in a received Router Advertisement (RA) message. (§4.2) | {gap}, no test | prefix delegation starts from the configured pd container, never from the M or O flag of a received Router Advertisement; internal/plugins/iface/dhcp/dhcp_v6_exchange_linux.go v6Worker.emptyIAPD |
| [`RFC7084-4.3-2`](#rfc7084-4.3-2) ULA-4: By default, the IPv6 CE router MUST act as a site border router according to Section 4.3 of [RFC4193] and filter packets with local IPv6 source or destination addresses accordingly. (§4.3) | {gap}, no test | no filter of ULA source or destination addresses at the site border is installed by default; such filtering exists only as firewall rules the operator writes |
| [`RFC7084-4.3-3`](#rfc7084-4.3-3) ULA-5: An IPv6 CE router MUST NOT advertise itself as a default router with a Router Lifetime greater than zero whenever all of its configured and delegated prefixes are ULA prefixes. (§4.3) | {gap}, no test | the Router Lifetime does not depend on whether the advertised prefixes are all ULA prefixes; internal/component/iface/config_ra.go parseRAConfig takes router-lifetime from the operator (default 1800 seconds) and nothing lowers it |
| [`RFC7084-4.3-4`](#rfc7084-4.3-4) L-1: The IPv6 CE router MUST support router behavior according to Neighbor Discovery for IPv6 [RFC4861]. (§4.3) | no test | no test carries this requirement id; annotated {rollup}: rfc4861; L-1 asks for the router behaviour RFC 4861 states and asserts nothing of its own |
| [`RFC7084-4.3-5`](#rfc7084-4.3-5) L-2: The IPv6 CE router MUST assign a separate /64 from its delegated prefix(es) (and ULA prefix if configured to provide ULA addressing) for each of its LAN interfaces. (§4.3) | {partial}, Partial test coverage | tested "MUST assign a separate /64 from its delegated prefix"; gap "and ULA prefix if configured to provide ULA addressing"; Ze holds no ULA prefix of its own to number LAN interfaces from (ULA-1 generation is absent), so internal/component/iface/delegated_prefix.go::deriveDelegatedAddress takes each LAN /64 from a delegated prefix only |
| [`RFC7084-4.3-6`](#rfc7084-4.3-6) L-3: An IPv6 CE router MUST advertise itself as a router for the delegated prefix(es) (and ULA prefix if configured to provide ULA addressing) using the "Route Information Option" specified in Section 2.3 of [RFC4191]. (§4.3) | {partial}, Partial test coverage | tested "MUST advertise itself as a router for the delegated prefix"; gap "and ULA prefix if configured to provide ULA addressing"; internal/plugins/iface/ra/advertiser.go::advertiser.build adds a Route Information Option for each delegated prefix only, and none for a ULA prefix the unit advertises |
| [`RFC7084-4.3-10`](#rfc7084-4.3-10) L-8: The IPv6 CE router MUST support a DHCPv6 server capable of IPv6 address assignment according to [RFC3315] OR a stateless DHCPv6 server according to [RFC3736] on its LAN interfaces. (§4.3) | {gap}, no test | the DHCP server is IPv4 only and refuses an IPv6 subnet (internal/plugins/dhcpserver/config.go), and the DHCPv6 server on L2TP subscriber sessions only delegates prefixes (internal/component/l2tp/ppp/dhcpv6.go), so no LAN interface has a DHCPv6 address-assignment or stateless server |
| [`RFC7084-4.3-11`](#rfc7084-4.3-11) L-10: The IPv6 CE router MUST support providing DNS information in the DHCPv6 DNS_SERVERS and DOMAIN_LIST options [RFC3646]. (§4.3) | {gap}, no test | no LAN-side DHCPv6 server exists to send DNS_SERVERS or DOMAIN_LIST (internal/plugins/dhcpserver/config.go refuses an IPv6 subnet) |
| [`RFC7084-4.3-12`](#rfc7084-4.3-12) L-11: The IPv6 CE router MUST support providing DNS information in the Router Advertisement Recursive DNS Server (RDNSS) and DNS Search List options. (§4.3) | {gap}, no test | the RDNSS half is met: a unit's RDNSS follows its rdnss dns-source list, whose default reaches the received class when no rdnss server is set (internal/component/iface/ra_dns_source.go raSelectRDNSS); the Router Advertisement encoder has no DNS Search List option (internal/core/ndp/ra.go BuildRA), owned by plan/post-release/features/spec-router-advertisement-options-out-of-scope.md |
| [`RFC7084-4.3-14`](#rfc7084-4.3-14) L-14: The IPv6 CE router MUST send an ICMPv6 Destination Unreachable message, code 5 (Source address failed ingress/egress policy) for packets forwarded to it that use an address from a prefix that has been invalidated. (§4.3) | {gap}, no test | no prefix is ever invalidated and nothing sends ICMPv6 Destination Unreachable code 5 for one |
| [`RFC7084-4.3-19`](#rfc7084-4.3-19) L-12: The IPv6 CE router SHOULD make available a subset of DHCPv6 options (as listed in Section 5.3 of [RFC3736]) received from the DHCPv6 client on its WAN interface to its LAN-side DHCPv6 server. (§4.3) | {gap} | no LAN-side DHCPv6 server exists to receive them (internal/plugins/dhcpserver/config.go refuses an IPv6 subnet; plan/post-release/features/spec-dhcpv6-server.md); the DNS servers a WAN DHCPv6 lease carries reach the LAN only through RA RDNSS (internal/component/iface/ra_dns_source.go raSelectRDNSS) |

## Test status

A test reads not verified when no record shows it failing after a deliberate fault. Until then, the test has not been shown to detect a fault in the required behavior. A requirement the Linux kernel or a library Ze uses performs needs no such record.

### [`RFC7084-4.1-1`](#rfc7084-4.1-1)

G-2: The IPv6 CE router MUST implement ICMPv6 according to [RFC4443]. (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7084-4.1-1, so there is no linked test.

### [`RFC7084-4.1-2`](#rfc7084-4.1-2)

In particular, point-to-point links MUST be handled as described in Section 3.1 of [RFC4443]. (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7084-4.1-2, so there is no linked test.

### [`RFC7084-4.1-3`](#rfc7084-4.1-3)

G-3: The IPv6 CE router MUST NOT forward any IPv6 traffic between its LAN interface(s) and its WAN interface until the router has successfully completed the IPv6 address and the delegated prefix acquisition process. (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7084-4.1-3, so there is no linked test.

### [`RFC7084-4.1-4`](#rfc7084-4.1-4)

G-4: By default, an IPv6 CE router that has no default router(s) on its WAN interface MUST NOT advertise itself as an IPv6 default router on its LAN interfaces. (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7084RouterLifetimeMatrix`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/ra/rfc7084_router_lifetime_test.go#L74) | unit/verify | mutant, verified |
| positive | [`TestRFC7084RouterLifetimeMatrix`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/ra/rfc7084_router_lifetime_test.go#L72) | unit/verify | mutant, verified |

### [`RFC7084-4.1-5`](#rfc7084-4.1-5)

G-5: By default, if the IPv6 CE router is an advertising router and loses its IPv6 default router(s) and/or detects loss of connectivity on the WAN interface, it MUST explicitly invalidate itself as an IPv6 default router on each of its advertising interfaces by immediately transmitting one or more Router Advertisement messages with the "Router Lifetime" field set to zero [RFC4861]. (§4.1)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7084G5ImmediateZeroLifetime`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/ra/rfc7084_router_lifetime_test.go#L176) | unit/verify | mutant, verified |
| positive | [`TestRFC7084G5ImmediateZeroLifetime`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/ra/rfc7084_router_lifetime_test.go#L173) | unit/verify | mutant, verified |

### [`RFC7084-4.2-1`](#rfc7084-4.2-1)

W-1: When the router is attached to the WAN interface link, it MUST act as an IPv6 host for the purposes of stateless [RFC4862] or stateful [RFC3315] interface address assignment. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC7084WANUnitTurnsOnSLAAC`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_ce_router_test.go#L29) | unit/verify | revert, verified |

### [`RFC7084-4.2-2`](#rfc7084-4.2-2)

W-2: The IPv6 CE router MUST generate a link-local address and finish Duplicate Address Detection according to [RFC4862] prior to sending any Router Solicitations on the interface. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC7084SolicitsAfterDuplicateAddressDetection`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_wan_kernel_integration_linux_test.go#L135) | unit/verify | not verified |

### [`RFC7084-4.2-3`](#rfc7084-4.2-3)

The source address used in the subsequent Router Solicitation MUST be the link-local address on the WAN interface. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC7084SolicitsAfterDuplicateAddressDetection`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_wan_kernel_integration_linux_test.go#L136) | unit/verify | not verified |

### [`RFC7084-4.2-4`](#rfc7084-4.2-4)

W-3: Absent other routing information, the IPv6 CE router MUST use Router Discovery as specified in [RFC4861] to discover a default router(s) and install a default route(s) in its routing table with the discovered router's address as the next hop. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC7084DiscoveredRouterBecomesTheDefaultRoute`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_ce_router_test.go#L89) | unit/verify | revert, verified |

### [`RFC7084-4.2-5`](#rfc7084-4.2-5)

W-4: The router MUST act as a requesting router for the purposes of DHCPv6 prefix delegation ([RFC3633]). (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC7084RequestingRouterSolicitsIAPD`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc7084_dhcp_v6_ce_linux_test.go#L32) | unit/verify | revert, verified |

### [`RFC7084-4.2-6`](#rfc7084-4.2-6)

W-5: The IPv6 CE router MUST use a persistent DHCP Unique Identifier (DUID) for DHCPv6 messages. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestDHCPv6DefaultDUIDStable`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc9915_dhcp_v6_lease_linux_test.go#L622) | unit/verify | revert, verified |

### [`RFC7084-4.2-7`](#rfc7084-4.2-7)

The DUID MUST NOT change between network-interface resets or IPv6 CE router reboots. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDHCPv6DefaultDUIDStable`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc9915_dhcp_v6_lease_linux_test.go#L623) | unit/verify | revert, verified |

### [`RFC7084-4.2-8`](#rfc7084-4.2-8)

WLL-1: If the WAN interface supports Ethernet encapsulation, then the IPv6 CE router MUST support IPv6 over Ethernet [RFC2464]. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC7084IPv6OverEthernet`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_wan_kernel_integration_linux_test.go#L165) | unit/verify | not verified |

### [`RFC7084-4.2-9`](#rfc7084-4.2-9)

WLL-2: If the WAN interface supports PPP encapsulation, the IPv6 CE router MUST support IPv6 over PPP [RFC5072]. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7084-4.2-9, so there is no linked test.

### [`RFC7084-4.2-10`](#rfc7084-4.2-10)

WLL-3: If the WAN interface supports PPP encapsulation, in a dual- stack environment with IPCP and IPV6CP running over one PPP logical channel, the Network Control Protocols (NCPs) MUST be treated as independent of each other and start and terminate independently. (§4.2)

Audit verdict: weak (the tests pass over code that does not enforce the requirement), stale-unit: internal/component/l2tp/pppoeclient/connected_session.go::newNegotiatedSession, internal/component/l2tp/pppoeclient/ipcp_independent.go::connectedSession.handleIPCP, internal/component/l2tp/pppoeclient/phases.go::negotiatePhases, internal/component/l2tp/pppoeclient/session.go::runIPCP moved. Rejudged after c2c098981c changed runIPCP (pppoeclient/session.go): its stopCh arm now returns the named sentinel errStopDuringIPCP in place of an anonymous error with the same text, and no other line changed. Re-read RFC 7084 Section 4.2 WLL-3 ('If the WAN interface supports PPP encapsulation, in a dual-stack environment with IPCP and IPV6CP running over one PPP logical channel, the Network Control Protocols (NCPs) MUST be treated as independent of each other and start and terminate independently.'). The finding stands. The three tagged units are byte-identical: TestRFC7084WLL3NCPIndependence and TestRFC7084WLL3IPCPIndependence enforce independent termination and connected-session IPCP reopen once IPCP has first opened (IPv6CP Protocol-Reject/Configure-Reject/silence/Terminate leaves IPv4 untouched; IPCP Terminate drops IPv4 only and reopens while IPv6CP stays up; closing the last NCP arms the RFC 1661 Section 3.7 no-NCP idle timer before closing LCP). Neither proves independent initial start, and the producers still couple it to IPCP: negotiatePhases (phases.go) calls runIPCP in its epoch loop and returns on any IPCP error, runIPCP loops until IPCP reaches Opened, and newNegotiatedSession (connected_session.go) refuses a result without global-unicast IPv4 local and peer addresses, so IPv6CP cannot bring a PPPoE session up at initial start when IPCP fails, times out or is rejected.

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7084WLL3IPCPIndependence`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc7084_ncp_independence_test.go#L221) | unit/verify | revert, verified |
| positive | [`TestRFC7084WLL3IPCPIndependence`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc7084_ncp_independence_test.go#L216) | unit/verify | revert, verified |
| positive | [`TestRFC7084WLL3NCPIndependence`](https://github.com/ze-software/ze/blob/main/internal/component/l2tp/pppoeclient/rfc7084_ncp_independence_test.go#L62) | unit/verify | mutant, verified |

### [`RFC7084-4.2-11`](#rfc7084-4.2-11)

WAA-1: The IPv6 CE router MUST support Stateless Address Autoconfiguration (SLAAC) [RFC4862]. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC7084WANUnitTurnsOnSLAAC`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_ce_router_test.go#L28) | unit/verify | revert, verified |

### [`RFC7084-4.2-12`](#rfc7084-4.2-12)

WAA-2: The IPv6 CE router MUST follow the recommendations in Section 4 of [RFC5942], and in particular the handling of the L flag in the Router Advertisement Prefix Information option. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC7084OnLinkOnlyFromLFlag`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_wan_kernel_integration_linux_test.go#L200) | unit/verify | not verified |

### [`RFC7084-4.2-13`](#rfc7084-4.2-13)

WAA-3: The IPv6 CE router MUST support DHCPv6 [RFC3315] client behavior. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7084-4.2-13, so there is no linked test.

### [`RFC7084-4.2-14`](#rfc7084-4.2-14)

WAA-4: The IPv6 CE router MUST be able to support the following DHCPv6 options: Identity Association for Non-temporary Address (IA_NA), Reconfigure Accept [RFC3315], and DNS_SERVERS [RFC3646]. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7084-4.2-14, so there is no linked test.

### [`RFC7084-4.2-15`](#rfc7084-4.2-15)

WAA-6: If the IPv6 CE router receives a Router Advertisement message (described in [RFC4861]) with the M flag set to 1, the IPv6 CE router MUST do DHCPv6 address assignment (request an IA_NA option). (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7084-4.2-15, so there is no linked test.

### [`RFC7084-4.2-16`](#rfc7084-4.2-16)

WAA-7: If the IPv6 CE router does not acquire a global IPv6 address(es) from either SLAAC or DHCPv6, then it MUST create a global IPv6 address(es) from its delegated prefix(es) and configure those on one of its internal virtual network interfaces, unless configured to require a global IPv6 address on the WAN interface. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7084-4.2-16, so there is no linked test.

### [`RFC7084-4.2-17`](#rfc7084-4.2-17)

WAA-8: The CE router MUST support the SOL_MAX_RT option [RFC7083] and request the SOL_MAX_RT option in an Option Request Option (ORO). (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC7084SolMaxRTRequestedAndHonoured`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc7084_dhcp_v6_ce_linux_test.go#L55) | unit/verify | revert, verified |

### [`RFC7084-4.2-18`](#rfc7084-4.2-18)

WAA-9: As a router, the IPv6 CE router MUST follow the weak host (Weak End System) model [RFC1122]. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC7084WeakHostModel`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_wan_kernel_integration_linux_test.go#L225) | unit/verify | not verified |

### [`RFC7084-4.2-19`](#rfc7084-4.2-19)

WPD-1: The IPv6 CE router MUST support DHCPv6 prefix delegation requesting router behavior as specified in [RFC3633] (Identity Association for Prefix Delegation (IA_PD) option). (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC7084RequestingRouterSolicitsIAPD`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc7084_dhcp_v6_ce_linux_test.go#L33) | unit/verify | revert, verified |

### [`RFC7084-4.2-20`](#rfc7084-4.2-20)

If so, it MUST ask for a prefix large enough to assign one /64 for each of its interfaces, rounded up to the nearest nibble, and SHOULD be configurable to ask for more. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7084-4.2-20, so there is no linked test.

### [`RFC7084-4.2-21`](#rfc7084-4.2-21)

WPD-3: The IPv6 CE router MUST be prepared to accept a delegated prefix size different from what is given in the hint. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC7084DelegatedPrefixOtherThanHintWithoutAddresses`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc7084_dhcp_v6_ce_linux_test.go#L73) | unit/verify | revert, verified |

### [`RFC7084-4.2-22`](#rfc7084-4.2-22)

WPD-4: By default, the IPv6 CE router MUST initiate DHCPv6 prefix delegation when either the M or O flags are set to 1 in a received Router Advertisement (RA) message. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7084-4.2-22, so there is no linked test.

### [`RFC7084-4.2-23`](#rfc7084-4.2-23)

WPD-6: If the IPv6 CE router requests both an IA_NA and an IA_PD option in DHCPv6, it MUST accept an IA_PD option in DHCPv6 Advertise/Reply messages, even if the message does not contain any addresses, unless configured to only obtain its WAN IPv6 address via DHCPv6; see [DHCPv6-STATEFUL-ISSUES]. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC7084DelegatedPrefixOtherThanHintWithoutAddresses`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/dhcp/rfc7084_dhcp_v6_ce_linux_test.go#L74) | unit/verify | revert, verified |

### [`RFC7084-4.2-24`](#rfc7084-4.2-24)

WPD-7: By default, an IPv6 CE router MUST NOT initiate any dynamic routing protocol on its WAN interface. (§4.2)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7084InterfaceOnlyConfigStartsNoRoutingProtocol`](https://github.com/ze-software/ze/blob/main/internal/component/plugin/server/rfc7084_wan_routing_test.go#L26) | unit/verify | revert, verified |

### [`RFC7084-4.3-1`](#rfc7084-4.3-1)

ULA-2: An IPv6 CE router with a ULA prefix MUST maintain this prefix consistently across reboots. (§4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC7084ULAPrefixComesFromTheConfigAlone`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_ce_router_test.go#L71) | unit/verify | revert, verified |

### [`RFC7084-4.3-2`](#rfc7084-4.3-2)

ULA-4: By default, the IPv6 CE router MUST act as a site border router according to Section 4.3 of [RFC4193] and filter packets with local IPv6 source or destination addresses accordingly. (§4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7084-4.3-2, so there is no linked test.

### [`RFC7084-4.3-3`](#rfc7084-4.3-3)

ULA-5: An IPv6 CE router MUST NOT advertise itself as a default router with a Router Lifetime greater than zero whenever all of its configured and delegated prefixes are ULA prefixes. (§4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7084-4.3-3, so there is no linked test.

### [`RFC7084-4.3-4`](#rfc7084-4.3-4)

L-1: The IPv6 CE router MUST support router behavior according to Neighbor Discovery for IPv6 [RFC4861]. (§4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7084-4.3-4, so there is no linked test.

### [`RFC7084-4.3-5`](#rfc7084-4.3-5)

L-2: The IPv6 CE router MUST assign a separate /64 from its delegated prefix(es) (and ULA prefix if configured to provide ULA addressing) for each of its LAN interfaces. (§4.3)

Records cover only part of this requirement: tested "MUST assign a separate /64 from its delegated prefix"; gap "and ULA prefix if configured to provide ULA addressing"; Ze holds no ULA prefix of its own to number LAN interfaces from (ULA-1 generation is absent), so internal/component/iface/delegated_prefix.go::deriveDelegatedAddress takes each LAN /64 from a delegated prefix only; they do not verify the whole requirement.

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestDelegatedPrefixVerify`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_delegated_prefix_test.go#L111) | unit/verify | mutant, verified |
| positive | [`TestDelegatedSubnetDerivation`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_delegated_prefix_test.go#L15) | unit/verify | mutant, verified |

### [`RFC7084-4.3-6`](#rfc7084-4.3-6)

L-3: An IPv6 CE router MUST advertise itself as a router for the delegated prefix(es) (and ULA prefix if configured to provide ULA addressing) using the "Route Information Option" specified in Section 2.3 of [RFC4191]. (§4.3)

Records cover only part of this requirement: tested "MUST advertise itself as a router for the delegated prefix"; gap "and ULA prefix if configured to provide ULA addressing"; internal/plugins/iface/ra/advertiser.go::advertiser.build adds a Route Information Option for each delegated prefix only, and none for a ULA prefix the unit advertises; they do not verify the whole requirement.

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7084L3DroppedDelegationRIO`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/ra/rfc7084_router_lifetime_test.go#L299) | unit/verify | mutant, verified |
| positive | [`TestRFC7084L3RouteInformationOption`](https://github.com/ze-software/ze/blob/main/internal/core/ndp/rfc7084_rio_test.go#L14) | unit/verify | mutant, verified |
| positive | [`TestRFC7084RouterLifetimeMatrix`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/ra/rfc7084_router_lifetime_test.go#L83) | unit/verify | mutant, verified |

### [`RFC7084-4.3-7`](#rfc7084-4.3-7)

L-4: An IPv6 CE router MUST NOT advertise itself as a default router with a Router Lifetime [RFC4861] greater than zero if it has no prefixes configured or delegated to it. (§4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7084RouterLifetimeMatrix`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/ra/rfc7084_router_lifetime_test.go#L80) | unit/verify | mutant, verified |
| positive | [`TestRFC7084RouterLifetimeMatrix`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/ra/rfc7084_router_lifetime_test.go#L77) | unit/verify | mutant, verified |

### [`RFC7084-4.3-8`](#rfc7084-4.3-8)

L-5: The IPv6 CE router MUST make each LAN interface an advertising interface according to [RFC4861]. (§4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRFC4861OnlyAnAdvertisingInterfaceSends`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc4861_router_configuration_test.go#L101) | unit/verify | revert, verified |

### [`RFC7084-4.3-9`](#rfc7084-4.3-9)

L-6: In Router Advertisement messages ([RFC4861]), the Prefix Information option's A and L flags MUST be set to 1 by default. (§4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| positive | [`TestRAConfigParse`](https://github.com/ze-software/ze/blob/main/internal/component/iface/rfc7084_config_ra_test.go#L104) | unit/verify | revert, verified |

### [`RFC7084-4.3-10`](#rfc7084-4.3-10)

L-8: The IPv6 CE router MUST support a DHCPv6 server capable of IPv6 address assignment according to [RFC3315] OR a stateless DHCPv6 server according to [RFC3736] on its LAN interfaces. (§4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7084-4.3-10, so there is no linked test.

### [`RFC7084-4.3-11`](#rfc7084-4.3-11)

L-10: The IPv6 CE router MUST support providing DNS information in the DHCPv6 DNS_SERVERS and DOMAIN_LIST options [RFC3646]. (§4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7084-4.3-11, so there is no linked test.

### [`RFC7084-4.3-12`](#rfc7084-4.3-12)

L-11: The IPv6 CE router MUST support providing DNS information in the Router Advertisement Recursive DNS Server (RDNSS) and DNS Search List options. (§4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7084-4.3-12, so there is no linked test.

### [`RFC7084-4.3-13`](#rfc7084-4.3-13)

L-13: If the delegated prefix changes, i.e., the current prefix is replaced with a new prefix without any overlapping time period, then the IPv6 CE router MUST immediately advertise the old prefix with a Preferred Lifetime of zero and a Valid Lifetime of either a) zero or b) the lower of the current Valid Lifetime and two hours (which must be decremented in real time) in a Router Advertisement message as described in Section 5.5.3, (e) of [RFC4862]. (§4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

| Polarity | Test | Kind and tier | Test status |
|---|---|---|---|
| negative | [`TestRFC7084L13RenewKeepsPrefix`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/ra/rfc7084_router_lifetime_test.go#L405) | unit/verify | mutant, verified |
| positive | [`TestRFC7084L13ReplacedDelegatedPrefix`](https://github.com/ze-software/ze/blob/main/internal/plugins/iface/ra/rfc7084_router_lifetime_test.go#L367) | unit/verify | mutant, verified |

### [`RFC7084-4.3-14`](#rfc7084-4.3-14)

L-14: The IPv6 CE router MUST send an ICMPv6 Destination Unreachable message, code 5 (Source address failed ingress/egress policy) for packets forwarded to it that use an address from a prefix that has been invalidated. (§4.3)

Audit verdict: not reviewed: no reviewer has checked whether these tests enforce the requirement

No test carries RFC7084-4.3-14, so there is no linked test.

## Requirement list review

| Field | Value |
|---|---|
| Reviewer | claude |
| Signed off | 2026-10-26 |
| Register | rfc2119 |
| Source | standards/rfc/full/rfc7084.txt |
| Source fingerprint | c4cebb97a6ddc13d |
| Record | standards/rfc/extraction/rfc7084.json |
| Mapped sentences | 43 |
| Declined as scope | 12 |
| Relocated to a spec, which Ze OWES | 0 |
| Unclassified | 0 |

### Sections

| Section | Name | Sites | Disposition | Reason |
|---|---|---|---|---|
| `front` | not stated | 0 | reviewed | not stated |
| `1` | not stated | 0 | reviewed | not stated |
| `1.1` | not stated | 0 | reviewed | not stated |
| `2` | not stated | 0 | reviewed | not stated |
| `3` | not stated | 0 | reviewed | not stated |
| `3.1` | not stated | 0 | reviewed | not stated |
| `3.2` | not stated | 0 | reviewed | not stated |
| `3.2.1` | not stated | 0 | reviewed | not stated |
| `4` | not stated | 0 | reviewed | not stated |
| `4.1` | not stated | 5 | reviewed | not stated |
| `4.2` | not stated | 24 | reviewed | not stated |
| `4.3` | not stated | 14 | reviewed | not stated |
| `4.4` | not stated | 0 | reviewed | not stated |
| `4.4.1` | not stated | 8 | reviewed | not stated |
| `4.4.2` | not stated | 3 | reviewed | not stated |
| `4.5` | not stated | 1 | reviewed | not stated |
| `5` | not stated | 0 | reviewed | not stated |
| `6` | not stated | 0 | reviewed | not stated |
| `7` | not stated | 0 | reviewed | not stated |
| `7.1` | not stated | 0 | reviewed | not stated |
| `7.2` | not stated | 0 | reviewed | not stated |

### Excluded sentences

| Site | Excluded kind | Reason | Quote |
|---|---|---|---|
| `4.4.1:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | "The CE router SHOULD support 6rd functionality." The obligation applies only to a CE router that offers 6rd, and ze offers none: the DHCPv4 client asks for no 6rd option 212 (internal/plugins/iface/dhcp/dhcp_v4_linux.go DHCPClient.v4RequestModifiers adds only the host name and client identifier) and no interface derives a 6rd prefix. The absent feature is disclosed on docs/features/rfc-status.md through the Support remaining row of rfc/short/rfc7084.md | If 6rd is supported, it MUST be implemented according to [RFC5969]. |
| `4.4.1:2` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | "The CE router SHOULD support 6rd functionality." The obligation applies only to a CE router that offers 6rd, and ze offers none: the DHCPv4 client asks for no 6rd option 212 (internal/plugins/iface/dhcp/dhcp_v4_linux.go DHCPClient.v4RequestModifiers adds only the host name and client identifier) and no interface derives a 6rd prefix. The absent feature is disclosed on docs/features/rfc-status.md through the Support remaining row of rfc/short/rfc7084.md | 6RD-1: The IPv6 CE router MUST support 6rd configuration via the 6rd DHCPv4 Option 212. |
| `4.4.1:3` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | "The CE router SHOULD support 6rd functionality." The obligation applies only to a CE router that offers 6rd, and ze offers none: the DHCPv4 client asks for no 6rd option 212 (internal/plugins/iface/dhcp/dhcp_v4_linux.go DHCPClient.v4RequestModifiers adds only the host name and client identifier) and no interface derives a 6rd prefix. The absent feature is disclosed on docs/features/rfc-status.md through the Support remaining row of rfc/short/rfc7084.md | 6RD-2: If the IPv6 CE router is capable of automated configuration of IPv4 through IPCP (i.e., over a PPP connection), it MUST support user-entered configuration of 6rd. |
| `4.4.1:4` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | "The CE router SHOULD support 6rd functionality." The obligation applies only to a CE router that offers 6rd, and ze offers none: the DHCPv4 client asks for no 6rd option 212 (internal/plugins/iface/dhcp/dhcp_v4_linux.go DHCPClient.v4RequestModifiers adds only the host name and client identifier) and no interface derives a 6rd prefix. The absent feature is disclosed on docs/features/rfc-status.md through the Support remaining row of rfc/short/rfc7084.md | 6RD-3: If the CE router supports configuration mechanisms other than the 6rd DHCPv4 Option 212 (user-entered, TR-069 [TR-069], etc.), the CE router MUST support 6rd in "hub and spoke" mode. 6rd in "hub and spoke" requires all IPv6 traffic to go to the 6rd Border Relay. |
| `4.4.1:5` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | "The CE router SHOULD support 6rd functionality." The obligation applies only to a CE router that offers 6rd, and ze offers none: the DHCPv4 client asks for no 6rd option 212 (internal/plugins/iface/dhcp/dhcp_v4_linux.go DHCPClient.v4RequestModifiers adds only the host name and client identifier) and no interface derives a 6rd prefix. The absent feature is disclosed on docs/features/rfc-status.md through the Support remaining row of rfc/short/rfc7084.md | 6RD-4: A CE router MUST allow 6rd and native IPv6 WAN interfaces to be active alone as well as simultaneously in order to support coexistence of the two technologies during an incremental migration period such as a migration from 6rd to native IPv6. |
| `4.4.1:6` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | "The CE router SHOULD support 6rd functionality." The obligation applies only to a CE router that offers 6rd, and ze offers none: the DHCPv4 client asks for no 6rd option 212 (internal/plugins/iface/dhcp/dhcp_v4_linux.go DHCPClient.v4RequestModifiers adds only the host name and client identifier) and no interface derives a 6rd prefix. The absent feature is disclosed on docs/features/rfc-status.md through the Support remaining row of rfc/short/rfc7084.md | 6RD-5: Each packet sent on a 6rd or native WAN interface MUST be directed such that its source IP address is derived from the delegated prefix associated with the particular interface from which the packet is being sent (Section 4.3 of [RFC3704]). |
| `4.4.1:7` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | "The CE router SHOULD support 6rd functionality." The obligation applies only to a CE router that offers 6rd, and ze offers none: the DHCPv4 client asks for no 6rd option 212 (internal/plugins/iface/dhcp/dhcp_v4_linux.go DHCPClient.v4RequestModifiers adds only the host name and client identifier) and no interface derives a 6rd prefix. The absent feature is disclosed on docs/features/rfc-status.md through the Support remaining row of rfc/short/rfc7084.md | 6RD-6: The CE router MUST allow different as well as identical delegated prefixes to be configured via each (6rd or native) WAN interface. |
| `4.4.1:8` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | "The CE router SHOULD support 6rd functionality." The obligation applies only to a CE router that offers 6rd, and ze offers none: the DHCPv4 client asks for no 6rd option 212 (internal/plugins/iface/dhcp/dhcp_v4_linux.go DHCPClient.v4RequestModifiers adds only the host name and client identifier) and no interface derives a 6rd prefix. The absent feature is disclosed on docs/features/rfc-status.md through the Support remaining row of rfc/short/rfc7084.md | 6RD-7: In the event that forwarding rules produce a tie between 6rd and native IPv6, by default, the IPv6 CE router MUST prefer native IPv6. |
| `4.4.2:1` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | "The IPv6 CE router SHOULD implement DS-Lite functionality." The obligation applies only to a CE router that offers DS-Lite, and ze offers none: the DHCPv6 client asks for no AFTR-Name option 64 (internal/plugins/iface/dhcp/dhcp_v6_exchange_linux.go requestOptions lists codes 23 and 82 only) and no B4 element exists. The absent feature is disclosed on docs/features/rfc-status.md through the Support remaining row of rfc/short/rfc7084.md | If DS-Lite is supported, it MUST be implemented according to [RFC6333]. |
| `4.4.2:2` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | "The IPv6 CE router SHOULD implement DS-Lite functionality." The obligation applies only to a CE router that offers DS-Lite, and ze offers none: the DHCPv6 client asks for no AFTR-Name option 64 (internal/plugins/iface/dhcp/dhcp_v6_exchange_linux.go requestOptions lists codes 23 and 82 only) and no B4 element exists. The absent feature is disclosed on docs/features/rfc-status.md through the Support remaining row of rfc/short/rfc7084.md | DLW-1: The CE router MUST support configuration of DS-Lite via the DS-Lite DHCPv6 option [RFC6334]. |
| `4.4.2:3` | `feature-out-of-scope` (never bound Ze): the RFC makes a feature OPTIONAL, Ze decided not to offer it, and this obligation is conditional on offering it | "The IPv6 CE router SHOULD implement DS-Lite functionality." The obligation applies only to a CE router that offers DS-Lite, and ze offers none: the DHCPv6 client asks for no AFTR-Name option 64 (internal/plugins/iface/dhcp/dhcp_v6_exchange_linux.go requestOptions lists codes 23 and 82 only) and no B4 element exists. The absent feature is disclosed on docs/features/rfc-status.md through the Support remaining row of rfc/short/rfc7084.md | DLW-2: The IPv6 CE router MUST NOT perform IPv4 Network Address Translation (NAT) on IPv4 traffic encapsulated using DS-Lite. |
| `4.5:1` | `advisory-in-context` (never bound Ze): the sentence advises on applying a rule stated elsewhere and adds no obligation of its own | advisory: the sentence names the level RFC 6204 gave S-2. The requirement itself reads "S-2: The IPv6 CE router SHOULD support ingress filtering in accordance with BCP 38 [RFC2827].", so the MUST is not an obligation of this document | Note that this requirement was downgraded from a MUST from RFC 6204 due to the difficulty of implementation in the CE router and the feature's redundancy with upstream router ingress filtering. |

## Superseded

No document obsoletes RFC 7084, so its obligations are stated where they were written.
