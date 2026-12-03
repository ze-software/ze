# Spec: bgp-unowned-stale-withdrawal-origin-fence

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | An unowned (`SentOwnerMessage == 0`) stale-rail withdrawal cannot distinguish two locally originated routes under one prefix key and can withdraw a fresher local route |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-03 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Carried out of `spec-bgp-refresh-reapplies-export-policy` (Known Limitations /
Work Not Done) to home the remaining open row of
`plan/journal/policy-change-never-re-evaluates-what-it-admitted.md` (2026-11-06).

`sendOwnRouteWithdrawal` (`internal/component/bgp/reactor/reactor_api_batch.go`)
already spares received routes (`entry.owner.source != nil`) when a stale-rail
denial arrives without a receipt (`SentOwnerMessage == 0`). However, two
locally originated routes under the same prefix key both hold
`entry.owner.source == nil`, so an unowned stale-rail withdrawal with
`SentOwnerMessage == 0` cannot tell an older originated revision from a fresher
originated replacement and may withdraw the fresher route. Held RIB refresh and
stale batches already carry `SentOwnerMessage` (`adjOutExpected`); this spec
covers callers or paths that submit an unowned stale batch with
`SentOwnerMessage == 0`.

Goal: either require a concrete origin/receipt fence on stale-rail withdrawals
or distinguish originated revisions on `adjOut` so an unowned stale-rail
withdrawal never removes a fresher locally originated route under the same key.

## Required Reading

- [ ] `ai/doors/bgp-engine.md` - reactor ownership fences and stale readvertise rail
  → Constraint: preserve `adjOutExpected` and `sendOwnRouteWithdrawal` fences without introducing per-key unbounded writer memory.
- [ ] `docs/architecture/core-design.md` - Policy Filter Chain and stale readvertisement
  → Decision: held RIB refresh/stale batches carry `SentOwnerMessage`; any unowned fallback must still fail closed against a fresher revision.

## Current Behavior

**Source files read:**
- [ ] `internal/component/bgp/reactor/reactor_api_batch.go` - `decideStaleReadvertise`, `sendStaleReadvertiseUnit`, `sendOwnRouteWithdrawal`
- [ ] `internal/component/bgp/reactor/session_ownership.go` - `adjOutWrite.allow`, `ownRouteWithdrawal`

**Behavior to preserve:**
- Held stale batches carrying `SentOwnerMessage` continue using `adjOutExpected` to withdraw only the exact matching revision.
- Unowned stale withdrawals continue sparing received routes (`entry.owner.source != nil`).

**Behavior to change:**
- Two locally originated routes under one key are distinguished before an unowned (`SentOwnerMessage == 0`) stale-rail withdrawal can remove the fresher originated route.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Adj-RIB-Out ownership fence | `internal/component/bgp/reactor/session_ownership.go` (`adjOutWrite.allow`, `ownRouteWithdrawal`) and `reactor_api_batch.go` (`sendOwnRouteWithdrawal`) | Matches `SentOwnerMessage` via `adjOutExpected`; when `SentOwnerMessage == 0`, withdraws any slot with `entry.owner.source == nil` | Extends: adds revision/origin distinction or refuses unowned stale withdrawals when a fresher originated route holds the key |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/bgp-engine.md` | Boundaries | door covering `internal/component/bgp/reactor/` | "The engine reaches plugin features only through what they register:" | agrees | Ownership fencing stays inside the reactor's existing `adjOut` / `sendOwnRouteWithdrawal` path |

## Data Flow

### Entry Point
- Stale readvertisement batch reaching `sendStaleReadvertiseUnit` with `SentOwnerMessage == 0`.

### Transformation Path
1. `decideStaleReadvertise` returns `staleWithdraw` -> `sendOwnRouteWithdrawal` -> `adjOutWrite.allow` distinguishes the older originated route from a fresher originated replacement under the same prefix key.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `reactor_api_batch.go` -> `session_ownership.go` | `adjOutWrite` ownership fence | No |

### Integration Points
- `internal/component/bgp/reactor/reactor_api_batch.go` (`sendOwnRouteWithdrawal`)
- `internal/component/bgp/reactor/session_ownership.go` (`adjOutWrite.allow`)

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | All live RIB callers already pass `SentOwnerMessage` on held stale batches, so tightening `SentOwnerMessage == 0` affects only unowned/synthetic batches | `rib_replay.go`, `rib_resend_excluding_owner.go` | Audit every `AnnounceNLRIBatch` caller with `Stale > 0` during design | unvalidated |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Unowned stale batch (`SentOwnerMessage == 0`) denied while a fresher originated route holds the key | → | `sendStaleReadvertiseUnit` -> `sendOwnRouteWithdrawal` -> `adjOutWrite.allow` | `TestUnownedStaleWithdrawalSparesFresherOriginatedRoute` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Peer holds a fresher locally originated route under prefix P after an older originated route under P was replaced, and an unowned stale batch (`SentOwnerMessage == 0`) for the older route is denied by export policy | `sendOwnRouteWithdrawal` spares the fresher originated route in `adjOut` and emits zero wire withdrawal, leaving the fresher route intact on the peer |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestUnownedStaleWithdrawalSparesFresherOriginatedRoute` | Reproduces false withdrawal of a fresher originated route under `SentOwnerMessage == 0` red, passes green after fix | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| N-A | N-A | Internal reactor ownership fence; no operator command or wire format change beyond sparing the held route | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N-A (to be confirmed during design) | - | - | Internal ownership fence preventing spurious withdrawal on unowned stale batch | |

## Subsystems changed
- `internal/component/bgp/reactor` - tighten `sendOwnRouteWithdrawal` / `adjOutWrite.allow` for unowned (`SentOwnerMessage == 0`) stale withdrawals across two originated routes under one key

### Integration Checklist
- [ ] Applicable surfaces checked (YANG, CLI grammar, doctor check, docs) or N-A: internal reactor ownership fence

### Documentation Update Checklist
- [ ] Updated any doc whose `<!-- source: -->` or `// Design:` claim changed (or verified unaffected via `./le spec citation anchors spec plan/release/fixes/spec-bgp-unowned-stale-withdrawal-origin-fence.md`)

## Design presentation

### What changes
- Prevent an unowned (`SentOwnerMessage == 0`) stale-rail withdrawal from removing a fresher locally originated route under the same prefix key.

### Before and after
- **Before:** Two locally originated routes under one key share `entry.owner.source == nil`, so an unowned stale withdrawal removes the fresher originated route.
- **After:** The fresher originated route is distinguished and spared.

### Alternatives set aside
- Pending design phase.

### Documents departed from
none

### Choices for Thomas
none

## Implementation Steps

1. **Phase: Fix and prove** -- audit callers with `Stale > 0` and `SentOwnerMessage == 0`, write failing regression test reproducing the defect, implement the fence, verify scoped tests and lint pass.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `policy-change-never-re-evaluates-what-it-admitted.md` | 2026-11-06 | `decideStaleReadvertise`, `sendStaleReadvertiseUnit` (`reactor_api_batch.go`), a stale batch with no receipt |

## RFC Documentation (Scope: protocol)

Add `// RFC NNNN Section X.Y: "<quoted requirement>"` above enforcing code.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4271 Section 9.1.3 | Withdraw only the excluded advertisement, never an unrelated fresher originated route holding the key | Held `SentOwnerMessage` (`adjOutExpected`) withdrawals unchanged | `TestUnownedStaleWithdrawalSparesFresherOriginatedRoute` | Existing `TestStaleDenialWithdrawsHeldRoute` |

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path internal/component/bgp/reactor/` and `./le go lint run scope "internal/component/bgp/reactor"`
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove plan/release/fixes/spec-bgp-unowned-stale-withdrawal-origin-fence.md`)
