# BGP Implementation Comparison

These notes explain the BGP, OSPF and IS-IS comparisons and the limits of the evidence for each implementation.

> **AI-generated comparison.** We apologise for any inaccuracies. We welcome
> reports of errors or misrepresentations and will correct confirmed mistakes.
> Please include the affected claim and a source if you have one.
> [Report a correction on GitHub](https://github.com/ze-software/ze/issues).

**Ze is pre-release.** A **Yes** for Ze means the code does it today. It does not mean that production use has proven it.
Treat a Ze feature as Experimental unless the [feature status page](features.md) says Supported.

**Last reviewed 28 December 2026.** The tables use the versions below. A project may have changed since its snapshot.
We reviewed documentation and source without running the daemons.
For an unclear finding, the explanation identifies what the sources leave unresolved.
A scenario describes the operation its authors intended to exercise. We name a result only where the project reports one.
The original comparison drew in part on [rustbgpd’s comparison](https://github.com/lance0/rustbgpd/blob/cda640153c42f68668d7ff35bf0006892a0b44e7/docs/COMPARISON.md).

The website generates the [BGP tables](https://ze-software.net/release/master/compare/bgp/) from
[bgp.json](../website/data/comparisons/bgp.json) and the
[OSPF and IS-IS tables](https://ze-software.net/release/master/compare/igp/) from
[igp.json](../website/data/comparisons/igp.json). Each page offers a CSV download.
A blank review date means no individual review was recorded.

| Project | Evidence used for this review |
| --- | --- |
| Ze | [3451913435][ze] (2026-12-21), pre-release. Most features are experimental. Check the [feature status](features.md) before deployment. |
| BIRD | [3.4.1][bird3] and [2.20.1][bird2] (both released 2026-11-30). The [release history][bird-date] dates 2.0.0 to December 2017 and 3.0.0 to December 2024. |
| FRR | Release 10.7.1 (2026-08-31): [BGP][frr], [route maps][frr-policy] and [BFD][frr-bfd] |
| OpenBGPD | OpenBSD 7.8 (2025-10-22): [daemon][ob-daemon], [configuration][ob] and [control commands][ob-cli] |
| GoBGP | Development commit [e7967171][go] (2026-10-22), after release 4.10.0. [CLI][go-cli-command-syntax] and [policy][go-policy] |
| bio-rd | Development commit 14a8de96 (2026-03-19), after release 0.1.10: [RFC list][bio], [BGP settings][bio-bg] and [policy][bio-policy] |
| ExaBGP | Development commit [c0ed0b13][exa] (2026-12-20), after release 5.0.15. We consulted the [command reference][exa-cli] on the review date. |
| RustyBGP | Development commit 34925722 (2026-11-29), after release 0.2.0: [features and Linux integration][rusty] and [configuration][rusty-conf] |
| rustbgpd | Development commit f1264993 (2026-12-21), after release 0.88.0: [feature tour][tour], [RFC notes][rust-rfc] and [limits][rust-limits] |
| freeRtr | Commits [1b428214](https://codeberg.org/mc36/freeRtr/src/commit/1b42821451236764ac3653ba246771e962a6a69f/) (2026-12-28), for answers dated 2026-12-28, and ceb9f05b (2026-03-25) for the others: [project overview][free-os] and [recorded feature tests][free] |

Newer versions existed on the review date: GoBGP 4.12.0, and OpenBSD 8.0 with portable OpenBGPD 9.3. The tables do not cover them.

**BIRD review.** Claude Opus 5.6, an AI model, reviewed the BIRD answers on 28 December 2026 against releases 2.20.1 and 3.4.1. It checked every answer of No, Partial, N/A or Not checked in the source and skimmed the others. It did not run BIRD. The answers it changed are dated 2026-12-28.

**FRR review.** Claude Opus 5.6, an AI model, reviewed the FRR answers on 28 December 2026 against release 10.7.1. It checked every answer of No, Partial, Unclear or Not checked in the source and skimmed the others. It did not run FRR. The answers it changed are dated 2026-12-28.

**freeRtr review.** Claude Opus 5.6, an AI model, reviewed the freeRtr answers on 28 December 2026 against commit [1b428214](https://codeberg.org/mc36/freeRtr/src/commit/1b42821451236764ac3653ba246771e962a6a69f/) of the same day. It checked every answer other than Yes in the source and skimmed the Yes answers. It did not run freeRtr. The answers it changed are dated 2026-12-28 and cite that commit. The others keep their earlier review date and cite commit ceb9f05b of 25 March 2026.

**Yes** means the documentation or implementation shows the named operation. **Partial** identifies a limited implementation.
**No** applies to the operation, version and scope shown in the cell. A missing manual entry alone is inconclusive.
**Unclear** means the evidence is incomplete. **Not checked** means the review did not cover that combination.
**N/A** means the operation does not apply to the product's role.

The comparison covers BGP behavior. [Network OS](https://ze-software.net/release/master/compare/nos/) covers router services,
management access, DNS, flow export and system diagnostics. [IGP](#ospf-standards-coverage) covers OSPF and IS-IS.

<!-- source: docs/contributing/feature-maturity.md -- Scope and Level, the ceiling -->
<!-- source: features/README.md -- canonical feature declarations -->

Last updated: 2026-12-28

## Overview

The version table gives the sources for each column. A link on a row names one
example of the operation. A cell can describe a narrower role. The language and
concurrency rows describe implementation choices. They do not predict throughput.

[Compare implementation choices](https://ze-software.net/release/master/compare/bgp/projects/#overview)

FRR's [bgpd threads][frr-threads] handle work such as I/O and keepalives.
[OpenBGPD][ob-daemon] separates the session engine, decision process and parent
by privilege. Process separation answers a different question from threading.

## Address Families

The address family rows cover the exchange of routing information. A reflector can relay
routes without providing the corresponding VPN service or installing labels.

[Compare Address Families](https://ze-software.net/release/master/compare/bgp/address-families/#address-families)

[BIRD 2][bird2] and [BIRD 3][bird3] call SAFI 4 `ipv4 mpls` and `ipv6 mpls`.
RustyBGP has a [VPNv6 round trip](https://github.com/osrg/rustybgp/blob/34925722b46ebc0a052fde81a356849410cc7ed8/daemon/src/event/mod.rs#L10789-L10820) and lists
[IPv4 and IPv6 FlowSpec scenarios](https://github.com/osrg/rustybgp/blob/34925722b46ebc0a052fde81a356849410cc7ed8/tests/e2e/README.md#L113).
It relays EVPN types 1–5 without MAC-VRF import or export.
[rustbgpd][tour] reflects labeled and VPN routes, filters VPN and EVPN reflection
by RTC membership, and receives and exports BGP-LS. Its [VPN FlowSpec controller][rust-limits]
can originate rules. It discards received VPN rules. [GoBGP][go-policy] can match
RTC membership routes in policy. With RTC enabled, its [export path](https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/pkg/server/server.go#L620-L639)
also filters VPN routes by the route targets a peer has requested.
<!-- source: https://github.com/osrg/rustybgp/blob/34925722b46ebc0a052fde81a356849410cc7ed8/daemon/src/event/mod.rs#L10789-L10820 -- VPNv6 MP_REACH round trip -->
<!-- source: https://github.com/osrg/rustybgp/blob/34925722b46ebc0a052fde81a356849410cc7ed8/tests/e2e/README.md#L113 -- FlowSpec scenarios -->
<!-- source: https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/pkg/server/server.go#L620-L639 -- RTC export to interested peers -->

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

**SR Policy and MUP:** Ze exchanges these routes with its peers. It programs no forwarding from them.
<!-- source: internal/component/bgp/plugins/nlri/srpolicy/register.go -- init -->
<!-- source: internal/component/bgp/plugins/nlri/mup/register.go -- init -->

**L3VPN PE (RFC 4364 and RFC 4659):** Ze supports `route-distinguisher` and
`route-target` (`import`, `export`, `both`, `allow-ce`) on named network
instances. Backbone peers carry `ipv4/mpls-vpn` and `ipv6/mpls-vpn` over
per-`(VRF, AF)` MPLS `OpPop` labels and `[transport, vpn]` label stacks. Ze
supports CE BGP and non-BGP customer VRFs plus same-PE VRF exchange. Inter-AS
Option A/B/C ASBR paths and OSPF PE-CE DN-bit handling remain unimplemented.
EVPN and VPLS exchange routes without MAC-VRF or VXLAN forwarding.
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_pe.go -- l3vpnPEController, vpnLocRIBInstance -->
<!-- source: internal/component/bgp/plugins/rib/rib_l3vpn_label.go -- l3vpnLabelAllocator, EnsureVRFLabels -->
<!-- source: internal/component/sysrib/nhresolver.go -- unmapNextHop, ResolveWithTransport -->

## Core Protocol

A Yes indicates the operation in the row. It does not certify every requirement
of the cited RFC. For example, [Ze's BGP record][ze] lists open requirements.

[Compare Core Protocol](https://ze-software.net/release/master/compare/bgp/core/#core-protocol)

[FRR][frr] supports `bgp update-delay`, local roles and the Only to Customer
attribute. For local AS migration, check whether the intended neighbor is
internal or external. [bio-rd][bio] lists RFC 5549. We have not established
coverage of the later RFC 8950 requirements.

The shutdown row covers a human-readable message. Sending Cease alone does
not establish [RFC 9003](https://www.rfc-editor.org/rfc/rfc9003.html) message support.
The ASN notation row distinguishes the formats accepted on input from those
available for display.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- administrative shutdown message -->

Ze accepts asplain, asdot and asdot+ input. `bgp as-notation` chooses the output format.

**BFD strict mode in Ze** takes effect when both peers negotiate the capability.
[Ze waits][ze-bfd] for BFD Up or AdminDown before proceeding. If a peer omits
the capability, BGP can establish normally. [FRR 10.7.1][frr-bfd] documents
a local strict setting. FRR's list of capability codes does not include the draft capability, so the two peers do not negotiate it.
<!-- source: internal/component/bfd/client/bgp/yang/ze-bfd-bgp-conf.yang -- leaf strict -->
<!-- source: https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/pkg/server/fsm.go#L1279-L1299 -- OPEN capabilities -->
<!-- source: internal/core/bgp/asn/asn.go -- Parse, Text, the three RFC 5396 notations -->
<!-- source: internal/component/bgp/reactor/session_bfd_strict.go -- bfdStrictHolds, applyBFDStrictNegotiation -->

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

Ze redistributes routes between IS-IS and BGP. `import isis` exports IS-IS SPF routes
into BGP (single source `isis`, both levels), and `destination isis { import connected; import static; import bgp; }` injects those prefixes into the IS-IS link-state database
as Extended IP Reachability (TLV 135). TLV 135 has no external bit;
the up/down bit (RFC 2966) is set only on a down-level leak. IS-IS is dual-stack
(RFC 5308): IPv6 rides the same single-topology SPF tree (TLV 232 / 236, NLPID
0x8E), and IPv6 redistribution works the same way, using one topology. [FRR][isisfr] also
offers RFC 5120 Multi-Topology, which Ze does not implement.

OSPFv2 meshes with BGP in both directions like IS-IS: it installs intra-area,
inter-area ABR, and AS-external SPF routes into the kernel through the same shared
Loc-RIB -> sysrib -> fibkernel pipeline, exports OSPF routes into BGP
(`import ospf`), and injects connected/static/BGP routes as Type 5 AS-External
LSAs (`destination ospf`). `default-information originate` advertises a Type 5
default. Unlike IS-IS TLV 135, OSPF externals carry an explicit metric type:
type 1 (E1) adds the internal cost to the ASBR, type 2 (E2) keeps the advertised
metric, and E1 always wins over E2. Ze also implements stub, totally-stubby, and
NSSA areas (RFC 3101) with Type 7 origination, highest-Router-ID translator
election, Type 7 to Type 5 translation, and the §2.5 preference. The §2.4 border-router default is originated into
every attached NSSA in both address families with no operator leaf, and the two
install-side gates on a received Type 7 default (P-bit clear, summary import
suppressed) apply to both; FRR gates the same origination on
`default-information-originate`. On the opaque-LSA carrier (RFC 5250) Ze
originates Traffic Engineering LSAs (RFC 3630/5392) and Router Information LSAs
(RFC 7770). It advertises the informational capability bits (graceful restart,
stub router, TE) in an Opaque type-4 LSA for OSPFv2 and a function-code-12 LSA for
OSPFv3, and exposes a consumer-neutral TLV hook that a later Segment Routing module
uses. For RFC 7684 Extended Prefix/Link Opaque LSAs (types 7 and 8), Ze originates and
decodes the prefix/link attribute containers, associating each with the Route Type / link
identity of the base LSA, and offers a generic sub-TLV registration hook for the
SID values a Segment Routing module (RFC 8665) fills -- Ze ships the RFC-7684 containers,
which are conformant on their own since RFC 7684 defines no sub-TLV values. Per-interface
authentication covers simple password, keyed-MD5 (RFC 2328), HMAC-SHA (RFC 5709), and
the RFC 7474 extended-sequence variant, with key chains for hitless rotation and
sequence-number replay protection. Ze supports OSPF Graceful Restart
(RFC 3623 for IPv4, RFC 5187 for IPv6). As a restarter it
floods Grace-LSAs (the IPv4 Opaque type 3 / IPv6 native LS type 0x000B), suppresses self-LSA
origination and route churn while keeping the RTPROT_ZE FIB programmed, and re-installs
before the sweep deadline; as a helper it holds the adjacency and suppresses LSDB churn with
strict-LSA-checking and the stub-area exception. Ze drives both address families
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

[Compare Policy & Route Manipulation](https://ze-software.net/release/master/compare/bgp/policy/#policy-route-manipulation)

An assignment replaces an attribute. A delta adds to or subtracts from the old
value. [bio-rd][bio-policy] documents MED and local preference assignments.
[GoBGP][go-policy] also documents signed MED changes and AS path length tests.
For ExaBGP, setting attributes on an injected route leaves decisions about learned routes to the application.
<!-- source: https://github.com/Exa-Networks/exabgp/blob/c0ed0b135e07c03cb855da7b3b3516b3b7ef0726/src/exabgp/configuration/grammar/tree/static.py#L66-L96 -- attributes for injected routes -->

The per-protocol row compares where policy applies. The route semantics can differ.
Ze's [Loc-RIB attachments](guide/route-policy.md) retain rejected candidates and
leave IGP flooding intact. Both system-RIB placements, inside the daemon and
as an external process, run the same paired daemon tests against a real
kernel. The feature is declared Experimental.
<!-- source: internal/core/rib/locrib/policy.go -- admit -->
<!-- source: internal/component/policy/fields.go -- CheckChain -->
<!-- source: features/route-policy.md -- Meta -->
<!-- source: features/runs/route-policy.json -- the recorded run of the 30 paired cases -->

[BIRD 3][bird3] and [BIRD 2][bird2] apply filters on protocol channels.
FRR applies route maps to each BGP neighbor in both directions. It also documents
[Zebra kernel-install filters][frr-zebra] and redistribution maps for
[OSPF][ospf4] and [IS-IS][isisfr]. [OpenBGPD][ob] filters incoming
and outgoing BGP UPDATEs. [GoBGP][go-policy] documents global RIB and peer
policy assignments. A BGP policy does not establish IGP policy support.

## Security

[Compare Security](https://ze-software.net/release/master/compare/bgp/security/#security)

At the reviewed revision, Ze enforces TCP MD5 for explicitly addressed peers.
A [dynamic group password](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/docs/guide/bgp-peering.md#L223-L241) does not enforce MD5 on the listener.
The initial SYN-ACK can also use the default TTL before the group settings apply.
<!-- source: docs/guide/bgp-peering.md -- dynamic groups, TCP MD5 and GTSM -->

[BIRD 2][bird2] and [BIRD 3][bird3] support TCP-AO on supported systems and
exclude dynamic BGP sessions. [GoBGP](https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/pkg/server/server.go#L3835-L3899) and [ExaBGP](https://github.com/Exa-Networks/exabgp/blob/c0ed0b135e07c03cb855da7b3b3516b3b7ef0726/src/exabgp/reactor/network/tcp.py#L290-L299) also implement TCP-AO on Linux with kernel support. [rustbgpd][tour] documents Linux keyrings.
[freeRtr's tests][free] exercise policy based on ASPA validity. Its source checks
the provider steps of the path in both directions. Since December 2026 the check also uses
the BGP role of the peer. The source names no draft revision. The [FRR 10.7.1 RPKI module](https://github.com/FRRouting/frr/blob/frr-10.7.1/bgpd/bgp_rpki.c#L893-L899) checks route origins. The [rolling manual](https://docs.frrouting.org/en/latest/bgp.html#aspa-as-path-verification) documents ASPA with a compatible RTR library.

## Monitoring & Observability

[Compare Monitoring & Observability](https://ze-software.net/release/master/compare/bgp/monitoring/#monitoring-observability)

The session status row gives examples of what each implementation reports for
a peer. Ze's `show bgp | status` also reports whether all configured sessions
are healthy. It counts peers that an operator shut down separately. Only an
unexpectedly down peer makes the overall result unhealthy.
<!-- source: internal/component/bgp/plugins/cmd/peer/health.go -- buildBgpStatusResponse, buildStatusPeerRow -->

Ze can [record inbound messages][ze-replay] for replay in the test harness.
`show capture-raw dump bgp pcap` exports a capture and [`ze bgp decode pcap`][ze-pcap]
reassembles TCP streams. An MRT route dump and a byte capture answer different questions.
<!-- source: internal/component/bgp/reactor/capture_replay.go -- sessionCapture, teeCapture -->
<!-- source: internal/test/cli/cmd_replay.go -- runReplay -->
<!-- source: internal/plugins/diag/cmd/pcap.go -- exportBGPPcap -->
<!-- source: internal/component/bgp/cli/decode_pcap.go -- decodePcapInput -->

## API & Programmability

[Compare API & Programmability](https://ze-software.net/release/master/compare/bgp/api/#api-programmability)

[OpenBGPD's bgplgd][ob-lg] exposes queries. [bgpctl][ob-cli] adds and removes
announced networks at runtime. [rustbgpd's gNMI service][rust-gnmi] supports
Capabilities, Get and Subscribe for selected BGP state. Set covers a subset of
static neighbor, peer group and dynamic prefix configuration. [RustyBGP][rusty]
uses the GoBGP client. [SIGHUP reload][rusty-conf] requires `-f`. Without that option, SIGHUP stops RustyBGP.
A running daemon can reset a peer session when a setting changes.
[freeRtr][nos] exposes NETCONF, generates YANG from CLI help and offers JSON table
output. Its HTTP server can run show, exec and config commands when the operator allows it. Generated schema and structured logging are separate capabilities.
<!-- source: https://github.com/osrg/rustybgp/blob/34925722b46ebc0a052fde81a356849410cc7ed8/docs/configuration.md#L26-L66 -- configuration reload with SIGHUP -->

## Operations

[Compare Operations](https://ze-software.net/release/master/compare/bgp/operations/#operations)

BFD in this table means a BGP session can react to loss of BFD connectivity.
[GoBGP][go-bfd] documents single-hop asynchronous operation. [rustbgpd][tour]
also supports multihop for static neighbors. The row makes no claim about IS-IS,
Demand mode or complete RFC coverage. [OpenBGPD templates][ob] accept incoming
peers within a configured prefix.

[Ze's route server][ze-rs] retains import-denied updates from route-server clients
in Adj-RIB-In. A looking glass can expose a smaller set than the daemon retains.
Ze groups outbound updates by encoding context. Its [optional shutdown drain][ze-drain]
signals peers before closing sessions.

<!-- source: cmd/ze/hub/drain.go -- runStopDrain, stopSignals -->
<!-- source: internal/component/bgp/plugin/drain.go -- handleBGPDrain -->
<!-- source: internal/plugins/ospf/drain.go -- drainExternalMetric, graceReasonForCause -->
<!-- source: internal/plugins/isis/drain.go -- engine.drain -->
<!-- source: internal/component/bgp/reactor/update_group.go -- automatic grouping by sendCtxID -->

## Management and configuration

[Compare Management and configuration](https://ze-software.net/release/master/compare/bgp/management/#management-and-configuration)

[BIRD 2][bird2] and [BIRD 3][bird3] can check a configuration, undo the last
change or require confirmation before a timer expires. [FRR MGMTd][frr-config]
maintains candidate and running configuration with rollback for managed nodes.
In 10.7.1 it manages zebra, staticd, ripd and ripngd. BGP configuration still goes to bgpd through vtysh.

[FRR modules][frr-modules] load at startup with `-M`. [Ze's plugin SDK][ze-plugins]
lets a process implement policy and add commands. The [ExaBGP process API][exa-cli]
passes events and routing commands between the daemon and a script. The
[ExaBGP manual](https://github.com/Exa-Networks/exabgp/blob/c0ed0b135e07c03cb855da7b3b3516b3b7ef0726/doc/man/exabgp.conf.5#L706-L712) also describes an embedding program passing decoded routes between peers.
See [Network OS management][nos] for MCP, schema discovery, remote access
and diagnostics.

## Engineering evidence

We reviewed this evidence on 21 December 2026. A test definition describes what a project can run. A harness
does not establish continuous coverage or independent certification.

| Project | Evidence | What the evidence covers |
| --- | --- | --- |
| Ze | [netlab definition][ze-lab] | In the Ze repository. No upstream netlab integration run was verified. |
| BIRD | [netlab 26.08][lab] and [current build instructions][lab-now] | The 26.08 recipe pins 2.19.1. The online guide describes a BIRD 3 build. Check the recipe in the installed netlab release. |
| FRR | [Fuzzing][frr-fuzz] and [Topotests][frr-topo] | The guide describes libFuzzer and AFL targets on a separate branch, and BGP tests with ExaBGP. The main tree has a fuzz test for IS-IS TLVs. |
| GoBGP | [Fuzz targets][go-fuzz] and [scenario tests][go-test] | Includes BGP and BMP parsers. The Zebra tests exercise Quagga integration. |
| rustbgpd | [Interop records][rust-int] | The project identifies the counterpart and workload for individual runs. |
| freeRtr | [Feature report][free] | The project records results for individual configurations, including BGP policy. |
| Ze | [Interoperability scenarios][ze-fuzz] and [propagation measurements][perf] | The scenarios define peer behavior. The timed run used two peers. |

## Best-Path Selection

[Ze's selection sequence][ze-rib] and [FRR's decision process][frr] describe
ordering and exceptions. A Yes means the criterion can participate. The
order of the criteria varies by implementation. MED comparison can depend on the
neighboring AS. RPKI policy may exclude a path before selection. ExaBGP's
[Adj-RIB commands][exa-cli] expose routes exchanged with peers. Best-path
selection for forwarding is outside its role.

[Compare Best-Path Selection](https://ze-software.net/release/master/compare/bgp/selection/#best-path-selection)

[BIRD 2][bird2] and [BIRD 3][bird3] compare the total AIGP metric after local
preference and before AS path length when AIGP is active. FRR offers
`bgp bestpath aigp`. [freeRtr](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/tab/tabRouteAttr.java#L1431-L1436) compares the accumulated
metric after local preference and before AS path length. The cost of reaching
the next hop is a separate criterion. [GoBGP][go-cli-command-syntax] documents
AIGP injection. [RustyBGP][rusty] documents Linux multipath installation.
Selecting paths, advertising several with ADD-PATH and installing several
next hops in the kernel are separate operations.
<!-- source: https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/tab/tabRouteAttr.java#L1431-L1436 -- AIGP in path selection -->

Ordinary BGP transit is distinct from route-server service. The
`bgp-best-route-transit-frr` and `bgp-best-route-transit-bird` scenarios
exercise selected output through Ze without a route-server plugin: a native
winner, its retained backup, final withdrawal and a recipient export
exclusion beside useful surviving output. Those assertions do not by
themselves establish a passing interop result; native runs provide that
evidence. Learned output requires the recipient's configured export policy.
<!-- source: internal/le/interoplab/bgp/check_best_route_transit.go -- checkBestRouteTransit -->

## Positioning

**Ze** combines BGP, Linux route installation and interface configuration. Its
[plugin interface][ze-plugins] exposes commands and routing events. The project
is pre-release. Check feature maturity and reproduce the intended workload.

**BIRD** applies its [filter language][bird3] to protocol channels. [BIRD 2][bird2]
and BIRD 3 both support route-server policy. BIRD 3 adds configurable thread groups.

**FRR** combines [BGP][frr] with [OSPF][ospf4] and [IS-IS][isisfr].
Zebra coordinates routes across protocols. Check the specific daemon and enabled modules.

**OpenBGPD** uses [privilege separation][ob-daemon]. Operators can change
announcements with [bgpctl][ob-cli] or serve queries through [bgplgd][ob-lg].

**GoBGP** offers a [Go library][go-lib], [gRPC][go-grpc-client] and a CLI.
It can work with [Zebra][go-zebra] for routing table integration.

**bio-rd** exposes a [Go API][bio-api]. Its [RFC list][bio] includes route
server operation, route reflection, BMP and BGP Roles.

**ExaBGP** exchanges announcements and events with scripts. Its [commands][exa-cli]
expose Adj-RIB-In and Adj-RIB-Out. These are the routes exchanged with peers,
independent of the task of selecting a forwarding path.

**RustyBGP** uses the GoBGP configuration format and client. The [project][rusty]
documents Linux FIB programming, ECMP, route reflection, route servers and
confederations. Separate EVPN relay from MAC-VRF import and export.

**rustbgpd** documents [route-server and reflector roles][rust], including
[family-specific limits][rust-limits]. Its opt-in Linux FIB integration falls
outside its stable API contract.

**freeRtr** provides [routing and forwarding][free-os] in a router process and
can export forwarding tables to external data planes. Its [test inventory][free]
identifies individual routing and policy scenarios.

## OSPF Standards Coverage

The OSPF evidence includes [FRR 10.7.1 for IPv4][ospf4] and
[IPv6][ospf6], the [BIRD 2.20.1][bird2] and [3.4.1][bird3] manuals,
and the [Ze OSPF guide][ze-ospf]. The IS-IS comparison uses the
[FRR 10.7.1 manual][isisfr] and [Ze IS-IS guide][ze-isis].

The published tables also cover freeRtr, OpenBSD and Holo, from their source
code and manuals. These notes discuss Ze, FRR and BIRD.

**Version basis.** Ze at commit [35f84e060](https://github.com/ze-software/ze/tree/35f84e060), with the cells for RFC 8362, 8666,
8665, 5286, 7684, 3630 and 4577 checked again at [11481de3ea](https://github.com/ze-software/ze/tree/11481de3ea) (2026-12-21). FRR at release tag `frr-10.7.1`
(2026-08-31). BIRD 2.20.1 and BIRD 3.4.1 (both 2026-11-30), which carry an
identical OSPF standards list, so one column serves both.

**What each column asserts.** For Ze we describe the behavior we traced. For FRR and BIRD we list the command or source we found. Where the evidence is incomplete we say **Unclear**.

Where the source establishes Ze’s behaviour, the following terms describe it. **Originates
and consumes** means Ze builds it, parses it on receipt, and something acts on the
parsed value. **Originates** means built and parsed, with no consumer beyond
display. **Not implemented** means no producer exists.

An FRR or BIRD cell names the evidence: the configuration command, or the source
file that implements it, at the version above. That is what was checked. Neither
daemon was run, and no cell here claims interop.

[Compare OSPF Standards Coverage](https://ze-software.net/release/master/compare/igp/#ospf-standards)

RFC 8666 carries segment identifiers in the Extended LSAs defined in RFC 8362.
[FRR 10.7.1](https://github.com/FRRouting/frr/blob/frr-10.7.1/ospf6d/ospf6_lsa.c#L175-L201) sends these types to the unknown LSA handler.
[BIRD 2.20.1](https://bird.nic.cz/download/bird-2.20.1.tar.gz) and [3.4.1](https://bird.nic.cz/download/bird-3.4.1.tar.gz) accept them without decoding the segment identifiers.
BIRD defines no Extended LSA type and originates none. We could not establish origination in FRR. Ze originates three types.
Its SPF calculation does not use received Extended LSAs.

**What the RFC 8362 finding covers.**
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

## IS-IS

The IS-IS entries use Ze at [3451913435](https://github.com/ze-software/ze/tree/34519134359a71a8b4d85c478826937d778cc93b/).
We found no IS-IS chapter in the BIRD 2.20.1 or 3.4.1 manual.
These notes therefore compare Ze with FRR. The published tables also cover freeRtr
and Holo.

An FRR cell names the configuration command, or the source file, at release tag
`frr-10.7.1` (2026-08-31). FRR was not run for this table. Unclear means the inspected files did not establish support.

[Compare IS-IS](https://ze-software.net/release/master/compare/igp/#is-is)

<!-- source: internal/plugins/isis/yang/ze-isis-conf.yang -- container isis -->
<!-- source: internal/plugins/isis/spf/leak.go -- LeakPrefixes -->
<!-- source: internal/plugins/isis/lsdb/origination.go -- lspTypeBlock, fragmentTLVs -->
<!-- source: internal/plugins/isis/spf/computer.go -- DefaultDebounce -->
<!-- source: internal/plugins/isis/locator_origin.go -- tlvSRv6Locator -->
<!-- source: features/is-is.md -- Scope gaps -->
<!-- source: https://github.com/FRRouting/frr/blob/frr-10.7.1/ospfd/ospfd.h#L56 -- RFC 4577 DN bit -->
<!-- source: https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/isisd.rst -- FRR IS-IS commands -->
<!-- source: https://github.com/FRRouting/frr/blob/frr-10.7.1/isisd/isis_lsp.c -- lsp_build_ext_reach, lsp_bits_generate -->
<!-- source: https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/bgp-linkstate.rst -- BGP-LS producer -->
<!-- source: https://bird.nic.cz/doc/bird-3.4.1.html -- Protocols -->
<!-- source: https://bird.nic.cz/doc/bird-2.20.1.html -- Protocols -->

## Where Ze is behind today

- **Confederations** are missing. [BIRD][bird3], [FRR][frr], [GoBGP][go-bgp-confederation], [RustyBGP][rusty], [ExaBGP](https://github.com/Exa-Networks/exabgp/blob/c0ed0b135e07c03cb855da7b3b3516b3b7ef0726/doc/RFC_COMPLIANCE.md#L1794-L1825) and [freeRtr](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/rtr.ftr#L3186) support them.
- **Notification GR** is missing in Ze. [GoBGP][go-graceful-restart], [RustyBGP](https://github.com/osrg/rustybgp/blob/34925722b46ebc0a052fde81a356849410cc7ed8/daemon/src/event/mod.rs#L7965-L7995) and [rustbgpd][tour] support it. [OpenBGPD](https://man.openbsd.org/OpenBSD-7.8/bgpd.conf.5#announce) supports it with a setting that is off by default. [FRR 10.7.1](https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/bgp.rst#L1084-L1098) enables the N-bit by default. Retaining routes across an administrative reset requires the N-bit and disabling `bgp hard-administrative-reset`.
- **The minimum route advertisement interval** is missing. RFC 4271 requires a minimum time between two updates for the same destination. [FRR](https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/bgp.rst#L2366-L2376) and [freeRtr](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/rtr/rtrBgpNeigh.java#L825-L829) can set one. Both leave it off by default.
- **TCP-AO (RFC 5925)** is missing. BIRD, GoBGP, ExaBGP, rustbgpd and freeRtr support it, within the limits that the security table gives.
- **AIGP** is [partial][ze-aigp]. Ze does not automatically originate the metric. Propagation after replacing a next hop still needs end-to-end evidence.
- **MVPN and RTC** stop at the routes. Ze provides no multicast VPN service and does not filter VPN routes by RTC membership.
- **Privilege separation** in [OpenBGPD][ob-daemon] separates session handling and route decisions. With `ze.user` set, [Ze drops privileges](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/cmd/ze/ze_core_start.go#L224-L235) before it forks plugins. The [Linux launcher](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/plugin/sysproc_linux.go#L47-L52) does not assign them separate users.
- **BFD** can track BGP peers. [Ze's BFD record][ze-bfd-guide] lists outstanding requirements, including Demand mode.
- **Embedding and policy** differ. [GoBGP][go-lib] documents an embedding interface. Ze exposes [Go interfaces for extensions](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/pkg/ze/README.md#L1-L4). The [BGP reactor constructor](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/bgp/reactor/reactor.go#L649-L664) is internal. [BIRD][bird3] and [rustbgpd][tour] offer policy languages.
- **Operational experience** is limited. Ze is pre-release. The [published propagation run][perf] covers two peers on one host.

- **OSPF as PE/CE (RFC 4577)** is absent from Ze at this revision. [BIRD](https://bird.nic.cz/download/bird-2.20.1.tar.gz) sets and checks the DN bit when `vpn pe` is on. We found no domain identifier and no sham link in BIRD 2.20.1 or 3.4.1, so its provider side is partial. In FRR 10.7.1 the [Type 3](https://github.com/FRRouting/frr/blob/frr-10.7.1/ospfd/ospf_lsa.c#L1266-L1276) and [Type 5](https://github.com/FRRouting/frr/blob/frr-10.7.1/ospfd/ospf_lsa.c#L1788-L1798) LSA builders omit the [required DN bit](https://www.rfc-editor.org/rfc/rfc4577.html#section-4.2.5.1).
- **OSPFv3 Extended LSAs (RFC 8362) are partial.** Ze builds 3 of the 7 LSA types. They carry the U-bit and their assigned scope since 2026-09-17, so a router that does not understand them floods them on. [FRR](https://github.com/FRRouting/frr/blob/frr-10.7.1/ospf6d/ospf6_lsa.c#L175-L201) and [BIRD](https://bird.nic.cz/download/bird-2.20.1.tar.gz) handle these LSAs as unknown types.
- **An OSPF fast-reroute backup is computed and not used on Linux.** The Linux kernel gets the primary path only, so traffic recovers after OSPF converges again (on the post-release VPP backend, `fib-vpp` programs backups natively via `FibPath.Preference`).
- **A Level 1 router does not follow the attached bit (RFC 1195).** It gets no default route toward the router that leaves the area. FRR has it.
- **IS-IS uses one topology** for IPv4 and IPv6 in Ze. [FRR][isisfr] offers Multi-Topology. Ze computes [one SPF tree per level](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/isis/spf/computer.go#L373-L405) and installs [active next hops](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/isis/spf/install.go#L221-L264) without a standby path. Its [link metrics](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/isis/lsdb_wiring.go#L470-L531) are independent of LDP, and its [BFD clients](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/docs/guide/bfd.md#L1-L9) exclude IS-IS. Ze can [export received SR-MPLS information](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/isis/bgpls_export.go#L757-L796) through BGP-LS. Its [IPv4 reachability advertisements](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/isis/lsdb/encode.go#L167-L182) omit Prefix-SIDs.
- **Ze has no IS-IS SPF timer settings.** FRR has several timers.

<!-- source: internal/plugins/fib/kernel/backup_report.go -- doctor-fib-backup-not-programmed -->
<!-- source: features/aigp.md -- Scope gaps -->
<!-- source: internal/component/bgp/fsm/timer.go -- Timers, no MinRouteAdvertisementIntervalTimer -->
<!-- source: standards/rfc/short/rfc5925.md -- Overview, Ze does not implement TCP-AO -->
<!-- source: pkg/ze/engine.go -- public engine interface -->
<!-- source: https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/bgp.rst#L1084-L1098 -- N-bit and hard administrative reset -->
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

Start in a lab with the peer roles, policies and route counts you expect to
use. [Ze's interoperability scenarios][ze-fuzz] describe specific exchanges.
Project-wide test counts include other subsystems and cannot establish BGP
coverage or operational experience.
<!-- source: test/interop/scenarios/ -- the scenario directories -->

**Does Ze support BGP confederations?**

Ze does not implement confederations. If your network requires them, see
[the implementations that document them](#where-ze-is-behind-today).

**Why no custom filter language?**

Ze doesn't have a filter language of its own like BIRD and OpenBGPD do. Most
policy is written in the configuration, as named `policy { statement }` rules
that match on prefixes, AS paths, communities and RPKI state, change the route,
and accept or deny it. Where the rules are not enough, an external plugin can
filter routes too. Ze sends it batches of routes and it answers accept, reject or
modify, so you write it in Go, Python, or whatever you already know.
<!-- source: internal/component/policy/yang/ze-policy-conf.yang -- list statement -->
<!-- source: pkg/plugin/rpc/types.go -- FilterUpdateBatchInput, FilterDecl -->

**What did the performance comparison measure?**

On 22 November 2026, three retained runs sent 100,000 IPv4 prefixes between
two peers in a four-vCPU VM. The live pass lost no routes. Median propagation
was 103 ms for Ze and 101 ms for BIRD, each with a standard deviation of 3 ms.
Ze used its route-server fast path. BIRD and FRR used ordinary eBGP. The
bottleneck was not identified. The difference is inconclusive. A separate
Ze RIB propagation pass delivered zero of 100,000 routes. See the
[configurations and results](performance.md#results) before comparing workloads.
<!-- source: docs/performance.md -- DUT Setup, Results -->

**Does Ze implement every feature listed here?**

No. See [the gaps](#where-ze-is-behind-today) and the separate [network OS](https://ze-software.net/release/master/compare/nos/)
and [IGP](#ospf-standards-coverage) comparisons.

## Ze management implementation notes

**Boot-time management-plane exposure guard:** Ze refuses to bind an MCP,
gNMI, REST or gRPC listener with no authentication, on loopback too. The web
server in insecure mode is the exception: Ze lets it serve loopback without a
login, and refuses it on any other address. The check also covers looking-glass
endpoints in credential modes (`secret` and `user`, while `looking-glass`
requires an explicit `auth-mode` with no default). It runs once, after every
address and credential is resolved and before anything binds: refused addresses
stay down and are reported under `doctor-service-not-started` with their fix,
while the other addresses and the rest of ze keep running. A wildcard address, an
empty address, a DNS name, and
`localhost` all count as non-loopback, and a surface that declares itself
unauthenticated with no resolved address is refused rather than passed. A
non-loopback MCP, gNMI, or credential-mode (`secret`/`user`) looking-glass
listener must also serve TLS: without TLS it is refused even when it
authenticates. A reload re-runs the same check against
the rebuilt authentication. Ze refuses it when it would leave a running MCP, REST
or gRPC server without a credential, or move insecure web off loopback.
<!-- source: internal/core/network/exposure.go -- Exposure.Plan -->
<!-- source: cmd/ze/hub/listener_migrate.go -- checkServiceExposure -->
<!-- source: internal/component/config/loader_extract.go -- MCPExposure, GNMIExposure -->
<!-- source: internal/component/config/lg_transport.go -- ResolveEffectiveLG, PlanLGEndpoints -->

The web listener also serves a certificate named in the PKI store rather than a
self-signed one. It sends the leaf certificate and every stored intermediate, it
stops the server when the name does not resolve, and it rotates the material on
reload through a per-handshake lookup with no rebind.

<!-- source: cmd/ze/hub/mgmt_guard.go -- filterMgmtListener, filterAPIConfig --> <!-- source: internal/core/network/exposure.go -- ListenAddrIsLoopback, Exposure.Plan, Exposure.Refusals -->
<!-- source: cmd/ze/hub/main.go -- filterMgmtListener call sites -->
<!-- source: internal/component/web/yang/ze-web-conf.yang -- leaf certificate -->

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

**MCP tools.** Ze provides two general tools plus one per command. `ze_execute`
dispatches a raw command, and `ze_reference` returns the machine-readable AI
reference. Beside those, Ze generates one typed tool for every command in the
registry, named from the command path (`show bgp peer` becomes `ze_show_bgp_peer`).
A plugin that registers a command therefore adds its own tool with no MCP code.
<!-- source: internal/component/mcp/tools.go -- handcraftedNames, toolName, generateTools -->

**MCP elicitation.** Ze supported
server-initiated `elicitation/create` under revision `2025-06-18`. Revision
`2026-07-28` removed protocol-level sessions and the server-to-client stream.
That revision also states that a server "**MUST NOT** send independent JSON-RPC
*requests*" on any stream.

A server can therefore no longer push a prompt. The server returns the prompt
instead, as a Multi Round-Trip Request: `ze_execute` called without a `command`
answers `resultType: "input_required"` with an `inputRequests` map. The client
then retries the original call with `inputResponses`, which carries the value.

Ze emits **form mode only**, and url mode is not
implemented. Ze also attaches no `requestState`. That omission is conformant,
because requirement 6 asks for "at least one of `inputRequests` or
`requestState`" and `inputRequests` alone meets it. But Ze holds no
continuation state across a retry, and Ze does not support a flow that needs
one.
<!-- source: internal/component/mcp/mrtr.go -- inputRequiredForMissingCommand, rejectUnsolicitedRequestState -->
<!-- source: internal/component/mcp/elicit.go -- newElicitRequest, elicitModeForm -->

**Daemon-wide routing drain on SIGTERM/stop:** Ze runs an opt-in pre-stop drain
phase across BGP (`bgp drain-on-shutdown`, RFC 8326 `GRACEFUL_SHUTDOWN` plus
iBGP `LOCAL_PREF 0`), OSPF (`ospf drain-on-shutdown`, RFC 6987 `MaxLinkMetric`
plus raised external and stub metrics, or RFC 3623 Grace-LSAs on `restart`),
and IS-IS (`isis drain-on-shutdown`, RFC 3787 overload bit plus raised IP
reachability metrics) before tearing down sessions, bounded by a 60 s daemon
ceiling with second-signal abort and systemd `TimeoutStopSec=90` /
`KillMode=mixed`. All waits default to zero.

<!-- source: cmd/ze/hub/drain.go -- runStopDrain, stopSignals -->
<!-- source: internal/component/bgp/plugin/drain.go -- handleBGPDrain -->
<!-- source: internal/plugins/ospf/drain.go -- drainExternalMetric, graceReasonForCause -->
<!-- source: internal/plugins/isis/drain.go -- engine.drain -->

**Administrative distance:** `rib { distance { } }` sets one distance per
protocol, and every leaf decides which route the kernel forwards on. Connected
prefixes and static routes are paths in the same Loc-RIB as BGP, OSPF
and IS-IS, so the declared number arbitrates between them, and one FIB writer
programs the winner. A connected winner withdraws Ze's own route, because the
kernel already holds the connected one. A static route in a named table is
programmed straight into that table, where nothing competes with it.

<!-- source: internal/component/sysrib/yang/ze-rib-conf.yang -- container distance -->
<!-- source: internal/plugins/static/locrib.go -- staticPath, applyProgrammed -->
<!-- source: internal/plugins/connected/locrib.go -- the connected Loc-RIB path and its distance -->

**Reactor RS fast path:** For route-server deployments, Ze can forward eligible UPDATEs from the session read goroutine without the plugin dispatch round trip. This is not a policy bypass: the fast path runs each destination's active export filters itself, and an export filter that could not run, or an export filter refusal that must be withdrawn one address family at a time returns that destination to the plugin rail. A policy rejection sends withdrawals rather than leaving an earlier route installed. Mixed-family updates are reconsidered per section when a next-hop refusal is field-specific or their withdrawals cannot share one layout. Whole-UPDATE policy rejection keeps a merged withdrawal when its layout permits one. Updates assigned to cached forwarding stay on that rail to preserve ordering. Enabled via `rs-fast-path` in the peer group behavior config.
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRS, reactorForwardRSSection -->

**Config completeness:** a YANG-modeled daemon can accept a config subtree that reaches no code. Ze fails the build when that happens: `TestConfigSchemaRootsClaimed` resolves the whole config schema, unions the config roots the plugin registry declares with the handler paths the schema registry binds, and fails on a subtree neither covers. The inverse runs too, so a declared config root that names no schema node fails as well. Exceptions are recorded in one file, each with a reason and the file and symbol that reads the path. At run time `ze doctor` reports `doctor-config-root-unclaimed` for a configured subtree the running binary delivers to nobody, which is what an operator sees when a plugin is compiled out or did not start.
<!-- source: internal/component/plugin/all/config_claims_test.go -- TestConfigSchemaRootsClaimed -->
<!-- source: internal/component/config/claims/claims.go -- Audit, AllowlistPath -->

[bio]: https://github.com/bio-routing/bio-rd/blob/14a8de966e8b3f488a207aa0d02454a447ed5c99/RFCs.md
[bio-api]: https://pkg.go.dev/github.com/bio-routing/bio-rd@v0.1.10/protocols/bgp/api
[bio-bg]: https://github.com/bio-routing/bio-rd/blob/14a8de966e8b3f488a207aa0d02454a447ed5c99/Documentation/user/config/bgp.md
[bio-policy]: https://github.com/bio-routing/bio-rd/blob/14a8de966e8b3f488a207aa0d02454a447ed5c99/Documentation/user/config/policy.md
[bird-date]: https://bird.nic.cz/news/
[bird2]: https://bird.nic.cz/doc/bird-2.20.1.html
[bird3]: https://bird.nic.cz/doc/bird-3.4.1.html
[exa]: https://github.com/Exa-Networks/exabgp/blob/c0ed0b135e07c03cb855da7b3b3516b3b7ef0726/README.md
[exa-cli]: https://github.com/Exa-Networks/exabgp/wiki/Command-Reference
[free]: https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/rtr.ftr
[free-os]: https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/readme.md
[frr]: https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/bgp.rst
[frr-bfd]: https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/bfd.rst
[frr-config]: https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/mgmtd.rst
[frr-fuzz]: https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/developer/fuzzing.rst
[frr-modules]: https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/basic.rst#L853
[frr-policy]: https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/routemap.rst
[frr-threads]: https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/developer/process-architecture.rst
[frr-topo]: https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/developer/topotests.rst
[frr-zebra]: https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/zebra.rst
[go]: https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/README.md
[go-bfd]: https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/docs/sources/bfd.md
[go-bgp-confederation]: https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/docs/sources/bgp-confederation.md
[go-cli-command-syntax]: https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/docs/sources/cli-command-syntax.md
[go-fuzz]: https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/CONTRIBUTING.md#L152
[go-graceful-restart]: https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/docs/sources/graceful-restart.md
[go-grpc-client]: https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/docs/sources/grpc-client.md
[go-lib]: https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/docs/sources/lib.md
[go-policy]: https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/docs/sources/policy.md
[go-test]: https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/test/scenario_test/README.md
[go-zebra]: https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/docs/sources/zebra.md
[isisfr]: https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/isisd.rst
[lab]: https://github.com/ipspace/netlab/blob/release_26.08/netsim/daemons/bird.yml
[lab-now]: https://netlab.tools/caveats/
[nos]: https://ze-software.net/release/master/compare/nos/
[ob]: https://man.openbsd.org/OpenBSD-7.8/bgpd.conf.5
[ob-cli]: https://man.openbsd.org/OpenBSD-7.8/bgpctl.8
[ob-daemon]: https://man.openbsd.org/OpenBSD-7.8/bgpd.8
[ob-lg]: https://man.openbsd.org/OpenBSD-7.8/bgplgd.8
[ospf4]: https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/ospfd.rst
[ospf6]: https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/ospf6d.rst
[perf]: https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/docs/performance.md
[rust]: https://github.com/lance0/rustbgpd/blob/f1264993a7b76b71b5ef4237f9b3955c984ae27d/README.md
[rust-gnmi]: https://github.com/lance0/rustbgpd/blob/f1264993a7b76b71b5ef4237f9b3955c984ae27d/docs/reference/gnmi.md
[rust-int]: https://github.com/lance0/rustbgpd/blob/f1264993a7b76b71b5ef4237f9b3955c984ae27d/docs/receipts.md
[rust-limits]: https://github.com/lance0/rustbgpd/blob/f1264993a7b76b71b5ef4237f9b3955c984ae27d/docs/reference/limitations.md
[rust-rfc]: https://github.com/lance0/rustbgpd/blob/f1264993a7b76b71b5ef4237f9b3955c984ae27d/docs/reference/rfc-notes.md
[rusty]: https://github.com/osrg/rustybgp/blob/34925722b46ebc0a052fde81a356849410cc7ed8/README.md
[rusty-conf]: https://github.com/osrg/rustybgp/blob/34925722b46ebc0a052fde81a356849410cc7ed8/docs/configuration.md
[tour]: https://github.com/lance0/rustbgpd/blob/f1264993a7b76b71b5ef4237f9b3955c984ae27d/docs/explanation/feature-tour.md
[ze]: https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/features/bgp-protocol.md
[ze-aigp]: https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/features/aigp.md
[ze-bfd]: https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/bgp/reactor/session_bfd_strict.go
[ze-bfd-guide]: https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/features/bfd-liveness-detection.md
[ze-drain]: https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/cmd/ze/hub/drain.go
[ze-fuzz]: https://github.com/ze-software/ze/tree/34519134359a71a8b4d85c478826937d778cc93b/test/interop
[ze-isis]: https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/docs/guide/isis.md
[ze-lab]: https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/deploy/netlab/ze.yml
[ze-ospf]: https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/docs/guide/ospf.md
[ze-pcap]: https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/bgp/cli/decode_pcap.go
[ze-plugins]: https://github.com/ze-software/ze/tree/34519134359a71a8b4d85c478826937d778cc93b/pkg/plugin
[ze-replay]: https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/bgp/reactor/capture_replay.go
[ze-rib]: https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/docs/architecture/route-selection.md
[ze-rs]: https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/bgp/reactor/reactor_notify.go
