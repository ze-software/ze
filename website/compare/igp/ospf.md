# OSPF in daily use

## OSPF

**Version basis.** Ze at commit [3451913435](https://github.com/ze-software/ze/tree/34519134359a71a8b4d85c478826937d778cc93b/) (2026-12-21), with a cell version where a fact
comes from another commit: [75f4de922e](https://github.com/ze-software/ze/tree/75f4de922e987ed0ec8250706979033f687c8ad7) (2026-12-26), [35f84e060](https://github.com/ze-software/ze/tree/35f84e060) (2026-09-01) or
[11481de3ea](https://github.com/ze-software/ze/tree/11481de3ea) (2026-12-21). FRR at release tag `frr-10.7.1`
(2026-08-31). BIRD 2.20.1 and BIRD 3.4.1 (both 2026-11-30), which carry an
identical OSPF standards list and the same OSPF options, so one column serves both.
freeRtr at commit `ceb9f05b35`. OpenBSD 7.8 (`ospfd` and `ospf6d`). Holo at release
tag `v0.9.0` (2026-02-21).

**What each column asserts.** For Ze we describe the behavior we traced. For the other projects we list the command or source we found. Where the evidence is incomplete we say **Unclear** or **Not checked**.

Where the source establishes Ze’s behaviour, the following terms describe it. **Originates
and consumes** means Ze builds it, parses it on receipt, and something acts on the
parsed value. **Originates** means built and parsed, with no consumer beyond
display. **Not implemented** means no producer exists.

A cell of another project names the evidence: the configuration command, the manual, or the source
file that implements it, at the version above. That is what was checked. No
daemon was run for this page, and a cell claims interoperability only where it says so.

<!-- comparison:ospf -->

## OSPF areas and authentication

Ze implements stub, totally-stubby, and NSSA areas (RFC 3101) with
Type 7 origination, translator election, and Type 7 to Type 5 translation.
The settings for summaries, ranges, the translator role and the default cost are in the
OSPFv2 area only: an OSPFv3 area in the configuration has an identifier, a type and virtual links.
The RFC 3101 §2.4 border-router default is originated into every attached
NSSA in both address families with no operator leaf, and the same install-side
gates on a received Type 7 default (P-bit clear, summary import suppressed)
apply to both; FRR gates the same origination on
`default-information-originate`.
Per-interface authentication covers simple password, keyed-MD5 (RFC 2328),
HMAC-SHA (RFC 5709), and the RFC 7474 extended-sequence variant, with key
chains for hitless rotation and sequence-number replay protection.
This is OSPFv2 authentication. OSPFv3 has IPsec with fixed keys (RFC 4552), and no
authentication trailer (RFC 7166).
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
