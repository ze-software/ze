# Spec: api-config-session-commit-conflicts

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | config |
| Priority | P1 |
| Subsystem | api-web |
| Release reason | REST, gRPC, and gNMI config sessions are shipped configuration surfaces. Today an API config session stages and commits its full candidate snapshot without checking whether another CLI or API session committed after it opened, allowing a stale session to silently overwrite concurrent operator changes. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-14 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

A skeleton note, not a design: no design decision is made here.

Ze's interactive CLI editor already implements multi-user transactional config-session conflict detection and merging (`Editor.CommitSession` / `Editor.CommitSessionCandidate` in `internal/component/cli/editor_commands.go`). By contrast, `ConfigSessionManager.Commit` (`internal/component/api/config_session.go`) backs REST (`/api/v1/config/sessions`), gRPC (`ZeConfigService`), and gNMI config edits by calling `editor.StageCandidate` directly on an editor with no active multi-user session (`Editor.StageCandidate` explicitly refuses calls when `e.session != nil`).

Because `ConfigSessionManager.Commit` writes the session's `WorkingContent()` without verifying that the committed running configuration still matches the base snapshot the session opened on, two concurrent editors (for example an operator in SSH CLI and an automation script over REST, gRPC, or gNMI) can silently overwrite each other's committed changes.

The goal of this work is to bring API config sessions (REST, gRPC, and gNMI) onto conflict-aware commit semantics matching Ze's existing config-session contract, so stale or conflicting commits are either safely merged or refused with an actionable operator error naming the conflict and how to resolve it.

### Open questions (for the design phase, not answered here)

| # | Question |
|---|----------|
| Q-1 | Should `ConfigSessionManager` adopt the existing `internal/component/cli` session lifecycle (`CommitSessionCandidate` and shared `contract` conflict types) directly, or enforce optimistic concurrency via an explicit base-generation / `If-Match` check on top of it, or both? |
| Q-2 | When a non-overlapping concurrent commit lands while an API config session is open, should `Commit` auto-merge non-conflicting paths (like the CLI session path) or fail with a structured conflict response requiring the caller to refresh? |
| Q-3 | How should REST (HTTP 409 Conflict + error body), gRPC (status code + details), and gNMI surface a commit conflict, and should the response include the current committed generation token? |
| Q-4 | How do confirmed-commit windows (`confirm.WriteOutside`) and forced commits interact with API session conflict detection? |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - single schema, config transaction protocol, and operator error rules
  → Constraint: `ConfigProvider` is the single authority for config transactions across CLI, REST, gRPC, gNMI, and Web.
- [ ] `docs/architecture/api/architecture.md` - shared `APIEngine` and config session architecture across REST and gRPC
- [ ] `docs/architecture/config/yang-config-design.md` - YANG tree editing, validation, session adoption, and candidate commit pipeline
- [ ] `internal/component/api/README.md` - API engine and transport boundaries
- [ ] `internal/component/cli/README.md` - `Editor`, `contract`, and multi-user session commit contract

**Key insights:**
- Skeleton: the research and design phases fill this section.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/api/config_session.go` - `ConfigSessionManager.Commit` validates `OriginalContent()` vs. `WorkingContent()` and calls `commitSession`, which invokes `editor.StageCandidate` and `onCommit` with no check that the running configuration still matches the session's starting base.
- [ ] `internal/component/cli/editor_commands.go` - `Editor.StageCandidate` refuses when `e.session != nil` and writes `e.stampedWorkingContent()` directly; multi-user session conflict handling lives in `CommitSession` / `CommitSessionCandidate` instead.

**Behavior to preserve:**
- Per-user session isolation (`ErrSessionForbidden` when another user accesses a session), idle session reaping, confirmed-commit window gating (`confirm.WriteOutside`), validation hook refusal, and rollback on failed runtime reload.

**Behavior to change:**
- Skeleton: research and design will specify how API config sessions detect and report concurrent commit conflicts across CLI, REST, gRPC, and gNMI.

## Existing Mechanisms (MANDATORY)

Named for the design phase; what this spec does with each is for that phase to decide.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| API config session manager | `internal/component/api/config_session.go` (`ConfigSessionManager`) | Creates per-user `ConfigSession` instances backed by `ConfigEditorFactory`, tracks idle timeouts, runs validation and `confirm.WriteOutside`, and commits via `StageCandidate` | extends: adds conflict/generation checking or session-backed commit semantics |
| CLI multi-user config session commit | `internal/component/cli/editor_commands.go` (`CommitSession`, `CommitSessionCandidate`) and `internal/component/cli/contract` | Provides editor-neutral commit, conflict, and session lifecycle types shared across interactive editors | extends: design phase decides whether API sessions share this session commit path directly |
| Confirmed-commit guard | `internal/component/config/confirm` (`WriteOutside`) | Serializes commits against active confirmed-commit rollback windows | preserves: conflict detection must hold inside the same serialization boundary |

## Design documents

Filled at design from `./le spec design documents spec plan/release/fixes/spec-api-config-session-commit-conflicts.md`.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | system door | "Config is YANG-modeled, and `ConfigProvider` is its single authority" | agrees | Skeleton adds no code; design will keep config conflict checks aligned with the single config authority across CLI, REST, gRPC, and gNMI. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- REST (`/api/v1/config/sessions`), gRPC (`ZeConfigService`), and gNMI config mutations entering `ConfigSessionManager`.

### Transformation Path
1. [Filled at design: session open captures base generation / session identity]
2. [Filled at design: commit verifies base generation or merges via session commit contract before promotion]

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| REST / gRPC / gNMI ↔ `ConfigSessionManager` | Typed Go calls in `internal/component/api` | No |
| `ConfigSessionManager` ↔ Config storage / daemon reload | `ConfigEditor` + `ConfigCommitHook` | No |

### Changed-Wire Census

**Search evidence:** [Filled at design]

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| [Filled at design] | [role] | [source site] | [search finding] | [disposition] |

### Integration Points
- `internal/component/api` (`ConfigSessionManager`) - session creation and commit conflict checks
- `internal/component/api/rest` - HTTP status and error mapping for conflicts
- `internal/component/api/grpc` - gRPC status and error mapping for conflicts

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | |
| No unintended coupling (components stay isolated) | No | |
| No duplicated functionality (extends existing, does not recreate) | No | |
| Zero-copy preserved where applicable (refs, not copies) | No | |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | All API config writers (REST, gRPC, gNMI) commit through `ConfigSessionManager` | `internal/component/api/config_session.go`, `internal/component/gnmi/set_test.go` | A transport bypassing `ConfigSessionManager` would remain unprotected | Search every caller of `StageCandidate` and `Save` at design | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Rejecting non-overlapping concurrent edits could break automated workflows that expect independent branches to merge | Automation retries or user complaints under concurrent edits | Resolve Q-1 and Q-2 at design before implementation |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Concurrent CLI/API commits could either silently overwrite each other or reject valid commits |
| How is it reverted? | Single-commit revert in `internal/component/api` and its transport adapters |
| Who else touches this path? | CLI config editor, REST server, gRPC server, gNMI Set handler, confirmed-commit window |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| [REST / gRPC / gNMI commit endpoint] | → | [conflict-checked session commit in `ConfigSessionManager`] | [filled at design] |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | [Filled at design: two overlapping config sessions commit conflicting edits across CLI/REST/gRPC/gNMI] | [Second commit is refused with a conflict error and actionable fix, preserving the first commit] | [Filled at design] |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | [Filled at design: operator and automation edit config concurrently and receive clear conflict handling instead of silent overwrite] | [Filled at design] | [Filled at design] |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestConfigSessionConcurrentCommitConflict` | [Filled at design] | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| [Filled at design, or N/A] | | | | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `api-config-session-conflict` | `test/api/*.ci` | [Filled at design] | |

## Subsystems changed
- `internal/component/api` - conflict-aware commit handling in `ConfigSessionManager` and transport error mapping (`rest`, `grpc`)

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | | [Filled at design] |
| YANG validation constraints | | [Filled at design] |
| YANG custom validators | | [Filled at design] |
| CLI commands/flags | | [Filled at design] |
| CLI grammar (keyword before value) | | [Filled at design] |
| Editor autocomplete | | [Filled at design] |
| Functional test for new RPC/API | | [Filled at design] |
| Pipe completeness | | [Filled at design] |
| Env var registration | | [Filled at design] |
| Doctor check for runtime dependencies | | [Filled at design] |
| Doctor code per problem class | | [Filled at design] |
| Prometheus counters/metrics | | [Filled at design] |
| BGP family surface (new SAFI / capability / attribute) | N-A | Config session commit handling touches no BGP family |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|----------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | | [Filled at design] |
| 2 | Config syntax changed? | | [Filled at design] |
| 3 | CLI command added/changed? | | [Filled at design] |
| 4 | API/RPC added/changed? | | [Filled at design] |
| 5 | Plugin added/changed? | | [Filled at design] |
| 6 | Has a user guide page? | | [Filled at design] |
| 7 | Wire format changed? | | [Filled at design] |
| 8 | Plugin SDK/protocol changed? | | [Filled at design] |
| 9 | RFC behavior implemented, changed, or newly proven? | | [Filled at design] |
| 10 | Test infrastructure changed? | | [Filled at design] |
| 11 | Affects daemon comparison? | | [Filled at design] |
| 12 | Internal architecture changed? | | [Filled at design] |
| 13 | Route metadata keys added/changed? | | [Filled at design] |
| 14 | Prometheus counters added/changed? | | [Filled at design] |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | | [Filled at design] |
| 16 | Any changed source file referenced by existing doc source anchors? | | [Filled at design via `./le spec citation anchors`] |
| 17 | Existing docs show config/CLI/API examples for this area? | | [Filled at design] |

## Design presentation

### What changes

Nothing yet: this skeleton records the defect and open design questions. The design phase writes this section.

### Before and after

None yet: no design has been made.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| None yet | No design has been made |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Open questions Q-1 to Q-4 in Task | Framed with options and a recommendation at design | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- [filled at design]

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | [Filled at design] |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| [Filled at design] | [Filled at design] |

### Security Review Checklist
| Check | What to look for |
|-------|------------------|
| Cross-user isolation | Conflict responses must not leak another user's private candidate or masked secrets |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|

## Known Limitations
- Skeleton: scope boundaries will be recorded at design.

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
- [ ] Targeted tests pass, run in the main checkout by the main thread
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/fixes/spec-api-config-session-commit-conflicts.md` only
