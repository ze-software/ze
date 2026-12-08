# BGP's BFD strict-mode leaves move with BGP BFD into BFD's augment

Thomas Mangin, 2026-11-24, in the interview on the open questions of the
release-fix specs, recorded by commit `8be63d3119` ("plan: record owner
decisions on 35 release-fix specs"). His spoken answers were not kept; the
words below are the wording that commit recorded as his decision, in the
`## Owner decisions (2026-11-24)` table of
`plan/release/fixes/spec-yang-feature-opt-in-missing-build-refusal.md`:

> | BGP BFD leaves (`strict`, `hold-down`, `hold-time`) | Move them together with BGP BFD into BFD's compound-gated augment (`ze_bgp && ze_bfd`). |

The commit body summarises it as "move BGP BFD leaves into compound-gated
augment".

What it decides: `strict`, `hold-down` and `hold-time` leave the BGP module
with the rest of BGP's `connection bfd`, and are declared by BFD in an
augment built only when both `ze_bgp` and `ze_bfd` are, under the rule of
2026-10-12 (`plan/records/ruling-yang-client-settings-owned-by-feature.md`).
