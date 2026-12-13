# RIPE Best Common Practices Onboarding and Ze Default-Behavior Assessment

This note catalogues all 20 documents published under the
[RIPE Best Common Practices](https://www.ripe.net/publications/docs/ripe-documents/best-common-practices/)
category (captured as Markdown under `standards/reference/ripe/` and indexed in
`standards/reference/ripe/INDEX.tsv`) and evaluates which recommendations Ze should adopt
as default behavior even when no RFC requires them.

None of these documents are wire-protocol standards and none are enrolled in
the RFC conformance ledger (`standards/reference/README.md`).

## Complete catalog (all 20 RIPE BCP documents)

| Document | Title | Date | RIPE state | Ze relevance | Local copy |
|----------|-------|------|------------|--------------|------------|
| RIPE-823 | DNS Resolver Recommendations | 2024-05-01 | Published | **High (DNS resolver)** | `standards/reference/ripe/ripe-823.md` |
| RIPE-772 | Requirements For IPv6 in ICT Equipment | 2021-12-14 | Published (updates RIPE-501, RIPE-554) | **High (Router / Firewall / IPv6 defaults)** | `standards/reference/ripe/ripe-772.md` |
| RIPE-759 | Architectural Considerations for IoT Device Security in the Home | 2021-04-16 | Published | Low (home Wi-Fi / IoT onboarding: DPP, BRSKI, MUD) | `standards/reference/ripe/ripe-759.md` |
| RIPE-706 | Mutually Agreed Norms for Routing Security (MANRS) Implementation Guide | 2018-06-07 | Published | **High (BGP filtering, IRR, RPKI, anti-spoofing)** | `standards/reference/ripe/ripe-706.md` |
| RIPE-690 | IPv6 prefix assignment for end-users - persistent vs non-persistent, and what size to choose | 2017-10-16 | Published | **High (DHCPv6-PD, L2TP/PPPoE IPv6 subscriber defaults)** | `standards/reference/ripe/ripe-690.md` |
| RIPE-631 | IPv6 Troubleshooting for Residential ISP Helpdesks | 2015-02-23 | Published | Out of NOS scope (ISP helpdesk triage procedures) | `standards/reference/ripe/ripe-631.md` |
| RIPE-580 | RIPE Routing Working Group Recommendations on Route Flap Damping | 2013-01-07 | Published (updates RIPE-178, RIPE-210, RIPE-229, RIPE-378) | **High (BGP RFD — Ze excludes RFD per RIPE-378)** | `standards/reference/ripe/ripe-580.md` |
| RIPE-554 | Requirements for IPv6 in ICT Equipment | 2012-06-04 | Obsoleted by RIPE-772 | Superseded by RIPE-772 | `standards/reference/ripe/ripe-554.md` |
| RIPE-501 | Requirements For IPv6 in ICT Equipment | 2010-11-20 | Obsoleted by RIPE-554, RIPE-772 | Superseded by RIPE-772 | `standards/reference/ripe/ripe-501.md` |
| RIPE-432 | Network Hygiene Pays Off - The Business Case for IP Source Address Verification | 2008-05-09 | Published | Medium (rationale for RIPE-431 anti-spoofing) | `standards/reference/ripe/ripe-432.md` |
| RIPE-431 | RIPE Anti-Spoofing Task Force HOW-TO | 2008-05-09 | Published | **High (uRPF, BCP 38, martian/bogon filtering)** | `standards/reference/ripe/ripe-431.md` |
| RIPE-409 | Good Practice In Minimising Email Abuse | 2007-06-06 | Published (updates RIPE-206) | Out of NOS scope (SMTP / email anti-abuse) | `standards/reference/ripe/ripe-409.md` |
| RIPE-399 | RIPE Routing Working Group Recommendations on Route Aggregation | 2006-12-18 | Published | **High (BGP aggregation, NO_EXPORT, NOPEER)** | `standards/reference/ripe/ripe-399.md` |
| RIPE-378 | RIPE Routing Working Group Recommendations On Route-flap Damping | 2006-05-10 | Obsoleted by RIPE-580 | **High (Followed: Ze excludes RFD; §5.0 flap stats open)** | `standards/reference/ripe/ripe-378.md` |
| RIPE-351 | De-Bogonising New Address Blocks | 2005-10-06 | Published | **Medium (Bogon filter freshness invariant)** | `standards/reference/ripe/ripe-351.md` |
| RIPE-206 | Good Practice For Combating Unsolicited Bulk Email | 2000-03-07 | Obsoleted by RIPE-409 | Out of NOS scope (email / superseded) | `standards/reference/ripe/ripe-206.md` |
| RIPE-203 | Recommendations for DNS SOA Values | 1999-06-07 | Published | Medium (authoritative DNS SOA defaults in GeoDNS) | `standards/reference/ripe/ripe-203.md` |
| RIPE-192 | Simple DNS Configuration Example | 1999-02-06 | Published | Low (legacy BIND 8 zone file examples) | `standards/reference/ripe/ripe-192.md` |
| RIPE-114 | Taking Care Of Your Domain | 1994-05-06 | Published | Out of NOS scope (1994 domain administration advice) | `standards/reference/ripe/ripe-114.md` |
| RIPE-063 | RIPE Recommendation on Operational Contacts | 1992-06-02 | Published | Out of NOS scope (NOC email role conventions) | `standards/reference/ripe/ripe-063.md` |

## Candidate default behaviors for Ze

Each row below is a concrete practice from the Ze-relevant RIPE BCPs that is
either optional in RFCs or non-RFC operational guidance, presented so the owner
can decide whether to adopt it as Ze's default behavior.

### BGP and routing security (RIPE-378, RIPE-580, RIPE-399, RIPE-351, RIPE-706)

| ID | Source | Candidate default behavior | Current Ze behavior and default | Trade-off / owning spec |
|----|--------|----------------------------|---------------------------------|-------------------------|
| BGP-1 | RIPE-378 §4.0 / RIPE-580 | Keep BGP route-flap dampening disabled/excluded (follow RIPE-378 rather than RIPE-580's high-threshold RFD) | **Already decided:** Ze excludes RFD including opt-in (`docs/architecture/bgp/interface-event-reactions.md`, `spec-bcp194-5-damping`). | Decided on 2026-12-02. RIPE-378 §5.0's read-only prefix flap statistics remain an open candidate. |
| BGP-2 | RIPE-706 §5.2 | Reject RPKI Invalid routes by default once `bgp-rpki` is configured | `rpki action invalid` defaults to `accept` (`internal/component/bgp/plugins/rpki/yang/ze-rpki.yang`), which matches NCSC §13.2 Phase 1 monitor mode. | Switching default to `reject` protects operators immediately, while `accept` / `log-only` avoids surprise drops on first enable. |
| BGP-3 | RIPE-399 §6.4.2, §7.4 | Honor well-known `NOPEER` (RFC 3765) automatically on bilateral `peer` role sessions | Ze parses and propagates `nopeer`, and `filter_community` / `wireu/wellknown.go` do not suppress `NOPEER` automatically on `peer`-role eBGP sessions. | Safe default when RFC 9234 `role peer` is explicitly declared; matches RFC 3765 intent without touching peers without a role. |
| BGP-4 | RIPE-399 §7.1–7.3 | Install a discard/blackhole route by default when `bgp aggregate` is active | `bgp aggregate` synthesizes the aggregate UPDATE in `internal/component/bgp/plugins/rib/aggregate.go` without auto-installing a local blackhole route in the FIB. | Prevents forwarding loops for unallocated sub-prefixes of the aggregate; needs opt-out leaf if an operator uses a covering route instead. |
| BGP-5 | RIPE-351 §1.0 | Never ship a static unallocated-space bogon list; only IANA special-purpose (`Global: False`) prefixes may ship as static defaults, and any allocated-space filter must auto-expire or refresh | No bogon lists shipped yet; tracked in `plan/post-release/features/spec-bcp194-4-prefix.md`. | Prevents Ze from black-holing newly allocated RIR blocks if a router goes offline from feed updates. |
| BGP-6 | RIPE-706 §3.2, §5.2 | Role-derived default ingress/egress filters (enforce-first-AS, reject private ASNs from non-customers, customer IRR/prefix filtering) | Tracked in `plan/post-release/features/spec-bcp194-2-role-policy.md`, `plan/post-release/features/spec-bcp194-4-prefix.md`, and `plan/post-release/features/spec-irr-filtering-both-directions.md`. | Preserves RFC 8212 default-deny on unconfigured eBGP while giving operators safe defaults once a role is declared. |
<!-- source: internal/component/bgp/plugins/rpki/rpki_config.go -- parseRPKIConfig -->
<!-- source: internal/component/bgp/wireu/wellknown.go -- ScanWellKnown, WellKnown.AllowsEgressTo -->
<!-- source: internal/component/bgp/plugins/rib/aggregate.go -- synthesizeAggregate -->

### DNS resolver (RIPE-823)

Ze's LAN DNS resolver (`internal/plugins/dnsresolver/`) already enforces key
RIPE-823 baselines by default: disabled until enabled (`enabled false`),
wildcard listeners (`0.0.0.0`, `::`) refused, `allow-from` required (preventing
accidental open resolvers), UDP+TCP served together, and `cache max-ttl` capped
at 86400 s (1 day).
<!-- source: internal/plugins/dnsresolver/yang/ze-dns-resolver-conf.yang -- container dns-resolver, list listener, uses policy:source-access, container cache -->
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- grouping source-access, leaf-list allow-from -->
<!-- source: internal/plugins/dnsresolver/source_access.go -- requireAddress -->

| ID | Source | Candidate default behavior | Current Ze behavior and default | Trade-off / owning spec |
|----|--------|----------------------------|---------------------------------|-------------------------|
| DNS-1 | RIPE-823 (DNSSEC Validation) | Enable DNSSEC validation by default once implemented | Forwarding-only today; no DNSSEC validation (`ze-dns-resolver-conf.yang`). Tracked in `plan/post-release/features/spec-dns-resolver-dnssec-validation.md`. | High security win; requires current root KSK trust anchor and valid system clock (NTP). |
| DNS-2 | RIPE-823 (QNAME Minimisation) | Enable QNAME minimisation (RFC 7816) by default when recursive mode ships | Recursive mode not yet shipped; tracked in `plan/post-release/features/spec-dns-resolver-recursion.md`. | Strong privacy improvement with minimal compatibility risk when relaxed fallback is used. |
| DNS-3 | RIPE-823 (Packet Fragmentation Avoidance) | Cap EDNS0 UDP payload size at 1232 octets by default and set DF / avoid fragmentation | No EDNS0 fragmentation-avoidance cap configured in `dnsresolver`. | Avoids IPv6/IPv4 UDP fragmentation drops; matches DNS Flag Day 2020 and draft-ietf-dnsop-avoid-fragmentation. |
| DNS-4 | RIPE-823 (ANY Queries) | Limit `ANY` query responses by default (RFC 8482: HINFO or minimal/TC=1) | No `ANY` query limiting in `dnsresolver`. | Prevents DNS reflection/amplification even from misconfigured internal clients. |
| DNS-5 | RIPE-823 (Extended DNS Errors) | Emit Extended DNS Errors (RFC 8914) by default on `SERVFAIL` / refused / validation failures | Not emitted today. | Improves operator troubleshooting with zero impact on clients that ignore EDNS0 EDE options. |
| DNS-6 | RIPE-823 (TTL-based Record Pre-Fetch) | Enable cache pre-fetch for expiring hot records by default | Not implemented today. | Improves latency for busy LANs with modest background query volume. |
| DNS-7 | RIPE-823 ((D)DoS Measures) | Set a non-zero default `limit per-client-rate` (e.g. conservative QPS cap) | `limit per-client-rate` defaults to `0` (unlimited) in `ze-dns-resolver-conf.yang`. | Protects the router CPU from a runaway LAN client, though a too-low default could throttle busy NAT gateways behind Ze. |
| DNS-8 | RIPE-823 (Encrypted DNS) | Support DoT / DoH / DoQ upstream forwarding (and optional client-side DoT) | Port 853 is explicitly refused today because only cleartext DNS is implemented (`ze-dns-resolver-conf.yang`). | Valuable post-release feature for privacy over untrusted WAN links; opt-in per upstream server. |
<!-- source: internal/plugins/dnsresolver/yang/ze-dns-resolver-conf.yang -- container limit, leaf per-client-rate -->

### IPv6 equipment requirements and subscriber prefix delegation (RIPE-772, RIPE-690)

| ID | Source | Candidate default behavior | Current Ze behavior and default | Trade-off / owning spec |
|----|--------|----------------------------|---------------------------------|-------------------------|
| V6-1 | RIPE-690 §1, §4.2 | Default DHCPv6-PD delegation size to `/56` (or `/48`) and warn/refuse prefixes longer than `/56` unless explicitly overridden | DHCPv6 server and L2TP IPv6 subscriber PD are post-release (`plan/post-release/features/spec-dhcpv6-server.md`, `plan/post-release/features/spec-l2tp-ipv6-subscriber.md`). | Prevents broken CPE LAN subnetting and future renumbering; allows explicit override for cellular/special cases. |
| V6-2 | RIPE-690 §1, §5 | Default DHCPv6-PD / subscriber IPv6 prefix assignment to persistent leases (same prefix across reconnects/reboots) | Same owning specs as V6-1. | Avoids stale-prefix IPv6 blackholing after CPE power outages and eliminates dynamic-prefix legal logging overhead. |
| V6-3 | RIPE-690 §4.1 | Default subscriber WAN link numbering to `/64` from a dedicated GUA pool and warn against ULA on WAN links | Same owning specs as V6-1. | Avoids PMTUD breakage from ULA source addresses and CPE incompatibilities with unnumbered or stolen-`/64` WAN links. |
| V6-4 | RIPE-772 §2, §4.4, §5 | Dual-stack / IPv6-only parity by default: every service accepts IPv6 listeners/targets, prints canonical RFC 5952 notation, supports `/127` inter-router links (RFC 6164), and operates without IPv4 | Ze uses `netip.Addr` (RFC 5952 canonical output) and supports IPv6 across BGP, OSPFv3, IS-IS, VRRPv3, firewall, and interfaces; some subsystems still have IPv6 gaps tracked in post-release specs (e.g. `spec-ike-ipv6-transport.md`, `spec-dhcpv6-server.md`). | Good architectural invariant for all new components and defaults. |
| V6-5 | RIPE-772 §4.4 (RFC 6980, RFC 8200) | Drop fragmented IPv6 Neighbor Discovery packets (RFC 6980) and Routing Header Type 0 by default in the firewall / kernel baseline | Linux kernel drops RH0 by default; RFC 6980 fragmented-ND filtering is not explicitly enforced in Ze's firewall baseline. | Low risk and aligns with IPv6 Ready Logo / RIPE-772 mandatory router requirements. |

### Anti-spoofing and source address validation (RIPE-431, RIPE-432, RIPE-706)

| ID | Source | Candidate default behavior | Current Ze behavior and default | Trade-off / owning spec |
|----|--------|----------------------------|---------------------------------|-------------------------|
| SAV-1 | RIPE-431 §4.2, §6.2; RIPE-706 §3.2 | Enable `rpf-check strict` by default on single-homed subscriber/access interfaces (L2TP, PPPoE, DHCP server LANs) | Interface `rpf-check` defaults to `disable` (`internal/component/iface/yang/ze-iface-conf.yang`). | Safe and high-value on single-homed subscriber links where traffic is symmetric; must stay opt-in (or `loose`) on transit/peering links where asymmetric routing is normal. |
| SAV-2 | RIPE-431 §4.2, NCSC §14 | Add `loose-ignore-default` mode to `rpf-check` | `rpf-check loose` accepts any source when a default route exists (`docs/guide/configuration.md`). | Needed at internal network boundaries that carry a default route (same gap noted in `docs/research/ncsc-bgp-technical-paper.md`). |
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- leaf rpf-check -->

### Authoritative DNS SOA defaults (RIPE-203)

| ID | Source | Candidate default behavior | Current Ze behavior and default | Trade-off / owning spec |
|----|--------|----------------------------|---------------------------------|-------------------------|
| SOA-1 | RIPE-203 §3–4 | Review GeoDNS default SOA `Expire` timer (ensure `Expire > Refresh > Retry`, or adopt RIPE-203 `Refresh 86400 / Retry 7200 / Expire 3600000` for static zones) | `internal/plugins/geodns/config.go` sets defaults `Contact: "hostmaster"`, `Refresh: 3600`, `Retry: 600`, `Expire: 300`, `Minimum: 300`. | GeoDNS does not serve zone transfers (AXFR/IXFR are out of scope per `ai/META-DECISIONS-SITUATIONAL.md`), so Refresh/Retry/Expire affect no secondary, yet `Expire (300) < Refresh (3600)` looks anomalous to DNS linters and operators inspecting SOA records. |
<!-- source: internal/plugins/geodns/config.go -- soaConfig, parseConfig -->
