# Spec: cli-pipe-column-modifiers

| Field | Value |
|-------|-------|
| Status | in-progress |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | Post-release expansion of the generic CLI pipe engine and human-readable renderer per owner rulings of 2026-12-07; does not block first-release BGP/BMP protocol correctness. |
| Scope | cli |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Depends | `spec-cli-catalog-and-pipe-gates` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-08 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Expand the generic pipe operator engine (`internal/component/command`) and the human text/table renderer (`internal/component/command/pipe_table.go`) to implement Thomas's 2026-12-07 structured-tree and Nushell-inspired pipe model (`plan/records/ruling-cli-structured-tree-and-pipes.md`, `docs/architecture/cli/output-and-pipes.md`).

This spec was originally opened as a skeleton for two deferred operators (`| hide` and `| sort`) from `spec-cli-order-pipe`. It owns the complete Stage 2 generic pipe engine and width-aware renderer upgrade so all generic pipe work lands coherently in one design:

1. **Column selection and exclusion:** Rename `| display <fields...>` to `| select <fields...>` outright (pre-release, one name per concept, no legacy alias) and add `| hide <fields...>` to drop named columns while keeping the remaining columns in declared order. Update every caller, test, alias, fixture, demo, and documentation page in the repository.
2. **Sub-tree zooming:** Add `| get <field[.sub]>` to extract a nested object, list, or scalar value and re-root it at depth `0` so row operators act directly on it. Update `rowOperatorRefusal` on multi-list documents to suggest `| get <list-key> | <op>`.
3. **Field-aware row filtering, negated search, and row sorting:**
   - Add `| where <field> <op> <value>` supporting `=`, `==`, `!=`, `~`, `>`, `<`, `>=`, and `<=` with numeric- and duration-aware comparisons when values parse as numbers or Go/Ze durations, and with no `$it` or closure syntax.
   - Add `| exclude <text>` as the negated counterpart to `| match <text>`.
   - Add `| sort <field> [desc|asc]` for deterministic row ordering (numeric- and duration-aware when values parse as numbers or durations, lexicographical otherwise).
4. **Standard subject views:** Register `| status` and `| summary` as standard overridable `ClassData` pipe operators with generic implementations for any structured answer and with consistent single-document override contracts (`overrideDocument`). Convert existing `summary` pipe aliases on `show bgp`, `show bgp family`, and `show bgp rpki` into declared `summary` overrides so they stay valid without colliding with `knownPipeOps`.
5. **Depth-limited nested summaries and lazy server propagation:** Stop default rendering in `| text` and `| table` at a bounded nesting depth (depth `1` for multi-row tables, depth `2` for a single vertical record), printing compact nested summaries (counts and key health facts) instead of nested table-in-table or JSON-in-a-cell output. Add `| depth <n>` and `| recursive` to expand deeper, and propagate declared `get`, `depth`, and `recursive` operations to builtin and plugin handlers over the existing `PipeOperations` / `ExecuteCommandInput.Pipe` seam so heavy collections evaluate lazily on the server.
6. **Horizontal screen-width fitting and orientation:** Pass terminal width from the interactive CLI, SSH PTY or client TTY (`ZE_CLI_WIDTH`), and local TTY commands into `| text` and `| table`. Render horizontal columns when they fit, automatically transpose (items across the top, fields down the left) when columns overflow and items fit side by side, and fall back to stacked vertical blocks when both overflow. Add explicit `| transpose` (banded across horizontal bands when wider than screen), `| vertical`, and `| wide` orientation modifiers. Never alter `| json`, `| yaml`, `| ndjson`, or `| raw` by screen width.
7. **Grouped Tab completion:** Order Tab suggestions after `|` into four groups (command views and branches, filters and search, shaping and orientation, and formats) and offer declared field names after `| select`, `| hide`, `| get`, `| where`, `| sort`, and `| limit` (plus operator suggestions after `| where <field>` and direction keywords after `| sort <field>`).
8. **Stage 1 contract helper extension:** Append `| transpose` to Stage 1's `internal/component/command/commandtest` payload contract helper (`CheckCommandPayloadContract` / `AssertCommandPayloadContract`) once `| transpose` is registered in `pipeCatalog`.

## Key Insights

1. **Registering `summary` in `pipeCatalog` collides directly with two live `summary` aliases.** `checkAlias` in `internal/component/command/alias.go` refuses any alias whose name appears in `knownPipeOps`. Today `internal/component/bgp/plugins/cmd/peer/peer.go` (`show bgp`, `show bgp family`) registers `summary` as an `Alias` expanding to `display` over 12 router/table aggregate fields plus the compact 19-column `peers` table, and `internal/component/bgp/plugins/rpki/rpki.go` (`show bgp rpki`) registers `summary` as a `PipeDecl` alias expanding to `display` over its 7 scalar `summaryFieldNames` without `cache-servers`. Converting both declarations to declared `summary` overrides (`RegisterPipeFilters` / `sdk.PipeDecl` with `Argument: "none"`) keeps their JSON and text answers identical (keeping `show bgp | summary`'s aggregates plus compact `peers` table and `test/ui/alias-summary.ci` intact, while `show bgp rpki | summary` skips serializing `cache-servers` on the server) and satisfies `checkAlias` without introducing a special case.
2. **`formatOperatorNames()` in `internal/component/cli/client/main.go` currently filters by `ClassGlobal && RepeatRefuse` instead of `op.Renders()`.** Adding `transpose`, `vertical`, and `wide` as non-rendering `ClassGlobal` operators with `RepeatRefuse` would silently pollute `ze cli --format` help and validation unless `formatOperatorNames()` switches to `op.Renders()`.
3. **Structured-tree `ClassData` operators require splitting `ClassData` shapes into `rowShapes` and `structuredShapes`, and resetting the declared shape after `| get`.** Previously every `ClassData` operator applied only to `ShapeMap`/`ShapeTab` and `TestEveryOperatorStatesItsContract` forbade `ClassData` on `ShapeDoc`. Now `get`, `status`, `summary`, `depth`, and `recursive` apply to `structuredShapes` (`ShapeDoc`, `ShapeMap`, `ShapeTab`) while `ShapeBlob` remains forbidden for all `ClassData` operators. Once `| get` appears in a chain, `validateDeclaredShape` clears the parent's declared shape so downstream row operators (`| where`, `| sort`, `| select`, `| hide`, `| count`) validate against the extracted sub-tree at runtime rather than failing prematurely against the parent `ShapeDoc`.
4. **Existing `ExecuteCommandInput.Pipe` carries lazy zoom/depth operations with zero wire or YANG schema changes.** `rpc.PipeOperation` already transports declared command-owned operations (`Name`, `Args`) to both builtin (`ValidatedArgs.PipeOperations()`, `CommandContext.PipeOperations()`) and external/compiled-in plugins. Keeping `depth` on `ArgCount` (`1..64`), `recursive` on `ArgNone`, and `get` on `ArgText` stays inside the existing closed `PipeArgKind` vocabulary. Recording `renderDepth` and `didGet` in `partitionPipeChain` BEFORE stripping declared operations ensures `tableStyle.maxDepth` honors `| depth <n>` / `| recursive` even when a command overrides them lazily.
5. **Default depth limits (`1` for tables, `2` for a single vertical record) preserve existing single-record nested tests while collapsing table cells and deep trees.** In `pipe_table_test.go`, `TestApplyTableNested` and `TestApplyTableBGPCapabilities` render a depth-0 single record holding a depth-1 nested object. Setting the default depth cap to `2` for a single vertical record renders depth-0 scalars and depth-1 nested sections while summarizing depth >= 2 values; setting it to `1` for multi-row tables renders depth-0 rows with scalar cells while summarizing any nested object or list inside a cell.
6. **Non-TTY / `width == 0` stays unbounded horizontal unless Thomas selects a fixed non-TTY column cap.** Scripts, REST/MCP/gRPC callers, browser `<pre>` output, and non-TTY `.ci` tests do not own a terminal viewport. Treating `width == 0` as unbounded horizontal (same as `| wide`) avoids breaking redirected output or non-TTY tests while SSH PTY sessions, interactive `ze cli`, and TTY `ze pipe` / `ze cli -c` pass their live terminal width. Explicit `| transpose` and `| vertical` still force their layouts regardless of width.

## Required Reading

- [ ] `ai/doors/system.md` - external API, CLI/SSH/RPC contracts, and third-party plugin boundaries → Constraint: preserve `pkg/plugin/rpc` wire stability and external plugin parity.
- [ ] `ai/doors/commands-cli.md` - single pipe catalog, shape validation, completion, and error-surface boundaries → Decision: all new operators live in `pipeCatalog`; every surface derives from it.
- [ ] `ai/doors/plugin-infra.md` - Stage 1 registration, `ExecuteCommandInput.Pipe`, and command dispatch → Constraint: keep `PipeArgKind` closed and forward declared zoom/depth ops identically to builtin and external plugins.
- [ ] `ai/doors/bgp-plugins.md` - compiled-in vs Stage 1 command/pipe declaration parity (`./le plugin declarations check`) → Constraint: update both `Registration.Pipes` and `sdk.Registration.Pipes` via the single `pipeDecls()` helper in `rpki`.
- [ ] `ai/doors/hub-engine.md` - `cmd/ze` personalities and no `internal/le` import in shipped `ze` → Constraint: `cmd/ze/ze_core_pipe.go` reads TTY width via `golang.org/x/term` directly without extra coupling.
- [ ] `ai/doors/le-tooling.md` - `internal/le` terminal demo runtime validation and test rules → Constraint: update `validate_runtime.go` callers of `| display` to `| select`.
- [ ] `docs/architecture/cli/output-and-pipes.md` - full tree model, Nushell-inspired vocabulary, depth summaries, auto-transpose/vertical fitting, and grouped completion rules → Decision: primary behavioral specification for every deliverable.
- [ ] `docs/architecture/api/commands.md` - `## Design decisions` (2026-08-21 through 2026-12-08), pipe catalog, shape contracts, overrides, and aliases → Constraint: every generic operator works on any supported answer; presentation operators are never overridable.
- [ ] `plan/records/ruling-cli-structured-tree-and-pipes.md` - owner rulings of 2026-12-07 → Decision: authoritative naming (`select`, `hide`, `get`, `where`, `exclude`, `sort`, `status`, `summary`, `depth`, `recursive`, `transpose`, `vertical`, `wide`, `limit`).
- [ ] `spec-cli-catalog-and-pipe-gates` - Stage 1 prerequisite defining `commandtest.CheckCommandPayloadContract` / `AssertCommandPayloadContract` → Decision: Stage 2 appends `| transpose` to Stage 1's renderer matrix.
- [ ] `ai/patterns/cli-command.md` - registration patterns for pipe filters, aliases, shapes, and column orders → Constraint: keep registration pure data in `init()`.

## Current Behavior

1. **Pipe catalog (`internal/component/command/pipe_catalog.go`):** Holds 17 operators: `display`, `fill`, `match`, `count`, `first`, `last`, `resolve`, `origin` (`ClassData`, `rowShapes` or `ShapeTab`), `json`, `ndjson`, `table`, `text`, `yaml`, `raw`, `no-more`, `save` (`ClassGlobal`, `allShapes`), and `log` (`ClassStream`, `allShapes`). There is no `select`, `hide`, `get`, `where`, `exclude`, `sort`, `status`, `summary`, `depth`, `recursive`, `transpose`, `vertical`, or `wide`.
2. **Column modifiers (`pipe_columns.go`, `pipe_records.go`):** `| display <fields...>` (`pipeDisplay`, `RepeatCompose`) keeps only named columns (and narrows repeated `| display` via `narrowDisplay`, working on single records via `selectRecord` when called through aliases like `show bgp | summary` or `show bgp | peers`). There is no `| hide <fields...>` exclusion operator and no `| sort <field> [desc]` row sorter.
3. **Multi-list refusal (`pipe.go` `rowOperatorRefusal`):** When a row operator runs on a document carrying multiple lists, it refuses with `"no pipe operator selects one of these lists, but after '| text' <op> acts on the rendered lines instead"` and fix `"| text | <op>"` instead of suggesting `| get <list-key> | <op>`.
4. **Nested rendering (`pipe_table.go`, `render_records.go`):** `tableStyle.renderRecord`, `renderList`, and `renderMapOfMaps` recurse without a depth cap and without a terminal width, and `RenderRecords` builds its own `tableStyleForCommand(command)` without terminal width or depth/orientation overrides. Wide tables overflow the terminal horizontally and wrap arbitrarily; nested maps/arrays inside table cells print raw compact JSON or unbounded nested sub-tables.
5. **Terminal width:** Interactive CLI (`internal/component/cli/model.go`) tracks `m.width` from `tea.WindowSizeMsg`, SSH sessions (`internal/component/ssh/ssh.go`) receive `pty.Window.Width` on PTY sessions, and `sshclient` / `cmd/ze/ze_core_pipe.go` / `local_data.go` run against local stdout, but none of those call sites passes terminal width into `ProcessPipesDefaultFormat*`, `RenderRecords`, or `ApplyPipes`.
6. **Aliases colliding with `summary`:** `show bgp` / `show bgp family` (`internal/component/bgp/plugins/cmd/peer/peer.go` `registerAliases`) register `summary` (`display` over 12 router/table aggregate fields plus the 19 compact per-peer columns and `peers`) and `peers` (`display peers`) via `RegisterAliases`; `show bgp rpki` (`internal/component/bgp/plugins/rpki/rpki.go` `pipeDecls`) registers `summary` (`display` over the 7 scalar `summaryFieldNames`, omitting `cache-servers`) as a `PipeDecl` alias.
7. **Tab completion (`internal/component/command/completer.go`):** `completePipeForCommand` sorts all candidate operators alphabetically in one flat list. `completePipeArg` offers declared columns only after `| display` (`completeDisplayFields`), fill modes after `| fill`, and declared keys after keyed filters like `| limit` (`completePipeKeys`).
8. **Contract helper (`internal/component/command/commandtest/commandtest.go`):** Stage 1 validates `| text`, `| table`, `| json`, and `| yaml` and leaves `| transpose` for Stage 2.

## Existing Mechanisms

| Mechanism | File | What it provides | How this spec uses or extends it |
|-----------|------|------------------|----------------------------------|
| Single pipe operator catalog | `internal/component/command/pipe_catalog.go` | Single source of truth (`pipeCatalog`) for parser (`knownPipeOps`), `overrideShape` (`overrideNone`, `overrideCount`, `overrideRowsAtMost`, `overrideRows`), validation, help, completion, and generated docs (`RenderOperatorReference`) | Rename `display` (`pipeDisplay`) to `select` (`pipeSelect`, keeping `RepeatCompose`); add `hide`, `get`, `where`, `exclude`, `sort`, `status`, `summary`, `depth`, `recursive`, `transpose`, `vertical`, `wide`; add `structuredShapes`, `overrideDocument`/`overrideStructured`, and completion `Group` metadata |
| Pipe chain scanner, parser, validator, and executor | `internal/component/command/pipe.go` | `scanChain`, `ParsePipe`, `parsePipeChain`, `parsePipeOps`, `chainPipeOps`, `ValidatePipes`, `validatePipeArgument`, `validateDeclaredShape`, `validateRepeats`, `validateDisplayNarrowing`, `hasFormatOp`, `ApplyPipes`, `applyPipesStyled`, `ProcessPipesDefaultFormatChecked`, `ProcessPipesDefaultFormatLocal`, `ProcessPipesDefaultFormatResult`, `rowOperatorRefusal`, `rowHoldsText` | Parse `where` and `sort` syntax cleanly; reset declared shape after `get`; enforce mutual exclusion for `depth`/`recursive` and orientation modifiers; add `RenderOptions` (`Width`, `MaxDepth`, `Orientation`) with backward-compatible wrappers; update `rowOperatorRefusal` to suggest `\| get <list-key> \| <op>` |
| Column selection and record narrowing | `internal/component/command/pipe_columns.go`, `pipe_records.go` | `parseDisplay`, `parseFill`, `columnsInChain`, `applyDisplaySelect`, `narrowDisplay`, `selectRecord`, dot-path lookup | Rename display helpers to `select`; add `applyHide` (preserving declared column order minus hidden keys); add `applyGet`, `applyWhere`, `applyExclude`, `applySort`, `applyStatus`, `applySummary` with shared dot-path lookup and numeric/duration comparator |
| Streamed record pipe renderer | `internal/component/command/render_records.go` | `RenderRecords`, `renderRecordsDocument` — builds its own `tableStyleForCommand(command)` and `part := partitionPipeChain(command, ops)` to render streamed / row-generator answers | Add `RenderRecordsWithOptions` (keeping `RenderRecords` as a zero-options wrapper) so streamed SSH exec answers apply `RenderOptions` (`Width`, `MaxDepth`, `Orientation`) and honor `part.renderDepth` and `part.didGet` |
| Human text and box-drawing renderer | `internal/component/command/pipe_table.go` | `ApplyTable`, `applyTableStyled`, `tableStyle`, `renderRecord`, `renderList`, `renderMapOfMaps`, `renderValue`, `displayWidth` | Add `maxDepth`, `width`, and `orientation` (`auto`, `transpose`, `vertical`, `wide`) to `tableStyle`; implement depth-limited nested summaries, horizontal width measurement via `displayWidth`, auto-transpose, banded explicit transpose, and stacked vertical fallback |
| Local-data command runner | `internal/component/command/local_data.go` | `ServeLocal`, `RenderLocalAnswer` — executes and formats local-data commands in-process | Add `ServeLocalWithOptions` and a registered stdout-width hook (`RegisterStdoutWidthFunc`, defaulting to `0`) consumed by `RenderLocalAnswer` so `cli/client` and `cmd/ze` supply live TTY width without `command` importing `golang.org/x/term` |
| Declared pipe filter registry and partitioner | `internal/component/command/pipe_filter.go`, `pipe_partition.go`, `pipe_operations.go` | `RegisterPipeFilters`, `partitionPipeChain`, `CheckOverrideAnswer`, `HasPipeOperation`, `PipeKeyValues`, `PipeOperations` | Add pure helpers `PipeDepth(ops)` and `PipeGetPaths(ops)`; capture `renderDepth` and `didGet` on `pipePartition` before stripping declared overrides; teach `CheckOverrideAnswer` `overrideDocument` and `overrideStructured` |
| Pipe alias registry | `internal/component/command/alias.go` | `RegisterAliases`, `checkAlias` (prevents collision with `knownPipeOps`) | Keep collision rule unchanged; migrate `show bgp`/`show bgp family` `summary` (aggregates + compact `peers` table) and `show bgp rpki` `summary` (7 scalar counters, omitting `cache-servers`) from `Alias` to declared `summary` overrides; update `show bgp` `peers` alias expansion to `select peers` |
| Command/pipe Tab completer | `internal/component/command/completer.go`, `internal/component/cli/completer_command.go` | `TreeCompleter.Complete`, `completePipeForCommand`, `completePipeArg`, `completePipeKeys`, `completeDisplayFields`, `Suggestion` -> `cli.Completion` bridge | Add `Group` tag to `Suggestion`/`Completion`; sort `completePipeForCommand` into the 4 functional groups; extend `completePipeArg` to offer declared fields after `select`, `hide`, `get`, `where`, `sort`, `limit`, operators after `where <field>`, and `desc`/`asc` after `sort <field>` |
| Interactive CLI and SSH client | `internal/component/cli/model.go`, `model_mode.go`, `client/main.go`, `sshclient/terminal.go`, `sshclient/client.go`, `sshclient/answer.go` | Tracks `m.width` (`tea.WindowSizeMsg`), calls `ServeLocal`, declares SSH session env keys (`EnvConfigName`, `EnvCLIMode`, `EnvCLIRender`, `EnvAnswerFrame`), runs `ExecCommand` / `ExecCommandStream` with `session.Setenv`, computes `--format` names (`formatOperatorNames`) | Pass `m.width` into `ProcessPipesDefaultFormat*WithOptions`; fix `formatOperatorNames()` to use `op.Renders()`; add `EnvCLIWidth` (`ZE_CLI_WIDTH`) in `sshclient/terminal.go` and send it via `session.Setenv` in `sshclient/answer.go` (`ExecCommandStream`) and `sshclient/client.go` (`execCommandContext` / `ExecCommand`) only when stdout is a TTY; pass local TTY width to `ServeLocalWithOptions` and `RegisterStdoutWidthFunc` |
| SSH exec and session environment | `internal/component/ssh/ssh.go`, `session.go`, `answer.go` | Reads `sess.Pty()`, validates SSH session env keys (`parseSessionRequest`, `parseSessionEnvFlag`, `clientPresents`, `execAnswerFramed`, `execStreamRendering`), renders whole-document (`writeExecAnswer`) and streamed row-generator (`writeExecRecords` -> `command.RenderRecords`) answers | Add `execCLIWidth(environ, route)` in `session.go` (validating `ZE_CLI_WIDTH` in `1..10000`, refusing duplicates/invalid values on both `routeSSHExec` and `routeInteractiveSSH` in `parseSessionRequest`); prefer `pty.Window.Width` when a PTY is attached; pass `RenderOptions{Width: width}` into BOTH `ProcessPipesDefaultFormatCheckedWithOptions` and `writeExecRecords` -> `command.RenderRecordsWithOptions` |
| Plugin server command dispatch | `internal/component/plugin/server/command.go`, `startup.go` | Passes `pipePartition.declared` into `ValidatedArgs.PipeOperations()` and `rpc.ExecuteCommandInput.Pipe`; validates Stage 1 `PipeDecl` | Forward `pipePartition.renderDepth` / `didGet` into answer rendering; keep Stage 1 `PipeDecl` validation accepting `get`, `depth`, `recursive`, `status`, `summary` overrides with zero wire/YANG changes |
| Standalone `ze pipe` command | `cmd/ze/ze_core_pipe.go` | Applies pipes offline to stdin JSON | Read stdout TTY width via `golang.org/x/term.GetSize` when stdout is a TTY and pass into `ApplyPipesWithOptions`; update `pipeUsage` example from `display` to `select` |
| Payload contract test helper | `internal/component/command/commandtest/commandtest.go` | Stage 1 `CheckCommandPayloadContract` / `AssertCommandPayloadContract` | Append `\| transpose` to the verified human renderer list once `transpose` is registered |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-------|
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command`, `internal/component/cli`, `internal/component/ssh`, `internal/component/plugin/server`, `internal/component/bgp/plugins/cmd/peer`, `cmd/ze` | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included" | agrees | Every new operator (`select`, `hide`, `get`, `where`, `exclude`, `sort`, `status`, `summary`, `depth`, `recursive`, `transpose`, `vertical`, `wide`) is a pipe operator after the command path, never a new subcommand or flag |
| `docs/architecture/api/commands.md` | Design decisions | same | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it, or deliver it somewhere, such as to a file, and it never changes what the command does. Every pipe operation has a generic implementation that works on any answer. A command may replace the generic implementation of any operation that works on its data with its own, provided its answer has the same data format as the generic's. The output format, paging, `save` and `log` only shape or deliver the answer, so a command never replaces them" | agrees | Every new `ClassData` operator (`select`, `hide`, `get`, `where`, `exclude`, `sort`, `status`, `summary`, `depth`, `recursive`) provides a generic implementation and declares its override contract; orientation operators (`transpose`, `vertical`, `wide`) are non-overridable `ClassGlobal` presentation operators |
| `docs/architecture/api/commands.md` | Design decisions | same | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | Touches no graceful-restart marker storage or restart flow |
| `docs/architecture/api/commands.md` | Design decisions | same | "In `\| text` and `\| table` output, a record holding scalar keys beside a nested list renders its scalar key-value block above and each nested list full-width below under its key heading, and a list holding a single object renders vertically as key-value rows instead of horizontal columns; structured formats (`\| json`, `\| yaml`, `\| ndjson`, `\| raw`) keep their data shape unchanged" | agrees | Preserves scalar-block-above-nested-list layout at default depth `2` for a single record, preserves vertical key-value layout for single-object lists, and leaves `json`/`yaml`/`ndjson`/`raw` unchanged |
| `docs/architecture/api/commands.md` | Design decisions | same | "BGP peer `capabilities` and `statistics` views are declared command-owned pipe operations (`\| capabilities` and `\| statistics`) on `show bgp`, `show bgp family`, and `show bgp peer <sel> detail`" | agrees | Preserves declared `capabilities` and `statistics` command-owned pipes and `RegisterChildBoundary` scoping |
| `docs/architecture/api/commands.md` | Design decisions | same | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`; no `request interface` command" | agrees | Adds no `request interface` command |
| `docs/architecture/api/commands.md` | Design decisions | same | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay: they change the machine's state directly, in place of the Unix commands." | agrees | Touches no `ze interface` shell commands |
| `docs/architecture/api/commands.md` | Design decisions | same | "Each operational subject owns one rich, logically nested data tree. Its bare default prints what an operator needs with no pipe. Default rendering stops at a bounded depth and summarizes deeper objects or tables, and heavy collections evaluate lazily on the server. `\| depth <n>` and `\| recursive` expand deeper, and `\| get <field>` (plus short command aliases) re-roots a nested branch to depth `0`." | agrees | Directly implements bounded default depth summaries, `\| depth <n>`, `\| recursive`, `\| get <field[.sub]>`, and server-side lazy propagation |
| `docs/architecture/api/commands.md` | Design decisions | same | "`\| status` and `\| summary` are standard pipe commands across subjects. Server-side indexed narrowing uses `\| limit <key> <value>`. Generic row filtering and shaping follow a simpler Nushell-inspired set: `\| where <field> <op> <value>` (accepting `=` and `==`, plus `!=`, `~`, `>`, `<`, `>=`, `<=`), `\| exclude <text>`, `\| sort <field> [desc]`, `\| select <fields...>` (replacing `\| display`), and `\| hide <fields...>`." | agrees | Directly implements every named operator, exact `where` operator set, `select` replacing `display` outright, and `status`/`summary` as standard catalog operators |
| `docs/architecture/api/commands.md` | Design decisions | same | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally. Ze uses horizontal columns when they fit and switches to transposed layout (items across the top, fields down the left) or stacked vertical blocks when columns overflow. Explicit `\| transpose`, `\| vertical`, and `\| wide` override auto-fit. Structured formats (`\| json`, `\| yaml`, `\| ndjson`, `\| raw`) never change shape with screen width." | agrees | Directly implements horizontal auto-fit, auto-transpose, stacked vertical fallback, explicit `transpose`/`vertical`/`wide`, and invariance of structured formats |
| `docs/architecture/api/commands.md` | Design decisions | same | "`\| resolve` and `\| origin` decoration shape on identity-keyed maps: Keep the raw IP address as the map key and inject `<key>-name` / `<key>-origin` inside each row object." | agrees | Preserves `resolve` and `origin` map-key decoration unchanged |
| `docs/architecture/api/commands.md` | Design decisions | same | "`peer` vs `address` field names across all five `show bgp` peer-row commands: Carry both fields with distinct meanings" | agrees | Preserves both `peer` and `address` fields on all five commands |
| `docs/architecture/api/commands.md` | Design decisions | same | "Uniform route payload shape and pipe lookup: Nest `show bgp rib` path attributes under `attributes` to match `show bgp rib best` uniformly (separating route metadata from BGP path attributes on both commands), and teach pipe operators (`display`, `where`, `resolve`, `origin`) nested attribute lookup." | agrees | Preserves `attributes` nesting and uses shared nested dot-path lookup across `select` (replacing `display` per the 2026-12-07 decision above), `hide`, `get`, `where`, `sort`, `resolve`, and `origin` |
| `docs/architecture/cli/output-and-pipes.md` | The pipe language: Nushell, but simpler | `internal/component/command` | "Ze's pipe pipeline carries structured records, inspired by Nushell, but omits programming syntax (`$it`, closures, or sigils) so network operators learn the whole language in minutes." | agrees | Implements the full Nushell-inspired operator set (`select` replacing `display` outright, `hide`, `get`, `where` with 8 ops and zero `$it`/closures, `exclude`, `sort`, `status`, `summary`, `depth`, `recursive`, `transpose`, `vertical`, `wide`) inside `pipeCatalog` |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/command`, `internal/component/cli`, `internal/component/plugin/server` | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter" | agrees | Touches no engine operation declarations or bus-filter authorization |
| `docs/architecture/api/process-protocol.md` | Design decisions | same | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every subscribed network event losslessly" | agrees | Touches no event delivery queues |
| `docs/architecture/api/process-protocol.md` | Design decisions | same | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails, and ze starts without it under `doctor-plugin-stopped`" | agrees | Touches no optional plugin startup policy |
| `docs/architecture/api/process-protocol.md` | Design decisions | same | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints one internal, non-wire boolean grant (`AllowsASSetOrigination`)" | agrees | Touches no ExaBGP `AS_SET` grant |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/command`, `internal/component/cli`, `internal/component/ssh`, `internal/component/plugin/server` | "When `\| implied` modifies an existing config line (such as inserting automatic members into a `filters [ ... ];` list), it keeps the line intact and places an inline `# implied: ...` comment on the same line" | agrees | Touches no config-mode `\| implied` comment rendering |
| `docs/architecture/api/architecture.md` | Design decisions | same | "Everything on the bus is a participant named by its configuration path." | agrees | Touches no bus participant naming or registration |
| `docs/architecture/api/architecture.md` | Design decisions | same | "A `send > to` list written on a participant replaces the destinations its messages have by registration; it never adds to them." | agrees | Touches no bus `send > to` compilation |
| `docs/architecture/api/architecture.md` | Design decisions | same | "A `receive > from` list limits who may address a participant. Absent means everybody; present and empty means nobody" | agrees | Touches no bus `receive > from` compilation |
| `docs/architecture/api/architecture.md` | Design decisions | same | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant" | agrees | Touches no bus allow-lists |
| `docs/architecture/api/architecture.md` | Design decisions | same | "What is written on the participant and what is written in the `bus` section compile into one filter per participant." | agrees | Touches no bus filter compilation |
| `docs/architecture/api/architecture.md` | Design decisions | same | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner." | agrees | Touches no bus arbitration |
| `docs/architecture/api/architecture.md` | Design decisions | same | "One display shows every registered default beside what the operator wrote, the defaults a written list replaced, and the line that produced each effective entry" | agrees | Touches no bus effective-filter display |
| `docs/architecture/api/architecture.md` | Design decisions | same | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only, while continuing to require TLS on all non-loopback listeners." | agrees | Touches no gNMI listener transport policy |
| `docs/architecture/api/architecture.md` | Design decisions | same | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer." | agrees | Touches no bus RIB route distribution settings |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/command`, `internal/component/cli`, `internal/component/plugin/server` | "we should use/store the hash of the yang we pre-compiled and check against it to prevent to use changed yang cache" | agrees | Touches no YANG pre-compiled cache or hash check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "A fresh download generates the built-in YANG cache on its first build. Git tracks the source and generator." | agrees | Touches no YANG cache generation |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "The interactive CLI and config editor follow shell key conventions: Ctrl+C cancels active overlays or confirmation prompts and clears the input line without quitting" | agrees | Preserves all interactive CLI Ctrl+C and Ctrl+D key conventions |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration." | agrees | Adds no YANG client configuration nodes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Touches no BFD YANG modules |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes: Standardize all BFD clients on the BGP form `bfd { profile <name>; }`" | agrees | Touches no BFD client configuration grammar |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/command`, `internal/component/bgp/plugins/cmd/peer` | "An operational command token position after a shared prefix accepts fixed keywords or operator-supplied values. BGP family selection uses `show bgp family <afi> <safi>`. Both `show bgp` and `show bgp family <afi> <safi>` expose `\| summary`." | agrees | Preserves `show bgp family <afi> <safi>` and keeps `\| summary` exposed on both `show bgp` and `show bgp family <afi> <safi>` as declared `summary` overrides returning the same summary answer |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | same | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`." | agrees | Touches no EPE or LS-export configuration paths |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/command`, `internal/component/plugin/server`, `internal/component/bgp/plugins/cmd/peer` | "A peer with `rib from disable` answers a route refresh the way ExaBGP does" | agrees | Touches no ExaBGP route-refresh path |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Touches no ExaBGP API 4 neighbor inspection |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper; the bridge config section and the internal bridge mode do not exist" | agrees | Touches no ExaBGP endpoint model |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same | "The routes of a migrated ExaBGP script skip the RIB, and the switch is on the bus, never on the BGP peer." | agrees | Touches no ExaBGP migration or RIB switch |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5 `ready`" | agrees | Touches no ExaBGP UPDATE wire format |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/command`, `internal/component/cli`, `internal/component/plugin/server`, `cmd/ze`, `internal/le/site/terminaldemo` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | Touches no VPP or kernel data-plane validation |
| `docs/architecture/core-design.md` | Design decisions | same | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Touches no data-plane mismatch validation |
| `docs/architecture/core-design.md` | Design decisions | same | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Touches no VPP firewall verification |
| `docs/architecture/core-design.md` | Design decisions | same | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | Touches no data-plane selectors |
| `docs/architecture/core-design.md` | Design decisions | same | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration" | agrees | Touches no BGP next-hop rewriting |
| `docs/architecture/core-design.md` | Design decisions | same | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | Touches no BGP export policy chains |
| `docs/architecture/core-design.md` | Design decisions | same | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | Touches no BGP built-in next-hop chain steps |
| `docs/architecture/core-design.md` | Design decisions | same | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | Touches no export-chain next-hop folding |
| `docs/architecture/core-design.md` | Design decisions | same | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Touches no policy statement next-hop handling |
| `docs/architecture/core-design.md` | Design decisions | same | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | Touches no forwarded vs originated next-hop rules |
| `docs/architecture/core-design.md` | Design decisions | same | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam" | agrees | Touches no implied-filter seam |
| `docs/architecture/core-design.md` | Design decisions | same | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Touches no daemon startup error-handling policy |
| `docs/architecture/core-design.md` | Design decisions | same | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | Touches no start-time VPP mismatch handling |
| `docs/architecture/core-design.md` | Design decisions | same | "The two rows of 2026-11-26 above hold for the additional services only. The essential services" | agrees | Touches no essential-service boot gating |
| `docs/architecture/core-design.md` | Design decisions | same | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Touches no mandatory-plugin management-plane fallback |
| `docs/architecture/core-design.md` | Design decisions | same | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | Touches no BGP reactor locking |
| `docs/architecture/core-design.md` | Design decisions | same | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | Touches no BGP peer startup diagnostics |
| `docs/architecture/core-design.md` | Design decisions | same | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Touches no BGP peer commit retry |
| `docs/architecture/core-design.md` | Design decisions | same | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Touches no firewall address schema |
| `docs/architecture/core-design.md` | Design decisions | same | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | Touches no MPLS or `sysrib` paths |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/command` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Touches no Docker interop capability gating |
| `docs/architecture/testing/interop.md` | Design decisions | same | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | Touches no ExaBGP 4.2 interop comparison |
| `docs/architecture/testing/interop.md` | Design decisions | same | "Repair the scoped VPN helper startup race in spec #4." | agrees | Touches no VPN interop helper |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/command`, `internal/component/cli`, `internal/component/ssh` | "No default: refuse to start Looking Glass unless auth-mode (open, token, or user) is explicitly configured." | agrees | Touches no Looking Glass startup or auth |
| `docs/architecture/web-interface.md` | Design decisions | same | "Login form + session cookie (matching the web UI), plus header auth for scripts/programs." | agrees | Touches no web or Looking Glass login flow |
| `docs/architecture/web-interface.md` | Design decisions | same | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | Touches no Looking Glass JSON API auth |
| `docs/architecture/web-interface.md` | Design decisions | same | "Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | Touches no Looking Glass RBAC dispatch |
| `docs/architecture/web-interface.md` | Design decisions | same | "A browser that presents no credential to the web UI, or to a looking glass in `user` mode, is sent to the login page" | agrees | Touches no browser login redirects |
| `docs/architecture/web-interface.md` | Design decisions | same | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | Touches no authentication `secret` naming |
| `docs/architecture/web-interface.md` | Design decisions | same | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | Touches no Looking Glass TLS/auth policy |
| `docs/architecture/web-interface.md` | Design decisions | same | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Touches no RFC 8522 API transport |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `internal/component/command`, `cmd/ze` | "An install of Ze that is not a package lives under /usr/local" | agrees | Touches no install layout or launcher scripts |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "The launcher runs the latest installed version, unless an environment variable set in the shell that runs it names another" | agrees | Touches no version selection logic |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "The systemd unit that ze install systemd writes runs the launcher." | agrees | Touches no systemd unit generation |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "Old versions are kept: installing a version removes no other." | agrees | Touches no version install/uninstall lifecycle |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "The version commands take the spelling the CLI grammar requires" | agrees | Preserves grammar enforcement across version commands |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "There is no install.sh. The Linux tarball holds its files under the paths where they are installed" | agrees | Touches no release tarball or installer scripts |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "Ze does not require root to run. It runs as the ze user" | agrees | Touches no privilege or runtime user model |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "A first-release version directory holds ze alone: the VPP folder beside ze" | agrees | Touches no release packaging or VPP layout |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "On vendor Linux kernels, the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | Touches no systemd service unit generation |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/command`, `internal/component/cli` | "The short form at the edge of the tree is a screen display only." | agrees | Touches no configuration block printer or parser |
| `docs/architecture/config/syntax.md` | Design decisions | same | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | Touches no grouped-list configuration printer |
| `docs/architecture/config/syntax.md` | Design decisions | same | "A validation hint whose line is the line that opens a context" | agrees | Touches no config editor validation-hint view |
| `docs/architecture/config/syntax.md` | Design decisions | same | "A deactivated list entry never shares its key with another entry of the same list." | agrees | Touches no config deactivation or list-key rules |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/plugin/server`, `cmd/ze` | "Configuration restore uses the active saved filter records in an existing backup." | agrees | Touches no configuration restore |
| `docs/architecture/storage-backends.md` | Design decisions | same | "During a live configuration restore, stage the selected configuration with its filter inputs." | agrees | Touches no live restore staging |
| `docs/architecture/storage-backends.md` | Design decisions | same | "Keep the BGP graceful-restart marker beside the database" | agrees | Touches no graceful-restart marker storage |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/plugin/server`, `internal/component/bgp/plugins/cmd/peer`, `cmd/ze` | "A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener at that reload" | agrees | Touches no managed listener TLS reload |
| `docs/architecture/fleet-config.md` | Design decisions | same | "Thomas chose “Allow first provisioning and later edits from the device’s web Config tab”." | agrees | Touches no fleet web config provisioning |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/plugin/server`, `cmd/ze` | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | Touches no offline config-parse external plugin query flow |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/plugin/server` | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block." | agrees | Touches no BGP RIB connected dependency |
| `docs/architecture/meta/role.md` | Design decisions | `internal/component/plugin/server` | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | Touches no BGP OTC attribute handling |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/plugin/server`, `internal/component/bgp/plugins/rpki` | "The RIB owes no order between different prefixes it sends together" | agrees | Touches no RIB output prefix ordering |
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "`ze init` claims every discovered device by default, including the ones another program owns." | agrees | Touches no `ze init` device discovery |
| `docs/features/interfaces.md` | Design decisions | same | "`ze init --confirm` takes only an explicit answer: `yes`, `y`, `no` or `n`." | agrees | Touches no `ze init --confirm` prompting |
| `docs/features/interfaces.md` | Design decisions | same | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`" | agrees | Adds no `request interface` mutation command or RPC |
| `docs/architecture/fleet-alarms.md` | Design decisions | `internal/component/plugin/server` | "For a declared device that has never connected, Thomas chose “After the configured offline grace period from declaration”." | agrees | Touches no fleet alarm grace timers |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/plugin/server` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | Touches no Looking Glass HTTP/HTTPS listeners |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | same | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | Touches no TLS material precedence |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | same | "A certificate that cannot be presented never stops ze from starting." | agrees | Touches no TLS startup failure behavior |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | same | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener the operator configures" | agrees | Touches no RFC 8522 API listener rules |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/plugin/server` | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | Touches no BGP route refusal accounting |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `cmd/ze` | "Every Ze installer (the ISO, PXE and ONIE installers), run on a disk that already holds a finished Ze install, updates it" | agrees | Touches no installer or disk partitioning |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | same | "The ext4 format of the persistent partition carries metadata checksums (`metadata_csum`)" | agrees | Touches no ext4 formatting or persistent partition checks |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | same | "Every Ze installer (the ISO, PXE and ONIE installers) installs the A/B layout" | agrees | Touches no installer disk layout |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | same | "An installer never reformats the persistent partition without telling the operator first." | agrees | Touches no installer reformat prompts |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze` | "The proposed alarm defaults apply together. A missing relay grant stays visible while the device is offline." | agrees | Touches no fleet alarm defaults |
| `docs/architecture/fleet-interface.md` | Design decisions | same | "Thomas chose the following rule for Resource high at reconnect." | agrees | Touches no fleet resource-high alarm behavior |
| `docs/architecture/fleet-interface.md` | Design decisions | same | "When a critical alarm becomes visible again after its cause clears, show its toast" | agrees | Touches no fleet alarm UI toasts |
| `docs/architecture/fleet-interface.md` | Design decisions | same | "For Force complete on a staged rollout, Thomas chose “Leave unstarted devices on their prior version”." | agrees | Touches no fleet rollout execution |
| `docs/architecture/fleet-interface.md` | Design decisions | same | "Thomas chose “Add the device Alarms tab”." | agrees | Touches no fleet UI tabs |
| `docs/architecture/fleet-interface.md` | Design decisions | same | "Do not build the fleet interface in ze by default; build it in zem (and zem-demo)" | agrees | Touches no `ze_fleet_ui` build tag or fleet UI linking |
| `docs/architecture/third-party-credits.md` | Design decisions | `cmd/ze` | "Credit what ships: Go's own library, the third-party Go modules linked into a shipped `ze`" | agrees | Adds no third-party dependencies or credits (`golang.org/x/term` is already in `go.mod`) |
| `docs/architecture/third-party-credits.md` | Design decisions | same | "Each credit carries name, version, licence, copyright holder and the why sentence" | agrees | Touches no credits metadata |
| `docs/architecture/third-party-credits.md` | Design decisions | same | "The curated list stays `website/data/dependencies.json`, and the binary carries a generated copy" | agrees | Touches no dependencies list |
| `docs/architecture/third-party-credits.md` | Design decisions | same | "The appliance image's own contents are a spec of their own" | agrees | Touches no appliance credits |
| `docs/architecture/third-party-credits.md` | Design decisions | same | "The router's web interface gets no dedicated page; it reaches the daemon form of the command" | agrees | Touches no web routes |
| `docs/architecture/third-party-credits.md` | Design decisions | same | "The commands are spelled `ze thanks` and `ze thanks licence`" | agrees | Preserves `ze thanks` spelling |
| `docs/architecture/third-party-credits.md` | Design decisions | same | "The traffic-usage plugin is Ze's own code: it is not a third-party work" | agrees | Touches no traffic-usage credits |
| `docs/architecture/third-party-credits.md` | Design decisions | same | "The root certificate data inside `golang.org/x/crypto/x509roots/fallback` is credited under that Go module only" | agrees | Touches no root-cert credits |
| `docs/architecture/third-party-credits.md` | Design decisions | same | "Where upstream does not state all of a licence, the credit states only what is known" | agrees | Touches no licence metadata |
| `docs/architecture/third-party-credits.md` | Design decisions | same | "What the licence is matters more than who holds the copyright; the holder is still shown" | agrees | Touches no copyright display |
| `docs/architecture/third-party-credits.md` | Design decisions | same | "`NOTICE` carries no per-work attribution" | agrees | Touches no `NOTICE` file |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
1. **Interactive CLI (`internal/component/cli`):** Operator types an operational command with a pipe chain in `model.go` / `model_mode.go`, which holds live viewport width `m.width` from `tea.WindowSizeMsg`.
2. **SSH exec and `ze cli -c` (`internal/component/ssh`, `internal/component/cli/sshclient`):** Operator runs `ssh <host> '<cmd> | ...'` (with or without a PTY) or `ze cli -c '<cmd> | ...'`. `sshclient.ExecCommandStream` (`sshclient/answer.go`) and `sshclient.ExecCommand` / `execCommandContext` (`sshclient/client.go`) attach `EnvCLIWidth` (`ZE_CLI_WIDTH`, declared in `sshclient/terminal.go`) via `session.Setenv` when stdout is a TTY; the SSH server (`ssh/ssh.go`, `ssh/session.go`) validates `ZE_CLI_WIDTH` via `execCLIWidth`, prefers `pty.Window.Width` when a PTY is active, and passes `RenderOptions{Width: width}` into BOTH `ProcessPipesDefaultFormatCheckedWithOptions` (whole-document answers via `writeExecAnswer`) and `writeExecRecords` -> `command.RenderRecordsWithOptions` (streamed / row-generator answers).
3. **Local commands and `ze pipe` (`internal/component/command/local_data.go`, `internal/component/cli/client`, `cmd/ze/ze_core_pipe.go`):** `cli/client` and `cmd/ze` read `golang.org/x/term.GetSize` when stdout is a TTY (leaving `Width = 0` when stdout is redirected or non-TTY), forwarding width into `command.ServeLocalWithOptions`, `command.RegisterStdoutWidthFunc` (read by `command.RenderLocalAnswer`), and offline `ze pipe` (`ApplyPipesWithOptions`).
4. **Tab completion (`internal/component/command/completer.go`):** Interactive CLI, SSH, and web `/cli/complete` query `TreeCompleter.Complete` after `|` and after pipe operator names.

### Transformation Path
1. **Scan and parse (`pipe.go`, `pipe_catalog.go`):** `scanChain` tokenizes the pipe suffix respecting quotes. `expandAliases` expands registered aliases in one pass. `chainPipeOps` looks up each operator in `knownPipeOps` (derived from `pipeCatalog`) and `validatePipeArgument` validates operator-specific arguments:
   - `select <fields...>` (`pipeSelect`, `ArgFields`, `RepeatCompose`, narrowing repeated `| select` via `narrowDisplay` / `narrowSelect` just as `| display` does) and `hide <fields...>` (`pipeHide`, `ArgFields`, `RepeatCompose`).
   - `get <field[.sub]>` (`pipeGet`, `ArgText`, `RepeatCompose`, rejecting empty path segments such as `.a`, `a.`, or `a..b`, capped at 32 segments).
   - `where <field> <op> <value>` (`pipeWhere`, `ArgText`, `RepeatCompose`): accepts 3 tokens (`<field> <op> <value>`) or compact single token `<field><op><value>` when unambiguous; operator must be one of `=`, `==`, `!=`, `~`, `>`, `<`, `>=`, `<=`; refuses `$it`, closure syntax, missing operands, or extra trailing tokens.
   - `exclude <text>` (`pipeExclude`, `ArgText`, `RepeatCompose`).
   - `sort <field> [desc|asc]` (`pipeSort`, `ArgText`, `RepeatRefuse`): accepts 1 token `<field>` or 2 tokens `<field> asc|desc`; refuses unknown direction words or extra tokens.
   - `status` and `summary` (`pipeStatus`, `pipeSummary`, `ArgNone`, `RepeatRefuse`, `structuredShapes`, `overrideDocument`).
   - `depth <n>` (`pipeDepth`, `ArgCount`, bounded `1..64`, `RepeatRefuse`, `structuredShapes`, `overrideStructured`) and `recursive` (`pipeRecursive`, `ArgNone`, `RepeatIdempotent`, `structuredShapes`, `overrideStructured`); `validateRepeats` refuses combining `depth` and `recursive` in the same chain.
   - `transpose`, `vertical`, `wide` (`pipeTranspose`, `pipeVertical`, `pipeWide`, `ClassGlobal`, `ArgNone`, `RepeatRefuse`, `Presentation: true`); `validateRepeats` refuses combining two orientation modifiers in the same chain.
2. **Partition for server-side lazy evaluation (`pipe_partition.go`, `plugin/server/command.go`):**
   - `partitionPipeChain` inspects the full parsed chain BEFORE removing declared operations and records:
     - `renderDepth` (`depthDefault`, explicit `depth N`, or `depthRecursive`) so the renderer honors requested depth even when the command overrides `depth` or `recursive`.
     - `didGet` (`true` if a declared `get` ran on the server) so `validateDeclaredShape` does not reject downstream row operators against the parent command's `ShapeDoc`.
   - Declared operations (`limit`, `capabilities`, `statistics`, `summary`, `status`, `get`, `depth`, `recursive` when declared by the command via `RegisterPipeFilters` or Stage 1 `sdk.PipeDecl`) are placed in `pipePartition.declared` and delivered to the handler via `ValidatedArgs.PipeOperations()` / `rpc.ExecuteCommandInput.Pipe`.
   - Handlers call `command.PipeDepth(ops)` and `command.PipeGetPaths(ops)` alongside `command.HasPipeOperation(ops, ...)` and `command.PipeKeyValues(ops, ...)` to materialize only the requested branch or depth lazily.
3. **Validate remaining generic chain (`pipe.go`):**
   - `validateDeclaredShape` checks every remaining generic `ClassData` operator against the command's declared `AnswerShape` UNLESS `didGet` is true OR an earlier generic `| get` already appeared in the chain (which clears the declared shape to dynamic). `ShapeBlob` always refuses every `ClassData` operator.
4. **Execute generic data transforms (`pipe.go`, `pipe_columns.go`, `pipe_records.go`):**
   - `| get <field[.sub]>`: traverses dot-separated object keys (and integer array index if a segment targets a list) on the JSON document, unwraps the matched value, and re-roots it at depth `0`. Missing path returns a clear structured refusal naming available keys at the failed segment.
   - `| where <field> <op> <value>`: evaluates each row using shared nested dot-path lookup (`lookupFieldValue`, supporting direct keys, dot paths like `attributes.local-pref`, and route `attributes` fallback). `=` and `==` test equality (numeric-aware when both sides parse as numbers, duration-aware when both parse as durations, else exact case-sensitive string equality matching Go/JSON scalars); `!=` is its negation; `~` performs case-insensitive RE2 regex match (`regexp.Compile` with a 256-byte pattern cap and clear refusal on invalid syntax, handling both plain substrings and regex patterns in guaranteed linear time); `>`, `<`, `>=`, `<=` compare parsed numbers (`int64`/`uint64`/`float64` preserving 64-bit integer precision via `json.Number`) or parsed durations (Go `time.ParseDuration` plus day/week suffixes like `2d3h` matching Ze uptime strings), falling back to lexicographical string comparison when neither numeric nor duration applies, and treating missing/null fields as non-matching.
   - `| exclude <text>`: keeps every row for which `rowHoldsText` is false (exact negation of `| match <text>`).
   - `| sort <field> [desc|asc]`: performs stable sort (`slices.SortStableFunc`) over rows using the same nested dot-path lookup and numeric/duration/string comparator, placing rows missing the field consistently at the end in both ascending and descending order.
   - `| select <fields...>`: keeps named fields in requested order on both row lists and single records (exact replacement for `| display`).
   - `| hide <fields...>`: drops named fields while preserving remaining keys in declared column order (`ColumnOrder` then natural/sorted fallback) on both row lists and single records; hiding a field absent from a row is a no-op on that row.
   - `| status`: generic fallback extracts status/health scalar fields from a `ShapeDoc` (falling back to all top-level scalars if none match the status-key set), or on row lists produces a flat status object carrying `count` and state/boolean value counts; overridden commands return their own flat status document directly.
   - `| summary`: generic fallback keeps top-level scalar fields of a `ShapeDoc` (omitting nested collections) or returns `{"count": N}` on bare row lists; overridden commands return their own declared summary document (`show bgp` and `show bgp family` keep their 12 router/table aggregate fields plus compact 19-column `peers` table; `show bgp rpki` emits its 7 scalar `summaryFieldNames` and skips serializing `cache-servers`).
   - `| depth <n>` and `| recursive`: update `RenderOptions.MaxDepth` (`n` or unbounded) for downstream human rendering without altering structured formats (`json`/`yaml`/`ndjson`/`raw`).
5. **Render output (`pipe_table.go`, `render_records.go`, `format.go`):**
   - Structured formats (`json`, `yaml`, `ndjson`, `raw`): ignore `Width`, `MaxDepth`, and `Orientation` completely; emit full structured data unchanged.
   - Human formats (`text`, `table`) on BOTH whole-document paths (`applyPipesWithStyle` / `applyTableStyled`) and streamed row-generator paths (`RenderRecordsWithOptions` / `renderRecordsDocument`): construct `tableStyle` with `width = opts.Width`, `maxDepth = opts.MaxDepth` (default `1` for multi-row tables, `2` for a single vertical record, honoring `part.renderDepth`), and `orientation = opts.Orientation` (`auto`, `transpose`, `vertical`, `wide`).
   - **Depth-limited nested summaries:** When a nested object or array sits at or beyond `maxDepth`, render a compact single-line summary instead of recursing:
     - Array of objects or scalars: `<N> items` (or `<N> items (<up> up, <down> down)` when rows carry a recognizable `state`/`status`/`peer-state` scalar and at most 3 distinct states, bounded to keep cells concise).
     - Nested object: `<N> fields` (or inline `k=v, k2=v2` when <= 3 short scalar keys fit within 40 characters; otherwise `<N> fields`).
     - Empty array `[]` or empty object `{}`: `0 items` / `-`.
   - **Width-aware table layout (`renderList` / `renderMapOfMaps`):**
     - Measure total rendered horizontal table width using `displayWidth` (`pipe_table.go`).
     - `orientation == wide` OR (`orientation == auto` AND (`width <= 0` OR `horizontalWidth <= width`)): render standard horizontal columns.
     - `orientation == transpose`: render transposed matrix (field names in column 0, items across columns `1..N`); if `width > 0` and all items do not fit in one horizontal band, split items into consecutive horizontal bands each fitting within `width`, separated by a blank line.
     - `orientation == auto` AND `width > 0` AND `horizontalWidth > width`: measure transposed width for all items across the top (one band). If transposed fits within `width` (and `len(rows) >= 2`), render transposed; otherwise fall back to stacked vertical key-value blocks (one block per item, separated by a blank line or rule).
     - `orientation == vertical`: always render stacked vertical key-value blocks (one block per item).
6. **Grouped Tab completion (`internal/component/command/completer.go`):**
   - Assign each `PipeOperator` a `Group` constant (`PipeGroupView`, `PipeGroupFilter`, `PipeGroupShape`, `PipeGroupFormat`).
   - `completePipeForCommand` orders suggestions by group:
     1. Command views and branches (`PipeSourceCommand` excluding `limit`, `PipeSourceAlias`, `PipeSourceOverride` excluding `limit`, plus generic `status`, `summary`, `get`, `depth`, `recursive`).
     2. Filters and search (`limit` when declared, plus generic `where`, `match`, `exclude`, `first`, `last`, `count`).
     3. Shaping, orientation, and delivery (`select`, `hide`, `fill`, `sort`, `resolve`, `origin`, `transpose`, `vertical`, `wide`, `no-more`, `save`, `log`).
     4. Formats (`text`, `table`, `json`, `yaml`, `ndjson`, `raw`).
   - Within each group, keep deterministic alphabetical order (command-owned/alias names first inside Group 1 before generic views, each alphabetically sorted).
   - `completePipeArg` offers:
     - Declared column/field names (`DeclaredColumnsForCommand(cmdPath)`) after `| select`, `| hide`, `| get`, `| where` (first arg), and `| sort` (first arg), skipping already-listed fields on `select` and `hide`.
     - Comparison operators (`=`, `==`, `!=`, `~`, `>`, `<`, `>=`, `<=`) as the second arg of `| where <field> `.
     - `desc` and `asc` as the second arg of `| sort <field> `.
     - Declared filter keys (`filter.Keys`) as the first arg of `| limit `.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Interactive CLI ↔ Command pipe engine | In-process call passing `RenderOptions{Width: m.width}` into `ProcessPipesDefaultFormat*WithOptions` | Yes (`TestModelPassesTerminalWidthToPipeRenderer` in `internal/component/cli/model_pipe_width_test.go`) |
| `ze cli` SSH client ↔ SSH daemon server | Optional validated SSH session env var `ZE_CLI_WIDTH` (`1..10000`, sent only when client stdout is a TTY) or SSH PTY `window-change` / `pty.Window.Width` | Yes (`TestExecClientsSendCLIWidthOnlyOnTTY` in `internal/component/cli/sshclient/cli_width_test.go`, `TestSSHExecForwardsPTYAndEnvWidthToPipeRenderer` in `internal/component/ssh/answer_width_test.go`) |
| Daemon plugin server ↔ Builtin and external plugins | Existing `rpc.ExecuteCommandInput.Pipe` (`[]rpc.PipeOperation`) carrying declared `get`, `depth`, `recursive`, `status`, `summary` overrides; zero wire schema or YANG changes | Yes (`TestServerPropagatesDeclaredZoomAndDepthToHandlerAndRenderer` in `internal/component/plugin/server/dispatch_pipe_chain_stage2_test.go`, `TestRPKISummaryOverrideOmitsCacheServers` in `internal/component/bgp/plugins/rpki/rpki_summary_override_stage2_test.go`) |
| Product registries ↔ Catalog/docs/tests | `command.PipeOperatorCatalog()` feeds `RenderOperatorReference`, `ze help command --json`, `clicatalog`, and `doc/yangcontract` automatically | Yes (`TestStage2CatalogContracts` in `internal/component/command/pipe_stage2_test.go`, `./le --name stage2 doc check all`) |

### Changed-Wire Census

**Search evidence:** Searched `internal/`, `cmd/`, `pkg/`, `test/`, `docs/`, `features/`, `website/`, `demos/`, and `.github/` via `git grep` for `pipeDisplay`, `\| display`, `"display"`, `Expansion.*display`, `display.*fill`, `PipeKindAlias`, `RegisterAliases`, `PipeDecl`, `ProcessPipes`, `ApplyPipes`, `RenderRecords`, `ServeLocal`, `RenderLocalAnswer`, `EnvCLIRender`, `EnvAnswerFrame`, `parseSessionEnvFlag`, `parseSessionRequest`, `clientPresents`, and `execAnswerFramed`. Positive controls confirmed every production caller, alias, test, fixture, browser journey, demo tape, SSH session env site, and documentation page listed below. Excluded false positives verified: config-mode `show | display active` in `internal/component/cli/secret_test.go` and `config/mask_test.go`, RFC bar `Display` JSON field in `internal/le/site/home_rfc.go` / `rfcledger.go`, heading anchor test string in `internal/le/site/markdown_test.go`, CSS check in `internal/component/web/workbench_pages_test.go`, and `vendor/`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Pipe operator keyword `display` -> `select` | writer | Production callers, aliases, help, and tests writing pipe strings: `internal/component/bgp/plugins/cmd/peer/peer.go` (`peers` alias -> `"select peers"`), `cmd/ze/ze_core_pipe.go` (`pipeUsage`), `internal/le/site/terminaldemo/validate_runtime.go` (`validateZeFSConfig`), 27 Go test/fixture files across `internal/component/command` (12), `bgp/plugins/cmd/rib` (2), `filter_irr` (1), `rpki` (1), `cli/client` (1), `managed` (3), `plugin/server` (3), `ssh` (2), `plugins/meta/cmd` (1), `le/cli/catalog` (2), `le/cli/list` (1), `le/doc/yangcontract` (2), `le/plugin/declarations` (1), `le/site/terminaldemo/testdata` (3), `internal/test/fixture` (9); 9 `.ci` tests (`test/ui/pipe-operators.ci`, `display-fill-*.ci`, `alias-summary.ci`, `alias-peers.ci`, `pipe-review-entry-contracts.ci`, `test/plugin/command-help-pipe-operations.ci`), `test/web/cli-session-format.wb`, `demos/terminal/zefs-config/demo.tape` + `transcript.txt`, and 10 doc pages (`docs/features/pipe-operators.generated.md`, `docs/architecture/api/commands.md`, `output-and-pipes.md`, `formatting.md`, `command-reference.md`, `healthcheck.md`, `rpki.md`, `plugins.md`, `plugin-development/commands.md`, `features/plugin-declared-pipe-aliases.md`) | `git grep -E 'pipeDisplay|\| display|"display"|Expansion.*display'` across `internal/`, `cmd/`, `test/`, `demos/`, `docs/`, `features/` | Rename outright to `select` across every producer, test, demo, and documentation page in the same change (pre-release, no legacy alias) |
| same | reader | Pipe parser, catalog, executor, and completer: `internal/component/command/pipe_catalog.go` (`pipeSelect`, `"select"`), `pipe.go` (`chainPipeOps`, `validatePipeArgument`, `ApplyPipesWithOptions`), `pipe_columns.go` (`parseDisplay`->`parseSelect`, `applyDisplaySelect`->`applySelect`, `narrowDisplay`->`narrowSelect`, `selectRecord`), `pipe_records.go`, `render_records.go` (`RenderRecordsWithOptions`), `pipe_table.go`, `completer.go` (`completePipeArg`, `completeDisplayFields`), `alias.go`, `pipe_partition.go`; plus external operators/scripts (pre-release breaking rename per owner ruling) | `git grep -i pipedisplay` and `git grep '"display"' internal/component/command/` | Update parser, catalog, executor, and completion to accept `select` (preserving `RepeatCompose`) and refuse legacy `display` as unknown operator |
| `summary` pipe source (`alias` -> `override`) | writer | `internal/component/bgp/plugins/cmd/peer/peer.go` (`show bgp`, `show bgp family`: 12 aggregate fields + compact 19-column `peers` table), `internal/component/bgp/plugins/rpki/rpki.go` (`show bgp rpki` `pipeDecls`: 7 scalar `summaryFieldNames`, omitting `cache-servers`), `internal/component/command/pipe_catalog.go` (`pipeSummary`) | `git grep -E 'PipeKindAlias|RegisterAliases|PipeDecl'` | Convert `show bgp`, `show bgp family`, and `show bgp rpki` `summary` from `Alias` to declared `summary` overrides returning identical JSON/text |
| same | reader | `internal/component/command/pipe_operations.go` (`PipeOperations`), `internal/le/cli/catalog/catalog_test.go` (`TestWikiCatalogReportsAPluginDeclaredAlias`), `internal/test/fixture/plugin_fixture_11_alias.go`, `test/ui/alias-summary.ci` | `git grep -E 'aliasSummary|TestWikiCatalogReportsAPluginDeclaredAlias'` | Update `plugin_fixture_11_alias.go` collision test to `peers`, keep `test/ui/alias-summary.ci` intact, and update `catalog_test.go` to verify `summary` override on `show bgp rpki` alongside plugin-declared alias delivery |
| SSH session env var `ZE_CLI_WIDTH` | writer | `internal/component/cli/sshclient/terminal.go` (`EnvCLIWidth`), `internal/component/cli/sshclient/answer.go` (`ExecCommandStream`) and `internal/component/cli/sshclient/client.go` (`execCommandContext` / `ExecCommand`), calling `session.Setenv(EnvCLIWidth, ...)` only when `term.IsTerminal(int(os.Stdout.Fd()))` is true | `git grep -E 'EnvCLIRender|EnvAnswerFrame'` matched `sshclient/terminal.go`, `sshclient/answer.go`, and `sshclient/client.go` | Additive optional SSH session env key alongside `EnvConfigName`, `EnvCLIMode`, `EnvCLIRender`, and `EnvAnswerFrame`; older servers ignore unknown env vars; older clients omit it and get PTY width or unbounded width |
| same | reader | `internal/component/ssh/session.go` (`execCLIWidth`, validating bounded ASCII integer `1..10000` and refusing duplicates/invalid values on both `routeSSHExec` and `routeInteractiveSSH` in `parseSessionRequest`, mirroring `parseSessionEnvFlag`/`clientPresents`/`execAnswerFramed`), `internal/component/ssh/ssh.go` (`execMiddleware`) & `answer.go` (`writeExecAnswer`, `writeExecRecords` -> `command.RenderRecordsWithOptions`) | `git grep -E 'parseSessionEnvFlag|parseSessionRequest|clientPresents|execAnswerFramed'` matched `ssh/session.go` and `ssh/ssh.go` | PTY width (`pty.Window.Width`) takes precedence over `ZE_CLI_WIDTH`; invalid or duplicate `ZE_CLI_WIDTH` refused by name on both exec and interactive routes |
| `rpc.ExecuteCommandInput.Pipe` lazy zoom/depth ops | writer | `internal/component/plugin/server/command.go` (sends `pipePartition.declared` unchanged) | Read `internal/component/plugin/server/command.go` and `pkg/plugin/rpc/types.go` | Preserved wire format; zero schema or RPC changes needed |
| same | reader | Builtin handlers (`ValidatedArgs.PipeOperations()`, `CommandContext.PipeOperations()`) and external/compiled-in plugins (`rpc.ExecuteCommandInput.Pipe`) via `command.PipeDepth(ops)` and `command.PipeGetPaths(ops)` | Read `internal/component/command/pipe_filter.go` and `pkg/plugin/rpc/types.go` | Additive pure helpers; existing plugins ignoring `Pipe` keep working unchanged |

### Integration Points
- `command.pipeCatalog` (`internal/component/command/pipe_catalog.go`) — single operator registry driving `knownPipeOps`, `ValidatePipes`, `PipeOperations`, `TreeCompleter`, `RenderOperatorReference`, `ze help command`, and `clicatalog`.
- `command.RenderOptions`, `ProcessPipesDefaultFormat*WithOptions`, `ApplyPipesWithOptions`, and `RenderRecordsWithOptions` (`internal/component/command/pipe.go`, `pipe_table.go`, `render_records.go`) — options seam carrying `Width`, `MaxDepth`, and `Orientation` across both whole-document and streamed row-generator paths without breaking existing callers (`web`, `rest`, `grpc`, `mcp`, existing unit tests).
- `command.ServeLocalWithOptions` and `command.RegisterStdoutWidthFunc` (`internal/component/command/local_data.go`) — local-data width seam without adding a `golang.org/x/term` import to `internal/component/command`.
- `command.partitionPipeChain` (`internal/component/command/pipe_partition.go`) — preserves `renderDepth` and `didGet` across declared overrides on both whole-document and `RenderRecordsWithOptions` paths so lazy server evaluation and renderer depth remain in sync.
- `internal/component/cli/client/main.go` (`formatOperatorNames`) — switches to `op.Renders()` so orientation operators do not leak into `--format`.
- `internal/component/cli/model.go` + `model_mode.go`, `internal/component/cli/sshclient/terminal.go` + `client.go` + `answer.go`, `internal/component/ssh/ssh.go` + `session.go` + `answer.go`, and `cmd/ze/ze_core_pipe.go` — terminal width producers feeding `RenderOptions.Width`.
- `internal/component/command/commandtest/commandtest.go` — Stage 1 contract helper extended to run `| transpose` alongside `| text`, `| table`, `| json`, and `| yaml`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Every new operator enters through `pipeCatalog`, parses in `parsePipeChain`/`chainPipeOps`, partitions in `partitionPipeChain`, validates in `ValidatePipes`/`validateDeclaredShape`, executes in `ApplyPipesWithOptions`, `RenderRecordsWithOptions`, or the owning handler, and completes in `TreeCompleter` |
| No unintended coupling (components stay isolated) | Yes | `internal/component/command` gains zero imports of `cli`, `ssh`, `plugin/server`, or `term`; width is passed in as a plain `int` on `RenderOptions` (or via `RegisterStdoutWidthFunc` for `RenderLocalAnswer`); `cmd/ze` never imports `internal/le` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `pipeCatalog`, `scanChain`, `partitionPipeChain`, `RenderRecords`, `rpc.ExecuteCommandInput.Pipe`, `declarationRegistry`, `tableStyle`, `rowHoldsText`, and the `sshclient`/`ssh` session-env pattern (`EnvCLIRender`/`EnvAnswerFrame`, `parseSessionRequest`/`parseSessionEnvFlag`) |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Control-plane CLI/rendering path only; no BGP wire hot-path changes; preserves `json.Number` exact integer fidelity across `select`, `hide`, `get`, `where`, `sort`, `status`, `summary`, and `pipe_table.go`; uses `textbuf.Buffer` for string assembly |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | Commands declare `status`, `summary`, `get`, `depth`, `recursive` overrides through `RegisterPipeFilters` or Stage 1 `sdk.PipeDecl`; core pipe engine discovers them through `pipeFilterRegistry` and `pipeCatalog` with zero command-name switches |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched all `pipeDisplay`, `knownPipeOps`, `pipeCatalog`, `formatOperatorNames`, and `completePipeForCommand` references via `git grep`; parser (`knownPipeOps`), help (`PipeOperations`), generated docs (`RenderOperatorReference`), `--format` (`op.Renders()`), and completion (`TreeCompleter`) all derive from `pipeCatalog` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Existing tests asserting `\| display`, `pipeDisplay`, `show bgp rpki` `summary` as `PipeSourceAlias` (`catalog_test.go`), or synthetic `wide`/`summary` aliases (`alias_test.go`) must be updated to match the 2026-12-07 rulings, and any edit to existing assertions requires `ze-test-judge` approval before editing | Read `pipe_catalog_test.go`, `alias_test.go`, `catalog_test.go`, `test/ui/pipe-operators.ci`, `test/web/cli-session-format.wb`, and `ai/rules/testing.md` | Implementing agent hits `writeWeakening` hook or alters tests without judge review | Independent `ze-test-judge` approvals recorded as `Test-judge:` trailers in commit `27e2b837c3`; `./le test weakened check base 27e2b837c3~1` reported 0 Stage 2 findings | confirmed |
| A-2 | Stage 1 (`spec-cli-catalog-and-pipe-gates`) lands before Stage 2 implementation begins, providing `commandtest.CheckCommandPayloadContract` / `AssertCommandPayloadContract` and `cligrammar` Gates 1-3 | `Depends` header and Stage 1 spec | Stage 2 cannot append `\| transpose` to `commandtest` until Stage 1 is merged | Verified in `internal/component/command/commandtest/payload_contract.go` (`CheckCommandPayloadContract` extended with `pipeFormatTranspose` in `27e2b837c3`) and `internal/le/cli/grammar/displaydebt.go` (7 RPKI alias-field debt rows retired) | confirmed |
| A-3 | Non-TTY / redirected callers (`Width == 0`, including REST, MCP, gRPC, browser CLI, and non-TTY `.ci` tests) expect unbounded horizontal tables by default unless explicit `\| transpose` or `\| vertical` is requested | Inspected `internal/component/web/cli_terminal.go`, `api/rest`, `api/grpc`, `mcp`, and `test/ui/display-fill-remainder.ci`; surfaced as Choice C-1 for Thomas | If Thomas wants a fixed non-TTY cap (e.g., 120 cols), `RenderOptions` applies it when `Width == 0` and wide `.ci` tests add `\| wide` | Owner approved Option A (`C-1(a)`) on 2026-12-08; implemented in `tableStyle.renderAutoFitMatrix` (`internal/component/command/pipe_table_layout.go`) and proven by `TestPipeTableWidthAutoFitAndOrientations` | confirmed |
| A-4 | Setting default depth limits to `2` for a single vertical record and `1` for a multi-row table preserves existing single-record nested output (`TestApplyTableNested`, `TestApplyTableBGPCapabilities`, `show bgp` scalar+peers view) while summarizing nested objects/lists inside table cells and depth >= 2 subtrees | Read `pipe_table_test.go` and `pipe_table.go` (`renderRecord`, `renderList`, `renderMapOfMaps`) | An existing `.ci` test expects an uncollapsed depth-3 nested object without `\| recursive` | Implemented as `defaultTableMaxDepth = 1`, `defaultRecordMaxDepth = 2` in `pipe_table_layout.go`; verified by `TestPipeTableDepthSummariesAndExpansion`, `pipe_table_test.go`, and `test/ui/pipe-stage2-operators.ci` | confirmed |
| A-5 | `golang.org/x/term` is already a direct/indirect dependency in `go.mod` and compiles cleanly on Linux and darwin | Read `internal/component/cli/sshclient/terminal.go` (already imports `golang.org/x/term`) | Would need an alternative TTY ioctl helper or dependency | `cmd/ze/ze_core_pipe.go`, `internal/component/cli/client/main.go`, and `internal/component/cli/sshclient/terminal.go` import `golang.org/x/term` directly with zero `go.mod` changes | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Missed `\| display` caller in a `.ci`, `.wb`, Go fixture, demo tape, or doc breaks CI or runtime demo validation after outright rename | Failing test or `./le doc check all` / `git grep` check reporting `unknown pipe operator "display"` | Run full-tree `git grep` across `internal/`, `cmd/`, `pkg/`, `test/`, `demos/`, `docs/`, `features/` after rename, regenerate `pipe-operators.generated.md`, and run UI/plugin `.ci` suites and `terminaldemo` unit tests |
| R-2 | `where` regex operator (`~`) with untrusted or malformed user input causes panic or excessive work | Panic or slow test on malformed regex pattern in `pipe_where_test.go` | Use Go stdlib `regexp.Compile` (linear-time RE2), enforce a 256-byte pattern cap, and return a clean refusal error on invalid syntax |
| R-3 | Converting `show bgp` and `show bgp rpki` `summary` from `Alias` to declared `summary` override subtly changes JSON key order or breaks `TestWikiCatalogReportsAPluginDeclaredAlias` / `alias-summary.ci` | Diff in `show bgp \| summary \| json` or `show bgp rpki \| summary \| json` or failure in `internal/le/cli/catalog` tests | Emit the exact same fields in the exact same order (`summaryFieldNames` in `rpki` omitting `cache-servers`; all 12 router/table aggregate fields plus the compact 19-column `peers` table in `peer`, keeping `test/ui/alias-summary.ci` intact); verify byte-identical JSON in unit tests and keep plugin-alias catalog coverage explicit |
| R-4 | Adding `transpose`, `vertical`, `wide` as `ClassGlobal` operators leaks them into `ze cli --format` or conflicts with format validation (`hasFormatOp`) | `TestFormatOperatorNames` or `ze cli --format transpose` accepts a non-format | Update `formatOperatorNames()` in `internal/component/cli/client/main.go` to filter by `op.Renders()`, keep `Renders()` false for orientation operators, and add a unit test pinning `--format` to the exact rendering formats |
| R-5 | Auto-transpose or banded explicit transpose miscalculates column widths when cells contain ANSI escape codes or multi-byte UTF-8 box-drawing / Unicode characters | Misaligned table borders or broken band splits in `pipe_table_test.go` | Measure visual cell width with `displayWidth` (`pipe_table.go`), test with narrow (40/60/80), medium (100/120), wide (200), and UTF-8 / ANSI-colored payloads |
| R-6 | A command declaring `get`, `depth`, or `recursive` has its `depth` stripped by `partitionPipeChain` before the renderer sees it, causing the renderer to re-collapse the deeper data the server just built | `show <cmd> \| depth 3 \| text` still collapses depth 2 despite handler materializing depth 3 | Record `renderDepth` and `didGet` on `pipePartition` from the full parsed chain BEFORE partitioning out declared operations, and pass `renderDepth` into `RenderOptions.MaxDepth` in `plugin/server/command.go`, `ssh/answer.go` (`writeExecAnswer` and `writeExecRecords`), and `command.RenderRecordsWithOptions` |
| R-7 | `ZE_CLI_WIDTH` SSH environment variable accepts forged negative, zero, huge, or duplicate values | Panic, zero-width infinite banding loop, or memory blow-up on absurd width | Validate `ZE_CLI_WIDTH` in `internal/component/ssh/session.go` strictly as an ASCII base-10 integer in `1..10000`, refuse duplicate or malformed values cleanly, and clamp minimum usable layout width cleanly in `pipe_table.go` (falling back to stacked vertical when even one column cannot fit) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Operational CLI pipe parsing, filtering, sorting, text/table rendering, SSH/CLI width adaptation, Tab completion, `show bgp` / `show bgp rpki` `\| summary`, `ze pipe`, and any caller still using `\| display`. No BGP/IGP wire encoding, RIB/FIB forwarding, or config commit path is affected. |
| How is it reverted? | Single commit revert restores `display`, old `pipeCatalog`, old `pipe_table.go`, and the two `summary` aliases cleanly; `ZE_CLI_WIDTH` and `ExecuteCommandInput.Pipe` usage are additive and non-breaking. |
| Who else touches this path? | Stage 1 (`spec-cli-catalog-and-pipe-gates`, prerequisite) and Stage 3 (`spec-show-bgp-structured-tree.md`, `spec-cli-command-rationalization-families.md`), which build directly on `\| get`, `\| depth`, `\| recursive`, `\| status`, `\| summary`, `\| select`, `\| hide`, `\| where`, `\| sort`, and `commandtest` with `\| transpose`. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `command.ApplyPipesWithOptions` / `ProcessPipesDefaultFormat*WithOptions` / `RenderRecordsWithOptions` | → | `select`, `hide`, `get`, `where`, `exclude`, `sort`, `status`, `summary`, `depth`, `recursive`, `transpose`, `vertical`, `wide` across whole-document and streamed record paths | `TestPipeEngineStage2OperatorsEndToEnd` (`internal/component/command/pipe_stage2_test.go`) and `TestRenderRecordsWithOptionsWidthDepthOrientation` (`internal/component/command/render_records_test.go`) |
| `internal/component/cli/model_mode.go` (interactive CLI with `m.width`) | → | Width-aware auto-fit / auto-transpose / vertical fallback rendering | `TestModelPassesTerminalWidthToPipeRenderer` (`internal/component/cli/model_pipe_width_test.go`) |
| `internal/component/ssh` exec (`pty.Window.Width` and `ZE_CLI_WIDTH`, `writeExecAnswer` and `writeExecRecords`) + `sshclient` (`ExecCommandStream` and `ExecCommand`) | → | SSH PTY & `ZE_CLI_WIDTH` width forwarding across both whole-document and streamed row-generator answers, plus invalid-value refusal | `TestSSHExecForwardsPTYAndEnvWidthToPipeRenderer` (`internal/component/ssh/answer_width_test.go`) |
| `internal/component/plugin/server/command.go` (`Dispatch` / `partitionPipeChain`) | → | Declared `get`, `depth`, `recursive`, `summary`, `status` reach builtin & plugin handlers AND preserve `renderDepth` / `didGet` for rendering | `TestServerPropagatesDeclaredZoomAndDepthToHandlerAndRenderer` (`internal/component/plugin/server/dispatch_pipe_chain_test.go`) |
| `internal/component/command/completer.go` (`TreeCompleter.Complete`) | → | 4-group pipe ordering and field/operator/direction argument completion | `TestGroupedPipeCompletionAndFieldSuggestions` (`internal/component/command/completer_test.go`) |
| `cmd/ze/ze_core_pipe.go` | → | Offline `ze pipe` with `select`/`where`/`sort`/`transpose` and TTY width options | `TestZePipeAcceptsSelectAndWidthOptions` (`cmd/ze/ze_core_pipe_test.go`) |
| `internal/component/command/commandtest` (`CheckCommandPayloadContract`) | → | Stage 1 contract helper validates `\| transpose` alongside `text`/`table`/`json`/`yaml` | `TestCheckCommandPayloadContractIncludesTranspose` (`internal/component/command/commandtest/payload_contract_test.go`) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Operator runs `\| select <fields...>` or `\| hide <fields...>` on tabular rows or a single record, or attempts legacy `\| display <fields...>` | `\| select` keeps only the named fields in requested order (supporting dot paths); `\| hide` drops the named fields while keeping all remaining fields in declared column order and composes when repeated; `\| display` is refused as an unknown pipe operator; zero production callers, tests, aliases, demos, or docs invoke `\| display` | Config-mode editor `show \| display active` (unrelated config-editor filter) and historical journal/archived specs remain untouched because they are not operational pipe invocations |
| AC-2 | Operator runs `\| get <field[.sub]>` on a nested document or multi-list document, chained with row operators (`\| get peers \| where state == established \| count`), or runs a row operator directly on a multi-list document | `\| get` extracts the nested branch and re-roots it at depth `0` so downstream row operators (`where`, `sort`, `select`, `hide`, `match`, `exclude`, `count`, `first`, `last`) act directly on it and are not prematurely refused by `validateDeclaredShape`; missing paths fail cleanly naming available keys at the failed level; `rowOperatorRefusal` on multi-list documents suggests `\| get <list-key> \| <op>` | Single-list envelopes (`ShapeTab`) still unwrap their sole row list automatically for direct row operators without requiring `\| get` |
| AC-3 | Operator runs `\| where <field> <op> <value>`, `\| exclude <text>`, and `\| sort <field> [desc\|asc]` on row data containing strings, 64-bit integers, floats, durations, nested fields, and missing/null fields | `\| where` accepts `=`, `==`, `!=`, `~`, `>`, `<`, `>=`, `<=` with numeric- and duration-aware ordering, linear-time RE2 `~` matching (capped at 256 bytes, invalid regex refused), and rejects `$it`/closures/bad arity at parse time; `\| exclude` keeps exactly the rows `\| match` drops; `\| sort` performs stable numeric/duration/string sorting (ascending default, `desc` reversed, missing fields last); exact 64-bit integer precision (`json.Number`) is preserved | Rows where the compared field is missing or null never match `where` ordering/equality predicates and sort consistently at the end of `sort` output |
| AC-4 | Operator runs `\| status` or `\| summary` on any structured command (with or without an override), including `show bgp \| summary`, `show bgp family ipv4 unicast \| summary`, and `show bgp rpki \| summary` | Both `status` and `summary` are registered in `pipeCatalog` as overridable `ClassData` operators applying to `structuredShapes` (`doc`/`map`/`tab`) and refused on `blob`; commands without an override get the generic flat document implementation; `show bgp` and `show bgp family` run declared `summary` overrides returning the exact same 12 router/table aggregate fields plus compact 19-column `peers` table (`test/ui/alias-summary.ci` unchanged); `show bgp rpki` runs a declared `summary` override returning the exact 7 scalar `summaryFieldNames` and skipping `cache-servers` serialization | Commands declaring `ShapeBlob` refuse `\| status` and `\| summary` by name because raw blobs have no structured fields |
| AC-5 | Operator renders a nested document or table in `\| text` or `\| table` at default depth, with `\| depth <n>`, and with `\| recursive`, both generically and on a command declaring `get`/`depth`/`recursive` (across both whole-document and streamed `RenderRecords` paths) | Default rendering stops at depth `1` for multi-row tables and depth `2` for a single vertical record, printing compact summaries (counts and key health/scalar summaries) for deeper nodes; `\| depth <n>` (`1..64`) expands to depth `n`; `\| recursive` expands all depths; combining `depth` and `recursive` is refused; declared `get`/`depth`/`recursive` reach builtin and plugin handlers via `PipeOperations()` / `ExecuteCommandInput.Pipe` with `command.PipeDepth`/`PipeGetPaths` helpers AND preserve `renderDepth`/`didGet` across both `ApplyPipesWithOptions` and `RenderRecordsWithOptions`; `\| json`, `\| yaml`, `\| ndjson`, `\| raw` remain unaffected | Depth-1 nested objects inside a depth-0 single vertical record still render their inner section at default depth `2`, preserving single-record detail readability (`TestApplyTableNested`, `TestApplyTableBGPCapabilities`) |
| AC-6 | Operator renders a multi-row table in `\| text` or `\| table` across narrow, medium, and wide terminal widths (interactive CLI `m.width`, SSH PTY width, `ZE_CLI_WIDTH` from TTY `sshclient` over both `writeExecAnswer` and `writeExecRecords` -> `RenderRecordsWithOptions`, local TTY `ServeLocal`/`RenderLocalAnswer`/`ze pipe`), and with explicit `\| transpose`, `\| vertical`, and `\| wide` | Uses horizontal columns when the table fits the terminal width; switches automatically to transposed layout (items across the top, fields down the left) when horizontal overflows and transposed fits; falls back to stacked vertical key-value blocks when both overflow; explicit `\| transpose` bands items across consecutive width-bounded bands when wider than screen; `\| vertical` forces stacked blocks; `\| wide` forces horizontal columns; combining two orientation modifiers is refused; `ze cli --format` rejects orientation modifiers; invalid `ZE_CLI_WIDTH` (non-integer, `<= 0`, `> 10000`, duplicate) is refused on both exec and interactive routes; `\| json`, `\| yaml`, `\| ndjson`, `\| raw` are byte-identical across all widths | Non-TTY / `width == 0` defaults to unbounded horizontal (`wide`) unless Choice C-1 selects a fixed non-TTY cap, so piped scripts and non-TTY APIs do not wrap unexpectedly |
| AC-7 | Operator presses Tab after `\|`, after `\| select `, `\| hide `, `\| get `, `\| where `, `\| where <field> `, `\| sort `, `\| sort <field> `, and `\| limit ` | Suggestions after `\|` are ordered in the 4 groups (command views & branches -> filters & search -> shaping & orientation -> formats) and keep alphabetical order within each group; field-name completion offers declared column/field names (omitting already-chosen names for `select`/`hide`), `where <field> ` offers the 8 comparison operators, `sort <field> ` offers `desc` and `asc`, and `limit ` offers declared filter keys | Commands that declare no `ColumnOrder` offer no invented field names after `select`/`hide`/`get`/`where`/`sort` (and `limit ` continues to offer only declared `Keys`) |
| AC-8 | Test calls Stage 1's `commandtest.AssertCommandPayloadContract` / `CheckCommandPayloadContract` | Contract helper validates `\| transpose` alongside `\| text`, `\| table`, `\| json`, and `\| yaml`, failing if `\| transpose` returns an error or empty output on a non-empty structured payload | `ShapeBlob` commands remain excluded from tabular `transpose` checks if blob rendering returns raw bytes unchanged (verifying no error) |

## End-to-End User Stories

1. **Operator narrows and sorts wide operational output on an 80-column SSH terminal:** An operator connects over SSH (`80` columns) and runs `show bgp peer | where peer-state == established | sort prefixes-received desc | hide router-id local-address`. Because the remaining columns fit 80 characters, Ze renders a crisp horizontal table. On a 60-column window, `show bgp peer` automatically transposes into a side-by-side comparison (or stacked vertical blocks when too many peers overflow both), and adding `| wide` forces horizontal columns while `| json` still outputs untouched JSON.
2. **Operator zooms into a nested branch without memorizing subcommands:** An operator runs `show bgp` (which prints scalars above and a compact peer table below with nested capabilities summarized), then runs `show bgp | get peers | where state != established | select peer state uptime` to zoom into the `peers` branch, filter down peers, and display only three columns. If they accidentally run `show <multi-list> | count`, Ze refuses and suggests `| get <list-key> | count`.
3. **Operator discovers views, filters, and fields with Tab:** An operator types `show bgp | <Tab>` and sees command views and branches (`capabilities`, `peers`, `statistics`, `summary`, `status`, `get`, `depth`, `recursive`) first, followed by filters (`limit`, `where`, `match`, `exclude`, `first`, `last`, `count`), then shaping/orientation (`select`, `hide`, `fill`, `sort`, `transpose`, `vertical`, `wide`, ...), then formats (`text`, `table`, `json`, `yaml`, `ndjson`, `raw`). Typing `show bgp peer | where <Tab>` suggests the command's declared field names, and `show bgp peer | where state <Tab>` suggests `=`, `==`, `!=`, `~`, `>`, `<`, `>=`, `<=`.
4. **Heavy-collection plugin avoids unnecessary work:** A plugin declaring `get`, `depth`, and `recursive` receives `PipeOperation{Name: "get", Args: ["roas"]}` or `PipeOperation{Name: "depth", Args: ["2"]}` inside `ExecuteCommandInput.Pipe`, inspects `command.PipeDepth(ops)` / `command.PipeGetPaths(ops)`, builds only the requested branch/depth, and hands it back so the renderer displays the full requested depth without re-collapsing it.

## 🧪 TDD Test Plan

### Unit Tests
- `internal/component/command/pipe_catalog_test.go`: verify all 29 catalog operators (`17 - display + select + 12 new`), `structuredShapes` vs `rowShapes` vs `ShapeBlob` contract, `Renders()` true ONLY for format operators, completion group assignment on every operator, and `RenderOperatorReference()` output.
- `internal/component/command/pipe_columns_test.go`: `select` (replacing `display`), `hide` (declared column order preserved, repeated `hide` composition, dot-path hiding, single-record hiding), `select` + `fill` interaction, and refusal of legacy `display`.
- `internal/component/command/pipe_where_sort_test.go` (new):
  - `where` parsing (3-token and compact 1-token forms, quoted values containing spaces or operators, refusal of `$it`, closures, unknown operators, extra tokens).
  - `where` evaluation across all 8 operators (`=`, `==`, `!=`, `~`, `>`, `<`, `>=`, `<=`) over strings, 64-bit integers (`9007199254740993`, `18446744073741824`), floats, negative numbers, durations (`30s`, `5m`, `2h10m`, `3d4h`), nested dot-paths (`attributes.med`), missing/null fields, and invalid/oversized regex refusal.
  - `exclude` exact negation of `match` (including case-insensitivity and repeated chaining).
  - `sort` ascending default, explicit `asc`/`desc`, numeric/duration/string tie-breaking stability, missing fields sorted last, invalid direction refusal.
- `internal/component/command/pipe_get_status_summary_test.go` (new):
  - `get` single-key, multi-segment dot-path (`a.b.c`), array index, re-rooting at depth `0`, chaining with row operators (`| get peers | where ... | count`) on a `ShapeDoc` command without `validateDeclaredShape` refusal, missing-key refusal naming available keys, and `rowOperatorRefusal` multi-list suggestion naming `| get <list-key> | <op>`.
  - Generic `status` and `summary` on `ShapeDoc`, `ShapeTab`, `ShapeMap`, and refusal on `ShapeBlob`.
- `internal/component/command/pipe_table_test.go` and `internal/component/command/render_records_test.go`:
  - Default depth cap (`1` for tables, `2` for single vertical records), compact nested summaries (counts, health breakdown, short scalar objects, empty collections), `| depth <n>` (`1`, `2`, `3`, out-of-range refusal `0` / `65`), `| recursive`, and mutual exclusion `depth` vs `recursive`.
  - Width-aware fitting across BOTH `ApplyTable`/`applyTableStyled` and `RenderRecordsWithOptions`: horizontal fits (`width=120`), auto-transpose when horizontal overflows and transposed fits (`width=70`), stacked vertical fallback when both overflow (`width=35`), explicit `| transpose` banded output when items exceed width, explicit `| vertical`, explicit `| wide`, mutual exclusion of orientation operators, ANSI/UTF-8 width measurement, `part.renderDepth`/`part.didGet` preservation on streamed records, and byte-identical `json`/`yaml`/`ndjson`/`raw` across all widths.
- `internal/component/command/pipe_partition_test.go`: `PipeDepth` and `PipeGetPaths` helpers; `partitionPipeChain` preserves `renderDepth` and `didGet` when `get`/`depth`/`recursive` are declared overrides; `CheckOverrideAnswer` enforces `overrideDocument` and `overrideStructured`.
- `internal/component/command/completer_test.go`: 4-group ordering after `|` (`completePipeForCommand`), field completion after `select`/`hide`/`get`/`where`/`sort`/`limit`, operator completion after `where <field> `, direction completion after `sort <field> `, deduplication of already-named fields in `select`/`hide`.
- `internal/component/cli/client/main_test.go`: `formatOperatorNames()` excludes `transpose`, `vertical`, `wide`, and `--format transpose` is refused.
- `internal/component/cli/model_pipe_width_test.go` (new): interactive model forwards `m.width` into pipe rendering on resize.
- `internal/component/ssh/answer_width_test.go` (new): SSH PTY width precedence over `ZE_CLI_WIDTH`, valid `ZE_CLI_WIDTH` over both `writeExecAnswer` (whole document) and `writeExecRecords` -> `RenderRecordsWithOptions` (streamed row generator), refusal of duplicate/zero/negative/oversized/non-integer `ZE_CLI_WIDTH` on both `routeSSHExec` and `routeInteractiveSSH` (`parseSessionRequest`), and unbounded fallback when neither is set.
- `internal/component/plugin/server/dispatch_pipe_chain_test.go`: declared `get`, `depth`, `recursive`, `summary`, `status` reach builtin and plugin handlers in `PipeOperations()` and preserve `renderDepth`/`didGet` for rendering.
- `internal/component/bgp/plugins/cmd/peer/summary_projection_test.go` & `internal/component/bgp/plugins/rpki/rpki_overview_test.go`: `show bgp | summary`, `show bgp family ipv4 unicast | summary`, `show bgp | peers`, and `show bgp rpki | summary` produce identical JSON/text via `summary` overrides and `select peers`.
- `internal/component/command/commandtest/payload_contract_test.go`: `CheckCommandPayloadContract` executes `| transpose` and fails if a payload fails `| transpose`.
- `cmd/ze/ze_core_pipe_test.go`: offline `ze pipe` supports `select`, `hide`, `where`, `sort`, `get`, `transpose`, `vertical`, `wide`, `depth`, `recursive`.

### Boundary Tests
- `depth` bounds: `0`, `-1`, `65`, non-integer refused; `1` and `64` accepted.
- `ZE_CLI_WIDTH` bounds: `0`, `-5`, `10001`, `"abc"`, duplicate env entries refused; `1` and `10000` accepted; very narrow width (`10`) cleanly degrades to stacked vertical without panic or infinite loop.
- `where` regex `~`: 256-byte cap enforced; malformed regex (`[unclosed`) refused cleanly; 64-bit unsigned integer boundary (`18446744073741824 > 18446744073741823`) compares without float64 precision loss.
- `get` path bounds: empty path, leading/trailing/double dots (`.a`, `a.`, `a..b`), overly deep path (> 32 segments) refused cleanly.
- `ShapeBlob` boundary: every `ClassData` operator (`select`, `hide`, `get`, `where`, `exclude`, `sort`, `status`, `summary`, `depth`, `recursive`) refused by name on `ShapeBlob`.

### Functional Tests (.ci / .wb)
- Update existing `.ci` / `.wb` suites for `| display` -> `| select` and `summary` override:
  - `test/ui/pipe-operators.ci`, `test/ui/display-fill-completion.ci`, `test/ui/display-fill-filtered-command.ci`, `test/ui/display-fill-remainder.ci`, `test/ui/display-fill-select.ci`, `test/ui/alias-summary.ci`, `test/ui/alias-peers.ci`, `test/ui/pipe-review-entry-contracts.ci`, `test/plugin/command-help-pipe-operations.ci`, `test/web/cli-session-format.wb`.
- Add new `.ci` functional test `test/ui/pipe-stage2-operators.ci` proving end-to-end against a real daemon over SSH: `| select`, `| hide`, `| get`, `| where`, `| exclude`, `| sort`, `| status`, `| summary`, `| depth`, `| recursive`, `| transpose`, `| vertical`, `| wide`, and legacy `| display` refusal.

## Subsystems changed

- `internal/component/command` - pipe catalog, parser, validators, operators (`select`, `hide`, `get`, `where`, `exclude`, `sort`, `status`, `summary`, `depth`, `recursive`, `transpose`, `vertical`, `wide`), depth-limited and width-aware text/table renderer, grouped Tab completion, and `commandtest` contract helper extension (`| transpose`).
- `internal/component/cli` - forward interactive terminal width into pipe rendering, send TTY `ZE_CLI_WIDTH` from `sshclient`, fix `formatOperatorNames()` to use `op.Renders()`, and pass completion group metadata.
- `internal/component/ssh` - read SSH PTY window width and validated `ZE_CLI_WIDTH` and pass width into exec pipe rendering.
- `internal/component/plugin/server` - propagate declared `get`/`depth`/`recursive`/`status`/`summary` operations and preserve `renderDepth`/`didGet` for rendering.
- `internal/component/bgp/plugins/cmd/peer` - convert `show bgp` and `show bgp family` `summary` alias to declared `summary` override and update `peers` alias expansion from `display peers` to `select peers`.
- `internal/component/bgp/plugins/rpki` - convert `show bgp rpki` `summary` alias to declared `summary` override and remove `display` expansion.
- `cmd/ze` - forward stdout TTY width in `ze pipe` (`ze_core_pipe.go`) and update `pipeUsage` example from `display` to `select`.
- `internal/le/site/terminaldemo` - update `validateZeFSConfig` (`validate_runtime.go`) and published testdata fixtures from `| display` to `| select`.

### Integration Checklist

| Item | Needed? | File / Reason |
|------|---------|---------------|
| Registration (`init()` in `register.go`) | No | No new plugins or components; pipe operators register in `pipeCatalog` (`internal/component/command/pipe_catalog.go`), and `show bgp`/`show bgp rpki` already register in their `init()` / `pipeDecls()` |
| Composition root (`./le repo update`) | No | No new plugins or packages added to `internal/component/plugin/all` |
| YANG schema (`yang/*.yang`) | No | All new operators use existing closed `PipeArgKind` values (`none`, `text`, `count`, `fields`), so `ze-plugin-engine.yang` requires zero schema changes |
| CLI command / help / completion | Yes | `internal/component/command/pipe_catalog.go`, `completer.go`, `internal/component/cli/client/main.go`, `cmd/ze/ze_core_pipe.go` |
| Config parser / printer / validation | No | No configuration grammar or YANG config leaves change |
| Web / API / MCP / gRPC surfaces | Yes (compat) | `ProcessPipesDefaultFormat*` preserves zero-width default so web, REST, gRPC, and MCP continue working without breaking; `test/web/cli-session-format.wb` updates `\| display` to `\| select` |
| Plugin SDK / RPC wire compatibility | Yes (compat) | Reuses existing `rpc.ExecuteCommandInput.Pipe` (`[]rpc.PipeOperation`) and `rpc.PipeDecl`; zero wire-breaking changes |
| Feature gates (`feature-gates.txt`) | No | All changes live inside existing gated/always-on packages |
| Generated docs / artifacts | Yes | Run `./le doc yang-contract update` to regenerate `docs/features/pipe-operators.generated.md` (and `demos/terminal/zefs-config/demo.tape` + `transcript.txt`) |

### Documentation Update Checklist (BLOCKING)

| # | Document / Index | Needs Update? | What to update |
|---|------------------|---------------|----------------|
| 1 | `docs/features/pipe-operators.generated.md` | Yes | Regenerate via `./le doc yang-contract update` from updated `pipeCatalog` |
| 2 | `docs/architecture/api/commands.md` | Yes | Replace `\| display` references with `\| select`; document `hide`, `get`, `where`, `exclude`, `sort`, `status`, `summary`, `depth`, `recursive`, `transpose`, `vertical`, `wide`, `structuredShapes`, `ZE_CLI_WIDTH`, and `renderDepth`/`didGet` propagation |
| 3 | `docs/architecture/cli/output-and-pipes.md` | Yes | Update implementation status notes and `<!-- source: -->` anchors for depth summaries, auto-transpose/vertical fitting, grouped completion, and `select` replacing `display` |
| 4 | `docs/architecture/cli/command-completion.md` | Yes | Document 4-group pipe completion ordering and field/operator/direction completion after `select`, `hide`, `get`, `where`, `sort`, and `limit` |
| 5 | `docs/features/formatting.md` | Yes | Replace `\| display` examples with `\| select`; document `hide`, `get`, `where`, `exclude`, `sort`, `status`, `summary`, `depth`, `recursive`, and orientation modifiers (`transpose`, `vertical`, `wide`) |
| 6 | `docs/guide/command-reference.md` | Yes | Replace `\| display` examples with `\| select` and document the new pipe operators |
| 7 | `docs/guide/healthcheck.md` | Yes | Replace `\| display` example with `\| select` |
| 8 | `docs/guide/rpki.md` | Yes | Update `show bgp rpki \| summary` note (override instead of `display` alias) and replace any `\| display` example with `\| select` |
| 9 | `docs/guide/plugins.md` | Yes | Replace `\| display` examples with `\| select` |
| 10 | `docs/plugin-development/commands.md` | Yes | Replace `\| display` examples with `\| select`; document declaring `get`, `depth`, `recursive`, `status`, `summary` overrides and `command.PipeDepth`/`PipeGetPaths` helpers |
| 11 | `features/plugin-declared-pipe-aliases.md` | Yes | Replace `\| display` examples with `\| select` and note `summary` is now a standard overridable operator |
| 12 | `demos/terminal/zefs-config/demo.tape` & `transcript.txt` | Yes | Update `show bgp \| display` lines to `show bgp \| select` |
| 13 | `ai/doors/commands-cli.md` | No | Boundary rules remain identical (catalog is still the single source of truth) |
| 14 | `ai/INDEX.md` / `ai/rules/` | No | Existing pointers (`output-and-pipes.md`, `cli.md`) already cover pipes |
| 15 | `plan/learned/` / `plan/journal/` | No | No new recurring defect pattern introduced |
| 16 | Source-anchor citations (`./le spec citation anchors`) | Yes | Ran `./le spec citation anchors spec plan/post-release/features/spec-cli-pipe-column-modifiers.md`; the derived pages touching the modified pipe, renderer, completion, CLI width, SSH width, and plugin server files (`docs/architecture/api/commands.md`, `docs/architecture/cli/output-and-pipes.md`, `docs/architecture/cli/command-completion.md`, `docs/features/formatting.md`, `docs/guide/command-reference.md`, `docs/guide/rpki.md`, `docs/plugin-development/commands.md`, `docs/architecture/api/process-protocol.md`) will be checked and updated with `./le doc check all` during implementation |
| 17 | `spec-cli-catalog-and-pipe-gates` | No | Cross-reference to Stage 2 appending `\| transpose` is already recorded in Stage 1's `A-2` |

## Discovery

Checked `ai/rules/repo-maintenance.md`, `ai/INDEX.md`, `ai/CODE-TO-DOCS.md`, and `./le spec citation anchors`:
- **New/changed user-facing surfaces:** Operational pipe language (`select`, `hide`, `get`, `where`, `exclude`, `sort`, `status`, `summary`, `depth`, `recursive`, `transpose`, `vertical`, `wide`), human text/table depth summaries and screen-width auto-fitting, grouped Tab completion, and `ze pipe`.
- **Generated files requiring regeneration:** `docs/features/pipe-operators.generated.md` via `./le doc yang-contract update` (verified by `./le doc check all`).
- **Existing tests affected by intentional contract evolution:** `| display` -> `| select` across 27 Go test/fixture files, 9 `.ci` files, 1 `.wb` file, and 2 demo files; `show bgp rpki` `summary` moving from `PipeSourceAlias` to `PipeSourceOverride` in `internal/le/cli/catalog/catalog_test.go`; synthetic `wide`/`summary` alias names in `internal/component/command/alias_test.go`. All test edits that alter existing expectations require independent `ze-test-judge` approval before editing (`ai/rules/testing.md`).
- **Sibling specs coordinated with:** Depends on Stage 1 (`spec-cli-catalog-and-pipe-gates`, extending its `commandtest` helper with `| transpose`), and unblocks Stage 3 (`plan/post-release/features/spec-show-bgp-structured-tree.md`, `plan/post-release/features/spec-cli-command-rationalization-families.md`).

## Design presentation

### What changes
1. **Pipe catalog and operators (`internal/component/command`):**
   - Renames `| display <fields...>` to `| select <fields...>` outright (no legacy alias) and updates every caller, test, alias, demo, and documentation page.
   - Adds `| hide <fields...>` (composing column exclusion preserving declared column order).
   - Adds `| get <field[.sub]>` (sub-tree zoom re-rooting at depth `0`, clearing parent `ShapeDoc` for downstream row operators, and updating multi-list `rowOperatorRefusal` to suggest `| get <list-key> | <op>`).
   - Adds `| where <field> <op> <value>` (`=`, `==`, `!=`, `~`, `>`, `<`, `>=`, `<=`, numeric- and duration-aware, linear-time RE2 `~`, no `$it`/closures), `| exclude <text>` (negated `match`), and `| sort <field> [desc|asc]`.
   - Registers `| status` and `| summary` as standard overridable `ClassData` operators (`structuredShapes`, `overrideDocument`) with generic fallbacks, and converts `show bgp`, `show bgp family`, and `show bgp rpki` `summary` aliases into declared `summary` overrides (updating `show bgp`'s `peers` alias to `select peers`).
   - Adds `| depth <n>` (`1..64`) and `| recursive` (mutually exclusive) and propagates declared `get`/`depth`/`recursive` operations to builtin and plugin handlers via existing `ExecuteCommandInput.Pipe`, preserving `renderDepth` and `didGet` across `partitionPipeChain` and exposing `command.PipeDepth` / `command.PipeGetPaths`.
2. **Depth-limited, width-aware human renderer (`internal/component/command/pipe_table.go`, `cli`, `ssh`, `cmd/ze`):**
   - Caps default human rendering at depth `1` for multi-row tables and depth `2` for a single vertical record, printing compact summaries for deeper objects/lists.
   - Plumbs live terminal width from interactive CLI (`m.width`), SSH PTY (`pty.Window.Width`), TTY `sshclient` (`ZE_CLI_WIDTH`, validated `1..10000`), and local TTY commands / `ze pipe` (`golang.org/x/term.GetSize`) into `RenderOptions.Width`.
   - Auto-fits `| text` and `| table` horizontally -> auto-transposes when horizontal overflows and transposed fits -> falls back to stacked vertical blocks when both overflow; adds explicit `| transpose` (banded when wider than screen), `| vertical`, and `| wide`; keeps `| json`, `| yaml`, `| ndjson`, and `| raw` invariant; fixes `formatOperatorNames()` in `internal/component/cli/client/main.go` to filter by `op.Renders()`.
3. **Grouped Tab completion (`internal/component/command/completer.go`, `internal/component/cli/completer_command.go`):**
   - Orders pipe suggestions into 4 groups (views & branches -> filters & search -> shaping & orientation -> formats) and offers declared field names after `select`, `hide`, `get`, `where`, `sort`, and `limit`, operators after `where <field>`, and `desc`/`asc` after `sort <field>`.
4. **Stage 1 test helper (`internal/component/command/commandtest`):**
   - Appends `| transpose` to `CheckCommandPayloadContract` / `AssertCommandPayloadContract`.

### Before and after

| Surface / Scenario | Before | After |
|--------------------|--------|-------|
| Column selection & exclusion | `\| display a b` only; no way to exclude columns without naming all remaining ones | `\| select a b` replaces `\| display` outright; `\| hide c d` drops named columns while keeping the rest in declared order |
| Zooming into nested branches | Row operator on multi-list `ShapeDoc` refuses with `"no pipe operator selects one of these lists, but after '\| text' <op> acts on the rendered lines instead"` (fix `\| text \| <op>`); cannot re-root nested sub-trees | `\| get <field[.sub]>` re-roots a nested object or table at depth `0` so `\| where`, `\| sort`, `\| count` act directly on it; multi-list refusal suggests `\| get <list-key> \| <op>` |
| Row filtering & sorting | `\| match <text>` whole-row substring only; no negation, no field predicates, no row sorting | `\| where <field> <op> <value>` (8 numeric/duration-aware ops), `\| exclude <text>`, and `\| sort <field> [desc\|asc]` |
| Subject views (`status`, `summary`) | Ad-hoc `summary` aliases on `show bgp` and `show bgp rpki`; no standard `\| status` or generic `\| summary` | Standard overridable `\| status` and `\| summary` operators in `pipeCatalog`; `show bgp`, `show bgp family`, and `show bgp rpki` declare `summary` overrides with identical output |
| Deep nested output & heavy collections | `\| text` / `\| table` recurses unboundedly, dumping nested tables or raw JSON into cells; handlers cannot see requested depth/branch | Default depth `1` (tables) / `2` (single record) prints compact summaries; `\| depth <n>` and `\| recursive` expand; declared `get`/`depth`/`recursive` reach handlers via `PipeOperations()` / `ExecuteCommandInput.Pipe` |
| Narrow terminals & wide tables | Tables ignore terminal width and wrap mid-row across lines; no orientation modifiers | Interactive CLI, SSH PTY/`ZE_CLI_WIDTH`, and TTY `ze pipe` pass terminal width; horizontal auto-fits -> auto-transposes -> falls back to stacked vertical blocks; explicit `\| transpose` (banded), `\| vertical`, `\| wide`; `json`/`yaml`/`ndjson`/`raw` unchanged |
| Tab completion after `\|` | Flat alphabetical list of all pipe words; field completion only for `\| display` and `\| limit` | 4-group ordered suggestions (views -> filters -> shaping/orientation -> formats); field completion for `select`/`hide`/`get`/`where`/`sort`/`limit`, operator completion for `where`, `desc`/`asc` for `sort` |
| `commandtest` contract helper | Verifies `\| text`, `\| table`, `\| json`, `\| yaml` | Also verifies `\| transpose` on every checked command payload |

### Alternatives set aside
1. **Keeping `| display` as a hidden alias for `| select`:** Rejected because `docs/architecture/cli/output-and-pipes.md` and `plan/records/ruling-cli-structured-tree-and-pipes.md` explicitly rule pre-release "one name per concept, no `| display` alias".
2. **Adding dedicated RPC fields (`Depth`, `Recursive`, `GetPath`) on `rpc.ExecuteCommandInput` and `ze-plugin-engine.yang`:** Rejected because `ExecuteCommandInput.Pipe` (`[]rpc.PipeOperation`) already transports declared operations cleanly with zero wire or YANG schema changes, keeping external plugin compatibility intact and preserving unified `partitionPipeChain` validation.
3. **Allowing `Alias` to shadow standard `summary` in `knownPipeOps`:** Rejected because weakening `checkAlias` would introduce ambiguity between aliases and standard overridable operators; converting the two existing `summary` aliases (`show bgp`/`show bgp family` preserving aggregates + compact `peers` table, and `show bgp rpki` omitting `cache-servers`) into declared `summary` overrides keeps the alias invariant strict and lets `show bgp rpki | summary` skip serializing `cache-servers` on the server.
4. **Adding a `$it` closure expression language to `| where`:** Rejected by owner ruling (`ruling-cli-structured-tree-and-pipes.md`); flat `<field> <op> <value>` covers operational filtering cleanly without expression-parser complexity or security surface.
5. **Re-wrapping `| json`/`| yaml`/`| ndjson`/`| raw` or inventing a fixed 80-column non-TTY wrap:** Rejected because structured formats must stay machine-parseable and invariant across widths, and wrapping redirected/API output at 80 columns would corrupt scripts and break existing wide-table `.ci` tests.

### Documents departed from
None. Every decision row on every derived design page carries an `agrees` verdict.

### Choices for Thomas
- **C-1 (Non-TTY / `width == 0` default width):** When output has no terminal width (redirected stdout, non-TTY `ssh`, browser CLI `<pre>`, REST/MCP/gRPC, and non-TTY `.ci` tests):
  - **Option A (Recommended):** Treat `width == 0` as unbounded horizontal (same as `| wide`), applying width-based auto-transpose and stacked vertical fallback only when a real terminal width is supplied (interactive CLI `m.width`, SSH PTY `pty.Window.Width`, TTY `ZE_CLI_WIDTH`, or local TTY `term.GetSize`), while explicit `| transpose` and `| vertical` still force their layouts everywhere. Preserves redirected pipelines and existing wide `.ci` tests.
  - **Option B:** Default `width == 0` to a fixed column cap (for example `120` columns), auto-transposing/stacking wide non-TTY tables unless the caller appends `| wide`.
  - **Decision (2026-12-08):** Option A (`C-1(a)`) approved by Thomas.

## Implementation Steps

### Phase 1: Catalog, parser, validators, and `| display` -> `| select` core rename (Wiring First)
1. Update `internal/component/command/pipe_catalog.go`:
   - Rename `pipeDisplay` / `"display"` to `pipeSelect` / `"select"` (preserving `Repeat: RepeatCompose`).
   - Add `pipeHide`, `pipeGet`, `pipeWhere`, `pipeExclude`, `pipeSort`, `pipeStatus`, `pipeSummary`, `pipeDepth`, `pipeRecursive`, `pipeTranspose`, `pipeVertical`, `pipeWide`.
   - Split `ClassData` shape sets into `rowShapes` (`ShapeMap`, `ShapeTab`), `tableOnlyShapes` (`ShapeTab`), and `structuredShapes` (`ShapeDoc`, `ShapeMap`, `ShapeTab`); keep `ShapeBlob` forbidden for every `ClassData` operator; add `overrideDocument` and `overrideStructured` to `overrideShape`.
   - Add `PipeCompletionGroup` (`PipeGroupView`, `PipeGroupFilter`, `PipeGroupShape`, `PipeGroupFormat`) on `PipeOperator`.
   - Keep `Renders()` true ONLY for format operators (`json`, `ndjson`, `table`, `text`, `yaml`, `raw`).
2. Update `internal/component/cli/client/main.go` `formatOperatorNames()` to select by `op.Renders()` instead of `ClassGlobal && RepeatRefuse`.
3. Update `internal/component/command/pipe.go`, `pipe_partition.go`, and `pipe_filter.go`:
   - Parse and validate (`chainPipeOps`, `validatePipeArgument`, `validateDisplayNarrowing`) `select`, `hide`, `get` (validating dot segments), `where` (3-token and unambiguous 1-token forms, 8 operators, no `$it`/closures, 256-byte regex cap on `~`), `exclude`, `sort` (`<field> [asc|desc]`), `status`, `summary`, `depth` (`1..64`), `recursive`, `transpose`, `vertical`, `wide`.
   - Enforce mutual exclusion in `validateRepeats`: `depth` vs `recursive`, and at most one orientation modifier (`transpose`/`vertical`/`wide`).
   - Record `renderDepth` and `didGet` on `pipePartition` before stripping declared operations; export `command.PipeDepth(ops)` and `command.PipeGetPaths(ops)`; teach `CheckOverrideAnswer` `overrideDocument` and `overrideStructured`.
   - Reset declared shape in `validateDeclaredShape` once `didGet` or a generic `| get` is seen.
   - Update `rowOperatorRefusal` on multi-list documents to suggest `| get <list-key> | <op>`.
   - Introduce `RenderOptions{Width, MaxDepth, Orientation}` and `ApplyPipesWithOptions`, `ProcessPipesDefaultFormat*WithOptions`, `RenderRecordsWithOptions`, `ServeLocalWithOptions`, and `RegisterStdoutWidthFunc` while keeping existing signatures as zero-option wrappers.
4. Update `internal/component/command/pipe_catalog_test.go` and add wiring tests for the new catalog and parser contracts.

### Phase 2: Generic data operators (`select`, `hide`, `get`, `where`, `exclude`, `sort`, `status`, `summary`)
1. Rename `parseDisplay` / `applyDisplaySelect` / `narrowDisplay` in `pipe_columns.go` / `pipe_records.go` / `render_records.go` to `select` (preserving `narrowSelect` composition), and implement `applyHide` (preserving declared column order minus hidden keys on rows and single records).
2. Implement shared nested dot-path lookup and numeric/duration/string comparison helper (preserving `json.Number` 64-bit integer precision and supporting Go durations plus `d`/`w` day/week units).
3. Implement `applyGet` (re-rooting nested object/list/scalar at depth `0` with clear available-keys refusal on miss), `applyWhere` (all 8 operators including linear-time RE2 `~`), `applyExclude` (negating `rowHoldsText`), `applySort` (stable sort, missing values last), `applyStatus`, and `applySummary`.
4. Write comprehensive unit and boundary tests (`pipe_columns_test.go`, `pipe_where_sort_test.go`, `pipe_get_status_summary_test.go`, `pipe_stage2_test.go`).

### Phase 3: Depth-limited summaries, width-aware auto-fit/transpose/vertical renderer, and Stage 1 `commandtest` extension
1. Extend `tableStyle` in `internal/component/command/pipe_table.go` with `width`, `maxDepth`, and `orientation`, and plumb `RenderOptions` + `part.renderDepth`/`part.didGet` through `RenderRecordsWithOptions` (`render_records.go`) as well as `applyTableStyled` (`pipe_table.go`).
2. Implement depth-limited nested summaries (default depth `1` for multi-row tables, depth `2` for single vertical records; `| depth <n>` and `| recursive` override `maxDepth`), printing compact summaries for deeper objects/arrays.
3. Implement visual-width measurement via `displayWidth`, horizontal auto-fit, auto-transpose (items across top, fields down left), banded explicit `| transpose`, stacked vertical fallback / explicit `| vertical`, and explicit `| wide` across `renderList` and `renderMapOfMaps`, leaving `json`/`yaml`/`ndjson`/`raw` invariant.
4. Append `| transpose` to Stage 1's `internal/component/command/commandtest/commandtest.go` (`CheckCommandPayloadContract`) and add unit tests in `pipe_table_test.go`, `render_records_test.go`, and `commandtest/payload_contract_test.go`.

### Phase 4: Terminal width plumbing (`cli`, `ssh`, `cmd/ze`) and lazy server propagation (`plugin/server`)
1. Interactive CLI (`internal/component/cli/model.go`, `model_mode.go`): pass `RenderOptions{Width: m.width}` into pipe rendering.
2. SSH client & server (`internal/component/cli/sshclient/terminal.go`, `client.go`, `answer.go`, `internal/component/ssh/session.go`, `ssh.go`, `answer.go`): declare `EnvCLIWidth` (`ZE_CLI_WIDTH`) in `sshclient/terminal.go`; send `EnvCLIWidth` via `session.Setenv` in `ExecCommandStream` and `execCommandContext` (`ExecCommand`) only when stdout is a TTY; validate `ZE_CLI_WIDTH` (`1..10000`, reject duplicates/invalid values) via `execCLIWidth` in `session.go` on both `routeSSHExec` (`execMiddleware`) and `routeInteractiveSSH` (`parseSessionRequest`); prefer `pty.Window.Width` when a PTY is attached and forward `RenderOptions{Width: width}` into BOTH `ProcessPipesDefaultFormatCheckedWithOptions` (`writeExecAnswer`) and `writeExecRecords` -> `command.RenderRecordsWithOptions`.
3. Local commands & `ze pipe` (`internal/component/command/local_data.go`, `internal/component/cli/client/main.go`, `cmd/ze/ze_core_pipe.go`): read `term.GetSize` on TTY stdout in `cli/client` and `cmd/ze`, wire it into `ServeLocalWithOptions`, `RegisterStdoutWidthFunc` (for `RenderLocalAnswer`), and `ze pipe` (`ApplyPipesWithOptions`); update `pipeUsage` example in `cmd/ze/ze_core_pipe.go` from `display` to `select`.
4. Plugin server (`internal/component/plugin/server/command.go`): forward `pipePartition.renderDepth` and `didGet` from `partitionPipeChain` into rendering alongside `pipePartition.declared` sent to builtin and plugin handlers.
5. Add unit tests (`model_pipe_width_test.go`, `answer_width_test.go`, `dispatch_pipe_chain_test.go`, `ze_core_pipe_test.go`).

### Phase 5: Grouped Tab completion and field-name argument completion
1. Update `internal/component/command/completer.go`:
   - Add `Group string` on `Suggestion` and order `completePipeForCommand` into the 4 groups (views & branches -> filters & search -> shaping & orientation -> formats).
   - Extend `completePipeArg` (and `completeDisplayFields` renamed for `select`/`hide`/field completion) for `select`, `hide`, `get`, `where` (fields + 8 operators), `sort` (fields + `desc`/`asc`), and `limit` (declared keys via `completePipeKeys`).
2. Propagate `Group` through `internal/component/cli/completer_command.go` (`Completion.Group`) without altering returned order.
3. Add completion tests in `internal/component/command/completer_test.go`.

### Phase 6: Migrate `summary` aliases and sweep all `| display` -> `| select` callers, tests, demos, and docs
1. Convert `show bgp` / `show bgp family` `summary` (`internal/component/bgp/plugins/cmd/peer/peer.go`) from `Alias` to a declared `summary` override emitting the exact same 12 router/table aggregate fields plus compact 19-column `peers` table (keeping `test/ui/alias-summary.ci` intact), and update `show bgp` `peers` alias expansion to `"select peers"`. Convert `show bgp rpki` `summary` (`internal/component/bgp/plugins/rpki/rpki.go`) from `PipeDecl` alias to a declared `summary` override emitting its 7 scalar `summaryFieldNames` and skipping `cache-servers` serialization.
2. Obtain `ze-test-judge` approval for existing test updates (`display` -> `select`, `catalog_test.go` `summary` override, `alias_test.go` `wide`/`summary` synthetic names, `plugin_fixture_11_alias.go`).
3. Update all remaining Go tests/fixtures, `internal/le/site/terminaldemo/validate_runtime.go` + `testdata/`, `.ci` files, `test/web/cli-session-format.wb`, and `demos/terminal/zefs-config/demo.tape` + `transcript.txt`.
4. Add `test/ui/pipe-stage2-operators.ci` covering all new Stage 2 operators end to end against a real daemon.
5. Update all 10 documentation pages listed in the Documentation Update Checklist and regenerate `docs/features/pipe-operators.generated.md` via `./le doc yang-contract update`.
6. Run scoped verification commands:
   - `./le test unit pkg path ./internal/component/command/...`
   - `./le test unit pkg path ./internal/component/cli/...`
   - `./le test unit pkg path ./internal/component/ssh/...`
   - `./le test unit pkg path ./internal/component/plugin/server/`
   - `./le test unit pkg path ./internal/component/bgp/plugins/cmd/peer/`
   - `./le test unit pkg path ./internal/component/bgp/plugins/rpki/`
   - `./le test unit pkg path ./cmd/ze/`
   - `./le test unit pkg path ./internal/le/cli/catalog/`
   - `./le test unit pkg path ./internal/le/doc/yangcontract/`
   - `./le test unit pkg path ./internal/le/site/terminaldemo/`
   - `./le plugin declarations check`
   - `./le cli grammar`
   - `./le cli dispatch check`
   - `./le doc check all`
   - `./le test ui` and `./le test plugin`

### Critical Review Checklist
- [x] Every new operator is registered in `pipeCatalog` with exact `Class`, `Arg`, `Repeat`, `Shapes`, `Override`, and `Group` metadata.
- [x] Zero remaining operational `| display` or `pipeDisplay` references anywhere in production code, tests, aliases, demos, or docs.
- [x] `formatOperatorNames()` filters by `op.Renders()` so orientation modifiers never enter `--format`.
- [x] `show bgp | summary`, `show bgp family <afi> <safi> | summary`, `show bgp | peers`, and `show bgp rpki | summary` produce byte-identical JSON before and after migration.
- [x] `| json`, `| yaml`, `| ndjson`, and `| raw` are completely invariant across terminal widths, depth settings, and orientation modifiers.
- [x] `renderDepth` and `didGet` survive `partitionPipeChain` when a command declares `get`/`depth`/`recursive`.
- [x] `ZE_CLI_WIDTH`, `depth <n>`, `get` path depth, and `where ~` regex length are strictly bounded and validated.
- [x] `commandtest.CheckCommandPayloadContract` exercises `| transpose`.

### Deliverables Checklist
- [x] `| select` replacing `| display` outright + `| hide`
- [x] `| get <field[.sub]>` + updated multi-list `rowOperatorRefusal`
- [x] `| where <field> <op> <value>`, `| exclude <text>`, `| sort <field> [desc|asc]`
- [x] Standard overridable `| status` and `| summary` + migrated `show bgp`/`show bgp rpki` overrides
- [x] Depth-limited nested summaries + `| depth <n>` + `| recursive` + lazy handler propagation (`PipeDepth`, `PipeGetPaths`)
- [x] Terminal width plumbing (CLI, SSH PTY/`ZE_CLI_WIDTH`, local TTY `ze pipe`) + auto-fit/auto-transpose/vertical fallback + explicit `| transpose`, `| vertical`, `| wide`
- [x] 4-group Tab completion + field/operator/direction argument completion
- [x] `| transpose` added to Stage 1's `commandtest` contract helper
- [x] Docs updated and `docs/features/pipe-operators.generated.md` regenerated

### Security Review Checklist
- [x] `ZE_CLI_WIDTH` SSH env var strictly validated (`1..10000`, ASCII digits only, duplicates refused) to prevent memory exhaustion or infinite banding loops from untrusted SSH clients.
- [x] `| where <field> ~ <pattern>` uses linear-time Go RE2 (`regexp.Compile`) with a 256-byte pattern cap to prevent ReDoS.
- [x] `| depth <n>` bounded to `1..64` and `| get <path>` bounded to 32 segments to prevent stack exhaustion on crafted inputs.
- [x] No `$it` / expression eval / arbitrary code execution path introduced in `| where`.
- [x] `| save` remains the sole `LocalOnly` operator; daemon-expanded SSH/web chains never write local files.

### Failure Routing
- If `./le plugin declarations check` fails on `bgp-rpki`, verify `pipeDecls()` in `internal/component/bgp/plugins/rpki/rpki.go` is the single source for both `registry.Registration.Pipes` and `sdk.Registration.Pipes`.
- If `./le cli grammar` fails after renaming `display` -> `select` or adding `summary` overrides, check Stage 1's `CheckPipeAliasFields` (`internal/component/command/grammar`) and `display`/`summary` debt entries.
- If `./le doc check all` fails on `pipe-operators.generated.md` or source anchors, run `./le doc yang-contract update` and verify updated symbol names in `<!-- source: -->` comments.

## Design Insights
- Separating `structuredShapes` (`doc`/`map`/`tab`) from `rowShapes` (`map`/`tab`) inside `ClassData` lets tree operators (`get`, `status`, `summary`, `depth`, `recursive`) participate in the exact same catalog, override, and `ShapeBlob`-refusal rules without making them `ClassGlobal`.
- Recording `renderDepth` and `didGet` on `pipePartition` before removing declared operations solves the subtle impedance mismatch between server-side lazy materialization and client/server-side human rendering depth in one place.

## Owned journal rows
None.

## Key Design Decisions
| Decision | Rationale |
|----------|-----------|
| Outright rename `display` -> `select` with zero alias | Mandated by owner ruling of 2026-12-07 (pre-release, one name per concept) |
| Convert `show bgp`/`show bgp family`/`show bgp rpki` `summary` from `Alias` to declared `summary` override | Preserves `checkAlias` collision ban with `knownPipeOps`, keeps identical JSON/text answers (`show bgp` keeps aggregates + compact `peers` table; `show bgp rpki` keeps its 7 scalar counters and skips `cache-servers` serialization) |
| Reuse `rpc.ExecuteCommandInput.Pipe` for lazy `get`/`depth`/`recursive` propagation | Zero wire or YANG schema changes; works uniformly across builtin and external plugins |
| Default depth caps: `1` for multi-row tables, `2` for a single vertical record | Keeps single-record nested views readable and existing tests passing while eliminating nested table-in-table and JSON-in-cell clutter |
| `width == 0` (non-TTY) defaults to unbounded horizontal (pending Choice C-1) | Prevents corrupting piped scripts, REST/MCP/gRPC, browser `<pre>`, and existing wide `.ci` tests |
| Linear-time RE2 for `where ~` with 256-byte cap | Handles both plain substrings and regex patterns safely without ReDoS risk |

## Known Limitations
- Automatic horizontal/transpose/vertical fitting applies only when a terminal width is available (interactive CLI, SSH PTY, TTY `sshclient`, or local TTY); non-TTY callers must pass explicit `| transpose` or `| vertical` if they want non-horizontal output (unless Choice C-1 selects a fixed non-TTY cap).
- Generic `| status` and `| summary` operate purely on the JSON tree returned by a command; commands that want domain-specific rollups or server-side lazy evaluation declare overrides in Stage 3 (`spec-show-bgp-structured-tree.md`, `spec-cli-command-rationalization-families.md`).
- Dynamic field completion after `| get <sub-branch> | select <Tab>` cannot infer sub-branch fields beyond the top-level command's declared `ColumnOrder` until Stage 3 registers per-branch column metadata if needed.

## Checklist
- [x] Research complete and state digest written
- [x] `./le spec design check` clean except missing judge verdict
- [x] Design judge review completed
- [x] Owner approval on design and Choice C-1
- [x] Implementation complete and all unit/functional tests green
- [x] Review Gate clean and spec closed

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

---

## Implementation Summary

### What Was Implemented
All 6 phases landed atomically in commit `27e2b837c3` (`feat(command): add Stage 2 pipes, width/depth renderer, completion`, 131 files, `Spec-work: cli-pipe-column-modifiers`):
- **Phase 1 (Catalog, parser, validators, `display` -> `select`):** Updated `internal/component/command/pipe_catalog.go` (`pipeCatalog` expanded from 17 to 29 operators: `select` replacing `display` plus `hide`, `get`, `where`, `exclude`, `sort`, `status`, `summary`, `depth`, `recursive`, `transpose`, `vertical`, `wide`; added `structuredShapes`, `overrideDocument`, `overrideStructured`, `PipeCompletionGroup`), `internal/component/cli/client/main.go` (`formatOperatorNames` filtering via `op.Renders()`), `pipe.go` (`RenderOptions`, `*WithOptions` wrappers, `validateKnownPipeArguments`, `validateMutualExclusions`, `validateDeclaredShapeAfterGet`, `rowOperatorRefusal`), `pipe_partition.go` (`renderDepthInOps`, `didGet`, `CheckOverrideAnswer` for `overrideDocument`/`overrideStructured`), `pipe_filter.go` (`PipeDepth`, `PipeGetPaths`), `dispatch_line.go`, `stream_line.go`, and `render_counted_document.go`.
- **Phase 2 (Generic data operators):** Renamed `parseDisplay`/`applyDisplaySelect`/`narrowDisplay` to `parseSelect`/`applySelect`/`narrowSelect` and implemented `applyHide` / `hideRecordFields` / `deleteDotPath` (`pipe_columns.go`, `pipe_records.go`); implemented `parseWhere`/`evalWhereRow`/`applyWhere`/`applyEventWhere`/`applyExclude`/`applyEventExclude`/`parseSort`/`applySort`/`lookupFieldValue`/`comparePipeValues`/`parsePipeNumber`/`parsePipeDuration` (`pipe_where_sort.go`); implemented `validateGetOp`/`applyGet`/`applyStatus`/`applySummary` (`pipe_tree_ops.go`).
- **Phase 3 (Depth summaries, width-aware renderer, Gate 4 `transpose`):** Implemented `pipe_table_layout.go` (`defaultTableMaxDepth = 1`, `defaultRecordMaxDepth = 2`, `maxRecursiveRenderDepth = 128`, `displayWidth`, `summarizeMap`, `summarizeSlice`, `renderTableMatrix`, `renderAutoFitMatrix` honoring Choice C-1(a) unbounded `width == 0`, `renderTransposedMatrix` with horizontal banding, `renderVerticalBlocks`), updated `pipe_table.go` and `render_records.go` (`RenderRecordsWithOptions`, `requiresDocumentPipeline`), and appended `pipeFormatTranspose` to `shippedRenderers` in `internal/component/command/commandtest/payload_contract.go`.
- **Phase 4 (Terminal width & lazy propagation):** Wired `m.width` in `internal/component/cli/model_mode.go`; wired TTY `ZE_CLI_WIDTH` (`EnvCLIWidth`, `CLIWidthMin=1`, `CLIWidthMax=10000`, `sendCLIWidth`) in `internal/component/cli/sshclient/{terminal,answer,client}.go`; added `execCLIWidth`/`parseASCIIWidth`/`execRenderWidth` in `internal/component/ssh/{session,ssh,answer}.go` feeding both `ProcessPipesDefaultFormatCheckedWithOptions` and `RenderRecordsWithOptions`; wired `ServeLocalWithOptions` and `RegisterStdoutWidthFunc` (`local_data.go`, `cli/client/{main,register}.go`) and `pipeStdoutWidth` (`cmd/ze/ze_core_pipe.go`); enforced `checkOverrideAnswer` on subsystem and plugin dispatches (`internal/component/plugin/server/command.go`).
- **Phase 5 (Grouped Tab completion):** Added `Suggestion.Group` / `contract.Completion.Group`, `pipeCompletionGroupForEntry`, 4-group ordering in `completePipeForCommand`, and `completeCommandFields`/`completeWhereArg`/`completeSortArg` in `internal/component/command/completer.go` and `internal/component/cli/completer_command.go`.
- **Phase 6 (`summary` overrides, sweep, demos, functional test, docs):** Converted `show bgp`/`show bgp family` `summary` (`internal/component/bgp/plugins/cmd/peer/{peer,summary}.go`) and `show bgp rpki` `summary` (`internal/component/bgp/plugins/rpki/rpki.go`) from aliases to declared `summary` overrides; updated `peers` alias to `"select peers"`; retired 7 RPKI `RulePipeAliasField` entries in `internal/le/cli/grammar/displaydebt.go`; updated `internal/le/site/terminaldemo/validate_runtime.go`, `demos/terminal/zefs-config/{demo.tape,transcript.txt}`, 27 Go test/fixture suites, 9 `.ci` files, `test/web/cli-session-format.wb`, and added `test/ui/pipe-stage2-operators.ci`.

### Bugs Found/Fixed
- `internal/component/plugin/server/command.go`: `dispatchSubsystem` and `dispatchPlugin` previously did not invoke `checkOverrideAnswer` on declared pipe overrides; added the check so `overrideDocument` and `overrideStructured` are enforced identically on builtin, subsystem, and plugin handlers (`TestServerPropagatesDeclaredZoomAndDepthToHandlerAndRenderer`).
- `internal/component/command/render_records.go`: streamed record chains containing whole-collection Stage 2 operators (`sort`, `get`, `status`, `summary`) needed to collapse to the document pipeline (`requiresDocumentPipeline`) with default format appended; covered by `TestRenderRecordsWithOptionsWidthDepthAndOrientation`.
- `internal/component/command/render_counted_document.go`: `countedDocumentLastSelection` updated to include `pipeExclude`, `pipeWhere`, `pipeGet`, `pipeStatus`, `pipeSummary`, and `applyRenderModifiers` applied to `style` so counted documents keep orientation and depth modifiers.

### Documentation Updates
- Updated all 10 documentation pages + `features/plugin-declared-pipe-aliases.md` + `demos/terminal/zefs-config/{demo.tape,transcript.txt}` and regenerated `docs/features/pipe-operators.generated.md` in commit `27e2b837c3`:
  - `docs/features/pipe-operators.generated.md` (regenerated from `pipeCatalog` via `./le doc yang-contract update`)
  - `docs/architecture/api/commands.md` (replaced `| display` with `| select`, documented all 12 new operators, `structuredShapes`, `ZE_CLI_WIDTH`, `renderDepth`/`didGet`, source anchors)
  - `docs/architecture/cli/output-and-pipes.md` (updated status table to Shipped, added anchors to `pipe_tree_ops.go`, `pipe_where_sort.go`, `pipe_table_layout.go`, `completer.go`)
  - `docs/architecture/cli/command-completion.md` (documented 4-group completion and field/operator/direction suggestions with `completer.go` anchors)
  - `docs/features/formatting.md`, `docs/guide/command-reference.md`, `docs/guide/healthcheck.md`, `docs/guide/rpki.md`, `docs/guide/plugins.md`, `docs/plugin-development/commands.md`, `features/plugin-declared-pipe-aliases.md` (replaced `| display` with `| select`, documented `summary` override and `PipeDepth`/`PipeGetPaths` helpers with source anchors)
- Wrote operator news fragment `website/changes/fragments/cli-pipe-column-modifiers.md` (`./le doc ste check`: `OK -- no habit grew in 1 changed document(s)`).
- Cleared spec path citations to bare stem `spec-cli-pipe-column-modifiers` in `plan/post-release/features/spec-show-bgp-structured-tree.md`, `plan/post-release/features/spec-cli-command-rationalization-families.md`, and `plan/release/fixes/spec-show-bgp-rib-best-row-top-level-fields.md`.
- `./le --name stage2 doc check all`: `Documentation tests PASSED` (0 drift, 582 YANG commands validated, 3184 digest anchors resolved).

### Deviations from Plan
- New test files in `internal/component/command/`, `internal/component/plugin/server/`, `internal/component/bgp/plugins/`, `internal/component/cli/`, and `cmd/ze/` use `*_stage2_test.go` / `*_transpose_test.go` / `*_group_test.go` / `cli_width_test.go` filenames alongside existing test files to avoid editing unrelated test files owned by concurrent sessions; all planned test assertions and symbols are present.
- `internal/component/managed/cmd_{alarms,devices,reports}_test.go` (3 test files updated from `display` to `select`) could not be executed in the shared checkout due to an unrelated sibling session compile error in `internal/component/managed/client_chain_test.go` and `report_test.go`; `gopls check` and `./le go style check` passed cleanly on all 3 Stage 2 files.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | | | | |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| 1. Column selection (`select` replacing `display` outright) and exclusion (`hide`) | Done | `internal/component/command/pipe_catalog.go:478-481`, `pipe_columns.go:85-100,226-260,716-861`, `pipe_records.go` | Zero operational `\| display` callers remain |
| 2. Sub-tree zooming (`get <field[.sub]>`) & multi-list `rowOperatorRefusal` | Done | `internal/component/command/pipe_tree_ops.go:23-177`, `pipe.go:1173-1238,1577-1600` | Clears declared shape after `get`; suggests `\| get <list-key> \| <op>` |
| 3. Field-aware filtering (`where`), negated search (`exclude`), and row sorting (`sort`) | Done | `internal/component/command/pipe_where_sort.go:106-1039` | 8 operators, RE2 256-byte cap, exact `json.Number` 64-bit math, duration comparator, missing values last |
| 4. Standard overridable `status` and `summary` + `show bgp`/`show bgp rpki` overrides | Done | `internal/component/command/pipe_tree_ops.go:231-454`, `internal/component/bgp/plugins/cmd/peer/{peer,summary}.go`, `internal/component/bgp/plugins/rpki/rpki.go` | `overrideDocument` enforced; `rpki` skips `cache-servers` serialization |
| 5. Depth-limited nested summaries, `depth <n>`, `recursive`, and lazy propagation | Done | `internal/component/command/pipe_table_layout.go:20-74,278-445`, `pipe_partition.go`, `pipe_filter.go:268-305`, `plugin/server/command.go` | Default depth 1 (tables) / 2 (single record); `renderDepth`/`didGet` preserved across partition |
| 6. Screen-width fitting, orientation (`transpose`/`vertical`/`wide`), and width plumbing | Done | `internal/component/command/pipe_table_layout.go:76-276`, `render_records.go`, `local_data.go`, `cli/model_mode.go`, `cli/client/{main,register}.go`, `cli/sshclient/{terminal,answer,client}.go`, `ssh/{session,ssh,answer}.go`, `cmd/ze/ze_core_pipe.go` | Choice C-1(a) unbounded `width == 0`; `ZE_CLI_WIDTH` validated `1..10000`; structured formats invariant |
| 7. Grouped 4-group Tab completion + field/operator/direction argument completion | Done | `internal/component/command/completer.go`, `internal/component/cli/completer_command.go`, `internal/component/cli/contract/contract.go` | 4 groups (`view`, `filter`, `shape`, `format`) + field/op/dir suggestions |
| 8. Stage 1 `commandtest` contract helper extended with `\| transpose` | Done | `internal/component/command/commandtest/payload_contract.go:22,29,511-533` | `shippedRenderers` includes `transpose` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestStage2SelectAndHideColumns` (`pipe_stage2_test.go`), `pipe_columns_test.go`, `test/ui/pipe-stage2-operators.ci` seq 3, 4, 24 | `\| display` refused; zero operational callers left |
| AC-2 | Done | `TestGetPathExtractionAndChaining` (`pipe_get_status_summary_test.go`), `test/ui/pipe-stage2-operators.ci` seq 5, 6 | `validateDeclaredShapeAfterGet` resets shape; `rowOperatorRefusal` suggests `\| get` |
| AC-3 | Done | `TestWhereParsingAndValidation`, `TestWhereOperatorsNumericDurationNestedAndMissing`, `TestExcludeNegatesMatch`, `TestSortStableNumericDurationAndMissingLast`, `TestJSONNumberPreservedThroughWhereAndSort` (`pipe_where_sort_test.go`), `test/ui/pipe-stage2-operators.ci` seq 7-15 | Exact 64-bit integer precision via `pipeNumber`/`big.Float` |
| AC-4 | Done | `TestGenericStatusAndSummary` (`pipe_get_status_summary_test.go`), `TestBgpSummaryRegisteredAsOverrideAndPeersAsSelectAlias`, `TestBgpSummaryOverrideAndPeersAliasEndToEnd` (`peer/summary_override_stage2_test.go`), `TestRPKISummaryDeclaredAsPipeOverride`, `TestRPKISummaryOverrideOmitsCacheServers` (`rpki/rpki_summary_override_stage2_test.go`), `test/ui/pipe-stage2-operators.ci` seq 16-18, `test/ui/alias-summary.ci` | `ShapeBlob` refuses `status`/`summary` |
| AC-5 | Done | `TestPipeTableDepthSummariesAndExpansion`, `TestRenderRecordsWithOptionsWidthDepthAndOrientation` (`pipe_table_stage2_test.go`), `TestStage2DepthMutualExclusionAndPartitionHelpers` (`pipe_stage2_test.go`), `TestServerPropagatesDeclaredZoomAndDepthToHandlerAndRenderer` (`plugin/server/dispatch_pipe_chain_stage2_test.go`), `test/ui/pipe-stage2-operators.ci` seq 19-20 | `depth` `1..64`, `recursive` capped at 128, mutual exclusion enforced |
| AC-6 | Done | `TestPipeTableWidthAutoFitAndOrientations`, `TestDisplayWidthANSIAndUTF8`, `TestRenderRecordsWithOptionsWidthDepthAndOrientation` (`pipe_table_stage2_test.go`), `TestModelPassesTerminalWidthToPipeRenderer` (`cli/model_pipe_width_test.go`), `TestExecClientsSendCLIWidthOnlyOnTTY` (`sshclient/cli_width_test.go`), `TestSSHExecForwardsPTYAndEnvWidthToPipeRenderer` (`ssh/answer_width_test.go`), `TestZePipeAcceptsSelectAndWidthOptions` (`cmd/ze/ze_core_pipe_stage2_test.go`), `test/ui/pipe-stage2-operators.ci` seq 21-23 | Choice C-1(a) unbounded `width == 0`; `formatOperatorNames` excludes orientation ops |
| AC-7 | Done | `TestGroupedPipeCompletionOrderAndGroups`, `TestCompleteSelectAndHideFields`, `TestCompleteGetFields`, `TestCompleteWhereFieldsAndOperators`, `TestCompleteSortFieldsAndDirections`, `TestCompleteLimitKeysAndUndeclaredColumnsOfferNothing` (`completer_stage2_test.go`), `TestCommandCompleterPropagatesGroupAndOrder` (`cli/completer_command_group_test.go`) | 4 groups in exact order; alphabetical within group |
| AC-8 | Done | `TestCheckCommandPayloadContractIncludesTranspose` (`commandtest/payload_contract_transpose_test.go`) | `shippedRenderers` validates `transpose` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Catalog 29-op contracts & `RenderOperatorReference` | Done | `internal/component/command/pipe_catalog_test.go`, `pipe_stage2_test.go` (`TestStage2CatalogContracts`) | Verified |
| `select`, `hide`, `fill`, legacy `display` refusal | Done | `internal/component/command/pipe_columns_test.go`, `pipe_stage2_test.go` (`TestStage2SelectAndHideColumns`) | Verified |
| `where`, `exclude`, `sort`, 64-bit `json.Number`, durations | Done | `internal/component/command/pipe_where_sort_test.go` (5 tests) | Verified |
| `get`, `status`, `summary`, `rowOperatorRefusal` | Done | `internal/component/command/pipe_get_status_summary_test.go` (2 tests) | Verified |
| Depth summaries, width auto-fit, orientations, ANSI/UTF-8, `RenderRecordsWithOptions` | Done | `internal/component/command/pipe_table_stage2_test.go` (4 tests), `pipe_table_test.go`, `render_records_test.go` | Verified |
| `PipeDepth`, `PipeGetPaths`, `partitionPipeChain`, `CheckOverrideAnswer` | Done | `internal/component/command/pipe_partition_test.go`, `pipe_stage2_test.go` | Verified |
| 4-group Tab completion & field/operator/direction completion | Done | `internal/component/command/completer_stage2_test.go` (6 tests), `completer_test.go`, `cli/completer_command_group_test.go` | Verified |
| `formatOperatorNames`, interactive CLI `m.width`, `sshclient` TTY width, SSH PTY/`ZE_CLI_WIDTH` | Done | `cli/client/main_test.go`, `cli/model_pipe_width_test.go`, `cli/sshclient/cli_width_test.go`, `ssh/answer_width_test.go` | Verified |
| Plugin server lazy propagation & override enforcement | Done | `internal/component/plugin/server/dispatch_pipe_chain_stage2_test.go` | Verified |
| BGP & RPKI `summary` overrides | Done | `bgp/plugins/cmd/peer/summary_override_stage2_test.go`, `bgp/plugins/rpki/rpki_summary_override_stage2_test.go` | Verified |
| `commandtest` `\| transpose` & offline `ze pipe` | Done | `commandtest/payload_contract_transpose_test.go`, `cmd/ze/ze_core_pipe_stage2_test.go` | Verified |
| Functional `.ci` & `.wb` suites | Done | `test/ui/pipe-stage2-operators.ci` (new), 9 updated `.ci` files, `test/web/cli-session-format.wb` | End-to-end live daemon proof |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/command/*` (all declared subsystem files) | Done | Committed in `27e2b837c3` |
| `internal/component/cli/*` (client, model, completer, contract, sshclient) | Done | Committed in `27e2b837c3` |
| `internal/component/ssh/*` (`session.go`, `ssh.go`, `answer.go`, tests) | Done | Committed in `27e2b837c3` |
| `internal/component/plugin/server/*` (`command.go`, tests) | Done | Committed in `27e2b837c3` |
| `internal/component/bgp/plugins/{cmd/peer,rpki}/*` | Done | Committed in `27e2b837c3` |
| `cmd/ze/ze_core_pipe*.go` & `internal/le/site/terminaldemo/validate_runtime.go` | Done | Committed in `27e2b837c3` |
| 10 doc pages, `docs/features/pipe-operators.generated.md`, `features/plugin-declared-pipe-aliases.md`, `demos/terminal/zefs-config/*` | Done | Committed in `27e2b837c3` |
| `internal/le/cli/grammar/displaydebt.go` & `internal/component/command/grammar/display_gates.go` | Done | Committed in `27e2b837c3` (7 RPKI alias-field debt rows retired) |
| `website/changes/fragments/cli-pipe-column-modifiers.md` | Done | Created in closure Commit A; STE clean |

### Audit Summary
- **Total items:** 37 (8 Task requirements, 8 ACs, 12 TDD test groups, 9 subsystem/file groups)
- **Done:** 37
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 minor recorded deviations (stage2 test file naming; `managed` package tests blocked by unrelated sibling compile error while `gopls check` / style check passed)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| 1. Rename `\| display` to `\| select` outright and add `\| hide` | Functional `.ci` + unit tests + repo grep | `test/ui/pipe-stage2-operators.ci` seq 3, 4, 24 (`select`, `hide`, `display` exit 1 refusal); `TestStage2SelectAndHideColumns` (`pipe_stage2_test.go`); `git grep -E 'pipeDisplay\|\| display\b'` confirmed 0 live operational callers |
| 2. Add `\| get <field[.sub]>` and update multi-list `rowOperatorRefusal` | Functional `.ci` + unit tests | `test/ui/pipe-stage2-operators.ci` seq 5, 6 (`show bgp \| get router-id`, `show bgp \| get peers \| sort name asc \| get 0.name`); `TestGetPathExtractionAndChaining` (`pipe_get_status_summary_test.go`) |
| 3. Add `\| where`, `\| exclude`, and `\| sort` with numeric/duration awareness | Functional `.ci` + unit tests | `test/ui/pipe-stage2-operators.ci` seq 7-15 (`=`, `==`, `!=`, `~`, `>`, `<`, `exclude`, `sort desc`/`asc`); `pipe_where_sort_test.go` (5 tests covering 64-bit `json.Number`, durations, RE2 cap, missing values last) |
| 4. Register standard overridable `\| status` and `\| summary` + migrate `show bgp` & `show bgp rpki` overrides | Functional `.ci` + unit tests | `test/ui/pipe-stage2-operators.ci` seq 16-18, `test/ui/alias-summary.ci`; `TestBgpSummaryOverrideAndPeersAliasEndToEnd` (`peer/summary_override_stage2_test.go`), `TestRPKISummaryOverrideOmitsCacheServers` (`rpki/rpki_summary_override_stage2_test.go`) |
| 5. Add depth-limited nested summaries, `\| depth <n>`, `\| recursive`, and lazy propagation | Functional `.ci` + unit tests | `test/ui/pipe-stage2-operators.ci` seq 19-20 (`depth 1` -> `3 items`, `recursive` -> full expansion); `TestPipeTableDepthSummariesAndExpansion` (`pipe_table_stage2_test.go`), `TestServerPropagatesDeclaredZoomAndDepthToHandlerAndRenderer` (`plugin/server/dispatch_pipe_chain_stage2_test.go`) |
| 6. Plumb terminal width across CLI/SSH/`ze pipe` and implement auto-fit, auto-transpose, vertical fallback, and orientation modifiers | Functional `.ci` + unit tests | `test/ui/pipe-stage2-operators.ci` seq 21-23 (`transpose`, `vertical`, `wide`); `TestPipeTableWidthAutoFitAndOrientations`, `TestRenderRecordsWithOptionsWidthDepthAndOrientation` (`pipe_table_stage2_test.go`), `TestModelPassesTerminalWidthToPipeRenderer` (`cli/model_pipe_width_test.go`), `TestExecClientsSendCLIWidthOnlyOnTTY` (`sshclient/cli_width_test.go`), `TestSSHExecForwardsPTYAndEnvWidthToPipeRenderer` (`ssh/answer_width_test.go`), `TestZePipeAcceptsSelectAndWidthOptions` (`cmd/ze/ze_core_pipe_stage2_test.go`) |
| 7. Group Tab completion into 4 functional groups and offer field/operator/direction suggestions | Unit + PTY functional tests | `completer_stage2_test.go` (6 tests), `TestCommandCompleterPropagatesGroupAndOrder` (`cli/completer_command_group_test.go`), `test/ui/display-fill-completion.ci` |
| 8. Extend Stage 1 `commandtest` contract helper with `\| transpose` | Unit test | `TestCheckCommandPayloadContractIncludesTranspose` (`internal/component/command/commandtest/payload_contract_transpose_test.go`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | All agreed Stage 2 scope (AC-1..AC-8, Choice C-1(a)) is implemented and committed in `27e2b837c3`. | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/cli-pipe-column-modifiers-26e5fe50-ed3b-479b-b688-37baa1bcf4da.md` |
| `./le spec review check` | clean (`115` code files in `27e2b837c3` hash-pinned via immutable blobs; `./le spec review check` OK on all 113 clean working-tree files and exact SHA-256 match confirmed for `peer.go` `65f08dcb...` and `summary.go` `dddcd686...` at `27e2b837c3`) |
| Rounds | 1 |
| Reviewer lenses used | `/ze-review` (wiring, functional coverage, docs drift, Design documents lens, logic/edge-cases/security/allocation, 7-question `ze-go-style.md` pass) + `/ze-review-spec` (AC-1..AC-8, TDD plan, changed subsystems) |

### Run 1
| Reviewer | Verdict | Findings |
|----------|---------|----------|
| `/ze-review` (inline `ze-close` Run 1) | CLEAN | 0 BLOCKER, 0 ISSUE, 3 NOTE (`parseClockDuration` unbounded hours >2.5M in `pipe_where_sort.go:840`; historical `\| display` comments in `pipe_table.go`/`alias.go` and test-only `pipeOpDisplay` in `commandtest/payload_contract.go:23,398`; `managed` package tests unrunnable in shared checkout due to unrelated sibling compile error) |
| `/ze-review-spec` (inline `ze-close` Run 1) | CLEAN | 0 BLOCKER, 0 ISSUE, 0 NOTE (all 8 Task goals, AC-1..AC-8, 124 design rows, 10 doc pages, and functional `.ci` verified against `27e2b837c3`) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| none | - | 0 BLOCKER and 0 ISSUE in Run 1 | - | - |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/command/pipe_tree_ops.go` | Yes | `-rw-r--r-- 1 thomas thomas 11114 Dec  8 14:03 internal/component/command/pipe_tree_ops.go` |
| `internal/component/command/pipe_where_sort.go` | Yes | `-rw-r--r-- 1 thomas thomas 25528 Dec  8 14:03 internal/component/command/pipe_where_sort.go` |
| `internal/component/command/pipe_table_layout.go` | Yes | `-rw-r--r-- 1 thomas thomas 11245 Dec  8 14:02 internal/component/command/pipe_table_layout.go` |
| `internal/component/command/pipe_stage2_test.go`, `pipe_where_sort_test.go`, `pipe_get_status_summary_test.go`, `pipe_table_stage2_test.go`, `completer_stage2_test.go` | Yes | `ls -la`: 11738B, 13148B, 8467B, 21493B, 12006B |
| `internal/component/command/commandtest/payload_contract_transpose_test.go` | Yes | `-rw-r--r-- 1 thomas thomas 2828 Dec  8 12:57 internal/component/command/commandtest/payload_contract_transpose_test.go` |
| `internal/component/cli/model_pipe_width_test.go`, `completer_command_group_test.go`, `sshclient/cli_width_test.go` | Yes | `ls -la`: 4152B, 2024B, 2844B |
| `internal/component/ssh/answer_width_test.go`, `internal/component/plugin/server/dispatch_pipe_chain_stage2_test.go`, `cmd/ze/ze_core_pipe_stage2_test.go` | Yes | `ls -la`: 8734B, 7984B, 6570B |
| `internal/component/bgp/plugins/cmd/peer/summary_override_stage2_test.go`, `internal/component/bgp/plugins/rpki/rpki_summary_override_stage2_test.go` | Yes | `ls -la`: 7854B, 2461B |
| `test/ui/pipe-stage2-operators.ci` | Yes | `-rw-r--r-- 1 thomas thomas 8554 Dec  8 14:56 test/ui/pipe-stage2-operators.ci` |
| `website/changes/fragments/cli-pipe-column-modifiers.md` | Yes | `-rw-r--r-- 1 thomas thomas 2093 Dec  8 15:42 website/changes/fragments/cli-pipe-column-modifiers.md` (`./le doc ste check` OK) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | `select` replaces `display` outright; `hide` drops columns in declared order | `pipe_catalog.go:478-481` (`pipeSelect`, `pipeHide`); `pipe_columns.go:226,716` (`applySelect`, `applyHide`); `git grep -E 'pipeDisplay\|\| display\b'` confirmed 0 live operational callers; `test/ui/pipe-stage2-operators.ci` seq 3, 4, 24 |
| AC-2 | `get` zooms and resets parent `ShapeDoc`; multi-list refusal suggests `\| get` | `pipe_tree_ops.go:54` (`applyGet`); `pipe.go:1173` (`validateDeclaredShapeAfterGet`); `pipe.go:1580-1589` (`rowOperatorRefusal`); `pipe_get_status_summary_test.go` (`TestGetPathExtractionAndChaining`) |
| AC-3 | `where` (8 ops, RE2 256B cap, no `$it`/closures), `exclude`, `sort` (numeric/duration/64-bit `json.Number`) | `pipe_where_sort.go:247,421,456,504,564,621,685,710,896,948`; `pipe_where_sort_test.go` (5 tests) |
| AC-4 | Standard overridable `status`/`summary` + `show bgp`/`show bgp rpki` overrides | `pipe_catalog.go:454-457` (`overrideDocument`, `structuredShapes`); `pipe_tree_ops.go:231,385`; `peer/peer.go:126-135`, `peer/summary.go:266,374`; `rpki/rpki.go:1627-1632`; `summary_override_stage2_test.go`, `rpki_summary_override_stage2_test.go` |
| AC-5 | Depth caps 1/2, compact summaries, `depth` `1..64`, `recursive`, lazy `PipeDepth`/`PipeGetPaths` + `renderDepth`/`didGet` | `pipe_table_layout.go:23-29,66-74,280-445`; `pipe_partition.go` (`renderDepthInOps`, `didGet`); `pipe_filter.go:272,290`; `pipe_table_stage2_test.go`, `dispatch_pipe_chain_stage2_test.go` |
| AC-6 | Width plumbing (CLI/SSH PTY/`ZE_CLI_WIDTH`/local TTY/`ze pipe`), auto-fit/transpose/vertical, `formatOperatorNames` via `Renders()` | `pipe_table_layout.go:94-276`; `cli/client/main.go:100`; `cli/model_mode.go:217`; `sshclient/terminal.go:39-75`; `ssh/session.go:178-235`; `ssh/ssh.go:1028,1123,1193`; `ssh/answer.go:279`; `cmd/ze/ze_core_pipe.go:31,62` |
| AC-7 | 4-group Tab completion + field/operator/direction suggestions | `completer.go:101-298` (`pipeCompletionGroupForEntry`, `completePipeForCommand`, `completePipeArg`, `completeCommandFields`, `completeWhereArg`, `completeSortArg`); `cli/completer_command.go:49`; `completer_stage2_test.go` (6 tests) |
| AC-8 | Stage 1 `commandtest` checks `\| transpose` | `commandtest/payload_contract.go:22,29,511-533` (`shippedRenderers`, `isTextLikeRenderer`); `payload_contract_transpose_test.go` (`TestCheckCommandPayloadContractIncludesTranspose`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Live daemon over `ze cli -c` exercising `select`, `hide`, `get`, `where`, `exclude`, `sort`, `status`, `summary`, `depth`, `recursive`, `transpose`, `vertical`, `wide`, and retired `display` refusal | `test/ui/pipe-stage2-operators.ci` | Yes (read full 218-line file; seq 3-24 exercise all 13 operators + exit=1 refusal of `\| display`) |
| `show bgp \| summary` override & `\| peers` alias | `test/ui/alias-summary.ci`, `test/ui/alias-peers.ci` | Yes (updated in `27e2b837c3`) |
| `\| select` + `\| fill` + interactive PTY Tab completion | `test/ui/display-fill-completion.ci`, `display-fill-filtered-command.ci`, `display-fill-remainder.ci`, `display-fill-select.ci`, `pipe-operators.ci`, `pipe-review-entry-contracts.ci` | Yes (updated in `27e2b837c3`) |
| Plugin help catalog (`summary` override & `select`) and web CLI session format | `test/plugin/command-help-pipe-operations.ci`, `test/web/cli-session-format.wb` | Yes (updated in `27e2b837c3`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | All 37 test/fixture/golden updates carry `Test-judge:` trailers in commit `27e2b837c3`; `./le test weakened check base 27e2b837c3~1` reported 0 Stage 2 findings |
| A-2 | confirmed | Stage 1 `CheckCommandPayloadContract` existed at `internal/component/command/commandtest/payload_contract.go` and now includes `pipeFormatTranspose`; 7 RPKI alias-field rows removed from `internal/le/cli/grammar/displaydebt.go` |
| A-3 | confirmed | Choice C-1(a) approved by Thomas on 2026-12-08; `renderAutoFitMatrix` (`pipe_table_layout.go:116-119`) keeps `width <= 0` unbounded horizontal |
| A-4 | confirmed | `defaultTableMaxDepth = 1`, `defaultRecordMaxDepth = 2` (`pipe_table_layout.go:23-26`) preserve `TestApplyTableNested`/`TestApplyTableBGPCapabilities` and `show bgp` layout |
| A-5 | confirmed | `golang.org/x/term` already in `go.mod`; used in `cmd/ze/ze_core_pipe.go`, `cli/client/main.go`, and `cli/sshclient/terminal.go` with zero `go.mod` edits |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Generated pipe operator table (`docs/features/pipe-operators.generated.md`) | Regenerated in `27e2b837c3` from `pipe_catalog.go` `RenderOperatorReference`; verified by `./le --name stage2 doc check all` (PASSED) | Yes |
| Architecture & guide pages (10 pages + `features/plugin-declared-pipe-aliases.md` + `demos/terminal/zefs-config/*`) | Updated in `27e2b837c3` with `<!-- source: -->` anchors to `pipe_catalog.go`, `pipe_tree_ops.go`, `pipe_where_sort.go`, `pipe_table_layout.go`, `pipe_filter.go`, `completer.go`, `rpki.go`; `./le --name stage2 doc check all` PASSED (0 drift, 3184 digest anchors resolved) | Yes |
| Operator news fragment (`website/changes/fragments/cli-pipe-column-modifiers.md`) | Created with `spec: cli-pipe-column-modifiers`, `topic: CLI`, 6 fixed headings; `./le doc ste check file website/changes/fragments/cli-pipe-column-modifiers.md` passed (`OK -- no habit grew`) | Yes |
| Spec citation cleanup (`spec-show-bgp-structured-tree.md`, `spec-cli-command-rationalization-families.md`, `spec-show-bgp-rib-best-row-top-level-fields.md`) | Rewrote `plan/post-release/features/spec-cli-pipe-column-modifiers.md` to bare stem `spec-cli-pipe-column-modifiers` outside Stage 3/4 digest sections; verified by `git grep` + `./le spec citation check` | Yes |
| Doctor checks / RFC status / `ai/INDEX.md` / `ai/doors/` | No new runtime dependencies, no protocol/RFC wire changes, and existing `ai/INDEX.md` + `ai/doors/commands-cli.md` already cover CLI pipes (`git diff-tree 27e2b837c3` touches no `standards/rfc/` or runtime daemon socket/port/cert) | Yes |
