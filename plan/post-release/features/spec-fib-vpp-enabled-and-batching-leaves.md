# Spec: fib-vpp-enabled-and-batching-leaves

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | Post-release by owner ruling of 2026-11-28 (voice-transcribed: "VPP is for post-release"; "we do not have the time to complete VPP before the release"; `ai/META-DECISIONS.md`, Goal and scope): the first release ships the kernel dataplane and does not present VPP as supported, so this VPP work no longer holds it. It stays owed before VPP is announced as supported. Earlier release reason: VPP enable and batching schema promises must agree with actual application and refusal behavior. |
| Scope | plugin |
| Depends | AC-1 and AC-2 only: `plan/release/fixes/spec-fib-kernel-label-ownership.md`, which adds `BestChangeEntry.PathMTU`, moves RSVP-TE ingress LSPs into `locrib` at distance 100, moves LDP label bindings into `sysrib` decoration and deletes `fib-vpp`'s table-0 push. The three leaves depend on nothing |
| Phase | - |
| Handoff | - |
| Updated | 2026-11-28 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Owner decisions (2026-11-24)

| Leaves | Decision |
|--------|----------|
| `fib { vpp { enabled } }` | Delete the leaf; presence of the `fib { vpp }` block plus Junos-style `deactivate`/`activate` controls whether VPP FIB programming is active. |
| `fib { vpp { batch-size; batch-interval-ms; } }` | Keep both leaves and implement VPP FIB route batching in `internal/plugins/fib/vpp/`, removing the deferred-error map in `parseFibVPPConfig` (updated 2026-11-24). |

## Task

**What the operator is promised.**
`internal/plugins/fib/vpp/yang/ze-fib-vpp-conf.yang` declares three leaves under
`fib { vpp { ... } }` that no code honors. `enabled` is described as "Enable VPP
FIB programming. Routes from system RIB are programmed directly into VPP's FIB",
with default false, so a reader takes it to be the switch that turns the feature
on. `batch-size` is "Maximum number of routes per batch dispatch", default 256.
`batch-interval-ms` is "Maximum time in milliseconds before dispatching a partial
batch", default 10. A reader takes the pair to mean Ze accumulates route changes
and dispatches them in bounded groups, and takes the two defaults to be the
values in force when the leaves are absent.

**What Ze does instead.** `parseFibVPPConfig`
(`internal/plugins/fib/vpp/fibvpp.go`) is the only producer that turns the
delivered `fib/vpp` subtree into configuration. It holds a `known` map naming
`enabled` and `table-id`, and a `deferred` map naming `batch-size` and
`batch-interval-ms`. A key in `deferred` returns the error
`fib-vpp config: %q is not yet implemented (deferred)`, so a configuration that
writes either leaf fails to parse. A key in neither map returns
`fib-vpp config: unknown key %q`. The function then builds a `fibVPPConfig`
whose only field is `tableID`, and it stores `table-id` alone. So `enabled`
passes the known check and is dropped: the struct has no field for it and no
reader can consult it. The plugin programs the VPP FIB for as long as it is
loaded, whatever the leaf holds, and the default false disables nothing.

The two batching leaves produce the worse failure. The schema declares defaults
of 256 and 10, which tells an operator those are the values in force and invites
writing a different one. Writing either value fails the config parse against a
number the schema itself suggests. That is a schema and a parser disagreeing
about the same leaf, and the operator meets it as a rejected commit with no way
to reach the documented default.

**What closing it means.** These three leaves are one work item because one
decision settles all of them: whether `fib/vpp` gets the behavior its schema
declares, or whether the schema is cut back to what the plugin does. The
implementer chooses between building the behavior and refusing the leaves at
commit the way `unimplementedVRFValidator`
(`internal/component/config/validators.go`) refuses `vrf`. A refusal is closer
to right for the two batching leaves than a commit-time error usually is,
because the parser already refuses them, and the work would be moving that
refusal to commit time and deleting the misleading `default` statements so no
schema reader is told 256 applies. `enabled` is the opposite case: a leaf that
names the plugin's own on switch and silently does nothing, where refusing it
tells the operator that a plugin loaded from configuration cannot be disabled
from configuration. `internal/plugins/fib/vpp/fibvpp.go` records the design
reason for the deferral in the `fibVPPConfig` doc comment, that the system RIB
already delivers per-family batches and the VPP call `IPRouteAddDel` programs
one route per call, so batching adds machinery for no gain today. That comment
argues for deleting the two leaves rather than implementing them, and the design
owes an answer either way.

`plan/post-release/features/spec-finish-vpp-stub.md` exists at Status `ready` and covers the VPP stub
and its test coverage. It does not cover these three leaves, so this spec does
not duplicate it.

**Also carried here: the VPP halves of the label-ownership fix.** On
2026-11-28 the owner ruled VPP post-release (`ai/META-DECISIONS.md`, Goal and
scope), and `plan/release/fixes/spec-fib-kernel-label-ownership.md` kept its
kernel work and handed this spec its two VPP-only obligations, AC-1 and AC-2
below. That spec moves every table-0 label push onto the system RIB, so an
RSVP-TE ingress LSP reaches `fib-vpp` as a labeled `(system-rib, best-change)`
entry carrying `PathMTU`. VPP has no per-route MTU, and `fib-vpp` warns about
that today only on the `(mpls-fib, entry)` path (`warnPathMTULocked` in
`internal/plugins/fib/vpp/mplsentry.go`), so after that spec lands an ingress
LSP's path MTU is dropped with no warning. AC-1 restores the warning on the
best-change path. AC-2 is the VPP clause of that spec's AC-1: the route the
system RIB selected stays in VPP unchanged while LDP and RSVP-TE act on the
same prefix. The table-0 push deletion that makes AC-2 hold stays in the
release spec (its AC-10).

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
- [Where data enters: wire bytes, API command, config, plugin message]
- [Format at entry]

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
| AC-1 | RSVP-TE signals a table-0 ingress LSP with `PathMTU = 1400` and label `200` for a prefix also learned via OSPF (`110`), with `interface { backend vpp; }`, so `fib-vpp` receives the winning `rsvp-te` route as a `(system-rib, best-change)` entry carrying `Labels: [200]` and `PathMTU: 1400`; a second ingress LSP then arrives with `PathMTU = 1300` | `fib-vpp` installs the prefix in VPP as a labeled route with label `200`, and raises `doctor-fib-vpp-mpls-path-mtu` once for the writer: one warning log line and one `fib-vpp-label-entries` finding in `ze show doctor`, not one per entry. A best-change entry with `PathMTU = 0` raises nothing. Moved from `plan/release/fixes/spec-fib-kernel-label-ownership.md` AC-7 (its `fib-vpp` half) on 2026-11-28 |
| AC-2 | BGP labeled-unicast (or `static` at distance 10) wins a prefix and `fib-vpp` has installed it, then LDP advertises a label binding for that FEC (or RSVP-TE signals an ingress LSP at default distance 100 for it) | The route in VPP stays unchanged: no add, replace or delete reaches the VPP API for that prefix, and `fib-vpp`'s installed record still names the winner's next hop and labels. Moved from `plan/release/fixes/spec-fib-kernel-label-ownership.md` AC-1 (its VPP clause) on 2026-11-28 |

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
| `TestFibVPPBestChangePathMTUWarnsOnce` | `internal/plugins/fib/vpp/apply_test.go` | AC-1: drives `processEvent` (not `warnPathMTULocked` directly, which `TestFibVPPLabelPathMTUWarnsOnce` and `TestFibVPPLabelDoctorReportsPathMTU` already cover) with two labeled single-path best-change installs carrying `PathMTU` 1400 and 1300 and one carrying 0; asserts the MPLS backend got label `200` for the prefix, `labelDoctorFindings` holds exactly one `doctor-fib-vpp-mpls-path-mtu` finding, and the `PathMTU = 0` entry alone raises none. It cannot compile today, because `BestChangeEntry` has no `PathMTU` until the release spec adds it; from then until this spec's `fibvpp.go` change it is red, because `processEvent` never reads `PathMTU`. This is the warn assertion of the former `TestFIBKernelAndVPPPathMTUFromBestChange`; its `fib-kernel` half (`TestFIBKernelPathMTUFromBestChange`) and its table-0 refusal half (`TestFibVPPRefusesTableZeroPush`) stay in the release spec | |
| `TestFibVPPKeepsSelectedRouteUnderLabelSources` | `internal/plugins/fib/vpp/apply_test.go` | AC-2: after `processEvent` installs a BGP labeled-unicast route and a `static` route, a table-0 `OpPush` for each FEC on `(mpls-fib, entry)` leaves the mock backends with no further call for either prefix and the `installed` and `mplsInstalled` records unchanged. It is green on arrival, because the push deletion it guards lands with the release spec (its AC-10), and it overlaps `TestFibVPPRefusesTableZeroPush` there in the refusal; what it adds is that the selected route's VPP state survives. Its red phase is forced by restoring table-0 push acceptance (`mplsfib.ValidateEntry` and `addLabelPushLocked`), which then writes over the BGP route in VPP. The system RIB's half (no best-change is emitted, because LDP does not decorate `bgp` or labeled routes and `rsvp-te` loses to `static` and `ebgp`) is proven in the release spec by `TestSysRIBDecoratesEligibleRoutesWithLDPBindings` and `TestRSVPTEAdminDistanceDefaultAndOverride` | |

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
| `vpp-mpls-push-keeps-selected-route` | `test/vpp/vpp-mpls-push-keeps-selected-route.ci` | AC-2 through the daemon: the VPP twin of the release spec's `test/ldp/push-keeps-labeled-system-rib-route.ci`. Built on the `vpp-mpls-push` fixture (a BGP labeled-unicast route for `10.30.0.0/24` label `100` reaching the VPP stub) with LDP configured as in `vpp-mpls-ldp-pop`; the stub log holds exactly one `ip_route_add_del_v2 is_add=true` for the prefix with labels `[100]` and no delete for it. Open at design: both existing fixtures run without an LDP neighbor, so how an LDP peer's binding for the FEC reaches the run is settled before this row is ready | |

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
- `internal/plugins/fib/vpp/fibvpp.go` - AC-1: `processEvent` raises the path-MTU warning for each change it installs or replaces whose `PathMTU` is above zero (`BestChangeEntry.PathMTU` is added by the release spec this one depends on)
- `internal/plugins/fib/vpp/mplsentry.go` - AC-1: `warnPathMTULocked` takes the path MTU and the identity to log (an in-label or a FEC) rather than a whole `mplsfib.Entry`, so the `(mpls-fib, entry)` path and the best-change path share the one per-writer `pathMTUWarned` flag
- `internal/plugins/fib/vpp/doctor_label.go` - AC-1: `pathMTUCodeMeta` and the `labelDoctorFindings` message speak of label entries that "a label source (RSVP-TE) asked for"; they also cover an RSVP-TE ingress route the system RIB selected
- `internal/plugins/fib/vpp/apply_test.go` - AC-1, AC-2: the two unit tests above
- `docs/architecture/mpls/mpls-kernel.md` - AC-1: the paragraph of "Label entries on VPP" that begins "VPP has no per-route MTU" ("VPP has no per-route MTU, so an entry's path MTU is not installed: the writer logs once") also names the best-change path

## Files to Create
- `test/vpp/vpp-mpls-push-keeps-selected-route.ci` - AC-2 through the daemon
- the compiled fixture driver the `.ci` runs as `le test fixture vpp/vpp-mpls-push-keeps-selected-route`, beside the drivers of `vpp-mpls-push` and `vpp-mpls-ldp-pop`; its path is named at design
- `internal/...` - [new feature file for the three leaves, written at design]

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
| 16 | Any changed source file referenced by existing doc source anchors? | Yes, for AC-1 and AC-2 so far: `docs/architecture/mpls/mpls-kernel.md` (declared by `mplsentry.go`) is in Files to Modify. `docs/research/vpp-deployment-reference.md` (declared by `fibvpp.go`) is unaffected by them: it records VPP process management and deployment, and AC-1 changes only which `fib-vpp` path raises the path-MTU warning. The three leaves' answer is written at design | DERIVED, do not answer from memory: `./le spec citation anchors spec plan/<this-spec>.md` lists them. A doc DECLARED by a changed file's `// Design:` header BLOCKS until named here; a doc that only `<!-- source: -->` mentions it is advisory. Naming it as unaffected, with the reason, satisfies the check |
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
