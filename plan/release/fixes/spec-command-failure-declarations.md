# Spec: a command declares the ways it can fail

<!-- DESIGN-TIME template: everything that must exist BEFORE code is written.
     The closure half lives in plan/templates/TEMPLATE-CLOSURE.md and is
     APPENDED by /ze-close at step 1. -->

| Field | Value |
|-------|-------|
| Status | done |
| Scope | cli |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | The commands `plan/release/fixes/spec-rfc2545-readvertise-on-condition-flip.md` adds or extends (`request bgp rib refresh-selected`, `request bgp rib refeed-local`, `request bgp adj-rib-in replay-routes`) and the existing `clear bgp rib out-excluding-owner` it found a failure in owe their failure declarations in the release, so the declaration they record into must exist in the release too. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-04 |

Scope is `cli`: the declaration is part of the command model and of the
help and documentation surfaces derived from it. No wire protocol, so the
protocol blocks below (RFC summaries, interop tests, RFC documentation) do
not apply.

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Thomas, on 2026-11-30 (voice-transcribed): "Make it optional and record it
for the new command. We can backfill progressively as we go back through the
commands and when we detect that they're failing."

The rule as recorded (`ai/META-DECISIONS-SITUATIONAL.md`, "CLI, config, and
daemon surfaces", last bullet; committed on main as b524cccf11): a command
may declare in its registration the ways it can fail, each with what the
operator sees and the command that fixes it, and the documentation of its
failures is generated from that declaration. The declaration is optional: no
gate refuses a command that has none. Work that adds a command, or that finds
a way an existing command fails, records that failure in the command's
declaration, so the commands gain theirs as work reaches them.

Scope: an optional per-command failure declaration held once in the command
registry (for built-in commands and for running plugins via Stage 1
`CommandDecl`) and in compiled-in plugin registrations (`Registration.Commands`),
validated at Stage 1 and at `init()` with shared bounds and control-character
checks, and read by every command help surface (`show command help`, `system
command help`, `plugin command help`, `ze <verb> ... --help`, `ze help command`)
and every generated documentation surface (`./le cli catalog`, `./le cli list`,
`./le doc yang-contract`, and `./le site`).

First consumer: `plan/release/fixes/spec-rfc2545-readvertise-on-condition-flip.md`
(its AC-12). Its new commands `request bgp rib refresh-selected` and
`request bgp rib refeed-local`, and the command it extends,
`request bgp adj-rib-in replay-routes`, record their failures; all three are
hidden. It also records the failure it found in the existing command
`clear bgp rib out-excluding-owner`, which is not hidden. Its tests read each
declaration from the command registry (`command.DeclaredForCommand` offline and
`command.FailuresForCommand` when registered into the live registry).

### Designed Mechanism

#### 1. Declaration Shape and Wire Contract

One value type describes a single declared failure mode, carrying what the
operator sees, an optional explanation of why it happens or matters (matching
`opererr.Error`), and the exact command or action that fixes it.

| Go Type (Package) | Field | Type | JSON Key | Requirement and Rule |
|-------------------|-------|------|----------|----------------------|
| `CommandFailureDecl` (`pkg/plugin/rpc`, re-exported as `sdk.CommandFailureDecl` in `pkg/plugin/sdk`) | `Message` | `string` | `message` | Required, non-empty after trim, one line (no control characters including newline, CR, tab, ESC, DEL), at most 512 bytes (`command.MaxFailureMessageBytes`) |
| `CommandFailureDecl` | `Why` | `string` | `why,omitempty` | Optional (Choice C-2); when present, non-empty after trim, one line (no control characters), at most 512 bytes (`command.MaxFailureWhyBytes`) |
| `CommandFailureDecl` | `Fix` | `string` | `fix` | Required, non-empty after trim, one line (no control characters), at most 512 bytes (`command.MaxFailureFixBytes`); the exact command or corrective action alone without a leading `fix: ` prefix, matching `opererr.New` and `rpc.DoctorCheckDiagnostic.Fix` |
| `CommandDecl` (`pkg/plugin/rpc`) | `Failures` | `[]CommandFailureDecl` | `failures,omitempty` | Optional, at most 64 entries per command (`command.MaxFailuresPerCommand`), no exact duplicate `(Message, Why, Fix)` entries within one command; absent or empty means the command declares no failures |
| `CommandFailure` (`internal/component/command`) | `Message`, `Why`, `Fix` | `string` | `message`, `why,omitempty`, `fix` | Internal command-model twin of `CommandFailureDecl`, used by `failureRegistry`, `Declared.Failures`, help surfaces, and catalog generators |

In `internal/core/ipc/yang/ze-plugin-engine.yang`, `declare-registration` ->
`list command` gains an optional `list failures` (`ordered-by user`,
`max-elements 64`) with leaves `message` (mandatory), `why` (optional), and
`fix` (mandatory).

#### 2. Sixth Per-Command Registry: Exact-Path Semantics

`failureRegistry` sits beside the five existing per-command registries in
`internal/component/command`, implemented with the same
`declarationRegistry[[]CommandFailure]` in `column_order.go`:

| Property | Behavior | Why |
|----------|----------|-----|
| Backing structure | `newDeclarationRegistry("command failures", func(f []CommandFailure) bool { return len(f) == 0 })` | Reuses `declare`, `declareFor`, `withdraw`, `ownerOf`, `reset`, and `emptyForTest` with zero duplicated registry code |
| Lookup semantics | **Exact command path** (`failureRegistry.get(command)`), normalized lowercase with single spaces; **no prefix inheritance** and no `RegisterChildBoundary` needed | A failure mode belongs to one command's handler alone. A child command such as `show bgp rib status` must never inherit failures declared on `show bgp rib`, and AC-12's bidirectional test requires exact handler-to-declaration correspondence |
| In-tree built-in write | `command.RegisterFailures(commands []string, failures ...CommandFailure)` called from `init()` | Validates with the shared `ValidateCommandFailures` helper and calls `failureRegistry.declare`; panics with `BUG:` on invalid input or conflicting non-empty declarations for the same path, matching `RegisterShape` and `RegisterColumns` |
| Plugin Stage 1 write | `command.PluginFailuresFromDecls(commands []rpc.CommandDecl)` + `command.RegisterPluginFailures(owner string, declared []PluginFailures)` | Validates without panicking; writes via `failureRegistry.declareFor(owner, path, copy)` and rolls back all entries of that call on first conflict, matching `RegisterPluginShapes` |
| Plugin stop / rollback | `command.UnregisterPluginFailures(owner string)` | Calls `failureRegistry.withdraw(owner)`, restoring any prior path state on Stage 1 failure rollback, plugin stop, or plugin restart, matching `UnregisterPluginShapes` |
| Live daemon read | `command.FailuresForCommand(name string) []CommandFailure` | Reads `failureRegistry.get(name)` and returns a defensive clone (or `nil` when absent or empty) |
| Offline / compiled-tree read | `command.DeclaredForCommand(name string) Declared` (gaining `Failures []CommandFailure`) | Joins exact-path `failureRegistry.get(name)` with exact-path compiled-in `pluginregistry.All()` `Registration.Commands` (same `declarationSite` precedence at equal path: non-empty in-tree registry entry wins over plugin entry; empty floor yields to non-empty plugin entry; absent yields to plugin entry) |

#### 3. Stage 1 Validation, Conformance, and Compiled-Tree Checks

1. `internal/component/command` exports `ValidateCommandFailures(commandName string, failures []CommandFailure) error` (checking non-empty command path when `len(failures) > 0`, count bound `<= 64`, each `Message` and `Fix` non-empty after trim, each `Why` either empty or non-empty after trim, byte lengths `<= 512`, one-line control-character ban `c >= 0x20 && c != 0x7f`, and no duplicate `(Message, Why, Fix)` entries).
2. `internal/component/plugin/server/startup.go` adds `validateFailureDecls(commands []rpc.CommandDecl) error` calling the shared validation rules and clamping untrusted strings in error messages via `clampDeclared`.
3. `internal/component/plugin/server/stage1_checks.go` registers `"command-failures"` in `stage1Checks` (`stage1PhaseSink`, `isolated`, right after `"help-texts"`), so both the running daemon and offline conformance (`JudgeDeclaration` / `./le plugin conformance check` / `ze show plugin conformance run`) enforce the exact same check.
4. `internal/component/plugin/server/startup.go` (`onRegistration`) calls `registerPluginFailures(reg.Name, input.Commands)` right after `registerPluginShapes` under `startupRegistrationMu`, unwinding earlier writes on failure and unwinding `command.UnregisterPluginFailures(reg.Name)` on any later Stage 1 failure. `restart.go` (`releasePluginRegistrations`) calls `command.UnregisterPluginFailures(proc.Name())` beside `command.UnregisterPluginShapes(proc.Name())`.
5. `internal/component/plugin/all/all_test.go` adds `TestEveryDeclaredFailureIsOneStage1Accepts` beside `TestEveryDeclaredShapeIsOneStage1Accepts`, checking every compiled-in plugin's `Registration.Commands` against the Stage 1 failure validator.
6. `./le plugin declarations check` (`internal/le/plugin/declarations`) already compares every field set on `CommandDecl` literals generically via `entryFields` and verifies shared `commandDecls()` calls, so compiled-in vs Stage 1 drift on `Failures` is caught automatically with no edit to that checker.
7. `registry.Register` deep-clones `Registration` via reflection (`cloneRegistration` in `registration_clone.go`), so `CommandDecl.Failures` is deep-copied automatically with no edit to `registry`.

#### 4. Help and Generated Documentation Surfaces

Every reader derives from the one declaration; no surface holds a second copy,
and any command with no failure declaration produces byte-for-byte identical
output to today.

| Surface | Reader | Visible command with failures | Visible command without failures | Hidden command with failures (AC-2) |
|---------|--------|-------------------------------|----------------------------------|-------------------------------------|
| Daemon per-command help (`show command help`, `system command help`, `plugin command help`, MCP `show_command_help`) | `pluginserver.BuildCommandHelp` reading `command.FailuresForCommand(cmd.Name)` | Emits `"failures"` key (`[]command.CommandFailure`) in response payload | Key omitted (unchanged) | Answered when looked up by exact name (matching existing `Lookup` behavior); remains hidden from `command list` and completion |
| Offline CLI help (`ze <verb> ... --help`) | `cmd/ze/command_help_page.go` `commandHelpPage` reading `command.DeclaredForCommand(cmdPath).Failures` -> `helpfmt.Page.Failures` | Renders a `Failures:` section below usage/subcommands (problem line, optional indented why, `fix: <command>` line, wrapped at `Page.Width`, respecting `NO_COLOR`) | No `Failures:` section (unchanged) | Hidden from parent subcommand listings; renders if exact path is queried |
| Live command catalog (`ze help command`, `--verbose`, `--json`, `show command catalog`) | `internal/plugins/help/help_command.go` reading `command.DeclaredForCommand(path).Failures` | Carries `failures` (`omitempty`) in `--json` and renders `failures:` block in `--verbose` | Key and block omitted (unchanged) | Kept hidden from `ze help command` (operator listing stays unchanged per AC-2 Permitted Survivors) |
| Generated Markdown catalog (`./le cli catalog update/check`) | `internal/le/cli/catalog` (`Collect`, `CollectHiddenFailures`, `Render`) | Renders `**Failures:**` table (`\| Error \| Why \| Fix \|`) inside the command's `###` detail section | No `**Failures:**` table (unchanged) | Under Choice C-1 Option (a) (recommended): rendered in a dedicated `## Hidden commands` section at the end of the generated catalog (only when at least one hidden command declares failures; omitted from verb summary tables and operator command total) |
| Command inventory (`./le cli list`) | `internal/le/cli/list` reading `command.DeclaredForCommand(entry.Path).Failures` | Carries `failures` (`omitempty`) in JSON output | Key omitted (unchanged) | Already included in `./le cli list`; carries `failures` (`omitempty`) in JSON output |
| Contract validator (`./le doc yang-contract`) | `internal/le/doc/yangcontract` (`publishedCommand`, `command_render.go`, `command_surfaces.go`) | Decodes `failures`, renders in contract fixtures, and validates wiki and website surfaces against them | Unchanged | Validates the `## Hidden commands` section (Option (a)) against `CollectHiddenFailures()` |
| Website (`./le site build`, `TestEveryPublishedCatalogFieldReachesAReader`) | `internal/le/site` (`catalog.go`, `commands.go`, `equivalentdetail.go`, `derived.go`, `catalogfields_test.go`) | Renders declared failures on CLI Reference, Command Equivalents Detail pages (HTML + Markdown mirrors), and `llms.txt` | Unchanged | Under Choice C-1 Option (a): renders collapsible "Hidden commands with declared failures" section at the bottom of the CLI Reference page (HTML + Markdown mirror), fed from `data/hidden-command-failures.json` |
| MCP `tools/list` | `cmd/ze/hub/command_meta.go` | Unchanged (compact tool descriptions stay lean; MCP callers inspect full failures via `show_command_help`, consistent with `answer-shape`, `column-orders`, `address-fields`, and `pipe-operations`) | Unchanged | Hidden commands remain omitted from `tools/list` |

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/api/commands.md` - "Per-command declarations: what a command says about itself", the five registries a failure declaration sits beside
  -> Constraint: `commandRegistry[T]` and `declarationRegistry[T]` in `column_order.go` own the per-command registries; failure declarations use `declarationRegistry[[]CommandFailure]` with exact-path `get` (no prefix inheritance) so a subcommand never inherits its parent's handler failures
- [ ] `docs/architecture/plugin/plugin-system.md` - "The process boundary": a command declared to one reader only
  -> Constraint: `Registration.Commands` and the Stage 1 `sdk.Registration.Commands` must come from one `commandDecls()` function so compiled-tree catalog readers and the running daemon agree, enforced by `./le plugin declarations check`
- [ ] `docs/architecture/api/process-protocol.md` - Stage 1 declaration of commands
  -> Constraint: an `rpc` JSON tag is wire for third-party plugins in any language; `failures` is optional (`omitempty`) so existing plugins keep working unchanged, and every text field is bounded and control-character free at Stage 1
- [ ] `docs/architecture/cli/error-surface.md` - "The operator error"
  -> Constraint: an operator error has problem, why, and `fix: <command>` alone on the last line; the failure declaration's `fix` field stores the command alone without a leading `fix: ` label, matching `opererr.New` and `rpc.DoctorCheckDiagnostic.Fix`
- [ ] `docs/plugin-development/protocol.md` - Stage 1 `commands` table and Query Mode
  -> Constraint: external plugin authors declare failures through the same pure Stage 1 `CommandDecl` value written in `ZE_PLUGIN_MODE=declare`

**Key insights:**
- Assumption A-1 validated by grep: no failure declaration exists today on any reader.
- Help, usage, completion, and generated docs derive from the owner's registration and schema, never written in a second place (`ai/doors/commands-cli.md`, Boundaries).
- `TestEveryPublishedCatalogFieldReachesAReader` (`internal/le/site/catalogfields_test.go`) inspects `internal/plugins/help/help_command.go` `commandEntry` by AST and requires every published JSON key on `ze help command --json` to be modeled and rendered on the website surfaces, so `internal/le/site` and `internal/le/doc/yangcontract` must land in the same work.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `pkg/plugin/rpc/types.go` - `CommandDecl` carries `Name`, `ShortHelp`, `Description`, `RetiredHelp`, `Args`, `Completable`, `Hidden`, `DeprecatedNames`, `Shape`, `Columns`, and `AddressFields`; no field declares a failure. `DoctorCheckDiagnostic` uses `Message` (`json:"message"`) and `Fix` (`json:"fix,omitempty"`)
- [ ] `pkg/plugin/sdk/sdk_types.go` - re-exports `rpc.CommandDecl`, `rpc.PipeDecl`, `rpc.DoctorCheckDiagnostic` as type aliases
- [ ] `internal/core/ipc/yang/ze-plugin-engine.yang` - `declare-registration` `list command` models `name`, `description`, `args`, `completable`; no `list failures`
- [ ] `internal/component/command/column_order.go` - `commandRegistry[T]` and `declarationRegistry[T]` resolve per-command declarations (`declare`, `declareFor`, `withdraw`, `get`, `lookup`, `lookupPath`, `reset`, `emptyForTest`); none holds failures
- [ ] `internal/component/command/answer_shape.go` - `PluginShapesFromDecls`, `RegisterPluginShapes`, `UnregisterPluginShapes` convert and manage Stage 1 `CommandDecl` answer shapes with atomic rollback on conflict
- [ ] `internal/component/command/declared.go` - `Declared` and `DeclaredForCommand` join the in-tree `command` registries with compiled-in `pluginregistry.All()` `Registration.Commands` for offline catalog/help readers
- [ ] `internal/component/plugin/registry/registry.go` and `registration_clone.go` - `Registration.Commands` holds `[]rpc.CommandDecl`; `cloneRegistration` deep-copies every nested slice and struct via reflection
- [ ] `internal/component/plugin/server/startup.go`, `stage1_checks.go`, `restart.go` - `stage1Checks` runs `validateShapeDecls` and `validateHelpDecls` (`validateDeclaredText`, `clampDeclared`) before `onRegistration` writes `registerPluginShapes`; `releasePluginRegistrations` calls `command.UnregisterPluginShapes`
- [ ] `internal/component/plugin/server/system.go` and `plugin_rpc.go` - `BuildCommandHelp` populates `answer-shape`, `column-orders`, `address-fields`, and `pipe-operations` from `command.*ForCommand` for `show command help`, `system command help`, and `plugin command help`
- [ ] `internal/component/plugin/all/all_test.go` - `TestEveryDeclaredShapeIsOneStage1Accepts` validates every compiled-in plugin's `Registration.Commands` shapes against Stage 1 rules
- [ ] `internal/core/helpfmt/helpfmt.go` and `cmd/ze/command_help_page.go` - `commandHelpPage` builds `helpfmt.Page` for `ze <verb> ... --help` with `ShortHelp`, `Description`, `Usage`, and `Sections`; no failure rendering
- [ ] `internal/plugins/help/help_command.go` - `collectCommands` and `appendPluginCommands` read `command.DeclaredForCommand`, omit hidden commands (`HiddenAtPath` and `decl.Hidden`), and publish `ze help command` (`--json` and `--verbose`)
- [ ] `internal/le/cli/catalog/catalog.go`, `render.go`, `report.go` - collects the same visible catalog as `ze help command --json`, skips hidden commands, and renders the Markdown Command Catalog
- [ ] `internal/le/cli/list/commandlist.go` and `report.go` - collects all registered commands including hidden plugin commands and reads `command.DeclaredForCommand`
- [ ] `internal/le/doc/yangcontract/command_surfaces.go` and `command_render.go` - decodes `ze help command --json` strictly (rejecting unknown fields), checks `clicatalog.Collect` parity (`compareWikiCatalogProducer`), and validates generated wiki and website command surfaces
- [ ] `internal/le/site/catalog.go`, `commands.go`, `equivalentdetail.go`, `catalogfields_test.go`, `plugindetail.go`, `build.go` - renders `data/cli-commands.json` on CLI Reference and Command Equivalents Detail pages; `TestEveryPublishedCatalogFieldReachesAReader` fails on any field of `commandEntry` that is not mapped and rendered
- [ ] `internal/le/plugin/declarations/plugindeclarations.go` - `entryFields` compares every set field of `CommandDecl` literals generically between `sdk.Registration` and `registry.Registration`
- [ ] `internal/core/opererr/opererr.go` - `opererr.New(problem, why, fix)` holds Problem, Why, and Fix (without `fix: ` prefix)

**Behavior to preserve:**
- A command with no failure declaration behaves, answers, helps, and documents byte-for-byte as today: no gate, check, or catalog refuses it.
- Existing `CommandDecl` wire keys and the five existing per-command registries keep their spelling, inheritance rules, and semantics.
- Hidden commands (`Hidden: true` or schema-hidden) remain hidden from `ze help command`, interactive completion, `VisibleCommandEntries`, MCP `tools/list`, REST/gRPC command lists, and the vendor command equivalents map.

**Behavior to change:**
- A command (built-in or plugin, internal or external, visible or hidden) may declare its failures in its registration (`command.RegisterFailures` or `CommandDecl.Failures`).
- Invalid plugin failure declarations (past bounds, empty message/fix, whitespace-only why, control characters, duplicate entries, or nameless command) are refused at Stage 1 (`command-failures` check) before storage.
- Per-command help (`show command help`, `system command help`, `plugin command help`, `ze <verb> ... --help`, `ze help command --verbose` and `--json`) and generated documentation (`./le cli catalog`, `./le cli list`, `./le doc yang-contract`, and `./le site`) render each declared failure with what the operator sees, optional why, and its fix, read from the single declaration.
- Hidden commands that declare failures have their failures rendered in generated documentation (AC-2, exact placement confirmed by Thomas in Choice C-1).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Per-command declaration registries | `internal/component/command/column_order.go` `declarationRegistry[T]`, `commandRegistry[T].get`; `answer_shape.go` `RegisterPluginShapes`, `UnregisterPluginShapes`; `docs/architecture/api/commands.md`, "Per-command declarations: what a command says about itself" | Holds shape, column order, address fields, pipe filters, and aliases per command path, with panic-on-conflict for in-tree `init()` (`declare`), error-on-conflict + owner rollback for Stage 1 plugins (`declareFor`/`withdraw`), and longest-prefix lookup | Extends: adds `failureRegistry` as a sixth `declarationRegistry[[]CommandFailure]`, reusing `declare`, `declareFor`, `withdraw`, `reset`, and `emptyForTest`, and reading via existing exact-path `commandRegistry[T].get` (no prefix inheritance, because failures belong to one handler) |
| Offline/compiled-tree declaration join | `internal/component/command/declared.go` `Declared`, `DeclaredForCommand`, `declarationSite` | Joins in-tree `command` registries with compiled-in `pluginregistry.All()` `Registration.Commands` so offline readers (`ze help command`, `./le cli catalog`, `./le cli list`, unit tests) answer without starting a daemon | Extends: adds `Failures []CommandFailure` to `Declared` and exact-path merge of `failureRegistry.get` with `pluginregistry.All()` `Registration.Commands` |
| Stage 1 `CommandDecl` and SDK re-exports | `pkg/plugin/rpc/types.go` `CommandDecl`; `pkg/plugin/sdk/sdk_types.go`; `internal/core/ipc/yang/ze-plugin-engine.yang` `declare-registration` `list command` | Carries command metadata (`ShortHelp`, `Description`, `Shape`, `Columns`, `AddressFields`, `Hidden`, ...) from compiled-in and external plugins over both transports and query mode | Extends: adds `CommandFailureDecl` (re-exported in `sdk`) and optional `Failures []CommandFailureDecl` (`json:"failures,omitempty"`) on `CommandDecl`, plus `list failures` in `ze-plugin-engine.yang` |
| Stage 1 validation table and conformance judge | `internal/component/plugin/server/stage1_checks.go` `stage1Checks`, `JudgeDeclaration`; `startup.go` `validateShapeDecls`, `validateHelpDecls`, `validateDeclaredText`, `clampDeclared`, `onRegistration`; `restart.go` `releasePluginRegistrations`; `internal/component/plugin/all/all_test.go` `TestEveryDeclaredShapeIsOneStage1Accepts` | Validates plugin declarations before storage, rolls back on startup failure or plugin stop/restart, and drives `./le plugin conformance check` and compiled-tree tests | Extends: adds isolated `command-failures` check (`validateFailureDecls`), wires `registerPluginFailures` and `UnregisterPluginFailures` on rollback/stop/restart, and adds `TestEveryDeclaredFailureIsOneStage1Accepts` |
| Plugin declaration parity checker | `internal/le/plugin/declarations/plugindeclarations.go` `entryFields`, `compareChannel` | Compares every set field of `CommandDecl` between `sdk.Registration` and `registry.Registration` | Reuses unchanged: `entryFields` already compares all fields on `CommandDecl` literals generically |
| Registration deep-clone | `internal/component/plugin/registry/registration_clone.go` `cloneRegistration`, `deepCopyInto` | Deep-copies `Registration` including nested slices on `CommandDecl` via reflection | Reuses unchanged: reflection copies `CommandDecl.Failures` automatically |
| Per-command daemon and CLI help | `internal/component/plugin/server/system.go` `BuildCommandHelp`; `cmd/ze/command_help_page.go` `commandHelpPage`; `internal/core/helpfmt/helpfmt.go` `Page.WriteTo`; `internal/plugins/help/help_command.go` `commandEntry`, `printCommandVerbose` | Renders per-command help and the live command catalog from the registries | Extends: adds `"failures"` (`omitempty`) to `BuildCommandHelp` and `commandEntry`, `Failures` section on `helpfmt.Page`, and `failures:` block in `ze help command --verbose` |
| Generated docs and catalog contract checks | `internal/le/cli/catalog` (`Collect`, `Render`, `Check`, `Update`); `internal/le/cli/list`; `internal/le/doc/yangcontract` (`publishedCommand`, `command_surfaces.go`, `command_render.go`); `internal/le/site` (`catalog.go`, `commands.go`, `equivalentdetail.go`, `derived.go`, `catalogfields_test.go`) | Generates Markdown Command Catalog, command inventory, and website CLI Reference / Command Equivalents Detail / `llms.txt`, verifying field-by-field parity | Extends: renders `failures` for visible commands across all generated docs and adds `CollectHiddenFailures()` + dedicated `## Hidden commands` section (Option (a), Choice C-1) for hidden commands with declared failures |

## Design documents

<!-- DERIVED by ./le spec design documents spec plan/release/fixes/spec-command-failure-declarations.md -->

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | the door every change reads | "A change under `pkg/` is a change to a published contract." | agrees | Adding optional `Failures` (`json:"failures,omitempty"`) and `CommandFailureDecl` under `pkg/plugin/rpc` and `pkg/plugin/sdk` is a deliberate contract extension documented in `docs/architecture/api/process-protocol.md` and `docs/plugin-development/protocol.md`; omitting the field keeps all existing plugins valid |
| `ai/doors/commands-cli.md` | Boundaries | the door covering `internal/component/command` | "from the owner's registration and schema, never written in a second place." | agrees | Failure modes are declared once per command (in-tree `RegisterFailures` or plugin `CommandDecl.Failures`), and every help surface and generated doc derives from that declaration |
| `ai/doors/plugin-infra.md` | Who depends on it from outside | the door covering `pkg/plugin/rpc`, `pkg/plugin/sdk`, `internal/component/plugin` | "A field or method name in `rpc` is wire, not Go: renaming a JSON tag breaks every plugin written in another language." | agrees | No existing JSON tag is renamed; the new optional key `failures` and its child keys `message`, `why`, `fix` are lowercase kebab-case and additive |
| `ai/doors/core.md` | Boundaries | the door covering `internal/core/ipc/yang` and `internal/core/helpfmt` | "Never import upward." | agrees | `internal/core/helpfmt` takes a self-contained value type (`helpfmt.FailureEntry`) and never imports `internal/component/command`; `cmd/ze/command_help_page.go` adapts `command.CommandFailure` into `helpfmt.FailureEntry` |
| `ai/doors/hub-engine.md` | Boundaries | the door covering `cmd/ze` | "`ze` never links `internal/le`." | agrees | `cmd/ze/command_help_page.go` reads `command.DeclaredForCommand` only; `internal/le` packages read `command` and `plugin/all` in the opposite direction |
| `ai/doors/system-plugins.md` | Boundaries | the door covering `internal/plugins/help` | "A declaration is a pure value." | agrees | `CommandDecl.Failures` is a pure slice of strings, safe to emit in `ZE_PLUGIN_MODE=declare` with zero side effects |
| `ai/doors/le-tooling.md` | Boundaries | the door covering `internal/le/cli/catalog`, `internal/le/cli/list`, `internal/le/doc/yangcontract`, `internal/le/site` | "Never import `internal/le` from product code" | agrees | All shared types (`CommandFailure`, `ValidateCommandFailures`, `DeclaredForCommand`) live in `internal/component/command` and `pkg/plugin/rpc`; no product package imports `internal/le` |
| `docs/architecture/api/commands.md` | Per-command declarations: what a command says about itself | `// Design:` page of `internal/component/command` | "One implementation resolves all five: `commandRegistry[T]` in `column_order.go`." | agrees | The sixth registry (`failureRegistry`) uses `declarationRegistry[[]CommandFailure]` in `column_order.go` and reads exact paths via `commandRegistry[T].get` so subcommands never inherit parent handler failures; this page gains the sixth row in the same work |
| `docs/architecture/cli/error-surface.md` | The operator error | section this design relies on | "The fix is always the last line, so a layer that prepends context to line 1 never moves it." | agrees | Every failure declaration carries `fix` as the exact command alone without a leading `fix: ` prefix, and every help/doc renderer prints `fix: <command>` on its own last line or column |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | Failure declarations are registration metadata; no command path word, argument, or subcommand is added |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it." | agrees | No pipe operation or override changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is enabled, reserve storage for its restart marker" | agrees | No graceful-restart marker or storage behavior changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries or `none` with a reason" | agrees | No new engine operation is added; `failures` rides the existing Stage 1 `declare-registration` command declaration |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event delivery changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads" | agrees | No boot-failure or optional-dependency policy changes; omitting `failures` is never refused, and an invalid Stage 1 `failures` payload follows the existing Stage 1 refusal path |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | `CommandDecl.Failures` is a pure value written in query mode (`ZE_PLUGIN_MODE=declare`) with no side effects |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "it keeps the line intact" | agrees | No config `| implied` display changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path." | agrees | No bus participant or message registration changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `send > to` list written on a participant replaces the destinations its messages have by registration" | agrees | No destination list changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `receive > from` list limits who may address a participant." | agrees | No receive list changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | No allow-list changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "compile into one filter per participant" | agrees | No participant filter changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | No bus arbitration is added |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | No implied display changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | No gNMI listener changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "An operational command token position after a shared prefix accepts fixed keywords or operator-supplied values." | agrees | No command grammar token position changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`." | agrees | No BGP config path changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "An install of Ze that is not a package lives under /usr/local" | agrees | No install layout changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The launcher runs the latest installed version" | agrees | No launcher changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The systemd unit that ze install systemd writes runs the launcher." | agrees | No systemd unit changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Old versions are kept: installing a version removes no other." | agrees | No version removal changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The version commands take the spelling the CLI grammar requires" | agrees | No command is added or renamed |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "There is no install.sh." | agrees | No release artifact changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Ze does not require root to run." | agrees | No privilege changes |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "A first-release version directory holds ze alone" | agrees | No version directory changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of the yang we pre-compiled" | agrees | The IPC YANG edit (`ze-plugin-engine.yang`) follows the existing YANG hash/cache build flow |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build." | agrees | No generated YANG cache files are checked into Git |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor follow shell key conventions" | agrees | No editor key handling changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No data-plane or commit verdict changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start" | agrees | No data-plane verdict changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides" | agrees | No firewall verifier changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | No selector changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No next-hop rewriting changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Egress export chains configure next-hop rewriting through one underlying" | agrees | No export chain changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into `policychain.Chain`" | agrees | No chain step changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets" | agrees | No folding changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | No next-hop set changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | No next-hop changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | No filter insertion changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts." | agrees | A failure declaration is optional command metadata; omitting it never stops startup |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start: ze starts, that feature stays off" | agrees | No start verdict changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot" | agrees | No boot-hold policy changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | No boot-failure mode changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | No reactor subscriber changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported" | agrees | No peer startup reporting changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No peer reload retry changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection." | agrees | No ExaBGP bridge changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No ExaBGP bridge changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64`" | agrees | No UPDATE delivery changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No interop suite changes; no wire protocol so no interop test owed |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when the first route has been added back" | agrees | No ExaBGP interop changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4." | agrees | No VPN helper changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | No looking-glass changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching the web UI)" | agrees | No authentication changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | No API gate changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile" | agrees | No RBAC changes; failure declarations authorize nothing |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "A browser that presents no credential to the web UI, or to a looking glass in `user` mode, is sent to the login page" | agrees | No browser login redirect changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and the leaf that holds its value, are both named `secret`" | agrees | No auth-mode naming changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | No looking-glass transport changes |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No looking-glass API transport changes |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener at that reload" | agrees | No managed listener certificate reload changes |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Allow first provisioning and later edits from the device’s web Config tab" | agrees | No fleet web Config tab changes |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block." | agrees | No BGP RIB or connected-routes dependency changes |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init` claims every discovered device by default, including the ones another program owns." | agrees | No `ze init` behavior changes |
| `docs/features/interfaces.md` | Design decisions | decision of 2026-11-22 | "`ze init --confirm` takes only an explicit answer: `yes`, `y`, `no` or `n`." | agrees | No `ze init --confirm` prompt changes |
| `docs/architecture/fleet-alarms.md` | Design decisions | decision of 2026-11-25 | "After the configured offline grace period from declaration" | agrees | No fleet alarm grace-period changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The looking glass may serve plain HTTP, because what it publishes is public" | agrees | No looking-glass TLS listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The web and looking glass use the shared `listenerTLSMaterial` precedence." | agrees | No TLS certificate selection changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented never stops ze from starting." | agrees | No certificate startup handling changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "In `open` mode the RFC 8522 API under `/.well-known/looking-glass/` answers on every listener the operator configures" | agrees | No looking-glass API listener changes |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | No BGP forwarding or route refusal accounting changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "The proposed alarm defaults apply together." | agrees | No fleet UI alarm defaults changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "End the old occurrence. Show a new alarm only if fresh samples qualify." | agrees | No fleet UI resource-high alarm changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "When a critical alarm becomes visible again after its cause clears, show its toast" | agrees | No fleet UI toast changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Leave unstarted devices on their prior version" | agrees | No fleet staged-rollout changes |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Add the device Alarms tab" | agrees | No fleet device Alarms tab changes |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved filter records in an existing backup." | agrees | No configuration restore changes |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore, stage the selected configuration with its filter inputs." | agrees | No live restore staging changes |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside the database" | agrees | No graceful-restart marker storage changes |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "Every Ze installer (the ISO, PXE and ONIE installers), run on a disk that already holds a finished Ze install, updates it" | agrees | No installer or partition behavior changes |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-28 | "The ext4 format of the persistent partition carries metadata checksums (`metadata_csum`)" | agrees | No persistent partition format changes |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "Every Ze installer (the ISO, PXE and ONIE installers) installs the A/B layout" | agrees | No installer partition layout changes |
| `docs/architecture/appliance/on-device-installer.md` | Design decisions | decision of 2026-11-29 | "An installer never reformats the persistent partition without telling the operator first." | agrees | No installer reformat prompt changes |
| `docs/architecture/third-party-credits.md` | Design decisions | decision of 2026-11-20 | "Credit what ships: Go's own library, the third-party Go modules linked into a shipped `ze`" | agrees | No third-party dependency or credits changes |
| `docs/architecture/third-party-credits.md` | Design decisions | decision of 2026-11-20 | "Each credit carries name, version, licence, copyright holder and the why sentence" | agrees | No credits fields changes |
| `docs/architecture/third-party-credits.md` | Design decisions | decision of 2026-11-20 | "The curated list stays `website/data/dependencies.json`, and the binary carries a generated copy" | agrees | No dependencies list changes |
| `docs/architecture/third-party-credits.md` | Design decisions | decision of 2026-11-20 | "The appliance image's own contents are a spec of their own" | agrees | No appliance credits changes |
| `docs/architecture/third-party-credits.md` | Design decisions | decision of 2026-11-20 | "The router's web interface gets no dedicated page; it reaches the daemon form of the command" | agrees | No web credits route added |
| `docs/architecture/third-party-credits.md` | Design decisions | decision of 2026-11-20 | "The commands are spelled `ze thanks` and `ze thanks licence`" | agrees | No `ze thanks` command changes |
| `docs/architecture/third-party-credits.md` | Design decisions | decision of 2026-11-20 | "The traffic-usage plugin is Ze's own code: it is not a third-party work" | agrees | No traffic-usage attribution changes |
| `docs/architecture/third-party-credits.md` | Design decisions | decision of 2026-11-20 | "The root certificate data inside `golang.org/x/crypto/x509roots/fallback` is credited under that Go module only" | agrees | No root certificate credit changes |
| `docs/architecture/third-party-credits.md` | Design decisions | decision of 2026-11-20 | "Where upstream does not state all of a licence, the credit states only what is known" | agrees | No licence note changes |
| `docs/architecture/third-party-credits.md` | Design decisions | decision of 2026-11-20 | "What the licence is matters more than who holds the copyright" | agrees | No copyright display changes |
| `docs/architecture/third-party-credits.md` | Design decisions | decision of 2026-11-20 | "`NOTICE` carries no per-work attribution" | agrees | No `NOTICE` changes |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
1. **Built-in command registration:** an owning command package calls `command.RegisterFailures([]string{path}, ...)` from `init()`.
2. **Plugin command registration (compiled-in and external):** a plugin includes optional `Failures: []sdk.CommandFailureDecl{...}` on an entry in its `commandDecls()` slice (used for both `registry.Registration.Commands` on compiled-in plugins and `sdk.Registration.Commands` at Stage 1 on both compiled-in and external plugins).

### Transformation Path
1. **Validation:**
   - In-tree built-ins: `command.RegisterFailures` validates via `command.ValidateCommandFailures` (bounds, required non-empty `Message` and `Fix`, optional non-whitespace-only `Why`, one-line control-character check, no duplicate entries) and stores into `failureRegistry` via `declarationRegistry.declare` (panicking with `BUG:` on invalid input or conflicting non-empty declarations).
   - Plugins at Stage 1: `stage1Checks` runs `"command-failures"` -> `validateFailureDecls(input.Commands)` (same bounds and control-character checks, clamping strings with `clampDeclared`) before storage. Refusal fails the plugin's Stage 1 handshake cleanly without panicking.
2. **Storage & Lifecycle:**
   - Inside a running daemon: `onRegistration` (`internal/component/plugin/server/startup.go`) calls `registerPluginFailures(reg.Name, input.Commands)` -> `command.PluginFailuresFromDecls` -> `command.RegisterPluginFailures(owner, declared)`, storing normalized exact paths in `failureRegistry` via `declareFor`. On Stage 1 rollback, plugin stop, or plugin restart, `command.UnregisterPluginFailures(owner)` calls `failureRegistry.withdraw(owner)`.
   - Without a running daemon (offline CLI, catalog generators, unit tests): `command.DeclaredForCommand(path)` merges exact-path `failureRegistry.get(path)` with compiled-in `pluginregistry.All()` `Registration.Commands` (same `declarationSite` precedence at equal path, no prefix inheritance).
3. **Consumption:**
   - Daemon per-command help (`show command help`, `system command help`, `plugin command help`): `pluginserver.BuildCommandHelp` reads `command.FailuresForCommand(cmd.Name)` and sets `"failures"` when non-empty.
   - Offline CLI per-command help (`ze <verb> ... --help`): `cmd/ze/command_help_page.go` `commandHelpPage` reads `command.DeclaredForCommand(cmdPath).Failures` and sets `page.Failures`, rendered by `helpfmt.Page.WriteTo`.
   - Live command catalog (`ze help command`, `--verbose`, `--json`, `show command catalog`): `internal/plugins/help/help_command.go` populates `commandEntry.Failures` from `command.DeclaredForCommand(path).Failures` for visible commands only.
   - Generated Markdown Command Catalog (`./le cli catalog update/check`): `internal/le/cli/catalog` populates `Entry.Failures` for visible commands and collects hidden commands with non-empty declared failures via `CollectHiddenFailures()`, rendering `**Failures:**` tables in visible detail sections and (under Choice C-1 Option (a)) a dedicated `## Hidden commands` section at the end.
   - Command inventory (`./le cli list`): `internal/le/cli/list` populates `Command.Failures` from `command.DeclaredForCommand(entry.Path).Failures` for every registered command (visible and hidden).
   - Contract validator and website (`./le doc yang-contract`, `./le site`): decode `failures` on `publishedCommand` / `catalogCommand`, render declared failures on the CLI Reference, Command Equivalents Detail pages (HTML and Markdown mirrors), and `llms.txt`, and verify parity against `ze help command --json` and `clicatalog.Render` (including the hidden-commands section under Choice C-1 Option (a)).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine <-> External or internal plugin (Stage 1) | Optional `failures` array on `rpc.CommandDecl` in `ze-plugin-engine:declare-registration`, serialized over JSON-RPC (`MuxConn` / TLS connect-back) and in-process `DirectBridge`, and emitted in `ZE_PLUGIN_MODE=declare` query mode | Yes (read `pkg/plugin/rpc/types.go`, `pkg/plugin/sdk/sdk_types.go`, `internal/component/plugin/server/startup.go`) |
| `internal/component/command` -> `internal/core/helpfmt` | `cmd/ze/command_help_page.go` converts `command.CommandFailure` to `helpfmt.FailureEntry` value slice; `internal/core/helpfmt` never imports upward | Yes (read `ai/doors/core.md`, `internal/core/helpfmt/helpfmt.go`, `cmd/ze/command_help_page.go`) |
| Shipped `ze` <-> `internal/le` tooling | `internal/le/cli/catalog`, `internal/le/cli/list`, and `internal/le/doc/yangcontract` read `command.DeclaredForCommand` and `ze help command --json`; shipped `ze` never imports `internal/le` | Yes (read `ai/doors/le-tooling.md`, `internal/le/cli/catalog/catalog.go`, `internal/le/site/build.go`) |

### Changed-Wire Census

**Search evidence:** `git grep -n "CommandDecl" -- '*.go'`, `git grep -n "address-fields\|column-orders" -- '*.go' '*.yang'`, and `git grep -n "BuildCommandHelp\|DeclaredForCommand" -- '*.go'` on 2026-12-03.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Stage 1 `declare-registration` `commands[].failures` | Writer (SDK / plugins / YANG schema) | `pkg/plugin/rpc/types.go` `CommandDecl`, `CommandFailureDecl`; `pkg/plugin/sdk/sdk_types.go` `CommandFailureDecl`; `internal/core/ipc/yang/ze-plugin-engine.yang` `rpc declare-registration` `list command`; plugin `commandDecls()` functions | `CommandDecl` marshals optional fields with `omitempty`; all existing plugins omit `Failures`; `ze-plugin-engine.yang` models `list command` input fields | Preserve existing plugins (optional `omitempty`); extend `list command` with optional `list failures` (`message`, `why`, `fix`); new/updated plugins populate `Failures` |
| Stage 1 `declare-registration` `commands[].failures` | Reader (daemon + conformance judge) | `internal/component/plugin/server/stage1_checks.go` `stage1Checks`, `startup.go` `validateFailureDecls`, `onRegistration`, `registerPluginFailures` | `stage1Checks` validates `input.Commands` before `onRegistration` writes registries | Extend with `command-failures` check and `registerPluginFailures` / `UnregisterPluginFailures` |
| `show/system/plugin command help` JSON response | Writer (daemon) | `internal/component/plugin/server/system.go` `BuildCommandHelp`; `plugin_rpc.go` field constants | Builds `plugin.Map` from `command.*ForCommand`; omits keys when empty | Extend with `fieldFailures = "failures"` (`omitempty` behavior: key set only when non-empty) |
| `show/system/plugin command help` JSON response | Reader (CLI, SSH, REST, gRPC, MCP `show_command_help`, external API clients) | `internal/component/command/render_records.go` `renderDocument`; `internal/component/mcp/tools_help.go` `show_command_help`; external JSON clients | Generic document renderers print all keys returned in the map; external clients ignore unknown additive keys | Preserve existing consumers (`failures` omitted when empty); surfaces automatically render `failures` when declared |
| `ze help command --json` (`data/cli-commands.json`) | Writer (`ze`) | `internal/plugins/help/help_command.go` `commandEntry`, `collectCommands`, `appendPluginCommands` | Publishes visible command catalog JSON read by website and contract checks | Extend `commandEntry` with `Failures []command.CommandFailure` (`json:"failures,omitempty"`); hidden commands stay omitted |
| `ze help command --json` (`data/cli-commands.json`) | Reader (`le` strict decoders) | `internal/le/cli/catalog/catalog.go` `Entry`; `internal/le/doc/yangcontract/command_surfaces.go` `publishedCommand`; `internal/le/site/catalog.go` `catalogCommand`; `internal/le/site/catalogfields_test.go` `catalogFieldRenderings` | `parseCommandCatalog` rejects unknown JSON fields; `TestEveryPublishedCatalogFieldReachesAReader` inspects `commandEntry` by AST and fails on unmapped fields | Change all four readers in the same work so every published field decodes and renders |
| `./le cli list \| json` | Writer (`le`) | `internal/le/cli/list/report.go` `Command`; `commandlist.go` `Collect` | Publishes all registered commands (visible and hidden) from `command.DeclaredForCommand` | Extend `Command` with `Failures []command.CommandFailure` (`json:"failures,omitempty"`) |
| `./le cli list \| json` | Reader (operator / developer scripts & CI tooling) | Shell/JSON consumers reading `./le cli list \| json` output | Additive optional `failures` key omitted when empty | Preserve existing consumers; readers inspecting `failures` see declared failures for visible and hidden commands |

### Integration Points
- `internal/component/command`: `failureRegistry` + `Declared.Failures` + `ValidateCommandFailures` (the single source of truth for all readers).
- `internal/component/plugin/server`: Stage 1 check `command-failures`, `onRegistration` registration + rollback, `releasePluginRegistrations` cleanup, and `BuildCommandHelp`.
- `internal/core/helpfmt` and `cmd/ze`: offline `ze <verb> ... --help` rendering.
- `internal/plugins/help`: `ze help command` (`--json` and `--verbose`).
- `internal/le/cli/catalog`, `internal/le/cli/list`, `internal/le/doc/yangcontract`, `internal/le/site`: generated Markdown docs, command inventory, contract validation, and website pages.
- `internal/component/plugin/all`: `TestEveryDeclaredFailureIsOneStage1Accepts` compiled-tree gate.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Built-ins register via `command.RegisterFailures`; plugins declare via `CommandDecl.Failures` validated by `stage1Checks` and written into `failureRegistry` via `RegisterPluginFailures`; every help and doc surface reads `FailuresForCommand` or `DeclaredForCommand` |
| No unintended coupling (components stay isolated) | Yes | `internal/core/helpfmt` takes its own value type and does not import `internal/component/command`; `cmd/ze` never imports `internal/le`; `command` holds no plugin-specific names |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends `declarationRegistry[T]` (`column_order.go`), `DeclaredForCommand` (`declared.go`), `CommandDecl` (`pkg/plugin/rpc`), `stage1Checks` (`stage1_checks.go`), `BuildCommandHelp` (`system.go`), `commandHelpPage`, `clicatalog`, and `site` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Not on any packet/UPDATE hot path; registration happens once at `init()` or Stage 1, and reads return defensive slices to prevent registry mutation |
| Registration over hardcoding, outbound | Yes | Every help surface, catalog, and website renderer iterates the command's declared `Failures` slice from the registry; no hardcoded command or failure list exists anywhere |
| Registration over hardcoding, inbound | Yes | Plugins and built-in command owners register their own failures; no central switch or table enumerates commands that have failure declarations |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | No failure declaration exists on any reader today | `pkg/plugin/rpc/types.go` `CommandDecl`; `docs/architecture/api/commands.md`, "Per-command declarations" | The design extends that mechanism instead | `git grep -ni "failure"` across `internal/component/command/`, `internal/plugins/help/`, `internal/le/cli/catalog/`, `pkg/plugin/rpc/types.go` on 2026-12-03 confirmed zero existing failure-declaration fields or registries | confirmed |
| A-2 | `internal/le/plugin/declarations` and `internal/component/plugin/registry/registration_clone.go` handle an added field on `rpc.CommandDecl` without edits | `plugindeclarations.go` `entryFields` iterates all `KeyValueExpr` on `CommandDecl`; `registration_clone.go` `deepCopyInto` clones structs/slices by reflection | Both packages would need explicit field handling | Read both files on 2026-12-03; unit tests confirm both handle `CommandDecl.Failures` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The declaration is held by one reader only, so help, the daemon, and generated docs disagree | `./le cli catalog check`, `./le plugin declarations check`, or `compareWikiCatalogProducer` fails | One `failureRegistry` + `DeclaredForCommand` reader; `commandDecls()` shared by `registry.Registration` and `sdk.Registration`, checked by `./le plugin declarations check` and `TestEveryDeclaredFailureIsOneStage1Accepts` |
| R-2 | Prefix inheritance leaks a parent command's declared failures onto a child command whose handler never produces them | Child command help or AC-12's bidirectional failure test reports parent failures on a subcommand | `failureRegistry` reads via exact-path `commandRegistry[T].get`, never prefix `lookup`, and `DeclaredForCommand` matches exact normalized command paths only |
| R-3 | Untrusted external plugin sends unbounded or control-character-bearing failure strings (ANSI escape injection, broken Markdown tables, oversized daemon memory) | Stage 1 acceptance of malformed `CommandDecl.Failures` | Shared `ValidateCommandFailures` enforces max 64 failures per command, max 512 bytes per field, required non-empty `Message` and `Fix`, one-line control-character ban (`0x20..0x7e` / non-DEL), and `clampDeclared` on refusal logs, registered as isolated Stage 1 check `command-failures` |
| R-4 | A stopped, failed, or restarted plugin leaves stale failure declarations in `failureRegistry` and blocks its own restart with a conflict | Plugin restart fails Stage 1 on `RegisterPluginFailures` conflict | `onRegistration` unwinds `UnregisterPluginFailures` on every later Stage 1 failure, and `releasePluginRegistrations` calls `UnregisterPluginFailures` beside `UnregisterPluginShapes` |
| R-5 | Adding `failures` to `ze help command --json` breaks strict catalog decoders or `TestEveryPublishedCatalogFieldReachesAReader` | `internal/le/doc/yangcontract` or `internal/le/site` tests fail on unknown JSON field or unmapped AST field | Update `publishedCommand` (`yangcontract`), `Entry` (`clicatalog`), `catalogCommand` and `catalogFieldRenderings` (`site`) in the same work |
| R-6 | Rendering hidden commands' declared failures (AC-2) accidentally leaks hidden commands into operator listings (`ze help command`, completion, MCP, vendor equivalents) | `TestCommandCatalogOmitsSchemaHiddenPaths`, `TestCollectOmitsHiddenSchemaCommands`, or `TestEveryCommandOnEverySurface` goes red | Keep `ze help command`, `VisibleCommandEntries`, `buildCommandMeta`, and `clicatalog.Collect` strictly visible-only; collect hidden commands with declared failures through a separate `CollectHiddenFailures()` path rendered in its own section (Option (a)) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Help output, Stage 1 plugin registration for plugins declaring `Failures`, and generated command catalogs/website pages; commands that declare no failures remain unaffected |
| How is it reverted? | Single commit revert (no persisted state, no config syntax change, optional additive wire field) |
| Who else touches this path? | `plan/release/fixes/spec-rfc2545-readvertise-on-condition-flip.md` (AC-12, first consumer; depends on this spec) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| Built-in `command.RegisterFailures` and plugin Stage 1 `CommandDecl.Failures` (`onRegistration`) | -> | `failureRegistry` -> `pluginserver.BuildCommandHelp` (`show command help`) | `TestCommandHelpIncludesDeclaredFailures` (`internal/component/plugin/server/startup_test.go`) |
| `CommandDecl.Failures` on compiled-in plugin / built-in `RegisterFailures` | -> | `command.DeclaredForCommand` -> `cmd/ze/commandHelpPage` (`ze <verb> ... --help`) and `ze help command` (`--json` / `--verbose`) | `TestCommandHelpPageRendersDeclaredFailures` (`cmd/ze/command_help_page_test.go`), `TestHelpCommandIncludesDeclaredFailures` (`internal/plugins/help/help_command_test.go`) |
| Visible and hidden commands with `CommandDecl.Failures` | -> | `clicatalog.Collect` / `CollectHiddenFailures` -> `clicatalog.Render`, `docyangcontract`, and `site` | `TestRenderIncludesDeclaredFailuresAndHiddenSection` (`internal/le/cli/catalog/render_test.go`), `TestEveryPublishedCatalogFieldReachesAReader` (`internal/le/site/catalogfields_test.go`) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A visible command declares one or more failures (built-in via `command.RegisterFailures`, or plugin via `CommandDecl.Failures` over compiled-in `Registration.Commands` and Stage 1); a second visible command declares none | The declared failures (each with `message`, optional `why`, and `fix`) are readable from the command registry (`command.FailuresForCommand` when live and `command.DeclaredForCommand` offline), shown in daemon help (`show command help`, `system command help`, `plugin command help`), in CLI help (`ze <verb> ... --help`, `ze help command --verbose` and `--json`), in `./le cli list`, in the generated Markdown Command Catalog (`./le cli catalog`), and on the website CLI Reference and Command Equivalents Detail pages (`./le site`). The command with no declaration behaves, answers, helps, and documents byte-for-byte as today, and no gate refuses it | A command with no declaration has no failure key or section and no gate refuses it: the declaration is optional by Thomas's rule, and commands gain theirs progressively |
| AC-2 | A hidden command (`Hidden: true` or schema-hidden) declares one or more failures, as the first consumer's `request bgp rib refresh-selected`, `request bgp rib refeed-local`, and `request bgp adj-rib-in replay-routes` do; a second hidden command declares none | Each declared failure (operator text, optional why, and fix) is readable from the command registry (`command.DeclaredForCommand` and live `command.FailuresForCommand`) and rendered in the generated documentation at the placement Thomas chooses in C-1 (recommended: a dedicated `## Hidden commands` section at the end of the generated Command Catalog and website CLI Reference, omitted when no hidden command declares failures). A hidden command with no failure declaration is not listed there | The operator's help listings (`ze help command`, completion, `VisibleCommandEntries`, MCP `tools/list`, REST/gRPC lists, vendor command equivalents) keep hiding every hidden command, as `Hidden` does today |
| AC-3 | A parent command declares failures and a child command declares none | `command.FailuresForCommand(child)` and `command.DeclaredForCommand(child).Failures` both return empty (`nil`): failure declarations match exact normalized command paths and never inherit from an ancestor | None |
| AC-4 | A plugin sends an invalid `CommandDecl.Failures` at Stage 1 (empty `message`, empty `fix`, whitespace-only `why`, control character in any field, byte length over 512, more than 64 entries, duplicate entry, or failures on an empty command path), or restarts after registering failures | The isolated Stage 1 check `command-failures` (enforced by both the daemon and `JudgeDeclaration` / `./le plugin conformance check`) refuses the invalid declaration before storage with a clamped error naming the command and defect, rolling back earlier Stage 1 writes; on plugin stop or restart, `UnregisterPluginFailures` removes the plugin's declarations so its replacement registers cleanly without conflict | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs `ze show command help name "<cmd>"` against a running daemon whose plugin declared failures at Stage 1 | plugin Stage 1 `CommandDecl.Failures` -> `stage1Checks` (`command-failures`) -> `registerPluginFailures` -> `failureRegistry` -> `BuildCommandHelp` -> CLI / JSON answer | `TestCommandHelpIncludesDeclaredFailures` (`internal/component/plugin/server/startup_test.go`) and `test/plugin/command-failure-declarations.ci` |
| 2 | Runs `ze <verb> ... --help` or `ze help command --verbose` / `--json` offline for a command that declares failures | `RegisterFailures` or `Registration.Commands` -> `command.DeclaredForCommand` -> `commandHelpPage` (`helpfmt.Page`) / `help_command.go` -> terminal output | `TestCommandHelpPageRendersDeclaredFailures` (`cmd/ze/command_help_page_test.go`), `TestHelpCommandIncludesDeclaredFailures` (`internal/plugins/help/help_command_test.go`) |
| 3 | Runs `./le cli catalog update file <path>` or `./le site build` when visible and hidden commands declare failures | `Registration.Commands` / `failureRegistry` -> `command.DeclaredForCommand` -> `clicatalog.Collect` + `CollectHiddenFailures` -> `clicatalog.Render` / `site` renderers -> generated docs | `TestRenderIncludesDeclaredFailuresAndHiddenSection` (`internal/le/cli/catalog/render_test.go`), `TestEveryPublishedCatalogFieldReachesAReader` (`internal/le/site/catalogfields_test.go`) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestCommandDeclFailuresRoundTripAndOmitEmpty` (`pkg/plugin/rpc/types_test.go`) | AC-1 wire JSON keys (`failures`, `message`, `why`, `fix`), `omitempty` on absent `Failures` and `Why` | Done |
| `TestFailureRegistryExactPathNoInheritance` (`internal/component/command/failure_test.go`) | AC-1, AC-3 exact-path `RegisterFailures` / `FailuresForCommand`, child does not inherit parent, panic on conflicting non-empty in-tree declarations, idempotent on equal | Done |
| `TestPluginFailuresRegisterWithdrawAndRollback` (`internal/component/command/failure_test.go`) | AC-1, AC-4 `PluginFailuresFromDecls`, `RegisterPluginFailures` conflict error + atomic rollback, `UnregisterPluginFailures` restores prior state | Done |
| `TestDeclaredForCommandMergesFailuresWithoutInheritance` (`internal/component/command/declared_test.go`) | AC-1, AC-2, AC-3 offline `DeclaredForCommand` merges in-tree `failureRegistry` and compiled-in `Registration.Commands` (visible and hidden) with exact-path matching | Done |
| `TestValidateFailureDeclsBoundsAndControlChars` (`internal/component/plugin/server/startup_test.go`) | AC-4 Stage 1 check `command-failures` in `stage1Checks` and `JudgeDeclaration`: empty message/fix, whitespace-only why, control chars (`\n`, `\r`, `\t`, `0x1b`, `0x7f`), >512 bytes, >64 entries, duplicate entry, empty command name | Done |
| `TestCommandHelpIncludesDeclaredFailures` (`internal/component/plugin/server/startup_test.go`) | AC-1, AC-2, AC-4 end-to-end Stage 1 -> `BuildCommandHelp` includes `"failures"`, omits key for undeclared command, removes on `releasePluginRegistrations`, and re-registers cleanly on restart | Done |
| `TestEveryDeclaredFailureIsOneStage1Accepts` (`internal/component/plugin/all/all_test.go`) | AC-4 every compiled-in plugin's `Registration.Commands` passes Stage 1 failure validation | Done |
| `TestHelpFmtRendersFailuresSection` (`internal/core/helpfmt/helpfmt_test.go`) | AC-1 `helpfmt.Page.WriteTo` renders `Failures:` (with and without `Why`, wrapped at `Width`, with and without color) and omits section when empty | Done |
| `TestCommandHelpPageRendersDeclaredFailures` (`cmd/ze/command_help_page_test.go`) | AC-1 `commandHelpPage` populates `Page.Failures` from `command.DeclaredForCommand` and omits for undeclared commands | Done |
| `TestHelpCommandIncludesDeclaredFailures` (`internal/plugins/help/help_command_test.go`) | AC-1, AC-2 `ze help command --json` and `--verbose` include declared failures for visible commands, omit key when empty, and continue hiding `Hidden: true` commands | Done |
| `TestRenderIncludesDeclaredFailuresAndHiddenSection` (`internal/le/cli/catalog/render_test.go`) | AC-1, AC-2 `clicatalog.Render` emits `**Failures:**` table for visible commands, omits for undeclared, emits `## Hidden commands` section only when hidden commands declare failures, and keeps hidden commands out of verb tables and operator count | Done |
| `TestCommandListIncludesDeclaredFailures` (`internal/le/cli/list/commandlist_test.go`) | AC-1, AC-2 `./le cli list` carries `failures` (`omitempty`) on visible and hidden commands | Done |
| `TestCommandSurfacesValidateDeclaredFailures` (`internal/le/doc/yangcontract/command_surfaces_test.go`) | AC-1, AC-2 strict catalog decode, wiki parity (`compareWikiCatalogProducer`), and rendered surface verification for failures and hidden-command section | Done |
| `TestEveryPublishedCatalogFieldReachesAReader` (`internal/le/site/catalogfields_test.go`) | AC-1, AC-2 website CLI Reference, Command Equivalents Detail (HTML + Markdown mirrors), and `llms.txt` render `failures.message`, `failures.why`, `failures.fix` | Done |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `len(CommandDecl.Failures)` | `0..64` | `64` | N/A (slice len >= 0; 0 is valid optional absence) | `65` |
| `len(CommandFailureDecl.Message)` (bytes) | `1..512` | `512` | `0` (or whitespace-only) | `513` |
| `len(CommandFailureDecl.Why)` (bytes) | `0..512` | `512` (and `0` when omitted) | whitespace-only non-empty string | `513` |
| `len(CommandFailureDecl.Fix)` (bytes) | `1..512` | `512` | `0` (or whitespace-only) | `513` |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `command-failure-declarations` | `test/plugin/command-failure-declarations.ci` | Starts a daemon with a plugin declaring command failures (both visible and hidden commands, plus an undeclared command) over real Stage 1; verifies `ze show command help name "<cmd>" \| json` returns the declared `message`, `why`, and `fix` for declared commands, omits `failures` for undeclared commands, and keeps hidden commands out of `ze show command list` while answering `show command help` by exact name | Done |

## Subsystems changed
- `pkg/plugin/rpc` - adds `CommandFailureDecl` and optional `Failures` (`json:"failures,omitempty"`) on `CommandDecl`
- `pkg/plugin/sdk` - re-exports `CommandFailureDecl` as a type alias beside `CommandDecl`
- `internal/core/ipc/yang` - models optional `list failures` (`message`, `why`, `fix`) under `declare-registration` `list command` in `ze-plugin-engine.yang`
- `internal/component/command` - adds exact-path `failureRegistry` on `declarationRegistry[[]CommandFailure]`, shared validation, `RegisterFailures`, `FailuresForCommand`, `PluginFailuresFromDecls`, `RegisterPluginFailures`, `UnregisterPluginFailures`, and `Declared.Failures` in `DeclaredForCommand`
- `internal/component/plugin/server` - adds isolated Stage 1 check `command-failures`, wires `registerPluginFailures` and rollback/cleanup `UnregisterPluginFailures`, and adds `"failures"` to `BuildCommandHelp`
- `internal/component/plugin/all` - adds compiled-tree validation test ensuring every compiled-in plugin's declared command failures pass Stage 1 validation
- `internal/core/helpfmt` - adds optional `Failures` rendering block on `helpfmt.Page`
- `cmd/ze` - populates `page.Failures` in `commandHelpPage` from `command.DeclaredForCommand`
- `internal/plugins/help` - carries `failures` on `ze help command` (`--json` and `--verbose`) from `command.DeclaredForCommand` for visible commands while keeping hidden commands hidden
- `internal/le/cli/catalog` - carries `failures` on catalog entries, adds `CollectHiddenFailures()`, and renders visible failure tables plus (under C-1 Option (a)) the `## Hidden commands` section
- `internal/le/cli/list` - carries `failures` (`omitempty`) on `./le cli list` command rows
- `internal/le/doc/yangcontract` - decodes and validates `failures` and the hidden-command failures section across wiki and website command contract checks
- `internal/le/site` - decodes and renders `failures` on CLI Reference, Command Equivalents Detail (HTML and Markdown mirrors), `llms.txt`, and `catalogfields_test.go`, plus hidden-command failures per C-1

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/core/ipc/yang/ze-plugin-engine.yang`: optional `list failures` on Stage 1 `declare-registration` `list command` (no operator config YANG change) |
| YANG validation constraints | No | Stage 1 validation runs in `command.ValidateCommandFailures` and `stage1Checks` (`command-failures`), matching `short-help`, `description`, `shape`, `columns`, and `address-fields` |
| YANG custom validators | No | No config YANG leaf added |
| CLI commands/flags | No | No new CLI command, verb, or flag added; extends existing help output (`show command help`, `ze <verb> ... --help`, `ze help command`) |
| CLI grammar (keyword before value) | No | No command path or argument grammar changes |
| Editor autocomplete | No | Completion candidates read `ShortHelp` only; failure declarations never enter completion |
| Functional test for new RPC/API | Yes | `test/plugin/command-failure-declarations.ci` exercises Stage 1 declaration through `show command help` on a live daemon |
| Pipe completeness | No | `BuildCommandHelp` already returns `plugin.Map` routed through `ApplyPipes` |
| Env var registration | No | No new environment variable |
| Doctor check for runtime dependencies | No | No runtime host dependency |
| Doctor code per problem class | No | Stage 1 refusal logs under existing `diagnostic.CodeDoctorPluginStopped` via `stage1Checks` |
| Prometheus counters/metrics | No | Pure registration/help metadata |
| BGP family surface (new SAFI / capability / attribute) | No | Protocol-agnostic command infrastructure |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Infrastructure for progressive command failure documentation; no new maturity-declared feature |
| 3 | CLI command added/changed? | No | No CLI command path or grammar changes |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` ("Per-command declarations: what a command says about itself" — add sixth registry `RegisterFailures`, exact-path lookup rule, and `"failures"` key on `show command help` and `ze help command --json`) |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md` (Stage 1 `commands[].failures` wire schema and validation bounds), `docs/plugin-development/protocol.md` (`CommandDecl` table row for `failures`), and `ai/rules/plugins.md` (mention `validateFailureDecls` beside `validateHelpDecls` for Stage 1 declared text bounds) |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | DERIVED: `./le spec citation anchors spec plan/release/fixes/spec-command-failure-declarations.md` — check and update anchors in the touched doc pages during implementation and run `./le doc check all` |

## Design presentation

### What changes

Every command in Ze — built-in or plugin, internal or external, visible or
hidden — can optionally declare the ways it can fail, in one place: its own
registration (`command.RegisterFailures` for built-ins, or
`CommandDecl.Failures` for plugins, sent at Stage 1 and mirrored in
`Registration.Commands`). Each declared failure carries three strings:
`message` (what the operator sees, required), `why` (why it happens or matters,
optional — see Choice C-2), and `fix` (the exact command or corrective action
that fixes it, required, without a leading `fix: ` prefix).

The command package holds these declarations in a sixth per-command registry
(`failureRegistry`, built on the existing `declarationRegistry[T]` in
`column_order.go`) with **exact-path lookup** (`get`, never longest-prefix
inheritance), so a subcommand never inherits failures from its parent. Stage 1
validates plugin-supplied failure strings before storing them (max 64 entries
per command, max 512 bytes per field, no control characters, no duplicates,
non-empty `message` and `fix`) through the same `stage1Checks` table that
drives `./le plugin conformance check`, and unwinds them cleanly on rollback,
stop, or restart.

All help and documentation surfaces derive from that single declaration:
- Daemon per-command help (`show command help`, `system command help`, `plugin command help`) emits `"failures"` when non-empty.
- Offline CLI help (`ze <verb> ... --help`) renders a `Failures:` block when non-empty.
- `ze help command` (`--json` and `--verbose`) carries `failures` for visible commands while continuing to hide `Hidden: true` commands.
- `./le cli catalog`, `./le cli list`, `./le doc yang-contract`, and `./le site` render declared failures for visible commands, and render hidden commands' declared failures at the placement Thomas selects in Choice C-1 (recommended: a dedicated `## Hidden commands` section at the end of the generated Command Catalog and website CLI Reference, listing only hidden commands that declare failures).
- Commands with no failure declaration are never refused and render identically to today.

### Before and after

**1. Visible command declaring failures (`clear bgp rib out-excluding-owner`, from AC-12 of `spec-rfc2545-readvertise-on-condition-flip.md`)**

Before — `ze clear bgp rib out-excluding-owner --help` shows only summary,
description, and usage:

> ze clear bgp rib out-excluding-owner - Resend Adj-RIB-Out excluding one owner
>
> Usage:
>   ze clear bgp rib out-excluding-owner owner <owner> [family <afi/safi>]

After — `ze clear bgp rib out-excluding-owner --help` appends a `Failures:`
section derived directly from the command's registration:

> ze clear bgp rib out-excluding-owner - Resend Adj-RIB-Out excluding one owner
>
> Usage:
>   ze clear bgp rib out-excluding-owner owner <owner> [family <afi/safi>]
>
> Failures:
>   an ordinary destination has no deciding refresh worker
>     fix: ze show bgp rib status
>   selected output dispatcher failed fatally
>     The dispatcher stopped deciding output for every destination, so no refresh can settle.
>     fix: ze request plugin restart bgp-rib

**2. Visible command declaring no failures (for example `show version`)**

Before and after are byte-for-byte identical: no `Failures:` section in CLI
help, no `"failures"` key in `show command help` or `ze help command --json`,
no `**Failures:**` table in generated docs, and no gate refusal.

**3. Generated Markdown Command Catalog (`./le cli catalog`)**

Before — `### \`clear bgp rib out-excluding-owner\`` lists description, mode,
wire method, answer shape, arguments, and pipes; hidden commands such as
`request bgp rib refresh-selected` appear nowhere in generated docs.

After (under Choice C-1 Option (a)):
- Inside `### \`clear bgp rib out-excluding-owner\``, a `**Failures:**` table
  appears with columns `Error`, `Why`, and `Fix`, populated from the command's
  declaration.
- At the end of the generated catalog (only when at least one hidden command
  declares failures), a `## Hidden commands` section lists
  `request bgp rib refresh-selected`, `request bgp rib refeed-local`, and
  `request bgp adj-rib-in replay-routes` with their owning plugin and their
  `**Failures:**` tables, without adding them to the operator verb tables,
  operator command total, `ze help command`, completion, or vendor equivalents.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| A gate that refuses a command with no failure declaration | Thomas's rule (2026-11-30): the declaration is optional, and commands gain theirs progressively as work reaches them |
| A sweep that declares the failures of every command now | Thomas's rule (2026-11-30): backfill is progressive |
| Longest-prefix inheritance on `failureRegistry` (matching `shapeRegistry` / `columnRegistry`) | A command's failure modes belong to that command's own handler; inheriting `show bgp rib`'s failures onto `show bgp rib status` would lie to operators and break bidirectional handler-to-declaration tests (AC-12) |
| Duplicating declared failures into MCP `tools/list` descriptions | `tools/list` loads into every MCP session's context; MCP already exposes `show_command_help`, which serves `"failures"` alongside `answer-shape`, `column-orders`, `address-fields`, and `pipe-operations` |
| Adding a new `--hidden-failures` CLI flag on `ze help command` | Unnecessary CLI surface: `./le cli catalog` and `./le cli list` already link `plugin/all` and read `command.DeclaredForCommand` in-process, and the website can consume the same hidden-failures data without adding a new flag to `ze` |

### Documents departed from

None. Every derived door, section, and design decision row agrees.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Where should a **hidden command's** declared failures (AC-2, e.g. `request bgp rib refresh-selected`, `request bgp rib refeed-local`, `request bgp adj-rib-in replay-routes`) be rendered in generated documentation? Operator listings (`ze help command`, tab completion, MCP, vendor equivalents) continue hiding them in all options. | **(a) Dedicated `Hidden commands` section at the end of the generated Command Catalog (Recommended):** `./le cli catalog` Markdown and the website CLI Reference append a `Hidden commands` section only when at least one hidden command declares failures, listing only hidden commands with failures (owner plugin/builtin, short help, and failures table), outside the operator verb tables and command count. One place to search every command's documented failures, works for built-in and plugin hidden commands alike. **(b) Owning plugin's generated page only:** render hidden-command failures on the plugin detail page (`internal/le/site/plugindetail.go`) instead of the Command Catalog. Requires extending the currently AST-only plugin registry generator to read runtime `commandDecls()`, leaves hidden built-in commands with no home, and omits hidden commands from the wiki Command Catalog (`./le cli catalog`). **(c) One generated page per hidden command with declared failures:** a new internal-commands page family outside vendor equivalents. Adds a new URL namespace and index generator for a small set of internal commands. | Approved **(a)** (2026-12-04; `Design-approved` trailer in `1b925f44cc`) |
| C-2 | Should each declared failure carry an optional `why` field beside required `message` and `fix`? | **(a) Three fields: required `message`, optional `why` (`omitempty`), required `fix` (Recommended):** matches `opererr.Error` (Problem / Why / Fix) and lets rich runtime failures like AC-12's fatal dispatcher failure declare their `why` separately while simple argument refusals write only `message` and `fix`. **(b) Two fields only: required `message` and required `fix`:** simpler wire type, but forces handlers with a three-part `opererr.Error` to either flatten `why` into `message` or omit it from the declaration. | Approved **(a)** (2026-12-04; `Design-approved` trailer in `1b925f44cc`) |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)**
   - Add `CommandFailureDecl` and optional `Failures` (`json:"failures,omitempty"`) to `pkg/plugin/rpc` (`CommandDecl`), re-export `CommandFailureDecl` in `pkg/plugin/sdk`, and add `list failures` to `internal/core/ipc/yang/ze-plugin-engine.yang`.
   - Add `CommandFailure`, bounds constants (`MaxFailuresPerCommand`, `MaxFailureMessageBytes`, `MaxFailureWhyBytes`, `MaxFailureFixBytes`), `ValidateCommandFailures`, `failureRegistry` (on `declarationRegistry[[]CommandFailure]` with exact-path `get`), `RegisterFailures`, `FailuresForCommand`, `PluginFailuresFromDecls`, `RegisterPluginFailures`, `UnregisterPluginFailures`, and `Declared.Failures` in `internal/component/command`.
   - Wire Stage 1 validation (`command-failures` in `stage1Checks`, `validateFailureDecls`), `registerPluginFailures` + rollback in `startup.go`, `UnregisterPluginFailures` in `restart.go`, `"failures"` in `BuildCommandHelp` (`system.go`, `plugin_rpc.go`), and `TestEveryDeclaredFailureIsOneStage1Accepts` in `internal/component/plugin/all`.
2. **Phase: Help & Catalog Surfaces**
   - Add optional `Failures` rendering on `internal/core/helpfmt` (`Page.WriteTo`) and wire `cmd/ze/command_help_page.go` (`commandHelpPage`) to read `command.DeclaredForCommand`.
   - Extend `internal/plugins/help` (`help_command.go`) to carry `failures` (`omitempty`) on `ze help command --json` and render `failures:` in `--verbose` while keeping hidden commands omitted.
   - Extend `internal/le/cli/catalog` (`Collect`, `CollectHiddenFailures`, `Render`, `Check`, `Update`) and `internal/le/cli/list` (`Command`, `Collect`) according to Thomas's C-1 decision.
3. **Phase: Contract Checks, Website, Functional Test & Docs**
   - Extend `internal/le/doc/yangcontract` (`publishedCommand`, `command_render.go`, `command_surfaces.go`) and `internal/le/site` (`catalog.go`, `commands.go`, `equivalentdetail.go`, `derived.go`, `catalogfields_test.go`, `build.go`) so every published catalog field reaches readers on HTML, Markdown mirrors, and `llms.txt`, and hidden-command failures render per C-1.
   - Add functional test `test/plugin/command-failure-declarations.ci` proving Stage 1 declaration through live `show command help`.
   - Update `docs/architecture/api/commands.md`, `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, and `ai/rules/plugins.md`, checking all source anchors with `./le doc check all`.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1 through AC-4 has an implementation and passing tests |
| Rule: optional declaration | No gate, check, or catalog refuses a command that declares no failure; undeclared command outputs stay unchanged |
| Rule: one declaration | Help, daemon, catalog, and website all read the one declaration; none holds a second copy |
| Rule: exact-path lookup | Child commands never inherit a parent's declared failures |
| Rule: Stage 1 safety | Unbounded or control-character failure strings from a plugin are refused at Stage 1 before storage, and cleanup runs on rollback, stop, and restart |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Wire contract & SDK type (`pkg/plugin/rpc`, `pkg/plugin/sdk`, `internal/core/ipc/yang`) | `TestCommandDeclFailuresRoundTripAndOmitEmpty` and IPC YANG parse tests |
| Command failure registry & offline join (`internal/component/command`) | `TestFailureRegistryExactPathNoInheritance`, `TestPluginFailuresRegisterWithdrawAndRollback`, `TestDeclaredForCommandMergesFailuresWithoutInheritance` |
| Stage 1 validation, lifecycle, and daemon help (`internal/component/plugin/server`, `internal/component/plugin/all`) | `TestValidateFailureDeclsBoundsAndControlChars`, `TestCommandHelpIncludesDeclaredFailures`, `TestEveryDeclaredFailureIsOneStage1Accepts`, `test/plugin/command-failure-declarations.ci` |
| Offline CLI help & catalog (`internal/core/helpfmt`, `cmd/ze`, `internal/plugins/help`) | `TestHelpFmtRendersFailuresSection`, `TestCommandHelpPageRendersDeclaredFailures`, `TestHelpCommandIncludesDeclaredFailures` |
| Generated docs, inventory, contract check & website (`internal/le/cli/catalog`, `internal/le/cli/list`, `internal/le/doc/yangcontract`, `internal/le/site`) | `TestRenderIncludesDeclaredFailuresAndHiddenSection`, `TestCommandListIncludesDeclaredFailures`, `TestCommandSurfacesValidateDeclaredFailures`, `TestEveryPublishedCatalogFieldReachesAReader`, `./le cli catalog check`, `./le plugin declarations check` |
| Architecture & protocol documentation | Updated `docs/architecture/api/commands.md`, `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, `ai/rules/plugins.md`, verified with `./le doc check all` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Plugin-supplied `Failures` bounded (max 64 entries, max 512 bytes per field) and control-character free (`textOneLine`, refusing `\n`, `\r`, `\t`, ESC, DEL) before storage in `stage1Checks` (`command-failures`), with `clampDeclared` on refusal messages |
| Lifecycle isolation | `UnregisterPluginFailures` runs on Stage 1 rollback, plugin stop, and plugin restart so a stopped plugin cannot leave stale failure text or block its replacement |
| Output escaping | Markdown catalog uses `markdownLiteralProse` + `writeCodeSpan`, website uses `html.EscapeString`, JSON uses `encoding/json` |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood -> RESEARCH |
| `TestEveryPublishedCatalogFieldReachesAReader` fails | Check `internal/le/site/catalogfields_test.go` and ensure every JSON tag of `commandEntry.Failures` is mapped and rendered on both Reference and Detail surfaces |
| `compareWikiCatalogProducer` fails | Confirm `internal/plugins/help/help_command.go` and `internal/le/cli/catalog/catalog.go` both populate `Failures` from `command.DeclaredForCommand` identically |

## Design Insights

- Unlike the five existing per-command registries (which inherit along the longest matching path prefix so `show bgp rib best` can inherit `show bgp rib`'s columns unless blocked), failure declarations must resolve by **exact command path** (`commandRegistry[T].get`): handler error returns are never inherited by subcommands.
- Because `internal/le/site/catalogfields_test.go` AST-inspects `internal/plugins/help/help_command.go` `commandEntry` and `internal/le/doc/yangcontract` strictly decodes `ze help command --json`, extending the command catalog JSON requires updating `clicatalog`, `yangcontract`, and `site` together.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The declaration is optional | A required declaration with a gate | Thomas, 2026-11-30 (voice-transcribed): "Make it optional and record it for the new command." |
| Exact-path lookup (`commandRegistry[T].get`) with no prefix inheritance | Longest-prefix inheritance with `RegisterChildBoundary` | Failure modes belong to one handler; inheriting parent failures onto subcommands lies to operators and breaks exact handler-to-declaration tests (AC-12) |
| Shared Stage 1 + in-tree validator (`command.ValidateCommandFailures`) wired into `stage1Checks` (`command-failures`) | Separate Stage 1 and in-tree checks | One bound and control-character rule across built-ins, running plugins, `./le plugin conformance check`, and compiled-tree tests (`TestEveryDeclaredFailureIsOneStage1Accepts`) |
| Keep hidden commands out of `ze help command` and render their declared failures via `CollectHiddenFailures()` | Adding hidden commands to `ze help command` or adding a new CLI flag | Preserves operator help hiding (`TestCommandCatalogOmitsSchemaHiddenPaths`, AC-2 Permitted Survivors) without expanding CLI flag surface |

## Known Limitations
- Backfill is progressive: no sweep over every command is owed. A command
  gains its declaration when work adds it or finds a way it fails
  (Thomas's rule, Task).

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.ci` tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove plan/release/fixes/spec-command-failure-declarations.md` only, in the same `./le commit create` script

---

## Implementation Summary

### What Was Implemented
- **Commit `1b925f44cc` (Phase 1 — Wiring, `Design-approved` for C-1a and C-2a):**
  - `pkg/plugin/rpc/types.go`, `pkg/plugin/sdk/sdk_types.go`, `internal/core/ipc/yang/ze-plugin-engine.yang`: added `CommandFailureDecl` (`message`, optional `why`, `fix`), optional `CommandDecl.Failures` (`json:"failures,omitempty"`), `sdk.CommandFailureDecl` alias, and optional `list failures` (`ordered-by user`, `max-elements 64`, `length "1..512"`) under `declare-registration` `list command`.
  - `internal/component/command/failure.go`, `declared.go`: added sixth per-command registry `failureRegistry` on `declarationRegistry[[]CommandFailure]` with exact-path lookup (`commandRegistry.get`, no prefix inheritance), shared validation (`MaxFailuresPerCommand = 64`, `MaxFailureMessageBytes/WhyBytes/FixBytes = 512`, required trimmed `Message`/`Fix`, optional non-whitespace-only `Why`, one-line control-char ban, duplicate rejection, `echoValue` clamping), `RegisterFailures`, `FailuresForCommand`, `PluginFailuresFromDecls`, `RegisterPluginFailures` (atomic rollback), `UnregisterPluginFailures`, and exact-path offline join in `DeclaredForCommand`.
  - `internal/component/plugin/server/stage1_checks.go`, `startup.go`, `restart.go`, `system.go`, `plugin_rpc.go`, `internal/component/plugin/all/all_test.go`, `internal/le/plugin/imports/pluginimports_roots_test.go`: registered isolated Stage 1 check `command-failures` in `stage1Checks`, wired `registerPluginFailures` with reverse-order rollback in `onRegistration` and `command.UnregisterPluginFailures` in `releasePluginRegistrations`, emitted `"failures"` (`fieldFailures`) in `BuildCommandHelp` when non-empty, and added `TestEveryDeclaredFailureIsOneStage1Accepts`.
- **Commit `4e8efe2960` (Phases 2 & 3 — Help, Catalog, Site, Functional Test, Docs):**
  - `internal/component/command/declared.go`: snapshotted `pluginregistry.All()` once per `DeclaredForCommand` call.
  - `internal/core/helpfmt/helpfmt.go`, `cmd/ze/command_help_page.go`: added self-contained `helpfmt.FailureEntry` and `Failures:` section on `helpfmt.Page` (zero upward import) populated from `command.DeclaredForCommand`.
  - `internal/plugins/help/help_command.go`: added `failures` (`omitempty`) on `ze help command --json` and `failures:` rendering in `--verbose` while keeping hidden commands omitted.
  - `internal/le/cli/catalog/` (`catalog.go`, `render.go`, `report.go`) and `internal/le/cli/list/` (`commandlist.go`, `report.go`): rendered `**Failures:**` tables for visible commands, added `CollectHiddenFailures()` and dedicated `## Hidden commands` section (Choice C-1a) emitted only when hidden commands declare failures, and carried `failures` (`omitempty`) on `./le cli list`.
  - `internal/le/doc/yangcontract/` (`command_failures.go`, `command_render.go`, `command_surfaces.go`, `scan.go`) and `internal/le/site/` (`build.go`, `catalog.go`, `commands.go`, `derived.go`, `equivalentdetail.go`, `producer.go`, `catalogfields_test.go`, `site_test.go`): strict JSON decode and contract verification across wiki, CLI Reference, Command Equivalents Detail (HTML + Markdown mirrors), `llms.txt`, and `data/hidden-command-failures.json`, extending `TestEveryPublishedCatalogFieldReachesAReader` to cover `failures.{message,why,fix}`.
  - `internal/test/fixture/plugin_fixture_command_failures.go`, `register_command_failures_declared.go`, `test/plugin/command-failure-declarations.ci`: forked external plugin fixture and promoted `.ci` functional test proving Stage 1 wire delivery -> live `show command help` / `show command complete` / `show command list` (passed 80/80 under stress-repro).
  - Documentation updates across `docs/architecture/api/commands.md`, `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, `ai/rules/plugins.md`, and `ai/rules/points/plugins/directives/bound-and-clean-every-declared-text.md`.
- **Commit `03b19f3a43` (Independent Review Fixes):**
  - `internal/le/site/` (`build.go`, `catalog.go`, `derived.go`, `mirror.go`, `producer.go`, `catalogfields_test.go`): introduced shared `writeAtomicFile` (private staging temp file in target directory + `Chmod` + `Close` + `os.Rename`) across all six site writers, covered by `TestWriteAtomicFilePublishesCleanlyAndPreservesTargetOnFailure`.
  - `ai/INDEX.md`: added discovery row for command failure declarations (`RegisterFailures`, `CommandFailureDecl`, `failureRegistry`, `command-failures`).
  - `internal/le/doc/yangcontract/command_failures.go`, `command_surfaces_test.go`: rejected extraneous summary prose on hidden commands with empty `ShortHelp` in Markdown validators.

### Bugs Found/Fixed
- **Non-atomic file publication in `internal/le/site` (`publishCommandCatalog`, `writeNamedArtifact`, `writeProducerRecord`, `writePublishedPage`, `writeMarkdownMirror`, `renderLLMS`):** surfaced in Round 1 independent review (`61193d06`); fixed in `03b19f3a43` with `writeAtomicFile` and covered by `TestWriteAtomicFilePublishesCleanlyAndPreservesTargetOnFailure` (`internal/le/site/catalogfields_test.go:655`).
- **Missing discovery entry in `ai/INDEX.md`:** surfaced in Round 1 independent review (`61193d06`); fixed in `03b19f3a43` by adding the `command failures, RegisterFailures, CommandFailureDecl, failureRegistry, command-failures` row.
- **Unchecked extraneous summary prose on hidden commands with empty `ShortHelp` in Markdown contract validators (`validateWikiHiddenCommandsSection`, `validatePrimaryMarkdownHiddenFailures`):** surfaced as NOTE #5 in Round 1 review (`61193d06`); fixed in `03b19f3a43` with `hiddenDetailExtraneousLeadLines` and unit coverage in `TestCommandSurfacesValidateDeclaredFailures`.

### Documentation Updates
- `docs/architecture/api/commands.md` ("Per-command declarations: what a command says about itself", commit `4e8efe2960`): updated count from five to six registries, added `RegisterFailures` exact-path row, `"failures"` on `show command help` and `ze help command --json`, and source anchors (`internal/component/command/failure.go -- failureRegistry, RegisterFailures, FailuresForCommand`, `internal/component/command/declared.go -- Declared, DeclaredForCommand`, `internal/component/plugin/server/system.go -- BuildCommandHelp`).
- `docs/architecture/api/process-protocol.md` (Stage 1 `commands[].failures` wire schema and validation bounds, commit `4e8efe2960`): documented `CommandFailureDecl`, bounds, Stage 1 check `command-failures`, rollback/cleanup, and anchors (`pkg/plugin/rpc/types.go -- CommandFailureDecl, CommandDecl`, `internal/core/ipc/yang/ze-plugin-engine.yang -- declare-registration, list failures`, `internal/component/plugin/server/startup.go -- validateFailureDecls, registerPluginFailures`, `internal/component/plugin/server/stage1_checks.go -- stage1Checks, command-failures`, `internal/component/command/failure.go -- ValidateCommandFailures, PluginFailuresFromDecls, RegisterPluginFailures, UnregisterPluginFailures`).
- `docs/plugin-development/protocol.md` (`CommandDecl` table, commit `4e8efe2960`): added `failures` row, updated optional-field sentence from three to four, noted `validateFailureDecls` (`command-failures`), and updated anchors (`pkg/plugin/rpc/types.go -- CommandDecl, CommandFailureDecl`, `internal/component/plugin/server/startup.go -- validateShapeDecls, validateHelpDecls, validateFailureDecls, registerPluginShapes, registerPluginFailures`).
- `ai/rules/plugins.md` and `ai/rules/points/plugins/directives/bound-and-clean-every-declared-text.md` (commit `4e8efe2960`): added command failure `message`/`why`/`fix` and `validateFailureDecls` (`command-failures` in `stage1Checks`).
- `ai/INDEX.md` (commit `03b19f3a43`): added discovery row for command failure declarations.
- `website/changes/fragments/command-failure-declarations.md` (Commit A): operator-facing news fragment under topic `CLI`.
- `plan/handover/2026-11-30-login-design-and-failure-declarations.md` (Commit A): cleared Item 5 citer of `plan/release/fixes/spec-command-failure-declarations.md` so `./le spec citation` and `./le doc check links` stay green after Commit B deletes this spec.
- `./le doc check all` (2026-12-04): YANG/handler contract (597 commands OK), usage contract (0 authored/disagree), command help shape (877 nodes OK), source anchors (6487 paths checked; 0 issues in touched pages; 3 unrelated pre-existing claims in `environment.md`/`interfaces.md`/`bmp.md`), rules render & round-trip (35/35 fresh and byte-identical), digest anchors (3179/3179 resolve). Two drift lines are unrelated/concurrent: pre-existing `docs/guide/dataplane-features.md`, and `internal/le/cli/catalog/catalog.go` comparing working-tree `bin/ze` (with another session's uncommitted `rib_failure_decls.go` for `clear bgp rib out-excluding-owner`) against HEAD's `./le`.

### Deviations from Plan
- `DeclaredForCommand` in `internal/component/command/declared.go` was additionally optimized in `4e8efe2960` to snapshot `pluginregistry.All()` once per call rather than four separate deep-clones; behavior is unchanged and avoids extra allocation.
- `internal/le/plugin/imports/pluginimports_roots_test.go` added `RegisterFailures` and `RegisterPluginFailures` to `notACommandRegistrar` so the plugin-imports root test recognizes the new non-command-registering helpers beside `RegisterShape` and `RegisterPluginShapes`.
- `internal/le/site` switched six site writers (`writeNamedArtifact`, `writeProducerRecord`, `publishCommandCatalog`, `writePublishedPage`, `writeMarkdownMirror`, `renderLLMS`) to `writeAtomicFile` in `03b19f3a43` to uphold the atomic file publication rule across every changed file-producing path.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Phase 3 (`4e8efe2960`) wrote `data/hidden-command-failures.json` via `os.WriteFile` matching the surrounding `internal/le/site` writers and omitted an `ai/INDEX.md` discovery row | Every Ze file writer must publish named regular files via private temp file + atomic `os.Rename` (`ai/META-DECISIONS.md`), and new features require an `ai/INDEX.md` row (`ai/rules/repo-maintenance.md`) | Round 1 independent review (`61193d06`) | Fixed in `03b19f3a43` with shared `writeAtomicFile` + regression test and `ai/INDEX.md` row |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Optional per-command failure declaration held once in command registry and compiled-in/Stage 1 plugin registrations | Done | `pkg/plugin/rpc/types.go:732`, `pkg/plugin/sdk/sdk_types.go:56`, `internal/core/ipc/yang/ze-plugin-engine.yang`, `internal/component/command/failure.go:47`, `declared.go:463` | Approved C-2a three fields (`message`, optional `why`, `fix`); commands with none stay byte-identical and unrefused |
| Exact-path lookup without prefix inheritance | Done | `internal/component/command/failure.go:165` (`failureRegistry.get`), `declared.go:469` | Child commands never inherit parent handler failures |
| Shared Stage 1 and `init()` validation with bounds, control-character ban, uniqueness, rollback, and cleanup | Done | `internal/component/command/failure.go:56` (`ValidateCommandFailures`), `internal/component/plugin/server/stage1_checks.go:318` (`command-failures`), `startup.go:1064`, `restart.go:447`, `internal/component/plugin/all/all_test.go:530` | Enforced in daemon, `JudgeDeclaration`, and compiled-tree tests |
| Every command help surface reads the single declaration | Done | `internal/component/plugin/server/system.go:559` (`BuildCommandHelp`), `internal/core/helpfmt/helpfmt.go`, `cmd/ze/command_help_page.go:37`, `internal/plugins/help/help_command.go:152` | Covers `show/system/plugin command help`, `ze <verb> ... --help`, `ze help command --json` / `--verbose` |
| Every generated documentation surface renders visible failures and (Choice C-1a) hidden-command failures | Done | `internal/le/cli/catalog/` (`catalog.go`, `render.go:225`, `render.go:245`), `internal/le/cli/list/commandlist.go:135`, `internal/le/doc/yangcontract/command_failures.go`, `internal/le/site/` (`build.go`, `catalog.go`, `commands.go`, `derived.go`, `equivalentdetail.go`) | Dedicated `## Hidden commands` section (and collapsible CLI Reference block + `data/hidden-command-failures.json`) omitted when no hidden command declares failures |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestCommandDeclFailuresRoundTripAndOmitEmpty`, `TestFailureRegistryExactPathNoInheritance`, `TestDeclaredForCommandMergesFailuresWithoutInheritance`, `TestCommandHelpIncludesDeclaredFailures`, `TestHelpFmtRendersFailuresSection`, `TestCommandHelpPageRendersDeclaredFailures`, `TestHelpCommandIncludesDeclaredFailures`, `TestRenderIncludesDeclaredFailuresAndHiddenSection`, `TestCommandListIncludesDeclaredFailures`, `TestCommandSurfacesValidateDeclaredFailures`, `TestEveryPublishedCatalogFieldReachesAReader`, `test/plugin/command-failure-declarations.ci` | Visible declared failures propagate to all help and doc surfaces; undeclared commands remain unchanged and unrefused |
| AC-2 | Done | `TestDeclaredForCommandMergesFailuresWithoutInheritance`, `TestCommandHelpIncludesDeclaredFailures`, `TestHelpCommandIncludesDeclaredFailures`, `TestRenderIncludesDeclaredFailuresAndHiddenSection`, `TestCommandListIncludesDeclaredFailures`, `TestCommandSurfacesValidateDeclaredFailures`, `TestCLIReferenceHiddenCommandFailuresSection`, `TestPublishHiddenCommandFailuresWritesNamedArtifact`, `test/plugin/command-failure-declarations.ci` | Approved C-1a: hidden commands stay omitted from `ze help command` and completion, answer exact `show command help`, and render in `## Hidden commands` / CLI Reference hidden section only when declaring failures |
| AC-3 | Done | `TestFailureRegistryExactPathNoInheritance`, `TestDeclaredForCommandMergesFailuresWithoutInheritance`, `test/plugin/command-failure-declarations.ci` (seq 5) | Exact-path `failureRegistry.get` and `failuresByPlugin`; child command `show fixture failure declared status` omits `"failures"` |
| AC-4 | Done | `TestPluginFailuresRegisterWithdrawAndRollback`, `TestValidateFailureDeclsBoundsAndControlChars`, `TestCommandHelpIncludesDeclaredFailures`, `TestEveryDeclaredFailureIsOneStage1Accepts` | Isolated `command-failures` check refuses invalid declarations with clamped error before storage, unwinds on Stage 1 failure, and removes on plugin stop/restart |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestCommandDeclFailuresRoundTripAndOmitEmpty` | Done | `pkg/plugin/rpc/types_test.go:649` | Landed in `1b925f44cc`, verified under `-race` |
| `TestDeclareRegistrationCommandModelsFailuresList` | Done | `internal/core/ipc/yang/command_failures_schema_test.go:21` | Landed in `1b925f44cc`, verifies IPC YANG schema alignment |
| `TestFailureRegistryExactPathNoInheritance` | Done | `internal/component/command/failure_test.go:25` | Landed in `1b925f44cc`, verified under `-race` |
| `TestPluginFailuresRegisterWithdrawAndRollback` | Done | `internal/component/command/failure_test.go:99` | Landed in `1b925f44cc`, verified under `-race` |
| `TestDeclaredForCommandMergesFailuresWithoutInheritance` | Done | `internal/component/command/declared_test.go:283` | Landed in `1b925f44cc`, verified under `-race` |
| `TestValidateFailureDeclsBoundsAndControlChars` | Done | `internal/component/plugin/server/startup_test.go:1461` | Landed in `1b925f44cc`, covers `stage1Checks` + `JudgeDeclaration` + all boundaries |
| `TestCommandHelpIncludesDeclaredFailures` | Done | `internal/component/plugin/server/startup_test.go:1709` | Landed in `1b925f44cc`, covers Stage 1 -> `BuildCommandHelp` + restart cleanup |
| `TestEveryDeclaredFailureIsOneStage1Accepts` | Done | `internal/component/plugin/all/all_test.go:530` | Landed in `1b925f44cc`, compiled-tree Stage 1 gate |
| `TestHelpFmtRendersFailuresSection` | Done | `internal/core/helpfmt/helpfmt_test.go:375` | Landed in `4e8efe2960`, verified under `-race` |
| `TestCommandHelpPageRendersDeclaredFailures` | Done | `cmd/ze/command_help_page_test.go:158` | Landed in `4e8efe2960`, verified under `-race` |
| `TestHelpCommandIncludesDeclaredFailures` | Done | `internal/plugins/help/help_command_test.go:531` | Landed in `4e8efe2960` |
| `TestRenderIncludesDeclaredFailuresAndHiddenSection` | Done | `internal/le/cli/catalog/render_test.go:356` | Landed in `4e8efe2960` |
| `TestCommandListIncludesDeclaredFailures` | Done | `internal/le/cli/list/commandlist_test.go:354` | Landed in `4e8efe2960`, verified under `-race` |
| `TestCommandSurfacesValidateDeclaredFailures` | Done | `internal/le/doc/yangcontract/command_surfaces_test.go:3543` | Landed in `4e8efe2960`, extended in `03b19f3a43` under `-race` |
| `TestEveryPublishedCatalogFieldReachesAReader` | Done | `internal/le/site/catalogfields_test.go:285` | Landed in `4e8efe2960`, plus `TestCLIReferenceHiddenCommandFailuresSection`, `TestPublishHiddenCommandFailuresWritesNamedArtifact`, and `TestWriteAtomicFilePublishesCleanlyAndPreservesTargetOnFailure` (`03b19f3a43`, verified under `-race`) |
| `command-failure-declarations` | Done | `test/plugin/command-failure-declarations.ci` | Landed in `4e8efe2960`, passed 80/80 under stress-repro |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `pkg/plugin/rpc/types.go`, `types_test.go`, `pkg/plugin/sdk/sdk_types.go`, `internal/core/ipc/yang/ze-plugin-engine.yang`, `command_failures_schema_test.go` | Done | Wire contract, SDK alias, IPC YANG model (`1b925f44cc`) |
| `internal/component/command/failure.go`, `failure_test.go`, `declared.go`, `declared_test.go`, `column_order_test.go` | Done | Exact-path `failureRegistry` + offline join (`1b925f44cc`, `4e8efe2960`) |
| `internal/component/plugin/server/stage1_checks.go`, `stage1_checks_test.go`, `startup.go`, `startup_test.go`, `restart.go`, `system.go`, `plugin_rpc.go`, `internal/component/plugin/all/all_test.go`, `internal/le/plugin/imports/pluginimports_roots_test.go` | Done | Stage 1 validation, lifecycle unwind/cleanup, daemon help (`1b925f44cc`) |
| `internal/core/helpfmt/helpfmt.go`, `helpfmt_test.go`, `cmd/ze/command_help_page.go`, `command_help_page_test.go`, `internal/plugins/help/help_command.go`, `help_command_test.go` | Done | Offline `--help` and `ze help command` (`4e8efe2960`) |
| `internal/le/cli/catalog/` (`catalog.go`, `render.go`, `render_test.go`, `report.go`), `internal/le/cli/list/` (`commandlist.go`, `commandlist_test.go`, `report.go`) | Done | Generated Markdown catalog + hidden section + inventory (`4e8efe2960`) |
| `internal/le/doc/yangcontract/` (`command_failures.go`, `command_render.go`, `command_surfaces.go`, `command_surfaces_test.go`, `scan.go`) | Done | Strict catalog decode and surface validation (`4e8efe2960`, `03b19f3a43`) |
| `internal/le/site/` (`build.go`, `catalog.go`, `catalogfields_test.go`, `commands.go`, `derived.go`, `equivalentdetail.go`, `mirror.go`, `producer.go`, `site_test.go`) | Done | Website CLI Reference, Detail pages, `llms.txt`, atomic writes (`4e8efe2960`, `03b19f3a43`) |
| `internal/test/fixture/plugin_fixture_command_failures.go`, `register_command_failures_declared.go`, `test/plugin/command-failure-declarations.ci` | Done | Forked Stage 1 fixture and promoted `.ci` functional test (`4e8efe2960`) |
| `docs/architecture/api/commands.md`, `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, `ai/rules/plugins.md`, `ai/rules/points/plugins/directives/bound-and-clean-every-declared-text.md`, `ai/INDEX.md` | Done | Architecture, protocol, rules, and discovery docs (`4e8efe2960`, `03b19f3a43`) |

### Audit Summary
- **Total items:** 25 (5 task requirements, 4 acceptance criteria, 16 TDD/functional tests)
- **Done:** 25
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0 (3 minor additive improvements recorded in Deviations from Plan)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Optional per-command failure declaration held once in the command registry and plugin registrations without refusing undeclared commands | Unit + Functional test | `TestFailureRegistryExactPathNoInheritance` (`internal/component/command/failure_test.go:25`), `TestDeclaredForCommandMergesFailuresWithoutInheritance` (`internal/component/command/declared_test.go:283`), `TestCommandDeclFailuresRoundTripAndOmitEmpty` (`pkg/plugin/rpc/types_test.go:649`), `test/plugin/command-failure-declarations.ci` seq 3–5 (undeclared child omits `"failures"`) |
| Stage 1 and `init()` validation with bounds, control-character checks, and rollback/cleanup on stop or restart | Unit + Compiled-tree gate | `TestValidateFailureDeclsBoundsAndControlChars` (`internal/component/plugin/server/startup_test.go:1461`, covers `stage1Checks` + `JudgeDeclaration`), `TestPluginFailuresRegisterWithdrawAndRollback` (`internal/component/command/failure_test.go:99`), `TestCommandHelpIncludesDeclaredFailures` (`internal/component/plugin/server/startup_test.go:1709`, restart cleanup), `TestEveryDeclaredFailureIsOneStage1Accepts` (`internal/component/plugin/all/all_test.go:530`) |
| Every help surface derives from the single declaration (`show/system/plugin command help`, `ze <verb> ... --help`, `ze help command`) | Functional + Unit test | `test/plugin/command-failure-declarations.ci` (80/80 PASS under stress-repro: forked external plugin Stage 1 JSON-RPC -> `ze start` -> `ze cli -c 'show command help ... \| json'`), `TestCommandHelpPageRendersDeclaredFailures` (`cmd/ze/command_help_page_test.go:158`), `TestHelpFmtRendersFailuresSection` (`internal/core/helpfmt/helpfmt_test.go:375`), `TestHelpCommandIncludesDeclaredFailures` (`internal/plugins/help/help_command_test.go:531`) |
| Every generated documentation surface (`./le cli catalog`, `./le cli list`, `./le doc yang-contract`, `./le site`) derives visible and hidden-command failures from the single declaration | Unit + Contract gate | `TestRenderIncludesDeclaredFailuresAndHiddenSection` (`internal/le/cli/catalog/render_test.go:356`), `TestCommandListIncludesDeclaredFailures` (`internal/le/cli/list/commandlist_test.go:354`), `TestCommandSurfacesValidateDeclaredFailures` (`internal/le/doc/yangcontract/command_surfaces_test.go:3543`), `TestEveryPublishedCatalogFieldReachesAReader` + `TestCLIReferenceHiddenCommandFailuresSection` + `TestPublishHiddenCommandFailuresWritesNamedArtifact` + `TestWriteAtomicFilePublishesCleanlyAndPreservesTargetOnFailure` (`internal/le/site/catalogfields_test.go:285,500,600,655`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None — all in-scope items of this spec are complete (progressive command backfill is out of scope by Thomas's 2026-11-30 rule; first consumer's four BGP commands are owned by `spec-rfc2545-readvertise-on-condition-flip.md`) | N/A | `plan/release/fixes/spec-rfc2545-readvertise-on-condition-flip.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/command-failure-declarations-4c53b772-5673-40ff-817a-2224f6fa3560.md` |
| `./le spec review check` | `review_gate: OK (49 code files, clean, hashes match tmp/review/command-failure-declarations-4c53b772-5673-40ff-817a-2224f6fa3560.md)` |
| Rounds | `2` (Round 1 `61193d06` found 0 BLOCKER, 2 ISSUE, 1 NOTE, all fixed and verified in `03b19f3a43`; Round 2 independent closure review over `1b925f44cc`, `4e8efe2960`, `03b19f3a43` found 0 BLOCKER, 0 ISSUE, 0 NOTE) |
| Reviewer lenses used | wiring + spec completeness, logic + security + edge cases + file publication, design-documents + docs drift + Go style pass |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | ISSUE | Non-atomic `os.WriteFile` in site command/artifact writers risked partial files on write failure | `internal/le/site/build.go`, `catalog.go`, `derived.go`, `mirror.go`, `producer.go` | `03b19f3a43`: added shared `writeAtomicFile` (private temp file + `Chmod` + `Close` + `os.Rename`) and `TestWriteAtomicFilePublishesCleanlyAndPreservesTargetOnFailure` |
| 2 | ISSUE | Missing discovery entry in `ai/INDEX.md` for command failure declarations | `ai/INDEX.md` | `03b19f3a43`: added `command failures, RegisterFailures, CommandFailureDecl, failureRegistry, command-failures` row |

### Run 2
- Automated pre-checks: `./le test weakened check base 1b925f44cc~1` clean (19 changed test files examined); `./le repo check` 0 issues in touched files (10 unrelated pre-existing issues); `./le spec design check spec plan/release/fixes/spec-command-failure-declarations.md` `ready to present`; `./le doc check all` 0 anchor/rule/contract issues in touched files.
- Independent review of commits `1b925f44cc`, `4e8efe2960`, and `03b19f3a43` across all 49 code files and 7 doc/rule/index files: wiring verified, security bounds/escaping/atomic publication verified, style pass clean (no peer-reachable `panic`, all loops bounded, exact-path non-inheritance verified).
- **Verdict: 0 BLOCKER, 0 ISSUE, 0 NOTE (CLEAN).**

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/command/failure.go` | Yes | `-rw-r--r--@ 1 thomas staff 8850 4 Dec 00:49 internal/component/command/failure.go` |
| `internal/component/command/failure_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 7607 4 Dec 00:48 internal/component/command/failure_test.go` |
| `internal/core/ipc/yang/command_failures_schema_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 3503 4 Dec 00:42 internal/core/ipc/yang/command_failures_schema_test.go` |
| `internal/le/doc/yangcontract/command_failures.go` | Yes | `-rw-r--r--@ 1 thomas staff 34525 4 Dec 01:35 internal/le/doc/yangcontract/command_failures.go` |
| `internal/test/fixture/plugin_fixture_command_failures.go` | Yes | `-rw-r--r--@ 1 thomas staff 2890 4 Dec 01:07 internal/test/fixture/plugin_fixture_command_failures.go` |
| `internal/test/fixture/register_command_failures_declared.go` | Yes | `-rw-r--r--@ 1 thomas staff 426 4 Dec 01:04 internal/test/fixture/register_command_failures_declared.go` |
| `test/plugin/command-failure-declarations.ci` | Yes | `-rw-r--r--@ 1 thomas staff 5568 4 Dec 01:04 test/plugin/command-failure-declarations.ci` |
| `website/changes/fragments/command-failure-declarations.md` | Yes | Written for Commit A (topic `CLI`, six fixed headings) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Visible command failures stored once and rendered across daemon help, offline `--help`, `ze help command`, `./le cli list`, `./le cli catalog`, `./le doc yang-contract`, and `./le site`; undeclared commands unchanged | `git grep`: `pkg/plugin/rpc/types_test.go:649`, `internal/component/command/failure_test.go:25`, `declared_test.go:283`, `internal/component/plugin/server/startup_test.go:1709`, `internal/core/helpfmt/helpfmt_test.go:375`, `cmd/ze/command_help_page_test.go:158`, `internal/plugins/help/help_command_test.go:531`, `internal/le/cli/catalog/render_test.go:356`, `internal/le/cli/list/commandlist_test.go:354`, `internal/le/doc/yangcontract/command_surfaces_test.go:3543`, `internal/le/site/catalogfields_test.go:285`; verified in `1b925f44cc`, `4e8efe2960`, `03b19f3a43` and `test/plugin/command-failure-declarations.ci` |
| AC-2 | Hidden command failures readable from registry and rendered in dedicated `## Hidden commands` catalog / CLI Reference section (C-1a) while staying hidden from `ze help command` and completion | `git grep`: `internal/le/cli/catalog/render.go:245` (`renderHiddenFailures`), `internal/le/site/catalogfields_test.go:500` (`TestCLIReferenceHiddenCommandFailuresSection`), `catalogfields_test.go:600` (`TestPublishHiddenCommandFailuresWritesNamedArtifact`), `internal/plugins/help/help_command_test.go:531`, `test/plugin/command-failure-declarations.ci` seq 4, 6, 7 |
| AC-3 | Exact-path lookup only; child commands never inherit parent failures | `internal/component/command/failure.go:166` (`failureRegistry.get(name)`), `declared.go:469` (`failureRegistry.get(path)`), `declared.go:498` (`normalizeCommand(decl.Name) != name`), `failure_test.go:25`, `declared_test.go:283`, `test/plugin/command-failure-declarations.ci` seq 5 (`reject=stdout:contains="failures"`) |
| AC-4 | Stage 1 check `command-failures` enforces bounds, control-char ban, required fields, uniqueness, rollback, and stop/restart cleanup | `internal/component/plugin/server/stage1_checks.go:318` (`command-failures`), `startup.go:1064` (`registerPluginFailures` + rollback), `restart.go:447` (`command.UnregisterPluginFailures`), `startup_test.go:1461` (`TestValidateFailureDeclsBoundsAndControlChars`), `startup_test.go:1709`, `internal/component/plugin/all/all_test.go:530` (`TestEveryDeclaredFailureIsOneStage1Accepts`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Forked external plugin Stage 1 `CommandDecl.Failures` (`plugin/command-failures-declared`) -> `ze start` -> `ze cli -c` `show command help` / `show command complete` / `show command list` | `test/plugin/command-failure-declarations.ci` | Yes — read file lines 1–111: starts external fixture over real Stage 1 JSON-RPC, asserts exact `"failures"` JSON on visible (seq 3) and hidden (seq 4) commands, asserts `"failures"` omitted on undeclared child (seq 5), asserts hidden command omitted from completion (seq 6) and marked `"hidden": true` in `show command list` (seq 7); passed 80/80 under stress-repro in `4e8efe2960` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | No prior failure-declaration field or registry existed across `pkg/plugin/rpc/types.go`, `internal/component/command/`, `internal/plugins/help/`, and `internal/le/cli/catalog/`; `failureRegistry` was added cleanly as the sixth registry in `internal/component/command/failure.go` |
| A-2 | confirmed | `internal/le/plugin/declarations/plugindeclarations.go` (`entryFields`) and `internal/component/plugin/registry/registration_clone.go` (`deepCopyInto`) both handled `CommandDecl.Failures` generically without edits, verified by `TestDeclaredForCommandMergesFailuresWithoutInheritance` and `TestEveryDeclaredFailureIsOneStage1Accepts` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| API / RPC (`docs/architecture/api/commands.md`) | Updated in `4e8efe2960` with sixth registry `RegisterFailures`, exact-path `commandRegistry[T].get`, `"failures"` on `BuildCommandHelp` and `ze help command --json`, and verified source anchors | Yes (`./le doc check all`: 0 anchor errors in touched docs) |
| Plugin SDK & protocol (`docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, `ai/rules/plugins.md`) | Updated in `4e8efe2960` with `CommandFailureDecl`, `CommandDecl.Failures`, `list failures` in `ze-plugin-engine.yang`, `validateFailureDecls` (`command-failures`), bounds, and source anchors | Yes (`./le doc check all`: 0 anchor errors, 35/35 rules fresh and round-trip identical) |
| Discovery index (`ai/INDEX.md`) | Updated in `03b19f3a43` with `command failures, RegisterFailures, CommandFailureDecl, failureRegistry, command-failures` row | Yes |
| Non-applicable categories (feature list, CLI grammar, config syntax, wire BGP/RFC) | `git show --stat 1b925f44cc 4e8efe2960 03b19f3a43`: no `features/*.md`, no new CLI command/flag, no operator config YANG, no wire protocol; `./le doc check all` reports 597/597 commands validated, 0 usage-contract disagreements | Yes |

## Core Insight

Unlike the five existing per-command registries (shape, columns, address fields, pipe filters, aliases) which inherit along the longest matching path prefix, failure declarations must resolve by **exact normalized command path** (`commandRegistry[T].get`) because error returns belong to one command's handler alone; and because `internal/le/site/catalogfields_test.go` AST-inspects `ze help command --json` (`commandEntry`) while `internal/le/doc/yangcontract` strictly decodes it, any additive command-catalog field naturally enforces end-to-end parity across help, Markdown catalog, website HTML/Markdown mirrors, and `llms.txt` in a single change.
