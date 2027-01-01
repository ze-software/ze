# IGP comparison: OSPF and IS-IS

How OSPF and IS-IS in Ze compare with FRR, BIRD, freeRtr, OpenBSD and Holo.

 [Network OS](https://ze-software.net/release/master/compare/nos/) [BGP daemons](https://ze-software.net/release/master/compare/bgp/) [OSPF and IS-IS](https://ze-software.net/release/master/compare/igp/) [Overview](https://ze-software.net/release/master/compare/igp/) [OSPF](https://ze-software.net/release/master/compare/igp/ospf/) [OSPF extensions](https://ze-software.net/release/master/compare/igp/ospf-extensions/) [IS-IS](https://ze-software.net/release/master/compare/igp/isis/) [IS-IS extensions](https://ze-software.net/release/master/compare/igp/isis-extensions/) [Operation](https://ze-software.net/release/master/compare/igp/operations/) [Projects](https://ze-software.net/release/master/compare/igp/projects/)

**AI wrote this comparison.** We apologise for any mistakes. [Report one](https://github.com/ze-software/ze/issues) and we will correct it. Ze is pre-release: a yes for Ze means the feature exists, not that production use has proven it.

Treat a Ze feature as Experimental unless the [feature status page](https://ze-software.net/release/master/reference/feature-status/) says Supported.

**Last reviewed 31 December 2026.** [Download CSV](https://ze-software.net/data/comparisons/igp.csv) · [Download JSON](https://ze-software.net/data/comparisons/igp.json)

Hover over a finding or select its info button for the review date, the sources and any explanation. The CSV includes review dates where available. A blank date means no individual review was recorded. Project links give background.

Each finding applies to the versions listed below.

The OSPF evidence includes [FRR 10.7.1 for IPv4](https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/ospfd.rst) and [IPv6](https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/ospf6d.rst), the [BIRD 2.20.1](https://bird.nic.cz/doc/bird-2.20.1.html) and [3.4.1](https://bird.nic.cz/doc/bird-3.4.1.html) manuals, and the [Ze OSPF guide](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/docs/guide/ospf.md). The IS-IS comparison uses the [FRR 10.7.1 manual](https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/isisd.rst) and [Ze IS-IS guide](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/docs/guide/isis.md). For [freeRtr](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a), [OpenBSD 7.8](https://man.openbsd.org/OpenBSD-7.8/ospfd.8) and [Holo 0.9.0](https://github.com/holo-routing/holo/tree/v0.9.0) it uses the source code and the manuals at the version shown.

**BIRD review.** Claude Opus 5.6, an AI model, reviewed the BIRD answers on 28 December 2026 against releases 2.20.1 and 3.4.1. It checked every answer of No, Partial, N/A or Not checked in the source and skimmed the others. It did not run BIRD. The answers it changed are dated 2026-12-28.

**FRR review.** Claude Opus 5.6, an AI model, reviewed the FRR answers on 28 December 2026 against release 10.7.1. It checked every answer of No, Partial, Unclear or Not checked in the source and skimmed the others. It did not run FRR. The answers it changed are dated 2026-12-28.

**freeRtr review.** Claude Opus 5.6, an AI model, reviewed the freeRtr answers on 28 December 2026 against commit [1b428214](https://codeberg.org/mc36/freeRtr/src/commit/1b42821451236764ac3653ba246771e962a6a69f/) of the same day. It checked every answer other than Yes in the source and skimmed the Yes answers. It did not run freeRtr. The answers it changed are dated 2026-12-28 and cite that commit. The others keep their earlier review date and cite commit ceb9f05b of 25 March 2026.

Ze's OSPF and its IS-IS are both marked Experimental, which means implemented, but without all the evidence the project asks for before it calls a feature Supported.

**How to read an answer.** Yes means that the whole named feature is there. Partial names what is missing. No means that the source or the manual shows that it is absent, or that a search described in the cell found nothing. Not checked means that we could not settle it. For Ze, a limit that its own guide or an open specification states makes the answer Partial, and code that the configuration cannot reach counts as No. We did not apply the same internal review to the other projects, because they do not publish the same kind of gap list.

## Where Ze is behind today

- **OSPF as PE/CE (RFC 4577)**: Ze can be the customer router. The provider side is absent from Ze at this revision. [BIRD](https://bird.nic.cz/download/bird-2.20.1.tar.gz) sets and checks the DN bit when `vpn pe` is on. We found no domain identifier and no sham link in BIRD 2.20.1 or 3.4.1, so its provider side is partial. In FRR 10.7.1 the [Type 3](https://github.com/FRRouting/frr/blob/frr-10.7.1/ospfd/ospf_lsa.c#L1266-L1276) and [Type 5](https://github.com/FRRouting/frr/blob/frr-10.7.1/ospfd/ospf_lsa.c#L1788-L1798) LSA builders omit the [required DN bit](https://www.rfc-editor.org/rfc/rfc4577.html#section-4.2.5.1).
- **OSPFv3 Extended LSAs (RFC 8362) are partial.** Ze builds 3 of the 7 LSA types. They carry the U-bit and their assigned scope since 2026-09-17, so a router that does not understand them floods them on. [FRR](https://github.com/FRRouting/frr/blob/frr-10.7.1/ospf6d/ospf6_lsa.c#L175-L201) and [BIRD](https://bird.nic.cz/download/bird-2.20.1.tar.gz) handle these LSAs as unknown types. Holo has a setting to use them.
- **An OSPF fast-reroute backup is computed and not used on Linux.** The Linux kernel gets the primary path only, so traffic recovers after OSPF converges again (on the VPP backend, `fib-vpp` programs backups natively via `FibPath.Preference`). The [FRR platform table](https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/about.rst) also marks backup next hops as not supported on Linux.
- **A Level 1 router does not follow the attached bit (RFC 1195).** It gets no default route toward the router that leaves the area. FRR, freeRtr and Holo have it.
- **IS-IS uses one topology** for IPv4 and IPv6 in Ze. [FRR](https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/isisd.rst), freeRtr and Holo offer Multi-Topology. Ze computes [one SPF tree per level](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/isis/spf/computer.go#L373-L405) and installs [active next hops](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/isis/spf/install.go#L221-L264) without a standby path. Its [link metrics](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/isis/lsdb_wiring.go#L470-L531) are independent of LDP, and its [BFD clients](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/docs/guide/bfd.md#L1-L9) exclude IS-IS. Ze can [export received SR-MPLS information](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/isis/bgpls_export.go#L757-L796) through BGP-LS. Its [IPv4 reachability advertisements](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/plugins/isis/lsdb/encode.go#L167-L182) omit Prefix-SIDs.
- **Ze has no IS-IS SPF timer settings.** FRR and Holo have several timers.
- **IS-IS in Ze sends no segment routing, SRv6 or traffic engineering data.** FRR and freeRtr send all three, and Holo has MPLS segment routing.
- **IS-IS in Ze has no graceful restart, purge originator, route summary, attached bit or timed overload at startup.** The table shows which projects have each one.
- **OSPFv3 in Ze has no authentication trailer (RFC 7166).** FRR, BIRD and Holo have it. Ze has IPsec with fixed keys.
- **OSPFv3 areas in Ze have fewer settings than OSPFv2 areas.** They have no ranges and no way to stop summaries. FRR, BIRD and Holo have both. freeRtr stops summaries in every stub area, and makes one route for many networks toward areas other than area 0.
- **Ze has gaps in NSSA areas, graceful restart and stub router mode.** The stub router setting for a time after startup has no effect. FRR has it for OSPFv2.
- **Ze has no summary for redistributed OSPF routes and no SNMP tables.** FRR has both.
- **Ze cannot clear one neighbor.** Its commands clear all of them. FRR can clear one neighbor for OSPFv2 and IS-IS, and freeRtr can for both protocols.
- **IS-IS in Ze has no flexible algorithm, fast reroute, LDP wait or BFD, and no settings for Hello padding or the LSP size.** FRR has all of these. freeRtr has the LDP wait, BFD and the LSP size, and part of flexible algorithm.
- **Ze is the youngest project here and has no release.** Both protocols are marked experimental.
