---
spec: yang-feature-opt-in-missing-build-refusal
topic: BFD
feature: bfd-liveness-detection
pages: docs/guide/bfd.md, docs/guide/ospf.md, docs/guide/static-routes.md, website/use-cases/igp-edge/index.md
compare: website/compare/bgp/core.md
checked: website/compare/bgp/policy.md, website/compare/bgp/security.md, website/compare/igp.md, website/compare/igp/ospf.md, website/compare/nos/routing.md, website/use-cases/site-to-site-vpn/index.md
found-by: review
---

## Before

Custom builds compiled without `ze_bfd` or `ze_ldp` still carried the client configuration statements that ask for BFD or LDP-IGP synchronization: an OSPF interface with `ldp-sync { enabled true; }` was accepted in a build without `ze_ldp` and held the link at maximum cost indefinitely, while BGP, OSPF, and static BFD opt-ins were accepted by the schema in a build without `ze_bfd` and only failed later at commit without naming the missing build tag. In addition, the three BFD clients used three different grammars: BGP used `bfd { profile <name>; }`, OSPF interfaces used inline `min-tx`/`min-rx`/`multiplier` leaves with `enabled` defaulting to `false`, and static next hops used a `bfd-profile <name>` leaf without a `bfd` container.

## After

- **Unified BFD client grammar:** BGP peers and peer groups, OSPFv2 and OSPFv3 interfaces, and static route gateway next hops now all use the same `bfd` presence container (`bfd { enabled <bool>; profile <name>; }`, with `enabled` defaulting to `true` and `profile` referencing a profile under top-level `bfd { profile ... }`). OSPF's inline timer leaves (`min-tx`, `min-rx`, `multiplier`) and static's `bfd-profile` leaf are removed, and both OSPF and static validate profile references and reject passive profiles on single-hop sessions at validate, commit, reload, and startup. Omitting `profile` inside `bfd { }` runs the session with the BFD defaults.
- **Owner-gated schema and parse-time refusal:** BGP `connection bfd`, OSPF interface `bfd`, and static next-hop `bfd` are now declared by BFD-owned YANG modules gated on `ze_bfd` (compound-gated with `ze_bgp` and `ze_ospf` so a `ze_bfd` build without `ze_bgp` links no BGP schema), and OSPF interface `ldp-sync` is declared by an LDP-owned YANG module gated on `ze_ldp && ze_ospf`. Custom builds compiled without `ze_bfd` or `ze_ldp` now refuse those client blocks at parse time with a three-line error naming the unknown keyword and the `fix:` line naming `ze_bfd` or `ze_ldp`, while leaving the rest of the BGP, OSPF, and static configuration valid. Standard builds continue to include BFD, OSPF, BGP, and LDP by default.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
