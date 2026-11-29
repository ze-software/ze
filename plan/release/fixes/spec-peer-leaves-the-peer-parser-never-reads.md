# Spec: peer-leaves-the-peer-parser-never-reads

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Accepted peer settings must reach behavior rather than disappear in the parser. |
| Scope | config |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-11-24 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Owner decisions (2026-11-24)

| Scope / leaves | Decision |
|----------------|----------|
| `attach/process/{processes, processes-match, content/attribute}` | Drop from this spec; `spec-explicit-plugin-and-attach-config` (closed) removed `attach`. |
| `connection/link-local`, `rib/out/group-updates` | Delete both duplicate leaves (`session/link-local` and `behavior/group-updates` are the live surfaces). |
| `rib/adj/in`, `rib/adj/out` | Delete both leaves; plugin loading and bus scope control Adj-RIB storage. |
| `rib/out/auto-commit-delay`, `rib/out/max-batch-size` | Keep and wire per-peer outbound batching (`auto-commit-delay` and `max-batch-size`) so configured values actually control flush delay and batch size (updated 2026-11-24). |

## Owned journal rows

Moved here on 2026-11-14 from `plan/release/fixes/spec-yang-single-source-of-truth.md`, whose leaf gate (piece E) will refuse any of these leaves still unread; this spec owns wiring or deleting them.

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `unwired-feature.md` | 2026-08-29 | `rib/out/auto-commit-delay`, `max-batch-size` have no reader |
| `unwired-feature.md` | 2026-09-06 | `behavior/manual-eor` now read; `behavior/auto-flush` still has no reader |

## Task

**What the operator is promised.** Ten leaves of `grouping peer-fields`
(`internal/component/bgp/yang/ze-bgp-conf.yang`) promise per-peer behavior.
`behavior/auto-flush` says "Withdraw every route advertised to this peer when
the session goes down". `connection/link-local` says "Auto-discover IPv6
link-local address for TCP connection". Three sit under `attach/process`:
`processes` says "Legacy ExaBGP process reference list", `processes-match` says
"Legacy ExaBGP process match patterns for event filtering", and
`content/attribute` says "Filter expression to select which BGP attributes are
included in events". Two sit under `rib/adj`: `in` says "Store received routes
in Adj-RIB-In, before policy", and `out` says "Store advertised routes in
Adj-RIB-Out, after policy". Three sit under `rib/out`: `group-updates` says
"Pack routes with identical attributes into one UPDATE", `auto-commit-delay`
says "Milliseconds to wait before Ze flushes pending route changes to the peer",
and `max-batch-size` says "Maximum number of route changes in one flush cycle". Each reads as a
switch, a delay, or a limit the operator sets on one peer. This spec covers
those ten leaves, and it covers them together because one reason explains all
ten.

**What Ze does instead.** The peer parser never navigates to them.
`parsePeerSettings` (`internal/component/bgp/reactor/config.go`) takes
`connection`, `session`, `behavior`, `timer`, `capture` and `attach` off the
peer map, and under `connection` it reaches `local`, `remote`, `md5`, `ttl` and
`bfd`. It never takes `rib`, and it never reads `link-local` off the connection
map. From `behavior` it reads `group-updates`, `rs-fast-path` and `manual-eor`,
and nothing else. `parseProcessBindingsFromTree` in the same file reads
`encoding` and `format` off the `content` container and the `receive` and `send`
leaf-lists, so an event carries every attribute of the route whatever
`content/attribute` holds. The peer `rib` container has no plugin reader either:
the `bgp-adj-rib-in` plugin (`internal/component/bgp/plugins/adj_rib_in/register.go`)
stores what it is fed whenever it is loaded, and its module holds API nodes
alone. Outside `internal/exabgp/migration/` no Go file in the tree holds the
literal `auto-flush`, and the only two that hold the `adj` map key are the
ExaBGP serializer and an unrelated VPP FIB table. `ze exabgp migrate`
(`internal/exabgp/migration/migrate.go`) writes three of the ten into the
configuration it produces, so a migrated peer carries leaves the reactor never
reads. Five of the ten already say so in their own `ze:help`, which reads "The
BGP reactor reads no value from the leaf" beside a `description` that promises
the behavior, so those nodes contradict themselves.

**What closing it means.** The implementer builds the behavior, or refuses the
leaf at commit the way `unimplementedVRFValidator`
(`internal/component/config/validators.go`) refuses the `vrf` leaf. The answer
is per leaf, and three of them are already clear. `processes` and
`processes-match` are input forms the migration rewrites into `attach process`
entries before it deletes the block that carried them, so nothing downstream
needs them and the refusal is obviously right. `connection/link-local` names the
same word as `session/link-local` one level away, which `applyLinkLocal`
(`internal/component/bgp/reactor/config_nexthop_form.go`) does read, so a schema
that keeps both owes a reader a way to tell them apart, and dropping the inert
one is the smaller change. `rib/adj/in` and `adj/out` name storage the plugin
already performs unconditionally, so the honest answers are to make the plugin
honor the leaf or to state that plugin presence is the switch. The other four
name behavior nothing implements, and the design phase decides each. A phase
that answers some and not all leaves this spec open, because the leaf it did not
answer is still accepted at commit and still does nothing.

## Progress (2026-09-06, partially landed inside another spec's commit)

An implementation agent ran against this spec and was STOPPED when the session
hit its budget. It left uncommitted hunks in files that
`spec-peer-local-port-overwritten-by-remote-port` also had to
change, and the port split does not compile without those files. Rather than
drop work the agent had finished, the port-split commit CARRIES the hunks below.
This section is what a resuming agent inherits instead of a surprise.

**Adjacent work carried by the commit.** None of the ten Task leaves is in the
landed table below. These changes remain relevant context for resuming design:

| Landed | Where | Proof it carries |
|--------|-------|------------------|
| `behavior { manual-eor }` reaches the wire | `parsePeerSettings` writes `PeerSettings.ManualEOR` (`internal/component/bgp/reactor/config.go`); `sendInitialRoutes` withholds the automatic End-of-RIB through `sendEORFamilies` (`internal/component/bgp/reactor/peer_initial_sync.go`) | The `api-manual-eor` ExaBGP compatibility scenario (`internal/le/interoplab/bgp/exabgp_helpers.go`). NO reactor unit test exists for it |
| `Reactor.AddDynamicPeer` reads the tree it is given | The remote and local addresses are written under `connection`, where `parsePeerFromTree` reads them; they were written at the top of the tree, so every call failed with "missing required connection > remote > ip" | `TestAddDynamicPeerReadsTheTreeItWasGiven` (`internal/component/bgp/reactor/reactor_peers_dynamic_test.go`) |
| `behavior/auto-flush` decided: refuse the leaf (2026-10-23) | The leaf is deleted from `ze-bgp-conf.yang`. ExaBGP has ignored `auto-flush` since d337e1519 (4.0.4) removed its only reader, so `ze exabgp migrate` accepts it and writes nothing (`copySimpleFields`, `internal/exabgp/migration/migrate.go`), and a ze config naming it is refused as an unknown field | `TestMigrateAutoFlushAcceptedAndDropped`, `TestZeConfigRefusesRemovedAutoFlush` (`internal/exabgp/migration/migrate_auto_flush_test.go`) |
| `ze.test.bgp.port` has one declaration | `envKeyTestPort` and `PortOverrideFromEnv` moved from `internal/component/bgp/config/loader_create.go` to `internal/component/bgp/reactor/reactor_peers.go`, so the config loader and the runtime create path read one key (`ai/rules/principles.md`) | Covered by the existing test harness, which sets the key |

**What did NOT land.** Nine of the ten leaves this spec names remain untouched
(`behavior/auto-flush` was decided and removed on 2026-10-23, row above):
`connection/link-local`, `attach/process/processes`,
`attach/process/processes-match`, `attach/process/content/attribute`,
`rib/adj/in`, `rib/adj/out`, `rib/out/group-updates` (the peer-level one),
`rib/out/auto-commit-delay`, `rib/out/max-batch-size`. The design decision the
Task section asks for -- build the behavior or refuse the leaf -- has been taken
for none of them. The status stays `skeleton` for that reason.

**Debt the landed work owes.** `PeerSettings.ManualEOR` has no reactor unit
test. A resuming agent writes one, or records why the compatibility scenario is
the right level for it.

## Required Reading

<!-- NEVER tick [ ] to [x] -- these checkboxes are template markers, not progress.
     Capture what you learned as -> Decision: / -> Constraint: annotations, which
     survive compaction; track reading progress in the session state file. -->

### Architecture Docs
- [ ] `docs/architecture/<doc>.md` - [why relevant]
  → Decision: [specific architectural decision that constrains this spec]
  → Constraint: [specific rule from the doc that applies here]

### RFC Summaries (Scope: protocol)
- [ ] `rfc/short/rfcNNNN.md` - [why relevant]
  → Constraint: [specific RFC rule that applies here]

**Key insights:** (minimal context to resume after compaction)
- [insight from docs]

## Current Behavior (MANDATORY)

**Source files read:** (must read BEFORE you write this spec)
- [ ] `path/to/file.go` - [what it currently does]

**Behavior to preserve:** (unless the user explicitly said to change it)
- [output format, function signature, or `.ci` expectation callers depend on]

**Behavior to change:** (only what the user asked for)
- [list, or "None - preserve all existing behavior"]

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Operator configuration arrives as a YANG-modeled config tree, at load and at commit.
- `PeersFromTree` hands one peer map per peer to the reactor's peer parser.

### Transformation Path
1. [Stage 1: for example "Wire parsing in internal/component/bgp/message/"]
2. [Stage 2: ...]

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ Plugin | [JSON format, command syntax] | No |

### Integration Points
- [Existing function/type this connects to] - [how it integrates]

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | |
| No unintended coupling (components stay isolated) | No | |
| No duplicated functionality (extends existing, does not recreate) | No | |
| Zero-copy preserved where applicable (refs, not copies) | No | |
| Registration over hardcoding: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | |

## Risks & Assumptions

<!-- LIVE: written during RESEARCH/DESIGN, statuses updated during implementation.
     Gate answers from /ze-spec (assumption challenge, Failure Mode Analysis)
     land HERE, not only in conversation. -->

### Assumptions
<!-- Every row needs a validation method. `unvalidated` is not a valid final
     status: closure re-checks each one. A broken assumption also gets a
     Mistake Log row and a Deviations entry. -->
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | [what this design assumes] | [where the assumption comes from] | [impact on design] | [test/grep/user confirmation] | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | [what goes wrong] | [how we notice it] | [what we do about it] |

## Blast Radius

<!-- What a wrong landing costs, and how to get out. A reviewer reads this first. -->
| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | [live sessions dropped / routes mis-encoded / config rejected / nothing user-visible] |
| How is it reverted? | [single commit revert / needs config migration / not revertible once peers see it] |
| Who else touches this path? | [other plugins, components, or specs working the same files] |

## Wiring Test (MANDATORY -- NOT deferrable)

<!-- BLOCKING: proves the feature is reachable from its intended entry point.
     Without it the feature exists in isolation: unit tests pass, nothing calls it.
     Every row needs a concrete test name. "Deferred"/"TODO"/empty is rejected
     by `internal/le/hookruntime/lifecycle.go`, which is the point: an unedited row fails. -->
| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| [config/CLI/event that triggers it] | → | [function that actually runs] | [test name proving the chain] |

## Acceptance Criteria

<!-- Define BEFORE implementation. Each row is a testable assertion, stated as
     observable behavior, never as the mechanism used to reach it. -->
| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | [what triggers the behavior] | [observable outcome] |

## End-to-End User Stories

<!-- One row per user-facing operation the feature enables. ACs verify that
     components work; stories verify the chain is connected. A broken link in a
     path is a spec gap: add the missing component to ACs, Files, and Test Plan
     before proceeding. Delete this section when Scope is tooling or docs. -->
| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | [for example "receives SR-Policy UPDATE from peer"] | [wire -> mpnlri -> splitter -> Parse -> RIB] | [test name] |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestXxx` | `internal/.../xxx_test.go` | [description] | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| [field] | [min-max] | [value] | [value or N/A] | [value or N/A] |

### Functional Tests
<!-- REQUIRED: a unit test proves the algorithm, a .ci proves the user can reach
     the feature. New RPCs/APIs are never covered by unit tests alone.
     Structure: ai/patterns/functional-test.md -->
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `test-xxx` | `test/.../*.ci` | [what the user expects to happen] | |

### Interop Tests (Scope: protocol)
<!-- REQUIRED when wire-visible behavior changes. See
     ai/rules/interop-and-goal-validation.md, including the vacuity traps: prove
     the test FAILS when the behavior under test is reverted. -->
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `NN-feature-peer` | `test/interop/scenarios/` | [FRR/BIRD/GoBGP/strongSwan] | [protocol behavior validated] | |

## Files to Modify
<!-- MUST include feature code (internal/*, cmd/*), not only test files.
     Check each file's // Design: annotation: if the change alters behavior the
     referenced architecture doc describes, list that doc here too. -->
- `internal/...` - [feature changes]

## Files to Create
- `internal/...` - [new feature file]
- `test/.../*.ci` - [functional test for end-user behavior]

### Integration Checklist
<!-- Answer every row Yes / No / N-A. Never leave a bare marker: an unanswered
     row is indistinguishable from a forgotten one. N-A needs a reason. -->
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | | `internal/component/<name>/yang/` or the owning plugin's `yang/`. Read `ai/rules/config.md` (YANG vs env var) and `ai/rules/config.md` (naming) |
| YANG validation constraints | | Every leaf takes maximum native validation: `range`, `length`, `pattern`, `enumeration`, `type` from `ze-types.yang`. See `ai/patterns/config-option.md` |
| YANG custom validators | | Where native constraints are insufficient: `ze:validate` + `ValidateFn` + `CompleteFn` for completion |
| CLI commands/flags | | `cmd/ze/*/main.go` or subcommand files |
| CLI grammar (keyword before value) | | `ai/rules/cli.md` |
| Editor autocomplete | | Automatic for YANG enum/type leaves. Dynamic values need `CompleteFn` |
| Functional test for new RPC/API | | `test/plugin/*.ci` or `test/decode/*.ci` |
| Pipe completeness | | Route output through `ApplyPipes`/`ProcessPipes` per `ai/rules/cli.md` |
| Env var registration | | YANG leaves under `environment/` need a matching `ze.<name>.<leaf>` via `env.MustRegister()` |
| Doctor check for runtime dependencies | | Any new file path, socket, service, kernel module, listen port, procfs/sysctl, netlink socket, binary, or certificate: owning-package check + `internal/core/diagnostic/codes.go` + unit and functional test (`ai/rules/repo-maintenance.md`) |
| Prometheus counters/metrics | | Observable state: define, register, and list the metric names and labels here |
| BGP family surface (new SAFI / capability / attribute) | | The 12-section checklist in `ai/patterns/bgp-family.md` -- read it and record the answers there, not inline |

### Documentation Update Checklist (BLOCKING)
<!-- Answer every row Yes / No / N-A. A No must be backed by a source-aware
     check, not a guess: at minimum grep docs/ for source anchors pointing at the
     files you changed. Any factual doc change carries a source anchor. -->
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature? | | `docs/features.md` |
| 2 | Config syntax changed? | | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md` |
| 3 | CLI command added/changed? | | `docs/guide/command-reference.md` |
| 4 | API/RPC added/changed? | | `docs/architecture/api/commands.md` |
| 5 | Plugin added/changed? | | `docs/guide/plugins.md` |
| 6 | Has a user guide page? | | `docs/guide/<topic>.md` |
| 7 | Wire format changed? | | `docs/architecture/wire/*.md` |
| 8 | Plugin SDK/protocol changed? | | `ai/rules/plugins.md`, `docs/architecture/api/process-protocol.md` |
| 9 | RFC behavior implemented, changed, or newly proven? | | `rfc/short/rfcNNNN.md` and the `docs/features/rfc-status.md` row, with source anchors |
| 10 | Test infrastructure changed? | | `docs/functional-tests.md` |
| 11 | Affects daemon comparison? | | `docs/comparison.md` |
| 12 | Internal architecture changed? | | `docs/architecture/core-design.md` or subsystem doc |
| 13 | Route metadata keys added/changed? | | `docs/architecture/meta/README.md`, `docs/architecture/meta/<plugin>.md` |
| 14 | Prometheus counters added/changed? | | `docs/plugin-development/metrics.md` or subsystem telemetry doc |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | | `docs/plugin-overview.md`, `docs/features/plugins.md`, `docs/guide/status.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | | DERIVED, do not answer from memory: `./le spec citation anchors spec plan/<this-spec>.md` lists them. A doc DECLARED by a changed file's `// Design:` header BLOCKS until named here; a doc that only `<!-- source: -->` mentions it is advisory. Naming it as unaffected, with the reason, satisfies the check |
| 17 | Existing docs show config/CLI/API examples for this area? | | Verify examples against YANG/parser/handler and update stale syntax |

## Implementation Steps

<!-- Concrete phases of work, not a restatement of the /ze-implement stages
     (those live in the skill). Phase 1 is ALWAYS wiring. Order by dependency:
     schema before resolution, resolution before CLI. Each phase follows TDD
     (write test -> fail -> implement -> pass) and ends with a self-critical
     review; fix what it finds before starting the next phase. -->

1. **Phase: Wiring (MANDATORY FIRST)** -- register entry points, write failing wiring tests
   - Tests: [wiring test names from the Wiring Test table]
   - Files: [register.go, handler skeleton, route registration]
   - Verify: the entry point exists and is reachable. The wiring test fails because the feature is a stub
2. **Phase: [name]** -- [what to implement]
   - Tests: [test names from the TDD Plan]
   - Files: [files from Files to Modify]
   - Verify: tests fail → implement → tests pass → wiring test progresses

### Critical Review Checklist

<!-- Feature-SPECIFIC checks. The generic ones in ai/rules/quality.md always
     apply and are not repeated here. A row that would read the same on any spec
     is not worth a row. -->
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | [feature-specific, for example "merge order correct", "error messages name the offending value"] |
| Naming | [feature-specific, for example "JSON keys kebab-case", "YANG leaf matches env var leaf"] |
| Data flow | [feature-specific, for example "resolution in X only, reactor unaware of Y"] |
| Rule: [relevant rule] | [what to check] |

### Deliverables Checklist

<!-- Every deliverable with a command that proves it. "Looks done" is not a
     verification method. -->
| Deliverable | Verification method |
|-------------|---------------------|
| [concrete thing that must exist] | [grep/ls/test command] |

### Security Review Checklist

<!-- Feature-specific: untrusted input, injection, resource exhaustion, error
     leakage, authorization that could fail open. -->
| Check | What to look for |
|-------|-----------------|
| Input validation | [what inputs need validation and how] |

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
<!-- LIVE: write immediately when you learn something. At closure these route to
     a subsystem arch doc, a rule, or the learned summary. -->

## Key Design Decisions
<!-- "Chose X over Y because Z." The rejected alternative is the valuable half. -->
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|

## Known Limitations
<!-- Deliberate scope boundaries. Anything here that is actually outstanding work
     is not a limitation: write it as its own spec, in the bucket that item
     belongs to, and name that spec here (ai/rules/planning.md). -->
- [What was deliberately not done and why]

## RFC Documentation (Scope: protocol)

Add `// RFC NNNN Section X.Y: "<quoted requirement>"` above enforcing code.
MUST document: validation rules, error conditions, state transitions, timer
constraints, message ordering, and every MUST/MUST NOT.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Files to Modify names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] `./le verify worktree` passes. It runs every stage against a COMMIT in a throwaway worktree, which is the pre-commit gate (`ai/rules/git-safety.md`). An in-place `./le verify current` is void the moment the tree moves under it
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes (all 6 checks in `ai/rules/quality.md`)
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/session/review.go`
- [ ] Learned summary written to `plan/learned/NNN-<name>.md`
- [ ] **Commit A:** code + tests + docs + spec + learned summary
- [ ] **Commit B:** `git rm plan/<spec>` only (commit A preserves the spec in history)
