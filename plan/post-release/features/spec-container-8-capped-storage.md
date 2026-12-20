# Spec: container-8-capped-storage

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | containers |
| Release reason | A post-release feature split from `spec-container-7-followup` (F-8). By the 2026-11-17 owner ruling, container storage caps are deferred post-release and gated on the appliance persistent partition format and growth work. |
| RFC gaps | - |
| Depends | spec-appliance-perm-format, spec-appliance-perm-grows-at-install |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | strongest tier |
| Updated | 2026-12-20 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Per the 2026-11-17 owner ruling recorded in `docs/architecture/container/image-store.md`, Phase 6 capped storage was deferred out of `spec-container-2-image-store` so the implemented image store could land. It was tracked as F-8 in `spec-container-7-followup` and is split here so it has its own lifecycle gated on `spec-appliance-perm-format` and `spec-appliance-perm-grows-at-install`.

Today, writable layers and persistent volumes are uncapped and `show container store` reports `caps-enforced: false`.

Items owned by this spec:
- Enforcing Linux ext4 `projquota` caps on container writable layers and persistent volumes using `meta/container/project-id` (`pkg/zefs/keys.go`).
- The `instance storage` configuration surface.
- The `container-quota` kernel capability enrolment and its diagnostic codes `doctor-container-kernel-quota-unavailable` and `doctor-container-kernel-quota-unknown`.
- The runtime storage check `container-storage-usage` and its diagnostic code `doctor-container-storage-full`.
- Reporting accurate cap enforcement (`caps-enforced: true` when active) and measured layer/volume usage in `show container store` and `show container volume list`.
- The deferred acceptance criteria AC-15, AC-16, and AC-22 from `spec-container-2-image-store`, and the `./le test qemu container-store` guest proof.

The goal: enforce per-instance writable layer and per-volume storage caps with Linux project quotas when the underlying filesystem supports them, refuse un-cappable configurations clearly, and prove enforcement in a QEMU guest.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Platform-wide registration, process-boundary, and compile-tag contracts
  → Constraint: container quota checks and codes live inside the `ze_container`-gated plugin
- [ ] `docs/architecture/container/image-store.md` - Current store layout, `StoreTotals` (`caps-enforced: false`), `meta/container/project-id`, and Phase 6 deferral notes
  → Decision: Phase 6 capped storage is deferred until `spec-appliance-perm-format` and `spec-appliance-perm-grows-at-install` land
- [ ] `docs/architecture/container/operator-surface.md` - Config vocabulary and operator command shapes
  → Constraint: new `instance storage` config nodes follow the unified container vocabulary
- [ ] `docs/architecture/appliance/on-device-installer.md` - Persistent partition format and quota mount options
  → Constraint: appliance storage caps build on the persistent partition format owned by `spec-appliance-perm-format`
- [ ] `docs/architecture/doctor-and-health-checks.md` - Kernel capability enrolment and runtime doctor checks
  → Constraint: `container-quota` registers its `-unavailable` and `-unknown` diagnostic codes through `kernelcap`

**Key insights:**
- `pkg/zefs/keys.go` already reserves `KeyContainerProjectID` (`meta/container/project-id`) for project ID allocation.
- `internal/plugins/container/doctor_store.go` intentionally omits `container-quota` and `container-storage-usage` codes until the probe and check exist.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/container/doctor_store.go` - explains why `container-quota` and `container-storage-usage` codes are absent today
- [ ] `docs/architecture/container/image-store.md` - documents `caps-enforced: false`, uncapped volumes, and deferred Phase 6 items

**Behavior to preserve:**
- To be filled at research.

**Behavior to change:**
- To be filled at research.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| `KeyContainerProjectID` | `pkg/zefs/keys.go` (`KeyContainerProjectID`) | Reserves `meta/container/project-id` in the state store | extends: allocates monotonically increasing project IDs for layers and volumes |
| `kernelcap.MustRegisterModule` | `internal/plugins/container/register_network_kernelcap_linux.go` | Enrols kernel features with automatic `-unavailable`/`-unknown` codes | extends: enrols `container-quota` alongside existing container enrolments |
| `storeDoctorChecks` | `internal/plugins/container/doctor_store.go` | Registers image-store runtime doctor checks | extends: adds `container-storage-usage` (`doctor-container-storage-full`) |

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
| Container plugin ↔ State store (`meta/container/project-id`) | To be filled at design | No |
| Image store ↔ Linux ext4 `projquota` ioctls/quotactl | To be filled at design | No |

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
| A-1 | `spec-appliance-perm-format` and `spec-appliance-perm-grows-at-install` provide `projquota`-enabled ext4 on `/perm` | 2026-11-17 owner ruling and `docs/architecture/container/image-store.md` | Appliance caps cannot be enforced without reformat or migration | Dependency closure and `./le test qemu container-store` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Non-appliance distribution hosts lack `projquota` mount option on `/var/lib/ze` | `container-quota` probe reports unavailable or unknown | Report exact diagnostic code and fix clearly without failing silently |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Containers could exceed configured disk limits or fail to start when quota setup refuses |
| How is it reverted? | Single commit revert |
| Who else touches this path? | `internal/plugins/container/imagestore` and `internal/appliance/permformat` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| [config/CLI/probe entry] | → | [function that actually runs] | [test name proving the chain] |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | To be filled at design (incorporating deferred AC-15, AC-16, AC-22 from `spec-container-2-image-store`) | [positive observable outcome] | [permitted survivors and why] |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Sets storage cap on container instance and writes past it | YANG config → `imagestore` quota assignment → Linux `projquota` → `ENOSPC`/`EDQUOT` and doctor report | `./le test qemu container-store` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| To be filled at design | [description] | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `instance storage` | To be filled at design | [value] | [value or N/A] | [value or N/A] |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `container-store` | `./le test qemu container-store` | Enforces writable layer and volume caps in a QEMU guest | |

## Subsystems changed
- `internal/plugins/container/` - `container-quota` kernel enrolment, `container-storage-usage` doctor check, and codes
- `internal/plugins/container/imagestore/` - project ID allocation, `projquota` enforcement on layers and volumes, and `caps-enforced` reporting
- `internal/plugins/container/yang/` - `instance storage` configuration node
- `internal/le/test/qemu/` - `container-store` QEMU test action

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | | To be filled at design |
| YANG validation constraints | | To be filled at design |
| YANG custom validators | | To be filled at design |
| CLI commands/flags | | To be filled at design |
| CLI grammar (keyword before value) | | To be filled at design |
| Editor autocomplete | | To be filled at design |
| Functional test for new RPC/API | | To be filled at design |
| Pipe completeness | | To be filled at design |
| Env var registration | | To be filled at design |
| Doctor check for runtime dependencies | | `container-quota`, `container-storage-usage` |
| Doctor code per problem class | | `doctor-container-kernel-quota-{unavailable,unknown}`, `doctor-container-storage-full` |
| Prometheus counters/metrics | | To be filled at design |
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
| Resource exhaustion | Project quota prevents unbounded layer/volume writes when enforced |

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
- Blocked on `spec-appliance-perm-format` and `spec-appliance-perm-grows-at-install`.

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
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Scoped unit tests and `./le test qemu container-store` pass
- [ ] Feature code integrated, not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` / QEMU tests for end-to-end behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script
