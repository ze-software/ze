# Spec: route-source-attribute

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | bgp |
| Release reason | Expose and unify an existing route-source identity; no current forwarding defect is established by this work. |
| Scope | config |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-09-06 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**What BIRD's `source` is, and why the owner asked for it.** BIRD gives every
route an attribute naming the protocol that imported it. Three properties define
it. It is read-only, so a filter matches on it and nothing assigns it. It is an
enum rather than a string. It is separate from the OSPF external route tag, and
it never reaches a packet. Measured on BIRD 2.14 on 2026-09-06: a filter carrying
the assignment `source = RTS_OSPF;` is refused at parse time with "This static
attribute is read-only.", the same filter carrying `if source = RTS_STATIC then
...` parses and runs, and `print source` on a static route writes
`SRC=(enum 30)1` to the log. The binary declares 19 `RTS_` symbols, among them
`RTS_OSPF_IA`, `RTS_OSPF_EXT1` and `RTS_OSPF_EXT2`, so BIRD spells a
within-protocol refinement as a value of the same enum. The parent session
measured 17 values in use on BIRD 2.15.1. That count is this spec's record of
that session's measurement, and it was not re-verified here.

**Ze already holds the attribute, in the place BIRD holds it.** `Path`
(`internal/core/rib/locrib/candidate.go`) carries a `Source` field typed
`redistevents.ProtocolID`, and the doc comment on the field already calls it the
numeric protocol identity. The type is a `uint16` whose zero is
`ProtocolUnspecified`, so `Path.Valid` refuses a path that names no source
(`internal/core/redistevents/events.go`). `Source` is half of `Path.key`, so a
route's identity in the Loc-RIB is its source and its instance. No config leaf
reaches it, and only the producing protocol writes it. That is BIRD's shape,
built. The first finding of this spec is that the Loc-RIB entry needs no new
field. The work is unifying the other spellings onto this one and giving an
operator a way to read it.

**The two other carriers the owner named, and what each should do.**
`RouteChangeEntry` (`internal/core/redistevents/events.go`) carries no source and
should not gain one. Its batch does: `RouteChangeBatch.Protocol` is a
`ProtocolID`, and the batch is declared as one (protocol, family) tuple, so every
entry in it shares one source by construction. The `Tag` precedent from commit
`2bc0594b08` therefore does not transfer. `Tag` moved to the entry because a tag
belongs to one route and a batch can hold several. A source belongs to the whole
batch. The second carrier is named `RedistRoute` rather than `RouteEntry`
(`internal/component/config/redistribute/route.go`). It holds the source twice
and as strings: `Origin` names the protocol and `Source` names the finer source,
with `bgp` and `ebgp` as the worked example in its own comment. Those two strings
are the spelling this spec has to resolve against `ProtocolID`.

**The attribute is derived and stays derived.** Three producers set `Path.Source`
from their own package-level registration: `install.go` in
`internal/plugins/ospf/spf`, `install.go` in `internal/plugins/isis/spf`, and
`default.go` in `internal/plugins/ospf`. The fourth path is the forked-plugin
boundary, and it is the strongest evidence that the value is not operator data.
`InsertForward` (`internal/core/rib/routeinstall/sink.go`) sends the protocol
NAME over RPC, and `resolveProtocol`
(`internal/component/plugin/server/dispatch_route.go`) resolves it back to this
process's `ProtocolID` by lookup, refusing a name the process did not register.
A `ProtocolID` is allocated by `RegisterProtocol` in `init()` order
(`internal/core/redistevents/registry.go`), so the number is process-local and
carries no meaning outside the process that allocated it. The boundary at which
the attribute is derived is the producer's own insert into the Loc-RIB, and the
boundary at which it is re-derived is `resolveProtocol`.

**The value set is a registry, not a hand-written enum.** Ten protocol names call
`RegisterProtocol` in the tree today: kernel, connected, static, as112, l2tp,
ipsec, ospf, isis, bgp and bmp. A second registry holds the finer set.
`RegisterSource` (`internal/component/config/redistribute/registry.go`) takes a
`RouteSource` with a `Name` and a `Protocol`, and BGP registers three names
against one protocol (`internal/component/bgp/redistribute/bgp.go`). That is
where Ze's internal and external BGP distinction lives, and BIRD's
`RTS_OSPF_EXT1` says the refinement belongs inside the source value set rather
than beside it. `ai/rationale/enum-over-string.md` names `redistevents` as Ze's
pattern for an extensible set, so the enum this spec proposes is the registered
`ProtocolID` widened to carry the refinement. It is not a fixed `enumeration` in
`internal/component/config/yang/modules/ze-types.yang`. A fixed YANG enum would
be a second declaration of a set the registry already owns, and adding a protocol
would then mean editing a central list (`ai/rules/principles.md`).

**A third spelling of the same value carries the BGP refinement as a bool.**
`Path.IsEBGP` (`internal/core/rib/locrib/candidate.go`) marks a BGP path learned
from an external peer, and its own comment says sysrib reads it to key the
distance override by protocol type. `bgpProtocolTypeFromPath`
(`internal/component/sysrib/sysrib.go`) reads exactly that pair and answers a
`routeaction.ProtocolType`. Folding the refinement into the source value removes
this field, its derivation, and the disagreement it was written to prevent.

**Three consumers exist today, and each reads the source as a string.** The first
is administrative distance: `effectivePriority`
(`internal/component/sysrib/sysrib.go`) looks the distance up in a
`map[string]int` keyed by the protocol-type name. The second is redistribution
policy: `ImportRule.Accept`
(`internal/component/config/redistribute/route.go`) compares `route.Source` and
`route.Origin` against the rule's `Source` string, and the leaf that feeds it is
a `string` validated by `redistribute-source`
(`internal/component/config/redistribute/yang/ze-redistribute-conf.yang`), not an
enumeration. The third is OSPF: `InjectExternal`
(`internal/plugins/ospf/redist_wiring.go`) takes the source as a `string`, and
`externalParams` matches it to pick the external LSA type and the metric. The
attribute is already load-bearing three times over, and the value that reaches
each consumer has been through a `ProtocolID` to name conversion on the way.

**No operator can read the source, and that is the one consumer this spec adds.**
Ze declares no `show` RPC over the Loc-RIB or the system RIB. The nearest is
`route-lookup` (`internal/component/cmd/show/yang/ze-cli-show-api.yang`), whose
own `ze:help` says Ze asks the kernel FIB, "so the answer is the route the kernel
picks and not the BGP RIB entry". `BestChangeEntry.Protocol`
(`internal/component/sysrib/events/events.go`) carries the name to the FIB
plugins as a `string` in JSON, and no CLI renders it. BIRD renders the source in
`show route all`, verified here as the line `Type: static univ` on a static
route. A `show` that names the source of each installed route is the consumer
that makes the unification visible to the person the attribute exists for.

**The distance container is a hand-written copy of the source set, and it is the
fifth spelling.** `internal/component/sysrib/yang/ze-rib-conf.yang` declares six
leaves under `rib/distance`: connected, static, ebgp, ospf, isis and ibgp. Its
own description calls the container the one declaration of every protocol's
administrative distance, and it is. Nothing else declares a distance. It is not
one declaration of the source set. Ten protocols register a `ProtocolID` and six
have a distance leaf, so a kernel, as112, l2tp or ipsec route reaches
`effectivePriority` with no entry in the map and falls back to the stamped
incoming priority. The spec must decide whether `source` unifies with the
distance keys or duplicates them. The evidence points at unification: the
distance container keys on the same concept, spells it as a string, and
enumerates a subset by hand, which is the second-declaration failure
`ai/rules/principles.md` names. Unification means the distance leaves derive from
the registry rather than being written, and it means each newly covered protocol
gains a default an operator can see.

**What this spec must decide, and what it must not.** The design owes four
answers. Whether the refinement (`ebgp`, `ibgp`, and later an OSPF external
class) becomes a value of the registered set or stays a separate registry beside
it. Whether `RedistRoute.Origin` and `RedistRoute.Source` collapse into one
`ProtocolID`, and what happens to a config-only source name that no producer
registers, which the comment on `WouldLoop`
(`internal/core/redistevents/registry.go`) documents as a live case. Whether the
`distance` leaves derive from the registry. What the operator-facing name of the
attribute is, given that the numeric value is process-local, so only the name can
be published. Nothing here changes what an operator can write. A leaf that sets
the source would be a different feature, and BIRD refuses it.

**Boundary.** This spec owns the source attribute only. The static route group
restructure belongs to the spec named spec-static-routes-take-the-bgp-group-shape,
written in parallel with this one, and so does route preference. This spec must
not design either, and it must not add a preference leaf or a group leaf. In the
other direction, that spec must not restate the source value set, the
`ProtocolID` registry, or the `distance` leaves. It takes the source attribute as
this spec defines it. The two meet at the static plugin's registration, which
already supplies both a `ProtocolID` and a `RouteSource`.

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
