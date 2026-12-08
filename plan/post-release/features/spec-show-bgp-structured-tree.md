# Spec: show-bgp-structured-tree

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Post-release command-surface rationalization applying the 2026-12-07 structured-tree and pipe model to `show bgp*` (depends on Stage 2 pipe engine). |
| Scope | cli |
| Depends | `plan/post-release/features/spec-cli-pipe-column-modifiers.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Rationalize all 35 live `show bgp*` commands onto Thomas's 2026-12-07
structured-tree and Nushell-inspired pipe model
(`docs/architecture/cli/output-and-pipes.md`,
`plan/records/ruling-cli-structured-tree-and-pipes.md`).

This spec coordinates with three existing design specs in `plan/release/fixes/`:
- `spec-show-bgp-one-name-for-the-peer-address.md` (`peer` = name, `address` = IP)
- `spec-show-bgp-rib-best-row-top-level-fields.md` (uniform `attributes` nesting on RIB rows)
- `spec-show-bgp-operators-over-identity-keyed-rows.md` (largely retired once `show bgp peer` is absorbed into `show bgp`'s list envelope)

Note: removing `show bgp peer` and folding `show bgp family <afi> <safi>` into
`show bgp | limit family <afi/safi>` will require explicit `departs` rows in
`## Design documents` against the 2026-12-06 `show bgp peer` decision row in
`docs/architecture/api/commands.md` and the 2026-12-01 `ruling-bgp-family-keyword.md`
record during the design phase.

### Target `show bgp*` Layout

1. **`show bgp` (absorbs `show bgp peer`, `show bgp peer history`, `show bgp peer rib`, `show bgp health`, and optionally `show bgp family`):**
   - Single rich speaker-and-peers tree: router totals (including
     `peers-not-established`) beside `peers[]` list (never an IP-keyed map),
     where each peer nests `capabilities`, `statistics`, `timers`, `messages`,
     `session-facts`, and lazy `history`.
   - Default bare `show bgp` prints the clean router totals and screen-fitting
     peer table with nested sub-objects summarized.
   - Standard pipes: `| status`, `| summary`, `| peers`, `| limit peer <sel>`,
     `| limit family <afi/safi>`, `| get capabilities` / `| capabilities`,
     `| get statistics` / `| statistics`, `| get history` / `| history`,
     `| get session-facts` / `| session-facts`, `| depth <n>`, `| recursive`.
   - Retire `show bgp peer`, `show bgp peer history`, `show bgp peer rib`, and
     `show bgp health`.
2. **`show bgp rpki` (collapses all 6 RPKI commands into 1 rich lazy tree):**
   - Owns validation/ASPA settings, session/VRP/ASPA totals, `cache-servers[]`
     (full RTR protocol fields, summarized at depth 1), lazy `roas[]`, and lazy
     `aspas[]`.
   - Bare `show bgp rpki` prints counters, summarized `cache-servers`, and
     lazy counts for `roas` and `aspas` without serializing 500k ROAs.
   - Pipes: `| status`, `| summary`, `| get cache-servers` / `| cache`,
     `| get roas` / `| roas` with `| limit prefix <pfx>` and `| limit asn <asn>`,
     `| get aspas` / `| aspas` with `| limit asn <asn>`.
   - Retire `show bgp rpki status`, `summary`, `cache`, `roa`, and `aspa`.
3. **`show bgp rib` (unifies RIB narrowing and views):**
   - Move all single-key filters under `| limit <key> <value>` (`peer`,
     `family`, `prefix`, `exact`, `covering`, `path`, `regexp`, `community`,
     `community-list`, `as-path-list`, `protocol`). Drop duplicate `aspath`.
   - Replace `| detail <pfx>` with `| limit exact <pfx> | recursive` (or
     `| depth 2`), and replace `show bgp rib status` / `best status` /
     `adj-rib-in status` with `| status` and `| summary`.
   - Fold `show bgp rib protocol <proto>` into `show bgp rib | limit protocol <proto>`,
     `show bgp rib best` into `| best`, and `show bgp adj-rib-in pre-policy`
     into `| pre-policy` (replacing ad-hoc `| peer` with `| limit peer`).
   - Declare the two missing YANG input leaves on `show bgp rib rpf`.
   - Remove or hide redundant `show bgp rib commands`, `events`, and `help`.
4. **Remaining `show bgp` sub-subjects:**
   - Replace `show bgp rs peers` and `show bgp rs status` with bare
     `show bgp rs` (`| limit peer <sel>`, `| status`, `| summary`).
   - Move `show bgp irr prefix <peer>` to `show bgp irr prefix | limit peer <sel>`
     (or `show bgp irr | get prefixes | limit peer <sel>`).
   - Add `answer-shape`, `column-orders`, `| limit name`, `| status`, and
     `| summary` to `show bgp healthcheck`, and `answer-shape: doc` to
     `show bgp decode` and `show bgp encode`.

## Subsystems changed

- `internal/component/bgp/plugins/cmd/peer` - unify `show bgp` tree and retire `show bgp peer*` and `show bgp health`.
- `internal/component/bgp/plugins/cmd/rib` - unify `show bgp rib` pipes under `| limit`, `| status`, `| summary`, and declare `rpf` YANG leaves.
- `internal/component/bgp/plugins/rib` - lazy sub-branch evaluation and `| limit` / `| status` / `| summary` support.
- `internal/component/bgp/plugins/adj_rib_in` - align pre-policy filters onto `| limit` and `| status` / `| summary`.
- `internal/component/bgp/plugins/rpki` - single rich lazy `show bgp rpki` tree retiring the five RPKI subcommands.
- `internal/component/bgp/plugins/rs` - bare `show bgp rs` with `| status` and `| summary`.
- `internal/component/bgp/plugins/filter_irr` - move `irr prefix` peer selector to `| limit peer`.
- `internal/component/bgp/plugins/healthcheck` - declare shape, columns, `| limit`, `| status`, `| summary`.

## Required Reading

- [ ] `ai/doors/system.md` - external API and third-party plugin contracts
- [ ] `ai/doors/commands-cli.md` - CLI grammar and pipe boundaries
- [ ] `ai/doors/bgp-plugins.md` - BGP plugin dual-declaration rules (`./le plugin declarations check`)
- [ ] `docs/architecture/api/commands.md` - Design decisions
- [ ] `docs/architecture/cli/output-and-pipes.md` - structured-tree and pipe rationale
- [ ] `plan/records/ruling-cli-structured-tree-and-pipes.md` - owner rulings
