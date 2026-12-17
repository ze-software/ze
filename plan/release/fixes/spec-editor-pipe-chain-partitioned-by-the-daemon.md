# Spec: editor-pipe-chain-partitioned-by-the-daemon

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | cli |
| Priority | P2 |
| Subsystem | config-cli |
| Release reason | An operator typing an operational command in `ze config edit` cannot use a pipe operation or pipe alias that a plugin declares at Stage 1: `show rib \| best`, the other `show rib` views and its `\| limit` keys are refused there, while `ze cli -c` and the daemon-hosted TUI accept them. The owner's rule is that every operator command reaches every command surface with the same output (`ai/META-DECISIONS-SITUATIONAL.md`, "CLI, config, and daemon surfaces"). |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-17 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

`ze config edit` runs in the operator's own process and reaches the daemon
over SSH. Its model reads an operational line's pipe chain in that client
process, against the pipe registries the client filled from `init()`. A
plugin's pipe operations and pipe aliases are declared at Stage 1 and live in
the daemon's registries alone, so the editor does not know them. The editor
refuses the line before it sends anything, or, for a chain the client can
partition, sends the command without the operations it does not know.

The goal: an operational line typed in the editor is partitioned by the
daemon, which holds every declaration, and the editor prints what `ze cli -c`
prints for the same line, rendered at the editor's width.

## Source and Evidence

Read at the producer on 2026-12-17, not run. The spec that found it is
`spec-show-rib-3-sysrib`.

- `Model.executeOperationalCommand` (`internal/component/cli/model_mode.go`):
  the editor's model is built with `FilesystemAuthorityOperatorLocal`
  (`internal/component/config/cli/cmd_edit.go`), so it builds its formatter
  with `command.ProcessPipesDefaultFormatLocalWithOptions` and no
  `RenderOptions.Resolve`. A non-empty pipe error is answered as
  `pipe error: ...` and the executor is never called.
- That formatter reaches `partitionPipeChain`
  (`prepareCanonicalDocumentPipes`, `internal/component/command/render_counted_document.go`),
  which looks the command's operation set up in `pipeFilterRegistry`
  (`partitionPipeChainWords`, `internal/component/command/pipe_partition.go`), the
  registry of the process it runs in.
- `sysrib` declares the `show rib` operations (`showRIBPipeDecls`: `limit`,
  `best`, `hidden`, `ecmp`, `totals`, `histogram`) only in
  `registry.Registration.Pipes` and `sdk.Registration.Pipes`
  (`internal/component/sysrib/register.go`). They reach `pipeFilterRegistry`
  only through `registerPluginPipes`, which calls
  `command.RegisterPluginPipeFilters` at Stage 1 in the daemon
  (`internal/component/plugin/server/startup.go`). No `init()` registers them.
- So in the editor process `show rib` holds no operation set. `best` is no
  generic operator, so the partition refuses it (`unknownOperatorError`,
  `undeclaredOperationRefusal`): "unknown pipe operator: best", why "show rib
  declares no pipe operation named best, and no generic pipe operation has
  that name".
- The executor has the same root. `sshCommandExecutor`
  (`internal/component/config/cli/cmd_edit.go`) reads the line with
  `command.ReadDispatchLine`, which resolves against the same local registry,
  and sends `DispatchLine.DeclaredLine`. With no declared set that line is the
  bare command, so a model that let the chain through would receive the
  unnarrowed answer and apply the operations itself.
- The trace handed in named the executor as the place of the refusal. It is
  the model's formatter, which runs first; `ReadDispatchLine` carries an
  unknown operation in the residual chain and refuses nothing.
- The alias half of the same gap is recorded: `docs/architecture/api/commands.md`,
  "Where an alias resolves, and where it does not", whose `ze config edit` row
  answers No, and the `unwired-feature.md` row of 2026-08-21. The functional-test
  engine steps had the operation half and now send the typed line and let the
  daemon partition (`pipedEngineDispatch`, `internal/test/cli/cmd_engine_steps.go`).
- The editor is the one remaining client-process model with a daemon behind it:
  `ze cli` with no command argument opens a pty to the daemon-hosted model
  (`sshclient.RunInteractive`), and `ze start --cli` runs in the daemon process.
- Not checked: whether a default-selector word (`show rib static`) is judged
  in the editor as in the daemon, since `show rib`'s selector choices are Stage 1
  command declarations too. The design phase reads it.

The design is not chosen.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/api/commands.md` - Command Dispatch, the paragraph on a renderer in another process, "The rendering key", and "Where an alias resolves, and where it does not"
  → Decision: the 2026-11-30 row, a pipe operation a command declares is handled by the engine for every caller
  → Constraint: a reader that holds no dispatcher resolves only what its own process recorded, so a client partition cannot know a Stage 1 declaration
- [ ] `docs/architecture/cli/output-and-pipes.md` - the pipe pipeline model the editor renders
  → Constraint: the residual chain is applied once, by exactly one side
- [ ] `ai/doors/system.md` - one command registry behind every interface; a plugin can run in another process
  → Constraint: the fix reads the daemon's registries through the dispatcher, never a client copy of them

**Key insights:**
- The refusal is produced by the editor model's formatter, before the executor runs.
- Every client-side reader of the chain (formatter, `ReadDispatchLine`, `DeclaredLine`) answers from the client's registries, so all of them move or go.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/cli/model_mode.go` - `executeOperationalCommand` builds the formatter in the client and refuses a pipe error before calling the executor
- [ ] `internal/component/config/cli/cmd_edit.go` - `sshCommandExecutor` sends `DeclaredLine` with `| raw`
- [ ] `internal/component/command/render_counted_document.go` - `prepareCanonicalDocumentPipes` partitions with `partitionPipeChain`
- [ ] `internal/component/command/pipe_partition.go` - `partitionPipeChainWords` looks the set up in this process's `pipeFilterRegistry`
- [ ] `internal/component/command/dispatch_line.go` - `DeclaredLine` writes only the operations this process knows the command declares
- [ ] `internal/component/sysrib/register.go` - `show rib`'s operations live in the registration's `Pipes` only
- [ ] `internal/component/plugin/server/startup.go` - `registerPluginPipes` writes them into the registry at Stage 1, in the daemon
- [ ] `internal/test/cli/cmd_engine_steps.go` - `pipedEngineDispatch` sends the typed line and lets the daemon partition

**Behavior to preserve:**
- The editor renders the answer itself, at its width and in the session's `cli format`.
- `| save` writes the operator's own file in the client process.
- A line the daemon refuses shows the daemon's problem, why and fix.

**Behavior to change:**
- The client stops partitioning the chain against its own registries; the daemon's partition decides what runs in the handler and what is left to render.

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An operational line typed in `ze config edit`, the model's operational route.

### Transformation Path
1. Today: the model partitions the chain in the client and refuses an operation the client does not know; the executor sends the command with the operations the client knows the command declares, plus `| raw`; the daemon answers data; the model applies the residual chain.
2. After: the line reaches the daemon whole; the daemon partitions it against every declaration it holds, runs the declared operations in the handler and the residual operations up to the presentation part; the client applies only what it can apply without the daemon's registries.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Editor client to daemon | SSH exec channel, the command line and the session environment | No |

### Changed-Wire Census

**Search evidence:** to be filled at design: the SSH exec command line the editor sends and the session environment keys `parseSessionRequest` reads.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| SSH exec line of an editor operational command | writer | `sshCommandExecutor`, `internal/component/config/cli/cmd_edit.go` | sends `DeclaredLine` with `\| raw` today | changes at design |

### Integration Points
- `Model.executeOperationalCommand` - stops building a partition of its own before the executor runs.
- The SSH exec route of the daemon - partitions the editor's line with the dispatcher's resolver and registries.

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `show rib \| best` typed in `ze config edit` against a running daemon | → | the editor's operational route and the daemon's partition | `test/plugin/config-edit-stage1-pipe-operation.ci` (planned) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestEditorOperationalLineReachesDaemonWhole` (planned, `internal/component/config/cli`) | The executor puts the typed chain on the channel, a Stage 1 operation included | planned |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `config-edit-stage1-pipe-operation` | `test/plugin/*.ci` | The operator types `show rib \| best` in the editor and reads the selected rows | planned |

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The rendering key `ZE_CLI_RENDER=client` | `docs/architecture/api/commands.md`, "The rendering key"; `sshclient.StreamPresentedCommand`, `command.PresentStreamSuffix` | A client in another process states that it presents a stream: the daemon applies every operation before the presentation suffix, and the client applies the suffix from the catalog alone, so it never refuses an operation it has not heard of. Honoured on the exec stream route only | Candidate to extend to the one-shot exec route the editor uses |
| `plugin.CallerIdentity.RendersResidualChain` | `docs/architecture/api/commands.md`, Command Dispatch | An in-daemon renderer states that it applies the residual chain | Does not cross a process, so it does not reach the editor |
| `DispatchLine.DeclaredLine` | `internal/component/command/dispatch_line.go` | The line a renderer in another process sends: the command and the operations its own process knows the command declares | Replaced by whichever design lands, and deleted with its paragraph if nothing else sends it |
| The daemon formatters' resolver | `command.RenderOptions.Resolve`, `Dispatcher.LineResolver` | A formatter in the daemon reads the line as the dispatcher does | The partition this spec moves to the daemon already reads this way |
| `operationsIncludingPlugins` | `internal/component/command/declared.go` | Reads the `Pipes` of the plugins compiled into a process with no daemon | Knows the in-tree plugins only, never an external plugin's Stage 1 declaration, so it cannot fix this alone |
| Engine-step dispatch | `pipedEngineDispatch`, `internal/test/cli/cmd_engine_steps.go` | Sends the typed line and lets the daemon partition | The precedent for the same fix in another client |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `show rib \| best` typed in `ze config edit`, daemon running | The editor prints the selected rows `ze cli -c "show rib \| best"` prints, rendered at the editor's width | None |
| AC-2 | Each other operation and `\| limit` key `show rib` declares at Stage 1 (`hidden`, `ecmp`, `totals`, `histogram`, `\| limit protocol static`), typed in the editor | Each answers what `ze cli -c` answers for the same line | None |
| AC-3 | A pipe alias a plugin declares at Stage 1, typed in the editor | Expands and answers as on `ze cli -c` (the 2026-08-21 alias row) | None |
| AC-4 | A generic presentation operation in the editor (`\| json`, `\| table`, `\| count`, `\| save <file>`) | Applies as today; `\| save` writes the operator's own file from the client | `\| save` stays client-side, because the daemon never writes a caller's file |
| AC-5 | An operation that neither the command nor the generic catalog declares, typed in the editor | Refused with the daemon's refusal: problem, why and the `show command help` fix | None |
| AC-6 | A functional test drives the editor through a real daemon whose plugin declares an operation only at Stage 1 | The test reads the narrowed answer, and goes red against the client-side partition | None |

## Subsystems changed

- `internal/component/cli` - the editor model's operational route stops partitioning the chain against its own registries.
- `internal/component/config/cli` - the editor's SSH executor sends the line for the daemon to partition.
- `internal/component/command` - the partition and presentation-suffix readers a client and the daemon share.
- `internal/component/ssh` - the exec channel honours the client's rendering statement on a one-shot command, if that design is chosen.

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- the functional test of the Wiring Test table, red against today's client-side partition
2. **Phase: design** -- choose between the daemon partitioning the editor's line (the rendering key extended to one-shot exec) and the daemon shipping its declarations to the client, then fill this spec's design sections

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
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test (N-A when Scope is tooling or docs, which delete that section)
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied: lint fixed rather than disabled, the focused check for the changed behavior run once with its OUTPUT PASTED, and any red named with the one-line reason it is scaffolding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### Verification
- [ ] `./le test unit` over the groups of `internal/component/config/cli`, `internal/component/cli`, `internal/component/command` and `internal/component/ssh`
- [ ] `./le test functional plugin` for `config-edit-stage1-pipe-operation`, and `./le test functional editor` for the editor suite

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `unwired-feature.md` | 2026-12-17 | `ze config edit`: a plugin's Stage 1 pipe operations refused (`show rib \| best`) |
| `unwired-feature.md` | 2026-08-21 | a plugin's Stage 1 pipe alias unreachable from a client-process model, now `ze config edit` |
