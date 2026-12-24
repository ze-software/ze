# BGP implementation comparison

A feature comparison of open source BGP daemon implementations. This page keeps the BGP-specific matrix separate from the full Network OS comparison.

> **AI-generated comparison.** We apologise for any inaccuracies. We welcome reports of errors or misrepresentations and will correct confirmed mistakes. Please include the affected claim and a source if you have one. [Report a correction on GitHub](https://github.com/ze-software/ze/issues).

Check [where Ze is behind today](#where-ze-is-behind-today) or jump to
[address families](#address-families), [policy](#policy-route-manipulation)
or [best-path selection](#best-path-selection).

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

**Ze is pre-release.** A **Yes** for Ze means the code does it today. It does not mean that production use has proven it.
Treat a Ze feature as Experimental unless the [feature status page](../../reference/feature-status/) says Supported.

<!-- comparison:review --> The tables use the versions below. A project may have changed since its snapshot.
We reviewed documentation and source without running the daemons.

<details>
<summary>Versions, sources and status legend</summary>

For an unclear finding, the explanation identifies what the sources leave unresolved.
A scenario describes the operation its authors intended to exercise. We name a result only where the project reports one.
The original comparison drew in part on [rustbgpd’s comparison](https://github.com/lance0/rustbgpd/blob/cda640153c42f68668d7ff35bf0006892a0b44e7/docs/COMPARISON.md).

| Project | Evidence used for this review |
| --- | --- |
| Ze | [3451913435][ze] (2026-12-21), pre-release. Most features are experimental. Check the [feature status](../../reference/feature-status/) before deployment. |
| BIRD | [3.4.1][bird3] and [2.20.1][bird2] (both released 2026-11-30). The [release history][bird-date] dates 2.0.0 to December 2017 and 3.0.0 to December 2024. |
| FRR | Release 10.7.1 (2026-08-31): [BGP][frr], [route maps][frr-policy] and [BFD][frr-bfd] |
| OpenBGPD | OpenBSD 7.8 (2025-10-22): [daemon][ob-daemon], [configuration][ob] and [control commands][ob-cli] |
| GoBGP | Development commit [e7967171][go] (2026-10-22), after release 4.10.0. [CLI][go-cli-command-syntax] and [policy][go-policy] |
| bio-rd | Development commit 14a8de96 (2026-03-19), after release 0.1.10: [RFC list][bio], [BGP settings][bio-bg] and [policy][bio-policy] |
| ExaBGP | Development commit [c0ed0b13][exa] (2026-12-20), after release 5.0.15. We consulted the [command reference][exa-cli] on the review date. |
| RustyBGP | Development commit 34925722 (2026-11-29), after release 0.2.0: [features and Linux integration][rusty] and [configuration][rusty-conf] |
| rustbgpd | Development commit f1264993 (2026-12-21), after release 0.88.0: [feature tour][tour], [RFC notes][rust-rfc] and [limits][rust-limits] |
| freeRtr | Commit ceb9f05b (2026-03-25): [project overview][free-os] and [recorded feature tests][free] |

Newer versions existed on the review date: GoBGP 4.12.0, OpenBSD 8.0 and portable OpenBGPD 9.3, and later commits of freeRtr. The tables do not cover them.

**Yes** means the documentation or implementation shows the named operation. **Partial** identifies a limited implementation.
**No** applies to the operation, version and scope shown in the cell. A missing manual entry alone is inconclusive.
**Unclear** means the evidence is incomplete. **Not checked** means the review did not cover that combination.
**N/A** means the operation does not apply to the product's role.

</details>

The comparison covers BGP behavior. [Network OS](../nos/) covers router services,
management access, DNS, flow export and system diagnostics. [IGP](../igp/) covers OSPF and IS-IS.

## Overview

The version table gives the sources for each column. A link on a row names one
example of the operation. A cell can describe a narrower role. The language and
concurrency rows describe implementation choices. They do not predict throughput.

<!-- comparison:overview -->

<!-- source: internal/component/config/yang_schema.go -- YANGSchema -->
<!-- source: internal/component/ssh/subsystem.go -- RegisterSubsystem -->
<!-- source: internal/component/api/rest/server.go -- registerRoutes -->
<!-- source: internal/component/api/grpc/server.go -- NewGRPCServer -->

FRR's [bgpd threads][frr-threads] handle work such as I/O and keepalives.
[OpenBGPD][ob-daemon] separates the session engine, decision process and parent
by privilege. Process separation answers a different question from threading.

## Address Families

These rows cover the exchange of routing information. A reflector can relay
routes without providing the corresponding VPN service or installing labels.

<!-- comparison:address-families -->

<!-- source: internal/core/family/registry.go -- newEmptyState, RegisterFamily -->
<!-- source: internal/component/bgp/plugins/nlri/labeled/register.go -- init -->
<!-- source: internal/component/bgp/plugins/nlri/vpn/register.go -- init -->
<!-- source: internal/component/bgp/plugins/nlri/evpn/register.go -- init -->
<!-- source: internal/component/bgp/plugins/nlri/vpls/register.go -- init -->
<!-- source: internal/component/bgp/plugins/nlri/flowspec/register.go -- init -->

[BIRD 2][bird2] and [BIRD 3][bird3] call SAFI 4 `ipv4 mpls` and `ipv6 mpls`.
RustyBGP has a [VPNv6 round trip](https://github.com/osrg/rustybgp/blob/34925722b46ebc0a052fde81a356849410cc7ed8/daemon/src/event/mod.rs#L10789-L10820) and lists
[IPv4 and IPv6 FlowSpec scenarios](https://github.com/osrg/rustybgp/blob/34925722b46ebc0a052fde81a356849410cc7ed8/tests/e2e/README.md#L113).
It relays EVPN types 1–5 without MAC-VRF import or export.
[rustbgpd][tour] reflects labeled and VPN routes, filters VPN and EVPN reflection
by RTC membership, and receives and exports BGP-LS. Its [VPN FlowSpec controller][rust-limits]
can originate rules. It discards received VPN rules. [GoBGP][go-policy] can match
RTC membership routes in policy. With RTC enabled, its [export path](https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/pkg/server/server.go#L620-L639)
also filters VPN routes by the route targets a peer has requested.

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

## Core Protocol

A Yes indicates the operation in the row. It does not certify every requirement
of the cited RFC. For example, [Ze's BGP record][ze] lists open requirements.

<!-- comparison:core -->

<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- container capability, leaf route-refresh, container update-delay, leaf-list local-options, container shutdown -->
<!-- source: internal/component/bgp/plugins/gr/yang/ze-graceful-restart.yang -- container long-lived -->
<!-- source: internal/component/bgp/plugins/role/yang/ze-role.yang -- container role -->

[FRR][frr] supports `bgp update-delay`, local roles and the Only to Customer
attribute. For local AS migration, check whether the intended neighbor is
internal or external. [bio-rd][bio] lists RFC 5549. We have not established
coverage of the later RFC 8950 requirements.

The shutdown row covers a human-readable message. Sending Cease alone does
not establish [RFC 9003](https://www.rfc-editor.org/rfc/rfc9003.html) message support.
The ASN notation row distinguishes the formats accepted on input from those
available for display.

Ze accepts asplain, asdot and asdot+ input. `bgp as-notation` chooses the output format.

**BFD strict mode in Ze** takes effect when both peers negotiate the capability.
[Ze waits][ze-bfd] for BFD Up or AdminDown before proceeding. If a peer omits
the capability, BGP can establish normally. [FRR 10.7.1][frr-bfd] documents
a local strict setting. We did not establish negotiation of the draft capability in FRR.
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- leaf strict -->
<!-- source: https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/pkg/server/fsm.go#L1279-L1299 -- OPEN capabilities -->
<!-- source: internal/core/bgp/asn/asn.go -- Parse, Text, the three RFC 5396 notations -->
<!-- source: internal/component/bgp/reactor/session_bfd_strict.go -- bfdStrictHolds, applyBFDStrictNegotiation -->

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
<!-- source: internal/component/config/redistribute/yang/ze-redistribute-conf.yang -- list destination, list import -->
<!-- source: internal/plugins/redistribute/redistribute.go -- subscribe, replayConsumers, handleBatch -->

Ze redistributes routes between IS-IS and BGP in both directions. IPv4 and
IPv6 share one SPF tree. [FRR][isisfr] also offers RFC 5120 Multi-Topology.
Ze does not implement it.
<!-- source: internal/plugins/isis/redistribute/consumer.go -- InjectRoute -->
<!-- source: internal/plugins/isis/spf/computer.go -- Computer.Run -->

Ze exports OSPFv2 routes into BGP and injects connected/static/BGP routes as Type 5 AS-External LSAs.
The [IGP comparison](../igp/) covers OSPF and IS-IS themselves.
<!-- source: internal/plugins/ospf/redistribute/consumer.go -- InjectRoute -->
<!-- source: internal/plugins/ospf/redist_wiring.go -- InjectExternal -->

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

<!-- comparison:policy -->

<!-- source: internal/component/bgp/plugins/filter_prefix/yang/ze-filter-prefix.yang -- leaf prefix-list -->
<!-- source: internal/component/bgp/plugins/filter_aspath/yang/ze-filter-aspath.yang -- list as-path-list -->
<!-- source: internal/component/bgp/plugins/filter_aspath_length/filter_aspath_length.go -- RunFilterAsPathLength -->
<!-- source: internal/component/bgp/plugins/filter_community_match/filter_community_match.go -- runFilterCommunityMatch -->
<!-- source: internal/component/bgp/plugins/filter_community/yang/ze-filter-community.yang -- container community -->
<!-- source: internal/component/bgp/policychain/statement_ops.go -- compileStatementRuleOps -->

An assignment replaces an attribute. A delta adds to or subtracts from the old
value. [bio-rd][bio-policy] documents MED and local preference assignments.
[GoBGP][go-policy] also documents signed MED changes and AS path length tests.
For ExaBGP, setting attributes on an injected route leaves decisions about learned routes to the application.

The per-protocol row compares where policy applies. It does not say that two
products treat a route the same way.

In Ze, BGP filters routes on import and export for each peer. For OSPF and IS-IS,
the import filter decides which routes enter Ze's routing table, and the export
filter decides which redistributed routes are advertised. Static and connected
routes have an import filter, and one more import filter covers routes from every
source. Ze marks this feature Experimental.
<!-- source: internal/core/rib/locrib/policy.go -- admit, PublishPolicy -->
<!-- source: internal/component/config/redistribute/yang/ze-redistribute-conf.yang -- list import -->

## Security

<!-- comparison:security -->

<!-- source: internal/core/network/md5_linux.go -- setTCPMD5Sig -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- container md5, container ttl -->
<!-- source: internal/component/bgp/plugins/rpki/rtr_pdu.go -- parsePrefixPDU, parseASPAPDU -->
<!-- source: internal/component/bgp/plugins/filter_remove_private_as/filter_remove_private_as.go -- evaluateRemovePrivateAS -->
<!-- source: internal/core/privilege/drop_linux.go -- Drop, switchCredentials -->

At the reviewed revision, Ze enforces TCP MD5 for explicitly addressed peers.
A [dynamic group password](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/docs/guide/bgp-peering.md#L223-L241) does not enforce MD5 on the listener.
The initial SYN-ACK can also use the default TTL before the group settings apply.
<!-- source: internal/component/bgp/reactor/listener.go -- Listener.md5Peers -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- buildDynamicPeerSettings -->
<!-- source: docs/guide/bgp-peering.md -- dynamic groups, TCP MD5 and GTSM -->

[BIRD 2][bird2] and [BIRD 3][bird3] support TCP-AO on supported systems and
exclude dynamic BGP sessions. [GoBGP](https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/pkg/server/server.go#L3835-L3899) and [ExaBGP](https://github.com/Exa-Networks/exabgp/blob/c0ed0b135e07c03cb855da7b3b3516b3b7ef0726/src/exabgp/reactor/network/tcp.py#L290-L299) also implement TCP-AO on Linux with kernel support. [rustbgpd][tour] documents Linux keyrings.
[freeRtr's tests][free] exercise policy based on ASPA validity. That evidence
does not identify a specific revision of the ASPA algorithm. The [FRR 10.7.1 RPKI module](https://github.com/FRRouting/frr/blob/frr-10.7.1/bgpd/bgp_rpki.c#L893-L899) checks route origins. The [rolling manual](https://docs.frrouting.org/en/latest/bgp.html#aspa-as-path-verification) documents ASPA with a compatible RTR library.

## Monitoring & Observability

<!-- comparison:monitoring -->

<!-- source: internal/component/telemetry/exporter/server.go -- server.start -->
<!-- source: internal/component/bgp/plugins/bmp/yang/ze-bmp-conf.yang -- container bmp -->
<!-- source: internal/plugins/mrt/yang/ze-mrt-conf.yang -- container mrt -->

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

<!-- comparison:api -->

<!-- source: internal/component/config/yang_schema.go -- YANGSchema -->
<!-- source: internal/component/gnmi/server.go -- NewServer -->
<!-- source: internal/component/api/grpc/server.go -- NewGRPCServer -->
<!-- source: internal/component/api/rest/server.go -- registerRoutes -->
<!-- source: internal/plugins/help/help_command.go -- answerHelpCommand -->

[OpenBGPD's bgplgd][ob-lg] exposes queries. [bgpctl][ob-cli] adds and removes
announced networks at runtime. [rustbgpd's gNMI service][rust-gnmi] supports
Capabilities, Get and Subscribe for selected BGP state. Set covers a subset of
static neighbor, peer group and dynamic prefix configuration. [RustyBGP][rusty]
uses the GoBGP client. [SIGHUP reload][rusty-conf] requires `-f`. Without that option, SIGHUP stops RustyBGP.
A running daemon can reset a peer session when a setting changes.
[freeRtr][nos] exposes NETCONF, generates YANG from CLI help and offers JSON table
output. Generated schema and structured logging are separate capabilities.

## Operations

<!-- comparison:operations -->

<!-- source: internal/plugins/fib/kernel/backend_linux.go -- netlinkBackend.addRoute -->
<!-- source: internal/component/bgp/plugins/rs/yang/ze-rs-conf.yang -- container route-server -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- findDynamicGroup, createDynamicPeer -->
<!-- source: internal/component/bgp/reactor/update_group.go -- UpdateGroupIndex -->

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

<!-- comparison:management -->

<!-- source: internal/component/config/cli/cmd_validate.go -- cmdValidate -->
<!-- source: internal/component/config/cli/cmd_rollback.go -- cmdRollback, cmdRollbackThrough -->
<!-- source: internal/component/sysrib/yang/ze-rib-conf.yang -- container distance -->

[BIRD 2][bird2] and [BIRD 3][bird3] can check a configuration, undo the last
change or require confirmation before a timer expires. [FRR MGMTd][frr-config]
maintains candidate and running configuration with rollback for managed nodes.
Check which BGP commands the daemon manages in the release you deploy.

[FRR modules][frr-modules] load at startup with `-M`. [Ze's plugin SDK][ze-plugins]
lets a process implement policy and add commands. The [ExaBGP process API][exa-cli]
passes events and routing commands between the daemon and a script. The
[ExaBGP manual](https://github.com/Exa-Networks/exabgp/blob/c0ed0b135e07c03cb855da7b3b3516b3b7ef0726/doc/man/exabgp.conf.5#L706-L712) also describes an embedding program passing decoded routes between peers.
See [Network OS management][nos] for MCP, schema discovery, remote access
and diagnostics.

## Engineering evidence

A test definition describes what a project can run. A harness
does not establish continuous coverage or independent certification.

| Project | Evidence | What the evidence covers |
| --- | --- | --- |
| Ze | [netlab definition][ze-lab] | In the Ze repository. No upstream netlab integration run was verified. |
| BIRD | [netlab 26.08][lab] and [current build instructions][lab-now] | The 26.08 recipe pins 2.19.1. The online guide describes a BIRD 3 build. Check the recipe in the installed netlab release. |
| FRR | [Fuzzing][frr-fuzz] and [Topotests][frr-topo] | The guide describes AFL on a separate branch and BGP tests with ExaBGP. |
| GoBGP | [Fuzz targets][go-fuzz] and [scenario tests][go-test] | Includes BGP and BMP parsers. The Zebra tests exercise Quagga integration. |
| rustbgpd | [Interop records][rust-int] | The project identifies the counterpart and workload for individual runs. |
| freeRtr | [Feature report][free] | The project records results for individual configurations, including BGP policy. |
| Ze | [Interoperability scenarios][ze-fuzz] and [propagation measurements][perf] | The scenarios define peer behavior. The timed run used two peers. |

## Best-Path Selection

[Ze's selection sequence][ze-rib] and [FRR's decision process][frr] describe
ordering and exceptions. A Yes means the criterion can participate. The
order below is not a universal default. MED comparison can depend on the
neighboring AS. RPKI policy may exclude a path before selection. ExaBGP's
[Adj-RIB commands][exa-cli] expose routes exchanged with peers. Best-path
selection for forwarding is outside its role.

<!-- comparison:selection -->

<!-- source: internal/component/bgp/plugins/rib/bestpath.go -- compareBeforeMED, compareAfterMED, compareAIGP, SelectMultipath -->
<!-- source: internal/component/sysrib/nhresolver.go -- nhResolver.Resolve, nhResolver.IGPMetric -->

[BIRD 2][bird2] and [BIRD 3][bird3] compare the total AIGP metric after local
preference and before AS path length when AIGP is active. FRR offers
`bgp bestpath aigp`. [freeRtr](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/tab/tabRouteAttr.java#L1431-L1436) compares the accumulated
metric after local preference and before AS path length. The cost of reaching
the next hop is a separate criterion. [GoBGP][go-cli-command-syntax] documents
AIGP injection. [RustyBGP][rusty] documents Linux multipath installation.
Selecting paths, advertising several with ADD-PATH and installing several
next hops in the kernel are separate operations.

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
<!-- source: internal/core/privilege/drop_linux.go -- Drop -->
<!-- source: internal/component/plugin/sysproc_linux.go -- NewSysProcAttr -->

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

## FAQ

**Ze is pre-release. Why trust it yet?**

Start in a lab with the peer roles, policies and route counts you expect to
use. [Ze's interoperability scenarios][ze-fuzz] describe specific exchanges.
Project-wide test counts include other subsystems and cannot establish BGP
coverage or operational experience.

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
<!-- source: pkg/plugin/sdk/sdk_callbacks.go -- OnFilter -->
<!-- source: pkg/plugin/rpc/types.go -- FilterUpdateBatchInput, FilterUpdateBatchOutput -->

**What did the performance comparison measure?**

On 22 November 2026, three retained runs sent 100,000 IPv4 prefixes between
two peers in a four-vCPU VM. The live pass lost no routes. Median propagation
was 103 ms for Ze and 101 ms for BIRD, each with a standard deviation of 3 ms.
Ze used its route-server fast path. BIRD and FRR used ordinary eBGP. The
bottleneck was not identified. The difference is inconclusive. A separate
Ze RIB propagation pass delivered zero of 100,000 routes. See the
[configurations and results](../../performance/bgp/#results) before comparing workloads.
<!-- source: docs/performance.md -- DUT Setup, Results -->

**Does Ze implement every feature listed here?**

No. See [the gaps](#where-ze-is-behind-today) and the separate [network OS](../nos/)
and [IGP](../igp/) comparisons.
