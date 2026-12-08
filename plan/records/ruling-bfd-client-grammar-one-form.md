# Every BFD client takes BGP's `bfd { profile <name>; }` form

Thomas Mangin, 2026-11-24, in the interview on the open questions of the
release-fix specs, recorded by commit `8be63d3119` ("plan: record owner
decisions on 35 release-fix specs"). His spoken answers were not kept; the
words below are the wording that commit recorded as his decision, in the
`## Owner decisions (2026-11-24)` table of
`plan/release/fixes/spec-yang-feature-opt-in-missing-build-refusal.md`:

> | BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes | Standardize all BFD clients on the BGP form `bfd { profile <name>; }`, replacing OSPF's inline timer leaves (`min-tx`, `min-rx`, `multiplier`) and static's `bfd-profile <name>`. |

The commit body summarises it as "standardize BGP, OSPF, and static BFD
clients on bfd { profile <name>; }".

What it decides: BGP, OSPFv2, OSPFv3 and static routes ask for BFD through one
grammar, a `bfd` block naming a `profile`. OSPF's inline timer leaves and
static's `bfd-profile` are replaced by it, not kept beside it.
