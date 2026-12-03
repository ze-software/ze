# Spec: exabgp-origin-intake-compatibility

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Seventeen ExaBGP 5.0.15 API compatibility cases fail after routing local-origin announcements and withdrawals through `OriginIntake` and `selectedDispatch`. |
| RFC gaps | - |
| Depends | - |
| Phase | Source-confirmed defect capture; design and runtime reproduction owed |
| Handoff | - |
| Updated | 2026-12-03 |

## Task

Restore ExaBGP 5.0.15 API compatibility for the 17 failing cases in
`test/exabgp-compat/api/` without bypassing `OriginIntake`, `selectedDispatch`,
or process-generation cleanup invariants.

This skeleton captures the five failure clusters observed in
`job-peer-state-exabgp-after-demo-11336b91.log` during unrelated validation of
`bgp-peer-state-fsm-and-reason`. It approves no architectural change, bypass,
or compatibility shim; full root-cause verification per case and design review
are owed before moving to `design`.

## Failure Clusters

Observed failure breakdown (17 ExaBGP 5.0.15 API cases in
`job-peer-state-exabgp-after-demo-11336b91.log`):

1. **Bare `MP_UNREACH_NLRI` withdrawals missing path attributes (9 cases).**
   Source read on 2026-12-03: `internal/component/bgp/reactor/selected_flush.go`
   `writeSelectedWithdrawal` encodes non-IPv4-unicast withdrawals as a bare
   `MP_UNREACH_NLRI` attribute (`PathAttributes` holding only the single
   `AttrMPUnreachNLRI` TLV), and
   `internal/component/bgp/reactor/origin_intake.go` `offerOriginBatch`
   dispatches withdrawals per identity via `withdrawOriginFromPeer` without
   carrying withdrawal path attributes.
2. **Multi-NLRI batch splits (3 cases).**
   Source read on 2026-12-03: `internal/component/bgp/reactor/origin_intake.go`
   `offerOriginBatch` loops over `batch.NLRIs` calling `offerOriginToPeer` per
   NLRI, and `internal/component/bgp/reactor/selected_origin.go` `selectOrigin`
   builds a single-entry `bgptypes.NLRIBatch` containing only
   `value.originIdentity` before calling `writeSelected`. Multi-NLRI batches
   are therefore emitted as separate BGP UPDATE messages instead of a packed
   UPDATE.
3. **`on-exit keep` withdrawals (3 cases).**
   Source read on 2026-12-03:
   `internal/component/bgp/reactor/register_source_lease.go`
   `sourceGenerationCleanup` computes
   `keep := proc.Config().OnExit == plugin.OnExitKeep` and passes `keep` to
   `EndOriginOwnerWithPolicy`, then unconditionally invokes
   `retirement.RetireSelectedOwner(ctx, owner)`
   (`internal/component/bgp/reactor/selected_cleanup.go` `RetireSelectedOwner`),
   retiring the ended owner's selected routes regardless of `keep`.
4. **Withdrawal ordering mismatch in `api-fast` (1 case).**
   Observed failure in `test/exabgp-compat/api/api-fast.ci`; runtime trace and
   producer comparison against `selectedDispatch` ordering are owed at design
   time.
5. **Bus send refusal in `api-v6-vocabulary` (1 case).**
   Observed failure in `test/exabgp-compat/api/api-v6-vocabulary.ci`; bus grant
   and sender path diagnosis are owed at design time.

## Existing Mechanisms

| Mechanism | Where | What it does today | Design work owed |
|-----------|-------|--------------------|------------------|
| Local-origin batch intake | `internal/component/bgp/reactor/origin_intake.go` `offerOriginBatch` | Loops per NLRI and calls `offerOriginToPeer` or `withdrawOriginFromPeer` individually | Determine how batch packing, withdrawal attributes, and command ordering are preserved across `OriginIntake` |
| Selected local announcement builder | `internal/component/bgp/reactor/selected_origin.go` `selectOrigin` | Builds one `bgptypes.NLRIBatch` per single `originIdentity` and writes it via `writeSelected` | Preserve multi-NLRI packing without breaking per-key `Adj-RIB-Out` ownership and settlement |
| Selected withdrawal writer | `internal/component/bgp/reactor/selected_flush.go` `writeSelectedWithdrawal` | Writes `WithdrawnRoutes` for IPv4 unicast and a bare `MP_UNREACH_NLRI` attribute for all other families | Clarify expected wire withdrawal attributes for ExaBGP 5.0.15 vs RFC 4760 and whether each case requires engine or fixture-level alignment |
| Process-generation cleanup | `internal/component/bgp/reactor/register_source_lease.go` `sourceGenerationCleanup` and `internal/component/bgp/reactor/selected_cleanup.go` `RetireSelectedOwner` | Passes `OnExitKeep` to `EndOriginOwnerWithPolicy`, then unconditionally calls `RetireSelectedOwner` | Define exact `on-exit keep` semantics for ended origin owners vs retired selector owners |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Run the 9 `MP_UNREACH_NLRI` withdrawal cases under `le test exabgp api` | Each case passes against Ze with verified wire output matching the contract settled in design |
| AC-2 | Run the 3 multi-NLRI batch cases under `le test exabgp api` | Multi-NLRI API announcements pack as expected without splitting across separate UPDATE frames |
| AC-3 | Run the 3 `on-exit keep` cases under `le test exabgp api` | Routes owned by a process configured with `on-exit keep` remain advertised after process exit while non-`keep` processes still withdraw cleanly |
| AC-4 | Run `api-fast` under `le test exabgp api` | Announcements and withdrawals arrive in the expected wire order |
| AC-5 | Run `api-v6-vocabulary` under `le test exabgp api` | API route commands pass bus authorization and advertise the expected routes |

## Design Work Owed

1. Reproduce all 17 failing cases individually through `./le test exabgp api`
   and record each case's exact failure output and producer path.
2. Verify whether each of the 9 bare `MP_UNREACH_NLRI` failures reflects a
   required attribute on withdrawal or a wire-encoding difference against
   ExaBGP 5.0.15 proof mode (`--dut exabgp`).
3. Design batch preservation, `on-exit keep` retention vs selector retirement,
   `api-fast` ordering, and `api-v6-vocabulary` bus authorization without
   weakening `OriginIntake` / `selectedDispatch` isolation guarantees.
4. Complete full design, test plan, and documentation checklists before
   advancing this skeleton to `design`.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `refactor-removes-feature.md` | 2026-12-03 | ExaBGP 5.0.15 API compatibility via OriginIntake and selectedDispatch |
