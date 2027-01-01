# freeRtr vs Ze: Comparative Architecture Analysis

Reviewed 28 December 2026 by Claude Opus 5.6, an AI model, against freeRtr 1b42821451 (2026-12-28) and Ze 171c10d1f0. It read source and ran neither.

Every report was checked by reading source. No test, lab or benchmark was run for them, so nothing here says which router is faster or that a feature passes today. Ze is pre-release.

We welcome corrections: [report one on GitHub](https://github.com/ze-software/ze/issues).

## 1. Introduction

freeRtr and Ze are both router operating systems. freeRtr is a long-standing Java project that implements a very wide range of protocols and can forward packets itself. Ze is a younger Go project that runs its own routing protocols and programs the Linux kernel or VPP to forward packets.

These 25 reports compare how the two are built, one area at a time. The question they ask is which design choice serves an operator in which situation, not which project is larger. Each report describes freeRtr's approach, Ze's approach and the trade-offs between them.

## 2. Project Identity

| Dimension | freeRtr | Ze |
|---|---|---|
| Language | Java | Go |
| Scope | Router OS, control and data plane | Router OS, control plane over Linux or VPP forwarding |
| Main source | 977 Java files, about 452,000 lines | 11,385 Go files outside tests, about 2.9 million lines, development tooling included |
| Scenario tests | 4,530 `cfg/*.tst` | 4,350 `test/**/*.ci`, 261 `.et`, plus multi-node labs |
| Forwarding | Its own Java forwarder, with DPDK, XDP, P4 and others outside the process | Linux kernel or VPP |
| Maturity | Long history, 19,000-line changelog | Pre-release |

Line and file counts measure size, not quality, and the test formats differ too much for the counts to be compared.

## 3. Architecture

| Topic | freeRtr | Ze | Report |
|---|---|---|---|
| Interfaces | Layers snap together through `ifcUp` and `ifcDn` | A backend interface programs Linux or VPP | [01](https://github.com/ze-software/ze/blob/main/docs/research/freertr/01-interface-layering.md) |
| VRF | Nearly every service takes its VRF's objects | Network instances: experimental, partial. Unsupported use is refused at commit | [02](https://github.com/ze-software/ze/blob/main/docs/research/freertr/02-vrf-structural-isolation.md) |
| Registry | Global lists in `cfgAll` | Registration at start, then sealed | [03](https://github.com/ze-software/ze/blob/main/docs/research/freertr/03-registry-patterns.md) |
| Concurrency | Two threads per BGP neighbour, one compute thread per process. Virtual threads are optional | Workers and channels | [04](https://github.com/ze-software/ze/blob/main/docs/research/freertr/04-thread-models.md) |
| Wire encoding | One packet object through every layer, reused per BGP session | Bounded buffers written at an offset | [05](https://github.com/ze-software/ze/blob/main/docs/research/freertr/05-wire-encoding.md) |
| Sending to peers | Sends the difference between tables | Forwards messages | [04](https://github.com/ze-software/ze/blob/main/docs/research/freertr/04-thread-models.md), [20](https://github.com/ze-software/ze/blob/main/docs/research/freertr/20-zero-copy.md) |
| Attributes | One rich object per route | Pooled and shared by content | [06](https://github.com/ze-software/ze/blob/main/docs/research/freertr/06-data-structures.md), [21](https://github.com/ze-software/ze/blob/main/docs/research/freertr/21-attribute-pools.md) |
| Extension | In-process classes | Plugins, optionally out of process and in any language | [25](https://github.com/ze-software/ze/blob/main/docs/research/freertr/25-plugin-isolation.md) |

The deepest difference is how updates reach a peer. A freeRtr peer that falls behind naturally skips intermediate states, because it is sent the difference with the current table. Ze queues messages and reuses received bytes. That saves encoding work, but a slow peer needs special handling.

## 4. CLI, Configuration and Tests

- **CLI.** freeRtr has 34 output filters that work on lines of text. Ze has 29 operators that work on structured answers. [07](https://github.com/ze-software/ze/blob/main/docs/research/freertr/07-cli-philosophy.md), [08](https://github.com/ze-software/ze/blob/main/docs/research/freertr/08-help-completion.md), [09](https://github.com/ze-software/ze/blob/main/docs/research/freertr/09-output-formatting.md)
- **Configuration.** freeRtr checks and applies each line at Enter, with optional buffering, rollback and an optional lock. Ze validates a whole candidate, detects conflicts between editors and commits it as one. [10](https://github.com/ze-software/ze/blob/main/docs/research/freertr/10-config-mode.md), [22](https://github.com/ze-software/ze/blob/main/docs/research/freertr/22-live-validation.md), [23](https://github.com/ze-software/ze/blob/main/docs/research/freertr/23-concurrent-editing.md)
- **Sessions.** Both have command authorisation. freeRtr can list, message and disconnect other users' sessions. Ze keeps pending changes after a lost connection. [11](https://github.com/ze-software/ze/blob/main/docs/research/freertr/11-session-error-handling.md)
- **Tests.** freeRtr describes a topology and its expected reachability in one text file, and tests against IOS XE, IOS XR, Junos and FRR. Ze tests exact wire bytes, and adds fuzzing, chaos and mutation testing. It also has multi-node labs, some with freeRtr as the peer. [12](https://github.com/ze-software/ze/blob/main/docs/research/freertr/12-testing.md), [24](https://github.com/ze-software/ze/blob/main/docs/research/freertr/24-et-testing.md)

## 5. Protocols, Services and Hardware

| Topic | freeRtr | Ze | Report |
|---|---|---|---|
| POLKA | Yes | None | [13](https://github.com/ze-software/ze/blob/main/docs/research/freertr/13-polka.md) |
| RIFT | Yes, without disaggregation | None | [14](https://github.com/ze-software/ze/blob/main/docs/research/freertr/14-rift.md) |
| Post-quantum | Own ML-KEM and ML-DSA code, IKE included | Library ML-KEM hybrid in SSH and TLS. None in IKE | [15](https://github.com/ze-software/ze/blob/main/docs/research/freertr/15-post-quantum.md) |
| BIER | OSPF, IS-IS and BGP | None, and no multicast forwarding | [16](https://github.com/ze-software/ze/blob/main/docs/research/freertr/16-bier.md) |
| Data planes | One export protocol for many engines | Kernel and VPP backends | [17](https://github.com/ze-software/ze/blob/main/docs/research/freertr/17-multi-dataplane.md) |
| P4 | BMv2 and Tofino programs | A stub that logs routes and programs no switch | [18](https://github.com/ze-software/ze/blob/main/docs/research/freertr/18-p4-integration.md) |
| Services | 89 | Fewer, compared one by one | [19](https://github.com/ze-software/ze/blob/main/docs/research/freertr/19-service-set.md) |

## 6. Where Each Design Helps

### freeRtr

- **VRF coverage.** Nearly every service works in any VRF. In Ze, LDP, RSVP-TE, VRRP, DHCP, L2TP, IPsec and most non-unicast BGP families run only in the default instance.
- **Multicast forwarding.** freeRtr has PIM, IGMP, MLD and BIER. Ze has none of them.
- **Services.** Among those not found in Ze: DHCPv6 server, NTP server, SNMP, TWAMP, PCEP and an RPKI cache server. This rests mostly on keyword searches.
- **Interop breadth.** freeRtr is tested against Cisco and Juniper images. Ze's labs have no such peers.
- **Encapsulations and switch hardware.** freeRtr has many more of the first, and drives Tofino.
- **IKE post-quantum key exchange.** freeRtr has it, Ze does not.
- **CLI details.** freeRtr accepts command abbreviations and can message other users. Ze does neither.

### Ze

- Whole-candidate validation, conflict detection between editors, and authorship for each change.
- Refusing at commit what the data plane or instance cannot do, with the reason and a fix.
- Attribute sharing by content, and bounded buffers with back-pressure.
- Plugins outside the process and in other languages, and features that compile out.
- Exact wire-byte tests, fuzzing, chaos and mutation testing.
- Cryptography from maintained libraries.
