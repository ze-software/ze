# Spec: rest-sse-last-event-id-resume

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | api-web |
| Release reason | Resumable Server-Sent Events with monotonic IDs and `Last-Event-ID` replay is an additive REST API capability; existing live streaming works without it for the first release. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-14 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

A skeleton note, not a design: no design decision is made here.

Ze's REST streaming endpoint (`GET /api/v1/execute/stream?command=...`, served by `RESTServer.handleStream` in `internal/component/api/rest/server.go`) currently emits bare SSE `data:` frames with no `id:` field and ignores the standard HTTP `Last-Event-ID` reconnect header. When a client disconnects briefly and reconnects, any events emitted during the disconnect are silently lost and the client has no signal that a gap occurred.

The goal of this work is to add monotonic event IDs and bounded `Last-Event-ID` replay (plus explicit gap notification when the requested ID has aged out of the replay ring) to REST SSE streaming, while preserving backward compatibility for clients that ignore event IDs.

### Open questions (for the design phase, not answered here)

| # | Question |
|---|----------|
| Q-1 | Should replay IDs be scoped to a shared daemon event ring (extending `pluginserver.EventRing`), per-stream command key, or a dedicated bounded ring owned by `internal/component/api`? |
| Q-2 | What should happen when a client sends a `Last-Event-ID` older than the ring's retained window (or from a prior daemon boot): emit an explicit `gap`/`reset` SSE event before resuming live events, or return HTTP 410/409? |
| Q-3 | How do authorization checks interact with replayed events so a client whose permissions narrowed between reconnects never receives events it is no longer authorized to see? |
| Q-4 | Should the Web UI and Looking Glass SSE endpoints share the same `Last-Event-ID` helper or stay out of scope? |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - single command registry and API client contracts
- [ ] `docs/architecture/api/architecture.md` - shared `APIEngine` and REST transport design
- [ ] `docs/architecture/api/commands.md` - streaming `monitor` command contracts and authorization
- [ ] `internal/component/api/README.md` - `APIEngine` and `rest` package boundaries

**Key insights:**
- Skeleton: the research and design phases fill this section.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/api/rest/server.go` - `RESTServer.handleStream` reads events from `s.engine.Stream(...)` and writes `data: <event>` SSE frames with no `id:` field and no handling of `Last-Event-ID`.

**Behavior to preserve:**
- Existing `GET /api/v1/execute/stream?command=...` query syntax, authentication, command authorization (`ErrUnauthorized` -> 403), CORS handling, and `text/event-stream` framing for clients that do not send `Last-Event-ID`.

**Behavior to change:**
- Skeleton: research and design will specify event ID generation, bounded replay storage, `Last-Event-ID` parsing, and gap signaling.

## Existing Mechanisms (MANDATORY)

Named for the design phase; what this spec does with each is for that phase to decide.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| REST SSE stream handler | `internal/component/api/rest/server.go` (`RESTServer.handleStream`) | Streams `APIEngine.Stream` output as SSE `data:` frames over HTTP | extends: adds `id:` framing, `Last-Event-ID` resume, and gap signaling |
| Shared API streaming engine | `internal/component/api/engine.go` (`APIEngine.Stream`) | Authorizes and opens command event streams for REST and gRPC transports | extends: design phase decides whether replay state lives here or in the REST adapter |
| Daemon event history ring | `docs/architecture/diagnostics/production-diagnostics.md` (`pluginserver.EventRing`) | Retains bounded recent daemon events with correlation IDs | for design to decide: evaluate whether `monitor event` streams can back onto the existing event ring |

## Design documents

Filled at design from `./le spec design documents spec plan/post-release/features/spec-rest-sse-last-event-id-resume.md`.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | system door | "A command is declared once and reaches every interface." | agrees | Skeleton adds no code; design keeps streaming commands declared in the single command registry while adding SSE transport resume semantics. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- HTTP `GET /api/v1/execute/stream?command=...` with optional `Last-Event-ID` header.

### Transformation Path
1. [Filled at design: authenticate and authorize command stream]
2. [Filled at design: replay retained events after `Last-Event-ID` or signal a gap, then transition smoothly to live events without duplication or reordering]

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| HTTP client ↔ `RESTServer.handleStream` | SSE (`text/event-stream`) with `id:` and `Last-Event-ID` | No |
| `RESTServer` ↔ `APIEngine` | Typed stream subscription | No |

### Changed-Wire Census

**Search evidence:** [Filled at design]

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| [Filled at design] | [role] | [source site] | [search finding] | [disposition] |

### Integration Points
- `internal/component/api/rest` (`RESTServer.handleStream`) - SSE `id:` emission, `Last-Event-ID` parsing, and OpenAPI docs
- `internal/component/api` (`APIEngine`) - stream sequencing and bounded replay buffer if transport-neutral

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
| A-1 | Existing SSE clients ignore standard `id:` lines per the WHATWG SSE specification | Standard SSE framing in `internal/component/api/rest/server.go` | A strict custom parser could reject `id:` lines | Check existing REST stream tests and clients at design | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Unbounded replay buffers could grow memory under high event rates | High memory in long-running daemons | Enforce strict fixed ring size and per-entry byte cap; emit explicit gap event on eviction |
| R-2 | Stale event IDs from before a daemon restart could match new IDs after restart | Reconnecting client skips events after restart | Include boot/stream instance token in the event ID |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Reconnecting SSE clients could duplicate, skip, or receive unauthorized events |
| How is it reverted? | Single-commit revert in `internal/component/api` and `internal/component/api/rest` |
| Who else touches this path? | REST API streaming clients and OpenAPI schema generation |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| [`GET /api/v1/execute/stream` with `Last-Event-ID`] | → | [SSE replay and live handoff in `RESTServer.handleStream`] | [filled at design] |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | [Filled at design: client disconnects, events occur, client reconnects with `Last-Event-ID`] | [Missed events replay in order without duplicates before live streaming resumes; evicted IDs produce an explicit gap signal] | [Filled at design] |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | [Filled at design: external automation reconnects to a REST SSE stream with `Last-Event-ID` and catches up without missing events] | [Filled at design] | [Filled at design] |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRESTStreamLastEventIDResume` | [Filled at design] | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| [Filled at design: ring capacity, malformed/future/evicted `Last-Event-ID`] | | | | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `rest-sse-resume` | `test/api/*.ci` | [Filled at design] | |

## Subsystems changed
- `internal/component/api/rest` - SSE `id:` framing, `Last-Event-ID` handling, gap signaling, and OpenAPI schema updates
- `internal/component/api` - stream sequencing and bounded replay ring (if shared above the REST transport)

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
| BGP family surface (new SAFI / capability / attribute) | N-A | REST streaming transport touches no BGP family |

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

Nothing yet: this skeleton records the feature and open design questions. The design phase writes this section.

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
| Authorization on replay | Replayed events must enforce the reconnecting caller's current command/scope permissions |
| Resource exhaustion | Replay ring memory and per-client backlog must be strictly bounded |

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
- [ ] **Commit B:** `remove plan/post-release/features/spec-rest-sse-last-event-id-resume.md` only
