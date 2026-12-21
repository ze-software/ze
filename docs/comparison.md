# BGP Implementation Comparison

A feature comparison of open-source routing daemon implementations. Most tables compare BGP. The OSPF table compares Ze with FRR and BIRD.

> **AI-generated comparison.** We apologise for any inaccuracies. We welcome
> reports of errors or misrepresentations and will correct confirmed mistakes.
> Please include the affected claim and a source if you have one.
> [Report a correction on GitHub](https://github.com/ze-software/ze/issues).

The projects are under active development, so check their current documentation
before making decisions. The comparison draws in part on
[rustbgpd's BGP comparison](https://github.com/lance0/rustbgpd/blob/main/docs/COMPARISON.md).

A cell reads `?` when nobody has checked that daemon for that row. It is not a
`No`: it says the answer is unknown, and it is written rather than left out so a
reader can see which cells the table has not been verified for. `Unclear` and
`Not found` say the same: the evidence was missing or incomplete.

Ze is pre-release, with no release date set. A `Yes` in the Ze column means the
code does it today. It does not mean the feature is proven: Ze's own feature
records mark most features Experimental, which means implemented, but without all
the evidence the project asks for before it calls a feature Supported.
<!-- source: docs/contributing/feature-maturity.md -- Scope and Level, the ceiling -->
<!-- source: features/README.md -- canonical feature declarations -->

Last updated: 2026-12-21

## Overview

|  | Ze | BIRD 3 | BIRD 2 | FRR | OpenBGPd | GoBGP | bio-rd | ExaBGP | RustyBGP | rustbgpd | freeRtr |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Language | Go | C | C | C | C | Go | Go | Python | Rust | Rust | Java |
| License | AGPL 3.0 | GPL 2.0+ | GPL 2.0+ | GPL 2.0 | ISC | Apache 2.0 | Apache 2.0 | BSD 3-Clause | Apache 2.0 | MIT | Free |
| Primary interface | CLI, SSH, REST, gRPC | CLI | CLI | CLI | CLI | gRPC | gRPC | CLI, API | gRPC | gRPC | CLI |
| First release | None yet (pre-release) | 2024 | 1998 | 2017 | 2004 | 2014 | 2018 | 2010 | 2019 | 2026 | 2012 |
| Multithreaded | Yes | Yes | No | No | Yes | Yes | Yes | No | Yes | Yes | Yes |
| Multithread model | Goroutines | Cooperative threads | -- | -- | 3-process | Goroutines | Goroutines | -- | Multi-core | Tokio | Per-peer |
| Plugin architecture | Yes | No | No | No | No | No | No | No | No | No | No |
| YANG-modeled config | Yes | No | No | Partial | No | No | No | No | No | No | No |

## Address Families

| AFI/SAFI | Ze | BIRD 3 | BIRD 2 | FRR | OpenBGPd | GoBGP | bio-rd | ExaBGP | RustyBGP | rustbgpd | freeRtr |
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
| BGP-LS (RFC 7752) | Decode (43 TLVs), and export of Ze's own IS-IS, OSPF and EPE data | No | No | No | No | Yes | No | Decode | No | No | Yes |
| SR Policy | Yes | No | No | No | No | Yes | No | No | No | No | Partial |
| IPv4/IPv6 MUP | Yes | No | No | No | No | Yes | No | No | No | No | Yes |
| IPv4/IPv6 MVPN | Routes only: decode, and announce 3 of the 7 route types | No | No | No | No | No | No | No | No | No | Yes |
| IPv4 RTC (RFC 4684) | Routes only: decode and announce | No | No | No | No | No | No | Yes | No | No | Yes |

**BGP-LS, MVPN and RTC:** Ze reads BGP-LS from a peer, and `bgp ls-export`
announces the topology Ze's own IS-IS, OSPF and Egress Peer Engineering hold. No
text command or configuration announces a hand-written BGP-LS route. For MVPN, Ze encodes and
decodes the routes and does no multicast VPN work: no PMSI tunnel, no
auto-discovery and no PIM or mLDP. For RTC, Ze encodes and decodes the membership
routes, and it does not use them to limit which VPN routes a peer receives.
<!-- source: internal/component/bgp/plugins/nlri/ls/register_attr.go -- registerLsAttrTLV calls, one per TLV -->
<!-- source: internal/component/bgp/plugins/ls_export/yang/ze-bgp-ls-export-conf.yang -- container ls-export -->
<!-- source: internal/component/bgp/plugins/nlri/mvpn/encode.go -- EncodeNLRIHex, parseMVPNFields -->
<!-- source: internal/component/bgp/plugins/nlri/rtc/encode.go -- EncodeNLRIHex -->
<!-- source: standards/rfc/short/rfc4684.md -- RFC4684-3.2-1, RFC4684-3.2-2, RFC4684-3.2-3, RFC4684-6-1 -->
<!-- source: standards/rfc/short/rfc6514.md -- Enrolment reason -->

<!-- source: https://github.com/osrg/gobgp/blob/v4.7.0/pkg/packet/bgp/bgp.go -- RF_MUP_IPv4, RF_MUP_IPv6 -->
<!-- source: https://github.com/osrg/gobgp/blob/v4.7.0/pkg/packet/bgp/mup.go -- MUPNLRI.decodeFromBytes, MUPNLRI.Serialize -->

## Core Protocol

| Feature | Ze | BIRD 3 | BIRD 2 | FRR | OpenBGPd | GoBGP | bio-rd | ExaBGP | RustyBGP | rustbgpd | freeRtr |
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
| AS migration: local-as and iBGP dual AS (RFC 7705) | Yes | ? | ? | ? | ? | ? | ? | ? | ? | ? | ? |
| Admin Shutdown (RFC 8203) | Yes | Yes | Yes | Yes | Yes | Yes | Partial | Yes | No | Yes | Partial |
| BGP Roles (RFC 9234) | Yes | Yes | Yes | No | Yes | No | Yes | No | No | No | Partial |
| Prefix Limit (RFC 4486) | Yes | Yes | Yes | Yes | Yes | Yes | No | No | No | Yes | Yes |

**AS notation:** an AS number is accepted in any of the three RFC 5396 notations
everywhere in the configuration and in every command, and `bgp as-notation`
picks the one Ze prints. FRR carries the same choice as `bgp asnotation`.

**BFD strict mode:** the capability holds a BGP session out of Established
until the BFD session to that neighbor is Up, so a session never forms across
a link BFD cannot cross. FRR carries it as `neighbor <peer> bfd strict`. The
other daemons here were not checked for it.

<!-- source: https://github.com/osrg/gobgp/blob/v4.7.0/pkg/packet/bgp/bgp.go -- CapExtendedMessage, BGPMessage.Serialize -->
<!-- source: internal/core/bgp/asn/asn.go -- Parse, Text, the three RFC 5396 notations -->
<!-- source: internal/component/bgp/reactor/session_bfd_strict.go -- bfdStrictHolds, applyBFDStrictNegotiation -->
<!-- source: https://github.com/FRRouting/frr/blob/frr-10.5.3/bgpd/bgp_vty.c -- bgp asnotation -->
<!-- source: https://github.com/FRRouting/frr/blob/frr-10.5.3/lib/asn.h -- ASNOTATION_PLAIN, ASNOTATION_DOT, ASNOTATION_DOTPLUS -->
<!-- source: https://github.com/FRRouting/frr/blob/frr-10.5.3/bgpd/bgp_bfd.c -- neighbor_bfd_strict_cmd -->

## Cross-Protocol Redistribute

On a router with a configured BGP section, this imports main-table static
routes into BGP through a named `policy { statement }` chain. A matching rule
with `action accept;` moves the route immediately; unmatched routes fall into
`default continue` and hit `final deny;`. This does not filter routes received
from BGP peers.

```text
policy {
    statement EXPORT-STATIC-42 {
        rule allow-tag-42 {
            when { tag [ 42 ]; }
            action accept;
        }
    }
}
redistribute {
    destination bgp {
        import static {
            filters [ EXPORT-STATIC-42 ];
            final deny;
        }
    }
}
```
<!-- source: internal/component/config/redistribute/route.go -- ImportRule, Accept -->
<!-- source: internal/plugins/redistribute/config.go -- compileRuleChains -->
<!-- source: internal/plugins/static/inject.go -- emitRouteChangeID -->
<!-- source: internal/component/config/loader_redistribute.go -- RefuseRedistributeRules -->

Ze advertises locally-originated routes from non-BGP protocols (connected,
static, L2TP, IS-IS, OSPF) into BGP via the
`redistribute-orchestrator` plugin. Operators enable it per-destination and per-source via
`redistribute { destination <proto> { import <source> { filters [ <policy> ]; final accept; } } }`.
The block never gates the routes a BGP peer announces into ze: the ingress
filter that once did was retired. Per-peer NEXT_HOP substitution (`nhop self`) is automatic; explicit
producer-supplied NEXT_HOP is passed through verbatim.
<!-- source: internal/component/config/loader_redistribute.go -- ExtractRedistributeRules, importChain -->
<!-- source: internal/plugins/redistribute/config.go -- compileRuleChains -->

The block is the whole configuration, which is the behavior FRR and BIRD have.
`import bgp` names ze's own Loc-RIB and derives the peer-to-plugin delivery it
depends on, so no second binding is written by hand. A consumer that registers
after a producer emitted is replayed that producer's current set, so the outcome
does not depend on which protocol started first.

IS-IS meshes with BGP in **both** directions, matching the vendor IGP<->BGP
mutual-redistribution operators expect: `import isis` exports IS-IS SPF routes
into BGP (single source `isis`, both levels), and `destination isis { import connected; import static; import bgp; }` injects those prefixes into the IS-IS link-state database
as Extended IP Reachability (TLV 135). TLV 135 has no external bit;
the up/down bit (RFC 2966) is set only on a down-level leak. IS-IS is dual-stack
(RFC 5308): IPv6 rides the same single-topology SPF tree (TLV 232 / 236, NLPID
0x8E), and IPv6 redistribution works the same way, matching FRR's single-topology
IS-IS default (FRR also offers RFC 5120 Multi-Topology, which Ze does not yet
implement).

OSPFv2 meshes with BGP in both directions like IS-IS: it installs intra-area,
inter-area ABR, and AS-external SPF routes into the kernel through the same shared
Loc-RIB -> sysrib -> fibkernel pipeline, exports OSPF routes into BGP
(`import ospf`), and injects connected/static/BGP routes as Type 5 AS-External
LSAs (`destination ospf`). `default-information originate` advertises a Type 5
default. Unlike IS-IS TLV 135, OSPF externals carry an explicit metric type:
type 1 (E1) adds the internal cost to the ASBR, type 2 (E2) keeps the advertised
metric, and E1 always wins over E2. Ze also implements stub, totally-stubby, and
NSSA areas (RFC 3101) with Type 7 origination, highest-Router-ID translator
election, Type 7 to Type 5 translation, and the §2.5 preference -- matching the
FRR/bird NSSA feature set. The §2.4 border-router default is originated into
every attached NSSA in both address families with no operator leaf, and the two
install-side gates on a received Type 7 default (P-bit clear, summary import
suppressed) apply to both; FRR gates the same origination on
`default-information-originate`. On the opaque-LSA carrier (RFC 5250) Ze
matches FRR's Traffic Engineering LSA (RFC 3630/5392) and Router Information LSA
(RFC 7770): it advertises the informational capability bits (graceful restart,
stub router, TE) in an Opaque type-4 LSA for OSPFv2 and a function-code-12 LSA for
OSPFv3, and exposes a consumer-neutral TLV hook that a later Segment Routing module
plugs into -- the same extensibility FRR's RI implementation provides. Ze also matches
FRR's RFC 7684 Extended Prefix/Link Opaque LSAs (Opaque type 7/8): it originates and
decodes the prefix/link attribute containers, associating each with the Route Type / link
identity of the base LSA FRR sees, and offers a generic sub-TLV registration hook for the
SID values a Segment Routing module (RFC 8665) fills -- Ze ships the RFC-7684 containers,
which are conformant on their own since RFC 7684 defines no sub-TLV values. Per-interface
authentication covers simple password, keyed-MD5 (RFC 2328), HMAC-SHA (RFC 5709), and
the RFC 7474 extended-sequence variant, with key chains for hitless rotation and
sequence-number replay protection. Ze also matches FRR's OSPF Graceful Restart
(RFC 3623 for IPv4 `ospfd`, RFC 5187 for IPv6 `ospf6d`) in both roles: as a restarter it
floods Grace-LSAs (the IPv4 Opaque type 3 / IPv6 native LS type 0x000B), suppresses self-LSA
origination and route churn while keeping the RTPROT_ZE FIB programmed, and re-installs
before the sweep deadline; as a helper it holds the adjacency and suppresses LSDB churn with
strict-LSA-checking and the stub-area exception. Unlike FRR, Ze drives both address families
through one shared control plane with a single family-neutral `graceful-restart` config.
<!-- source: internal/plugins/ospf/gr.go -- grManager, registerGraceConsumer -->
<!-- source: internal/plugins/ospf/packet/auth_verify.go -- Sign, Verify -->
<!-- source: internal/plugins/ospf/spf/install.go -- Installer Apply -->
<!-- source: internal/plugins/ospf/spf/computer.go -- Computer Run -->
<!-- source: internal/plugins/ospf/spf/interarea.go -- ComputeInterArea -->
<!-- source: internal/plugins/ospf/spf/external.go -- ComputeExternal E1/E2 -->
<!-- source: internal/plugins/ospf/redistribute/consumer.go -- Consumer InjectRoute -->

<!-- source: internal/plugins/redistribute/redistribute.go -- consumer -->
<!-- source: internal/plugins/isis/redistribute/source.go -- isis source + producer emit -->
<!-- source: internal/plugins/isis/redistribute/consumer.go -- isis consumer (TLV 135) -->
<!-- source: internal/core/redistevents/events.go -- producer-shared payload -->

## Policy & Route Manipulation

Ze uses composable in-process `policy { statement <name> }` blocks, alongside
built-in `next-hop:*` steps and optional external `<plugin>:<filter>` plugins,
to filter and modify routes in ordered import and export chains across BGP,
Loc-RIB, IGP export, and `redistribute`. Each direction lists chain members
under `filters` and requires `final accept;` or `final deny;`.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- filter-policy -->
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- list statement -->

Each `statement` holds ordered `rule <name>` entries with optional `when`
conditions (including inline `prefix <cidr> { ge; le; }` alongside pure-data
`prefix-list`, `as-path` (a reference to an `as-path-list`), `community-match`, `reject-asn`, `as-path-length`,
inline communities, RPKI validation state, and route-source fields), optional
`set`/`del`/`increment`/`decrement` edits (local-preference, MED, origin,
next-hop, AS-path prepend, communities, AIGP, Loc-RIB distance/tag, IGP
metric/metric-type), and one of four actions: `accept` (apply edits and accept
immediately across the chain, while post-policy RFC egress guards and trailing
`next-hop:auto` still run), `deny` (drop immediately), `next` (apply edits and
advance to the next rule or `default`), and `continue` (apply edits and exit
past `default` to the next member in `filters [ ... ]`). Because `default`
defaults to `continue` and `redistribute` is a separate top-level root outside
export chains, global `deny` guards, group taggers, and multiple peer allow
statements compose cleanly without Junos's redistribution short-circuit or
FRR's route-map sequence numbering. For external `<plugin>:<filter>` members
speaking the versioned, batched `filter-update` RPC contract, `accept` and
`modify` continue the chain and `reject` stops it; when every member continues,
`final accept;` or `final deny;` decides.
<!-- source: internal/component/bgp/policychain/chain.go -- Chain.run, rawOutcome, endFinal -->
<!-- source: internal/component/bgp/policychain/statement.go -- compileBGPStatement, runStatementMember -->
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.AcceptsAtEnd -->

Built-in packages register the pure-data match sets and conditions in process:
`bgp-filter-prefix` (`prefix-list` with named entries and exact-match default),
`bgp-filter-aspath` (`as-path-list` RE2 regexes), `bgp-filter-aspath-length`,
`bgp-filter-community-match` (`community-match` for standard/large/extended),
and `bgp-filter-path-asn` (`reject-asn`, the RFC 7454 Section 9 transit-leak
check). Additional plugins provide `bgp-filter-community` (ingress community
hygiene and RFC 7999 agreement), `bgp-filter-remove-private-as`,
`bgp-filter-family`, `bgp-filter-irr`, and `bgp-role` (RFC 9234 roles). External
filter plugins can be written in any language over the `filter-update` contract
and receive only the fields they declare.
<!-- source: internal/component/policy/match.go -- MustRegisterMatchCondition -->
<!-- source: pkg/plugin/rpc/types.go -- FilterUpdateBatchInput, FilterDecl -->

Named address groups (`policy address-group`) can be referenced as `@<name>`
inside BGP `prefix-list` entries (applying each entry's `ge`/`le` bounds to
every resolved member in both families) alongside `statement` `when prefix` and
`when next-hop`, BGP dynamic peer `range`, `blackhole prefixes`, CoPP
`trusted-source`, MRT `peer-filter`, and looking-glass `next-hop-range`.
<!-- source: internal/component/bgp/plugins/filter_prefix/config.go -- parsePrefixLists, parseOneEntry -->
<!-- source: internal/component/policy/match_prefix.go -- CompilePrefixEntries, ExpandPrefixBounds -->
<!-- source: internal/component/config/bgp_neighbor_sources.go -- BGPRemoteRanges -->
<!-- source: internal/component/bgp/blackholecfg/blackholecfg.go -- Parse -->
<!-- source: internal/plugins/copp/config.go -- parseTrustedSources -->
<!-- source: internal/plugins/mrt/component.go -- Component.shouldRecord -->
<!-- source: internal/component/config/lg_next_hop_ranges.go -- ExtractLGNextHopRanges -->

Statements compose cleanly in ordered chains (including multi-prefix UPDATE
splitting when prefixes in one BGP UPDATE match rules with distinct attribute
edits):

```text
policy {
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
filter {
    import {
        filters [ ALLOW-X-AND-Y ];
        final deny;
    }
}
```
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- filter-policy -->
<!-- source: internal/component/bgp/plugins/filter_prefix/ -- bgp-filter-prefix cmd-4 -->
<!-- source: internal/component/bgp/plugins/filter_aspath/ -- bgp-filter-aspath cmd-5 -->
<!-- source: internal/component/bgp/plugins/filter_community_match/ -- bgp-filter-community-match cmd-6 -->
<!-- source: internal/component/bgp/policychain/statement_ops.go -- compileStatementRuleOps -->
<!-- source: internal/component/bgp/plugins/filter_path_asn/ -- bgp-filter-path-asn cmd-8 -->

An EBGP session with no import policy at the bgp, group or peer level
contributes no route to the Decision Process, and one with no export policy is
sent no route from any source, as RFC 8212 Section 3 requires. FRR applies the
same default at run time
(`bgp ebgp-requires-policy`, on by default, with a `no` form to turn it off),
and BIRD refuses such a configuration at load ("EBGP requires explicit import
policy"). Ze applies it at run time like FRR, logs one warning per closed
direction when the session reaches Established with the exact `set` command
that adds the policy, and offers no switch to turn it off: an explicit
`final accept` is the operator's statement that a direction is open.
`ze exabgp migrate` writes that explicit accept on every migrated peer.
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.AcceptsAtEnd -->
<!-- source: internal/component/bgp/reactor/rfc8212_warning.go -- warnRFC8212AbsentPolicy -->
<!-- source: internal/exabgp/migration/migrate.go -- migrateSingleNeighbor -->

On IBGP, an ordinary selected route learned from another peer requires an
export policy. Explicit local announcements and routes carried by an eligible
explicit role keep their existing default. A configured accepting or rejecting
export policy is the operator's decision. Without an eligible output owner, an
internal peer has no ordinary learned-route output. These are Ze's route-kind
and ownership rules. The RFC 8212 requirement above applies to external sessions.
<!-- source: internal/component/bgp/filterapi/export_kind.go -- UnconfiguredExportAccepts -->
<!-- source: internal/component/bgp/filterapi/policy.go -- Policy.AcceptsExportAtEnd -->
<!-- source: internal/component/bgp/reactor/dissemination_snapshot.go -- ExportKind -->
<!-- source: internal/component/bgp/config/dissemination.go -- validateDisseminationOnGraph -->

Some community policy is config rather than a filter in a chain. The ingress
community filter carries `scrub-own-ga` for the RFC 7454 Section 11
own-Global-Administrator scrub, with a `scrub-keep-function` carve-out for the
function numbers customers signal on, `relation-tag` for the RFC 8195 relation
tag, and `blackhole-propagation` to bound how far a received BLACKHOLE route
travels. A route server acts on its clients' control communities (`0:X`, `RS:X`,
and the large `RS:101:X` to `RS:103:X` prepend request) and removes every one of
them, standard and large, before a client receives the route.
<!-- source: internal/component/bgp/wireu/community.go -- RSPrepend, StripControlCommunities, StripLargeControlCommunities -->

A `policy { statement }` rule carries its own `when` conditions over standard, large
and extended communities, so one rule changes only the routes that carry a
stated value and passes the rest through unchanged. Its `del { med; }` directive
is the mechanism RFC 4271 Section 5.1.4 requires, and it works on import chains
only.

Blackhole honoring (RFC 7999) is per session and off by default. One
`blackhole { communities; prefixes; }` container states both Section 3.3
conditions, and the same list gates the send side, so `send bgp <sel> blackhole`
reaches only the sessions that agreed. See
[`docs/config-reference.md`](config-reference.md#blackhole-rfc-7999).
<!-- source: internal/component/bgp/plugins/filter_community/yang/ze-filter-community.yang -- grouping community-filter-fields -->
<!-- source: internal/component/bgp/plugins/rib/yang/ze-rib.yang -- grouping blackhole-honor-fields -->

| Feature | Ze | BIRD 3 | BIRD 2 | FRR | OpenBGPd | GoBGP | bio-rd | ExaBGP | RustyBGP | rustbgpd | freeRtr |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Per-protocol import/export route policy | Yes: import and export filters for BGP, OSPF and IS-IS, import filters for static and connected routes, and one import filter over all sources | Yes: channels | Yes: channels | Yes: Zebra install filter and redistribution route-maps | BGP UPDATE policy | BGP RIB/peer policy | Unclear | Unclear | Unclear | Unclear | Unclear |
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
| Named policy definitions | Yes | Yes | Yes | Yes | Yes | Yes | Yes | No | Partial | Yes | Yes |
| Policy chaining | Yes | Yes | Yes | Yes | Yes | Yes | Yes | No | No | Yes | Yes |
| Custom filter language | No | Yes | Yes | No | Yes | No | No | No | No | No | No |
| External process policy | Yes | No | No | No | No | No | No | Yes | No | No | No |
| Plugin-based policy | Yes | No | No | No | No | No | No | No | No | No | No |

The per-protocol row was checked against primary documentation on 2026-11-13.
It compares where policy applies, rather than claiming identical route semantics.
Ze's [Loc-RIB attachments](guide/route-policy.md) retain rejected candidates and
leave IGP flooding intact. Both system-RIB placements, inside the daemon and
as an external process, run the same paired daemon tests against a real
kernel. The feature is declared Experimental.
<!-- source: internal/core/rib/locrib/policy.go -- admit -->
<!-- source: internal/component/policy/fields.go -- CheckChain -->
<!-- source: features/route-policy.md -- Meta -->
<!-- source: features/runs/route-policy.json -- the recorded run of the 30 paired cases -->

[BIRD 3.4.0](https://bird.nic.cz/doc/bird-3.4.0.html)
and [BIRD 2.20.0](https://bird.nic.cz/doc/bird-2.20.0.html)
apply import/export filters on protocol channels. FRR documents
[per-protocol Zebra kernel-install filters](https://docs.frrouting.org/en/stable-10.7/zebra.html#zebra-route-filtering)
and export route-maps for [OSPF](https://docs.frrouting.org/en/stable-10.7/ospfd.html#redistribution)
and [IS-IS redistribution](https://docs.frrouting.org/en/stable-10.7/isisd.html#isis-router).
[OpenBGPD](https://man.openbsd.org/bgpd.conf.5#FILTER) documents incoming/outgoing
BGP UPDATE filters. [GoBGP 4.11.0](https://github.com/osrg/gobgp/blob/v4.11.0/docs/sources/policy.md#4-attaching-policy)
documents global RIB and peer policy assignments. These BGP-specific cells do
not establish IGP policy support. The remaining cells are Unclear because
their corresponding behavior was not verified.
<!-- source: https://bird.nic.cz/doc/bird-3.4.0.html -- Protocols and channels -->
<!-- source: https://bird.nic.cz/doc/bird-2.20.0.html -- Protocols and channels -->
<!-- source: https://docs.frrouting.org/en/stable-10.7/zebra.html -- zebra Route Filtering -->
<!-- source: https://docs.frrouting.org/en/stable-10.7/ospfd.html -- Redistribution -->
<!-- source: https://docs.frrouting.org/en/stable-10.7/isisd.html -- ISIS router -->
<!-- source: https://man.openbsd.org/bgpd.conf.5 -- FILTER -->
<!-- source: https://github.com/osrg/gobgp/blob/v4.11.0/docs/sources/policy.md -- Attaching policy -->

## Security

| Feature | Ze | BIRD 3 | BIRD 2 | FRR | OpenBGPd | GoBGP | bio-rd | ExaBGP | RustyBGP | rustbgpd | freeRtr |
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
| Boot-time management-plane exposure guard | Yes | Unclear | Unclear | Unclear | Unclear | Unclear | Unclear | Unclear | Unclear | Unclear | Unclear |

**Boot-time management-plane exposure guard:** Ze refuses to bind any
management listener on a non-loopback address with no authentication. The
check covers the web server in insecure mode, MCP, gNMI, the API server that
serves REST and gRPC, and looking-glass endpoints in credential modes (`secret`
and `user`, while `looking-glass` requires an explicit `auth-mode` with no
default). It runs once, after every address and credential is
resolved and before anything binds: exposed addresses stay down and are
reported under `doctor-service-not-started` with their fix, while loopback or
protected addresses and the rest of ze keep running. A wildcard address, an
empty address, a DNS name, and
`localhost` all count as non-loopback, and a surface that declares itself
unauthenticated with no resolved address is refused rather than passed. A
non-loopback MCP, gNMI, or credential-mode (`secret`/`user`) looking-glass
listener must also serve TLS: without TLS it is refused even when it
authenticates. A reload re-runs the same check against
the rebuilt authentication and rejects an unsafe migration.
<!-- source: internal/component/config/loader_extract.go -- MCPExposure, GNMIExposure -->
<!-- source: internal/component/config/lg_transport.go -- ResolveEffectiveLG, PlanLGEndpoints -->

The web listener also serves a certificate named in the PKI store rather than a
self-signed one. It sends the leaf certificate and every stored intermediate, it
stops the server when the name does not resolve, and it rotates the material on
reload through a per-handshake lookup with no rebind.

The other ten daemons are marked `Unclear` because this claim was not checked
against their source. Several of them expose no comparable management plane, so
`Unclear` here says the comparison was not made, not that the guard is missing
from something that needs one.
<!-- source: cmd/ze/hub/mgmt_guard.go -- filterMgmtListener, filterAPIConfig --> <!-- source: internal/core/network/exposure.go -- ListenAddrIsLoopback, Exposure.Plan, Exposure.Refusals -->
<!-- source: cmd/ze/hub/main.go -- filterMgmtListener call sites -->
<!-- source: internal/component/web/yang/ze-web-conf.yang -- leaf certificate -->

## Monitoring & Observability

| Feature | Ze | BIRD 3 | BIRD 2 | FRR | OpenBGPd | GoBGP | bio-rd | ExaBGP | RustyBGP | rustbgpd | freeRtr |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Prometheus metrics | Yes | No | No | Yes | No | Yes | Yes | No | No | Yes | No |
| Structured logging (JSON) | Yes | No | No | No | No | No | Yes | No | No | Yes | No |
| BMP (RFC 7854) | Yes | Yes | Yes | Yes | No | Yes | Yes | No | Partial | Yes | Yes |
| MRT dump (RFC 6396) | Yes | Yes | Yes | Yes | Yes | Yes | No | No | Yes | Yes | Yes |
| Session capture and replay | Yes | Unclear | Unclear | Unclear | Unclear | Unclear | Unclear | Unclear | Unclear | Unclear | Unclear |
| Writes a pcap of its BGP sessions | Yes | No | No | No | No | No | No | No | No | No | No |
| Decodes a pcap of a BGP session | Yes | No | No | No | No | No | No | No | No | No | No |
| Flow export (sFlow/NetFlow/IPFIX) | Yes | No | No | No | No | No | No | No | No | No | No |
| Streaming route events | Yes | No | No | No | No | Yes | Yes | Yes | No | Yes | No |
| JSON event protocol | Yes | No | No | No | No | No | No | Yes | No | No | No |
| Built-in DNS resolver | Yes | No | No | No | No | No | No | No | No | No | No |
| Static DNS name-servers | Yes | No | No | Yes | No | No | Yes | Yes | No | No | No |
| Built-in PeeringDB/IRR/Cymru | Yes | No | No | No | No | No | No | No | No | No | No |
| Unified operational reports (`show warnings` / `show errors`) | Yes | Partial | Partial | Partial | Partial | No | No | No | No | No | Partial |
| SNMP agent (AgentX/MIB) | No | No | No | Yes | No | No | No | No | No | No | Yes |

**Session capture and replay:** Ze records one peer's inbound protocol events as
raw wire bytes in a JSONL file, and `le test replay` feeds that file back through
the same read path with a fake clock, so a session bug on an operator's box
reproduces on a developer's machine. This is not MRT: MRT records ROUTES for
analysis, after decoding, while a capture records the BYTES the peer sent,
including the malformed UPDATE that MRT would never represent. The other ten
daemons are marked `Unclear` because this claim was not checked against their
source; several ship MRT, which the row above already counts, and MRT is a
different capability.

<!-- source: internal/component/bgp/reactor/capture_replay.go -- sessionCapture, teeCapture -->
<!-- source: internal/test/cli/cmd_replay.go -- runReplay -->

**Writes and decodes a pcap:** `show capture-raw dump bgp pcap` writes the
recorded messages as a pcap Wireshark dissects as BGP, and `ze bgp decode pcap`
reads one back, reassembling each TCP direction first. The reader takes a
tcpdump capture too, so an operator decodes a colleague's file without ze
having produced it. ExaBGP decodes hexadecimal from standard input, which
`ze bgp decode -` now matches, but it reads no pcap. The other ten daemons are
marked `No` because none documents a pcap writer or reader of its own; an
operator captures with tcpdump and reads the file in Wireshark.

<!-- source: internal/plugins/diag/cmd/pcap.go -- exportBGPPcap -->
<!-- source: internal/component/bgp/cli/decode_pcap.go -- decodePcapInput -->

<!-- source: internal/core/report/report.go -- cross-subsystem report bus -->
<!-- source: internal/component/cmd/show/show.go -- handleShowWarnings, handleShowErrors -->

**Built-in DNS resolver and static DNS name-servers:** Ze carries two
resolvers. The router's own lookups use a cached stub resolver, and
`service dns-resolver` is a caching forwarder that answers the hosts behind
Ze. Every place Ze uses or hands out a DNS server takes it from a `dns-source`
list that names where the servers come from, in fall-through order:
`configured` (the servers written for that consumer), `received` (the
resolvers Ze learned from DHCPv4, DHCPv6, IPCP and RA RDNSS, optionally
narrowed to named interfaces), `self` (Ze's own address on the client's
link, for its LAN resolver to answer) and
`radius` (the MS-Primary-DNS-Server and MS-Secondary-DNS-Server a RADIUS
server sends for one subscriber, RFC 2548). The consumers are the router
(`system dns-source`), the LAN resolver's upstreams, option 6 of each DHCPv4
subnet, the RDNSS option of each Router Advertisement unit, and the IPCP DNS
options of the subscriber pool (`l2tp pool`), the only consumer that takes
`radius`. A consumer with no list written uses its configured servers when
it has any and passes the learned ones on when it has none, and the pool puts
the RADIUS servers before both. `show system dns`
prints the learned records and every consumer's selection, and `ze doctor`
warns when a list that names `received` selects nothing, when a named
interface holds no learned resolver, and when `self` hands out an address no
resolver listener answers on.

<!-- source: internal/core/dnssource/select.go -- StatedDefault, Select, List.Received -->
<!-- source: internal/plugins/dnsresolver/config.go -- forwardDefault -->
<!-- source: internal/plugins/dhcpserver/config.go -- subnetDNSDefault -->
<!-- source: internal/component/iface/ra_dns_source.go -- raRDNSSDefault -->
<!-- source: internal/component/l2tp/plugins/pool/dns_source.go -- poolDNSDefault, selectSubscriberDNS -->
<!-- source: internal/component/l2tp/plugins/authradius/extract_dns.go -- extractMSDNSServers -->
<!-- source: internal/plugins/system-dns-cmd/cmd/show_dns.go -- showSystemDNS -->
<!-- source: internal/component/config/system/doctor_dns_source.go -- doctor-dns-source warnings -->

Most BGP daemons expose operational issues through a mix of per-command
output (`show protocols all` in BIRD, `show bgp summary` in FRR, counters
in OpenBGPd) rather than a single aggregated view. Ze provides a cross-
subsystem report bus: any subsystem can push warnings (state-based) or
errors (event-based) onto a single place, and `ze show warnings` /
`ze show errors` return the aggregate as structured JSON. The login
banner reads the same source, so nothing is silently hidden. See
[`docs/guide/operational-reports.md`](guide/operational-reports.md).

SNMP is a deliberate non-goal, not a gap: FRR and freeRtr both expose
legacy AgentX/MIB agents, but Ze's operational surface (Prometheus, gNMI,
gRPC, structured JSON events) already covers what those MIBs would carry,
without maintaining a second protocol stack to do it.

## API & Programmability

| Feature | Ze | BIRD 3 | BIRD 2 | FRR | OpenBGPd | GoBGP | bio-rd | ExaBGP | RustyBGP | rustbgpd | freeRtr |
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
| MCP (Model Context Protocol) server, revision 2026-07-28 | Yes | No | No | No | No | No | No | No | No | No | No |
| MCP `server/discover` capability advertisement | Yes | No | No | No | No | No | No | No | No | No | No |
| MCP elicitation (form mode, via Multi Round-Trip Requests) | Yes | No | No | No | No | No | No | No | No | No | No |
| MCP background tasks (`io.modelcontextprotocol/tasks` extension, polled) | Yes | No | No | No | No | No | No | No | No | No | No |
| MCP Apps (UI resources, `io.modelcontextprotocol/ui` extension) | Yes | No | No | No | No | No | No | No | No | No | No |
| MCP cacheable results (`ttlMs`, `cacheScope`) | Yes | No | No | No | No | No | No | No | No | No | No |
| SSH CLI access | Yes | No | No | No | No | No | No | No | No | No | Yes |

**Shared definitions:** this row describes how a command, configuration node,
plugin, RPC, or event can be defined once and used by the CLI, web interface,
REST/gRPC, MCP, generated docs, completion, authorization, and audit. FRR has
partial YANG/API evidence. freeRtr has integrated CLI, NETCONF, and help
generation, but the inspected sources did not show shared definitions supplying
all of those interfaces as they do in Ze.
<!-- source: docs/architecture/api/commands.md -- Which surfaces offer a command -->

**MCP scope for this table:** Ze's rows describe MCP protocol revision
`2026-07-28` as implemented in the inspected checkout. `No` in the other columns
means no MCP server was found in the inspected scope of that project, not a
claim that none exists anywhere.

**The tool surface is two handcrafted tools plus one per command.** `ze_execute`
dispatches a raw command, and `ze_reference` returns the machine-readable AI
reference. Beside those, Ze generates one typed tool for every command in the
registry, named from the command path (`show bgp peer` becomes `ze_show_bgp_peer`).
A plugin that registers a command therefore adds its own tool with no MCP code.
<!-- source: internal/component/mcp/tools.go -- handcraftedNames, toolName, generateTools -->

**Ze's elicitation changed shape, and the row names the shape.** Ze shipped
server-initiated `elicitation/create` under revision `2025-06-18`. Revision
`2026-07-28` removed protocol-level sessions and the server-to-client stream.
That revision also states that a server "**MUST NOT** send independent JSON-RPC
*requests*" on any stream.

A server can therefore no longer push a prompt. The server returns the prompt
instead, as a Multi Round-Trip Request: `ze_execute` called without a `command`
answers `resultType: "input_required"` with an `inputRequests` map. The client
then retries the original call with `inputResponses`, which carries the value.

Two limits qualify the `Yes`. Ze emits **form mode only**, and url mode is not
implemented. Ze also attaches no `requestState`. That omission is conformant,
because requirement 6 asks for "at least one of `inputRequests` or
`requestState`" and `inputRequests` alone meets it. But Ze holds no
continuation state across a retry, and Ze does not support a flow that needs
one.
<!-- source: internal/component/mcp/mrtr.go -- inputRequiredForMissingCommand, rejectUnsolicitedRequestState -->
<!-- source: internal/component/mcp/elicit.go -- newElicitRequest, elicitModeForm -->

## Operations

| Feature | Ze | BIRD 3 | BIRD 2 | FRR | OpenBGPd | GoBGP | bio-rd | ExaBGP | RustyBGP | rustbgpd | freeRtr |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Crash capture (syslog + file) | Yes | No | No | No | No | No | No | No | No | No | No |
| Config error diagnostics | Yes | No | No | No | No | No | Partial | No | No | Yes | Partial |
| Runtime health monitoring | Yes | No | No | No | No | No | No | No | No | No | No |
| Pre-start readiness checks | Yes | No | No | No | No | No | No | No | No | No | No |
| Product doctor/debug workflow | Yes | No | No | No | No | No | No | No | No | No | Partial |
| Don't Fragment path probing (ping/traceroute with the reported next-hop MTU) | Yes | No | No | No | No | No | No | No | No | No | No |
| Tunnel MTU sizing from live path measurement for IPsec, GRE, WireGuard, VXLAN, and IP-in-IP (`show mtu`) | Yes | No | No | No | No | No | No | No | No | No | No |
| Tunnel path measured over the live IKE SA (a padded INFORMATIONAL exchange, so a path that filters ICMP is still measured) | Yes | No | No | No | No | No | No | No | No | No | No |
| Docker image | Yes | Yes | Yes | Yes | No | Yes | Yes | Yes | No | Yes | Yes |
| Built-in OCI container runtime | Yes (Linux only, not part of the first release) | ? | ? | ? | ? | ? | ? | ? | ? | ? | ? |
| netlab lab integration | Yes (daemon, in-repo, unvalidated) | No | Yes (daemon) | Yes (device) | Yes (device) | Not found | Not found | Not found | Not found | Not found | Not found |
| Fuzz testing | Yes | No | No | No | No | No | Yes | No | No | Yes | No |
| Interop test suite | Yes | No | No | No | No | No | Partial | No | No | Yes | Yes |
| Static routes (ECMP+BFD) | Yes | Yes | Yes | Yes | Yes | No | No | No | No | No | Yes |
| Configurable administrative distance arbitrating connected and static against BGP and the IGPs | Yes | Yes (preference) | Yes (preference) | Yes | No | No | Unclear | No | No | Unclear | Unclear |
| Policy-based routing (PBR) | Yes | No | No | Yes | No | No | No | No | No | No | Yes |
| FIB/kernel integration | Yes | Yes | Yes | Yes | Yes | Yes | Yes | No | No | No | Yes |
| Sysctl management | Yes | No | No | Partial | Partial | No | No | No | No | No | No |
| Sysctl profiles | Yes | No | No | No | No | No | No | No | No | No | No |
| Route server mode | Yes | Yes | Yes | Yes | Yes | Yes | Yes | No | No | Yes | Yes |
| Route server pre-policy Adj-RIB-In (RFC 7947 §2.1) | Yes (`rs-client true`) <!-- source: internal/component/bgp/reactor/reactor_notify.go -- retainDeniedIngress, enqueueFilteredIngress --> | Yes | Yes | Yes | Yes | Yes | Unclear | No | No | Yes | Unclear |
| Dynamic neighbors | Yes | Yes | Yes | Yes | No | Yes | No | No | Yes | No | Yes |
| Looking glass | Yes (explicit `open`, `secret`, or `user` AAA/RBAC with TLS enforcement) | Yes | Yes | No | Yes | No | Yes | No | No | Yes | Yes |
| Multicast RPF lookup | Yes | No | No | Yes | No | No | No | No | No | No | Yes |
| BFD integration | Partial | Yes | Yes | Yes | No | No | No | No | No | No | Yes |
| Firewall (nftables) | Yes | No | No | Yes | Yes | No | No | No | No | No | Yes |
| IPv6 Router Advertisement sender (radvd role) | Yes | No | No | Yes | No | No | No | No | No | No | Unclear |
| IPv6 CPE (RFC 7084): PPPoE client with IPv6CP, DHCPv6 prefix delegation, LAN /64 and CE Router Advertisements | Partial | ? | ? | ? | No | No | No | No | No | No | ? |
| Modular subsystem loading | Yes | Partial | Partial | No | No | No | No | No | No | No | No |
| Config commit/rollback (candidate + active) | Yes | No | No | No | No | No | No | No | No | No | No |
| Schema discovery (CLI) | Yes | No | No | No | No | No | No | No | No | No | No |
| Healthcheck tool | Yes | No | No | No | No | No | Partial | Yes | No | No | No |
| SMART disk management | Yes | No | No | No | No | No | No | No | No | No | No |
| PeeringDB prefix integration | Yes | No | No | No | No | No | No | No | No | No | No |
| Propagation benchmark tool | Yes | No | No | No | No | No | No | No | No | No | No |
| Update groups | Auto | No | No | Explicit | No | No | No | No | No | No | No |
| Daemon-wide routing drain on SIGTERM/stop (BGP, OSPF, IS-IS) | Yes | No | No | No | No | No | ? | ? | ? | ? | ? |

**Built-in OCI container runtime:** Ze runs confined OCI containers directly
under the `container` configuration root using a patched `libcontainer` runtime
with its init role inside the `ze` binary (`ze_container` build tag, Linux
only), with digest-addressed image storage, bridge networking, port publishing,
`show container list` / `log` / `monitor container log`, spanning doctor
checks, and Prometheus state metrics
([docs/guide/containers.md](guide/containers.md)). The default Linux build
carries it, but Ze's feature record keeps it outside the first release. The
other columns read `?` because built-in container hosting was not checked against those projects.
<!-- source: internal/plugins/container/register.go -- registerContainer -->
<!-- source: internal/plugins/container/yang/ze-container-conf.yang -- container container -->
<!-- source: features/containers.md -- Scope future -->

**Daemon-wide routing drain on SIGTERM/stop:** Ze runs an opt-in pre-stop drain
phase across BGP (`bgp drain-on-shutdown`, RFC 8326 `GRACEFUL_SHUTDOWN` plus
iBGP `LOCAL_PREF 0`), OSPF (`ospf drain-on-shutdown`, RFC 6987 `MaxLinkMetric`
plus raised external and stub metrics, or RFC 3623 Grace-LSAs on `restart`),
and IS-IS (`isis drain-on-shutdown`, RFC 3787 overload bit plus raised IP
reachability metrics) before tearing down sessions, bounded by a 60 s daemon
ceiling with second-signal abort and systemd `TimeoutStopSec=90` /
`KillMode=mixed`. All waits default to `0`. Open-source routing peers checked
(FRR, BIRD 2/3, OpenBGPd, GoBGP) tear sessions down immediately on `SIGTERM`
rather than running a coordinated stop-time drain (FRR removed its 2005 OSPF
shutdown wait in 2023). The remaining columns read `?` because they were not
checked for stop-time drain.
<!-- source: cmd/ze/hub/drain.go -- runStopDrain, stopSignals -->
<!-- source: internal/component/bgp/plugin/drain.go -- handleBGPDrain -->
<!-- source: internal/plugins/ospf/drain.go -- drainExternalMetric, graceReasonForCause -->
<!-- source: internal/plugins/isis/drain.go -- engine.drain -->

**IPv6 Router Advertisement sender:** Ze sends Router Advertisements on an
interface unit (RFC 4861), so a separate radvd is not needed for SLAAC, a
default router, or RDNSS resolvers. FRR does the same work in zebra, through its
`ipv6 nd` interface commands. The other BGP daemons in this table manage no
interfaces at all, so the row is `No` for them rather than a gap. freeRtr is
marked `Unclear`: it runs its own IP stack, and this claim was not checked
against its source.
<!-- source: internal/plugins/iface/ra/sender_linux.go -- Router Advertisement send loop -->
<!-- source: internal/component/iface/yang/ze-iface-conf.yang -- container router-advertisement -->

**IPv6 CPE:** Ze can be the IPv6 customer edge router of a PPPoE access line. The
PPPoE client negotiates IPv6CP beside IPCP (RFC 5072) and takes its default route
and a SLAAC address from the access concentrator's Router Advertisements. The
DHCPv6 client on the session device asks for a delegated prefix, a LAN unit numbers
a /64 from it, and that unit's Router Advertisements carry the /64, a Route
Information option for the whole prefix (RFC 4191), and a Router Lifetime of 0
while the WAN holds no default route (RFC 7084 G-4, G-5, L-3, L-4). The row is
`Partial` because the RFC 7084 summary still records gaps, among them: IPv6
forwarding does not wait for the delegated prefix (G-3), no LAN DHCPv6 server
(L-8, L-10), no DNS Search List option (L-11), no ULA handling (ULA-4, ULA-5),
no DHCPv6 started by the M or O flag of a received advertisement (WAA-6, WPD-4),
and no ICMPv6 Destination Unreachable code 5 for forwarded packets that use an
address from an invalidated prefix (L-14). OpenBGPd, GoBGP, bio-rd, ExaBGP, RustyBGP and rustbgpd manage no
interfaces, so their cells are `No`. BIRD, FRR and freeRtr read `?`: the CPE
role needs a PPPoE and a DHCPv6 client beside the Router Advertisement sender,
and this row was not checked against their source.
<!-- source: internal/component/l2tp/pppoeclient/ipv6cp_client.go -- receiveNak, applyIPv6CP -->
<!-- source: internal/component/iface/delegated_prefix.go -- deriveDelegatedAddress -->
<!-- source: internal/plugins/iface/ra/advertiser.go -- build, routerLifetime, urgent -->
<!-- source: standards/rfc/short/rfc7084.md -- RFC7084-4.1-3, RFC7084-4.3-10, RFC7084-4.3-11, RFC7084-4.3-12, RFC7084-4.3-2, RFC7084-4.3-3, RFC7084-4.2-15, RFC7084-4.2-22, RFC7084-4.3-14 -->

**Administrative distance:** `rib { distance { } }` sets one distance per
protocol, and every leaf decides which route the kernel forwards on. Connected
prefixes and main-table static routes are paths in the same Loc-RIB as BGP, OSPF
and IS-IS, so the declared number arbitrates between them, and one FIB writer
programs the winner. A connected winner withdraws Ze's own route, because the
kernel already holds the connected one. A static route in a named table is
programmed straight into that table, where nothing competes with it. FRR does the
same with `distance`, and BIRD with each protocol's `preference`. OpenBGPd,
GoBGP, ExaBGP and RustyBGP run no static or connected protocol to arbitrate
against, so the row is `No` for them. bio-rd, rustbgpd and freeRtr are marked
`Unclear`, because this claim was not checked against their source.
<!-- source: internal/component/sysrib/yang/ze-rib-conf.yang -- container distance -->
<!-- source: internal/plugins/static/locrib.go -- staticPath, inMainTable -->
<!-- source: internal/plugins/connected/locrib.go -- the connected Loc-RIB path and its distance -->

**netlab lab integration:** [netlab](https://netlab.tools) builds a lab from a YAML
topology and runs each node under containerlab. Scope: netlab 26.08, inspected at
`netsim/daemons/` and `netsim/devices/`. `Not found` means not found in that scope.
BIRD is a daemon there and the recipe builds BIRD 2.19.1, so the BIRD 3 column is `No`
rather than a gap. OpenBGPd is reached through the `openbsd` device and a vrnetlab
image. FRR is reached through a device and the `quay.io/frrouting/frr:10.6.1`
container.

Each daemon declares what it supports in a `features:` block. Ze declares 6 keys
(initial, bgp, ospf, isis, bfd, routing), BIRD declares 10, and FRR declares 19. FRR
covers EVPN, MPLS, SR, SRv6, VRF, VXLAN, VLAN, LAG and STP. Ze declares none of them
in `deploy/netlab/ze.yml` (Ze implements Linux kernel bond/LACP, proven in QEMU on `7.3.0-ze`, and post-release VPP bond/LACP, proven on VPP v26.06).
IS-IS is the one place where the ze daemon declares a protocol the BIRD daemon does
not.

Every ze key is rendered and parsed by `./le test netlab check`. No key is
validated against netlab's own integration tests, because a live lab was never started
here. Ze's artifacts are in this repository at `deploy/netlab/` and are not upstream
yet.
<!-- source: deploy/netlab/ze.yml -- features, daemon_config -->
<!-- source: internal/plugins/iface/netlink/bond_linux.go -- CreateBond, UpdateBond, BondAddMember, BondDelMember -->
<!-- source: internal/plugins/iface/vpp/bond.go -- CreateBond, BondAddMember, BondDelMember, fillBondInfos -->
<!-- source: netlab 26.08 (Python package netsim, __init__.py __version__) -- netsim/daemons/bird.yml features and clab.sw_version 2.19.1; netsim/devices/frr.yml features and clab.image; netsim/devices/openbsd.yml clab.image -->

**Update groups:** Ze automatically groups peers by encoding context (ContextID) and builds each UPDATE once per group, fanning out the wire bytes to all members. No configuration needed. FRR requires explicit peer-group assignment for update group optimization. BIRD batches updates in its write loop but does not have a cross-peer build-sharing mechanism.
<!-- source: internal/component/bgp/reactor/update_group.go -- automatic grouping by sendCtxID -->

**Reactor RS fast path:** For route-server deployments, Ze can forward eligible UPDATEs from the session read goroutine without the plugin dispatch round trip. This is not a policy bypass: the fast path runs each destination's active export filters itself, and an export filter that could not run, or an export filter refusal that must be withdrawn one address family at a time returns that destination to the plugin rail. A policy rejection sends withdrawals rather than leaving an earlier route installed. Mixed-family updates are reconsidered per section when a next-hop refusal is field-specific or their withdrawals cannot share one layout. Whole-UPDATE policy rejection keeps a merged withdrawal when its layout permits one. Updates assigned to cached forwarding stay on that rail to preserve ordering. Enabled via `rs-fast-path` in the peer group behavior config.
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRS, reactorForwardRSSection -->

**Config completeness:** a YANG-modeled daemon can accept a config subtree that reaches no code. Ze fails the build when that happens: `TestConfigSchemaRootsClaimed` resolves the whole config schema, unions the config roots the plugin registry declares with the handler paths the schema registry binds, and fails on a subtree neither covers. The inverse runs too, so a declared config root that names no schema node fails as well. Exceptions are recorded in one file, each with a reason and the file and symbol that reads the path. At run time `ze doctor` reports `doctor-config-root-unclaimed` for a configured subtree the running binary delivers to nobody, which is what an operator sees when a plugin is compiled out or did not start.
<!-- source: internal/component/plugin/all/config_claims_test.go -- TestConfigSchemaRootsClaimed -->
<!-- source: internal/component/config/claims/claims.go -- Audit, AllowlistPath -->

## Best-Path Selection

ExaBGP does not perform best-path selection -- it forwards all received routes to external
processes and injects routes from them. It is a route injector/receiver, not a router.

| Step | Ze | BIRD 3 | BIRD 2 | FRR | OpenBGPd | GoBGP | bio-rd | ExaBGP | RustyBGP | rustbgpd | freeRtr |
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

Ordinary BGP transit is distinct from route-server service. The
`bgp-best-route-transit-frr` and `bgp-best-route-transit-bird` scenarios
exercise selected output through Ze without a route-server plugin: a native
winner, its retained backup, final withdrawal and a recipient export
exclusion beside useful surviving output. Those assertions do not by
themselves establish a passing interop result; native runs provide that
evidence. Learned output requires the recipient's configured export policy.
<!-- source: internal/le/interoplab/bgp/check_best_route_transit.go -- checkBestRouteTransit -->

## OSPF Standards Coverage

The tables above compare BGP. This one compares OSPF in Ze, FRR and BIRD.
freeRtr implements OSPF too, and it was not checked for this table.

**Version basis.** Ze at commit `35f84e060`, with the cells for RFC 8362, 8666,
8665, 5286, 7684, 3630 and 4577 checked again at `11481de3ea` (2026-12-21). FRR at release tag `frr-10.7.1`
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

| RFC | Ze | FRR 10.7.1 | BIRD 2.19.2 / 3.3.2 |
| --- | --- | --- | --- |
| 8362 OSPFv3 Extended LSAs | Originates 3 of the 7 LSA types, and only under segment routing. On receipt, read for Prefix-SIDs and for BGP-LS export. Route calculation (SPF) does not use them. See the note below | No. The OSPFv3 LS-type list in `ospf6d/ospf6_lsa.h` ends at `GRACE_LSA 0x000b` and bounds the handler table there | No. Absent from the maintainers' own standards list in `proto/ospf/ospf.c` |
| 8666 OSPFv3 Segment Routing | Originates and consumes: installs labels to the MPLS FIB. 6 MUST-level gaps declared | No. `ospf6d/` holds no `ospf6_sr.*`, and OSPFv3 SR is defined over the Extended LSAs above | No. Same standards list |
| 8665 OSPFv2 Segment Routing | Originates and consumes: installs labels. 14 MUST-level gaps declared | Yes: `segment-routing on`, `ospfd/ospf_sr.c`. Upstream marks it EXPERIMENTAL | No. Same standards list |
| 5286 Loop-Free Alternate | Originates nothing on the wire, correctly. Computes LFA and TI-LFA and shows them in `show rib ospf \| fast-reroute`. Gap: the Linux kernel gets the primary path only, so the backup is not used when the primary link fails | TI-LFA only: `fast-reroute ti-lfa`, and the docs say it requires a Segment Routing configuration. FRR's RFC 5286 code is `isisd/isis_lfa.c`, which `ospfd` does not use | No. The OSPF grammar in `proto/ospf/config.Y` has no LFA, backup or alternate keyword |
| 7684 Extended Prefix and Link | Originates and consumes: Segment Routing reads the prefix SIDs. A received Adj-SID is read only to compute TI-LFA repair paths, which the kernel does not carry (see RFC 5286) | Yes: `ospfd/ospf_ext.c`, a direct RFC 7684 implementation | No. Same standards list |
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

<!-- source: internal/plugins/ospf/v3/types/lsa.go -- the Extended LSA types -->
<!-- source: internal/plugins/ospf/sr_origination_v6.go -- v6OriginateSR -->
<!-- source: internal/plugins/ospf/te_originate.go -- teOriginateType1, teOriginateType6 -->
<!-- source: internal/plugins/ospf/ldp_sync.go -- effectiveP2PCost, ldpSyncWithholdTransit -->
<!-- source: internal/plugins/ospf/spf/lfa.go -- the LFA and TI-LFA computation -->
<!-- source: internal/plugins/fib/kernel/nexthop_linux.go -- buildRichRoute, which sends the primary path only -->
<!-- source: internal/plugins/ospf/sr_tilfa.go -- srRemoteAdjSID -->
<!-- source: internal/plugins/ospf/sr_reception_v6.go -- v6ReceivedPrefixSIDs -->
<!-- source: standards/rfc/short/rfc8666.md -- the {gap} rows -->
<!-- source: internal/plugins/ospf/sr_install.go -- srRemoteCapabilities, srRemotePrefixSIDs -->

## Positioning

**Ze** is an open-source network operating system and the successor to ExaBGP. It runs as a
daemon on any Linux (systemd or any process manager) or as a dedicated appliance image built
with gokrazy for purpose-built hardware -- same binary, same config. It speaks BGP, manages
network interfaces (ethernet, bridge, VLAN, tunnels, WireGuard, DHCP, and Linux kernel bond/LACP proven on `7.3.0-ze` in QEMU, plus post-release VPP bond/LACP proven on VPP v26.06), installs routes into
the Linux kernel FIB (recursive next-hop resolution, ECMP nexthop groups, route type/metric/table, MPLS label push/swap/pop from BGP labeled unicast, SRv6), and serves a config editor over SSH and a web UI. It can also program VPP, which works
but is not supported in the first release. A plugin
architecture with YANG-modeled schemas allows extending the engine without modifying it.
Lazy-parsed wire format and pool-based attribute deduplication reduce memory overhead; when
encoding contexts match, UPDATEs are forwarded without re-parsing. Written in Go, with an
overhead estimated at 10-15% vs. C/Rust from reading the code, not from a measurement (see
[Performance Trade-offs](DESIGN.md#performance-trade-offs)). ExaBGP configuration files can be
migrated via `ze exabgp migrate`. Built-in RPKI validation, policy filters (prefix-list,
AS-path regex, community matching, attribute modification), Prometheus metrics, and structured
JSON logging. The web UI automatically enriches displayed values using YANG-declared decorators
(e.g., AS numbers annotated with organization names via Team Cymru DNS). External process
plugins can filter routes through the `filter-update` call.
<!-- source: internal/component/bgp/wireu/wire_update.go -- lazy-parsed WireUpdate -->
<!-- source: internal/plugins/iface/netlink/bond_linux.go -- CreateBond, UpdateBond, BondAddMember, BondDelMember -->
<!-- source: internal/plugins/iface/vpp/bond.go -- CreateBond, BondAddMember, BondDelMember, fillBondInfos -->
<!-- source: internal/component/bgp/attrpool/pool.go -- pool-based attribute dedup -->
<!-- source: internal/core/bgp/context/registry.go -- ContextID encoding context matching -->
<!-- source: internal/component/bgp/plugins/rpki/register.go -- RPKI validation plugin -->
<!-- source: internal/component/web/decorator.go -- DecoratorRegistry, YANG decorator framework -->
<!-- source: internal/plugins/exabgp/main.go -- ze exabgp migrate -->
<!-- source: pkg/plugin/rpc/types.go -- FilterUpdateBatchInput -->

**ExaBGP** is the automation specialist. It pioneered the external-process model where BGP events
are delivered as JSON to stdin/stdout of user scripts in any language. Deployed worldwide for
traffic engineering, DDoS mitigation, route injection, and SDN integration. Broad address family
support. Single-threaded Python, no RIB, no best-path selection, no route reflection -- by design.
It is a route injector and event source, not a router.

**rustbgpd** is an API-first BGP daemon targeting IX route server and SDN controller use cases.
It trades address family breadth for modern operational tooling (gRPC, Prometheus, structured
logging, TUI, config diagnostics) and memory safety guarantees.

**bio-rd** is a Go BGP library and daemon originating from DE-CIX. Designed as an embeddable
library for building route servers and SDN controllers. Strong route server support with RFC 9234
(BGP Roles), BMP, and ECMP. IPv4/IPv6 unicast only -- no VPN, EVPN, FlowSpec, or other address
families. No Graceful Restart or Route Refresh. gRPC API with streaming RIB observation. Used in
production at IXPs. Apache-2.0 license.

**RustyBGP** is an experimental Rust BGP daemon by the GoBGP team (OSRG). It offers a
GoBGP-compatible gRPC API and multi-core design with low memory usage. Explicitly described as
"very basic BGP features" -- limited address family and policy support. Useful for research
and multi-core experimentation, not yet production-ready.

**FRR** is the most feature-complete open-source routing suite, covering BGP plus OSPF, IS-IS,
PIM, and more. Best choice when you need a full routing stack with broad AFI/SAFI coverage and
kernel FIB integration.

**BIRD 2/3** dominates IXP route server deployments. Best-in-class memory efficiency and a powerful
filter language. BIRD 3 (stable Dec 2024) adds multithreading for 5000+ peer scale. Lacks a programmatic API --
management is CLI/config-file only.

**GoBGP** pioneered the API-first model with gRPC as its primary interface. Broadest AFI/SAFI
coverage. Higher memory and CPU usage than C implementations at scale. Best as an SDN controller
or route injector rather than a high-performance router.

**OpenBGPd** is security-focused with privilege separation and OpenBSD heritage. Deployed at major
IXPs (LINX, Netnod). Lean, reliable, and standards-compliant with strong RFC coverage including
BGP Roles and Extended Messages. No programmatic API beyond the CLI socket.

**freeRtr** is a comprehensive router OS written entirely in Java. It implements the full routing
stack (BGP, OSPF, IS-IS, RIP, EIGRP, LDP, RSVP-TE, and more) with its own TCP/IP forwarding
plane that can be backed by DPDK, XDP, or P4 dataplanes. Broadest AFI/SAFI coverage of any
implementation in this table, including MUP, MVPN, RTC, and VPN FlowSpec. Full best-path
selection with AIGP. Has BMP, MRT dumps, BFD, and SSH CLI access. Actively developed since 2012
with 4000+ functional test cases. No programmatic API (CLI-only), no YANG model, no structured
logging. The own-stack design means Docker integration requires a raw socket bridge (rawInt.bin)
between the container interface and freeRtr's virtual network layer.
<!-- source: https://codeberg.org/mc36/freeRtr -- upstream project -->

## BNG Capabilities

Ze includes a BNG stack with two access methods: L2TPv2 (RFC 2661)
and PPPoE (RFC 2516), both with RADIUS integration (RFC 2865/2866). Its feature
records mark both partial and Experimental. Some RFC 2661 requirements are still
open, IPv6 for subscribers is planned after the first release, and per-session
Prometheus metrics cover L2TP but not PPPoE. Most BGP
daemons in the comparison table have no BNG functionality. L2TP and PPPoE run
concurrently on the same daemon and share the same auth, pool, and shaper
plugins through the transport-agnostic PPP Driver. The following RADIUS Access-Accept subscriber profile
attributes are consumed:

| Attribute | RFC | Ze Behavior |
|-----------|-----|-------------|
| Framed-IP-Address (8) | RFC 2865 S5.8 | Bypasses pool; assigns address directly to PPP session |
| Framed-IP-Netmask (9) | RFC 2865 S5.9 | Read and stored. Nothing uses the value yet |
| Framed-Pool (88) | RFC 2865 | Selects a named pool for IP allocation |
| Framed-MTU (12) | RFC 2865 S5.12 | Lowers the IP MTU of the subscriber's pppN, never above the limit LCP agreed; 64 to 67 is raised to 68, a malformed value is ignored and logged |
| Session-Timeout (27) | RFC 2865 S5.27 | Enforces maximum session duration, counted from the session's first activation, on L2TP and PPPoE; the session ends on expiry |
| Idle-Timeout (28) | RFC 2865 S5.28 | Disconnects after inactivity period (Linux RX byte counters) |
| Filter-Id (11) | RFC 2865 S5.11 | Multi-valued: "cos:\<name\>" selects a dynamic 802.1p CoS profile for the access VLAN; other values set the initial shaping rate |
| Vendor-Specific (26) | RFC 2865 S5.26 | Extracts CoS profile names from Cisco-AVPair (`subscriber:sub-qos-policy-{in,out}`), Juniper ERX (Ingress/Egress-Policy-Name), Nokia (Alc-Subscriber-QoS-Override), and Huawei (HW-Subscriber-QoS-Profile) VSAs; extracts shaper rate from MikroTik (Mikrotik-Rate-Limit). Ze "cos:" Filter-Id takes priority over vendor VSAs. Unknown vendor IDs silently ignored. |
| Acct-Interim-Interval (85) | RFC 2869 S5.16 | Sets the per-session accounting update interval, clamped to [60,3600]s. RFC 2869 S2.1 gives a configured `acct-interval` precedence over it, so the attribute decides only for a deployment that leaves that leaf unset |

<!-- source: features/l2tpv2-bng.md -- Scope gaps, Level -->
<!-- source: features/pppoe-access.md -- Scope gaps, Level -->
<!-- source: internal/component/l2tp/plugins/authradius/extract.go -- extractAuthMetadata -->
<!-- source: internal/component/l2tp/plugins/authradius/extract_vsa.go -- vendor VSA CoS/rate extraction -->
<!-- source: internal/component/l2tp/plugins/authradius/extract_mtu.go -- extractFramedMTU -->
<!-- source: internal/component/l2tp/session_timeout.go -- timeout enforcement -->
<!-- source: internal/component/traffic/filterid_rate.go -- ParseFilterIDRate -->

RADIUS Accounting (Interim-Update and Stop) includes real per-subscriber
traffic counters read from the pppN kernel interface:

| Attribute | RFC | Ze Behavior |
|-----------|-----|-------------|
| Acct-Input-Octets (42) | RFC 2866 S5.7 | Bytes received from subscriber (pppN rx_bytes mod 2^32) |
| Acct-Output-Octets (43) | RFC 2866 S5.8 | Bytes sent to subscriber (pppN tx_bytes mod 2^32) |
| Acct-Input-Packets (47) | RFC 2866 S5.9 | Packets received from subscriber |
| Acct-Output-Packets (48) | RFC 2866 S5.10 | Packets sent to subscriber |
| Acct-Input-Gigawords (52) | RFC 2869 S5.1 | Input octet counter wraps (present when >0) |
| Acct-Output-Gigawords (53) | RFC 2869 S5.2 | Output octet counter wraps (present when >0) |

<!-- source: internal/component/l2tp/plugins/authradius/acct.go -- buildAcctPacket, splitGigawords -->

### Scale Validation

Ze includes control-plane scale test infrastructure (`le test scale l2tp`)
that validates 2000 concurrent L2TP sessions across 10 tunnels on loopback.
The test measures session establishment rate, RADIUS auth/accounting
handling, IP pool allocation correctness, and teardown completeness without
requiring root, kernel modules, or Docker.

<!-- source: internal/test/cli/cmd_l2tp_scale.go -- LAC simulator + mock RADIUS -->

## Where Ze is behind today

The tables above hold the detail. This list states the gaps in one place.

- **OSPF as PE/CE (RFC 4577) is absent.** No DN-bit originator, no VRF and no sham link. FRR has none of it either. BIRD has the DN bit alone.
- **OSPFv3 Extended LSAs (RFC 8362) are partial.** Ze builds 3 of the 7 LSA types. They carry the U-bit and their assigned scope since 2026-09-17, so a router that does not understand them floods them on. Neither FRR nor BIRD implements RFC 8362 at all.
- **An OSPF fast-reroute backup is computed and not used.** The Linux kernel gets the primary path only, so traffic recovers after OSPF converges again.
- **BGP confederations (RFC 5065) are missing.** BIRD 3, BIRD 2, FRR, GoBGP and freeRtr support them.
- **Graceful Restart for NOTIFICATION messages (RFC 8538) is missing.** OpenBGPd, GoBGP and rustbgpd have it.
- **AIGP is partial.** Ze does not originate it automatically, and passing on the cost to a next hop that Ze replaced with its own is not proven end to end. FRR, GoBGP and freeRtr have full support.
- **MVPN and RTC stop at the routes.** Ze encodes and decodes them, runs no multicast VPN, and does not filter VPN routes by RTC membership.
- **Privilege separation is missing.** Ze can drop root and keep only the capabilities it needs, but it does not split its work between processes of different privilege. OpenBGPd does.
- **BFD integration is partial.** BGP, OSPF and static routes use BFD. IS-IS does not, and requirements of RFC 5880 and RFC 5881 are still open, Demand mode among them. BIRD, FRR and freeRtr have full support. Ze does carry BFD strict mode (draft-ietf-idr-bgp-bfd-strict-mode, capability 74), which holds a BGP session out of Established until the BFD session is Up.
- **An embeddable library mode is missing.** GoBGP and bio-rd offer one.
- **A custom filter language is missing.** BIRD and OpenBGPd have one. Ze uses named `policy { statement }` rules, and an external plugin for what the rules cannot express.
- **Multi-Topology IS-IS (RFC 5120) is missing.** Ze's IS-IS matches FRR's single-topology default, but not its optional multi-topology extension.
- **Ze is pre-release, with no release date set.** This table includes implementations with years to decades of production hardening (one dates to 1998).
- **Performance is measured at small scale only.** The published benchmark sends 100,000 IPv4 routes between two peers in Docker on a laptop. Ze has not been measured with a full Internet table or with many peers. The 10-15% CPU overhead versus C/Rust is an estimate from reading the code. See [performance.md](performance.md) and [Performance Trade-offs](DESIGN.md#performance-trade-offs).
<!-- source: internal/plugins/fib/kernel/backup_report.go -- doctor-fib-backup-not-programmed -->
<!-- source: features/aigp.md -- Scope gaps -->
<!-- source: features/bfd-liveness-detection.md -- Scope gaps -->
<!-- source: features/is-is.md -- Scope gaps -->
<!-- source: internal/component/bgp/reactor/reactor.go -- StopForRestart, RFC 8538 not implemented -->
<!-- source: internal/core/privilege/drop.go -- package privilege, Drop -->
<!-- source: internal/plugins/ospf/bfd_client.go -- the BFD clients -->
<!-- source: internal/plugins/static/inject.go -- the BFD clients -->
<!-- source: internal/component/bgp/reactor/peer_bfd.go -- the BFD clients -->
<!-- source: standards/rfc/short/rfc5880.md -- the {gap} rows -->
<!-- source: standards/rfc/short/rfc5881.md -- the {gap} rows -->
<!-- source: docs/performance.md -- Environment, Results -->

## FAQ

**Ze is pre-release. Why should I trust it yet?**

Don't take that on faith: it's backed by 60,000+ Go test functions, 4,000+
functional test files, 120+ fuzz targets, and routing interop scenarios against
FRR, BIRD, GoBGP and freeRtr. That's evidence you can check, not a promise. What
it doesn't have yet is operational mileage: real deployments, over real time,
on real networks. Use it in labs first.
<!-- source: test/interop/scenarios/ -- the scenario directories -->

**Why no BGP confederations yet?**

Not implemented yet. It's a real gap against implementations that have had
it for years, and the list above names it.

**Why no custom filter language?**

Ze doesn't have a filter language of its own like BIRD and OpenBGPd do. Most
policy is written in the configuration, as named `policy { statement }` rules
that match on prefixes, AS paths, communities and RPKI state, change the route,
and accept or deny it. Where the rules are not enough, an external plugin can
filter routes too. Ze sends it batches of routes and it answers accept, reject or
modify, so you write it in Go, Python, or whatever you already know.
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- list statement -->
<!-- source: pkg/plugin/rpc/types.go -- FilterUpdateBatchInput, FilterDecl -->

**Is Ze's performance actually competitive with C/Rust implementations?**

In one small benchmark, yes. At scale, it has not been measured. With 100,000 IPv4 routes
and two peers in Docker on a laptop, Ze took 103 ms and BIRD took 101 ms. That
says nothing about a full Internet table or hundreds of peers, which Ze has not
been measured with. The 10-15% CPU overhead of the Go runtime is an estimate from
reading the code. See [performance.md](performance.md) for the numbers.
<!-- source: docs/performance.md -- Results, 2026-11-22 -->

**Does Ze support everything FRR or freeRtr does?**

No. FRR is the most feature-complete open-source routing suite. freeRtr has the
broadest AFI/SAFI coverage of any implementation in this table, including working
MVPN and RTC, where Ze only encodes and decodes the routes.
Ze chose depth in fewer areas (BGP, BNG, plugin architecture, YANG
configuration) over matching every implementation's full breadth on day one.
