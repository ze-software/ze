# Spec: container-9-registry-interop

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | containers |
| Release reason | A post-release validation spec split from `spec-container-7-followup` (F-9). Docker daemon and live public internet access are unavailable in this checkout; these interop tests do not block shipped `ze` behavior. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-20 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Docker and live public registry interoperability tests for the OCI registry client (`internal/plugins/container/registry`) were moved out of `spec-container-2-image-store` at closure because the local container-suite verification environment lacked a Docker daemon and live public internet access. They were carried as F-9 in `spec-container-7-followup` and are split here.

Items owned by this spec:
- `TestRegistryInteropDistribution` against a real CNCF Distribution registry container.
- `TestRegistryInteropRedis` pulling the pinned Redis image through a real registry container (built from `test/interop-container/Dockerfile.registry` or an equivalent pinned fixture image).
- `TestRegistryLivePublicPull` pulling against a live public registry under the `live` build tag.
- `test/interop-container/Dockerfile.registry` for running the local registry interop peer.

The goal: prove Ze's pull-only OCI registry client interoperates with a real Distribution registry implementation (both synthetic and pinned Redis images) and with a live public registry when executed on a host with Docker and network access.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Platform-wide boundaries and test rules
  → Constraint: shared Docker daemon forbids host-wide destructive Docker commands (`prune`, unowned `rm`/`rmi`)
- [ ] `docs/architecture/container/image-store.md` - Registry client contract, auth, redirect, mirror, and verification rules
  → Constraint: registry client is pull-only and checks manifest/config/blob sizes and SHA-256 digests strictly
- [ ] `docs/architecture/testing/interop.md` - Docker interop conventions, build tags (`docker`, `live`), and discrimination rules
  → Constraint: tests fail when `ZE_REQUIRE_DOCKER=1` is set and Docker is absent; tests validate against real peer source behavior
- [ ] `docs/functional-tests.md` - Docker peer and live test invocation (`./le test integration docker-peers`)
  → Decision: `docker`-tagged tests run under `./le test integration docker-peers`; `live`-tagged tests run with network access

**Key insights:**
- `test/interop-container/` currently holds only `redis.pin`; `Dockerfile.registry` does not exist yet.
- `internal/plugins/container/registry` already has full in-process tests against `internal/test/ociregistry`.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `docs/architecture/container/image-store.md` - documents registry client behavior and F-9 deferral
- [ ] `test/interop-container/redis.pin` - tracks the pinned Redis index digest used by the container seed and tests

**Behavior to preserve:**
- To be filled at research.

**Behavior to change:**
- To be filled at research.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| `ociregistry` | `internal/test/ociregistry/` | In-process OCI registry test server | does not apply: this spec tests against a real external Distribution registry and live public registry |
| `redis.pin` | `test/interop-container/redis.pin` | Pins the published Redis OCI index digest | extends: reused by `TestRegistryInteropRedis` |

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
| Registry client ↔ Distribution registry container | HTTPS/HTTP OCI Distribution API | No |
| Registry client ↔ Public registry (`docker.io`) | HTTPS OCI Distribution API + bearer auth | No |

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
| A-1 | Docker daemon is unavailable in this checkout; tests must be run on a Docker-capable host or CI | Environment limitation noted in `spec-container-7-followup` | Tests could run locally sooner | Running `./le test integration docker-peers` on a Docker host | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Live public pull test is rate-limited by Docker Hub | HTTP 429 from `registry-1.docker.io` | Keep `TestRegistryLivePublicPull` behind the `live` build tag and reuse the pinned seed where possible |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Test-only additions; no runtime risk to shipped `ze` |
| How is it reverted? | Single commit revert |
| Who else touches this path? | `internal/plugins/container/registry` and `test/interop-container/` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le test integration docker-peers` | → | `registry.Client` | `TestRegistryInteropDistribution`, `TestRegistryInteropRedis` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | To be filled at design | [positive observable outcome] | [permitted survivors and why] |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| None planned (interop-only spec) | - | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| N/A | - | - | - | - |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| N/A (interop-only spec) | - | - | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `TestRegistryInteropDistribution` | `test/interop-container/` | CNCF Distribution | Real registry manifest/blob pull, auth, and digest verification | |
| `TestRegistryInteropRedis` | `test/interop-container/` | CNCF Distribution (seeded Redis) | Real registry serves pinned Redis image fetched by Ze client | |
| `TestRegistryLivePublicPull` | `internal/plugins/container/registry/` (`live` tag) | Public registry (`docker.io`) | Anonymous bearer token exchange, redirects, and blob verification against the live hub | |

## Subsystems changed
- `internal/plugins/container/registry/` - `docker`- and `live`-tagged registry interop tests
- `test/interop-container/` - `Dockerfile.registry` fixture definition

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | Test-only interop spec |
| YANG validation constraints | No | Test-only interop spec |
| YANG custom validators | No | Test-only interop spec |
| CLI commands/flags | No | Test-only interop spec |
| CLI grammar (keyword before value) | No | Test-only interop spec |
| Editor autocomplete | No | Test-only interop spec |
| Functional test for new RPC/API | No | Test-only interop spec |
| Pipe completeness | No | Test-only interop spec |
| Env var registration | No | Test-only interop spec |
| Doctor check for runtime dependencies | No | Test-only interop spec |
| Doctor code per problem class | No | Test-only interop spec |
| Prometheus counters/metrics | No | Test-only interop spec |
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
| `test/interop-container/Dockerfile.registry` | File exists and builds a pinned Distribution registry image |
| `TestRegistryInteropDistribution`, `TestRegistryInteropRedis`, `TestRegistryLivePublicPull` | Pass on a Docker-capable / networked host |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Docker hygiene | Remove only containers/images created by the test run; never prune the shared daemon |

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
- Requires a Docker daemon (`docker` tag) and live internet access (`live` tag).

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
- [ ] Interop tests pass on a Docker-capable / networked host with discrimination verified
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Interop tests with discrimination proof

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script
