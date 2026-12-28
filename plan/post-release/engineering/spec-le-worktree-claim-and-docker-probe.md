# Spec: le-worktree-claim-and-docker-probe

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | tooling |
| Priority | P3 |
| Subsystem | evidence |
| Release reason | A post-release tooling defect spec split from `spec-container-7-followup` (F-7). Neither defect affects shipped `ze` behavior; both affect developer `le` tooling. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-20 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Two `le` tooling defects were recorded in `git show 256f2babb4:plan/handover/42-container-support-implementation.md` ("Owed housekeeping") during container implementation and carried as F-7 in `spec-container-7-followup` before being split here:

| # | Defect | Where observed today | Expected behavior |
|---|--------|----------------------|-------------------|
| D-1 | `writeSpecStatus` reads claim state only from `ctx.root` instead of resolving the target checkout via `gatedCheckout` | `internal/le/hookruntime/writeedit.go` (`writeSpecStatus`) calls `specClaim(ctx, id)` and `readClaimedSpec(ctx.root, spec)` without calling `gatedCheckout(ctx, absolutePath(ctx))`, whereas sibling hook checks (`writeDesignEvidence`, `writeStyleGuideRead`, `writeSpecDoorsRead`, `writeSpecMechanisms`, `writeSpecWIP`, `writeSpecReady`) resolve `gatedCheckout` | Editing a Go file inside a checkout or worktree evaluates claim state and reads the claimed spec from the checkout the edited file lies in, matching sibling hook checks |
| D-2 | `dockerStoreHostPath` silently falls through to `/var/lib/docker` when a single 15 s `docker info` probe times out | `internal/appliance/kernelbuilder/space.go` (`dockerStoreHostPath`, `dockerRootDir`) runs one `docker info --format {{.DockerRootDir}}` call with `hostProbeTimeout` (15 s from `qemu.go`). On any error, including timeout, `dockerStoreHostPath` records a note in `why` and falls through to measuring `dockerStateDir` (`/var/lib/docker`) | A slow or timed-out `docker info` probe either retries cleanly or refuses without silently measuring the wrong filesystem (`/var/lib/docker` on a host whose daemon moved its data-root) |

The goal: fix both tooling defects so hook claim checks resolve the edited file's checkout consistently and kernel-builder disk probes do not silently measure the wrong host filesystem after a single 15 s timeout.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Platform-wide boundaries, `ze`/`le` separation, and registration rules
  → Constraint: `internal/le` tooling is never linked into shipped `ze`
- [ ] `docs/architecture/le-tooling.md` - `le` hook runtime, shared checkout traps, and `bin/builds/` staging model
  → Constraint: hook checks must remain consistent across concurrent sessions and not panic
- [ ] `docs/architecture/appliance/build-artifacts.md` - Kernel build space checks and host probes
  → Constraint: space refusals name the measured path, why that path was chosen, and the verification command
- [ ] `docs/contributing/spec-workflow.md` - `gatedCheckout` and spec status rules
  → Decision: `writeSpecStatus` must judge the target checkout consistently with sibling hooks

**Key insights:**
- Confirmed at source on 2026-12-20: `writeSpecStatus` (`internal/le/hookruntime/writeedit.go`) does not call `gatedCheckout`, unlike `writeDesignEvidence` immediately above it.
- Confirmed at source on 2026-12-20: `dockerStoreHostPath` (`internal/appliance/kernelbuilder/space.go`) falls back to `dockerStateDir` (`/var/lib/docker`) when `dockerRootDir` returns a timeout error after `hostProbeTimeout` (15 s).

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/le/hookruntime/writeedit.go` - `writeSpecStatus` calls `specClaim(ctx, id)` and `readClaimedSpec(ctx.root, spec)` using `ctx.root`, while `writeDesignEvidence` and `writeStyleGuideRead` in the same file call `gatedCheckout(ctx, absolutePath(ctx))`
- [ ] `internal/appliance/kernelbuilder/space.go` - `dockerStoreHostPath` calls `daemonRoot()` once and falls through to `dockerStateDir` on any error; `dockerRootDir` enforces a single `hostProbeTimeout` (15 s)
- [ ] `internal/appliance/kernelbuilder/qemu.go` - defines `hostProbeTimeout = 15 * time.Second`

**Behavior to preserve:**
- To be filled at research.

**Behavior to change:**
- To be filled at research.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| `gatedCheckout` | `internal/le/hookruntime/readgate.go` (`gatedCheckout`) | Resolves the checkout root and relative path for an edited file | extends: `writeSpecStatus` adopts it like sibling spec/style hooks |
| `dockerStoreHostPath` / `dockerRootDir` | `internal/appliance/kernelbuilder/space.go` | Resolves the host path receiving Docker kernel-build writes | extends: adds retry or refusal rather than silent fallback on timeout |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| [page] | [section heading] | [what derived it] | "[verbatim span]" | [agrees / departs] | [why] |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- To be filled at design.

### Transformation Path
1. To be filled at design.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Hook runtime ↔ Session claim state | To be filled at design | No |
| Kernel builder ↔ Docker daemon | To be filled at design | No |

### Changed-Wire Census

**Search evidence:** To be filled at design.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| [format] | [role] | [source site] | [search finding] | [disposition] |

### Integration Points
- To be filled at design.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | |
| No unintended coupling (components stay isolated) | No | |
| No duplicated functionality (extends existing, does not recreate) | No | |
| Zero-copy preserved where applicable (refs, not copies) | No | |
| Registration over hardcoding, outbound | No | |
| Registration over hardcoding, inbound | No | |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Both defects remain reproducible in current `main` | Source inspection of `writeedit.go` and `space.go` on 2026-12-20 | Scope shrinks to the remaining defect | Unit tests at design/implementation | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Refusing on a broken Docker daemon breaks hosts where `docker info` genuinely cannot run | Existing tests in `internal/appliance/kernelbuilder/space_test.go` fail | Distinguish timeout/unreachable from non-existent daemon explicitly during design |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Hook runtime could block valid Go edits or miss invalid ones; Docker kernel builds could be wrongly refused or measure the wrong disk |
| How is it reverted? | Single commit revert |
| Who else touches this path? | All concurrent agent sessions running `./le ai hooks` and anyone running `./bin/ze-host appliance kernel` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| [hook or kernel build entry] | → | [function that actually runs] | [test name proving the chain] |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | To be filled at design | [positive observable outcome] | [permitted survivors and why] |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| To be filled at design | [description] | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `hostProbeTimeout` / retry count | To be filled at design | [value] | [value or N/A] | [value or N/A] |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| To be filled at design | [location] | [scenario] | |

## Subsystems changed
- `internal/le/hookruntime/` - align `writeSpecStatus` with `gatedCheckout`
- `internal/appliance/kernelbuilder/` - handle `docker info` timeout without silently measuring `/var/lib/docker`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | Tooling-only changes |
| YANG validation constraints | No | Tooling-only changes |
| YANG custom validators | No | Tooling-only changes |
| CLI commands/flags | No | Internal hook and probe behavior |
| CLI grammar (keyword before value) | No | No new command words |
| Editor autocomplete | No | No new config/command nodes |
| Functional test for new RPC/API | No | No RPC/API |
| Pipe completeness | No | No command output changed |
| Env var registration | No | No new env var |
| Doctor check for runtime dependencies | No | No new runtime dependency |
| Doctor code per problem class | No | Tooling errors only |
| Prometheus counters/metrics | No | Tooling-only |
| BGP family surface (new SAFI / capability / attribute) | No | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | | |
| 2 | Config syntax changed? | | |
| 3 | CLI command added/changed? | | |
| 4 | API/RPC added/changed? | | |
| 5 | Plugin added/changed? | | |
| 6 | Has a user guide page? | | |
| 7 | Wire format changed? | | |
| 8 | Plugin SDK/protocol changed? | | |
| 9 | RFC behavior implemented, changed, or newly proven? | | |
| 10 | Test infrastructure changed? | | |
| 11 | Affects daemon comparison? | | |
| 12 | Internal architecture changed? | | |
| 13 | Route metadata keys added/changed? | | |
| 14 | Prometheus counters added/changed? | | |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | | |
| 16 | Any changed source file referenced by existing doc source anchors? | | |
| 17 | Existing docs show config/CLI/API examples for this area? | | |

## Design presentation

### What changes
To be filled at design.

### Before and after
To be filled at design.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| [alternative] | [why] |

### Documents departed from
none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| - | None yet (skeleton) | - | - |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- to be filled at design.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| To be filled at design | [grep/ls/test command] |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Input validation | Confirm `gatedCheckout` never trusts a path outside a checkout |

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
- To be filled at design.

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
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Scoped package tests pass for `internal/le/hookruntime` and `internal/appliance/kernelbuilder`
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script
