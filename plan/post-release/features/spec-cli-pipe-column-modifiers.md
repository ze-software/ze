# Spec: cli-pipe-column-modifiers

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Post-release expansion of the generic CLI pipe engine and human-readable renderer per owner rulings of 2026-12-07; does not block first-release BGP/BMP protocol correctness. |
| Scope | cli |
| Depends | `plan/post-release/engineering/spec-cli-catalog-and-pipe-gates.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Expand the generic pipe operator engine (`internal/component/command`) and the
human table/text renderer (`pipe_table.go`) to implement Thomas's 2026-12-07
structured-tree and Nushell-inspired pipe model
(`plan/records/ruling-cli-structured-tree-and-pipes.md`,
`docs/architecture/cli/output-and-pipes.md`).

This spec was originally opened as a skeleton for two deferred operators
(`| hide` and `| sort`) from `spec-cli-order-pipe`. It is amended to hold the
complete Stage 2 generic pipe engine and width-aware renderer upgrade so all
generic pipe work lands coherently in one design:

1. **Column selection and exclusion:** Rename `| display <fields...>` to
   `| select <fields...>` outright (pre-release, one name per concept) and add
   `| hide <fields...>` to drop named columns while keeping the rest in
   declared order. Update all callers, tests, aliases, completions, and docs.
2. **Sub-tree zooming:** Add `| get <field[.sub]>` to extract a nested object
   or table and re-root it at depth `0` so row operators act directly on it.
   Update `rowOperatorRefusal` on multi-list documents to suggest
   `| get <list-key> | <op>`.
3. **Field-aware row filtering, negated search, and row sorting:**
   - `| where <field> <op> <value>` supporting `=`, `==`, `!=`, `~`, `>`, `<`,
     `>=`, and `<=` (numeric- and duration-aware when values parse as numbers
     or durations), without `$it` or closure syntax.
   - `| exclude <text>` as the negated counterpart to `| match <text>`.
   - `| sort <field> [desc]` for row ordering.
4. **Standard subject views:** Register `| status` and `| summary` as standard
   pipe operators that commands declare or override with consistent answer
   shapes.
5. **Depth-limited nested summaries:** Stop default rendering in `| text` and
   `| table` at a bounded nesting depth (depth `1` for tables, depth `2` for a
   single vertical record), printing compact nested summaries (counts and key
   health facts) instead of nested table-in-table or JSON-in-a-cell output.
   Add `| depth <n>` and `| recursive` to expand deeper, and pass parsed
   depth/zoom operations to handlers so heavy collections evaluate lazily.
6. **Horizontal screen-width fitting and orientation:** Pass terminal width
   from SSH PTY and interactive CLI into the text/table renderer. Use
   horizontal columns when they fit, automatically transpose (items across the
   top, fields down the left) when columns overflow and items fit side by side,
   and fall back to stacked vertical blocks when both overflow. Add explicit
   `| transpose` (banded when wider than screen), `| vertical`, and `| wide`
   overrides. Never alter `| json`, `| yaml`, `| ndjson`, or `| raw` by screen
   width.
7. **Grouped Tab completion:** Order Tab suggestions after `|` by command views
   and branches, then filters and search, then shaping and orientation, then
   formats, and offer declared field names after `| select`, `| hide`, `| get`,
   `| where`, `| sort`, and `| limit`.

## Subsystems changed

- `internal/component/command` - pipe catalog, parser, validators, operators (`select`, `hide`, `get`, `where`, `exclude`, `sort`, `status`, `summary`, `depth`, `recursive`, `transpose`, `vertical`, `wide`), depth-limited and width-aware text/table renderer, and grouped Tab completion.
- `internal/component/cli` - forward terminal width into pipe rendering and interactive model.
- `internal/component/ssh` - forward SSH PTY window width into exec/shell pipe rendering.
- `internal/component/plugin/server` - propagate declared zoom/depth operations to builtin and plugin handlers for lazy evaluation.

## Required Reading

- [ ] `ai/doors/system.md` - external API and third-party plugin contracts
- [ ] `ai/doors/commands-cli.md` - command model, pipe catalog, and completion boundaries
- [ ] `docs/architecture/api/commands.md` - Design decisions (including 2026-12-06 and 2026-12-07 rows)
- [ ] `docs/architecture/cli/output-and-pipes.md` - full rationale, tree model, depth summaries, orientation rules, and Nushell-inspired vocabulary
- [ ] `plan/records/ruling-cli-structured-tree-and-pipes.md` - owner rulings

## Work Inherited From a Deferral Row

<!-- The deferral directory was deleted on 2026-09-05. A row that named this spec as
     its destination is reproduced here, so the item and the reasoning behind it
     survive the directory. Each row is outstanding work this spec owns. -->

### From `cli-order-pipe.md`, 2026-08-19

Deferred by spec-cli-order-pipe.

Row ordering: an operator that sorts the ROWS by a field's value, as distinct from `select` (formerly `display`) and `fill`, which order and select the COLUMNS

### From `cli-order-pipe.md`, 2026-08-19

Deferred by spec-cli-order-pipe.

Exclusion syntax, so an operator can say "every column except these two" rather than naming the other seventeen
