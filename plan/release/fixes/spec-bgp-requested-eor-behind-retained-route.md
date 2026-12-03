# Spec: bgp-requested-eor-behind-retained-route

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | A requested End-of-RIB marker sent after an API process announces a route during initial synchronization can overtake that route on the wire (`api-eor-during-initial-sync`), violating the ordering an operator or peer expects from RFC 4724 End-of-RIB. BGP is a first-release supported protocol. |
| RFC gaps | - |
| Depends | Provenance: surfaced during wider Linux verification under `spec-yang-enum-vocabulary-agreement-gate` (2026-11-29); carries owner choice C-2 originally raised there. |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-03 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Symptom.** In `test/plugin/api-eor-during-initial-sync.ci`, an external process sends `update text nhop 101.1.101.1 nlri add 1.1.0.0/24` and then `update text nlri eor` from inside its peer-UP callback on a `manual-eor true` peer. On repeat runs (observed at `2165ba43d1` and `d9a98daaf7`), the peer receives the 23-byte IPv4 End-of-RIB first, then the 48-byte UPDATE for `1.1.0.0/24` via `101.1.101.1`, then Administrative Shutdown.

**Root cause.** Two separate paths race when a process announces a route and immediately requests an End-of-RIB before the RIB's own peer-UP callback has admitted the destination:
1. `internal/component/bgp/plugins/rib/rib_origins.go` (`selectedDispatch.originIntake` -> `selectedDispatch.originBarrier` -> `selectedDispatch.originResult`): when the destination is not yet in `d.destinations`, `originBarrier` finds zero matching destinations to wait on and returns immediately, so `originIntake` acknowledges the retained route (`rpc.RouteAdmissionRetained`) before the RIB's selected-output worker can write it.
2. `internal/component/bgp/reactor/reactor_api_forward.go` (`reactorAPIAdapter.announceEOR`) -> `internal/component/bgp/reactor/forward_eor.go` (`reactorAPIAdapter.queueEndOfRIB`): the immediately following End-of-RIB request enters the peer's separate forward queue (`fwdPool.dispatchOverflow` with `initialUpdate: true`).
3. `internal/component/bgp/reactor/peer_initial_sync.go` (`Peer.sendInitialRoutes`): once the initial-sync queue gate closes and `Peer.wakeForwardOverflow` releases the forward queue, the queued End-of-RIB can reach the socket ahead of the retained route that the RIB only dispatches after its own peer-UP callback admits the destination.

**Intended fix.** Settle the architectural ordering choice (C-2 below) with Thomas so a requested End-of-RIB is guaranteed to leave the socket after every route the requesting process announced before it, without breaking reverse-dependency UP callback order or deadlocking callback delivery.

## Required Reading

- [ ] `ai/doors/system.md` - plugin process boundary and platform contracts
  → Constraint: ordering fix must work identically whether the RIB or requesting process runs internal or external
- [ ] `ai/doors/bgp-engine.md` - reactor initial sync, forward pool, and End-of-RIB ordering
  → Constraint: End-of-RIB markers follow the routes they close (RFC 4724 Section 2) and respect `manual-eor`
- [ ] `ai/doors/bgp-plugins.md` - RIB selected-output worker and peer-UP admission lifecycle
  → Constraint: peer-UP callback delivery order and barrier semantics must not deadlock
- [ ] `docs/architecture/forward-congestion-pool.md` - replay fence and `queueEndOfRIB` ordering
  → Decision: requested End-of-RIB joins the peer's forward queue behind earlier items

## Current Behavior

**Source files read:**
- [ ] `internal/component/bgp/plugins/rib/rib_origins.go` - `selectedDispatch.originIntake` retains the origin, runs `originBarrier`, and returns `originResult`. `originBarrier` loops over `d.destinations`, so when the RIB has not yet processed the peer-UP event for that session, `originBarrier` returns `nil` immediately and `originResult` returns `RouteAdmissionRetained` (`Announced: 0`).
- [ ] `internal/component/bgp/reactor/reactor_api_forward.go` - `reactorAPIAdapter.announceEOR` routes explicit requests (`once == false`) directly to `queueEndOfRIB` whenever `a.r.fwdPool != nil`.
- [ ] `internal/component/bgp/reactor/forward_eor.go` - `reactorAPIAdapter.queueEndOfRIB` enqueues the End-of-RIB into `fwdPool.dispatchOverflow` with `initialUpdate: true`.
- [ ] `internal/component/bgp/reactor/peer_initial_sync.go` - `Peer.sendInitialRoutes` drains `opQueue`, closes the queueing gate (`drainAndCloseQueueGate`), and calls `p.wakeForwardOverflow()`, releasing queued forward items (including the requested End-of-RIB) independently of when the RIB's selected-output worker later emits the retained route.
- [ ] `test/plugin/api-eor-during-initial-sync.ci` - configures a `manual-eor true` peer and an external fixture (`plugin/api-eor-during-initial-sync`) that announces `1.1.0.0/24` and requests IPv4 End-of-RIB inside its peer-UP handler, requiring `seq=1` UPDATE followed by `seq=2` End-of-RIB.

**Behavior to preserve:**
- `behavior { manual-eor true }` withholds automatic End-of-RIB markers and delivers only explicitly requested markers.
- Reverse-dependency peer-UP callback delivery order across plugins and non-blocking callback rounds.
- Initial sync never waits indefinitely on an external process that pushes routes (`sendInitialRoutes` comment citing the 2026-09-18 owner ruling).

**Behavior to change:**
- Prevent a requested End-of-RIB sent after an announced retained route from overtaking that route onto the peer socket during initial synchronization.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| RIB origin intake and barrier | `internal/component/bgp/plugins/rib/rib_origins.go` `selectedDispatch.originIntake`, `originBarrier` | Retains an origin contribution and waits for currently admitted matching destinations in `d.destinations` to acknowledge it | Extends: coordinates destination admission or producer-output settlement according to C-2 |
| Forward queue End-of-RIB queueing | `internal/component/bgp/reactor/reactor_api_forward.go` `announceEOR`; `forward_eor.go` `queueEndOfRIB` | Queues requested End-of-RIB into `fwdPool.dispatchOverflow` so it trails items already in the forward queue | Extends: ensures the requesting producer's earlier retained route precedes the queued marker |
| Initial-sync gate and overflow wake | `internal/component/bgp/reactor/peer_initial_sync.go` `Peer.sendInitialRoutes`, `drainAndCloseQueueGate` | Drains `opQueue`, opens the queueing gate, and wakes parked forward-overflow items | Preserves or coordinates with C-2 without introducing callback deadlock |

## Design documents

<!-- DERIVED: run `./le spec design documents spec plan/release/fixes/spec-bgp-requested-eor-behind-retained-route.md` when moving this spec to design. -->

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| (to be populated during design) | - | - | - | - | - |

## Data Flow

### Entry Point
- External or internal API process calls `update text ... add <prefix>` followed by `update text nlri eor` during peer-UP / initial sync.

### Transformation Path
1. Route announcement reaches RIB `selectedDispatch.originIntake`, which stores the contribution and waits only on destinations already present in `d.destinations`.
2. Requested End-of-RIB reaches `reactorAPIAdapter.announceEOR` -> `queueEndOfRIB` -> `fwdPool.dispatchOverflow`.
3. `Peer.sendInitialRoutes` opens the queueing gate and calls `wakeForwardOverflow`, writing the End-of-RIB before the RIB's selected-output worker has admitted the destination and written the retained route.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| API process → BGP reactor (`announceEOR`) and RIB (`originIntake`) | Plugin RPC / DirectBridge | No |
| RIB selected-output worker → BGP reactor (`SelectRoutes`) | Plugin RPC / DirectBridge | No |

### Integration Points
- `internal/component/bgp/plugins/rib` (`selectedDispatch.originIntake`, destination admission on peer UP)
- `internal/component/bgp/reactor` (`announceEOR`, `queueEndOfRIB`, `Peer.sendInitialRoutes`)

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| R-1 | Reordering peer-UP callbacks breaks reverse-dependency delivery order; blocking inside one UP callback for a later UP callback deadlocks the delivery round | Observed in `spec-yang-enum-vocabulary-agreement-gate` C-2 analysis | Resolve C-2 with Thomas during design and prove no deadlock under repeated load runs | unvalidated |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| External API process announcing a route then requesting End-of-RIB inside peer-UP on a `manual-eor true` peer | → | RIB origin intake + reactor `announceEOR` / `queueEndOfRIB` | `test/plugin/api-eor-during-initial-sync.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Process announces a route and then requests End-of-RIB during peer-UP / initial sync on a `manual-eor true` peer | The peer always receives the route UPDATE before the requested End-of-RIB marker across repeated runs (`test/plugin/api-eor-during-initial-sync.ci`) |
| AC-2 | Peer-UP callback delivery with RIB and another subscriber | No deadlock and no violation of reverse-dependency peer-UP delivery order |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRequestedEORFollowsRetainedOriginRoute` | Requested End-of-RIB never overtakes an earlier retained route announced by the same producer before RIB destination admission | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `api-eor-during-initial-sync` | `test/plugin/api-eor-during-initial-sync.ci` | External process announces `1.1.0.0/24` and requests IPv4 End-of-RIB inside peer-UP; peer observes UPDATE then End-of-RIB under repeated runs | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| (confirm during design whether existing GR / End-of-RIB interop scenario covers requested EOR ordering or a dedicated scenario is required) | `test/interop/scenarios/` | FRR / BIRD | Peer receives initial routes before End-of-RIB marker per RFC 4724 Section 2 | |

## Subsystems changed
- `internal/component/bgp/reactor` - coordinate requested End-of-RIB ordering relative to session output admission / producer routes
- `internal/component/bgp/plugins/rib` - coordinate destination output admission and retained-origin ordering per C-2 resolution

### Integration Checklist
- [ ] Applicable surfaces checked: `docs/architecture/forward-congestion-pool.md`, `docs/architecture/api/process-protocol.md`

### Documentation Update Checklist
- [ ] Updated any doc whose `<!-- source: -->` or `// Design:` claim changed (verify via `./le spec citation anchors spec plan/release/fixes/spec-bgp-requested-eor-behind-retained-route.md`)

## Design presentation

### What changes
- Ensure a requested End-of-RIB marker cannot reach the wire before a retained route that the same process announced earlier during session establishment.

### Before and after
- **Before:** When a process announces `1.1.0.0/24` and requests IPv4 End-of-RIB inside peer-UP before the RIB's own peer-UP callback admits the destination to its selected-output worker, the RIB acknowledges the retained route immediately and the End-of-RIB in the forward queue can reach the socket first.
- **After:** The retained route always reaches the wire before the requested End-of-RIB marker, without breaking peer-UP callback ordering or deadlocking delivery.

### Alternatives set aside
- (to be populated once Thomas decides C-2 below)

### Documents departed from
none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-2 | How a requested End-of-RIB keeps behind the route its process announced first (`api-eor-during-initial-sync`; journal row 2026-11-29 in `plan/journal/marker-overtakes-the-queue-it-brackets.md`). Evidence: on the first repeat at `2165ba43d1` and at `d9a98daaf7` the peer received the 23-byte IPv4 End-of-RIB, then the 48-byte UPDATE for `1.1.0.0/24` via `101.1.101.1`, then Administrative Shutdown, although the process announced the route before requesting the marker. The RIB can acknowledge the retained route before its peer-UP callback admits the destination to the selected-output worker, and the marker goes through the peer's separate forward queue, so it can reach the socket first. | (a) Admit the authenticated output owner for that exact session before UP delivery. UP callbacks run in reverse dependency order, and reordering them breaks that order. (b) Settle the requesting producer's earlier output before writing its marker. Waiting inside one UP callback for a later callback blocks the same delivery round, so the wait cannot sit in a callback. | Open |

## Implementation Steps

1. **Phase: Design** -- obtain Thomas's decision on C-2, complete `## Design documents`, and pass `ze-design-judge`.
2. **Phase: Fix and prove** -- write deterministic failing unit test reproducing the marker-before-retained-route race, implement the chosen fix, and prove `test/plugin/api-eor-during-initial-sync.ci` passes repeatedly under load.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `marker-overtakes-the-queue-it-brackets.md` | 2026-11-29 | requested End-of-RIB overtakes the retained route (`api-eor-during-initial-sync`) |

## RFC Documentation (Scope: protocol)

Assess the fix on the default configuration path, preserve explicit options and extensions, name the configuration each claim covers, and test both paths.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4724 Section 2 (End-of-RIB marker) | End-of-RIB marker indicates completion of initial routing update and follows every route announced before it | `behavior { manual-eor true }` withholding automatic markers while delivering requested markers | `TestRequestedEORFollowsRetainedOriginRoute` | `test/plugin/api-eor-during-initial-sync.ci` |

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path ./internal/component/bgp/reactor/ ./internal/component/bgp/plugins/rib/` and `./le test plugin api-eor-during-initial-sync`
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove plan/release/fixes/spec-bgp-requested-eor-behind-retained-route.md`)

---

## Implementation Summary

### What Was Implemented
- Added leaf-lock-only helper `originReceiptStore.hasCurrentForProducerPeerFamily` in `internal/component/bgp/reactor/origin_receipt.go` to check whether a requesting sender holds an active, unrevoked origin receipt for `(peer, peer.sourceOwner, fam)`.
- Updated `reactorAPIAdapter.queueEndOfRIB` in `internal/component/bgp/reactor/forward_eor.go` to accept `initialUpdate bool` and updated `reactorAPIAdapter.announceEOR` in `internal/component/bgp/reactor/reactor_api_forward.go` to pass `initialUpdate := once || !a.r.originReceipts.hasCurrentForProducerPeerFamily(sender, peer, fam)`.
- Added deterministic unit tests in `internal/component/bgp/reactor/eor_retained_origin_order_test.go` covering positive ordering behind `initialUpdateOwed` / `SignalAPIReady`, replay marker passthrough, different-producer/different-family/withdrawn isolation, and immediate release when no replay fence is held.

### Bugs Found/Fixed
- Resolved the 2026-11-29 journal row in `plan/journal/marker-overtakes-the-queue-it-brackets.md` (option (b) of C-2 implemented without blocking UP callbacks or altering reverse-dependency UP callback order; `api-eor-during-initial-sync` passed 20/20 iterations).

### Documentation Updates
- Updated `docs/architecture/forward-congestion-pool.md` ("The replay fence") to document that an explicitly requested End-of-RIB from a producer holding an active origin contribution waits behind the peer's replay fence (`initialUpdate: false`), adding the `origin_receipt.go` source anchor.
- Added operator news fragment `website/changes/fragments/bgp-requested-eor-behind-retained-route.md`.

### Deviations from Plan
- Implemented directly on owner order ("please implement the follow up defects") using option (b) of C-2 via the existing `Peer.initialUpdateOwed` replay fence (`bgp-rib`'s `FencesLiveForwards: true` and `signalSelectedReady` -> `Peer.SignalAPIReady`), preserving reverse-dependency peer-UP delivery order without any new callback blocking.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | | | | |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Keep requested End-of-RIB behind retained origin routes during initial sync | Done | `origin_receipt.go` `hasCurrentForProducerPeerFamily`, `forward_eor.go` `queueEndOfRIB`, `reactor_api_forward.go` `announceEOR` | Holds requested EOR behind `initialUpdateOwed` until `bgp-rib` flushes retained routes and calls `SignalAPIReady` |
| Preserve reverse-dependency peer-UP order and non-blocking callbacks | Done | `deliverPeerState` untouched; `queueEndOfRIB` returns immediately | Verified by unit tests and 20/20 live runs of `api-eor-during-initial-sync` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestRequestedEORFollowsRetainedOriginRoute` and `test/plugin/api-eor-during-initial-sync.ci` | 20/20 live iterations passed (`100.0%`, `22.5s`) |
| AC-2 | Done | `TestReplayEORPassesFenceWithRetainedOrigin`, `TestRequestedEORNotHeldWithoutMatchingOrigin`, `TestRequestedEORLeavesWhenNoReplayFenceHeld`, `TestReplayEndOfRIBFollowsTheReplay` | All passed in `internal/component/bgp/reactor/` (`66.3s`); `deliverPeerState` unchanged |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestRequestedEORFollowsRetainedOriginRoute` | Done | `internal/component/bgp/reactor/eor_retained_origin_order_test.go` | Passed (`66.3s` combined reactor run) |
| `TestReplayEORPassesFenceWithRetainedOrigin`, `TestRequestedEORNotHeldWithoutMatchingOrigin`, `TestRequestedEORLeavesWhenNoReplayFenceHeld` | Done | `internal/component/bgp/reactor/eor_retained_origin_order_test.go` | Passed (`66.3s` combined reactor run) |
| `api-eor-during-initial-sync` | Done | `test/plugin/api-eor-during-initial-sync.ci` | Passed 20/20 iterations (`100.0%`, `22.5s`) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/bgp/reactor/origin_receipt.go`, `forward_eor.go`, `reactor_api_forward.go` | Done | Producer/peer/family check wired into `queueEndOfRIB` |
| `internal/component/bgp/reactor/eor_retained_origin_order_test.go` | Done | Deterministic positive and negative unit coverage |
| `docs/architecture/forward-congestion-pool.md` | Done | Updated replay-fence End-of-RIB documentation and source anchor |

### Audit Summary
- **Total items:** 3
- **Done:** 3
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Requested End-of-RIB never overtakes an earlier retained route announced during peer UP | Functional stress run + unit test | `./le test bgp plugin -c 20 api-eor-during-initial-sync`: 20/20 passed (`100.0%`, `22.5s`); `TestRequestedEORFollowsRetainedOriginRoute` passed |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None | All acceptance criteria implemented and verified | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/bgp-requested-eor-behind-retained-route-16fa8237-1882-4375-96e2-6359b7e33384.md` |
| `./le spec review check` | `clean` (4 files, hashes match) |
| Rounds | 1 (0 BLOCKER, 0 ISSUE, 1 NOTE) |
| Reviewer lenses used | `independent ze-read (logic+wiring, lock-order, edge-cases, go-style, docs)` |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| none | - | - | - | - |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/bgp/reactor/eor_retained_origin_order_test.go` | Yes | New unit test file passed in reactor suite |
| `test/plugin/api-eor-during-initial-sync.ci` | Yes | Passed 20/20 iterations (`22.5s`) |
| `website/changes/fragments/bgp-requested-eor-behind-retained-route.md` | Yes | Created operator news fragment |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Peer receives `1.1.0.0/24` before requested IPv4 End-of-RIB across repeated runs | `api-eor-during-initial-sync` passed 20/20 (`22.5s`) and `TestRequestedEORFollowsRetainedOriginRoute` passed |
| AC-2 | No callback deadlock and reverse-dependency UP delivery order preserved | `deliverPeerState` unchanged; `TestReplayEORPassesFenceWithRetainedOrigin`, `TestRequestedEORNotHeldWithoutMatchingOrigin`, `TestRequestedEORLeavesWhenNoReplayFenceHeld`, `TestReplayEndOfRIBFollowsTheReplay` passed |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| External API process announcing a route then requesting End-of-RIB inside peer UP on a `manual-eor true` peer | `test/plugin/api-eor-during-initial-sync.ci` | Verified live across 20/20 iterations (`100.0%`, `22.5s`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| R-1 | confirmed | Resolved without reordering UP callbacks or blocking callbacks by holding the queued End-of-RIB (`initialUpdate: false`) behind `Peer.initialUpdateOwed` until `bgp-rib` calls `SignalAPIReady` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/architecture/forward-congestion-pool.md` ("The replay fence") | Anchored to `forward_eor.go`, `reactor_api_forward.go`, `origin_receipt.go` | Verified by independent `ze-read` reviewer and `./le doc check all` (0 findings on edited file) |
