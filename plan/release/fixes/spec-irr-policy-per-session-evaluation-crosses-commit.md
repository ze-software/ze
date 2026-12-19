# Spec: irr-policy-per-session-evaluation-crosses-commit

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | config |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Plugin import filters ship in the first release. A commit that changes two parts of an import policy can let in a route that neither the old nor the new configuration accepts, and the route stays. |
| RFC gaps | - |
| Depends | plan/release/fixes/spec-irr-policy-per-session.md |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-19 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Problem.** BGP judges a received UPDATE by a chain of filters. It takes the
session's chain once, before the first filter runs. A plugin filter later in
that chain answers from the configuration the plugin holds when it is asked. If
a commit completes between those two moments, one route is judged partly by the
old configuration and partly by the new one. It can then be accepted although
neither configuration accepts it.

**Example.** `acme-check` is a third-party filter that runs in its own process.
AS-LON does not hold `198.51.100.0/24`. The policy statement `NO-TEST-NETS`
rejects that prefix. Peer `london` starts with:

```
session { irr { as-set AS-LON; } }
filter { import { filters [ acme-check:origin bgp-filter-irr ]; final accept; } }
```

One commit takes the peer out of IRR filtering and adds the statement:

```
session { irr { enable disable; } }
filter { import { filters [ acme-check:origin bgp-filter-irr NO-TEST-NETS ]; final accept; } }
```

1. An UPDATE for `198.51.100.0/24` arrives. BGP takes the old chain, and the route waits in the queue of `acme-check`.
2. The commit applies and completes. The IRR filter now holds only the new configuration.
3. `acme-check` accepts. BGP asks the next member of the old chain, `bgp-filter-irr`. It answers from the new configuration, where the peer is opted out, so the route passes.
4. The old chain holds no `NO-TEST-NETS`, so the route is accepted.

The old configuration rejects this route through the IRR filter. The new one
rejects it through `NO-TEST-NETS`. The route stays until the peer sends it
again, because an ordinary import policy change does not judge accepted routes
again.

**Source.** `plan/release/fixes/spec-irr-policy-per-session.md` accepts this gap
as risk R-6 and choice C-2, and promises this spec. Option (a) of C-2 reads:
"accept it here, document it, and fix it for all those filters in a spec of its
own, written before this one closes". Thomas, 2026-12-19: "approved, number form
removed now, C-2 option a". That places the work here. It chooses no design.

**Goal.** A received route is accepted only when one configuration accepts it
whole. This holds for every import filter that a plugin judges from its own
configuration, in Ze or third-party, in the daemon or in its own process. It
holds across a commit and across a rollback.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/behavior/peer-lifecycle.md` - "Captured-session admission stops", "Configuration restore admission", "In-place import invalidation"
  → Constraint: a receipt proves that no admission is active on one session. It proves nothing about subscribers or writers downstream
  → Constraint: a pause is bounded by the transaction deadline and by the session's live HoldTimer, less a reserve
- [ ] `docs/architecture/config/transaction-protocol.md` - "Completion", "Rollback ordering", "Operation commit"
  → Constraint: `config-complete` goes to each participant of the transaction that declared it, and only to those
  → Constraint: an operation owner can refuse at operation commit, and the transaction then rolls back
- [ ] `docs/architecture/core-design.md` - "Policy Filter Chain", and the Design decisions rows of 2026-11-30 and 2026-12-01 on the peer list and on live changes
  → Constraint: no wait for a plugin under the reactor lock `r.mu`. That is the deadlock the 2026-11-30 row removed
  → Constraint: a neighbor that can apply its change live keeps its session
- [ ] `docs/architecture/api/process-protocol.md` - "Export filter definition change"
  → Constraint: the export side judges sent routes again after a commit. An ordinary import policy change has no such step
- [ ] `docs/plugin-development/protocol.md` - "The filter-update batch"
  → Constraint: this is a published contract for third-party filters

**Key insights:**
- BGP runs the whole import chain inside one admission of the session, so an existing counter already says whether an evaluation is running.
- The live restore already waits for that counter. An ordinary commit does not.
- A wait in BGP is half of the fix. The filter must also keep its old configuration until the wait ends, and only the IRR filter is designed to.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/reactor/filter_ordered.go` - `runIngressPolicyChainMeta` copies `settings.ImportPolicy` under the peer lock, releases the lock, then runs the chain. Nothing reads the policy again before the result is used
- [ ] `internal/component/bgp/reactor/session_read.go` - one read loop per session runs an UPDATE between `beginFrameAdmission` and `endAdmission`, so a session has at most one import evaluation at a time
- [ ] `internal/component/bgp/reactor/session_coalesce.go` - merges consecutive IPv4 unicast UPDATEs with equal attributes before the chain runs, inside the same admission
- [ ] `internal/component/bgp/reactor/peer_settings_apply.go` - `swapPeerJournaledWithGraphDiff` publishes an ordinary import policy change on a running session without a pause. A change that removes the last accepting import policy goes through `swapImportFalling`, which pauses
- [ ] `internal/component/bgp/reactor/session_flow.go` - `PauseAdmission` closes the session's admission and waits until none is active
- [ ] `internal/component/bgp/reactor/restore_admission.go` - `HoldRestoreImports` selects the peers whose running or candidate chain names an affected plugin, pauses them, then waits for delivery, subscribers and writers
- [ ] `internal/component/bgp/reactor/source_policy_reload.go` - `prepareImportInvalidation` pauses one session and waits for its receive frontier inside an ordinary commit
- [ ] `internal/component/bgp/reactor/reactor_filter_events.go` - `onFilterDefinitionChanged` acts on export policies only
- [ ] `internal/component/bgp/policychain/external.go` - `judgeExternal` asks a plugin filter when the chain reaches it. The filter's `on-error` decides a failed call
- [ ] `internal/component/plugin/ipc/filter_slot.go` - `CallFilter` calls a filter in the daemon directly, and queues the route for any other
- [ ] `internal/component/plugin/ipc/filter_batch.go` - the queue and its bound
- [ ] `internal/component/plugin/ipc/filter_batch_bytes.go` - `exchange` splits a batch that does not fit one message
- [ ] `internal/component/plugin/server/reload_tx.go` - `sendTransactionReceipt` sends `config-complete` to the participants one after another, in the order of their names
- [ ] `internal/component/plugin/server/restore_reload.go` - `restoreCutover` takes the import hold, for a restore only
- [ ] `internal/component/config/transaction/orchestrator.go` - the operation path runs verify, apply, the restore cutover, then the commit round
- [ ] `internal/component/config/transaction/solver.go` - `placeZone3Nodes` puts section applies before the operations that start a session
- [ ] `internal/component/bgp/filterapi/definition_notice.go` - `DefinitionTx.Apply` installs a filter plugin's new configuration at `config-apply`
- [ ] `internal/component/bgp/plugins/role/config_tx.go` - one user of it: the filter judges by the new configuration at once

**How long a route can wait.** For one filter in its own process:

| Step | Bound |
|------|-------|
| Wait for a place in the queue | 5 seconds, then the call fails |
| Routes in the queue | 256, `filterQueueDepth` |
| Routes in one exchange | 64, `rpc.FilterUpdateBatchMax`. A batch too large for one message becomes several exchanges |
| One exchange | 5 seconds, `rpc.FilterUpdateTimeout` |

A full queue behind a running exchange is five exchanges, so 25 seconds when no
batch is split. Each more filter of that kind in the chain adds its own wait. A
call that times out is a failure, not an accept: the route goes on only if that
filter declared an `on-error` that lets it.

**The gap is wider than the source spec states.** The source spec describes a
replaced chain and one UPDATE. The code shows two more cases:

1. **The chain does not have to change.** A chain holds two plugin filters, A then B. One commit tightens A and loosens B. A route that A judged before the commit and B judges after it passes both. Neither configuration accepts it. `Policy.SameDecisions` sees no change here, because the change is inside the plugins.
2. **Most filters have the gap during the whole apply.** A filter that installs its configuration at `config-apply` answers from it at once, while BGP still runs the old chain. Every UPDATE judged between the two applies can be accepted wrongly, with no slow filter needed. The source spec closes this for the IRR filter alone, by keeping each configuration in play until `config-complete`.

The plugins in the tree that declare a filter for imports and answer it
themselves are `bgp-filter-irr`, `bgp-filter-family`,
`bgp-filter-remove-private-as`, `bgp-filter-community`, `bgp-role` and
`bgp-gr`. Which of them can refuse a route, and which only change one, is not
established (Q-3). A policy statement has no gap of its own: it is compiled into
the chain BGP took.

**Behavior to preserve:**
- A commit that changes an import policy keeps the session up.
- Peers whose policy the commit does not touch keep processing UPDATEs.
- The live restore's hold, its deadlines and its fail-closed outcome.
- An accepted UPDATE takes no new lock and makes no new allocation when no commit runs.

**Behavior to change:**
- A route is no longer accepted on answers taken from two configurations.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Session admission counter | `internal/component/bgp/reactor/session_flow.go` `beginFrameAdmission`, `endAdmission`, `PauseAdmission` | Counts the running evaluation of a session and lets a caller stop the next one and wait for this one | extends: candidates A and B both start from it |
| Restore import hold | `internal/component/bgp/reactor/restore_admission.go` `HoldRestoreImports` | Selects the affected peers by the plugins their chains name, and drains them during a restore | extends: its selection and its drain of evaluations are what an ordinary commit lacks. This gap does not need its wait for subscribers and writers |
| Import invalidation | `internal/component/bgp/reactor/source_policy_reload.go` `prepareImportInvalidation`, `CheckSourcePolicyTx` | Pauses one session in an ordinary commit, and refuses the commit when the budget is spent | extends: the precedent for a bounded wait inside a commit |
| Restore cutover | `internal/component/plugin/server/restore_reload.go` `restoreCutover`, `RestoreBGPAdmission` | Lets the server take a BGP hold after every apply and release it when the outcome is known | extends: a place for the wait that does not depend on the BGP plugin being in the transaction |
| Configurations in play | `plan/release/fixes/spec-irr-policy-per-session.md`, "While a commit applies" | The IRR filter is to ask every configuration in play until `config-complete`. Designed there, and not in the code read on 2026-12-19 | extends: the other half of the fix. A filter without it keeps the gap whatever BGP waits for |
| Completion receipt | `internal/component/plugin/server/reload_tx.go` `sendTransactionReceipt` | Tells each declared participant the final decision | extends: the wait must end before the first receipt leaves |
| Export reconciliation | `docs/architecture/api/process-protocol.md`, "Export filter definition change" | Judges the sent routes again after the commit | does not apply: it works on routes Ze sent, and this gap is in what Ze accepts |
| Re-admission | `internal/component/bgp/plugins/filter_irr/readmit.go` | Asks a peer again for prefixes the IRR filter rejected | does not apply as it is: it recovers routes that were refused, and this gap accepts them |

## Candidate designs

None is chosen. Candidate A is the mechanism that option (b) of C-2 named:
"make BGP wait, in this work, for import evaluations that began on a replaced
chain before a commit completes".

| # | Candidate | How it works | What it costs |
|---|-----------|--------------|---------------|
| A | BGP waits | After the new chain is published, the commit waits until each evaluation that began before has ended. Only then can a filter drop its old configuration. A rollback waits the same way | A slow third-party filter delays every commit that touches its peers, by up to the bounds above. That can exceed BGP's 30-second apply budget, so a timeout needs an outcome (Q-4). `PauseAdmission` also stops new UPDATEs of the peer during the wait. A wait that counts only the evaluations already running is new code |
| B | BGP judges again | BGP notes the configuration generation when an evaluation starts. If the generation moved before the result is used, BGP drops the result and runs the current chain | The commit never waits. An UPDATE that crosses a commit is judged twice, so a filter's counters and held prefixes see it twice. The generation must move before the first `config-complete`, and for commits where BGP itself does not take part. Commits in quick succession need a bound on the repeats |
| C | Each question names its configuration | `filter-update` carries the generation the chain came from, and the filter answers by that configuration | Closes the gap inside a chain with no wait and no second run. It changes the published protocol. Every filter, third-party included, keeps old configurations until BGP says that none is in use, which needs the counting of candidate A |
| D | BGP refuses and asks again | An evaluation that crossed a commit is refused, and BGP sends a ROUTE-REFRESH | No wait and no second run. A peer without the route refresh capability loses the route until it sends it again, so a correct route can go missing |

A and B close the gap only for a filter that keeps its old configuration until
`config-complete`. A design with A or B therefore also decides how the other
filters get that (Q-2).

## Open questions

| # | Question | What settles it |
|---|----------|-----------------|
| Q-1 | Where does the wait or the generation live: in BGP's apply, in BGP's operation commit, or in the plugin server before the first receipt? | BGP's own `config-complete` is too late: receipts go in name order, so a filter named before `bgp` has already dropped its old configuration. Trace which commits reach a filter plugin and not BGP |
| Q-2 | How does every other filter keep its old configuration until the commit completes: in each plugin, or once in the SDK's `ConfigTx`? | Read `sdk.ConfigTx` and each plugin in the list above. An SDK answer also reaches third-party filters written in Go |
| Q-3 | Which of those filters can accept a route that both configurations refuse? | Read each evaluator. One that only changes a route can still mix two configurations in one result |
| Q-4 | What happens when the wait runs out: the commit is refused, or it completes and the late evaluation is refused? | Product behavior for an operator whose third-party filter hangs. Search the rulings and pages first, then present it to Thomas with its cost. Ending the session would go against the 2026-12-01 row of `docs/architecture/core-design.md` |
| Q-5 | Can the wait deadlock: BGP waits for an evaluation, that evaluation waits for a plugin, and that plugin waits for the commit? | Read how the SDK serializes `filter-update` with the config callbacks, in the daemon and in a process. `onFilterDefinitionChanged` documents one such cycle and avoids it |
| Q-6 | What becomes of an evaluation on a session that the commit removes or restarts? | Trace `completeRemovals` and the session end. Its result must not reach the Adj-RIB-In of the next session |
| Q-7 | Does the export side need the same work? | Sent routes are judged again after a commit when the plugin announces its change. Check a third-party filter that announces nothing |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A received UPDATE, read by the session's read loop.
- A configuration commit or rollback, run by the transaction coordinator.

### Transformation Path
1. The read loop opens an admission. BGP takes the import policy and runs its chain.
2. Each plugin member is asked in turn, in the daemon or through the queue of its process.
3. Meanwhile the transaction applies: filter sections first, then the BGP operations that publish the new chain.
4. The commit round runs, then `config-complete` goes to each participant.
5. The chain ends on the members of step 1, with answers from whichever configuration each plugin held when asked.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ Plugin, routes | `filter-update`, typed slot or batched message | No |
| Engine ↔ Plugin, configuration | `config-apply`, `config-rollback`, `config-complete` | No |

### Changed-Wire Census

(fill during design: candidate C changes `filter-update`, the others change no message)

### Integration Points
- (fill during design)

### Architectural Verification

(fill during design)

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Every import evaluation of a received UPDATE runs inside an admission | `runIngressPolicyChainMeta` has one caller, `notifyOneMessage`, and both readers open an admission first | A wait on the counter would miss an evaluation | A test that holds a filter and reads the counter on each reader | unvalidated |
| A-2 | A commit applies a filter's section before BGP publishes the new chain | `placeZone3Nodes`; A-5 of the source spec | The new chain could also meet an old filter configuration | The planner unit case the source spec plans | unvalidated |
| A-3 | A commit can change a filter plugin's configuration without BGP in the transaction | Participants come from the roots that changed, and a third-party filter can own its root | Q-1 is simpler: BGP is always there to wait | A reload test with a third-party filter that owns a root | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A filter that hangs blocks commits, the commit that removes that filter included | A commit takes tens of seconds | A bounded wait with a stated outcome (Q-4) |
| R-2 | A pause during a long wait lets the HoldTimer expire | Sessions drop at commit | `PauseAdmission` already refuses a pause the HoldTimer cannot cover |
| R-3 | The gap closes for the IRR filter and stays for the others | A test that covers only `bgp-filter-irr` | AC-4 covers each filter by name |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Commits hang or are refused, sessions drop at commit, or the gap stays open |
| How is it reverted? | (fill during design: depends on whether the protocol changes) |
| Who else touches this path? | `spec-irr-policy-per-session`, `spec-config-restore-filter-inputs` (its hold is extended here), `spec-irr-filtering-both-directions` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `commit` while an UPDATE waits in a separate-process filter | → | the guard this design adds to the import evaluation | `test/reload/import-evaluation-crosses-commit.ci` |

## Acceptance Criteria

Known so far. The design adds the outcome of a wait that runs out (Q-4).

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | The example in the Task, with `acme-check` holding its answer until the commit completes | `198.51.100.0/24` is refused and stays out of the Adj-RIB-In. In the same test a prefix of AS-LON that `NO-TEST-NETS` lets pass is accepted, and it waited across the commit in the same way | The second prefix: both configurations accept it |
| AC-2 | The same commit, refused by a later participant and rolled back while the UPDATE waits | The route is judged whole by the previous configuration | Routes the previous configuration accepts |
| AC-3 | A chain of two plugin filters that the commit does not change. The commit tightens the first and loosens the second while a route waits between them | The route is accepted only when the old pair or the new pair accepts it | Routes that one configuration accepts whole |
| AC-4 | AC-1 or AC-3 with each filter in the tree that judges imports from its own configuration, in the daemon and in its own process | Each gives the same result as the IRR filter | Routes that one configuration accepts whole |
| AC-5 | A third-party filter built on the public SDK, and one that speaks the protocol directly | The plugin pages state what the filter owes across a commit, and a filter that does it gets the result of AC-3 | Routes that one configuration accepts whole |
| AC-6 | A commit changes the import policy of one peer while its filter is slow | The other peers keep processing UPDATEs, and the changed peer's session stays up | Every route of the other peers that their own policy accepts |
| AC-7 | A live restore of filter inputs | Its hold, deadlines and recovery behave as before | Routes the restored configuration accepts |
| AC-8 | Accepted UPDATEs with no commit running | The import path takes no new lock and makes no new allocation, shown by a benchmark before and after | Not applicable: a cost criterion |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| (fill during design) | | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `import-evaluation-crosses-commit` | `test/reload/` | AC-1: a held filter, a whole commit, then the answer | |
| `import-evaluation-crosses-rollback` | `test/reload/` | AC-2 | |
| `import-two-filters-change-in-one-commit` | `test/reload/` | AC-3 | |

Interop: no message toward a peer changes under candidates A, B and C.
Candidate D sends a ROUTE-REFRESH and would owe an interop test.

## Subsystems changed
- `internal/component/bgp/reactor` - the import evaluation and how a commit meets one that is running

Whether the plugin server, the public SDK or the filter plugins change too
depends on Q-1 and Q-2.

## Implementation Steps

(fill during design)

## Checklist

### Goal Gates (MUST pass)
- [ ] Every AC in the table demonstrated
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests pass in the main checkout: `./le test unit pkg path ./internal/component/bgp/reactor/` and the named files of `./le test functional reload`
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] The pages that record this limit state the new behavior

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove plan/release/fixes/spec-irr-policy-per-session-evaluation-crosses-commit.md` only, in the same `./le commit create` script
