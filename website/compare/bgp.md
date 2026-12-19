# BGP implementation comparison

A feature comparison of open source BGP daemon implementations. This page keeps the BGP-specific matrix separate from the full Network OS comparison. It also carries an OSPF table against FRR and BIRD, the two other daemons here that implement it.

> **AI-generated comparison.** We apologise for any inaccuracies. We welcome reports of errors or misrepresentations and will correct confirmed mistakes. Please include the affected claim and a source if you have one. [Report a correction on GitHub](https://github.com/ze-software/ze/issues).

The projects are under active development, so check their current documentation before making decisions. Rows link to upstream source where possible and favour official feature documentation when a source link is impractical. A `No` or `Partial` entry reflects what the cited evidence supports.


<div class="compare-tools" data-compare-filter>
  <label class="compare-field">Find in this page
    <input type="search" data-compare-search autocomplete="off" placeholder="AFI/SAFI, RPKI, BMP, ADD-PATH, best-path..." />
  </label>
  <label class="compare-field">Section
    <select data-compare-section>
      <option value="">All sections</option>
    </select>
  </label>
  <p class="compare-status" data-compare-status aria-live="polite"></p>
</div>

## Overview

|  | Ze | <span class="concept-software">BIRD 3</span> | <span class="concept-software">BIRD 2</span> | <span class="concept-software">FRR</span> | <span class="concept-software">OpenBGPd</span> | <span class="concept-software">GoBGP</span> | <span class="concept-software">bio-rd</span> | <span class="concept-software">ExaBGP</span> | <span class="concept-software">RustyBGP</span> | <span class="concept-software">rustbgpd</span> | <span class="concept-software">freeRtr</span> |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Language | Go | C | C | C | C | Go | Go | Python | Rust | Rust | Java |
| License | AGPL 3.0 | GPL 2.0+ | GPL 2.0+ | GPL 2.0 | ISC | Apache 2.0 | Apache 2.0 | BSD 3-Clause | Apache 2.0 | MIT | Free |
| Primary interface | CLI, SSH, REST, gRPC | CLI | CLI | CLI | CLI | gRPC | gRPC | CLI, API | gRPC | gRPC | CLI |
| First release | 2026 | 2024 | 1998 | 2017 | 2004 | 2014 | 2018 | 2010 | 2019 | 2026 | 2012 |
| Multithreaded | Yes | Yes | No | No | Yes | Yes | Yes | No | Yes | Yes | Yes |
| Multithread model | Goroutines | Cooperative threads | -- | -- | 3-process | Goroutines | Goroutines | -- | Multi-core | Tokio | Per-peer |
| Plugin architecture | Yes | No | No | No | No | No | No | No | No | No | No |
| YANG-modeled config | Yes | No | No | Partial | No | No | No | No | No | No | No |

## Address Families

| AFI/SAFI | Ze | <span class="concept-software">BIRD 3</span> | <span class="concept-software">BIRD 2</span> | <span class="concept-software">FRR</span> | <span class="concept-software">OpenBGPd</span> | <span class="concept-software">GoBGP</span> | <span class="concept-software">bio-rd</span> | <span class="concept-software">ExaBGP</span> | <span class="concept-software">RustyBGP</span> | <span class="concept-software">rustbgpd</span> | <span class="concept-software">freeRtr</span> |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| IPv4 Unicast | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes |
| IPv6 Unicast | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes |
| IPv4 Multicast | Yes | Yes | Yes | Yes | No | Yes | No | No | No | No | Yes |
| IPv6 Multicast | Yes | Yes | Yes | Yes | No | Yes | No | No | No | No | Yes |
| IPv4 Labeled Unicast | Yes | No | No | Yes | No | Yes | No | Yes | No | No | Yes |
| IPv6 Labeled Unicast | Yes | No | No | Yes | No | Yes | No | Yes | No | No | Yes |
| VPNv4 (RFC 4364) | Yes | Yes | Yes | Yes | Yes | Yes | No | Yes | No | No | Yes |
| VPNv6 | Yes | Yes | Yes | Yes | Yes | Yes | No | Yes | No | No | Yes |
| L2VPN EVPN (RFC 7432) | Yes | Yes | Yes | Yes | No | Yes | No | Yes | No | No | Yes |
| L2VPN VPLS | Yes | No | No | No | No | Yes | No | Yes | No | No | Yes |
| IPv4 FlowSpec (RFC 8955) | Yes | Yes | Yes | Yes | Yes | Yes | No | Yes | No | Yes | Yes |
| IPv6 FlowSpec | Yes | Yes | Yes | Yes | Yes | Yes | No | Yes | No | Yes | Yes |
| VPN FlowSpec | Yes | No | No | No | No | Yes | No | No | No | No | Yes |
| BGP-LS (RFC 7752) | Decode (40 TLVs) | No | No | No | No | Yes | No | Decode | No | No | Yes |
| SR Policy | Yes | No | No | No | No | Yes | No | No | No | No | Partial |
| IPv4/IPv6 MUP | Yes | No | No | No | No | Yes | No | No | No | No | Yes |
| IPv4/IPv6 MVPN | Decode | No | No | No | No | No | No | No | No | No | Yes |
| IPv4 RTC (RFC 4684) | Decode | No | No | No | No | No | No | Yes | No | No | Yes |

## Core Protocol

| Feature | Ze | <span class="concept-software">BIRD 3</span> | <span class="concept-software">BIRD 2</span> | <span class="concept-software">FRR</span> | <span class="concept-software">OpenBGPd</span> | <span class="concept-software">GoBGP</span> | <span class="concept-software">bio-rd</span> | <span class="concept-software">ExaBGP</span> | <span class="concept-software">RustyBGP</span> | <span class="concept-software">rustbgpd</span> | <span class="concept-software">freeRtr</span> |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| RFC 4271 FSM | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes |
| 4-byte ASN (RFC 6793) | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes |
| AS notation, asplain/asdot/asdot+ (RFC 5396) | Yes | ? | ? | Yes | ? | ? | ? | ? | ? | ? | ? |
| Capability negotiation | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes |
| Route Refresh (RFC 2918) | Yes | Yes | Yes | Yes | Yes | Yes | No | Yes | No | Yes | Yes |
| Enhanced Route Refresh (RFC 7313) | Yes | Yes | Yes | Yes | Yes | No | No | Yes | No | Yes | Yes |
| Graceful Restart (RFC 4724) | Yes | Yes | Yes | Yes | Yes | Yes | No | Partial | No | Yes | Yes |
| Long-Lived GR (RFC 9494) | Yes | Yes | Yes | Partial | No | Yes | No | No | No | Yes | Yes |
| Notification GR (RFC 8538) | No | No | No | No | Yes | Yes | No | No | No | Yes | No |
| Startup convergence hold (`update-delay`) | Yes | ? | ? | ? | ? | ? | ? | ? | ? | ? | ? |
| Add-Path (RFC 7911) | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Rx only | Yes | Yes |
| Paths-Limit (draft-abraitis) | Yes | No | No | Yes | No | No | No | Yes | No | No | No |
| BFD strict mode (draft-ietf-idr-bgp-bfd-strict-mode) | Yes | ? | ? | Yes | ? | ? | ? | ? | ? | ? | ? |
| Extended Messages (RFC 8654) | Yes | Yes | Yes | Yes | Yes | Yes | No | Yes | No | Yes | Yes |
| Extended Nexthop (RFC 8950) | Yes | Yes | Yes | Yes | Yes | Yes | No | Yes | No | Yes | Yes |
| Route Reflector (RFC 4456) | Yes | Yes | Yes | Yes | Yes | Yes | Yes | No | No | Yes | Yes |
| Confederation (RFC 5065) | No | Yes | Yes | Yes | No | Yes | No | No | No | No | Yes |
| Admin Shutdown (RFC 8203) | Yes | Yes | Yes | Yes | Yes | Yes | Partial | Yes | No | Yes | Partial |
| BGP Roles (RFC 9234) | Yes | Yes | Yes | No | Yes | No | Yes | No | No | No | Partial |
| Prefix Limit (RFC 4486) | Yes | Yes | Yes | Yes | Yes | Yes | No | No | No | Yes | Yes |

**AS notation:** an AS number is accepted in any of the three RFC 5396
notations everywhere in the configuration and in every command, and
`bgp as-notation` picks the one Ze prints. FRR carries the same choice as
`bgp asnotation`.

**BFD strict mode:** the capability holds a BGP session out of Established
until the BFD session to that neighbor is Up, so a session never forms across
a link BFD cannot cross. FRR carries it as `neighbor <peer> bfd strict`. The
other daemons here were not checked for it.

## Cross-Protocol Redistribute

Ze can import connected, static, L2TP, IS-IS and OSPF routes into BGP.
An import names a source under its destination protocol. To select one
address family, match it in a policy statement and apply that statement
to the import. For example, this configuration imports only IPv4 unicast
static routes into BGP.

```ze
bgp {
    router-id 192.0.2.1
    session {
        asn {
            local 65000
        }
    }
}
policy {
    statement V4 {
        rule v4 {
            when {
                family [ ipv4/unicast ]
            }
            action accept
        }
    }
}
redistribute {
    destination bgp {
        import static {
            filters [ V4 ]
            final deny
        }
    }
}
```

In the other direction, `import ibgp` and `import ebgp` select best paths
learned from internal or external peers. Use a BGP import policy to
filter routes when a peer announces them.

`import bgp` names Ze's own Loc-RIB and derives the peer-to-plugin delivery it
depends on, so no second binding is written by hand. A consumer that registers
after a producer emitted is replayed that producer's current set, so the outcome
does not depend on which protocol started first.

IS-IS meshes with BGP in **both** directions, matching the vendor
IGP-BGP mutual-redistribution operators expect. IPv6 rides the same
single-topology SPF tree -- matching one other implementation's single-topology
IS-IS default (that implementation also offers RFC 5120 Multi-Topology, which
Ze does not yet implement).

OSPFv2 meshes with BGP in both directions like IS-IS, exports OSPF routes
into BGP, and injects connected/static/BGP routes as Type 5 AS-External LSAs.
Ze also implements stub, totally-stubby, and NSSA areas (RFC 3101) with
Type 7 origination, translator election, and Type 7 to Type 5 translation.
The RFC 3101 §2.4 border-router default is originated into every attached
NSSA in both address families with no operator leaf, and the same install-side
gates on a received Type 7 default (P-bit clear, summary import suppressed)
apply to both; FRR gates the same origination on
`default-information-originate`.
Per-interface authentication covers simple password, keyed-MD5 (RFC 2328),
HMAC-SHA (RFC 5709), and the RFC 7474 extended-sequence variant, with key
chains for hitless rotation and sequence-number replay protection.

## Policy & Route Manipulation

Ze uses composable in-process `policy { statement <name> }` blocks, alongside
built-in `next-hop:*` steps and optional external `<plugin>:<filter>` plugins,
to filter and modify routes in ordered import and export chains across BGP,
Loc-RIB, IGP export, and `redistribute`. Each direction lists chain members
under `filters` and requires `final accept;` or `final deny;`.

This import policy accepts only `203.0.113.0/24` with the single ASN 65001
in its path and sets the local preference to 200.

```ze
policy {
    prefix-list X {
        entry customer { prefix 203.0.113.0/24; }
    }
    as-path-list Y {
        entry "^65001$";
    }
    statement ALLOW-X-AND-Y {
        rule match-xy {
            when {
                prefix-list X;
                as-path Y;
            }
            set {
                local-preference 200;
            }
            action accept;
        }
    }
}
bgp {
    router-id 192.0.2.1;
    session { asn { local 65000; } }
    filter {
        import {
            filters [ ALLOW-X-AND-Y ];
            final deny;
        }
    }
}
```

Each `statement` holds ordered `rule <name>` entries with optional `when`
conditions (inline `prefix <cidr> { ge; le; }` alongside `prefix-list`,
`as-path` (a reference to an `as-path-list`), `community-match`, `reject-asn`, `as-path-length`, inline
communities, RPKI validation state, and route-source fields), optional
`set`/`del`/`increment`/`decrement` edits, and one of four actions: `accept`,
`deny`, `next`, or `continue`. Because `default` defaults to `continue`,
global `deny` guards, group taggers, and peer allow statements compose cleanly
in ordered chains, with multi-prefix UPDATE splitting when prefixes in one
UPDATE match rules with different attribute edits. External `<plugin>:<filter>`
members speak the versioned, batched `filter-update` RPC contract.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- filter-policy -->
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- list statement -->
<!-- source: internal/component/bgp/policychain/chain.go -- Chain.run, rawOutcome, endFinal -->

| Feature | Ze | <span class="concept-software">BIRD 3</span> | <span class="concept-software">BIRD 2</span> | <span class="concept-software">FRR</span> | <span class="concept-software">OpenBGPd</span> | <span class="concept-software">GoBGP</span> | <span class="concept-software">bio-rd</span> | <span class="concept-software">ExaBGP</span> | <span class="concept-software">RustyBGP</span> | <span class="concept-software">rustbgpd</span> | <span class="concept-software">freeRtr</span> |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Prefix matching (ge/le) | Yes | Yes | Yes | Yes | Yes | Yes | Yes | No | Partial | Yes | Yes |
| AS-path regex | Yes | Yes | Yes | Yes | Yes | Yes | No | No | No | Yes | Yes |
| Standard communities | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes |
| Extended communities | Yes | Yes | Yes | Yes | Yes | Yes | No | Yes | No | Yes | Yes |
| Large communities (RFC 8092) | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes | No | Yes | Yes |
| Community add/remove/replace | Yes | Yes | Yes | Yes | Yes | Yes | Yes | API | No | Yes | Yes |
| MED manipulation (set/inc/dec) | Yes | Yes | Yes | Yes | Yes | Yes | Yes | API | No | Yes | Yes |
| LOCAL_PREF set/inc/dec | Yes | Yes | Yes | Yes | Yes | Yes | Yes | API | No | Yes | Yes |
| AS-path length filter | Yes | Yes | Yes | No | Yes | No | No | No | No | No | No |
| AS-path prepend | Yes | Yes | Yes | Yes | Yes | Yes | Yes | API | No | Yes | Yes |
| Next-hop set/self | Yes | Yes | Yes | Yes | Yes | Yes | Yes | API | No | Yes | Yes |
| RPKI validation match | Yes | Yes | Yes | Yes | Yes | Yes | No | No | Yes | Yes | Yes |
| Neighbor/peer matching | Yes | Yes | Yes | Yes | Yes | Yes | No | No | No | Yes | Yes |
| Named policy definitions | Plugin | Yes | Yes | Yes | Yes | Yes | Yes | No | Partial | Yes | Yes |
| Policy chaining | Yes | Yes | Yes | Yes | Yes | Yes | Yes | No | No | Yes | Yes |
| Custom filter language | No | Yes | Yes | No | Yes | No | No | No | No | No | No |
| External process policy | Yes | No | No | No | No | No | No | Yes | No | No | No |
| Plugin-based policy | Yes | No | No | No | No | No | No | No | No | No | No |

## Security

| Feature | Ze | <span class="concept-software">BIRD 3</span> | <span class="concept-software">BIRD 2</span> | <span class="concept-software">FRR</span> | <span class="concept-software">OpenBGPd</span> | <span class="concept-software">GoBGP</span> | <span class="concept-software">bio-rd</span> | <span class="concept-software">ExaBGP</span> | <span class="concept-software">RustyBGP</span> | <span class="concept-software">rustbgpd</span> | <span class="concept-software">freeRtr</span> |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| TCP MD5 (RFC 2385) | Yes | Yes | Yes | Yes | Yes | Yes | Yes | Yes | No | Yes | Yes |
| TCP-AO (RFC 5925) | No | No | No | No | No | No | No | No | No | No | No |
| GTSM / TTL Security | Yes | Yes | Yes | Yes | Yes | Yes | Partial | Yes | No | Yes | Yes |
| RPKI/RTR (RFC 6810/8210) | Yes | Yes | Yes | Yes | Yes | Yes | No | No | Yes | Yes | Yes |
| ASPA verification | Yes | Yes | Yes | No | Yes | No | No | No | No | Yes | No |
| Private AS removal | Yes | Yes | Yes | Yes | Yes | Yes | No | No | No | Yes | Yes |
| Privilege separation | No | No | No | No | Yes | No | No | No | No | No | No |
| TACACS+ AAA (RFC 8907) | Yes | No | No | Yes | No | No | No | No | No | No | Yes |
| Memory-safe language | Yes | No | No | No | No | Yes | Yes | Yes | Yes | Yes | Yes |

## Monitoring & Observability

| Feature | Ze | <span class="concept-software">BIRD 3</span> | <span class="concept-software">BIRD 2</span> | <span class="concept-software">FRR</span> | <span class="concept-software">OpenBGPd</span> | <span class="concept-software">GoBGP</span> | <span class="concept-software">bio-rd</span> | <span class="concept-software">ExaBGP</span> | <span class="concept-software">RustyBGP</span> | <span class="concept-software">rustbgpd</span> | <span class="concept-software">freeRtr</span> |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Prometheus metrics | Yes | No | No | Yes | No | Yes | Yes | No | No | Yes | No |
| Structured logging (JSON) | Yes | No | No | No | No | No | Yes | No | No | Yes | No |
| BMP (RFC 7854) | Yes | Yes | Yes | Yes | No | Yes | Yes | No | Partial | Yes | Yes |
| MRT dump (RFC 6396) | Yes | Yes | Yes | Yes | Yes | Yes | No | No | Yes | Yes | Yes |
| Writes a pcap of its BGP sessions | Yes | No | No | No | No | No | No | No | No | No | No |
| Decodes a pcap of a BGP session | Yes | No | No | No | No | No | No | No | No | No | No |
| Flow export (sFlow/NetFlow/IPFIX) | Yes | No | No | No | No | No | No | No | No | No | No |
| Streaming route events | Yes | No | No | No | No | Yes | Yes | Yes | No | Yes | No |
| JSON event protocol | Yes | No | No | No | No | No | No | Yes | No | No | No |
| Built-in DNS resolver | Yes | No | No | No | No | No | No | No | No | No | No |
| Static DNS name-servers | Yes | No | No | Yes | No | No | Yes | Yes | No | No | No |
| Built-in PeeringDB/IRR/Cymru | Yes | No | No | No | No | No | No | No | No | No | No |
| Unified operational reports | Yes | Partial | Partial | Partial | Partial | No | No | No | No | No | Partial |
| SNMP agent (AgentX/MIB) | No | No | No | Yes | No | No | No | No | No | No | Yes |

**Writes and decodes a pcap:** `show capture-raw dump bgp pcap` writes the
recorded messages as a pcap Wireshark dissects as BGP, and `ze bgp decode pcap`
reads one back, reassembling each TCP direction first. The reader takes a
tcpdump capture too, so an operator decodes a colleague's file without ze
having produced it. ExaBGP decodes hexadecimal from standard input, which
`ze bgp decode -` now matches, but it reads no pcap. The other ten daemons are
marked `No` because none documents a pcap writer or reader of its own; an
operator captures with tcpdump and reads the file in Wireshark.

Most BGP daemons expose operational issues through a mix of per-command
output rather than a single aggregated view. Ze provides a cross-subsystem
report bus: any subsystem can push warnings (state-based) or errors
(event-based) onto a single place, and `ze show warnings` / `ze show errors`
return the aggregate as structured JSON. The login banner reads the same
source, so nothing is silently hidden.

SNMP is a deliberate non-goal, not a gap: FRR and freeRtr both expose
legacy AgentX/MIB agents, but Ze's monitoring interfaces (Prometheus, gNMI,
gRPC, structured JSON events) already cover what those MIBs would carry,
without maintaining a second protocol stack to do it.

## API & Programmability

| Feature | Ze | <span class="concept-software">BIRD 3</span> | <span class="concept-software">BIRD 2</span> | <span class="concept-software">FRR</span> | <span class="concept-software">OpenBGPd</span> | <span class="concept-software">GoBGP</span> | <span class="concept-software">bio-rd</span> | <span class="concept-software">ExaBGP</span> | <span class="concept-software">RustyBGP</span> | <span class="concept-software">rustbgpd</span> | <span class="concept-software">freeRtr</span> |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| gNMI | Yes (`auth-mode user` AAA/RBAC default, `secret`, loopback `none`) | No | No | Partial | No | No | No | No | No | No | No |
| gRPC API | Yes | No | No | Partial | No | Yes | Yes | No | Yes | Yes | No |
| REST API | Yes | No | No | Partial | No | No | No | No | No | Partial | No |
| YANG model | Yes | No | No | Partial | No | No | No | No | No | No | No |
| Shared definitions for management interfaces | Yes | No | No | Partial | No | No | No | No | No | No | Partial |
| CLI tool | Yes | Yes | Yes | Yes | Yes | Yes | Partial | Yes | No | Yes | Yes |
| CLI JSON output | Yes | No | No | Yes | Yes | Yes | No | Yes | No | Yes | No |
| Runtime route injection | Yes | No | No | No | No | Yes | No | Yes | Yes | Yes | Yes |
| Hot reconfiguration (no restart) | Yes | Yes | Yes | Yes | Yes | Yes | Partial | Yes | No | Yes | Yes |
| Embeddable library | No | No | No | No | No | Yes | Yes | No | No | No | No |
| Plugin SDK | Yes | No | No | No | No | No | No | No | No | No | No |
| External process protocol | Yes | No | No | No | No | No | No | Yes | No | No | No |
| MCP (Model Context Protocol) server | Yes | No | No | No | No | No | No | No | No | No | No |
| SSH CLI access | Yes | No | No | No | No | No | No | No | No | No | Yes |

The shared-definitions row describes how a command, configuration node, plugin, RPC, or event can be defined once and used by the CLI, web interface, REST/gRPC, MCP, generated docs, completion, authorization, and audit. FRR has partial YANG/API evidence. freeRtr has integrated CLI, NETCONF, and help generation, but the inspected sources did not show shared definitions supplying all of those interfaces as they do in Ze.

## Operations

| Feature | Ze | <span class="concept-software">BIRD 3</span> | <span class="concept-software">BIRD 2</span> | <span class="concept-software">FRR</span> | <span class="concept-software">OpenBGPd</span> | <span class="concept-software">GoBGP</span> | <span class="concept-software">bio-rd</span> | <span class="concept-software">ExaBGP</span> | <span class="concept-software">RustyBGP</span> | <span class="concept-software">rustbgpd</span> | <span class="concept-software">freeRtr</span> |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Crash capture (syslog + file) | Yes | No | No | No | No | No | No | No | No | No | No |
| Config error diagnostics | Yes | No | No | No | No | No | Partial | No | No | Yes | Partial |
| Runtime health monitoring | Yes | No | No | No | No | No | No | No | No | No | No |
| Pre-start readiness checks | Yes | No | No | No | No | No | No | No | No | No | No |
| Product doctor/debug workflow | Yes | No | No | No | No | No | No | No | No | No | Partial |
| Docker image | Yes | Yes | Yes | Yes | No | Yes | Yes | Yes | No | Yes | Yes |
| Fuzz testing | Yes | No | No | No | No | No | Yes | No | No | Yes | No |
| Interop test suite | Yes | No | No | No | No | No | Partial | No | No | Yes | Yes |
| Static routes (ECMP+BFD) | Yes | Yes | Yes | Yes | Yes | No | No | No | No | No | Yes |
| Policy-based routing (PBR) | Yes | No | No | Yes | No | No | No | No | No | No | Yes |
| FIB/kernel integration | Yes | Yes | Yes | Yes | Yes | Yes | Yes | No | No | No | Yes |
| Sysctl management | Yes | No | No | Partial | Partial | No | No | No | No | No | No |
| Route server mode | Yes | Yes | Yes | Yes | Yes | Yes | Yes | No | No | Yes | Yes |
| Dynamic neighbors | Yes | Yes | Yes | Yes | No | Yes | No | No | Yes | No | Yes |
| Looking glass | Yes (explicit `open`, `secret`, or `user` AAA/RBAC with TLS enforcement) | Yes | Yes | No | Yes | No | Yes | No | No | Yes | Yes |
| BFD integration | Partial | Yes | Yes | Yes | No | No | No | No | No | No | Yes |
| Firewall (nftables) | Yes | No | No | Yes | Yes | No | No | No | No | No | Yes |
| Config commit/rollback (candidate + active) | Yes | No | No | No | No | No | No | No | No | No | No |
| Daemon-wide routing drain on SIGTERM/stop (BGP, OSPF, IS-IS) | Yes | No | No | No | No | No | ? | ? | ? | ? | ? |

**Daemon-wide routing drain on SIGTERM/stop:** Ze runs an opt-in pre-stop drain
phase across BGP (`bgp drain-on-shutdown`, RFC 8326 `GRACEFUL_SHUTDOWN` plus
iBGP `LOCAL_PREF 0`), OSPF (`ospf drain-on-shutdown`, RFC 6987 `MaxLinkMetric`
plus raised external and stub metrics, or RFC 3623 Grace-LSAs on `restart`),
and IS-IS (`isis drain-on-shutdown`, RFC 3787 overload bit plus raised IP
reachability metrics) before tearing down sessions, bounded by a 60 s daemon
ceiling with second-signal abort and systemd `TimeoutStopSec=90` /
`KillMode=mixed`. All waits default to `0`. Open-source routing peers checked
(FRR, BIRD 2/3, OpenBGPd, GoBGP) tear sessions down immediately on `SIGTERM`
rather than running a coordinated stop-time drain. The remaining columns read `?`
because they were not checked for stop-time drain.

**Update groups:** Ze automatically groups peers by encoding context and
builds each UPDATE once per group, fanning out the wire bytes to all
members. No configuration needed -- one other implementation in this table
requires explicit peer-group assignment for the same optimization.

## Best-Path Selection

ExaBGP does not perform best-path selection -- it forwards all received
routes to external processes and injects routes from them. It is a route
injector/receiver, not a router.

| Step | Ze | <span class="concept-software">BIRD 3</span> | <span class="concept-software">BIRD 2</span> | <span class="concept-software">FRR</span> | <span class="concept-software">OpenBGPd</span> | <span class="concept-software">GoBGP</span> | <span class="concept-software">bio-rd</span> | <span class="concept-software">ExaBGP</span> | <span class="concept-software">RustyBGP</span> | <span class="concept-software">rustbgpd</span> | <span class="concept-software">freeRtr</span> |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| LOCAL_PREF | Yes | Yes | Yes | Yes | Yes | Yes | Yes | N/A | Yes | Yes | Yes |
| AS-path length | Yes | Yes | Yes | Yes | Yes | Yes | Yes | N/A | Yes | Yes | Yes |
| ORIGIN | Yes | Yes | Yes | Yes | Yes | Yes | Yes | N/A | Yes | Yes | Yes |
| MED | Yes | Yes | Yes | Yes | Yes | Yes | Yes | N/A | Yes | Yes | Yes |
| eBGP over iBGP | Yes | Yes | Yes | Yes | Yes | Yes | Yes | N/A | Yes | Yes | Yes |
| CLUSTER_LIST length | Yes | Yes | Yes | Yes | Yes | Yes | Yes | N/A | No | Yes | Yes |
| ORIGINATOR_ID | Yes | Yes | Yes | Yes | Yes | Yes | Yes | N/A | No | Yes | Yes |
| Stale route demotion (GR) | Yes | Yes | Yes | Yes | Yes | Yes | No | N/A | No | Yes | Yes |
| RPKI preference | Yes | Yes | Yes | Yes | Yes | Yes | No | N/A | Yes | Yes | Yes |
| AIGP | Partial | No | No | Yes | No | Yes | No | N/A | No | No | Yes |
| IGP cost to next-hop | Yes | Yes | Yes | Yes | Yes | No | No | N/A | No | No | Yes |
| Recursive next-hop | Yes | Yes | Yes | Yes | Yes | No | No | N/A | No | No | Yes |
| Multipath/ECMP | Yes | Yes | Yes | Yes | Yes | Yes | Yes | N/A | No | Partial | Yes |

## OSPF Standards Coverage

The tables above compare BGP. This one compares OSPF, against the two daemons that
also implement it natively. Ze, FRR and BIRD are the whole population here: the
other implementations in this table speak BGP only.

**Version basis.** Ze at commit `35f84e060`. FRR at release tag `frr-10.7.1`
(2026-08-31). BIRD 2.19.2 and BIRD 3.3.2 (both 2026-07-30), which carry an
identical OSPF standards list, so one column serves both.

**What each column asserts.** The three columns are not judged alike, so no cell
here says a bare "yes".

A Ze cell states what the code does with the value, in three grades. **Originates
and consumes** means Ze builds it, parses it on receipt, and something acts on the
parsed value. **Originates** means built and parsed, with no consumer beyond
display. **No** means no producer exists.

An FRR or BIRD cell names the evidence: the configuration command, or the source
file that implements it, at the version above. That is what was checked. Neither
daemon was run, and no cell here claims interop.

| RFC | Ze | <span class="concept-software">FRR 10.7.1</span> | <span class="concept-software">BIRD 2.19.2 / 3.3.2</span> |
| --- | --- | --- | --- |
| 8362 OSPFv3 Extended LSAs | Originates 3 of the 7 LSA types, and only under segment routing. Decoded on receipt only to read Prefix-SIDs. No consumer in SPF. Non-conformant on the wire, see the note below | No. The OSPFv3 LS-type list in `ospf6d/ospf6_lsa.h` ends at `GRACE_LSA 0x000b` and bounds the handler table there | No. Absent from the maintainers' own standards list in `proto/ospf/ospf.c` |
| 8666 OSPFv3 Segment Routing | Originates and consumes: installs labels to the MPLS FIB. 3 MUST-level gaps declared | No. `ospf6d/` holds no `ospf6_sr.*`, and OSPFv3 SR is defined over the Extended LSAs above | No. Same standards list |
| 8665 OSPFv2 Segment Routing | Originates and consumes: installs labels. 14 MUST-level gaps declared | Yes: `segment-routing on`, `ospfd/ospf_sr.c`. Upstream marks it EXPERIMENTAL | No. Same standards list |
| 5286 Loop-Free Alternate | Originates nothing on the wire, correctly. Computes LFA and TI-LFA, and the backup next hops reach the kernel with `RTNH_F_LINKDOWN` | TI-LFA only: `fast-reroute ti-lfa`, and the docs say it requires a Segment Routing configuration. FRR's RFC 5286 code is `isisd/isis_lfa.c`, which `ospfd` does not use | No. The OSPF grammar in `proto/ospf/config.Y` has no LFA, backup or alternate keyword |
| 7684 Extended Prefix and Link | Originates and consumes: Segment Routing reads the prefix SIDs. A received Adj-SID is decoded and discarded | Yes: `ospfd/ospf_ext.c`, a direct RFC 7684 implementation | No. Same standards list |
| 7770 Router Information | Originates and consumes: a remote SRGB read from these LSAs drives label computation | Yes: `router-info [as \| area]`, `ospfd/ospf_ri.c`. Its header cites the predecessor RFC 4970 | Listed as supported, but dormant: `ospf_originate_ri_lsa()` is commented out at its only call site, and `lsa_validate_ri` says "we do not really process RI LSAs" |
| 3630 and 5392 Traffic Engineering | Originates both. The TE database feeds `show ospf te-database` and metrics. No CSPF or admission consumer reads it: `LookupLink` has no non-test caller | Yes: `mpls-te on`, `mpls-te router-address`, `mpls-te inter-as area \| as`, `ospfd/ospf_te.c` | No. Neither RFC is on the standards list |
| 5250 Opaque LSAs | Originates and consumes, with a registry other features register consumers into | Yes: `ospf opaque-lsa`, `capability opaque`, `ospfd/ospf_opaque.c` | Carries and floods them, including unknown types, and originates none |
| 3623 and 5187 Graceful Restart | Originates and consumes, both versions: Grace-LSA out, helper in, with self-LSA suppression, install suppression and FIB retention | Yes, both: `graceful-restart`, `graceful-restart helper enable`, `ospfd/ospf_gr.c` and `ospf6d/ospf6_gr.c` | Yes, both: `graceful restart on \| aware`. The default is `aware`, which is helper only |
| 5443 LDP-IGP Synchronization | Originates and consumes: an LDP session event substitutes the advertised metric, and the Router-LSA is re-originated | Yes: `mpls ldp-sync` with a holddown, default VRF only | No, and BIRD has no LDP at all |
| 4577 OSPF as PE/CE | No. No DN-bit originator, no VRF, no sham link | No. `OSPF_OPTION_DN` is defined in `ospfd/ospfd.h` and consumed nowhere, and the interface-type set in `lib/libospf.h` has no sham-link type | The DN bit only: `vpn pe` in the grammar, consumed in `rt.c`. No sham link in its interface-type set either |

**Where the open ground is.** RFC 8362 and RFC 8666 travel together, because
OSPFv3 Segment Routing is defined over the Extended LSAs. Neither FRR nor BIRD
implements either, so this is the one part of the table where Ze is alone.

**A note on RFC 8362, because the row above says less than it looks.**
Ze's Extended LSAs carry the U-bit and the scope bits RFC 8362 Section 2 assigns,
0xA021 through 0xA029, with E-AS-External at AS scope (0xC025) and E-Link at
link-local scope (0x8028). RFC 8362 Section 2 wants the U-bit set "so that the
LSAs will be flooded by OSPFv3 routers that do not understand them", and that is
what Ze now sends. Until 2026-09-17 Ze declared those types less 0x8000, so RFC
5340 Section 4.4.1 held every one of them to the link and Ze's Prefix-SIDs
stopped at the first router in a mixed area that did not support them.

Ze originates 3 of the 7 Extended LSA types: E-Router, E-Intra-Area-Prefix and
E-Inter-Area-Prefix, the three OSPFv3 Segment Routing rides on.

## BNG Capabilities

Ze includes a production BNG stack with two access methods: L2TPv2
(RFC 2661) and PPPoE (RFC 2516), both with RADIUS integration
(RFC 2865/2866). Most BGP daemons in the comparison table have no BNG
functionality at all. L2TP and PPPoE run concurrently on the same daemon and
share the same auth, pool, and shaper plugins through a transport-agnostic
PPP driver. RADIUS accounting includes real per-subscriber traffic counters
read from the kernel PPP interface. Control-plane scale test infrastructure
validates 2000 concurrent L2TP sessions across 10 tunnels without requiring
root, kernel modules, or Docker.

## Where Ze is behind today

The detail tables above are useful. The gaps also need to be visible without
reading ten tables.

- **OSPF as PE/CE (RFC 4577) is absent.** No DN-bit originator, no VRF, and no sham link. FRR has none of it either; BIRD has the DN bit alone.
- **OSPFv3 Extended LSAs (RFC 8362) are partial.** Ze builds 3 of the 7 LSA types. They carry the U-bit and their assigned scope since 2026-09-17, so a router that does not understand them floods them on. Neither FRR nor BIRD implements RFC 8362 at all.
- **BGP confederations (RFC 5065) are missing.** BIRD 3, bio-rd (partial), FRR, GoBGP, BIRD 2, and freeRtr support them.
- **Privilege separation is missing.** At least one other implementation in this table has it.
- **BFD integration is partial.** Several other implementations here have full support. Ze does carry BFD strict mode (draft-ietf-idr-bgp-bfd-strict-mode, capability 74), which holds a BGP session out of Established until the BFD session is Up.
- **Embeddable library mode is missing.** At least two other implementations in this table offer one.
- **Custom filter language is missing.** Ze uses composable `policy { statement }` rules and plugin chains instead.
- **Multi-Topology IS-IS (RFC 5120) is missing.** Ze's IS-IS matches the single-topology default other implementations ship, but not their optional multi-topology extension.
- **Ze is pre-release.** The first release is planned for 2026, and this table includes implementations with years to decades of production hardening.
- **Performance has not been benchmarked under route-server-size load.** Go carries an estimated 10-15% CPU overhead versus C/Rust implementations; this has not been measured under load. See [Performance](../../performance/).

These points are repeated here so visitors do not have to hunt for them.

## Positioning

**Ze** is an open-source network operating system and the successor to
ExaBGP. It runs as a daemon on any Linux, or as a gokrazy appliance where
gokrazy init starts Ze with no general shell or package manager. It speaks
BGP, manages network interfaces, installs routes into the kernel FIB or VPP
plane, and serves a config editor over SSH and a web UI.
The plugin architecture uses YANG-modelled schemas, so plugins can extend the engine without modifying it.

It is also pre-release, with a first release planned for 2026. It sits beside
implementations with years to decades of production hardening; one dates to
1998. Its Go runtime is expected to carry a 10-15% CPU cost compared with the
C/Rust implementations in this table, and that estimate has not been
benchmarked under real load. BGP confederations, privilege separation, and a
custom filter language are still missing, while at least one other
implementation has shipped each of them for years. Ze is strongest where it
has chosen depth: plugin architecture, YANG-modelled configuration end to end,
MCP integration, and a production BNG stack alongside BGP.

**ExaBGP** is the automation specialist. It pioneered the external-process
model where BGP events are delivered as JSON to stdin/stdout of user scripts
in any language. Deployed worldwide for traffic engineering, DDoS
mitigation, route injection, and SDN integration. It has broad address family
support. It is single-threaded Python with no RIB, no best-path selection, and
no route reflection by design. ExaBGP is a route injector and event source,
not a router.

**rustbgpd** is an API-first BGP daemon targeting IX route server and SDN
controller use cases. It trades address family breadth for modern
operational tooling (gRPC, Prometheus, structured logging, TUI, config
diagnostics) and memory safety guarantees.

**bio-rd** is a Go BGP library and daemon originating from DE-CIX. Designed
as an embeddable library for building route servers and SDN controllers.
It has strong route-server support with RFC 9234 (BGP Roles), BMP, and ECMP.
IPv4/IPv6 unicast only: no VPN, EVPN, FlowSpec, or other address families.
No Graceful Restart or Route Refresh. Apache-2.0 license.

**RustyBGP** is an experimental Rust BGP daemon by the GoBGP team (OSRG). It
offers a GoBGP-compatible gRPC API and multi-core design with low memory
usage. Its own README describes it as having "very basic BGP features": limited
address family and policy support. It is useful for research and multi-core
experimentation, not yet production-ready.

**FRR** is the most feature-complete open-source routing suite, covering
BGP plus OSPF, IS-IS, PIM, and more. Best choice when you need a full
routing stack with broad AFI/SAFI coverage and kernel FIB integration.

**BIRD 2/3** dominates IXP route server deployments. It is known for low memory
use and a powerful filter language. BIRD 3 (stable Dec 2024) adds
multithreading for 5000+ peer scale. Management is CLI/config-file only.

**GoBGP** pioneered the API-first model with gRPC as its primary interface.
Broadest AFI/SAFI coverage. Higher memory and CPU usage than C
implementations under large routing workloads. It is best used as an SDN
controller or route injector rather than a high-performance router.

**OpenBGPd** is security-focused with privilege separation and OpenBSD
heritage. Deployed at major IXPs. Lean, reliable, and standards-compliant
with strong RFC coverage including BGP Roles and Extended Messages. No
programmatic API beyond the CLI socket.

**freeRtr** is a full router OS written entirely in Java. It implements the
full routing stack with its own TCP/IP forwarding plane that can be backed by
DPDK, XDP, or P4 dataplanes. It has the broadest AFI/SAFI coverage of any
implementation in this table, including MUP, MVPN, RTC, and VPN FlowSpec. It
has been actively developed since 2012 with 4000+ functional test cases. It
has no programmatic API, YANG model, or structured logging.

## FAQ

**Ze is pre-release. Why trust it yet?**

Do not take that on faith: it is backed by {{ze:tests.unit_display}} Go test functions,
{{ze:tests.e2e_display}} end-to-end tests, {{ze:tests.fuzz_display}} fuzz targets, and
{{ze:interop.target_display}} test images in the main shared suite’s recorded set.
That set covers routing and network services; other labs and tools use additional
images, including pmacct. That evidence can be checked. It is not a promise. Ze
does not have operational mileage yet: real deployments over real time,
on real networks. Use it in labs first.

**Why no BGP confederations yet?**

Not implemented yet. It's a real gap against implementations that have had
it for years, and it's listed as one plainly above rather than left for you
to find in a table.

**Why no custom filter language?**

Ze does not have a bespoke filter DSL like some implementations here do.
Instead, filters are external plugins chained per peer/group: JSON events in,
text commands out, over a TLS connect-back socket, in any language that can
read lines. You can write a filter in Go, Python, or whatever you already
know, instead of learning a new syntax.

**Is Ze's performance actually competitive with C/Rust implementations?**

Unknown under large route-server load. The current estimate is 10-15% CPU
overhead from the Go runtime, but that number has not been benchmarked under
real load. Treat it as an open question rather than a claim. See
[Performance](../../performance/) for the actual convergence and throughput
numbers measured so far.

**Does Ze implement every BGP feature in this table?**

No. The BGP-specific gaps are listed above: no BGP confederations, partial
BFD integration, no custom filter DSL, no privilege separation, and no
embeddable library mode. The full-router comparison belongs on the
[Open Source Network OS comparison](../nos/).
