# Spec: bgp-peer-active-and-offered-counts

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | bgp |
| Release reason | Post-release: Thomas deferred both counts on 2026-12-14 ("we will deal with the other number another time", typed). The release ships the Junos state cell with `-` in the active position and no `routes-offered`, which the fourth 2026-12-14 row of `docs/architecture/api/commands.md` requires until Ze counts them, so no shipped feature fails to work as advertised without this work (`ai/META-DECISIONS.md`, "Release scope") |
| RFC gaps | - |
| Depends | `spec-cli-command-rationalization-show-bgp-peer` (ships the `show bgp peer` rows, the compact rows of `show bgp \| summary`, `routes-received` and the state cell this spec fills) |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-15 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Two per-peer BGP route counts that Thomas set aside on 2026-12-14 while settling the state cell of `show bgp | summary`:

1. **The active count.** The number of the peer's routes that are the selected best path. It is the first number of the Junos `State|#Active/Received/Accepted/Damped` state cell, which Ze's cell shows as `-` until Ze counts it (the fourth 2026-12-14 row of `docs/architecture/api/commands.md` forbids "a number in the active position before Ze counts active routes").
2. **`routes-offered`.** The number of routes Ze would send the peer before export policy, beside `routes-sent`, the count after it. Thomas first asked for this outgoing pair ("Do you also want the same pair for routes going out: yes", typed), then deferred it with the active count.

The record of the rulings is `plan/records/ruling-cli-structured-tree-and-pipes.md`, its last section ("the state cell of `show bgp | summary` takes the Junos form"). The release spec that shipped `routes-received` and the cell is `spec-cli-command-rationalization-show-bgp-peer` (closed; durable design in `docs/architecture/api/commands.md` and `docs/architecture/behavior/fsm-established.md`).

This is a skeleton. No design is chosen or approved. The open question is **where each count is produced**. The findings below are where a design starts, not a chosen mechanism.

### Findings to start from

| # | Finding | Source |
|---|---------|--------|
| F-1 | Thomas rejected counting in the RIB through marked withdrawals and a new engine-to-RIB message: "keep a counter on the peer do not use the rib - too complex" (typed). That answer was given while settling the received count, and it replaced his earlier "A" for `routes-offered` (the RIB counting from the writer's answers to the routes it offers, with the reactor marking its export refusals on the routes that skip the RIB). A design that brings back either RIB-marking mechanism must say how it differs from what he rejected | the ruling record, last section; the release spec, Key Design Decisions |
| F-2 | The RIB already holds, per destination and family, the selected best path and the peer that owns it (an interned peer index). Today a peer's winners can be counted only by walking every record, which the release spec set aside because `show bgp \| summary` would read every route on every call; the one existing per-peer walk (`purgeBestPrevForPeer`) is documented as a cold-path cost of O(table size) | `internal/component/bgp/plugins/rib/rib_bestchange.go`; the release spec, Existing Mechanisms, "The RIB's selected best-path store" |
| F-3 | "Active" on Junos is a per-table count of routes active in the routing table. Ze has a BGP best path (`bgp-rib`'s selection), a cross-protocol unified Loc-RIB that `bgp-rib` mirrors its winners into (`internal/core/rib`), and the system RIB (`internal/component/sysrib`). Which selection the active count follows is open | the 2026-12-14 `## Facts` row on `show bgp summary` in `docs/architecture/api/commands.md`; `internal/component/bgp/plugins/rib/README.md` |
| F-4 | The routes Ze sends a peer reach it by more than one path: the RIB's selected dispatch (the writer runs the destination's export policy and answers each route written, unchanged, held back or suppressed), the direct rail (a producer with `rib { to disable }`, and an origin NLRI with a path identifier toward an ADD-PATH peer, which skip the RIB's election and meet the same export chain), and the route-server forwarding path for `bgp-rs` clients. A count before export policy taken in the RIB alone misses the last two, which is why the RIB option needed export-denial carriers for direct-rail writes | the release spec, Existing Mechanisms, rows on the selected dispatch, the export gates and the Adj-RIB-Out; `docs/architecture/api/architecture.md`, the 2026-12-04 and 2026-12-08 `rib` rows |
| F-5 | The reactor emits an RFC 8671 pre-policy Adj-RIB-Out event (each destination's candidate UPDATE before export policy) only while a subscriber such as BMP asks, and the two forwarding paths emit it for no withdrawal, so as it stands it cannot keep a count that goes down | the release spec, Existing Mechanisms, "The RFC 8671 pre-policy Adj-RIB-Out event" |
| F-6 | `routes-received` is produced by the peer session as the size of an exact route set, so a re-announcement and a withdrawal of a route never sent move nothing. The same exactness is owed to both counts here: a count a re-announcement moves is not a count of routes | the release spec, Key Design Decisions; the fourth 2026-12-14 row forbids, for the received count, "one a re-announcement or a withdrawal of a route never sent can move" |

### Open questions

| # | Question |
|---|----------|
| Q-1 | Where is the active count produced: in the RIB, which owns best-path selection, as a per-peer count moved on each best-path change; or elsewhere? |
| Q-2 | Does "active" mean the BGP best path, or the route the cross-protocol selection installs (F-3)? |
| Q-3 | Where is `routes-offered` produced, covering every path a route takes to the peer (F-4), with Thomas's rejection of the RIB-marking mechanisms (F-1) standing? |
| Q-4 | What does each count cost per route and per peer, and is it kept for every peer, as the received set is, or only on request? |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform boundaries and registration
  → Constraint: a count produced in one component and shown by another crosses a boundary that survives a process split; a plain Go call into another component does nothing when the plugin runs external, and what crosses is a self-contained value.
- [ ] `docs/architecture/api/commands.md` - `## Design decisions`, the fourth 2026-12-14 row; `## Facts`, the Junos `show bgp summary` row
  → Decision: the cell's active position reads `-` until Ze counts active routes; the received count is exact and taken before import policy.
- [ ] `docs/architecture/plugin/rib-storage-design.md` - primary design doc of `bgp-rib`, where a RIB-produced active count would live
  → Constraint: the RIB's selected output owes the order of one prefix; a count moved by selection must follow the same per-prefix order.
- [ ] `docs/architecture/bgp/structural-forwarding.md` - `## Design decisions`, the 2026-12-01 refusal-accounting row
  → Constraint: the precedent for per-peer counting puts no work on accepted routes; a count design states its per-route cost the same way.
- [ ] `plan/records/ruling-cli-structured-tree-and-pipes.md` - last section
  → Decision: Thomas deferred the active count and `routes-offered`; he rejected the RIB-marking mechanisms as "too complex".
- [ ] `docs/architecture/behavior/fsm-established.md` and `docs/architecture/api/commands.md` (durable design from `spec-cli-command-rationalization-show-bgp-peer`, closed) - received route set, peer rows, state cell
  → Constraint: this spec fills what that spec ships as `-` and leaves out; it changes none of `routes-received`, `routes-accepted` or `routes-sent`.

**Key insights:**
- Both counts are per peer, shown on every `show bgp peer` row and every compact row of `show bgp | summary`, beside the counts the release ships.
- Where each count is produced is the whole design question; nothing here answers it.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/plugins/rib/rib_bestchange.go` - `bestPrevStore` keeps the selected best path per destination (one record per prefix for a CIDR family, one per route key otherwise); `bestPrevRecord` holds the packed winner, its path identifier and attribute fingerprint; `purgeBestPrevForPeer` walks every shard to drop a peer's records, documented as an O(table size) cold-path cost. No per-peer count of these records is kept.
- [ ] `internal/component/bgp/plugins/rib/rib_commands.go` - `statusWithPrefixCounts` answers per-peer rows with `in` (Adj-RIB-In size, per family when scoped) and `out` (Adj-RIB-Out size), which the peer command writes as `routes-accepted` and `routes-sent`; it reads the selected table only for its table-wide figures.
- [ ] `pkg/plugin/rpc/selected.go` - `SelectedRouteOutcome` is the writer's receipt for each selected route the RIB offers a destination: written, suppressed, absent, stale revision, unchanged, held back.
- [ ] `internal/component/bgp/reactor` - `egressGate`, `ForwardUpdate`, `runEgressPolicyChainForPeer` and `emitPrePolicyAdjRIBOut` located by symbol only; their behaviour is taken from the release spec's Existing Mechanisms and is to be read whole in the design phase.

**Behavior to preserve:**
- `routes-received`, `routes-accepted` and `routes-sent` keep their meaning and producers.
- The state cell keeps its Junos form; damped stays `0`.
- A count Ze cannot answer is shown as `-`, never `0` (the release spec's S-3).

**Behavior to change:**
- The active position of the state cell shows the peer's active count.
- Each peer row and compact row gains the active count and `routes-offered`.

## Existing Mechanisms (MANDATORY)

Verdicts are conditional: the design (Q-1 to Q-3) decides which rows it extends.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The RIB's selected best-path store | `internal/component/bgp/plugins/rib/rib_bestchange.go` (`bestPrevStore`, `bestPrevRecord`, `purgeBestPrevForPeer`); the release spec's Existing Mechanisms | Holds the selected best path per destination and family with its owning peer; a peer's winners can be counted only by walking every record | A RIB-produced active count would extend it: a per-peer tally moved where a record is inserted, replaced or removed, never a walk on each `show`. Candidate for Q-1 |
| The cross-protocol selections | `internal/core/rib` (the unified Loc-RIB `bgp-rib` mirrors into); `internal/component/sysrib` | Select the route installed across protocols | Extends only if Q-2 answers "active in the routing table"; otherwise does not apply |
| The RIB's per-peer status counts | `internal/component/bgp/plugins/rib/rib_commands.go` (`statusWithPrefixCounts`); the peer command's reader of `show bgp rib \| status` (release spec) | Answers `in` and `out` per peer, scoped by family, which the peer command writes as `routes-accepted` and `routes-sent` | A RIB-produced active count would extend this answer with one more per-peer figure, carried to the peer rows by the same reader and scoped by `\| limit family` as `in` is |
| The RIB's selected dispatch and the writer's outcomes | `internal/component/bgp/plugins/rib/rib_selected_dispatch.go` (`selectedDispatch`); `pkg/plugin/rpc/selected.go` (`SelectedRouteOutcome`) | The RIB offers each destination its selected routes; the writer runs export policy and answers each one, `suppressed` when policy denied it | The RIB-side candidate for `routes-offered` (Thomas's earlier "A"): counting offered routes from these answers covers only RIB-selected routes (F-4). Not chosen; F-1 stands against the marking it needed for the rest |
| The export gates outside the RIB | `internal/component/bgp/reactor` (`egressGate`, `ForwardUpdate`, `runEgressPolicyChainForPeer`) | Run the destination's export chain on direct-rail writes and on route-server forwarded routes | Any `routes-offered` design counts here too, or states why these routes are not offered (F-4). A reactor-side count would extend these gates |
| The RFC 8671 pre-policy Adj-RIB-Out event | `internal/component/bgp/reactor` (`emitPrePolicyAdjRIBOut`); `docs/guide/bmp.md` | Emits each destination's candidate UPDATE before export policy while a subscriber asks; no withdrawal on the forwarding paths | Candidate for `routes-offered` (option B in the release work): it would need withdrawals emitted and a permanent subscriber to keep a count that goes down (F-5) |
| The peer session's exact received set and its publication | `internal/component/bgp/reactor` (`prefixCounts`, `sessionPrefixCounts`); `internal/component/plugin/types_bgp.go` (`PeerInfo`) | Keeps an exact per-family set of received route identities for every peer and publishes its size to the peer snapshot without a lock | The model a reactor-side count would follow (F-6): an exact set or tally owned by the session, published per family to the snapshot. Extends only if Q-1 or Q-3 places a count in the reactor |
| The state cell and the peer rows | the release spec, AC-7 and `### Open design` | Draw `-/received/accepted/0` and carry `routes-received`, `routes-accepted`, `routes-sent` | Extends: the active position and the rows take the new counts; the cell's form is unchanged |

## Design documents

Not filled at skeleton. `./le spec design documents spec plan/post-release/features/spec-bgp-peer-active-and-offered-counts.md` derives the pages from `## Subsystems changed`, which the design phase settles once Q-1 and Q-3 name the producers.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| [page] | [section heading] | [what derived it] | "[verbatim span]" | [agrees / departs] | [why] |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `show bgp peer` and `show bgp | summary`, on every interface the command registry serves.

### Transformation Path
1. The producer of each count: open (Q-1, Q-3).
2. The peer command writes the counts onto each row and the cell, as it writes `routes-received` and `routes-accepted`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| RIB plugin or engine to the peer command | open: the RIB status answer, or the peer snapshot | No |

### Changed-Wire Census

**Search evidence:** [written in the design phase, once Q-1 and Q-3 name the carriers]

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| [format] | [role] | [source site] | [search finding] | [change or preserve] |

### Integration Points
- [written in the design phase]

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
| A-1 | Both counts are exact counts of routes, not event tallies | the fourth 2026-12-14 row's rule for the received count; F-6 | a re-announcement inflates the count | design review against the row | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A `routes-offered` produced on one outgoing path only undercounts route-server clients and direct-rail routes | a route-server client whose `routes-offered` is below its `routes-sent` | count on every path, or state the exclusion in the design |
| R-2 | A per-route cost on the selection or send hot path | allocation or CPU in the RIB or writer benchmarks | the design measures it, as the received set's cost was estimated |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Operator-visible counts in `show bgp peer` and `show bgp \| summary` are wrong; no route is sent or withdrawn differently |
| How is it reverted? | Single commit revert |
| Who else touches this path? | The RIB's best-path and selected-dispatch work, the reactor's export gates, BMP's pre-policy event |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `show bgp \| summary` | → | [producer of the active count, open] | [written in the design phase] |
| `show bgp peer` | → | [producer of `routes-offered`, open] | [written in the design phase] |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | An established peer has sent 10 routes, 8 accepted, of which 5 are the selected best path | `show bgp \| summary \| text` shows that peer's state cell as `5/10/8/0` | Damped stays `0`: Ze does no route flap damping |
| AC-2 | Same peer | Its row of `show bgp peer` and its compact row of `show bgp \| summary \| json` carry the active count as a number (working name `routes-active`, settled in design) beside `routes-received` and `routes-accepted` | None: every peer row carries it once the count exists |
| AC-3 | A second peer starts announcing a better path for 3 of the first peer's 5 winners | The first peer's active count reads 2 and the second peer's rises by 3; re-announcing an unchanged route moves neither | None |
| AC-4 | An established peer to which Ze would send 20 routes, 6 of which its export policy denies | Its row carries `routes-offered` 20 beside `routes-sent` 14 | None |
| AC-5 | A route-server client, and a peer receiving direct-rail routes | The routes the route server forwards, and the direct-rail routes, are counted in `routes-offered` as they are in `routes-sent` | A path the design shows is never "offered" may be left out, named in the design and the docs |
| AC-6 | `show bgp peer \| limit family ipv4/unicast` | The active count and `routes-offered` count only that family, as `routes-accepted` does | None |
| AC-7 | The producer of a count is not loaded or does not answer | The count's position in the cell shows `-` and the structured row leaves the field out, so the operator reads "unknown" | `-` is the honest answer when the count is unknown (the release spec's S-3) |
| AC-8 | The peer session goes down and comes back | Both counts restart from the routes of the new session | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Reads `show bgp \| summary` to see how many of a peer's routes are in use | producer (open) → peer command → state cell | [written in the design phase] |
| 2 | Reads `show bgp peer edge1` to see how much export policy filters toward a peer | producer (open) → peer command → row | [written in the design phase] |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| [written in the design phase] | | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| N/A | the feature takes no numeric input | | | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| [written in the design phase] | `test/plugin/` | AC-1 to AC-8 through `show bgp peer` and `show bgp \| summary` | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N/A | | | No wire-visible change: the counts are local display | |

## Subsystems changed
- `internal/component/bgp/plugins/cmd/peer` - the peer rows and the state cell carry the two counts
- `internal/component/bgp/plugins/rib` - candidate producer of the active count (Q-1); confirmed or replaced in the design phase, with the reactor (`internal/component/bgp/reactor`) the other candidate for either count

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | [design] | |
| YANG validation constraints | [design] | |
| YANG custom validators | [design] | |
| CLI commands/flags | No | existing commands gain fields |
| CLI grammar (keyword before value) | N-A | no new command |
| Editor autocomplete | N-A | no new command |
| Functional test for new RPC/API | Yes | AC-1 to AC-8 |
| Pipe completeness | Yes | the fields pass through the existing pipes |
| Env var registration | N-A | no new config |
| Doctor check for runtime dependencies | N-A | no new runtime dependency |
| Doctor code per problem class | N-A | no new refusal or log line |
| Prometheus counters/metrics | [design] | |
| BGP family surface (new SAFI / capability / attribute) | N-A | no new family |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | [design] | |
| 3 | CLI command added/changed? | Yes | the command reference's `show bgp` rows |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md`: the fourth 2026-12-14 row's "a number in the active position before Ze counts active routes" stops binding once the count exists |
| 16 | Any changed source file referenced by existing doc source anchors? | [derived in design] | |

## Design presentation

### What changes

[Written in the design phase]

### Before and after

[Written in the design phase]

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| [design phase] | |

### Documents departed from

[Written in the design phase]

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Q-2: what "active" means | (a) the BGP best path; (b) the route the cross-protocol selection installs | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- [written in the design phase]

## Design Insights

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|

## Known Limitations
- [Written in the design phase]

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
- [ ] AC-1..AC-8 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path internal/component/bgp/plugins/cmd/peer/`, the producer packages the design names, and the functional tests the design names under `./le test bgp plugin`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)
