# `show bgp rib` nests path attributes under `attributes`, as `show bgp rib best` does

Thomas Mangin, 2026-11-24, in the interview on the open questions of the
release-fix specs, recorded by commit `8be63d3119` ("plan: record owner
decisions on 35 release-fix specs"). His spoken answers were not kept; the
words below are the wording that commit recorded as his decision, in the
`## Owner decisions (2026-11-24)` table of
`plan/release/fixes/spec-show-bgp-rib-best-row-top-level-fields.md`:

> | Uniform route payload shape and pipe lookup | Nest `show bgp rib` path attributes under `attributes` to match `show bgp rib best` uniformly (separating route metadata from BGP path attributes on both commands), and teach pipe operators (`display`, `where`, `resolve`, `origin`) nested attribute lookup. |

The commit body summarises it as "nest show bgp rib attributes under
attributes uniformly with nested pipe lookup".

What it decides: both route commands write a route's BGP path attributes one
level down under `attributes`, apart from the facts that describe the route in
the RIB, and the pipe operators find a field inside `attributes`. The
operators it names are the ones of that day: the rulings of 2026-12-07
(`plan/records/ruling-cli-structured-tree-and-pipes.md`) replace `| display`
with `| select` and add `| where`, and they do not change the nesting or the
nested lookup.
