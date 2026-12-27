# MEF 70.2 requirement ledger

Which numbered requirement of MEF 70.2 (October 2023, 181 numbered MUSTs) Ze has
to act on, and which child spec owns it. Descriptions are our own words. The
source is <https://www.mplify.net/wp-content/uploads/MEF-70.2.pdf>, read
2026-12-27; the PDF is copyrighted and is not stored here.

MEF 70.2 describes a service agreed between a provider and a customer. Many of
its requirements bind that agreement, not the router. "Contract" marks those:
Ze may help record them, but no router behavior satisfies them.

Child numbers: 1 underlays and sites, 2 application flows and zones, 3 policy
and path selection, 4 Internet breakout, 5 performance, bandwidth and topology.

How zones, applications, and assignments are written with the `policy` words Ze
already has is in `docs/research/sdwan-design.md`. "None" below means no MEF concept by
that name, not that nothing in Ze can express it.

"Today" reflects code-verified checks on 2026-12-27 (not only docs). Each owning
spec proves its own rows with tests.

## Router behavior

| Requirements | What it asks | Today | Child |
|--------------|--------------|-------|-------|
| R1 to R3 | An access port belongs to one customer and one service | No concept of a service | 1 |
| R4, R5 | A WAN attachment, and a private WAN, belongs to one service | No concept | 1 |
| R6 | At least one tunnel between two sites that talk directly | Tunnels exist; nothing groups them by site or enforces underlay pinning | 1 |
| R7 | A bandwidth limit is at least its commitment | - | 5 |
| R8 | Nothing is delivered to a port that cannot reach the destination | Ordinary routing | 3 |
| R9 to R11, D1 | Packets cross unchanged except the listed header fields; source-routed IPv4 should be dropped | Not verified for every tunnel kind | 3 |
| R12 | Names are printable ASCII | Usual for Ze names, to confirm | 1 |
| R19 to R24 | Zones are named, do not overlap, at most one default zone; a source in no zone is dropped; a packet's zone comes from its source address | `policy address-group` exists, with no zone-overlap check, no default-zone concept, and no drop on unmatched source | 2 |
| R25 | Packets from the Internet belong to the reserved zone Internet | None | 4 |
| R26, R103 to R107 | Shape and uniqueness of policy assignments | None | 2 |
| R27 to R31 | Named topologies, full mesh or hub and leaf | None | 5 |
| R32 to R34 | Policy names and criteria appear once; ingress and egress criteria do not mix | None | 3 |
| R35 | ENCRYPTION, INTERNET-BREAKOUT, and PUBLIC-PRIVATE are supported | None | 3, 4 |
| D3 | Ten further criteria should be supported | None | 3, 4, 5 |
| R38 | A packet with no path that meets its policy is dropped | `policy route` falls through to the main table; Linux discard routes have no per-reason packet counters without a sink mechanism | 3 |
| R39 to R41 | Encryption: always, on public links only, or not considered | None (and GRE-over-IPsec is not distinguished from plain GRE by tunnel kind alone) | 3 |
| R42, R43 | Private links only, or not considered | None | 3 |
| R44 to R46 | Flat-rate only, usage-based only, or not considered | None | 3 |
| R47 to R51 | A topology limits which sites a flow can reach | None | 5 |
| R52, R53, R57 | Breakout enabled forwards Internet traffic; disabled drops it; disabled is the default | None | 4 |
| R54, R55 | For local breakout only bandwidth, billing, and ingress security still apply; overlay criteria (encryption, public/private, topology) are ignored for breakout traffic while still governing site-bound traffic of the same policy | None | 4 |
| R56 | With breakout enabled nowhere on a port, traffic from the Internet to it is dropped | Operator firewall only; enforced by `ze_sdwan` guard in Child 4 | 4 |
| R58 to R62 | Which zones a flow may reach. A policy that says nothing allows only its own zone | None (must be validated across SD-WAN rules, not assumed from mere presence of `destination-address`) | 2, 3 |
| R63 to R65 | A backup link is used only when no other path exists, and only by policies that allow it. The default is not allowed | None | 3 |
| R66, R67, D4 | Business importance decides who loses under congestion | None | 5 |
| R68 to R76, O1, O2, D5, D6 | Performance orders the paths, with a threshold, a ceiling, and optional remediation | SLA specs (`spec-sla-1`, `spec-sla-3`) are ready, no code yet | 5 |
| R77, R79 to R83, D2, O3 to O5 | Bandwidth commitment and limit per flow, metered after the policy decision | `traffic-control` exists per interface | 5 |
| R84, R87 | Security criteria default to none | - | 3 |
| R85, R86, R114, R115 | An egress policy may drop a flow at the destination port; the default is to deliver | Operator firewall only; Child 3 decides whether `ze_sdwan` enforces or validates egress drop | 3 |
| R88 to R93 | Names of flow definitions and groups | None | 2 |
| R94 to R96 | All criteria of a definition match; first definition wins; unmatched packets are dropped | `policy route` falls through to main; default discard must not break local control traffic (IPv6 ND, DHCP) | 2 |
| R97 | Match on IPv4 and IPv6 addresses, protocol, DSCP, ports, a named application, and any | `policy route` has no DSCP and no named application; firewall `MatchDSCP` is IPv4-only today | 2 |
| R98 | A named application is documented for the customer | None | 2 |
| R99 | "any" stands alone in a definition | None | 2 |
| D7 | EtherType, and address or port in either direction, should be supported | None | 2 |
| R109 to R113 | Assignment precedence; no assignment drops; `block` drops | None (flattened into rule order in `policy route`; Child 2 verifies precedence rules) | 2, 3 |
| R116 to R118 | Address translation for breakout, with exceptions | NAT (`masquerade` / `exclude`) exists in the firewall, not tied to breakout or stateful multi-WAN pinning | 4 |
| R141, R142 | Routes to other sites have administrative distance 200; the lowest distance wins | Only `ibgp` defaults to 200 (`ze-rib-conf.yang`). Overlay routes learned via eBGP (20), OSPF (110), IS-IS (115), or static (10) do NOT get distance 200 today | 1 |
| R178 | A link with breakout disabled carries nothing but tunnels between sites | None; requires `ze_sdwan` egress enforcement in Child 4 | 4 |
| R179 to R181 | Definitions of one-way delay, delay variation, and loss | None. Planned ICMP probes measure round trips; STAMP (`spec-sla-2-stamp.md`, skeleton) plus synchronized clocks (NTP/PTP) are needed for true one-way delay | 5 |

R97 makes the IPv6 criteria optional for an IPv4-only service, and the reverse.

## Access port behavior

Mostly ordinary router functions. Child 1 confirms each one against Ze.

| Requirements | What it asks | Expected in Ze |
|--------------|--------------|----------------|
| R121 to R126, D8 | Ethernet frames, untagged or one VLAN, maximum frame at least 1522 | Present, to confirm |
| R127 to R138 | IPv4 static or DHCP, IPv6 static, DHCP, or SLAAC | IPv4 DHCP server and router advertisements are present. A DHCPv6 server is a skeleton spec (`spec-dhcpv6-server`) |
| R139, R140 | Routing protocol list; connected prefixes are routed | Present, to confirm |
| R143 to R149 | BGP to the customer: four-octet AS, MD5, communities | Present, to confirm |
| R150 to R152 | Route flap damping when agreed, none otherwise | Ze excludes damping by design. Compliant while the agreed value is None, which is how Ze must be described |
| R153 | AS override when agreed | `as-override` exists |
| R154 | OSPFv2 and OSPFv3 | Present |

## Contract only

R13 to R18, R36, R37, R78, R100 to R102, R108, R119, R120, R155 to R177.
Identifiers unique across the provider, agreements on outages, availability, and
repair time, and the values exchanged about each underlay. Ze can export the
data that proves availability; the agreement is the provider's.

R170 and R171 define which links count as public. Ze cannot detect it, so the
operator states it (Child 1).

## Not covered

- MEF 105 (measurement and readiness tests, 36 numbered MUSTs): not walked yet.
  Child 5 owes the walk before its design is agreed.
- MEF 88 (security): the PDF was not found at the address tried. Not walked.
- MEF 90.2 (certification tests): a draft; only the published blueprint was
  skimmed. It adds voice and video quality tests under loss, delay, reordering,
  and link failure.
