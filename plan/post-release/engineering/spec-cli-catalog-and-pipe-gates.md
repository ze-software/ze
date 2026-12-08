# Spec: cli-catalog-and-pipe-gates

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | tooling |
| Priority | P1 |
| Subsystem | evidence |
| Release reason | Tooling and automated command-quality gates; stops new command and pipe drift immediately without blocking first-release protocol work. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-08 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Upgrade Ze's generated command catalog, add a canonical command-example declaration channel across every help and published catalog surface, and add four automated enforcement gates so every existing and new operational command conforms to the structured-tree and pipe model (`docs/architecture/cli/output-and-pipes.md`, `plan/records/ruling-cli-structured-tree-and-pipes.md`).

Observed baseline at commit `ab1b1789a4` (639 visible commands; current checkout baseline `./le cli grammar`: 549 YANG commands checked, 347 R10 display commands checked, 35 roots, 201 `le` commands, 9,541 Go sources parsed):

- 239 of 385 `show`/`monitor` commands declare no `answer-shape`.
- 242 of 377 `show` commands declare no `column-orders`.
- Only 16 of 639 commands declare `address-fields`.
- 51 `show` commands bake view or filter words (`detail`, `brief`, `summary`, `status`, `statistics`, `stats`, `counters`, `all`, `errors`, `extended`, `scope`, host sections, OSPF LSA types) into the command path, and 57 take filter, selector, or paging arguments in the path (`name`, `limit`, `count`, `full`, `mode`, `view`, `address-family`).
- 20 commands declare ad-hoc single-key pipe names (`| peer`, `| name`, `| device`, `| plugin`, `| protocol`, `| subsystem`, `| operation`, `| kind`, `| severity`, `| hidden`, `| detail`) instead of `| limit <key> <value>`.
- `internal/le/cli/catalog/render.go` drops `Entry.Usage` and `Entry.ColumnOrders` (even though `catalog.go` already collects both), repeats four multi-line global-pipe boilerplate blocks on every piped command, and escapes every ASCII punctuation character in ordinary prose (`markdownLiteralProse`).

### Deliverables

1. **Improved `./le cli catalog` Markdown renderer (`internal/le/cli/catalog`) and synced surface validators (`internal/le/doc/yangcontract`):**
   - Render one shared top-level `## Pipe operators` Reference table derived from `command.PipeOperatorCatalog()` instead of repeating identical global-pipe prose and operator lists on every command. Keep per-command pipe availability qualifiers (`always`, `with-rows`, `when-streaming`, `local-only`) accurate and unflattened in one concise per-command summary line, followed by `Named chains:` and `Command-specific:` where present, and preserve `**Pipes:** not available` for unpiped commands.
   - Render `Usage` and declared `ColumnOrders` (the kebab-case field names operators pass to column and row operators) on every command detail section that declares them.
   - Replace over-escaping in `markdownLiteralProse` with targeted Markdown escaping so ordinary prose punctuation (`.`, `,`, `:`, `;`, `(`, `)`, `/`, `-`, `'`, `"`, `!`, `?`) renders cleanly while Markdown syntax characters (`\`, `` ` ``, `*`, `_`, `[`, `]`, `<`, `>`, `~`, leading block triggers, and `|` inside tables) remain safely escaped.
   - Update `internal/le/doc/yangcontract` (`validateGeneratedWikiCommandSurface`, `validateWikiPipeSupport`, `compareWikiCatalogProducer`, `command_render.go`) in lockstep so `./le doc check all` validates the new top-level operator table, `Usage`, `ColumnOrders`, targeted escaping, and canonical examples with zero coverage loss.

2. **Canonical command-example metadata across every help and published catalog surface:**
   - Add an exact-path, non-inheriting `command.CommandExample` declaration registry (`RegisterExamples`, `ExamplesForCommand`, `ValidateCommandExamples`, `PluginExamples`, `RegisterPluginExamples`, `UnregisterPluginExamples`, `Declared.Examples`) in `internal/component/command`, following the exact shape of `internal/component/command/failure.go`.
   - Extend the Stage 1 plugin protocol (`pkg/plugin/rpc` `CommandExampleDecl` on `CommandDecl`, `pkg/plugin/sdk` alias, `internal/core/ipc/yang/ze-plugin-engine.yang` `list examples`, and `internal/component/plugin/server` `validateExampleDecls` + `RegisterPluginExamples`/`UnregisterPluginExamples`) so compiled-in and external plugins declare examples on equal footing with built-in commands.
   - Render declared examples on every operator and published catalog surface: `show command help` / `system command help` (`internal/component/plugin/server` `BuildCommandHelp`), `ze help command` JSON and verbose output (`internal/plugins/help`), `ze <cmd> --help` (`cmd/ze/command_help_page.go`), the wiki Markdown catalog (`internal/le/cli/catalog`), and the website CLI Reference, detail pages, Markdown mirrors, and `llms.txt` (`internal/le/site`, verified by `TestEveryPublishedCatalogFieldReachesAReader`).
   - Validate every declared canonical example in `./le cli dispatch check` (`internal/le/cli/dispatch`) against the live command `Surface` and pipe validator (`command.ValidatePipes` / `partitionPipeChain`), and declare real canonical examples on commands owned by this spec's changed subsystems (`system command help` and `help command`) so live gates prove non-zero real examples end to end.

3. **Four automated gates with explicit debt ledgers:**
   - **Gate 1 — Display metadata (`M1`, `M2` in `internal/component/command/grammar` and `internal/le/cli/grammar`):** Every visible piped `show`/`monitor` command MUST declare `answer-shape` (`M1`), and every visible piped `show`/`monitor` command declaring `tab` or `map` MUST declare `column-orders` (`M2`). Seeded with current checkout debt in `displayMetadataDebt` using the Feeder 7 pattern; zero new violations allowed, fixed debt entries print `FIXED, delete this entry`.
   - **Gate 2 — Display path purity (`P1`, `P2` extending `R10` in `internal/component/command/grammar` and `internal/le/cli/grammar`):** Preserve existing zero-debt `R10` hard enforcement. Add `P1` forbidding path-baked view/modifier words (`detail`, `brief`, `summary`, `status`, `statistics`, `stats`, `counters`, `all`, `errors`, `extended`, `scope`) at non-root segments (token index >= 2) of visible non-computation `show`/`monitor` commands, and `P2` forbidding path-baked filter/selector/paging arguments (`name`, `id`, `address`, `peer`, `limit`, `count`, `full`, `mode`, `view`, `address-family`) on visible non-computation `show`/`monitor` commands. Seeded with current checkout debt in `displayPathDebt`; zero new violations allowed.
   - **Gate 3 — Pipe naming and alias parity (`N1`, `N2` in `internal/component/command/grammar` and `internal/le/cli/grammar`):** `N1` forbids ad-hoc single-key `ArgText` command pipes outside `| limit <key> <value>` and retired view/expansion pipe synonyms (`brief`, `full`, `all`, `stats`, `detail`), enforcing `| limit <key>` and standard view/expansion vocabulary (`status`, `summary`, `statistics`, `extensive`, `get`, `depth`, `recursive`). `N2` statically verifies every declared pipe alias expansion's projected field names are kebab-case and, when the command declares `column-orders`, exist in those declared column orders. Seeded with current checkout debt in `pipeNamingDebt`; zero new violations allowed.
   - **Gate 4 — Runtime payload-vs-declaration test helper (`internal/component/command/commandtest`):** Provide `AssertCommandPayloadContract` and pure `CheckCommandPayloadContract` verifying that a command's emitted JSON matches its declared `answer-shape`, uses a named list envelope for `tab`/`map` (no bare arrays and no identity-keyed maps), uses lowercase kebab-case keys recursively, matches declared `column-orders`, `address-fields`, and pipe alias projected fields against emitted keys, and renders cleanly through `| text`, `| table`, `| json`, and `| yaml` (Stage 2 `spec-cli-pipe-column-modifiers.md` appends `| transpose` once that operator is registered in `pipe_catalog.go`).

## Key Insights

- `internal/component/command/failure.go` already established the exact exact-path metadata registry, Stage 1 IPC YANG list, `Declared` join, `BuildCommandHelp`, `ze help command`, `cmd/ze/command_help_page.go`, wiki catalog, website CLI Reference, `llms.txt`, and `doc/yangcontract` validation architecture. Mirroring `failure.go` for `CommandExample` eliminates bespoke plumbing and keeps external and compiled-in plugins identical.
- `TestEveryPublishedCatalogFieldReachesAReader` (`internal/le/site/catalogfields_test.go`) AST-parses `commandEntry` in `internal/plugins/help/help_command.go` and refuses any published JSON field not rendered on the website CLI Reference, detail page, and Markdown mirrors. Adding `examples` to the catalog JSON therefore requires updating `internal/le/site` in the same change.
- `internal/le/doc/yangcontract/command_surfaces.go` structurally validates the exact Markdown output of `internal/le/cli/catalog/render.go` (`validateGeneratedWikiCommandSurface`, `validateWikiPipeSupport`, `compareWikiCatalogProducer`). Changing `render.go` without updating `doc/yangcontract` breaks `./le doc check all`.
- `| transpose` does not yet exist in `internal/component/command/pipe_catalog.go`; it is introduced in Stage 2 (`plan/post-release/features/spec-cli-pipe-column-modifiers.md`), which depends on this spec. Gate 4 therefore validates the existing shipped renderers (`| text`, `| table`, `| json`, `| yaml`) in Stage 1 and is designed so Stage 2 adds `| transpose` in the commit that registers it.
- Feeder 7 (`internal/le/cli/grammar/flagdebt.go`) proves the exact multi-session debt-ledger discipline: fail loudly on any unlisted violation, print every tracked debt entry with its reason, and report resolved entries as `FIXED, delete this entry` without failing the gate so concurrent sessions burning down debt never redden unrelated work.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - system boundaries, public `pkg/` API, external plugins, registration over enumeration
  → Constraint: Every `pkg/plugin/rpc` struct tag is a published wire contract for plugins in any language; new fields on `CommandDecl` must be additive `omitempty` JSON fields modeled in `ze-plugin-engine.yang`.
- [ ] `ai/doors/commands-cli.md` - command registries, pipe catalog, CLI grammar rules, and gates
  → Constraint: `internal/component/command` is infrastructure and holds no feature-specific names; pipe operator availability must derive from `pipe_catalog.go` without flattening `always`, `with-rows`, `when-streaming`, and `local-only`.
- [ ] `ai/doors/le-tooling.md` - `le` launcher boundaries, directional imports, and unit-test invocation
  → Constraint: `internal/le` may import `internal/component/plugin/all` to introspect `ze`, while shipped `ze` never imports `internal/le` (`TestNormalZeLinksNoInternalLe`).
- [ ] `ai/doors/plugin-infra.md` - Stage 1 declaration validation, compiled-in vs external plugin parity, `DirectBridge`
  → Constraint: Compiled-in and external plugins share identical Stage 1 validation (`stage1_checks.go`, `startup.go`) and rollback semantics; invalid declarations refuse the plugin cleanly and never panic the daemon.
- [ ] `ai/doors/system-plugins.md` - system plugin boundaries (`internal/plugins/help`)
  → Constraint: `internal/plugins/help/help_command.go` and `internal/le/cli/catalog/catalog.go` are compared field for field by `compareWikiCatalogProducer` and must derive declarations from `command.ReadDeclarations()`.
- [ ] `ai/doors/core.md` - core leaf rules (`internal/core/ipc/yang`)
  → Constraint: `internal/core/` never imports upward into `internal/component/` or `internal/plugins/`; IPC schema tests verify exact JSON field parity with `pkg/plugin/rpc`.
- [ ] `ai/doors/hub-engine.md` - `cmd/ze` personalities and help page wiring
  → Constraint: `cmd/ze/command_help_page.go` maps `command.DeclaredForCommand` into `helpfmt.Page` value fields so `internal/core/helpfmt` never imports upward.
- [ ] `docs/architecture/cli/output-and-pipes.md` - structured data trees, named list envelopes, depth summaries, pipe philosophy
  → Decision: `tab`/`map` commands emit a top-level object with a named JSON array of row objects (never bare arrays or identity-keyed maps) and declare `answer-shape`, human-first `column-orders`, and `address-fields`.
- [ ] `docs/architecture/cli/root-namespace-grammar.md` - Feeders 1-7, R10 display-selector rules, Feeder 7 debt-ledger pattern
  → Decision: Every gate population is floored (refusing zero-count reads as errors); debt ledgers key exact offending items so a debt-listed command adding a new violation still fails, and fixed entries print `FIXED, delete this entry`.
- [ ] `docs/architecture/api/commands.md` - Design decisions on pipes, answer shapes, per-command declarations, and help surfaces
  → Decision: Per-command declarations travel two channels (in-tree registry + Stage 1 `CommandDecl`) joined once by `command.ReadDeclarations().ForCommand(path)`.
- [ ] `plan/records/ruling-cli-structured-tree-and-pipes.md` - Thomas's 2026-12-07 rulings
  → Decision: View modifiers (`status`, `summary`, `detail`, `brief`) and single-key filters (`limit <key> <value>`) belong after the pipe rather than in subcommand paths or ad-hoc single-key pipes.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/le/cli/catalog/catalog.go` - `Collect()` and `CollectHiddenFailures()` gather visible commands and hidden failures from YANG tree, local registry, and `pluginregistry.AllWithoutYANG()`, populating `Entry` (`Path`, `ShortHelp`, `Description`, `Mode`, `WireMethod`, `Backend`, `TaskSupport`, `Args`, `PipeOperations`, `AnswerShape`, `AddressFields`, `ColumnOrders`, `Usage`, `Grammar`, `Failures`, `Subcommands`).
- [ ] `internal/le/cli/catalog/render.go` - `Render()` emits verb tables and `### <path>` detail blocks. `renderDetail` omits `Entry.Usage` and `Entry.ColumnOrders`. `renderPipes` prints four repeated boilerplate lines per command (`Always:`, `When the answer has rows: ... -- this command has not declared...`, `While the command keeps answering:`, `Local process only: ... -- daemon-expanded...`). `markdownLiteralProse` escapes every ASCII punctuation byte (`!`-`/`, `:`-`@`, `[`-`` ` ``, `{`-`~`).
- [ ] `internal/le/cli/catalog/report.go` & `actions.go` - `Check` and `Update` render canonical Markdown and atomically replace destination via temp-file sync + rename (`StaleExit = 3`).
- [ ] `internal/le/cli/catalog/render_test.go` & `catalog_test.go` - Golden fixtures (`testdata/empty.md`, `multi.md`, `literal-verbs.md`) and unit tests pin the current over-escaped prose (`\.`, `\-`) and per-command `Always:` pipe blocks.
- [ ] `internal/le/cli/grammar/cligrammar.go`, `flags.go`, `flagdebt.go`, `positions.go`, `report.go`, `actions.go` - Seven feeders check YANG tree (R1-R11), R3 `--flag` in `.yang`, root namespace, demo call sites, `le` surface, and offline flags (F1-F4). `partitionDebt` separates open hits from `flagRegisterDebt`/`flagDeclarationDebt`, prints counts and `FIXED, delete this entry`, and returns exit code 0 (valid), 1 (violations), or 3 (read/floor failure).
- [ ] `internal/component/command/grammar/checker.go` & `flags.go` - Pure functions `CheckName`, `CheckNode`, `IsCheckedDisplayNode`, `checkDisplaySelector` (R10), `CheckSiblings`, `CheckRootNamespace`, `ExemptCategory`, `CheckRootFlagForm`, `DaemonCommandFlag`, `CheckPipeFlags`, `CheckFlagDeclarations`.
- [ ] `internal/component/command/failure.go` & `declared.go` - `CommandFailure`, `failureRegistry` (exact-path `get`, no ancestor inheritance), `ValidateCommandFailures`, `RegisterFailures`, `FailuresForCommand`, `PluginFailuresFromDecls`, `RegisterPluginFailures`, `UnregisterPluginFailures`, and `Declarations.ForCommand` joining in-tree registries with compiled-in `pluginregistry.AllWithoutYANG()`.
- [ ] `internal/component/command/answer_shape.go`, `column_order.go`, `alias.go`, `pipe_filter.go`, `pipe_catalog.go`, `pipe.go` - Registries for `AnswerShape`, `ColumnOrder`, `AddressFields`, `Alias`, `PipeFilter`, and `pipeCatalog` (17 shipped generic operators; `| transpose` is not yet registered).
- [ ] `internal/component/command/commandtest/commandtest.go` - Holds `Must` and `Args` helpers imported only by test files.
- [ ] `internal/plugins/help/help_command.go` - `collectCommands()` builds `commandEntry` for `ze help command [--json] [--verbose]`, mirroring `clicatalog.Collect()`.
- [ ] `cmd/ze/command_help_page.go` & `internal/core/helpfmt/helpfmt.go` - `commandHelpPage` populates `helpfmt.Page` including `Failures`; `helpfmt.Page` already carries `Examples []string` and renders `Examples:` when non-empty.
- [ ] `internal/component/plugin/server/system.go` & `startup.go` & `stage1_checks.go` - `BuildCommandHelp` answers `show command help` / `system command help` / `plugin command help` with `answer-shape`, `column-orders`, `address-fields`, `pipe-operations`, and `failures`; `validateFailureDecls` validates Stage 1 `CommandDecl.Failures`.
- [ ] `pkg/plugin/rpc/types.go`, `pkg/plugin/sdk/sdk_types.go`, `internal/core/ipc/yang/ze-plugin-engine.yang` - `CommandDecl` carries `Shape`, `Columns`, `AddressFields`, and `Failures []CommandFailureDecl`, mirrored in `sdk_types.go` and `ze-plugin-engine.yang` `list failures`.
- [ ] `internal/le/site/catalog.go`, `commands.go`, `equivalentdetail.go`, `derived.go`, `catalogfields_test.go` - Website CLI Reference, command detail pages, Markdown mirrors, and `llms.txt` render every `commandEntry` JSON field; `TestEveryPublishedCatalogFieldReachesAReader` fails if any field in `commandEntry` lacks a `catalogFieldRenderings` entry and rendered output.
- [ ] `internal/le/doc/yangcontract/command_surfaces.go`, `command_render.go`, `command_failures.go` - `compareWikiCatalogProducer` compares `ze help command --json` and `clicatalog.Collect()` field for field; `validateGeneratedWikiCommandSurface` validates the exact wiki Markdown structure, verb TOC, summary rows, metadata, arguments, pipe groups, and failures.
- [ ] `internal/le/cli/dispatch/cidispatch.go` & `resolver.go` - `Check` builds a real `pluginserver.Dispatcher` (`Surface`) from all YANG commands, streaming prefixes, CLI views, lifecycle commands, and plugin `CommandDecl`s, and checks static Go command emitters via `surface.Resolves`.

**Behavior to preserve:**
- Zero-debt `R10` hard enforcement on mandatory display selectors (`selector`, `name`, `id`, `type`, `key`) and `R1`-`R9`, `R11`, `F1`-`F4` grammar rules and exit codes (`0` valid, `1` violation, `3` read/floor error).
- `clicatalog.Collect()` and `internal/plugins/help/help_command.go` produce field-for-field identical command catalog entries (`compareWikiCatalogProducer`).
- `clicatalog.Render` never mutates caller-owned slices, rejects unknown pipe availability strings (`TestRenderRejectsUnknownOperatorAvailability`), keeps `**Pipes:** not available` for unpiped commands, and keeps `## Hidden commands` outside operator verb tables and totals.
- Atomic temp-file-sync-rename publication in `clicatalog.Update` and `site.writeAtomicFile`.
- `helpfmt.Page` omits `Examples:` when empty, leaving byte-identical output for commands with no declared examples.
- External plugins that declare no `examples` continue passing Stage 1 unchanged (`omitempty` additive wire field).

**Behavior to change:**
- `internal/le/cli/catalog/render.go` renders a top-level `## Pipe operators` Reference table, renders `Usage`, `ColumnOrders`, and `Examples`, uses compact per-command pipe availability summaries, and stops over-escaping ordinary prose punctuation.
- `internal/le/doc/yangcontract` updates wiki catalog validation and `publishedCommand` to match the improved Markdown layout and `examples` field.
- `internal/component/command`, `pkg/plugin/rpc`, `pkg/plugin/sdk`, `internal/core/ipc/yang`, `internal/component/plugin/server`, `internal/plugins/help`, `cmd/ze`, and `internal/le/site` add and publish structured canonical command `examples`.
- `internal/le/cli/dispatch` validates every declared canonical command example against live command resolution and pipe-chain validation.
- `internal/component/command/grammar` and `internal/le/cli/grammar` add debt-ledgered Gates 1-3 (`M1`/`M2`, `P1`/`P2`, `N1`/`N2`).
- `internal/component/command/commandtest` adds Gate 4 (`AssertCommandPayloadContract` / `CheckCommandPayloadContract`).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Exact-path command declaration registry | `internal/component/command/failure.go` (`failureRegistry`, `RegisterFailures`, `FailuresForCommand`, `ValidateCommandFailures`, `RegisterPluginFailures`), `column_order.go` (`declarationRegistry`) | Stores exact-path per-command metadata with no ancestor inheritance, init-time panic on in-tree defects, error + rollback for Stage 1 plugin declarations | Extends: adds `exampleRegistry` and `CommandExample` using the exact same `declarationRegistry` and validation pattern rather than inventing a new registry type |
| Dual-channel declaration join | `internal/component/command/declared.go` (`ReadDeclarations`, `Declarations.ForCommand`, `failuresIncludingPlugins`) | Joins in-tree command registries with compiled-in plugin `Registration.Commands` so offline catalog tools agree with a running daemon | Extends: adds `Declared.Examples` via `examplesIncludingPlugins` in the same single pass |
| Stage 1 plugin declaration wire & validation | `pkg/plugin/rpc/types.go` (`CommandDecl`), `pkg/plugin/sdk/sdk_types.go`, `internal/core/ipc/yang/ze-plugin-engine.yang`, `internal/component/plugin/server/startup.go` (`validateFailureDecls`) and `stage1_checks.go` | Declares, schema-models, validates, and registers plugin command metadata at Stage 1 with full rollback on error | Extends: adds optional `Examples []CommandExampleDecl` and `list examples` following `Failures` so external plugins declare examples identically to built-ins |
| Unified command help and catalog producers | `internal/component/plugin/server/system.go` (`BuildCommandHelp`), `internal/plugins/help/help_command.go` (`collectCommands`), `cmd/ze/command_help_page.go` (`commandHelpPage`), `internal/core/helpfmt/helpfmt.go` (`Page.Examples`) | Publishes per-command metadata to `show command help`, `ze help command`, and `ze <cmd> --help` | Extends: threads `Examples` into each producer; reuses existing `helpfmt.Page.Examples` with no change to `internal/core/helpfmt` |
| Wiki Markdown catalog producer and renderer | `internal/le/cli/catalog/catalog.go` (`Collect`), `render.go` (`Render`, `renderDetail`, `renderPipes`, `markdownLiteralProse`) | Collects live command entries and renders Markdown with atomic replacement (`report.go`) | Extends: renders `Usage`, `ColumnOrders`, `Examples`, and top-level `## Pipe operators` table from `command.PipeOperatorCatalog()`; replaces over-escaping in `markdownLiteralProse` with targeted Markdown escaping |
| Website CLI Reference and field-coverage test | `internal/le/site/catalog.go`, `commands.go`, `equivalentdetail.go`, `derived.go`, `catalogfields_test.go` (`TestEveryPublishedCatalogFieldReachesAReader`) | Renders `data/cli-commands.json` into HTML, Markdown mirrors, and `llms.txt` and AST-checks every published field | Extends: models and renders `examples` across all four outputs and adds `examples.command` and `examples.summary` to `catalogFieldRenderings` |
| Command surface drift validator | `internal/le/doc/yangcontract/command_surfaces.go` (`compareWikiCatalogProducer`, `validateGeneratedWikiCommandSurface`, `validateWikiPipeSupport`), `command_render.go` | Verifies field-for-field parity between `ze help command --json` and `clicatalog.Collect()` and validates rendered wiki/website structure | Extends: adds `Examples` to `publishedCommand` and updates wiki structure/pipe/escaping validators to match the upgraded renderer |
| CLI grammar static rules and Feeder 7 debt ledgers | `internal/component/command/grammar/checker.go`, `flags.go`, `internal/le/cli/grammar/cligrammar.go`, `flagdebt.go`, `report.go` | Pure grammar rules plus floored checkout gate with keyed debt ledgers that fail on unlisted violations and report `FIXED, delete this entry` | Extends: adds pure rules `M1`/`M2`, `P1`/`P2`, `N1`/`N2` in `command/grammar` and three Feeder 7-style debt ledgers in `internal/le/cli/grammar` |
| Live command dispatch checker | `internal/le/cli/dispatch/cidispatch.go`, `resolver.go` (`Surface.Resolves`) | Builds a real `pluginserver.Dispatcher` over all YANG + plugin commands to validate static Go command strings | Extends: walks every declared canonical `CommandExample` and validates command resolution via `Surface` plus pipe chain via `command.ValidatePipes` |
| Shared command test helper package | `internal/component/command/commandtest/commandtest.go` (`Must`, `Args`) | Test-only helper package for command argument and handler tests | Extends: adds `AssertCommandPayloadContract` and `CheckCommandPayloadContract` (Gate 4) in the existing test-helper package |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/command`, `internal/le/cli/catalog`, `internal/plugins/help`, `internal/component/plugin/server`, `pkg/plugin/rpc`, `pkg/plugin/sdk`, `cmd/ze` | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included" | agrees | Gate 2 (`P1`/`P2`) and Gate 3 (`N1`) mechanize this exact rule with debt ledgers forbidding new path-baked view words, path filters, and ad-hoc pipes |
| `docs/architecture/api/commands.md` | Design decisions | same | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it, or deliver it somewhere" | agrees | Gate 3 permits overridable generic operators from `pipe_catalog.go` without restricting overrides to a fixed list and preserves the format/paging/`save`/`log` non-override boundary |
| `docs/architecture/api/commands.md` | Design decisions | same | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | Touches no restart-marker, reboot, or restore path; preserves all graceful-restart marker contracts untouched |
| `docs/architecture/api/commands.md` | Design decisions | same | "a record holding scalar keys beside a nested list renders its scalar key-value block above and each nested list full-width below" | agrees | Gate 4 explicitly validates the named list envelope (scalar siblings beside a named row array) and verifies `\| text`, `\| table`, `\| json`, and `\| yaml` without changing structured formats |
| `docs/architecture/api/commands.md` | Design decisions | same | "BGP peer `capabilities` and `statistics` views are declared command-owned pipe operations (`\| capabilities` and `\| statistics`)" | agrees | Gate 3 (`N1`) explicitly allows `ArgNone` standard/subject view pipes such as `capabilities`, `statistics`, `status`, `summary`, and `extensive`, and never touches `RegisterChildBoundary` |
| `docs/architecture/api/commands.md` | Design decisions | same | "no `request interface` command (`migrate`, `up`, `down`, `mtu`, `mac`) exists" | agrees | Adds no `request interface` command or mutation RPC |
| `docs/architecture/api/commands.md` | Design decisions | same | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay: they change the machine's state directly, in place of the Unix commands. The CLI has no such command" | agrees | Removes no shell `ze interface` command and adds no CLI interface mutation command |
| `docs/architecture/api/commands.md` | Design decisions | same | "Each operational subject owns one rich, logically nested data tree. Its bare default prints what an operator needs with no pipe." | agrees | Gates 1, 2, 3, and 4 directly enforce the metadata, path-purity, pipe-naming, and payload-envelope invariants that sustain one rich tree per subject |
| `docs/architecture/api/commands.md` | Design decisions | same | "`\| status` and `\| summary` are standard pipe commands across subjects. Server-side indexed narrowing uses `\| limit <key> <value>`." | agrees | Gate 2 forbids new path-baked `status`/`summary`/`brief`/`detail` subcommands; Gate 3 enforces `\| limit <key> <value>` and forbids ad-hoc single-key pipes |
| `docs/architecture/api/commands.md` | Design decisions | same | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally." | agrees | Gate 4 checks human and structured pipe rendering without modifying structured JSON/YAML/NDJSON/raw shapes; Stage 2 adds `\| transpose` to the helper once registered |
| `docs/architecture/api/commands.md` | Design decisions | same | "`\| resolve` and `\| origin` decoration shape on identity-keyed maps: Keep the raw IP address as the map key and inject `<key>-name` / `<key>-origin` inside each row object." | agrees | Touches no `\| resolve` or `\| origin` decoration code; preserves existing identity-keyed map decoration behavior unchanged while Gate 4 checks declared `address-fields` on tested command payloads |
| `docs/architecture/api/commands.md` | Design decisions | same | "`peer` vs `address` field names across all five `show bgp` peer-row commands: Carry both fields with distinct meanings" | agrees | Touches no `show bgp` peer-row handler payloads or `peer`/`address` field definitions |
| `docs/architecture/api/commands.md` | Design decisions | same | "Uniform route payload shape and pipe lookup: Nest `show bgp rib` path attributes under `attributes` to match `show bgp rib best` uniformly" | agrees | Touches no `show bgp rib` payload shaping or nested-attribute pipe lookup |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/command/grammar`, `internal/le/cli/grammar`, `internal/le/cli/dispatch` | "An operational command token position after a shared prefix accepts fixed keywords or operator-supplied values." | agrees | Preserves `R11` shared-position enforcement and `show bgp family <afi> <safi>` untouched |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | same | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`." | agrees | Touches no BGP configuration paths |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/command`, `internal/component/plugin/server` | "When `\| implied` modifies an existing config line" | agrees | Touches no `\| implied` config formatting path |
| `docs/architecture/api/architecture.md` | Design decisions | same | "Everything on the bus is a participant named by its configuration path." | agrees | Touches no bus participant naming or registration defaults |
| `docs/architecture/api/architecture.md` | Design decisions | same | "A `send > to` list written on a participant replaces the destinations its messages have by registration" | agrees | Touches no bus routing or `send > to` policy |
| `docs/architecture/api/architecture.md` | Design decisions | same | "A `receive > from` list limits who may address a participant." | agrees | Touches no bus `receive > from` policy |
| `docs/architecture/api/architecture.md` | Design decisions | same | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant" | agrees | Touches no bus allow-list enforcement |
| `docs/architecture/api/architecture.md` | Design decisions | same | "What is written on the participant and what is written in the `bus` section compile into one filter per participant." | agrees | Touches no bus filter compilation |
| `docs/architecture/api/architecture.md` | Design decisions | same | "The bus does not arbitrate between participants: no exclusive-role rule" | agrees | Touches no bus arbitration |
| `docs/architecture/api/architecture.md` | Design decisions | same | "One display shows every registered default beside what the operator wrote" | agrees | Touches no bus implied display |
| `docs/architecture/api/architecture.md` | Design decisions | same | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only" | agrees | Touches no gNMI listener or TLS configuration |
| `docs/architecture/api/architecture.md` | Design decisions | same | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer." | agrees | Touches no BGP or bus route-distribution settings |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/server`, `pkg/plugin/rpc`, `pkg/plugin/sdk`, `internal/core/ipc/yang` | "Every engine operation names the message it carries or `none` with a reason" | agrees | Adds no new engine RPC verb; extends existing `declare-registration` `CommandDecl` with optional `examples` |
| `docs/architecture/api/process-protocol.md` | Design decisions | same | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Touches no event delivery queue or overflow policy |
| `docs/architecture/api/process-protocol.md` | Design decisions | same | "At boot, a plugin that only an optional dependency edge loads" | agrees | Touches no boot dependency or optional-plugin failure policy |
| `docs/architecture/api/process-protocol.md` | Design decisions | same | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints one internal, non-wire boolean grant" | agrees | Adds no wire privilege or `AS_SET` grant |
| `docs/architecture/core-design.md` | Design decisions | `internal/le/cli/catalog`, `internal/le/cli/grammar`, `internal/le/cli/dispatch`, `internal/le/site`, `internal/le/doc/yangcontract`, `internal/component/command`, `internal/component/plugin/server`, `cmd/ze` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | Touches no data-plane compatibility verifier |
| `docs/architecture/core-design.md` | Design decisions | same | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`" | agrees | Touches no data-plane mismatch refusal |
| `docs/architecture/core-design.md` | Design decisions | same | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Touches no firewall verifier or VPP YANG annotations |
| `docs/architecture/core-design.md` | Design decisions | same | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | Touches no data-plane selector values |
| `docs/architecture/core-design.md` | Design decisions | same | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration" | agrees | Touches no BGP export filter or session next-hop configuration |
| `docs/architecture/core-design.md` | Design decisions | same | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | Touches no BGP policy chain authoring |
| `docs/architecture/core-design.md` | Design decisions | same | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | Touches no BGP policy chain compilation or `FilterInsertion` |
| `docs/architecture/core-design.md` | Design decisions | same | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | Touches no export-chain next-hop folding |
| `docs/architecture/core-design.md` | Design decisions | same | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4" | agrees | Touches no BGP next-hop address validation |
| `docs/architecture/core-design.md` | Design decisions | same | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | Touches no BGP route origination or forwarding |
| `docs/architecture/core-design.md` | Design decisions | same | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps" | agrees | Touches no implied-filter seam |
| `docs/architecture/core-design.md` | Design decisions | same | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Touches no daemon service startup policy |
| `docs/architecture/core-design.md` | Design decisions | same | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP" | agrees | Touches no start-time VPP mismatch handling |
| `docs/architecture/core-design.md` | Design decisions | same | "The two rows of 2026-11-26 above hold for the additional services only. The essential services" | agrees | Touches no essential-service boot gating |
| `docs/architecture/core-design.md` | Design decisions | same | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Touches no mandatory-plugin management-plane fallback |
| `docs/architecture/core-design.md` | Design decisions | same | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | Touches no BGP reactor locking or peer snapshots |
| `docs/architecture/core-design.md` | Design decisions | same | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | Touches no BGP peer startup diagnostics |
| `docs/architecture/core-design.md` | Design decisions | same | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Touches no BGP peer commit retry |
| `docs/architecture/core-design.md` | Design decisions | same | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Touches no firewall address schema |
| `docs/architecture/core-design.md` | Design decisions | same | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | Touches no MPLS, LDP, RSVP-TE, or `sysrib` routing paths |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk`, `cmd/ze`, `internal/component/command` | "An install of Ze that is not a package lives under /usr/local" | agrees | Touches no install layout or launcher scripts |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "The launcher runs the latest installed version, unless an environment variable set in the shell that runs it names another" | agrees | Touches no version selection logic |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "The systemd unit that ze install systemd writes runs the launcher." | agrees | Touches no systemd unit generation |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "Old versions are kept: installing a version removes no other." | agrees | Touches no version install/uninstall lifecycle |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "The version commands take the spelling the CLI grammar requires" | agrees | Preserves grammar enforcement across version commands with no exception |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "There is no install.sh. The Linux tarball holds its files under the paths where they are installed" | agrees | Touches no release tarball or installer scripts |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "Ze does not require root to run. It runs as the ze user" | agrees | Touches no privilege or runtime user requirements |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "A first-release version directory holds ze alone: the VPP folder beside ze" | agrees | Touches no release packaging or VPP layout |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | same | "On vendor Linux kernels, the generated ze.service unit emits the root-privileged kernel-module loading pre-step" | agrees | Touches no systemd service unit generation |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/command` | "The short form at the edge of the tree is a screen display only." | agrees | Touches no configuration block printer or parser |
| `docs/architecture/config/syntax.md` | Design decisions | same | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | Touches no grouped-list configuration printer |
| `docs/architecture/config/syntax.md` | Design decisions | same | "A validation hint whose line is the line that opens a context" | agrees | Touches no config editor validation-hint view |
| `docs/architecture/config/syntax.md` | Design decisions | same | "A deactivated list entry never shares its key with another entry of the same list." | agrees | Touches no config deactivation or list-key rules |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/le/doc/yangcontract`, `internal/component/plugin/server`, `cmd/ze` | "we should use/store the hash of the yang we pre-compiled and check against it" | agrees | Touches no pre-compiled YANG cache hash check |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "A fresh download generates the built-in YANG cache on its first build." | agrees | Touches no built-in YANG cache generation or Git tracking |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "The interactive CLI and config editor follow shell key conventions: Ctrl+C cancels active overlays" | agrees | Touches no interactive editor key bindings |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration." | agrees | Adds no cross-feature client configuration settings; only extends `ze-plugin-engine.yang` with `list examples` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them together with BGP BFD into BFD's compound-gated augment (`ze_bgp && ze_bfd`)." | agrees | Touches no BGP or BFD YANG configuration modules or augments |
| `docs/architecture/config/yang-config-design.md` | Design decisions | same | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes: Standardize all BFD clients on the BGP form `bfd { profile <name>; }`" | agrees | Touches no BFD client configuration grammar |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/command`, `internal/component/plugin/server` | "A peer with `rib from disable` answers a route refresh the way ExaBGP does" | agrees | Touches no ExaBGP route-refresh handling |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Touches no ExaBGP API 4 neighbor format |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | Touches no ExaBGP endpoint execution model |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same | "The routes of a migrated ExaBGP script skip the RIB, and the switch is on the bus" | agrees | Touches no ExaBGP migration or RIB switch |
| `docs/architecture/exabgp-bridge.md` | Design decisions | same | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5 `ready`" | agrees | Touches no ExaBGP Stage 5 UPDATE wire format |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/le/cli/dispatch`, `internal/component/plugin/server`, `cmd/ze` | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | Touches no offline config-parse external plugin query flow |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/command` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Touches no Docker interop capability gating |
| `docs/architecture/testing/interop.md` | Design decisions | same | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | Touches no ExaBGP 4.2 interop comparison |
| `docs/architecture/testing/interop.md` | Design decisions | same | "Repair the scoped VPN helper startup race in spec #4." | agrees | Touches no VPN interop helper |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/command` | "No default: refuse to start Looking Glass unless auth-mode (open, token, or user) is explicitly configured." | agrees | Touches no Looking Glass startup or authentication |
| `docs/architecture/web-interface.md` | Design decisions | same | "Login form + session cookie (matching the web UI), plus header auth for scripts/programs." | agrees | Touches no web or Looking Glass login flow |
| `docs/architecture/web-interface.md` | Design decisions | same | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | Touches no Looking Glass JSON API auth |
| `docs/architecture/web-interface.md` | Design decisions | same | "Enforce each authenticated user's RBAC profile against the underlying show commands Looking Glass dispatches" | agrees | Touches no Looking Glass RBAC dispatch |
| `docs/architecture/web-interface.md` | Design decisions | same | "A browser that presents no credential to the web UI, or to a looking glass in `user` mode, is sent to the login page" | agrees | Touches no browser redirect or login auth |
| `docs/architecture/web-interface.md` | Design decisions | same | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | Touches no authentication schema or `secret` naming |
| `docs/architecture/web-interface.md` | Design decisions | same | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | Touches no Looking Glass TLS/auth policy |
| `docs/architecture/web-interface.md` | Design decisions | same | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Touches no RFC 8522 Looking Glass API transport |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | `cmd/ze` | "Every Ze installer (the ISO, PXE and ONIE installers), run on a disk that already holds a finished Ze install, updates it" | agrees | Touches no installer or disk partitioning |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | same | "The ext4 format of the persistent partition carries metadata checksums (`metadata_csum`)" | agrees | Touches no ext4 formatting or persistent partition checks |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | same | "Every Ze installer (the ISO, PXE and ONIE installers) installs the A/B layout" | agrees | Touches no installer disk layout |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | same | "An installer never reformats the persistent partition without telling the operator first." | agrees | Touches no installer reformat prompts |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/plugin/server` | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | Touches no BGP route refusal accounting |
| `docs/architecture/fleet-alarms.md` | Design decisions | `internal/component/plugin/server` | "For a declared device that has never connected, Thomas chose “After the configured offline grace period from declaration”." | agrees | Touches no fleet alarm grace timers |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/plugin/server`, `cmd/ze` | "A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener at that reload" | agrees | Touches no managed listener TLS reload |
| `docs/architecture/fleet-config.md` | Design decisions | same | "Thomas chose “Allow first provisioning and later edits from the device’s web Config tab”." | agrees | Touches no fleet web config provisioning |
| `docs/architecture/fleet-interface.md` | Design decisions | `cmd/ze` | "The proposed alarm defaults apply together. A missing relay grant stays visible while the device is offline." | agrees | Touches no fleet alarm defaults |
| `docs/architecture/fleet-interface.md` | Design decisions | same | "Thomas chose the following rule for Resource high at reconnect." | agrees | Touches no fleet resource-high alarm behavior |
| `docs/architecture/fleet-interface.md` | Design decisions | same | "When a critical alarm becomes visible again after its cause clears, show its toast" | agrees | Touches no fleet alarm UI toasts |
| `docs/architecture/fleet-interface.md` | Design decisions | same | "For Force complete on a staged rollout, Thomas chose “Leave unstarted devices on their prior version”." | agrees | Touches no fleet rollout execution |
| `docs/architecture/fleet-interface.md` | Design decisions | same | "Thomas chose “Add the device Alarms tab”." | agrees | Touches no fleet UI tabs |
| `docs/architecture/fleet-interface.md` | Design decisions | same | "Do not build the fleet interface in ze by default; build it in zem (and zem-demo)" | agrees | Touches no `ze_fleet_ui` build tag or fleet UI linking |
| `docs/architecture/meta/role.md` | Design decisions | `internal/component/plugin/server` | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | Touches no BGP OTC attribute handling |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/plugin/server` | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | Touches no Looking Glass HTTP/HTTPS listeners |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | same | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | Touches no TLS material precedence |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | same | "A certificate that cannot be presented never stops ze from starting." | agrees | Touches no TLS startup failure behavior |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | same | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener the operator configures" | agrees | Touches no RFC 8522 API listener rules |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/plugin/server` | "The RIB owes no order between different prefixes it sends together" | agrees | Touches no RIB output prefix ordering |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/plugin/server` | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block." | agrees | Touches no BGP RIB connected dependency |
| `docs/architecture/storage-backends.md` | Design decisions | `cmd/ze` | "Configuration restore uses the active saved filter records in an existing backup." | agrees | Touches no configuration restore |
| `docs/architecture/storage-backends.md` | Design decisions | same | "During a live configuration restore, stage the selected configuration with its filter inputs." | agrees | Touches no live restore staging |
| `docs/architecture/storage-backends.md` | Design decisions | same | "Keep the BGP graceful-restart marker beside the database" | agrees | Touches no graceful-restart marker storage |
| `docs/architecture/third-party-credits.md` | Design decisions | `cmd/ze` | "Credit what ships: Go's own library, the third-party Go modules linked into a shipped `ze`" | agrees | Adds no third-party dependencies or credits |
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
| `docs/features/interfaces.md` | Design decisions | `internal/component/plugin/server` | "`ze init` claims every discovered device by default, including the ones another program owns." | agrees | Touches no `ze init` device discovery |
| `docs/features/interfaces.md` | Design decisions | same | "`ze init --confirm` takes only an explicit answer: `yes`, `y`, `no` or `n`." | agrees | Touches no `ze init --confirm` prompting |
| `docs/features/interfaces.md` | Design decisions | same | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`" | agrees | Adds no `request interface` mutation command or RPC |
| `docs/guide/graceful-restart.md` | Design decisions | `pkg/plugin/rpc` | "Graceful Restart and Long-Lived Graceful Restart use symmetric `short-lived` and `long-lived` containers inside `graceful-restart`" | agrees | Touches no graceful-restart configuration containers |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
1. **Command metadata declarations:** In-tree packages call `command.RegisterExamples` from `init()` alongside `RegisterShape`, `RegisterColumns`, `RegisterAddressFields`, `RegisterPipeFilters`, `RegisterAliases`, and `RegisterFailures`; compiled-in and external plugins declare `CommandDecl.Examples` in `Registration.Commands` / Stage 1 `declare-registration` JSON.
2. **Help and catalog queries:** Operators or tooling invoke `show command help`, `system command help`, `ze help command [--json] [--verbose]`, `ze <cmd> --help`, `./le cli catalog check|update file <path>`, `./le site build`, and `./le doc check all`.
3. **Static and runtime gates:** Developers and CI run `./le cli grammar`, `./le cli dispatch check`, and Go unit tests calling `commandtest.AssertCommandPayloadContract`.

### Transformation Path
1. **Registration and Stage 1 join:** `RegisterExamples` validates bounds (`MaxExamplesPerCommand = 16`, 512 bytes per field, one-line control-char ban, non-empty, no leading `"ze "` prefix, command prefix matches owning path, no duplicates) and writes `exampleRegistry`. External plugins pass Stage 1 `validateExampleDecls` (`internal/component/plugin/server/startup.go` + `stage1_checks.go`) and `RegisterPluginExamples` with full rollback on error. Offline readers call `command.ReadDeclarations().ForCommand(path)` which resolves both `exampleRegistry` and compiled-in `pluginregistry.AllWithoutYANG()` by exact path (no ancestor inheritance).
2. **Help and catalog rendering:** `BuildCommandHelp` (`system.go`), `collectCommands` (`help_command.go`), `commandHelpPage` (`cmd/ze/command_help_page.go`), `clicatalog.Collect` (`catalog.go`), and `site.loadCommandCatalog` (`internal/le/site/catalog.go`) read `Examples` from that single source. `clicatalog.Render` builds the top-level `## Pipe operators` table from `command.PipeOperatorCatalog()`, renders each command's `Usage`, `ColumnOrders`, compact pipe availability, `Named chains:`, `Command-specific:`, `Examples`, and `Failures` with targeted Markdown escaping, and writes atomically via `atomicWrite`.
3. **Grammar and dispatch gates:** `cligrammar.Check` collects the YANG command tree, compiled-in plugin commands, and `command.ReadDeclarations()`, calls pure rules in `internal/component/command/grammar` (`CheckDisplayMetadata`, `CheckDisplayPathPurity`, `CheckPipeNaming`, `CheckPipeAliasFields`), partitions findings against three keyed debt ledgers (`displayMetadataDebt`, `displayPathDebt`, `pipeNamingDebt`), and returns structured `Result`. `clidispatch.CheckWith` iterates every declared `CommandExample`, resolves its command part against `Surface` (plus registered local commands), and validates any pipe suffix through `command.ValidatePipes` / `partitionPipeChain`.
4. **Runtime payload contract check (Gate 4):** Test code calls `commandtest.AssertCommandPayloadContract(t, commandPath, rawJSON)`, which delegates to `CheckCommandPayloadContract`: parses JSON, reads `command.DeclaredForCommand(commandPath)`, validates `answer-shape` vs payload structure, enforces named list envelope (rejecting bare arrays and identity-keyed maps for `tab`/`map`), enforces recursive lowercase kebab-case keys, verifies declared `column-orders`, `address-fields`, and alias-projected fields against emitted JSON keys, and runs `command.ApplyPipes` for `| text`, `| table`, `| json`, and `| yaml`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| External plugin ↔ Daemon (`declare-registration`) | Additive optional JSON field `examples` (`[]CommandExampleDecl`) on `CommandDecl`, modeled by `list examples` in `ze-plugin-engine.yang`, validated at Stage 1 | Yes |
| Daemon ↔ CLI/API (`show command help` / `ze help command --json`) | Additive optional JSON field `examples` (`[]CommandExample`) on command help and catalog payloads | Yes |
| Product registries ↔ `le` tooling (`clicatalog`, `cligrammar`, `clidispatch`, `site`, `doc/yangcontract`) | Directional Go imports (`internal/le` imports `internal/component/plugin/all`, never the reverse) and `data/cli-commands.json` / wiki Markdown artifacts | Yes |

### Changed-Wire Census

**Search evidence:** Searched `internal/`, `pkg/`, `cmd/`, `website/`, `demos/`, `.github/` via `git grep` for `CommandFailure|RegisterFailures|FailuresForCommand|compareWikiCatalogProducer|CommandFailureDecl`, `cli-commands|command-catalog|help command|declare-registration`, and `Always:|When the answer has rows|markdownLiteralProse|validateWiki`. Positive controls confirmed: `pkg/plugin/rpc/types.go` (`CommandFailureDecl`), `internal/core/ipc/yang/ze-plugin-engine.yang` (`list failures`), `internal/plugins/help/help_command.go` (`commandEntry.Failures`), `internal/le/cli/catalog/catalog.go` (`Entry.Failures`), `internal/le/site/catalog.go` (`catalogCommand.Failures`), `internal/le/doc/yangcontract/command_surfaces.go` (`publishedCommand.Failures`, `validateGeneratedWikiCommandSurface`), `internal/component/plugin/server/system.go` (`BuildCommandHelp`), and `website/AI.md` (referencing `./le cli catalog update`). Zero non-Go scripts in `website/`, `demos/`, or `.github/` parse `cli-commands.json` or `declare-registration` directly.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Stage 1 `declare-registration` `CommandDecl.examples` JSON | writer | `pkg/plugin/rpc/types.go` `CommandDecl`, `pkg/plugin/sdk/sdk_types.go` `CommandExampleDecl`, external/compiled-in plugins | `git grep CommandFailureDecl` matched `pkg/plugin/rpc/types.go` and `pkg/plugin/sdk/sdk_types.go` | Additive `omitempty` field; existing plugins sending no `examples` remain valid unchanged |
| same | reader | `internal/component/plugin/server/startup.go` `validateExampleDecls`, `stage1_checks.go`, `internal/core/ipc/yang/ze-plugin-engine.yang` `list examples`, `internal/component/command/declared.go` `examplesIncludingPlugins` | `git grep validateFailureDecls` and `internal/core/ipc/yang/command_failures_schema_test.go` | Update schema + Stage 1 validation + offline join together in one spec |
| `ze help command --json` / `data/cli-commands.json` `examples` JSON | writer | `internal/plugins/help/help_command.go` `collectCommands`/`commandEntry`, `internal/le/cli/catalog/catalog.go` `Collect`/`Entry`, `internal/le/site/build.go` `publishCommandCatalog` | `git grep compareWikiCatalogProducer` and `internal/le/site/build.go` `publishCommandCatalog` | Additive `omitempty` field populated from `command.ReadDeclarations().ForCommand`; both producers agree field-for-field |
| same | reader | `internal/le/site/catalog.go` `catalogCommand`, `commands.go`, `equivalentdetail.go`, `derived.go`, `catalogfields_test.go`; `internal/le/doc/yangcontract/command_surfaces.go` `publishedCommand`; external JSON API consumers | `git grep catalogCommand` and `internal/le/site/catalogfields_test.go` `TestEveryPublishedCatalogFieldReachesAReader` | Update site + `doc/yangcontract` readers to decode, render, and validate `examples`; additive field preserves external consumers |
| `show command help` / `system command help` JSON `examples` | writer | `internal/component/plugin/server/system.go` `BuildCommandHelp` | `git grep BuildCommandHelp` matched `internal/component/plugin/server/system.go` | Additive optional key `examples` when non-empty; existing keys preserved unchanged |
| same | reader | CLI/SSH/web/REST/gRPC/MCP command clients and `internal/component/plugin/server/system_unified_test.go` | `git grep "system command help"` matched `system_unified_test.go` and command clients | Preserved: clients render structured `plugin.Map` generically via `ApplyPipes` |
| Wiki Markdown catalog (`command-catalog.md`) | writer | `internal/le/cli/catalog/render.go` `Render`, `report.go` `Update` | `git grep wikiCatalogRenderer` matched `internal/le/cli/catalog/render.go` | Intentional upgrade: adds top-level `## Pipe operators` table, `Usage`, `ColumnOrders`, `Examples`, compact per-command pipe block, and targeted prose escaping |
| same | reader | `internal/le/doc/yangcontract/command_surfaces.go` `validateGeneratedWikiCommandSurface` & `validateWikiPipeSupport`, `internal/le/cli/catalog/report.go` `Check`, sibling `../wiki/command-catalog.md` | `git grep validateWikiPipeSupport` matched `command_surfaces.go`; `website/AI.md` names sibling wiki | Update `doc/yangcontract` validator in the same spec; sibling `../wiki/command-catalog.md` regeneration remains tracked by `plan/post-release/engineering/spec-publish-the-regenerated-command-catalog.md` |

### Integration Points
- `command.declarationRegistry` (`internal/component/command/column_order.go`) — hosts `exampleRegistry` with exact-path lookup (`get`), init-time conflict panic, and Stage 1 owner rollback (`declareFor`/`withdraw`).
- `command.ReadDeclarations().ForCommand` (`internal/component/command/declared.go`) — joins in-tree and plugin example declarations in one pass.
- `command.PipeOperatorCatalog()` (`internal/component/command/pipe_catalog.go`) — single source for the catalog's top-level `## Pipe operators` table and Gate 3's generic-operator override check.
- `pluginserver.stage1Checks` (`internal/component/plugin/server/stage1_checks.go`) and `startup.go` — validates and registers plugin `CommandDecl.Examples` during Stage 1 and unregisters on stop.
- `cligrammar.Check` (`internal/le/cli/grammar/cligrammar.go`) and `Result.Text()` (`report.go`) — runs Gates 1-3 alongside Feeders 1-7, reports population counts and tracked debt, and fails on any unlisted violation.
- `clidispatch.CheckWith` (`internal/le/cli/dispatch/cidispatch.go`) — validates declared `CommandExample` lines through `Surface.Resolves` and `command.ValidatePipes`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Examples declare into `command` / Stage 1 RPC and flow through `command.ReadDeclarations()` to every help, catalog, site, and dispatch consumer; Gates 1-3 use pure rules in `command/grammar` driven by `cligrammar.Check` |
| No unintended coupling (components stay isolated) | Yes | `internal/le` imports `internal/component/plugin/all`; shipped `ze` never imports `internal/le`; `internal/core/helpfmt` and `internal/core/ipc/yang` gain zero upward imports; `commandtest` is test-only |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `declarationRegistry`, `ReadDeclarations`, `PipeOperatorCatalog`, `helpfmt.Page.Examples`, `cligrammar` debt-ledger pattern, `clidispatch.Surface`, and `commandtest` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Control-plane tooling and startup/help paths only; no BGP wire hot-path allocations; uses `textbuf.Buffer` for string assembly |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | Commands register examples via `command.RegisterExamples` or Stage 1 `CommandDecl.Examples`; Gate 1-3 inspect the live registries and YANG tree with zero hardcoded feature switches |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched all `CommandFailure` / `PipeOperatorCatalog` / `catalogFieldRenderings` call sites via `git grep`; top-level pipe table derives from `command.PipeOperatorCatalog()`, Gates 1-3 derive from `command.ReadDeclarations()` + YANG tree, and `catalogFieldRenderings` AST-checks `commandEntry` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Existing `internal/le/cli/catalog/render_test.go`, `testdata/*.md`, `catalog_test.go`, and `internal/le/doc/yangcontract/command_render_test.go` assert the old over-escaped prose (`\.`, `\-`, `\:`) and per-command `Always:` boilerplate, so refreshing those expected strings requires independent `ze-test-judge` approval before editing those tests | Read `render_test.go`, `catalog_test.go`, `command_render_test.go`, and `ai/rules/testing.md` | Implementing agent hits `writeWeakening` hook or violates test-change rules | `ze-test-judge` approved all 3 golden fixtures (`testdata/empty.md`, `multi.md`, `literal-verbs.md`) and 10 test functions recorded via `Test-judge:` and `Weakening-approved:` trailers in commit `27a5515300`; `command_render_test.go` stayed green untouched | confirmed |
| A-2 | `| transpose` is not yet registered in `internal/component/command/pipe_catalog.go` and arrives in Stage 2 (`plan/post-release/features/spec-cli-pipe-column-modifiers.md`), so Gate 4 checks `\| text`, `\| table`, `\| json`, and `\| yaml` in Stage 1 | Read `internal/component/command/pipe_catalog.go` (`pipeCatalog` holds 17 operators, no `transpose`) and `spec-cli-pipe-column-modifiers.md` | Calling `ApplyPipes` with `\| transpose` in Stage 1 would fail every command with unknown pipe operator | `TestCheckCommandPayloadContractValidatesShippedRenderers` (`internal/component/command/commandtest/payload_contract_test.go`) confirms `shippedRenderers` (`text`, `table`, `json`, `yaml`) are registered and `transpose` is absent | confirmed |
| A-3 | Every visible `show`/`monitor` command that reaches the pipe layer is discoverable from the union of `yang.BuildCommandTree` (`WireMethod != ""`) and `pluginregistry.AllWithoutYANG()` (`!Hidden`), matching `clicatalog.Collect()` | Read `internal/le/cli/catalog/catalog.go` and `internal/le/cli/grammar/cligrammar.go` | A local-only display command registered outside YANG and plugins could escape Gate 1 | `collectVisibleCommands` (`internal/le/cli/grammar/displaydebt.go`) joins YANG tree, `pluginregistry.AllWithoutYANG()`, and non-`le` `command.ListLocal()`, gated by `command.PipeLayerReached`, verified by `TestTheRealCheckoutPassesGatesOneThroughThreeAndWasRead` | confirmed |
| A-4 | Class A computation display commands (such as `show route lookup <ip>`, `show tcp-check <host> <port>`, `show bgp family <afi> <safi>`, `show config artifact diff`) are distinguished structurally from path-baked filter commands by carrying a mandatory non-flag subject leaf outside the filter/selector/paging set, matching `R10`'s structural rule | Read `internal/component/command/grammar/checker.go` `checkDisplaySelector` | A legitimate computation command with a leaf named `address` or `name` could be falsely flagged by `P2` | `isComputationDisplayNode` (`internal/component/command/grammar/display_gates.go`) matches `R10` and passed live checkout audit in `TestCheckDisplayPathPurity` and `TestTheRealCheckoutPassesGatesOneThroughThreeAndWasRead` | confirmed |
| A-5 | `internal/le/cli/grammar` can import `internal/component/plugin/registry` (already linked via `_ "github.com/ze-software/ze/internal/component/plugin/all"`) without violating `./le arch tier check` or introducing an import cycle | Read `internal/le/cli/grammar/cligrammar.go` (already blank-imports `plugin/all`) and `internal/le/cli/catalog/catalog.go` (imports `plugin/registry`) | Import cycle or tier gate failure | `internal/le/cli/grammar/displaydebt.go` imports `plugin/registry` and `plugin/server` cleanly (`cligrammar_exabgp.go` preserves `ze_exabgp` gate); verified by `./le test unit pkg path ./internal/le/cli/grammar/` and commit `30ee596c5c` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Updating `markdownLiteralProse` to stop over-escaping ordinary prose accidentally leaves a real Markdown syntax character (such as `|` in a table cell, `[link](x)`, `<tag>`, or leading `# `/`> ` in prose) unescaped and breaks rendered Markdown or HTML | Unit tests in `render_test.go` or `doc/yangcontract/command_surfaces_test.go` fail on synthetic punctuation fixtures | Keep explicit unit tests covering every Markdown syntax character (`\`, `` ` ``, `*`, `_`, `[`, `]`, `<`, `>`, `~`, `|`, leading `#`, `>`, `- `, `+ `, `1. `) in both prose and table cells alongside ordinary prose punctuation (`.`, `,`, `:`, `-`, `(`, `)`, `/`) |
| R-2 | Adding `examples` to `commandEntry` (`help_command.go`) breaks `TestEveryPublishedCatalogFieldReachesAReader` (`internal/le/site/catalogfields_test.go`) or `compareWikiCatalogProducer` (`internal/le/doc/yangcontract`) | Either test fails immediately naming `examples.command` / `examples.summary` or row mismatch | Wire `examples` across `help_command.go`, `clicatalog`, `site`, and `doc/yangcontract` in coordinated phases and run all three packages' unit tests |
| R-3 | Seeding the debt ledgers (`displayMetadataDebt`, `displayPathDebt`, `pipeNamingDebt`) misses a command or records a stale key under build tags, turning `./le cli grammar` red in CI | `TestTheRealCheckoutPassesAndWasRead` fails under full feature tags | Derive initial debt maps programmatically from the live checkout under full feature tags (`./le cli grammar`), verify `TestTheRealCheckoutPassesAndWasRead` passes with zero open findings, and pin debt counts |
| R-4 | Concurrent sessions landing CLI fixes while this spec is in progress resolve an item in one of the new debt ledgers | `./le cli grammar` reports `FIXED, delete this entry` | Follow Feeder 7's exact non-failing `FIXED, delete this entry` reporting so resolved debt never reddens another session's gate |
| R-5 | Canonical example validation in `./le cli dispatch check` rejects a valid example for an offline local command (`help command`, `show env list`) because `Surface` only loaded daemon YANG paths | `./le cli dispatch check` reports `KindDead` on a valid local-command example | Register local command paths (`command.ListLocal()` minus `le `) into the example-validation check or fall back to `command.HasLocal` alongside `Surface.Resolves` |
| R-6 | Gate 4's identity-keyed map detector misclassifies a legitimate `ShapeDoc` or a `ShapeTab` envelope containing a nested metadata object alongside its named list | False failure on a real command payload such as `show bgp` or `show env list` | Only flag a map as an identity-keyed row map when its values are uniform objects/arrays serving as the command's row set (using `rowSet` semantics: top-level identity map with no named list array, or a field whose value is a map of objects/arrays rather than a JSON array) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Developer/CI gates (`./le cli grammar`, `./le cli dispatch check`, `./le doc check all`), website/wiki catalog generation, and command help formatting. No live routing, forwarding, or BGP/IGP protocol session is affected. |
| How is it reverted? | Single commit revert (additive optional wire field `examples` with `omitempty` leaves older plugins and consumers unaffected). |
| Who else touches this path? | Stage 2 (`plan/post-release/features/spec-cli-pipe-column-modifiers.md`) and Stage 3 (`plan/post-release/features/spec-show-bgp-structured-tree.md`, `plan/post-release/features/spec-cli-command-rationalization-families.md`), both explicitly dependent on this spec; concurrent CLI sessions may reduce debt entries without breaking the gate. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le cli catalog update` / `clicatalog.Render` | → | Top-level `## Pipe operators` table, `Usage`, `ColumnOrders`, `Examples`, targeted prose escaping | `TestRenderImprovedCatalogIncludesPipeReferenceUsageColumnsAndExamples` (`internal/le/cli/catalog/render_test.go`) |
| `command.RegisterExamples` + Stage 1 `CommandDecl.Examples` | → | `command.ReadDeclarations().ForCommand`, `pluginserver.BuildCommandHelp`, `help_command.go`, `cmd/ze/command_help_page.go`, `clicatalog.Collect`, `site` CLI Reference | `TestCanonicalExamplesReachEveryHelpAndCatalogSurface` (`internal/le/site/catalogfields_test.go` + `internal/plugins/help/help_command_test.go` + `internal/component/plugin/server/system_unified_test.go` + `cmd/ze/command_help_page_test.go`) |
| `./le cli dispatch check` | → | `clidispatch.CheckWith` canonical example path + pipe validation | `TestDispatchCheckValidatesDeclaredCommandExamples` (`internal/le/cli/dispatch/cidispatch_test.go`) |
| `./le cli grammar` | → | `cligrammar.Check` Gates 1-3 (`M1`/`M2`, `P1`/`P2`, `N1`/`N2`) + debt ledgers | `TestTheRealCheckoutPassesGatesOneThroughThreeAndWasRead` (`internal/le/cli/grammar/cligrammar_test.go`) |
| Handler test calling `commandtest.AssertCommandPayloadContract` | → | `commandtest.CheckCommandPayloadContract` shape, envelope, kebab-case, columns, address fields, aliases, and `ApplyPipes` checks | `TestAssertCommandPayloadContractOnRealCommandPayloads` (`internal/component/command/commandtest/payload_contract_test.go`) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `clicatalog.Render` runs over a catalog containing piped and unpiped commands with `Usage`, `ColumnOrders`, `AddressFields`, `PipeOperations`, `Examples`, and `Failures` | Output contains one top-level `## Pipe operators` Reference table derived from `command.PipeOperatorCatalog()`, renders `Usage:`, `Column orders:`, and `**Examples:**` for every command declaring them, renders one concise per-command pipe availability summary preserving `always`/`with-rows`/`when-streaming`/`local-only` plus `Named chains:` and `Command-specific:`, and preserves `**Pipes:** not available` for unpiped commands | Unpiped commands retain `**Pipes:** not available` (and `This command runs offline.` when offline with no wire method) because they do not reach the pipe layer; hidden commands with declared failures remain in `## Hidden commands` outside operator tables and totals |
| AC-2 | `clicatalog.Render` renders ordinary prose containing `.`, `,`, `:`, `;`, `(`, `)`, `/`, `-`, `'`, `"`, `!`, `?` alongside Markdown syntax characters `\`, `` ` ``, `*`, `_`, `[`, `]`, `<`, `>`, `~`, and `|` inside table cells | Ordinary prose punctuation appears unescaped in both paragraphs and table cells, while Markdown syntax characters remain escaped and `|` inside table cells stays escaped so tables and links parse cleanly | Escapes remain only for Markdown-active inline/block syntax characters and table cell `|` delimiters, because unescaped syntax characters would corrupt rendered Markdown |
| AC-3 | A built-in command registers canonical examples via `command.RegisterExamples` and a plugin declares `CommandDecl.Examples` at Stage 1 | Both declarations pass validation (and invalid/oversized/control-char/mismatched-prefix/duplicate declarations are refused without panicking the daemon for plugins and with `BUG:` panic for in-tree `init()`), appear in `show command help` / `system command help`, `ze help command` (JSON and verbose), `ze <cmd> --help`, the wiki Markdown catalog, and the website CLI Reference, detail page, Markdown mirrors, and `llms.txt`, and `TestEveryPublishedCatalogFieldReachesAReader` and `compareWikiCatalogProducer` pass | Commands that declare no examples omit the `examples` JSON key (`omitempty`) and omit the rendered Examples block, because canonical examples are rolled out incrementally across families without blocking commands that have none yet |
| AC-4 | `./le cli dispatch check` runs over the live checkout and over a fixture holding a dead-path example and a bad-pipe example | Live checkout passes with a non-zero `ExamplesChecked` count covering real declared examples (`system command help`, `help command`); the fixture reports a finding naming the offending command and example for both a non-resolving command path and an invalid pipe chain (`unknown operator` or unknown `\| limit <key>`) | Commands with no declared examples produce zero findings; valid examples using registered local commands or daemon commands with valid pipe chains pass |
| AC-5 | `./le cli grammar` runs Gate 1 (`M1`, `M2`) over the live checkout and over synthetic fixtures | Live checkout passes with `DisplayMetadataChecked > 0`, printing the seeded `displayMetadataDebt` count and entries; a fixture adding an unlisted `show`/`monitor` command lacking `answer-shape` fails with `M1`, an unlisted `tab`/`map` command lacking `column-orders` fails with `M2`, and a resolved debt entry reports `FIXED, delete this entry` without failing the gate | Seeded pre-existing checkout commands listed in `displayMetadataDebt` remain permitted until burned down in Stage 3 (`spec-show-bgp-structured-tree.md`, `spec-cli-command-rationalization-families.md`); `ShapeDoc` and `ShapeBlob` commands are permitted without `column-orders` because they have no tabular row columns; non-piped commands (`!PipeLayerReached`) are outside Gate 1 |
| AC-6 | `./le cli grammar` runs Gate 2 (`P1`, `P2`) over the live checkout and over synthetic fixtures | Existing `R10` mandatory-selector checks keep passing with zero debt; live checkout passes Gate 2 with `DisplayPathPurityChecked > 0` and prints `displayPathDebt`; a fixture adding an unlisted path-baked view word (`detail`, `brief`, `summary`, `status`, `statistics`, `stats`, `counters`, `all`, `errors`, `extended`, `scope`) at token index >= 2 fails with `P1`, and an unlisted filter/selector/paging argument (`name`, `id`, `address`, `peer`, `limit`, `count`, `full`, `mode`, `view`, `address-family`) on a non-computation display command fails with `P2` | Pre-existing commands listed in `displayPathDebt` (keyed by exact rule, command path, and offending token/leaf) remain permitted until Stage 3; Class A computation commands carrying a mandatory non-flag computation subject leaf and root subject names like `show errors` (token index 1) remain permitted because they are subjects/computation inputs, not view modifiers |
| AC-7 | `./le cli grammar` runs Gate 3 (`N1`, `N2`) over the live checkout and over synthetic fixtures | Live checkout passes Gate 3 with `PipeDeclarationsChecked > 0` and prints `pipeNamingDebt`; a fixture declaring an unlisted single-key `ArgText` command pipe outside `\| limit <key> <value>` or a retired view synonym (`brief`, `full`, `all`, `stats`, `detail`) fails with `N1`, and a fixture declaring a pipe alias projecting a non-kebab key or a key absent from the command's declared `column-orders` fails with `N2` | Pre-existing ad-hoc single-key pipes and alias mismatches listed in `pipeNamingDebt` (keyed by exact rule, command path, and pipe/alias name) remain permitted until Stage 3; overrides of generic `pipe_catalog.go` operators and valid `ArgNone` subject/view pipes (`status`, `summary`, `statistics`, `extensive`, `capabilities`, `totals`, `get`, `depth`, `recursive`) remain permitted |
| AC-8 | A test calls `commandtest.AssertCommandPayloadContract` / `CheckCommandPayloadContract` on valid and invalid command JSON payloads | Valid `tab`/`map` named-list-envelope payloads and valid `doc` payloads pass with zero diagnostics and render cleanly through `\| text`, `\| table`, `\| json`, and `\| yaml`; bare JSON arrays, identity-keyed maps, camelCase/snake_case keys, undeclared shapes, missing `column-orders` or `address-fields` keys, alias expansions naming unemitted keys, and payloads failing `ApplyPipes` each return an explicit diagnostic naming the violated contract | Empty row arrays (`{"peers": []}`) pass key-presence checks when no row exists to inspect while still verifying top-level envelope, declared shape, and rendering; `\| transpose` is deferred to Stage 2 (`spec-cli-pipe-column-modifiers.md`) because that operator does not yet exist in `pipe_catalog.go` |
| AC-9 | `./le doc check all` (via `internal/le/doc/yangcontract` unit tests) validates the regenerated wiki catalog, live catalog parity, and website CLI Reference | `compareWikiCatalogProducer`, `validateGeneratedWikiCommandSurface`, and `TestEveryPublishedCatalogFieldReachesAReader` all pass with zero issues on the updated renderer and `examples` field | Sibling checkouts outside this repository (`../wiki/command-catalog.md`, `../gh-pages/data/cli-commands.json`) remain tracked by `plan/post-release/engineering/spec-publish-the-regenerated-command-catalog.md` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestValidateCommandExamplesBoundsAndPrefix` (`internal/component/command/example_test.go`) | Validates max count (16), 512-byte command/summary limits, control-char ban, non-empty, duplicate refusal, `"ze "` prefix refusal, and command-path prefix match | pass |
| `TestRegisterAndLookupExamplesExactPathNoInheritance` (`internal/component/command/example_test.go`) | Proves `RegisterExamples` panics on conflict/invalid, `ExamplesForCommand` never inherits from parent paths, and `RegisterPluginExamples`/`UnregisterPluginExamples` roll back and restore cleanly | pass |
| `TestDeclaredForCommandJoinsExamplesAcrossChannels` (`internal/component/command/declared_test.go`) | Proves `ReadDeclarations().ForCommand` merges in-tree and compiled-in plugin examples with exact-path precedence | pass |
| `TestPluginEngineSchemaModelsCommandExamples` (`internal/core/ipc/yang/command_examples_schema_test.go`) | Proves `ze-plugin-engine.yang` `list examples` matches `rpc.CommandExampleDecl` JSON tags, `ordered-by user`, `max-elements 16`, and length bounds | pass |
| `TestStage1ValidateExampleDecls` (`internal/component/plugin/server/example_stage1_test.go`) | Proves Stage 1 accepts valid plugin examples, refuses invalid ones without panicking, and wires `examples` into `BuildCommandHelp` (`show command help`) | pass |
| `TestHelpCommandIncludesDeclaredExamples` (`internal/plugins/help/help_command_examples_test.go`) | Proves `ze help command --json` and `--verbose` emit declared examples | pass |
| `TestCommandHelpPageIncludesDeclaredExamples` (`cmd/ze/command_help_page_examples_test.go`) | Proves `ze <cmd> --help` populates `helpfmt.Page.Examples` from `DeclaredForCommand` and omits it when empty | pass |
| `TestRenderImprovedCatalogIncludesPipeReferenceUsageColumnsAndExamples` (`internal/le/cli/catalog/render_improved_test.go`) | Proves top-level `## Pipe operators` table, `Usage`, `Column orders`, compact per-command pipe summary, and `**Examples:**` rendering | pass |
| `TestRenderTargetedProseEscaping` (`internal/le/cli/catalog/render_improved_test.go`) | Proves ordinary prose punctuation stays unescaped while Markdown syntax characters and table `|` stay escaped | pass |
| `TestEveryPublishedCatalogFieldReachesAReader` (`internal/le/site/catalogfields_test.go`) | Proves `examples.command` and `examples.summary` render on CLI Reference, detail page, Markdown mirrors, and `llms.txt` | pass |
| `TestValidateGeneratedWikiCommandSurfaceUpgradedFormat` (`internal/le/doc/yangcontract/command_surfaces_upgraded_test.go`) | Proves `doc/yangcontract` verifies top-level pipe table, `Usage`, `Column orders`, compact pipes, targeted escaping, and `Examples` | pass |
| `TestDispatchCheckValidatesDeclaredCommandExamples` (`internal/le/cli/dispatch/example_dispatch_test.go`) | Proves `./le cli dispatch check` passes valid daemon/local examples with valid pipes and fails dead command paths and invalid pipe chains | pass |
| `TestCheckDisplayMetadata` (`internal/component/command/grammar/display_gates_test.go`) | Proves `M1` (missing `answer-shape`), `M2` (`tab`/`map` missing `column-orders`), and `doc`/`blob` exemption | pass |
| `TestCheckDisplayPathPurity` (`internal/component/command/grammar/display_gates_test.go`) | Proves `P1` (view words at token >= 2, allowing root subject `show errors`) and `P2` (filter/paging leaves, allowing Class A computation subjects) | pass |
| `TestCheckPipeNamingAndAliasFields` (`internal/component/command/grammar/display_gates_test.go`) | Proves `N1` (ad-hoc single-key `ArgText` pipes and retired synonyms vs `\| limit <key>` and allowed view pipes) and `N2` (alias kebab-case and `column-orders` parity) | pass |
| `TestTheRealCheckoutPassesGatesOneThroughThreeAndWasRead` (`internal/le/cli/grammar/display_gates_wiring_test.go`) | Proves real checkout passes with non-zero populations for Gates 1-3, debt ledgers print, unlisted violations fail, and fixed debt prints `FIXED, delete this entry` | pass |
| `TestCheckCommandPayloadContractValidatesAllRules` (`internal/component/command/commandtest/payload_contract_test.go`) | Proves Gate 4 passes compliant `tab`/`map`/`doc` payloads and rejects bare arrays, identity-keyed maps, non-kebab keys, missing `column-orders`/`address-fields`, invalid alias fields, and broken rendering | pass |
| `TestAssertCommandPayloadContractOnRealCommandPayloads` (`internal/component/command/commandtest/payload_contract_test.go`) | Proves Gate 4 end-to-end over real structured command payloads and `ApplyPipes` | pass |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `Examples` slice length per command | `0..16` | `16` | N/A | `17` |
| `CommandExample.Command` byte length | `1..512` | `512` | `0` (empty/whitespace) | `513` |
| `CommandExample.Summary` byte length | `1..512` | `512` | `0` (empty/whitespace) | `513` |
| `P1` path segment index checked for view words | `index >= 2` | `index = 2` (flagged) | `index = 1` (subject, e.g. `show errors`, allowed) | N/A |
| Gate population floors (`DisplayMetadataChecked`, `DisplayPathPurityChecked`, `PipeDeclarationsChecked`, `ExamplesChecked`) | `>= 1` | `1` | `0` (error: gate read nothing) | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `test-command-help-examples` | `test/ui/command-help-examples.ci` | Runs `ze show command help name "system command help" \| json` against a running daemon and `ze help command --json` offline, asserting declared canonical `examples` appear with exact `command` and `summary` fields | pass |

## Subsystems changed

- `internal/le/cli/catalog` - top-level `## Pipe operators` table, `Usage`, `ColumnOrders`, `Examples`, compact per-command pipe block, and targeted prose escaping.
- `internal/le/cli/grammar` - Gates 1-3 (`M1`/`M2`, `P1`/`P2`, `N1`/`N2`) with seeded Feeder 7-style debt ledgers, population floors, and report output.
- `internal/le/cli/dispatch` - validate declared canonical `CommandExample` lines (command resolution + pipe chain validation) in `./le cli dispatch check`.
- `internal/le/doc/yangcontract` - update `publishedCommand`, `compareWikiCatalogProducer`, `validateGeneratedWikiCommandSurface`, `validateWikiPipeSupport`, and wiki escaping checks to match the upgraded catalog and `examples`.
- `internal/le/site` - decode and render `examples` on the website CLI Reference, detail pages, Markdown mirrors, `llms.txt`, and `catalogfields_test.go`.
- `internal/component/command` - exact-path `CommandExample` registry, validation, plugin registration/unregistration, and `Declared.Examples` join.
- `internal/component/command/grammar` - pure static gate functions (`CheckDisplayMetadata`, `CheckDisplayPathPurity`, `CheckPipeNaming`, `CheckPipeAliasFields`).
- `internal/component/command/commandtest` - Gate 4 shared runtime payload-vs-declaration contract helper (`AssertCommandPayloadContract`, `CheckCommandPayloadContract`).
- `internal/plugins/help` - expose `examples` in `ze help command` JSON and verbose output, and register canonical examples on `help command`.
- `internal/component/plugin/server` - Stage 1 `validateExampleDecls`, plugin lifecycle registration/unregistration, `BuildCommandHelp` `examples` key, and canonical examples on `system command help`.
- `pkg/plugin/rpc` - additive `CommandExampleDecl` wire type and `CommandDecl.Examples` field.
- `pkg/plugin/sdk` - type alias `CommandExampleDecl = rpc.CommandExampleDecl`.
- `internal/core/ipc/yang` - `list examples` under `declare-registration` `input` `list command` in `ze-plugin-engine.yang`.
- `cmd/ze` - populate `helpfmt.Page.Examples` from `DeclaredForCommand` in `command_help_page.go`.

### Integration Checklist

| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/core/ipc/yang/ze-plugin-engine.yang` — adds `list examples` under `declare-registration` `input` `list command` (no operator config YANG change) |
| YANG validation constraints | Yes | `internal/core/ipc/yang/ze-plugin-engine.yang` — `ordered-by user`, `max-elements 16`, mandatory `command` and `summary` leaves with `length "1..512"` |
| YANG custom validators | N-A | No operator config leaves added; Stage 1 validation runs in `command.ValidateCommandExamples` / `pluginserver.validateExampleDecls` |
| CLI commands/flags | No | No new CLI verb, subcommand, or offline flag; extends existing `./le cli catalog`, `./le cli grammar`, `./le cli dispatch check`, `show command help`, and `ze help command` |
| CLI grammar (keyword before value) | Yes | Adds Gates 1-3 (`M1`/`M2`, `P1`/`P2`, `N1`/`N2`) to `./le cli grammar`; run `./le cli grammar` to verify |
| Editor autocomplete | N-A | No new YANG command nodes or arguments added; Stage 2 owns pipe completion grouping |
| Functional test for new RPC/API | Yes | `test/ui/command-help-examples.ci` verifies `examples` on `show command help` and `ze help command` end to end |
| Pipe completeness | Yes | Gate 4 asserts `ApplyPipes` over `\| text`, `\| table`, `\| json`, `\| yaml`; `cligrammar.Result` and `clidispatch.Report` already route through `leaction` pipe rendering |
| Env var registration | N-A | No new environment variables |
| Doctor check for runtime dependencies | N-A | No new file path, socket, listen port, kernel module, binary, or runtime dependency |
| Doctor code per problem class | N-A | Compile-time/tool gates and Stage 1 plugin declaration refusals use existing Stage 1 refusal path (`startup.go`) and `./le` structured diagnostics; no new daemon runtime problem class |
| Prometheus counters/metrics | N-A | No new daemon runtime counters or gauges |
| BGP family surface (new SAFI / capability / attribute) | N-A | Tooling and command-metadata spec; no BGP family changes |

### Documentation Update Checklist (BLOCKING)

| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Internal tooling gates and catalog metadata upgrade; does not change a `features/<id>.md` maturity level |
| 2 | Config syntax changed? | No | No operator configuration syntax change |
| 3 | CLI command added/changed? | No | No new operator CLI command added; existing `show command help` and `ze help command` gain additive `examples` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` — document `RegisterExamples` / `CommandExample` in the per-command declarations table and `show command help` keys, with source anchors |
| 5 | Plugin added/changed? | No | No plugin added or removed |
| 6 | Has a user guide page? | No | User guide consolidation is owned by Stage 3 (`spec-cli-command-rationalization-families.md`) |
| 7 | Wire format changed? | No | No BGP/IGP network wire format changed; Stage 1 IPC JSON is documented in row 8 |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md` and `docs/plugin-development/commands.md` — document optional `CommandDecl.Examples` (`CommandExampleDecl`) and its Stage 1 bounds, with source anchors |
| 9 | RFC behavior implemented, changed, or newly proven? | No | Tooling spec; no RFC requirement changed |
| 10 | Test infrastructure changed? | Yes | `docs/contributing/testing.md` — document `commandtest.AssertCommandPayloadContract` (Gate 4) for display command tests, with source anchor |
| 11 | Affects daemon comparison? | No | No routing protocol or operator feature parity change |
| 12 | Internal architecture changed? | Yes | `docs/architecture/cli/root-namespace-grammar.md` — document Gates 1-3 (`M1`/`M2`, `P1`/`P2`, `N1`/`N2`) and their Feeder 7-style debt ledgers, with source anchors |
| 13 | Route metadata keys added/changed? | No | No BGP route metadata changes |
| 14 | Prometheus counters added/changed? | No | No metrics changes |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No new plugin, event, command, or capability |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Verify via `./le spec citation anchors spec plan/post-release/engineering/spec-cli-catalog-and-pipe-gates.md` and `./le doc check all`; update anchors in `docs/architecture/api/commands.md`, `docs/architecture/cli/root-namespace-grammar.md`, `docs/architecture/cli/output-and-pipes.md`, `docs/architecture/api/process-protocol.md`, and `ai/patterns/cli-command.md` where symbols or gate descriptions change |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Update `ai/patterns/cli-command.md` checklist to note `command.RegisterExamples` and `commandtest.AssertCommandPayloadContract` |

### Discovery (Mechanical Checklist from `ai/rules/repo-maintenance.md`)

| Discovery Surface | Update |
|-------------------|--------|
| Where an agent looks first (`ai/INDEX.md`) | Update the `./le cli grammar` and `./le cli catalog` rows and keyword table in `ai/INDEX.md` to name Gates 1-3 (`M1`/`M2`, `P1`/`P2`, `N1`/`N2`), `command.RegisterExamples`, and `commandtest.AssertCommandPayloadContract` |
| Rule preventing regression | `ai/rules/cli.md` already states the structured-data and `\| limit` rules; Gates 1-3 in `./le cli grammar` and example validation in `./le cli dispatch check` mechanically enforce them in CI (`TestTheRealCheckoutPassesAndWasRead` and `TestDispatchCheckValidatesDeclaredCommandExamples`) |
| Registry/inventory preventing drift | `command.ReadDeclarations()` is the single join for `Examples`, `Shape`, `Columns`, `AddressFields`, `Aliases`, `Operations`, and `Failures`; `TestEveryPublishedCatalogFieldReachesAReader` and `compareWikiCatalogProducer` prevent catalog surface drift |
| Verification proving it | `./le cli grammar`, `./le cli dispatch check`, `./le doc check all`, and unit tests across all changed packages plus `test/ui/command-help-examples.ci` |

## Design presentation

### What changes

This spec upgrades Ze's generated command catalog and installs four automated quality gates so no new operational command can drift away from Thomas's 2026-12-07 structured-tree and pipe model. Operators reading the generated command catalog get a single shared Pipe Operators Reference table at the top instead of ten lines of boilerplate repeated 634 times, readable prose without backslash-escaped periods and hyphens, and every command's `Usage`, declared `ColumnOrders`, and canonical `Examples` (declared once and shown across `show command help`, `ze help command`, `ze <cmd> --help`, the wiki catalog, and the website CLI Reference, and verified by `./le cli dispatch check`). Developers and CI get three debt-ledgered static gates in `./le cli grammar` (display metadata, display path purity, and pipe naming/alias parity) plus a shared runtime payload-vs-declaration contract helper (`commandtest.AssertCommandPayloadContract`) that Stage 2 and Stage 3 use while burning down the existing debt.

### Before and after

1. **Wiki catalog Markdown (`./le cli catalog`):**
   - **Before:** Every piped command repeated four lines of identical global-pipe boilerplate (`Always: json, ndjson, ...`, `When the answer has rows: ... -- this command has not declared...`, `While the command keeps answering: log`, `Local process only: save -- daemon-expanded...`), dropped `Usage` and `ColumnOrders` entirely, and escaped ordinary punctuation (`Show the running Ze version\.`, `schema\-hidden`).
   - **After:** One top-level `## Pipe operators` Reference table sits under `## Contents`, derived from `command.PipeOperatorCatalog()`. Each command prints clean prose (`Show the running Ze version.`), `Usage: ...`, `Column orders: ...`, a concise one-line pipe availability summary referencing the top-level table plus only its own `Named chains:` and `Command-specific:` entries, and `**Examples:**` when declared.
2. **Canonical command examples:**
   - **Before:** Command examples lived only as hand-written strings inside prose docs or offline `Usage` text, never checked when commands were renamed or moved.
   - **After:** A command declares structured `CommandExample{Command, Summary}` once via `command.RegisterExamples` or Stage 1 `CommandDecl.Examples`. The same example appears in `show command help`, `ze help command`, `ze <cmd> --help`, the wiki catalog, and the website CLI Reference, and `./le cli dispatch check` fails immediately if the command path stops resolving or the pipe chain becomes invalid.
3. **Automated command-quality gates (`./le cli grammar`):**
   - **Before:** `./le cli grammar` enforced `R1`-`R11` and `F1`-`F4`, allowing new `show`/`monitor` commands to omit `answer-shape` and `column-orders`, add new `show <x> detail`/`summary`/`status` subcommands or optional filter path leaves, or invent ad-hoc `| peer` / `| device` single-key pipes silently.
   - **After:** `./le cli grammar` also runs Gates 1-3 (`M1`/`M2`, `P1`/`P2`, `N1`/`N2`) with explicit debt ledgers seeded from the live checkout. Any new violation fails `./le cli grammar` with an actionable fix; resolving a tracked debt entry reports `FIXED, delete this entry` without reddening concurrent sessions.
4. **Runtime payload-vs-declaration verification (Gate 4):**
   - **Before:** Handlers could declare `answer-shape`, `column-orders`, `address-fields`, and pipe aliases that disagreed with the JSON keys their handlers actually emitted, or emit bare arrays / identity-keyed maps.
   - **After:** Calling `commandtest.AssertCommandPayloadContract(t, path, rawJSON)` in a handler test proves declared shape, named list envelope, lowercase kebab-case keys, column/address/alias key parity, and clean rendering through `| text`, `| table`, `| json`, and `| yaml`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep examples only in YANG `description` prose instead of a structured `CommandExample` registry | Prose cannot be cleanly extracted without fragile regex scraping (the exact defect that retired `syntax`), cannot be validated statically by `./le cli dispatch check`, and leaves external plugins unable to declare examples outside YANG |
| Fail `./le cli grammar` immediately on all ~240 pre-existing display-metadata and path-purity violations instead of seeding Feeder 7-style debt ledgers | Would block every commit across the repository until all 639 commands are refactored in Stage 3; Feeder 7's debt-ledger model already solves this cleanly by halting new drift on day one while burning down existing debt monotonically |
| Make Gate 1-3 a separate `./le cli pipe-gate` tool instead of extending `./le cli grammar` | Splits CLI static enforcement across two tools, requires separate CI/verify wiring, and duplicates the YANG command-tree walk that `cligrammar.Check` already performs |
| Put Gate 4 inside `internal/le/` instead of `internal/component/command/commandtest` | Product package tests (`internal/component/*`, `internal/plugins/*`) cannot import `internal/le/` (`TestNormalZeLinksNoInternalLe`), so a helper in `internal/le/` would be unusable by the command handler tests that need it |
| Defer `internal/le/site` and `internal/le/doc/yangcontract` updates to a follow-up spec | `TestEveryPublishedCatalogFieldReachesAReader` and `./le doc check all` would fail immediately on this spec's commit; updating every consumer in one coherent change preserves green gates |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Should Gate 3 (`N1`) flag ALL command-owned `ArgText` pipes with empty `Keys` (including pagination `cursor` on `show fleet alarm` and `community-list`/`as-path-list` on `show bgp rib`, tracked as debt to migrate to `\| limit <key> <value>`), or exempt a closed structural list of non-selector text pipes? | (a) (Recommended) Flag every non-generic command-owned `ArgText` pipe with empty `Keys` and seed existing ones in `pipeNamingDebt`, so `\| limit <key> <value>` is the one uniform server-side keyed filter rule everywhere; (b) Maintain a structural exemption list for non-identity filters like `cursor`, `community-list`, and `as-path-list` | (a) Approved 2026-12-08 |
| C-2 | Should `cmd/ze/command_help_page.go` (`ze <cmd> --help`) also render declared canonical `Examples` in this spec (via the already-existing `helpfmt.Page.Examples` field), alongside the four surfaces named in the skeleton (`show command help`, `ze help command`, wiki catalog, website CLI Reference)? | (a) (Recommended) Yes, wire `cmd/ze/command_help_page.go` in this spec (about 8 lines, matching how `Failures` is already wired there); (b) Keep `cmd/ze` untouched and cover only the four surfaces named in the skeleton | (a) Approved 2026-12-08 |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- define `CommandExample` types/registrars (`internal/component/command`), Stage 1 wire types (`pkg/plugin/rpc`, `pkg/plugin/sdk`, `internal/core/ipc/yang`), pure grammar rule signatures (`internal/component/command/grammar`), `commandtest.AssertCommandPayloadContract` stub (`internal/component/command/commandtest`), and write failing wiring tests for all five Wiring Test rows.
   - Inputs: Existing `failure.go`, `declared.go`, `ze-plugin-engine.yang`, `checker.go`, `cligrammar.go`, `cidispatch.go`, `commandtest.go`.
   - Outputs: Compiling signatures and failing wiring tests proving every entry point is connected.
   - Verify: Wiring tests fail because implementations are stubs.
2. **Phase: Canonical command examples across core, Stage 1, and help surfaces** -- implement `internal/component/command/example.go`, `declared.go` join, `ze-plugin-engine.yang` `list examples`, `internal/component/plugin/server` Stage 1 validation/lifecycle/`BuildCommandHelp`, `internal/plugins/help/help_command.go`, `cmd/ze/command_help_page.go`, and register canonical examples on `system command help` and `help command`.
   - Inputs: Phase 1 stubs and `failure.go` pattern.
   - Outputs: End-to-end example declaration, validation, and rendering on daemon help, offline help, and `ze <cmd> --help`.
   - Tests: `TestValidateCommandExamplesBoundsAndPrefix`, `TestRegisterAndLookupExamplesExactPathNoInheritance`, `TestDeclaredForCommandJoinsExamplesAcrossChannels`, `TestPluginEngineSchemaModelsCommandExamples`, `TestStage1ValidateExampleDecls`, `TestHelpCommandIncludesDeclaredExamples`, `TestCommandHelpPageIncludesDeclaredExamples`, plus `test/ui/command-help-examples.ci`.
   - Docs: Update `docs/architecture/api/commands.md`, `docs/architecture/api/process-protocol.md`, `docs/plugin-development/commands.md`.
3. **Phase: Improved catalog renderer, website CLI Reference, `doc/yangcontract`, and dispatch example validation** -- upgrade `internal/le/cli/catalog` (`catalog.go`, `render.go`), wire `examples` into `internal/le/site` (`catalog.go`, `commands.go`, `equivalentdetail.go`, `derived.go`, `catalogfields_test.go`), update `internal/le/doc/yangcontract` (`command_surfaces.go`, `command_render.go`), and add declared-example path+pipe validation to `internal/le/cli/dispatch`. Obtain independent `ze-test-judge` approval before refreshing golden/escaping expectations in `render_test.go`, `testdata/*.md`, `catalog_test.go`, and `command_render_test.go`.
   - Inputs: Phase 2 `Declared.Examples` and `command.PipeOperatorCatalog()`.
   - Outputs: Clean Markdown catalog with top-level pipe table, `Usage`, `ColumnOrders`, `Examples`, targeted prose escaping; green website field-coverage and `doc/yangcontract` checks; green `./le cli dispatch check` covering examples.
   - Tests: `TestRenderImprovedCatalogIncludesPipeReferenceUsageColumnsAndExamples`, `TestRenderTargetedProseEscaping`, `TestEveryPublishedCatalogFieldReachesAReader`, `TestValidateGeneratedWikiCommandSurfaceUpgradedFormat`, `TestDispatchCheckValidatesDeclaredCommandExamples`.
4. **Phase: Gates 1-3 in `command/grammar` and `internal/le/cli/grammar`** -- implement pure rules `M1`/`M2`, `P1`/`P2`, `N1`/`N2` in `internal/component/command/grammar`, wire them into `cligrammar.Check` and `report.go` with floored population counts and seeded Feeder 7-style debt ledgers (`displayMetadataDebt`, `displayPathDebt`, `pipeNamingDebt`).
   - Inputs: Live YANG command tree, `pluginregistry.AllWithoutYANG()`, `command.ReadDeclarations()`, and `command.PipeOperatorCatalog()`.
   - Outputs: `./le cli grammar` enforcing Gates 1-3 cleanly with zero open findings on the live checkout and failing loudly on unlisted violations.
   - Tests: `TestCheckDisplayMetadata`, `TestCheckDisplayPathPurity`, `TestCheckPipeNamingAndAliasFields`, `TestTheRealCheckoutPassesGatesOneThroughThreeAndWasRead`.
   - Docs: Update `docs/architecture/cli/root-namespace-grammar.md` and `ai/INDEX.md`.
5. **Phase: Gate 4 runtime payload-vs-declaration test helper (`internal/component/command/commandtest`)** -- implement `CheckCommandPayloadContract` and `AssertCommandPayloadContract` with full positive/negative unit tests and real-payload wiring tests.
   - Inputs: `command.DeclaredForCommand`, `command.ApplyPipes`, JSON payload inspection.
   - Outputs: Reusable test helper ready for Stage 2 and Stage 3 handler tests.
   - Tests: `TestCheckCommandPayloadContractValidatesAllRules`, `TestAssertCommandPayloadContractOnRealCommandPayloads`.
   - Docs: Update `docs/contributing/testing.md` and `ai/patterns/cli-command.md`.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-9 has an implementation and passing test; all four gates and all catalog improvements are wired |
| Correctness | `markdownLiteralProse` escapes Markdown syntax and table `|` without over-escaping prose `.` / `-`; Gate 1-3 debt ledgers key exact command+item so new violations on debt-listed commands still fail; `FIXED` entries never fail the gate |
| Naming | Every new JSON key (`examples`, `command`, `summary`, new `cligrammar.Result` fields) is lowercase kebab-case matching `ai/rules/cli.md` |
| Data flow | `command.ReadDeclarations().ForCommand` is the single join across all surfaces; `clicatalog.Render` derives its top-level pipe table from `command.PipeOperatorCatalog()` with no hand-copied operator list |
| Operator errors and doctor codes | Gate failures and Stage 1 example refusals state what is wrong, why, and the exact fix (`RegisterShape`, `RegisterColumns`, `\| limit <key> <value>`, valid bounds) |
| Rule: `ai/rules/testing.md` | Every modification to existing golden files or escaping assertions in `render_test.go` / `command_render_test.go` holds independent `ze-test-judge` approval before edit |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Improved `./le cli catalog` renderer (pipe table, `Usage`, `ColumnOrders`, `Examples`, targeted escaping) | `./le test unit pkg path ./internal/le/cli/catalog/` |
| Canonical `CommandExample` registry + Stage 1 IPC + all help/website surfaces | `./le test unit pkg path ./internal/component/command/`, `./internal/core/ipc/yang/`, `./internal/component/plugin/server/`, `./internal/plugins/help/`, `./internal/le/site/`, `./cmd/ze/`, and `./le test functional ui` (`command-help-examples.ci`) |
| `./le cli dispatch check` example validation | `./le test unit pkg path ./internal/le/cli/dispatch/` and `./le cli dispatch check` |
| Gates 1-3 (`M1`/`M2`, `P1`/`P2`, `N1`/`N2`) + debt ledgers | `./le test unit pkg path ./internal/component/command/grammar/`, `./internal/le/cli/grammar/`, and `./le cli grammar` |
| Gate 4 runtime payload-vs-declaration test helper | `./le test unit pkg path ./internal/component/command/commandtest/` |
| Synced `doc/yangcontract` validation + doc anchors | `./le test unit pkg path ./internal/le/doc/yangcontract/` and `./le doc check all` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Untrusted Stage 1 plugin declarations | `CommandDecl.Examples` arrives over the plugin socket; enforce cardinality cap (16), byte caps (512 per field), control-character ban, and `echoValue` clamping in every refusal message so a malicious external plugin cannot exhaust memory, inject terminal escapes, or panic the daemon |
| HTML/Markdown injection in catalog & website | Verify `CommandExample.Command` and `Summary` are HTML-escaped on website HTML pages, Markdown-escaped in wiki/mirrors, and safe inside backtick code spans (using `writeCodeSpan` dynamic backtick fencing) |
| Atomic file publication | Verify `clicatalog.Update` and `site` publishers continue writing via temp file + sync + rename with zero temp leftovers on failure |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup (with `ze-test-judge` approval if modifying an existing test) |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- Stage 2 (`spec-cli-pipe-column-modifiers.md`) depends on this spec and introduces `| transpose`, `| select`, `| hide`, `| get`, `| where`, `| sort`, `| status`, `| summary`, `| depth`, and `| recursive`. Keeping Gate 4's format list scoped to shipped renderers (`| text`, `| table`, `| json`, `| yaml`) in Stage 1 and letting Stage 2 append `| transpose` prevents a circular dependency between Stage 1 and Stage 2.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Mirror `internal/component/command/failure.go` for `CommandExample` (exact-path `declarationRegistry`, Stage 1 `CommandExampleDecl`, `ze-plugin-engine.yang` `list examples`) | Scrape examples from YANG `description` prose; built-in-only registry without Stage 1 support | Reuses a proven exact-path non-inheriting pattern, keeps external and compiled-in plugins equal, and makes examples structurally checkable by `./le cli dispatch check` |
| Extend `./le cli grammar` with Feeder 7-style keyed debt ledgers for Gates 1-3 (`M1`/`M2`, `P1`/`P2`, `N1`/`N2`) | Standalone `./le cli pipe-gate` command; hard-failing on all existing debt | Reuses the existing YANG + plugin walk and CI test (`TestTheRealCheckoutPassesAndWasRead`), stops new drift immediately, and lets Stage 3 burn down debt without concurrent-session gate breakage |
| Place Gate 4 (`AssertCommandPayloadContract`) in `internal/component/command/commandtest` | Place in `internal/le/cli/` | Product package tests cannot import `internal/le/`; `commandtest` is already the dedicated test-only helper package for command tests |
| Keep Gate 4's Stage 1 renderer checks to shipped operators (`\| text`, `\| table`, `\| json`, `\| yaml`) and let Stage 2 add `\| transpose` | Implement a stub `\| transpose` in Stage 1 | Avoids layering or stubbing a Stage 2 operator prematurely; Stage 2 depends on Stage 1 and adds `\| transpose` cleanly in one commit |

## Known Limitations

- **Debt burn-down across existing commands:** This spec installs Gates 1-3 with debt ledgers seeded from the live checkout so zero new drift enters. Burning down the existing ~240 display-metadata, ~51 path-purity, and ~20 pipe-naming debt rows is owned by `plan/post-release/features/spec-show-bgp-structured-tree.md` and `plan/post-release/features/spec-cli-command-rationalization-families.md`.
- **`| transpose` rendering check in Gate 4:** `| transpose` is introduced by `plan/post-release/features/spec-cli-pipe-column-modifiers.md` (which depends on this spec); that spec adds `| transpose` to `commandtest.CheckCommandPayloadContract` when registering the operator in `pipe_catalog.go`.
- **Sibling repository publication:** Regenerating and committing `../wiki/command-catalog.md` and `../gh-pages/data/cli-commands.json` in their separate checkouts is owned by `plan/post-release/engineering/spec-publish-the-regenerated-command-catalog.md`.
- **Canonical example rollout:** This spec builds the `CommandExample` mechanism and seeds real examples on `system command help` and `help command` to prove the full pipeline end to end; authoring canonical examples for every BGP and non-BGP command family happens in Stage 3 (`spec-show-bgp-structured-tree.md`, `spec-cli-command-rationalization-families.md`).

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-9 all demonstrated
- [ ] Every user story has a working path and a passing test (N-A: Scope is tooling)
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied: lint fixed rather than disabled, the focused check for the changed behavior run once with its OUTPUT PASTED, and any red named with the one-line reason it is scaffolding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: Scope is tooling with no protocol peer)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/engineering/spec-cli-catalog-and-pipe-gates.md` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
- **Gate 4 runtime payload-vs-declaration helper (`5c46a64e32`, aligned in `b2b604df4c`):** Added `CheckCommandPayloadContract`, `AssertCommandPayloadContract`, and `PayloadContractOptions` in `internal/component/command/commandtest/payload_contract.go` verifying declared `answer-shape`, named list envelopes (rejecting bare JSON arrays and identity-keyed row maps), recursive lowercase kebab-case keys, declared `column-orders`, `address-fields`, pipe-alias projections, and shipped renderers (`| text`, `| table`, `| json`, `| yaml`) through `command.ProcessPipesDefaultFormatResult`.
- **Canonical command examples across core, Stage 1 IPC, and help surfaces (`b2b604df4c`):** Added `CommandExample`, `PluginExamples`, `exampleRegistry`, `ValidateCommandExamples`, `RegisterExamples`, `ExamplesForCommand`, `PluginExamplesFromDecls`, `RegisterPluginExamples`, and `UnregisterPluginExamples` (`internal/component/command/example.go`), joined offline in `Declarations.ForCommand` and `Declarations.AllExamples` (`internal/component/command/declared.go`); added additive `CommandExampleDecl` and `CommandDecl.Examples` (`pkg/plugin/rpc/types.go`, `pkg/plugin/sdk/sdk_types.go`), `list examples` in `internal/core/ipc/yang/ze-plugin-engine.yang`, Stage 1 check `command-examples` + rollback/teardown in `internal/component/plugin/server/{stage1_checks.go,startup.go,restart.go}`, `BuildCommandHelp` `examples` key + examples on `system command help` (`system.go`), `ze help command` JSON/verbose output + examples on `help command` (`internal/plugins/help/{help_command.go,register.go}`), `ze <cmd> --help` (`cmd/ze/command_help_page.go`), and end-to-end UI functional test `test/ui/command-help-examples.ci`.
- **Upgraded catalog renderer, website CLI Reference, `doc/yangcontract`, and example dispatch (`27a5515300`):** Upgraded `internal/le/cli/catalog/render.go` with top-level `## Pipe operators` table derived from `command.PipeOperatorCatalog()`, `Usage:`, `Column orders:`, compact per-command `**Pipes:**` summaries preserving all four availability qualifiers, `**Examples:**`, and targeted `markdownLiteralProse`; wired `examples` into `internal/le/site/{catalog.go,commands.go,equivalentdetail.go,derived.go,catalogfields_test.go}`; synced `internal/le/doc/yangcontract/{command_surfaces.go,command_failures.go,command_render.go,command_examples.go}`; added `CheckDeclaredExamples` with zero-count floor to `internal/le/cli/dispatch/{cidispatch.go,report.go,resolver.go}`.
- **Gates 1-3 (`M1`/`M2`, `P1`/`P2`, `N1`/`N2`) and debt ledgers (`30ee596c5c`):** Added pure static rules `CheckDisplayMetadata`, `CheckDisplayPathPurity`, `CheckPipeNaming`, and `CheckPipeAliasFields` in `internal/component/command/grammar/display_gates.go`, wired into `internal/le/cli/grammar/{cligrammar.go,displaydebt.go,report.go,actions.go,cligrammar_exabgp.go}` with population floors and Feeder 7-style keyed debt ledgers (`displayMetadataDebt`, `displayPathDebt`, `pipeNamingDebt`).

### Bugs Found/Fixed
- Aligned `commandtest.checkPipeRenderers` (`internal/component/command/commandtest/payload_contract.go`) in `b2b604df4c` to route through `command.ProcessPipesDefaultFormatResult` so Gate 4 exercises the central pipe partitioner rather than calling `ParsePipe` + `ApplyPipes` directly.
- Repaired missing discovery rows in `ai/INDEX.md` during closure step 4 (updated `./le cli catalog` and `./le cli dispatch` descriptions and added keyword rows for `RegisterExamples`/`CommandExampleDecl` and `AssertCommandPayloadContract`/`CheckCommandPayloadContract`).

### Documentation Updates
- `docs/contributing/testing.md` (`5c46a64e32`): added `#### Command payload contract checks` with `<!-- source: internal/component/command/commandtest/payload_contract.go -- AssertCommandPayloadContract, CheckCommandPayloadContract -->`.
- `ai/patterns/cli-command.md` (`5c46a64e32`): updated online and local-data checklists with `command.RegisterExamples` and `commandtest.AssertCommandPayloadContract` and `<!-- source: internal/component/command/commandtest/payload_contract.go -- AssertCommandPayloadContract, CheckCommandPayloadContract -->`.
- `docs/architecture/api/commands.md` (`b2b604df4c`): documented `RegisterExamples` / `exampleRegistry` / `examples` in `system command help` and help surface table with source anchors (`internal/component/command/example.go`, `internal/component/command/declared.go`, `internal/component/plugin/server/system.go`).
- `docs/architecture/api/process-protocol.md` (`b2b604df4c`): documented Stage 1 `Command Example Declaration (Stage 1)` bounds and validation with source anchors (`pkg/plugin/rpc/types.go`, `internal/component/plugin/server/startup.go`, `stage1_checks.go`).
- `docs/plugin-development/commands.md` (`b2b604df4c`): documented `CommandDecl.Examples` and `Declaring Canonical Command Examples` with source anchors (`pkg/plugin/rpc/types.go`, `internal/component/command/example.go`).
- `docs/architecture/cli/root-namespace-grammar.md` (`30ee596c5c`): added `## Display metadata, path purity, and pipe gates (M1/M2, P1/P2, N1/N2)` with source anchors (`internal/component/command/grammar/display_gates.go`, `internal/le/cli/grammar/displaydebt.go`).
- `ai/INDEX.md` (`30ee596c5c` + closure Commit A): updated `./le cli grammar`, `./le cli catalog`, and `./le cli dispatch` task rows and added keyword table rows for Gates 1-3, `RegisterExamples`, and `AssertCommandPayloadContract`.
- `website/changes/fragments/cli-catalog-and-pipe-gates.md` (closure Commit A): operator-facing news fragment verified clean by `./le doc ste check`.
- `./le doc check all`: `Documentation tests PASSED` (exit 0; 0 drift, 582 YANG commands validated, 3184 digest anchors resolved).

### Deviations from Plan
- Several new unit test files were created as focused sibling files rather than appending into large existing test files (e.g., `example_stage1_test.go`, `help_command_examples_test.go`, `command_help_page_examples_test.go`, `render_improved_test.go`, `command_surfaces_upgraded_test.go`, `example_dispatch_test.go`, `display_gates_wiring_test.go`). Every test function name matches the TDD Test Plan verbatim.
- `cligrammar.Result.Text()` was switched to pointer receiver `(*Result).Text()` (`internal/le/cli/grammar/report.go`) so adding the Gate 1-3 fields satisfies `gocritic` `hugeParam` (>288B).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Phase 4 updated `ai/INDEX.md` only for `./le cli grammar` and Gates 1-3, omitting the Discovery table's updates for `./le cli catalog`, `./le cli dispatch`, `command.RegisterExamples`, and `commandtest.AssertCommandPayloadContract` | Spec Discovery table required all four entries in `ai/INDEX.md` | Closure step 4 / `/ze-review` step 4 `git grep ai/INDEX.md` | Repaired `ai/INDEX.md` in closure Commit A and verified with `./le doc ste check` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Top-level `## Pipe operators` Reference table + compact per-command pipes + `Usage` + `Column orders` | Done | `internal/le/cli/catalog/render.go` (`renderPipeOperatorReference`, `renderDetail`, `renderPipes`, `writeColumnOrders`) | Derives table from `command.PipeOperatorCatalog()`; preserves `**Pipes:** not available` |
| Targeted Markdown escaping in `markdownLiteralProse` | Done | `internal/le/cli/catalog/render.go` (`markdownLiteralProse`, `isMarkdownSyntaxByte`, `leadingBlockMarkerIndex`) | Keeps ordinary punctuation unescaped; escapes syntax bytes, table `|`, and CommonMark leading block triggers |
| Synced `doc/yangcontract` catalog surface validation | Done | `internal/le/doc/yangcontract/command_surfaces.go`, `command_examples.go`, `command_failures.go`, `command_render.go` | Validates top-level table, `Usage`, `Column orders`, compact pipes, targeted escaping, and `Examples` |
| Exact-path `CommandExample` registry + Stage 1 IPC + help & website surfaces | Done | `internal/component/command/{example.go,declared.go}`, `pkg/plugin/rpc/types.go`, `pkg/plugin/sdk/sdk_types.go`, `internal/core/ipc/yang/ze-plugin-engine.yang`, `internal/component/plugin/server/{stage1_checks.go,startup.go,restart.go,system.go}`, `internal/plugins/help/{help_command.go,register.go}`, `cmd/ze/command_help_page.go`, `internal/le/site/{catalog.go,commands.go,equivalentdetail.go,derived.go}` | Exact-path, non-inheriting, bounded (16 entries, 512B/field), full rollback, HTML/Markdown escaped; seeded on `system command help` and `help command` |
| `./le cli dispatch check` canonical example validation | Done | `internal/le/cli/dispatch/{cidispatch.go,report.go,resolver.go}` (`CheckDeclaredExamples`, `checkDeclaredExample`, `validateExamplePipeChain`) | Enforces non-zero `ExamplesChecked` floor, checks command resolution and pipe chains |
| Gate 1 (`M1`/`M2`) display metadata + debt ledger | Done | `internal/component/command/grammar/display_gates.go` (`CheckDisplayMetadata`), `internal/le/cli/grammar/displaydebt.go` (`displayMetadataDebt`, `checkDisplayPipeGates`) | Floored population, keyed debt ledger, `FIXED, delete this entry` reporting |
| Gate 2 (`P1`/`P2`) display path purity + debt ledger | Done | `internal/component/command/grammar/display_gates.go` (`CheckDisplayPathPurity`, `isComputationDisplayNode`), `internal/le/cli/grammar/displaydebt.go` (`displayPathDebt`) | Preserves zero-debt `R10`; exempts index-1 root subjects and Class A computation nodes |
| Gate 3 (`N1`/`N2`) pipe naming & alias parity + debt ledger | Done | `internal/component/command/grammar/display_gates.go` (`CheckPipeNaming`, `CheckPipeAliasFields`), `internal/le/cli/grammar/displaydebt.go` (`pipeNamingDebt`) | Choice C-1(a) implemented; generic operators derived from `command.PipeOperatorCatalog()` |
| Gate 4 runtime payload-vs-declaration contract helper | Done | `internal/component/command/commandtest/payload_contract.go` (`CheckCommandPayloadContract`, `AssertCommandPayloadContract`) | Checks shape, named list envelope, recursive kebab-case, columns, address-fields, aliases, and `| text`/`| table`/`| json`/`| yaml` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestRenderImprovedCatalogIncludesPipeReferenceUsageColumnsAndExamples` (`internal/le/cli/catalog/render_improved_test.go`), `TestRenderGoldenCatalogs` (`render_test.go`) | Top-level `## Pipe operators`, `Usage:`, `Column orders:`, compact `**Pipes:**`, `**Examples:**`, unpiped `**Pipes:** not available` |
| AC-2 | Done | `TestRenderTargetedProseEscaping` (`internal/le/cli/catalog/render_improved_test.go`), `TestRenderLiteralVerbLabelsAndHeadingAnchors` (`render_test.go`) | Ordinary punctuation unescaped; inline syntax, table `|`, and leading block markers escaped |
| AC-3 | Done | `TestValidateCommandExamplesBoundsAndPrefix`, `TestRegisterAndLookupExamplesExactPathNoInheritance`, `TestDeclaredForCommandJoinsExamplesAcrossChannels`, `TestPluginEngineSchemaModelsCommandExamples`, `TestStage1ValidateExampleDecls`, `TestHelpCommandIncludesDeclaredExamples`, `TestCommandHelpPageIncludesDeclaredExamples`, `TestEveryPublishedCatalogFieldReachesAReader`, `test/ui/command-help-examples.ci` | Built-in + Stage 1 plugin parity across all 5 operator/published surfaces; `omitempty` when absent |
| AC-4 | Done | `TestDispatchCheckValidatesDeclaredCommandExamples` (`internal/le/cli/dispatch/example_dispatch_test.go`) | Live checkout `ExamplesChecked > 0`; rejects dead path, unknown pipe, unknown `| limit <key>`, zero floor |
| AC-5 | Done | `TestCheckDisplayMetadata` (`internal/component/command/grammar/display_gates_test.go`), `TestTheRealCheckoutPassesGatesOneThroughThreeAndWasRead` (`internal/le/cli/grammar/display_gates_wiring_test.go`) | `M1`/`M2` pure rules + live checkout `DisplayMetadataChecked > 0` + `displayMetadataDebt` + `FIXED` check |
| AC-6 | Done | `TestCheckDisplayPathPurity` (`display_gates_test.go`), `TestTheRealCheckoutPassesGatesOneThroughThreeAndWasRead` (`display_gates_wiring_test.go`) | Zero-debt `R10` preserved; `P1`/`P2` pure rules + `displayPathDebt` + index-1 and Class A exemptions |
| AC-7 | Done | `TestCheckPipeNamingAndAliasFields` (`display_gates_test.go`), `TestTheRealCheckoutPassesGatesOneThroughThreeAndWasRead` (`display_gates_wiring_test.go`) | `N1`/`N2` pure rules (Choice C-1(a)) + `pipeNamingDebt` + generic catalog derivation |
| AC-8 | Done | `TestCheckCommandPayloadContractValidatesAllRules`, `TestAssertCommandPayloadContractOnRealCommandPayloads`, `TestCheckCommandPayloadContractValidatesShippedRenderers` (`internal/component/command/commandtest/payload_contract_test.go`) | Positive/negative checks over all rules + shipped renderers (`text`, `table`, `json`, `yaml`) |
| AC-9 | Done | `TestValidateGeneratedWikiCommandSurfaceUpgradedFormat` (`internal/le/doc/yangcontract/command_surfaces_upgraded_test.go`), `TestEveryPublishedCatalogFieldReachesAReader` (`internal/le/site/catalogfields_test.go`), `./le doc check all` | `Documentation tests PASSED` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestValidateCommandExamplesBoundsAndPrefix` | Done | `internal/component/command/example_test.go:49` | Exact name |
| `TestRegisterAndLookupExamplesExactPathNoInheritance` | Done | `internal/component/command/example_test.go:20` | Exact name |
| `TestDeclaredForCommandJoinsExamplesAcrossChannels` | Done | `internal/component/command/declared_test.go:409` | Exact name |
| `TestPluginEngineSchemaModelsCommandExamples` | Done | `internal/core/ipc/yang/command_examples_schema_test.go:24` | Exact name |
| `TestStage1ValidateExampleDecls` | Done | `internal/component/plugin/server/example_stage1_test.go:39` | Exact name (dedicated sibling file) |
| `TestHelpCommandIncludesDeclaredExamples` | Done | `internal/plugins/help/help_command_examples_test.go:34` | Exact name (dedicated sibling file) |
| `TestCommandHelpPageIncludesDeclaredExamples` | Done | `cmd/ze/command_help_page_examples_test.go:24` | Exact name (dedicated sibling file) |
| `TestRenderImprovedCatalogIncludesPipeReferenceUsageColumnsAndExamples` | Done | `internal/le/cli/catalog/render_improved_test.go:20` | Exact name (dedicated sibling file) |
| `TestRenderTargetedProseEscaping` | Done | `internal/le/cli/catalog/render_improved_test.go:91` | Exact name (dedicated sibling file) |
| `TestEveryPublishedCatalogFieldReachesAReader` | Done | `internal/le/site/catalogfields_test.go:307` | Exact name |
| `TestValidateGeneratedWikiCommandSurfaceUpgradedFormat` | Done | `internal/le/doc/yangcontract/command_surfaces_upgraded_test.go:26` | Exact name (dedicated sibling file) |
| `TestDispatchCheckValidatesDeclaredCommandExamples` | Done | `internal/le/cli/dispatch/example_dispatch_test.go:34` | Exact name (dedicated sibling file) |
| `TestCheckDisplayMetadata` | Done | `internal/component/command/grammar/display_gates_test.go:28` | Exact name |
| `TestCheckDisplayPathPurity` | Done | `internal/component/command/grammar/display_gates_test.go:126` | Exact name |
| `TestCheckPipeNamingAndAliasFields` | Done | `internal/component/command/grammar/display_gates_test.go:262` | Exact name |
| `TestTheRealCheckoutPassesGatesOneThroughThreeAndWasRead` | Done | `internal/le/cli/grammar/display_gates_wiring_test.go:24` | Exact name (dedicated sibling file) |
| `TestCheckCommandPayloadContractValidatesAllRules` | Done | `internal/component/command/commandtest/payload_contract_test.go:174` | Exact name |
| `TestAssertCommandPayloadContractOnRealCommandPayloads` | Done | `internal/component/command/commandtest/payload_contract_test.go:99` | Exact name |
| `test-command-help-examples` | Done | `test/ui/command-help-examples.ci` | End-to-end daemon + offline functional test |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| All 67 files across `5c46a64e32`, `b2b604df4c`, `27a5515300`, `30ee596c5c` | Done | Every file sits under one of the 14 declared `## Subsystems changed` directories or is a planned doc/test (`test/ui/command-help-examples.ci`, 6 doc pages, `ai/INDEX.md`) |

### Audit Summary
- **Total items:** 37 (9 task requirements, 9 ACs, 19 tests)
- **Done:** 37
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0 (test file locations noted under Deviations; all test names exact)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Upgrade `./le cli catalog` Markdown renderer (`## Pipe operators` table, `Usage`, `Column orders`, compact pipes, targeted escaping) and sync `doc/yangcontract` | Unit tests + doc gate | `TestRenderImprovedCatalogIncludesPipeReferenceUsageColumnsAndExamples`, `TestRenderTargetedProseEscaping` (`internal/le/cli/catalog/render_improved_test.go`), `TestValidateGeneratedWikiCommandSurfaceUpgradedFormat` (`internal/le/doc/yangcontract/command_surfaces_upgraded_test.go`), `./le doc check all` (`Documentation tests PASSED`) |
| Add canonical command-example declaration channel across built-ins, Stage 1 plugins, `show command help`, `ze help command`, `ze <cmd> --help`, wiki catalog, website CLI Reference, and `./le cli dispatch check` | Functional `.ci` + unit tests | `test/ui/command-help-examples.ci` (drives real daemon `show command help name system command help | json` and offline `ze help command --json`), `TestStage1ValidateExampleDecls` (`internal/component/plugin/server/example_stage1_test.go`), `TestCommandHelpPageIncludesDeclaredExamples` (`cmd/ze/command_help_page_examples_test.go`), `TestEveryPublishedCatalogFieldReachesAReader` (`internal/le/site/catalogfields_test.go`), `TestDispatchCheckValidatesDeclaredCommandExamples` (`internal/le/cli/dispatch/example_dispatch_test.go`) |
| Enforce Gates 1-3 (`M1`/`M2`, `P1`/`P2`, `N1`/`N2`) with Feeder 7-style keyed debt ledgers in `./le cli grammar` | Unit + live checkout gate | `TestCheckDisplayMetadata`, `TestCheckDisplayPathPurity`, `TestCheckPipeNamingAndAliasFields` (`internal/component/command/grammar/display_gates_test.go`), `TestTheRealCheckoutPassesGatesOneThroughThreeAndWasRead` (`internal/le/cli/grammar/display_gates_wiring_test.go`) |
| Provide Gate 4 runtime payload-vs-declaration test helper (`commandtest.AssertCommandPayloadContract` / `CheckCommandPayloadContract`) | Unit tests over real payloads | `TestCheckCommandPayloadContractValidatesAllRules`, `TestAssertCommandPayloadContractOnRealCommandPayloads`, `TestCheckCommandPayloadContractValidatesShippedRenderers` (`internal/component/command/commandtest/payload_contract_test.go`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none (all Stage 1 deliverables landed across `5c46a64e32`, `b2b604df4c`, `27a5515300`, and `30ee596c5c`) | Out-of-scope follow-ups (`| transpose` addition to Gate 4, Stage 3/4 debt burn-down and family examples, sibling `../wiki` and `../gh-pages` publication) were explicitly scoped to downstream specs | `plan/post-release/features/spec-cli-pipe-column-modifiers.md`, `plan/post-release/features/spec-show-bgp-structured-tree.md`, `plan/post-release/features/spec-cli-command-rationalization-families.md`, `plan/post-release/engineering/spec-publish-the-regenerated-command-catalog.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/cli-catalog-and-pipe-gates-26e5fe50-ed3b-479b-b688-37baa1bcf4da.md` |
| `./le spec review check` | `review_gate: OK (57 code files, clean, hashes match tmp/review/cli-catalog-and-pipe-gates-26e5fe50-ed3b-479b-b688-37baa1bcf4da.md)` |
| Rounds | 1 (CLEAN: 0 BLOCKER, 0 ISSUE, 1 doc-discovery NOTE repaired in `ai/INDEX.md`) |
| Reviewer lenses used | logic+wiring, security+edge-cases, design-docs(123 committed rows)+style(7 questions + `./le go style check`)+spec-completeness(`/ze-review-spec`) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | NOTE (doc discovery) | `ai/INDEX.md` omitted updated descriptions for `./le cli catalog`/`./le cli dispatch` and keyword rows for `RegisterExamples` and `AssertCommandPayloadContract` | `ai/INDEX.md:351-352,605-606` | Updated `ai/INDEX.md` in closure Commit A; verified with `./le doc ste check` |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/command/example.go` & `example_test.go` | Yes | `ls -la`: 10193B, 13761B |
| `internal/component/command/commandtest/payload_contract.go` & `payload_contract_test.go` | Yes | `ls -la`: 15966B, 18632B |
| `internal/component/command/grammar/display_gates.go` & `display_gates_test.go` | Yes | `ls -la`: 14950B, 12681B |
| `internal/le/cli/grammar/displaydebt.go`, `display_gates_wiring_test.go`, `cligrammar_exabgp.go` | Yes | `ls -la`: 59324B, 5482B, 413B |
| `internal/le/cli/catalog/render_improved_test.go` | Yes | `ls -la`: 7923B |
| `internal/le/cli/dispatch/example_dispatch_test.go` | Yes | `ls -la`: 4847B |
| `internal/le/doc/yangcontract/command_examples.go` & `command_surfaces_upgraded_test.go` | Yes | `ls -la`: 20837B, 10333B |
| `internal/core/ipc/yang/command_examples_schema_test.go` | Yes | `ls -la`: 3684B |
| `internal/component/plugin/server/example_stage1_test.go` | Yes | `ls -la`: 12835B |
| `internal/plugins/help/help_command_examples_test.go` | Yes | `ls -la`: 6674B |
| `cmd/ze/command_help_page_examples_test.go` | Yes | `ls -la`: 2903B |
| `test/ui/command-help-examples.ci` | Yes | `ls -la`: 2237B |
| `website/changes/fragments/cli-catalog-and-pipe-gates.md` | Yes | Created in Commit A; `./le doc ste check` OK |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Top-level `## Pipe operators`, `Usage`, `Column orders`, compact `**Pipes:**`, `**Examples:**` | Read `internal/le/cli/catalog/render.go` (`renderPipeOperatorReference`, `renderDetail`, `renderPipes`, `renderExamples`, `writeColumnOrders`); `./le go style check` OK; `TestRenderImprovedCatalogIncludesPipeReferenceUsageColumnsAndExamples` at `render_improved_test.go:20` |
| AC-2 | Targeted Markdown escaping preserves prose punctuation while escaping syntax + table `|` | Read `internal/le/cli/catalog/render.go` (`markdownLiteralProse`, `isMarkdownSyntaxByte`, `leadingBlockMarkerIndex`); `TestRenderTargetedProseEscaping` at `render_improved_test.go:91` |
| AC-3 | Canonical examples across `command`, Stage 1 IPC, `BuildCommandHelp`, `help command`, `cmd/ze`, catalog, site | Read `example.go`, `declared.go`, `ze-plugin-engine.yang:598-630`, `stage1_checks.go`, `startup.go`, `restart.go`, `system.go`, `help_command.go`, `command_help_page.go`, `internal/le/site/{catalog,commands,equivalentdetail,derived}.go`; `test/ui/command-help-examples.ci` |
| AC-4 | `./le cli dispatch check` validates declared example paths and pipes with floor > 0 | Read `internal/le/cli/dispatch/cidispatch.go:152-320` (`CheckDeclaredExamples`, `checkDeclaredExample`, `validateExamplePipeChain`); `TestDispatchCheckValidatesDeclaredCommandExamples` at `example_dispatch_test.go:34` |
| AC-5 | Gate 1 (`M1`/`M2`) + `displayMetadataDebt` + floor | Read `internal/component/command/grammar/display_gates.go:135-172` (`CheckDisplayMetadata`) and `internal/le/cli/grammar/displaydebt.go:520-605`; `TestCheckDisplayMetadata` and `TestTheRealCheckoutPassesGatesOneThroughThreeAndWasRead` |
| AC-6 | Gate 2 (`P1`/`P2`) + `displayPathDebt` + R10 preserved | Read `display_gates.go:177-271` (`CheckDisplayPathPurity`, `isComputationDisplayNode`) and `displaydebt.go`; `TestCheckDisplayPathPurity` |
| AC-7 | Gate 3 (`N1`/`N2`) + `pipeNamingDebt` + Choice C-1(a) | Read `display_gates.go:275-475` (`CheckPipeNaming`, `CheckPipeAliasFields`, `genericPipeOperators` derived from `PipeOperatorCatalog()`); `TestCheckPipeNamingAndAliasFields` |
| AC-8 | Gate 4 `AssertCommandPayloadContract` / `CheckCommandPayloadContract` | Read `internal/component/command/commandtest/payload_contract.go:54-576`; `TestCheckCommandPayloadContractValidatesAllRules`, `TestAssertCommandPayloadContractOnRealCommandPayloads`, `TestCheckCommandPayloadContractValidatesShippedRenderers` |
| AC-9 | Synced `doc/yangcontract`, site field test, `./le doc check all` | Ran `./le doc check all`: `Documentation tests PASSED` (exit 0); `TestValidateGeneratedWikiCommandSurfaceUpgradedFormat` at `command_surfaces_upgraded_test.go:26`, `TestEveryPublishedCatalogFieldReachesAReader` at `catalogfields_test.go:307` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze show command help name "system command help" \| json` (live daemon over SSH) and `ze help command --json` (offline) | `test/ui/command-help-examples.ci` | Yes — read full 61-line file: boots daemon (`ze init` + `ze start`), runs both commands, asserts exact `examples` JSON arrays carrying `command` and `summary` for both `system command help` and `help command` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `ze-test-judge` approved all 3 golden fixtures and 10 modified test functions in commit `27a5515300` (`Test-judge:` + `Weakening-approved:` trailers); `./le test weakened check base origin/main` reports 0 findings in this spec's files |
| A-2 | confirmed | `shippedRenderers` in `payload_contract.go:29` validates `text`, `table`, `json`, `yaml`; `TestCheckCommandPayloadContractValidatesShippedRenderers` confirms `transpose` is absent until Stage 2 |
| A-3 | confirmed | `collectVisibleCommands` (`displaydebt.go:610-700`) unites YANG tree, `pluginregistry.AllWithoutYANG()`, and non-`le` `command.ListLocal()`, gated by `command.PipeLayerReached` |
| A-4 | confirmed | `isComputationDisplayNode` (`display_gates.go:246-271`) mirrors `R10` mandatory non-flag subject leaf exclusion and passed live checkout verification |
| A-5 | confirmed | `displaydebt.go` imports `plugin/registry` and `plugin/server` cleanly with `cligrammar_exabgp.go` (`//go:build ze_exabgp`) preserving feature-gate isolation |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| API/RPC (`docs/architecture/api/commands.md`) | Commit `b2b604df4c`: documents `RegisterExamples`, `exampleRegistry`, `examples` in `system command help` with source anchors; `./le doc check all` passed | Yes |
| Plugin SDK/protocol (`docs/architecture/api/process-protocol.md`, `docs/plugin-development/commands.md`) | Commit `b2b604df4c`: documents `CommandDecl.Examples`, `CommandExampleDecl`, Stage 1 bounds with source anchors; `./le doc check all` passed | Yes |
| Test infrastructure & pattern (`docs/contributing/testing.md`, `ai/patterns/cli-command.md`) | Commit `5c46a64e32`: documents `AssertCommandPayloadContract` / `CheckCommandPayloadContract` and `RegisterExamples` with source anchors; `./le doc check all` passed | Yes |
| Internal architecture (`docs/architecture/cli/root-namespace-grammar.md`) | Commit `30ee596c5c`: documents Gates 1-3 (`M1`/`M2`, `P1`/`P2`, `N1`/`N2`) and debt ledgers with source anchors; `./le doc check all` passed | Yes |
| Discovery index (`ai/INDEX.md`) | Commit `30ee596c5c` + closure Commit A: updated `./le cli grammar`, `./le cli catalog`, `./le cli dispatch` rows and keyword table; `./le doc ste check` OK | Yes |
| News fragment (`website/changes/fragments/cli-catalog-and-pipe-gates.md`) | Created in Commit A with `spec: cli-catalog-and-pipe-gates`, `topic: CLI`, six required headings; `./le doc ste check` OK | Yes |
| Categories answered No (feature maturity, config syntax, CLI verb additions, wire format, RFCs, comparison, route metadata, metrics, inventory) | `git show --name-only` across all 4 commits touches no `features/*.md`, no operator `-conf.yang`, no new CLI verb, no protocol wire/RFC code, no metrics | Yes |
