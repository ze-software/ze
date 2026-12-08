# Spec: cli-catalog-and-pipe-gates

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P1 |
| Subsystem | evidence |
| Release reason | Tooling and automated command-quality gates; stops new command/pipe drift immediately without blocking first-release protocol work. |
| Scope | tooling |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Upgrade Ze's generated command catalog and add four debt-ledger enforcement
gates so every existing and new operational command conforms to the
structured-tree and pipe model (`docs/architecture/cli/output-and-pipes.md`,
`plan/records/ruling-cli-structured-tree-and-pipes.md`).

Measured live at commit `ab1b1789a4` (639 visible commands):
- 239 of 385 `show`/`monitor` commands declare no `answer-shape`.
- 242 of 377 `show` commands declare no `column-orders`.
- Only 16 of 639 commands declare `address-fields`.
- 51 `show` commands bake view/filter words (`detail`, `brief`, `summary`,
  `status`, `statistics`, `stats`, `counters`, `all`, `errors`, `extended`,
  `scope`, host sections, OSPF LSA types) into the command path, and 57 take
  filter/selector/paging arguments in the path (`name`, `limit`, `count`,
  `full`, `mode`, `view`, `address-family`).
- 20 commands declare ad-hoc single-key pipe names (`| peer`, `| name`,
  `| device`, `| plugin`, `| protocol`, `| subsystem`, `| operation`) instead of
  `| limit <key> <value>`.
- `internal/le/cli/catalog/render.go` collects `Usage` and `ColumnOrders` on
  `Entry` in `catalog.go` and drops both during Markdown rendering, while
  repeating 10 lines of identical global-pipe boilerplate 634 times and
  escaping punctuation in ordinary prose.

### Deliverables

1. **Improved `./le cli catalog` Markdown renderer (`internal/le/cli/catalog`):**
   - Render one shared Pipe Operators Reference table at the top of the catalog
     instead of repeating identical global-pipe prose on every command.
   - Render `Usage` and declared `ColumnOrders` (the field names operators pass
     to `| select`, `| hide`, `| where`, and `| sort`) on every command.
   - Stop over-escaping ordinary prose punctuation outside Markdown table
     delimiters.
   - Support structured canonical command examples declared once on command
     metadata (rendered in `show command help`, `ze help command`, the wiki
     catalog, and the website CLI Reference, and validated by
     `./le cli dispatch check`).
2. **Four automated gates with explicit debt ledgers (Feeder 7 pattern in `./le cli grammar`):**
   - **Gate 1 (Display metadata):** Every visible `show`/`monitor` command must
     declare `answer-shape`, and every `tab`/`map` display command must declare
     `column-orders`. Seeded with current debt; zero new violations allowed.
   - **Gate 2 (Display path purity, extending R10):** Forbid path-baked view
     words (`detail`, `brief`, `summary`, `status`, `statistics`, `stats`,
     `counters`, `all`, `errors`, `extended`, `scope`) and path-baked
     filter/paging arguments (`name`, `id`, `address`, `peer`, `limit`,
     `count`, `full`, `mode`, `view`, `address-family`) on non-computation
     `show`/`monitor` commands. Seeded with current debt; zero new violations
     allowed.
   - **Gate 3 (Pipe naming and alias parity):** Enforce `| limit <key>` for
     single-key server-side filters and `| status`/`| summary`/`| get`/`| depth`/
     `| recursive` for views and expansion; verify every declared pipe alias
     expansion names only fields emitted by its handler.
   - **Gate 4 (Runtime payload-vs-declaration test helper):** Provide a shared
     test helper verifying that a command's emitted JSON matches its declared
     `answer-shape`, uses a named list envelope (no bare arrays or
     identity-keyed maps), matches `column-orders` and `address-fields` in
     kebab-case, and renders cleanly through `| text`, `| table`, `| transpose`,
     and `| json`.

## Subsystems changed

- `internal/le/cli/catalog` - cleaner Markdown catalog rendering (`Usage`, `ColumnOrders`, top-level pipe table, examples).
- `internal/le/cli/grammar` - debt-ledger gates for display metadata, display path purity, and pipe vocabulary.
- `internal/component/command/grammar` - pure static rules shared by the grammar feeders.
- `internal/component/command` - canonical example metadata and shared payload-contract test helper.

## Required Reading

- [ ] `ai/doors/system.md` - system boundaries
- [ ] `ai/doors/commands-cli.md` - CLI grammar and catalog boundaries
- [ ] `ai/doors/le-tooling.md` - le tooling boundaries and gates
- [ ] `docs/architecture/cli/output-and-pipes.md` - full CLI output and pipe design rationale
- [ ] `docs/architecture/cli/root-namespace-grammar.md` - Feeder 7 debt-ledger pattern
- [ ] `plan/records/ruling-cli-structured-tree-and-pipes.md` - owner rulings
