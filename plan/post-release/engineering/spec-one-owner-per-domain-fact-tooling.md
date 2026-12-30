# Spec: one-owner-per-domain-fact-tooling

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | tooling |
| Priority | P3 |
| Subsystem | daemon |
| Release reason | Post-release engineering: a static check that refuses a new copy of an owned fact, and the registration, completion and test-binding copies that no operator meets as a wrong answer. Filed under `plan/post-release/` by the release-scope rule (`ai/META-DECISIONS.md`, Goal and scope: tooling is post-release); it may still be implemented before the release |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Split on 2026-12-07 (4f7ffdb161) from the umbrella spec `one-owner-per-domain-fact`, whose root cause is that a domain fact has no single owner, so every path writes its own copy and a correction lands on one copy only. The release fixes moved to `plan/release/fixes/spec-one-owner-per-domain-fact-1-bgp.md` and `plan/release/fixes/spec-one-owner-per-domain-fact-2-non-bgp.md`. This spec owns the tooling half: umbrella AC-1 and the tooling rows.

**Goal.** A static check refuses a new copy of an owned fact, naming the owner to call; and the registration, completion and command-list copies below are reduced to one declaration each.

**Items** (their evidence is under Current Behavior):

1. Fact-owner analyzer (umbrella AC-1): a go/analysis pass, wired into the lint the commit path runs, refuses the owned shapes: `PeerASN == LocalASN` outside `filterapi.InternalSession`, `attribute.LocalPref(100)` and the other LOCAL_PREF literals, a procfs sysctl write outside `internal/core/sysctl`, and an `env.MustRegister` of a key in a package its reader does not import. Its report on today's tree is the work list for the two release children, so the analyzer lands after or with their fixes, never by weakening a shape to pass. The analyzer also refuses the govpp channel shape, `conn.NewAPIChannel` outside `internal/component/vpp`. Until it exists, `TestEveryVPPChannelHasReplyDeadline` (`internal/component/vpp/conn_test.go`) refuses that shape.
2. Env registrations beside their reader: `ze.plugin.hub.*` and `ze.plugin.ca.pem` are registered in `pkg/plugin/sdk` and read by `internal/component/plugin/cli` `connFromEnv`, which does not import the SDK; `ze.config.dir` was registered in two files.
3. Completion root verbs: the shell completion generators (`internal/plugins/completion`) hand-write arms for bgp, config, cli, schema, exabgp, signal, completion and plugin beside the registry's free-text `Subs` hint; the fix is a typed per-root verb declaration with per-verb summaries on `registry.Meta`, then the arms are deleted.
4. `system command list` has two producers: a plugin is answered from the registry copy the engine pushed at stage 4 (`share-registry`), an operator's client from `commandRows`, so a fixture asserting on it binds the wrong one. The fix serves both from one builder, or names them differently so a test cannot mistake one for the other.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` and the doors `./le spec design documents` derives once Subsystems changed is declared
- [ ] `docs/architecture/config/environment.md` - env registration rule
- [ ] `docs/contributing/go-conventions.md` - where the fact-owner check is documented
- [ ] `ai/rules/principles.md` - "Every fact MUST be declared once"

## Current Behavior (MANDATORY)

**Source files read (2026-12-07, at the working tree over `ba94733247`):**
- [ ] `pkg/plugin/sdk/sdk.go` - registers `ze.plugin.name`, `ze.plugin.hub.host`, `ze.plugin.hub.port`, `ze.plugin.hub.token` and `ze.plugin.ca.pem`; stage 4 serves `ze-plugin-callback:share-registry`, the registry copy a plugin answers `system command list` from
- [ ] `internal/component/plugin/cli/cli.go` - `connFromEnv` reads all five keys through `env.Get` with no import of the SDK, so a binary linking it without the SDK aborts in `env.mustBeRegistered` (journal 2026-09-04; the shipped binaries link both). The row's second reader, `internal/core/rib/locrib`, no longer names these keys
- [ ] `internal/core/paths/paths.go` - the one `env.MustRegister` of `ze.config.dir` found at HEAD; the 2026-04-18 row's second registration was not found, so the design confirms it is gone and closes the row with that evidence
- [ ] `internal/component/plugin/server/system.go` - `commandRows` builds the client's answer from the dispatcher's builtins and `Registry().All()`
- No fact-owner analyzer exists: there is no `internal/le/lint/` directory
- The completion generators' hand-written root verb arms (journal `plugin-list-hardcoded.md` 2026-10-28) are not re-read here

**Behavior to preserve:** every registration, completion and command-list answer an operator sees today.

**Behavior to change:** each fact is declared once, and a new copy of an owned shape is refused at commit.

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A commit carrying Go (the analyzer); `ze` shell completion; `system command list` from a plugin and from a client.

### Transformation Path
1. The analyzer finds the shapes each owner declares it owns and refuses them anywhere else.
2. Each registration lives beside the reader it serves; completion and the command list read the one registry declaration.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine and plugin | `system command list` answered from one builder | No |

### Integration Points
- The commit path's lint, `env.MustRegister`, `registry.Meta`, `commandRows`.

## Risks & Assumptions

| ID | Item | Mitigation |
|----|------|------------|
| A-2 | A go/analysis pass can express each owned shape without matching text | prototype the analyzer on `PeerASN == LocalASN` and `LocalPref(100)` first |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A commit adding an owned-shape copy | → | fact-owner analyzer | `TestFactOwnerAnalyzerRefusesCopies` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | A new open-coded copy of an owned shape (reproduced: `PeerASN == LocalASN`, `attribute.LocalPref(100)`, a procfs sysctl write outside `internal/core/sysctl`, an `env.MustRegister` of a key in a package its reader does not import, `conn.NewAPIChannel` outside `internal/component/vpp`) (umbrella AC-1) | The static check refuses it, naming the owner to call |
| AC-2 | A binary that links `connFromEnv` without the SDK; `ze.config.dir` | Each key is registered once, beside a package every reader imports; no abort |
| AC-3 | A new root verb registered by a plugin | Shell completion offers it with its summary, with no edit to the generators |
| AC-4 | `system command list` asked by a plugin and by a client | One builder answers both, or the two are named apart; a fixture can no longer bind the plugin-visible copy while claiming the operator's answer |
| AC-5 | Each owned row's representative reproduction | No longer reproduces; the row is closed with its test name |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates |
|------|------|-----------|
| `TestFactOwnerAnalyzerRefusesCopies` | `internal/le/lint/factowner/analyzer_test.go` | AC-1, one testdata case per owned shape |

### Functional Tests
| Test | Validates |
|------|-----------|
| named at design | AC-3, AC-4 |

## Subsystems changed

Declared when this spec moves to `design`, one bullet per narrowest directory; the doors and design pages it owes are derived from that list then.

### Documentation Update Checklist (BLOCKING)
- [ ] `docs/architecture/config/environment.md` - registration beside the reader
- [ ] `docs/contributing/go-conventions.md` - the fact-owner check

## Implementation Steps

1. Analyzer with the AC-1 shapes, red on today's tree; its report is the work list of the two release children.
2. Env registrations, completion root verbs, command list: one commit each (AC-2 to AC-4).
3. The analyzer goes green on the tree once the release children have landed their fixes; re-run every owned row's reproduction (AC-5).

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `env-var-double-registration.md` | 2026-04-18 | `ze.config.dir` registered in two files |
| `env-var-double-registration.md` | 2026-09-04 | `ze.plugin.hub.*`, `ze.plugin.ca.pem` registered in the SDK, read elsewhere |
| `green-that-could-not-have-been-red.md` | 2026-09-03 | `system command list` has two producers; a plugin reads the stage-4 copy |
| `plugin-list-hardcoded.md` | 2026-10-28 | completion generators hand-write root verb arms beside `Subs` |

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-5 demonstrated; AC-1 refuses a reproduced copy of each owned shape
- [ ] Targeted tests pass: `./le test unit` over the changed packages, and the functional tests named at design

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
