# IGP comparison: OSPF and IS-IS

How the interior routing protocols in Ze compare with FRR and BIRD.

> **AI-generated comparison.** We apologise for any inaccuracies. We welcome reports of errors or misrepresentations and will correct confirmed mistakes. Please include the affected claim and a source if you have one. [Report a correction on GitHub](https://github.com/ze-software/ze/issues).

Jump to [OSPF areas and authentication](#ospf-areas-and-authentication),
[IS-IS](#is-is) or [where Ze is behind today](#where-ze-is-behind-today).

**Ze is pre-release.** A **Yes** for Ze means the code does it today. It does not mean that production use has proven it.
Treat a Ze feature as Experimental unless the [feature status page](../../reference/feature-status/) says Supported.

<!-- comparison:review --> Each finding applies to the versions listed below.

The OSPF evidence includes [FRR 10.7.1 for IPv4][ospf4] and
[IPv6][ospf6], the [BIRD 2.20.1][bird2] and [3.4.1][bird3] manuals,
and the [Ze OSPF guide][ze-ospf]. The IS-IS comparison uses the
[FRR 10.7.1 manual][isisfr] and [Ze IS-IS guide][ze-isis].

Ze's OSPF and its IS-IS are both marked Experimental, which means implemented,
but without all the evidence the project asks for before it calls a feature
Supported.

## OSPF standards

freeRtr implements OSPF too, and it was not checked for this table.

**Version basis.** Ze at commit [35f84e060](https://github.com/ze-software/ze/tree/35f84e060) (2026-09-01), with the cells for RFC 8362, 8666,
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

<!-- comparison:ospf -->

<!-- source: internal/plugins/ospf/te_ted.go -- LookupLink -->
<!-- source: internal/plugins/ospf/gr_helper.go -- graceOnReceive -->
<!-- source: internal/plugins/ospf/opaque.go -- originateOpaqueLSAs -->
<!-- source: internal/plugins/ospf/ldp_sync.go -- effectiveP2PCost -->
<!-- source: internal/plugins/ospf/ext_prefix.go -- extPrefixOnOriginate -->
<!-- source: internal/plugins/ospf/ri.go -- riOriginate -->
<!-- source: internal/plugins/ospf/sr_install.go -- installRoutes -->
<!-- source: internal/plugins/ospf/spf/lfa.go -- selectLFA -->

RFC 8666 carries segment identifiers in the Extended LSAs defined in RFC 8362.
[FRR 10.7.1](https://github.com/FRRouting/frr/blob/frr-10.7.1/ospf6d/ospf6_lsa.c#L175-L201) sends these types to the unknown LSA handler.
[BIRD 2.20.1](https://bird.nic.cz/download/bird-2.20.1.tar.gz) and [3.4.1](https://bird.nic.cz/download/bird-3.4.1.tar.gz) accept them without decoding the segment identifiers.
We could not establish origination in either project. Ze originates three types.
Its SPF calculation does not use received Extended LSAs.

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
<!-- source: internal/plugins/ospf/sr_origination_v6.go -- v6OriginateSR, v6BuildERouterBody, v6EIntraAreaPrefixBody -->
<!-- source: internal/plugins/ospf/sr_interarea_v6.go -- v6EInterAreaPrefixBody -->

## OSPF areas and authentication

Ze implements stub, totally-stubby, and NSSA areas (RFC 3101) with
Type 7 origination, translator election, and Type 7 to Type 5 translation.
The RFC 3101 §2.4 border-router default is originated into every attached
NSSA in both address families with no operator leaf, and the same install-side
gates on a received Type 7 default (P-bit clear, summary import suppressed)
apply to both; FRR gates the same origination on
`default-information-originate`.
Per-interface authentication covers simple password, keyed-MD5 (RFC 2328),
HMAC-SHA (RFC 5709), and the RFC 7474 extended-sequence variant, with key
chains for hitless rotation and sequence-number replay protection.
<!-- source: internal/plugins/ospf/nssa.go -- translatorEffective, applyNSSADefaults, wantsType7Default -->
<!-- source: internal/plugins/ospf/origination_v6_nssa.go -- v6OriginateNSSADefault -->
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- leaf area-type, container authentication -->
<!-- source: internal/plugins/ospf/packet/auth_verify.go -- Sign, Verify -->
<!-- source: internal/plugins/ospf/auth_keystore.go -- signKey -->

On Linux with the kernel data plane, OSPFv2 and OSPFv3 also run inside named
network instances (`network { instance <name> { ospf { ... } } }`), isolating
adjacencies, LSDBs, routing tables, redistribution, and single-hop BFD per
instance.
<!-- source: internal/plugins/ospf/vrf_runtime.go -- ospfRuntime, vrfOSPF -->
<!-- source: internal/plugins/ospf/yang/ze-ospf-conf.yang -- grouping ospf-config, augment /network-instance:network/network-instance:instance -->

## IS-IS

The IS-IS entries use Ze at [3451913435](https://github.com/ze-software/ze/tree/34519134359a71a8b4d85c478826937d778cc93b/) (2026-12-21).
We found no IS-IS chapter in the BIRD 2.20.1 or 3.4.1 manual.
This table therefore compares Ze with FRR. freeRtr implements IS-IS too, and it was
not checked for this table.

An FRR cell names the configuration command, or the source file, at release tag
`frr-10.7.1` (2026-08-31). FRR was not run for this table. Unclear means the inspected files did not establish support.

<!-- comparison:isis -->

<!-- source: internal/plugins/isis/spf/leak.go -- LeakPrefixes -->
<!-- source: internal/plugins/isis/yang/ze-isis-conf.yang -- leaf overload, leaf circuit-type, leaf metric-style, leaf key-chain -->
<!-- source: internal/plugins/isis/show.go -- hostnameFromLSP -->
<!-- source: internal/plugins/isis/adjacency/fsm.go -- bidirectional -->
<!-- source: internal/plugins/isis/packet/auth_verify.go -- VerifyPDU -->
<!-- source: internal/plugins/isis/bgpls_export.go -- extendedLinks, linkAttribute, capabilities -->
<!-- source: internal/plugins/isis/locator_origin.go -- locatorAd -->
<!-- source: internal/plugins/isis/redistribute/consumer.go -- InjectRoute -->

On Linux with the kernel data plane, IS-IS (Level 1 and Level 2, IPv4 and IPv6)
also runs inside named network instances (`network { instance <name> { isis { ... } } }`),
isolating adjacencies, LSDBs, routing tables, per-instance redistribution, and
`filter export` chains within the single `isis` plugin process while keeping SRv6
`locator-origin` and BGP-LS export in the default instance only.
<!-- source: internal/plugins/isis/instance.go -- isisRuntime, vrfISIS -->
<!-- source: internal/plugins/isis/yang/ze-isis-conf.yang -- grouping isis-instance-config, augment /network-instance:network/network-instance:instance -->

## Where Ze is behind today

- **OSPF as PE/CE (RFC 4577)** is absent from Ze at this revision. [BIRD](https://bird.nic.cz/download/bird-2.20.1.tar.gz) sets and checks the DN bit when `vpn pe` is on. We could not establish full PE/CE support in BIRD. In FRR 10.7.1 the [Type 3](https://github.com/FRRouting/frr/blob/frr-10.7.1/ospfd/ospf_lsa.c#L1266-L1276) and [Type 5](https://github.com/FRRouting/frr/blob/frr-10.7.1/ospfd/ospf_lsa.c#L1788-L1798) LSA builders omit the [required DN bit](https://www.rfc-editor.org/rfc/rfc4577.html#section-4.2.5.1).
- **OSPFv3 Extended LSAs (RFC 8362) are partial.** Ze builds 3 of the 7 LSA types. They carry the U-bit and their assigned scope since 2026-09-17, so a router that does not understand them floods them on. [FRR](https://github.com/FRRouting/frr/blob/frr-10.7.1/ospf6d/ospf6_lsa.c#L175-L201) and [BIRD](https://bird.nic.cz/download/bird-2.20.1.tar.gz) handle these LSAs as unknown types.
- **An OSPF fast-reroute backup is computed and not used.** The Linux kernel gets the primary path only, so traffic recovers after OSPF converges again.
- **A Level 1 router does not follow the attached bit (RFC 1195).** It gets no default route toward the router that leaves the area. FRR has it.
- **IS-IS uses one topology** for IPv4 and IPv6 in Ze. [FRR][isisfr] offers Multi-Topology. Ze computes [one SPF tree per level](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/isis/spf/computer.go#L373-L405) and installs [active next hops](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/isis/spf/install.go#L221-L264) without a standby path. Its [link metrics](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/isis/lsdb_wiring.go#L470-L531) are independent of LDP, and its [BFD clients](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/docs/guide/bfd.md#L1-L9) exclude IS-IS. Ze can [export received SR-MPLS information](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/isis/bgpls_export.go#L757-L796) through BGP-LS. Its [IPv4 reachability advertisements](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/isis/lsdb/encode.go#L167-L182) omit Prefix-SIDs.
- **Ze has no IS-IS SPF timer settings.** FRR has several timers.
<!-- source: internal/plugins/fib/kernel/backup_report.go -- reportBackupsLocked -->
<!-- source: internal/plugins/isis/spf/computer.go -- Computer.Run -->
<!-- source: internal/plugins/isis/spf/install.go -- Installer.Apply -->
