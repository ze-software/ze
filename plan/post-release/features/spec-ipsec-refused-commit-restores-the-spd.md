# Spec: ipsec-refused-commit-restores-the-spd

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | protocol |
| Priority | P3 |
| Subsystem | ipsec |
| Release reason | IPsec ships Experimental in the first release, so what a refused `vpn ipsec` commit leaves behind is post-release work; Option 1C also resolves the VPP final-entry vs wildcard collision blocking `spec-ipsec-vpp-final-entry-before-bind`. |
| RFC gaps | RFC4301-5-1, RFC4301-5.2-1, RFC4301-5.2-9 |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

A `vpn ipsec` commit that is refused leaves the dataplane and Ze's records as they were before it. A backend switch that fails does not leave the router with no final entry and no finding.

This work was item 5 of `spec-ipsec-spd-final-discard-vpp-ospf-spd-i-gaps` (closed, called "the source spec" below), its AC-10, and two of its Known Limitations. The source spec landed the 10 second retry on Linux XFRM and its refusal records in `9a67a64046`; `docs/architecture/ike/ipsec-7-ikev2-engine.md`, "The timer for a refused final SPD entry", describes them. The design judge refused that design on 2026-12-29 (digest `7c13a152f054`), and it moved here. Code facts read on 2026-12-29 were reconciled against `HEAD` (`986a9291df`) on 2026-12-31 alongside live VPP v26.06 verification.

### The defect

On a reload, `applyConfigLocked` (`internal/component/ike/engine/apply.go`) works in this order:

| Step | What changes | Can it refuse the commit? |
|------|--------------|---------------------------|
| 1 | The WAN policy interface is bound (`applyPolicyInterface`) | Yes |
| 2 | The application override guard moves (`applyApplicationOverride`) | Yes |
| 3 | The entries of the bound XFRM interfaces go in: final entries, source guards, exemptions (`installXFRMInterfaceEntries`) | Yes, on a final entry |
| 4 | The forward projections of the installed operator entries follow the kernel's present answer (`moveSPDForwardAnswer`) | Yes |
| 5 | The operator entries are reconciled: new forms in, old forms out. `installedSPD` takes the new set and `spdRefused` is cleared (`reconcileSPDPolicies`) | Yes |
| 6 | The node-wide final entries are written (`assertUnmatched`) | Yes |

No step takes back the work of an earlier step. Steps 3 and 6 also leave part of their own work when they refuse. `rollback` (`register.go`) does nothing, because this apply never succeeded.

So a commit refused at step 6 leaves the rejected operator entries acting on traffic, bypass entries included. The running operator entries it removed are gone, and so are the `ze doctor` findings of `spdRefused`.

`docs/architecture/core-design.md`, "Design decisions", states the rule this breaks: "A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve."

### Everything a refused commit leaves in place

| What | When it stays | What puts it right today |
|------|---------------|--------------------------|
| VPP policy interface binding, and the cleared `policyInterfaceRefused` finding | Any refusal after step 1 | The next address event: `retryPolicyInterface` binds the running interface again, or records the refusal again |
| Application override guard, with its record (`appliedOverride`) | Any refusal after step 2 | The next accepted commit |
| Final entries, source guards and exemptions of the refused candidate's XFRM interfaces | Any refusal after step 3, and a refusal at step 3 itself for what was accepted | The next address event or accepted commit, which prunes what its own configuration does not need |
| Forward projections, and the recorded answer (`spdForward`) | Any refusal after step 4 | Nothing is wrong between them: the record and the dataplane agree; undo restores the prior `spdForward` answer after operator undo |
| Operator entries, `installedSPD` and `spdRefused` | A refusal at step 6 | The next accepted commit, because `installedSPD` names the rejected entries |
| Node-wide final entries already rewritten to the candidate's disposition | A refusal at step 6 after the first entry | The next accepted commit; on Linux the timed retry rewrites them to the running disposition only while holding `DISCARD` back per `missingRunningEntry` |

An interface refusal does not change the operator entries on a reload. Step 3 returns before step 5, and the second interface pass, after step 6, finds every entry already held. The earlier AC-10 named "an interface's final entry" as a second case, which does not exist.

The source spec fixed two defects of the interface refusal record, because its retry depends on them.

### Findings that broke the earlier design

1. **VPP deletes the final entry when an operator entry or wildcard peer `PROTECT` has the same selector.**
   - `supersededSPDEntries` (`internal/component/ike/dataplane/vpp_policy.go`) selects every other template-free entry at the selector just written, whatever its role, and the install deletes them. On a removal, `recordedEntry` looks for the exact entry first, then takes any template-free entry at the selector.
   - `forgetSPDEntry` (`vpp_policy.go`) calls `forgetDesiredPolicyLocked` (`vpp_restored.go`), so any superseded or fallback-deleted entry is also dropped from `b.desiredPolicies` and lost across VPP restart replay.
   - No check refuses an operator entry for having the selector of the final entry (`verifySPDOrder` compares operator entries with each other and configured peers).
2. **The undo must restore the running final entries too.** On a reload, `installUnmatchedEntries` stops at its first refusal and leaves the entries it already wrote. Example: `unmatched bypass` runs, and a commit sets `discard` and adds a bypass for SSH. The IPv4 IN entry goes in as DISCARD, and OUT is refused. An undo of the operator entries alone removes the SSH bypass, keeps the inbound DISCARD, and cuts SSH.
3. **The undo must pin the right forward answer.** `moveSPDForwardAnswer` may have recorded a new answer in the same commit. `undoSPDInstall` derives the old forms from the dataplane it is handed, so undo pins `s.spdForward` while taking back operator entries and reverts step 4 afterward.
4. **On a reload, the interface entries go in before the operator entries.** Interface entries installed in step 3 still have to be undone on a later refusal.

### What VPP does today with an operator wildcard entry

An operator entry with protocol any and `0.0.0.0/0` or `::/0` on both sides has the selector of the final entry of that family. Its `direction` decides whether it meets the IN entry, the OUT entry or both.

| Case | Result at that selector before this design |
|------|------------------------------------------|
| Start | The final entry goes in first. The operator entry then deletes it, and stands alone |
| A later `vpn ipsec` commit that leaves the operator entry unchanged | The reconcile skips the operator entry. The final entry goes in and deletes it. `installedSPD` still names it, and nothing reports it. Under `discard`, the traffic of an operator bypass is then cut |
| A commit that adds the operator entry | It goes in, then the final entry deletes it. The commit is reported as applied, and the entry is not in force |
| A commit that removes the operator entry | The reconcile removes what stands there, then the final entry goes in. For a moment there is neither. If the final entry is refused, there is neither afterward, and no finding |
| A commit that adds the operator entry and is refused at another operator entry | `undoSPDInstall` removes it, and the apply returns before the final entry is written. There is neither, and no finding |
| An address event installs a final entry that the start could not | The final entry deletes the operator entry that the start installed |

By the same code, a final entry written again deletes the `PROTECT` entries of a peer that negotiated the wildcard, and a `PROTECT` entry of such a peer deletes the final entry.

### Live VPP verification (2026-12-31)

Confirmed live on patched VPP v26.06 (`ze-vpp-deployment:latest`, Docker unprivileged container on `Rex Claude`) against `HEAD` (`986a9291df`) via `vppBackend` over GoVPP `/run/vpp/api.sock` and `packet-generator` traces:

1. **All 6 cases of the operator wildcard table plus selector-fallback and wildcard peer `PROTECT` verified on `vppBackend`:**
   - **Start** (`finalDiscardIn` then `opWildcardBypassIn`): VPP held only `opWildcardBypassIn` (`priority -1000`); `finalDiscardIn` was deleted and `desiredPolicies` shrank to `1`.
   - **Later commit leaving operator wildcard unchanged**: re-asserting `finalDiscardIn` deleted `opWildcardBypassIn` (`priority -2147483648` only; `desiredPolicies=1`).
   - **Commit adding operator wildcard**: installing `opWildcardBypassIn` then asserting `finalDiscardIn` deleted `opWildcardBypassIn` (`priority -2147483648` only; `desiredPolicies=1`).
   - **Commit removing operator wildcard (including `recordedEntry` fallback):** removing `opWildcardBypassIn` left 0 wildcard entries in VPP until `assertUnmatched`; calling `RemovePolicyParams(opWildcardBypassIn)` when only `finalDiscardIn` stood in VPP returned `nil` and **deleted `finalDiscardIn`** (`entries=[] desiredPolicies=0`) because `recordedEntry` falls back to any template-free entry matching the selector via `vppSameSPDSelector`.
   - **Refused commit undo (`final -> opWildcard -> undo RemovePolicyParams`):** installing `opWildcardBypassIn` deleted `finalDiscardIn`, and removing `opWildcardBypassIn` left `entries=[] desiredPolicies=0`.
   - **Address event asserting final entry over start's operator wildcard:** asserting `finalDiscardIn` deleted `opWildcardBypassIn` (`priority -2147483648` only; `desiredPolicies=1`).
   - **Wildcard peer `PROTECT` (IN and OUT) vs final `DISCARD` (IN and OUT):** installing IN and OUT wildcard `PROTECT` entries (`priority -2000`) deleted BOTH IN and OUT `finalDiscard` from VPP and `desiredPolicies`; subsequent `RemovePolicyParams` on both left `entries=[] desiredPolicies=0`. Conversely, asserting IN and OUT `finalDiscard` while wildcard `PROTECT` was up deleted BOTH IN and OUT `PROTECT` entries (`desiredPolicies=2`).
2. **Native VPP v26.06 priority coexistence and packet trace (basis of settled Option 1C):**
   - Directly installing operator wildcard (`-1000`, BYPASS or DISCARD) and final (`-2147483648`, DISCARD or BYPASS) in the same VPP SPD confirmed VPP v26.06 natively keeps BOTH entries at the identical `0.0.0.0/0 -> 0.0.0.0/0` selector, evaluates descending priority (`-1000` before `-2147483648`), and preserves `-2147483648` intact when `-1000` is deleted. Thus VPP itself does NOT restrict an SPD to one entry per selector: deletion came solely from `supersededSPDEntries` and `recordedEntry` in `vpp_policy.go`.
   - Directly installing wildcard `PROTECT` (`priority -2000`, IN `sa=1` and OUT `sa=2` plus outbound `tunnel-encap-bypass`) alongside final `BYPASS` (`priority -2147483648`, IN and OUT) in SPD 3 (`pg3`): an inbound cleartext packet (`100.64.51.10 -> 100.64.47.1`) hit `policy 14` (`PROTECT -2000`), recorded `IPSec cleartext matched protect: 1` in `ipsec4-input-feature`, and dropped in `null-node` without falling through to final `BYPASS` (`policy 15 -2147483648`). An outbound cleartext packet (`100.64.99.10 -> 100.64.47.2` routed out `pg3`) matched `policy 12` (`PROTECT -2000`), encrypted through `esp4-encrypt`, and exited `pg3` via `policy 16` (`tunnel-encap-bypass`). Patched VPP v26.06 (`0109`) enforces strict priority order across `PROTECT`, `BYPASS`, and `DISCARD` in both directions.

### Design decisions and committed architecture (Thomas approved all recommended options on 2026-12-31)

1. **Unified transactional reload orchestrator and exact undo order (`internal/component/ike/engine/apply.go`):**
   - Execute reload mutations (`Steps 1..6`) in `applyConfigLocked` keeping `s.installedSPD`, `s.spdRefused`, `s.policyInterfaceRefused`, `s.policyInterfaceRefusalCode`, `s.unmatchedAction`, `s.unmatchedRefused`, and `s.discardInForce` untouched until all 6 steps succeed (or reset to empty state when `firstApply && phase == applyReload` fails, covering all three non-switch first-apply-as-reload paths: empty `vpn ipsec {}` VPP start, `teardownEmptyPolicyInterfaceCatchAll` followed by adding `vpn ipsec`, and failed startup `OnConfigure`).
   - On any refusal in Steps 2 through 6, undo every mutated step back to `s.applied` (or empty when `firstApply`) in strict bypass-before-discard order so a DISCARD never sits in force without the running bypass rules above it:
     1. Restore running `bypass` final entries and namespace forward default FIRST if Step 6 (`assertUnmatched` / `installUnmatchedEntries`) partially replaced them with candidate `discard` entries.
     2. Undo Step 5 operator entries via `undoSPDInstall` (`spd_policy.go`), pinned to prior `s.spdForward` (`s.spdForward.pin(dp)`), restoring replaced running forms and removing candidate-only entries while preserving prior `s.spdRefused` entries.
     3. Restore Step 4 (`s.moveSPDForwardAnswer` back to prior `s.spdForward`) after Step 5 undo finishes so `undoSPDInstall` matches what was previously installed.
     4. Restore running `discard` final entries LAST (once running bypasses are back in place).
     5. Undo Step 3 (`installXFRMInterfaceEntries`: prune candidate-only XFRM interface catch-alls and exemptions, restore `s.applied` interface entries and source guards).
     6. Undo Step 2 (`applyApplicationOverride` back to prior `appliedOverride`).
     7. Undo Step 1 (`applyPolicyInterface` back to `s.applied.Interface`, preserving any prior `s.policyInterfaceRefused`).
2. **Priority-and-role-scoped coexistence on VPP (settled C-1 Option 1C, `internal/component/ike/dataplane/vpp_policy.go`):**
   - Scope `supersededSPDEntries` and `recordedEntry`'s template-free fallback by **role and priority** (matching `spdMeta` / entry priority alongside selector) so `PolicyRoleCatchAll` (`-2147483648`), `PolicyRoleOperator`, and `PolicyRoleChildSA` (`-2000`) coexist natively in VPP v26.06 (with patch `0109`) at overlapping wildcard selectors without superseding or fallback-deleting each other. Same-`(role, priority, selector)` entries continue upserting cleanly, and `RemovePolicyParams` on a missing operator wildcard returns `ErrNotSupported` (absent) instead of deleting `PolicyRoleCatchAll`. Solves both Finding 1 and Item 9 (`PROTECT` wildcard vs final entry) with zero teardown gap and zero `RemoveSA` changes.
3. **Structured reporting of every failed undo step (`doctor-ipsec-spd-undo-incomplete` & `doctor-ipsec-spd-catch-all-missing`):**
   - Record refused operator undo steps in `s.spdDiverged` (`spdDivergenceNotRestored` / `spdDivergenceNotTakenBack`) and `spdLeftover` (`spd_left.go`) so shutdown keeps the catch-all below stranded rules.
   - Record refused node-wide final-entry undo steps in `s.finalUndoDiverged` (`doctor-ipsec-spd-undo-incomplete` naming selector, direction, priority, cause, and restart fix), and if restoring a running `discard` failed, update `s.discardInForce.Store(false)` and `s.unmatchedRefused` (`doctor-ipsec-spd-catch-all-missing`).
   - Record refused XFRM interface / source guard undo steps in `s.spdDiverged` / `spdLeftover` and `interfaceCatchAllRefused`.
   - Record refused WAN binding / application override guard undo steps in `s.undoDataplaneErrors` under `doctor-ipsec-spd-undo-incomplete`, updating `s.policyInterfaceRefused` if WAN binding restore failed.
4. **Failed backend switch recovery (`restoreBackendLocked` + `applyRestore`, `apply.go`, `doctor_spd_install.go`):**
   - Introduce `applyRestore` inside `restoreBackendLocked`: reload previous backend, apply `prevCfg` using startup's install-all-and-report semantics (`installUnmatchedAtStart`, `installSPDPoliciesAtStart`), call `dataplane.AttachEventBus`, and run listener publish + `s.reconcile(plan)` (`s.startupCfg = nil`) so tunnels recover even if a final entry is refused and retries every 10 seconds. If `dataplane.Load(prevBackend)` itself fails, record `s.backendRestoreFailed` so `answerSPDInstall` emits a `doctor-ipsec-spd-undo-incomplete` doctor finding.
5. **Narrow timed-retry `DISCARD` hold (settled C-2 Option 7A, `internal/component/ike/engine/final_entry_retry.go`):**
   - Narrow `missingRunningEntry()` to inspect `s.spdDiverged` for `spdDivergenceNotRestored` on a running `BYPASS` entry instead of diffing `s.applied.Policies` against `s.installedSPD`, eliminating false retry holds after clean refused-commit undo while preserving operator lockout protection when undo itself failed to restore a running bypass.
6. **Successful backend switch cutover posture (settled C-3 Option 8B):**
   - Retain single-slot `teardownForBackendSwitchLocked` -> `dataplane.Load` -> `applyConfigLocked` for rare successful `vpn ipsec backend` switches, close the persistent failed-switch outage via Item 4 (`applyRestore` + `backendRestoreFailed`), and document the transient cutover window in `standards/rfc/short/rfc4301.md`.

## Required Reading

### Platform and Subsystem Doors
- [ ] `ai/doors/system.md` - always-on boundaries, `ze_vpp`/`ze_ike` build tags, and reload atomicity rules
  → Constraint: `internal/component/ike/dataplane` stays ungated outside `ze_ike`, with VPP priority/role changes confined to `vpp_policy.go` (`//go:build ze_vpp`).
- [ ] `internal/component/ike/README.md` - `engine` and `dataplane` separation and invariants
  → Constraint: Engine reload orchestrator drives dataplane rollback exclusively through `Dataplane` interface methods under `applyMu`.
- [ ] `docs/architecture/ike/README.md` - IKE architecture overview and compile gates
  → Constraint: Linux XFRM `policy_final.go` yield behavior stays intact for kernel-only single-entry selectors while VPP uses priority-and-role coexistence (Option 1C).

### Architecture Docs
- [ ] `docs/architecture/core-design.md` ("Design decisions") - reload failure atomicity ruling ("A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve")
  → Decision: Aligns `applyConfigLocked` on Steps 1..6 with whole-transaction rollback on refusal.
- [ ] `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` ("Facts", "SPD dispositions", "Policy ownership") - VPP `supersededSPDEntries`, `recordedEntry`, `vppPriority`, `policy_final.go` yield/reinstate
  → Decision: Departs from `vppSameSPDSelector`-only fallback matching in `recordedEntry` and `supersededSPDEntries` so distinct `(role, priority)` entries coexist natively on VPP v26.06 (Option 1C).
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md` ("Design decisions", "The timer for a refused final SPD entry") - `missingRunningEntry` DISCARD hold and reload ordering
  → Decision: Departs from holding DISCARD for any missing running entry after a refused reload (Option 7A narrows the hold strictly to unrestored `BYPASS` entries in `s.spdDiverged`).
- [ ] `docs/guide/ipsec.md` ("When the entry is not there", "When Ze holds the discard back") - operator reload refusal behavior and DISCARD hold explanation
  → Constraint: Updates reload refusal behavior to reflect full SPD rollback and narrows the DISCARD hold explanation to undo divergence.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4301.md` (`RFC4301-5-1`, `RFC4301-5.2-1`, `RFC4301-5.2-9`) - unmatched traffic discard guarantees and remaining windows
  → Constraint: Closes Path 4 persistent outage (`restoreBackendLocked` -> `applyRestore` + `doctor-ipsec-spd-undo-incomplete`) and Path 5 (VPP wildcard/`PROTECT` deleting catch-all), while documenting the transient successful backend-switch cutover window (Option 8B).

**Key insights:**
- Patched VPP v26.06 (`0109`) keeps multiple entries at identical `0.0.0.0/0 -> 0.0.0.0/0` selectors and evaluates them by strict priority (`-1000`/`-2000` ahead of `-2147483648`), making Option 1C completely eliminate VPP final-entry destruction without XFRM-style yield/reinstate swaps.
- Restoring running `bypass` catch-alls BEFORE undoing operator entries and restoring running `discard` catch-alls AFTER undoing operator entries prevents any transient self-lockout window during rollback.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/ike/engine/apply.go` - `applyConfigLocked` mutates Steps 1..6 sequentially without rollback; `restoreBackendLocked` runs `applyReload` without starting peers on final-entry refusal and reports no doctor finding on `dataplane.Load` failure.
- [ ] `internal/component/ike/engine/spd_policy.go`, `spd_left.go`, `doctor_spd_install.go` - `reconcileSPDPolicies` and `undoSPDInstall` undo Step 5 alone and return `spdReconcile` (`s.spdDiverged`); `spdForward` pinning exists (`s.spdForward.pin`), while `s.finalUndoDiverged`, `s.undoDataplaneErrors`, and `s.backendRestoreFailed` do not exist yet.
- [ ] `internal/component/ike/engine/final_entry_retry.go`, `unmatched.go`, `unmatched_xfrm_interface.go` - `missingRunningEntry` diffs `s.applied.Policies` vs `s.installedSPD`; Step 3 and Step 6 partially install without returning rollback state.
- [ ] `internal/component/ike/dataplane/vpp_policy.go`, `vpp_restored.go`, `policy_final.go` - `supersededSPDEntries` and `recordedEntry` match template-free entries by selector only (deleting `PolicyRoleCatchAll` on operator wildcard or peer `PROTECT` wildcard install and dropping them via `forgetSPDEntry` -> `forgetDesiredPolicyLocked`), while XFRM uses `policy_final.go` (`yieldFinal` / `reinstateFinal`).

**Behavior to preserve:**
- Reload check order (`resolveInterfaceAddrFn` and config validation run before any dataplane mutation).
- XFRM `policy_final.go` yield/reinstate semantics for Linux XFRM's single-entry-per-selector model.
- `spdLeftover` shutdown preservation of catch-all entries beneath stranded operator rules (`warnSPDLeft`).
- Single-slot backend switch teardown-then-load on successful `vpn ipsec backend` change (Option 8B).

**Behavior to change:**
- Roll back Steps 1..6 atomically to `s.applied` (or empty when `firstApply && phase == applyReload`) in safe bypass-before-discard order on any reload refusal, reporting every refused undo step via `doctor-ipsec-spd-undo-incomplete` / `doctor-ipsec-spd-catch-all-missing`.
- Restore failed backend switches via `applyRestore` (`installUnmatchedAtStart` + `installSPDPoliciesAtStart` + `AttachEventBus` + `reconcile`) and record `s.backendRestoreFailed` if reloading the prior backend fails.
- Scope VPP `supersededSPDEntries` and `recordedEntry` fallback by role and priority (`Option 1C`) so `PolicyRoleCatchAll`, `PolicyRoleOperator`, and `PolicyRoleChildSA` coexist without mutual deletion.
- Narrow `missingRunningEntry()` (`Option 7A`) to hold `DISCARD` back only when `s.spdDiverged` holds a `spdDivergenceNotRestored` running `BYPASS`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Reload apply pipeline | `applyConfigLocked`, `restoreBackendLocked`, `internal/component/ike/engine/apply.go` | Runs Steps 1..6 in order with zero rollback on Step 2..6 refusal; `restoreBackendLocked` uses `applyReload` | Extends: tracks Step 1..6 mutations for reverse bypass-before-discard rollback to `s.applied` (or empty on `firstApply`) and adds `applyRestore` + `backendRestoreFailed` |
| Operator SPD reconcile & undo | `reconcileSPDPolicies`, `undoSPDInstall`, `spdDivergence`, `internal/component/ike/engine/spd_policy.go` | Undoes Step 5 operator entries alone and reports `spdDiverged` via `answerSPDInstall` | Extends: integrates into whole-reload rollback pinned to prior `s.spdForward` and widens divergence reporting to cover final-entry, binding, and backend-restore undo failures |
| Timed retry DISCARD hold | `missingRunningEntry`, `unmatchedHeldRefusal`, `retryNodeWideFinalEntry`, `internal/component/ike/engine/final_entry_retry.go` | Holds DISCARD retry back whenever any running policy is absent from `s.installedSPD` | Replaces condition (Option 7A): checks `s.spdDiverged` for `spdDivergenceNotRestored` on a running `BYPASS` entry instead of diffing `s.applied` vs `s.installedSPD` |
| VPP SPD selector matching | `supersededSPDEntries`, `recordedEntry`, `vppSPDEntryMetaFor`, `internal/component/ike/dataplane/vpp_policy.go` | Matches and deletes template-free entries by `vppSameSPDSelector` regardless of role/priority | Extends (Option 1C): scopes supersede and template-free fallback matching by `(Role, Priority, selector)` so `PolicyRoleCatchAll` coexists natively beside `PolicyRoleOperator` and `PolicyRoleChildSA` |
| XFRM displaced final tracker | `policyOwners.yieldFinal`, `reinstateFinal`, `internal/component/ike/dataplane/policy_final.go` | Tracks and restores XFRM final entries displaced by matching operator/tunnel selectors | Does not apply: XFRM continues using `policy_final.go`; Option 1C keeps VPP entries separate by priority/role natively |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | The core knows nothing, and everything registers | covering door (`pkg cmd internal`) | "Always-on code MUST NOT import a gated package." | agrees | Engine rollback and dataplane role/priority changes stay inside their existing `ze_ike` (`engine`) and `ze_vpp` (`dataplane/vpp_policy.go`) boundaries |
| `docs/architecture/testing/interop.md` | Design decisions | docs/architecture/testing/interop.md | "Each Docker interop suite and scenario checks only the kernel ca" | agrees | Leaves interop test suite isolation and fixture contracts untouched |
| `docs/architecture/testing/interop.md` | Design decisions | docs/architecture/testing/interop.md | "End the historical 4.2 api-flow comparison when the first route " | agrees | Leaves interop test suite isolation and fixture contracts untouched |
| `docs/architecture/testing/interop.md` | Design decisions | docs/architecture/testing/interop.md | "Repair the scoped VPN helper startup race in spec #4. Thomas cho" | agrees | Leaves interop test suite isolation and fixture contracts untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "we should use/store the hash of the yang we pre-compiled and che" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "A fresh download generates the built-in YANG cache on its first " | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "The interactive CLI and config editor follow shell key conventio" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "The settings a client gives feature X (the BFD timers or the BFD" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`): Move them t" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes:" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "A session editor (SSH, attached console) offers adoption when it" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "The adoption offer is by identity (account and origin). It does " | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Adopting requires the `config set` permission, the one typing th" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Only the sessions of the same user and the same origin are offer" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "The config editor's session verbs are verb first: `show sessions`" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "The allow and deny source lists of a service are checked by the " | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "WireGuard, whose socket the kernel holds, offers the same allow " | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "`policy { address-group <name> }` is Ze's one named list of addr" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Refuse the commit: a deny, drop or reject rule that names an emp" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "One keyword, `none`, may stand alone in any address list and mea" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "A deny, drop or reject rule whose own address list is the litera" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "is superseded where it refuses a blocking rule naming a group th" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Every named definition a config references by `@name` lives unde" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "An address group names each source of its members by the form of" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "A list may name a defined empty group alongside other members. W" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group`" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "A nonempty group with no address of the table’s family is refuse" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "The longest matching prefix wins across service `allow-from` and" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Equal-length matches on both service lists deny access. This app" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "A management access change that would lock out the committing se" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Protect the entire `policy` root against data-plane pruning at s" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Investigate chained set lookups and XFRM marks before setting an" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "An address group has at most one membership source among `cidr`," | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "An address group `url` accepts HTTP and HTTPS without a scheme w" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Use the group-level `invert yes` modifier for the complement of " | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "The 2026-12-12 row above is narrowed under the Linux `nf_tables`" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Add `policy { address-pair-group <name> { pair <id> { source <cidr\|host>; destination <cidr\|host>; } } }`" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Add `external` as a 6th mutually exclusive firewall-augmented me" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "The two 2026-12-18 rows above are superseded where they add `policy address-pair-group`" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "When the same YANG structure or type is needed in two places, fa" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Use `tcp-mss` for the fixed MSS in firewall and policy routing r" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Every service that contacts a configured server states the sourc" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "The source address of the row above is set on each server, not o" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Ze has no built-in server. It contacts no outside service, a DNS" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "An IPsec peer that Ze connects to follows the source address rul" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Completion lists the well-known public DNS servers (Google, Clou" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "outbound `source-address` also accepts `listener` to send from the listener's binding address" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "The 2026-12-12 `policy` root protection row above stands with th" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "The shared draft of the session editor keeps the full text of ev" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Pending changes carry no numbers: a change is new when its line " | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "When Ze cannot tell what the operator meant, or a commit would o" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "An entry renamed, saved, and renamed again shows as two pending " | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "When you delete an entry in which a colleague had saved an edit," | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "`discard saved all` clears a shared draft that Ze cannot read. I" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "`discard force <path>` confirms a discard that Ze stopped. Thoma" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | docs/architecture/config/yang-config-design.md | "Resuming a session that clashes with the current one saves the d" | agrees | Leaves YANG module loading, validation constraints, address groups, and editor session rules untouched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | docs/architecture/plugin/plugin-system.md | "With no daemon running, a command that parses a config starts ea" | agrees | Leaves query-mode plugin declaration and process architecture rules untouched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | docs/architecture/plugin/plugin-system.md | "runs as one VRF-aware process serving all network instances (Option B2)" | agrees | Leaves query-mode plugin declaration and process architecture rules untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | docs/architecture/api/process-protocol.md | "Every engine operation names the message it carries or `none` wi" | agrees | Leaves engine operation declarations and lossless EventBus contracts untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | docs/architecture/api/process-protocol.md | "Engine-to-plugin event delivery never drops events on queue over" | agrees | Leaves engine operation declarations and lossless EventBus contracts untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | docs/architecture/api/process-protocol.md | "At boot, a plugin that only an optional dependency edge loads (o" | agrees | Leaves engine operation declarations and lossless EventBus contracts untouched |
| `docs/architecture/api/process-protocol.md` | Design decisions | docs/architecture/api/process-protocol.md | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | Leaves engine operation declarations and lossless EventBus contracts untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | docs/architecture/firewall/table-ownership-and-shutdown-flush.md | "Static policy groups hold values without per-entry expiry. This " | agrees | Leaves policy-group firewall table ownership and dynamic set reload rules untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | docs/architecture/firewall/table-ownership-and-shutdown-flush.md | "All firewall tables referencing a dynamic policy group share its" | agrees | Leaves policy-group firewall table ownership and dynamic set reload rules untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | docs/architecture/firewall/table-ownership-and-shutdown-flush.md | "Refresh the shared expiry of a learned address on each successfu" | agrees | Leaves policy-group firewall table ownership and dynamic set reload rules untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | docs/architecture/firewall/table-ownership-and-shutdown-flush.md | "The 2026-12-13 cross-table row above is narrowed under the Linux" | agrees | Leaves policy-group firewall table ownership and dynamic set reload rules untouched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | docs/architecture/firewall/table-ownership-and-shutdown-flush.md | "Preserve learned `dynamic` group entries and remaining timeouts " | agrees | Leaves policy-group firewall table ownership and dynamic set reload rules untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "A commit fails when it configures a feature that programs only t" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "A configuration that holds such a mismatch is refused at daemon " | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "The VPP firewall verifier, not a YANG annotation, decides whethe" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Every data-plane selector names the plane it programs, `kernel` " | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "BGP egress next-hop rewriting belongs exclusively in the export " | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Egress export chains configure next-hop rewriting through one un" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Within an export chain, explicit next-hop sets" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Auto-appended trailing `next-hop:auto` applies only to forwarded" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Every automatic filter-chain member Ze inserts" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md (`2026-11-26`) | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Enforces "A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve" across all 6 SPD reload steps |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "The rule of 2026-11-23 above, that a configuration which holds a" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "The two rows of 2026-11-26 above hold for the additional service" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Each plugin registers its own implied entry in `plugin { mandatory { } }`" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "When a plugin whose `mandatory` value is `yes` fails at boot, ze" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Keep existing plugin failure handling. This supersedes both plug" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "The two reactor commands that write to a peer's session under th" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "An incomplete BGP peer definition, an undecodable peer family or" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "An accepted configuration commit retries every BGP neighbour who" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "A firewall term's `source-address` and `destination-address` are" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` i" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Ze provides the built-in `admin` and `read-only` authorization p" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Ze accepts by default a second BGP session whose neighbor presen" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "Ze never starts with a policy route (`policy route`) left out be" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "The two 2026-11-26 and 2026-11-29 rows above stand with the earl" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/core-design.md` | Design decisions | docs/architecture/core-design.md | "By default a long-lived stale route is to be withheld from every" | agrees | Leaves Ze core architectural invariants across data-plane selectors, reload atomicity, filter chains, and startup untouched |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `internal/component/ike/engine` | "The IPsec engine (the `ike` plugin) runs inside the daemon only, for now, and a process of its own (`external { run "ze plugin ike"; }`) is refused. The main session recommended it and Thomas answered yes. The reason: an engine in a separate process installs live tunnels that show, clear, the health check and redistribution do not see." | agrees | Engine remains `RunsInProcessOnly` with `applyMu`-serialized state for `answerSPDInstall` (`doctor-ipsec-spd-undo-incomplete`) |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | The timer for a refused final SPD entry | `internal/component/ike/engine/final_entry_retry.go` | "The pass installs no DISCARD while an operator entry of the running configuration is neither installed in its running form nor recorded as refused (`missingRunningEntry`)." | departs | Departs under settled Option 7A: narrowed to hold DISCARD only when `s.spdDiverged` holds `spdDivergenceNotRestored` on a running `BYPASS` entry |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Facts | `internal/component/ike/dataplane/vpp_policy.go` | "In VPP v26.06, `ipsec_input_policy_match` matches inbound tunnel-mode PROTECT entries by `(spi, da, sa)` in `ip4_inbound_tun_protect_policies` (each referencing one `sa_id`), `ipsec_spd_entry_add_del_v2` matches an SPD entry by its entire struct content rather than upserting by selector, and `ipsec_sad_entry_del` can return `retval == 0` while an SPD entry still references the SA." | agrees | Confirms VPP matches SPD entries by full struct content rather than upserting by selector, so Option 1C keeps distinct `(role, priority)` entries natively in VPP |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | SPD dispositions | `internal/component/ike/dataplane/vpp_policy.go` | "VPP patch `0109` (`third_party/vpp-patches-v26.06/0109-ipsec-inbound-bypass-discard-l4-match.patch`, `third_party/vpp-patches-v26.06/README.md`) enforces inbound BYPASS and DISCARD L4 matching, RFC 3948 UDP 4500 classification, priority ties, and hash-table exclusion." | agrees | Patch `0109` (with `0106`) enforces strict descending priority across `PROTECT`, `BYPASS`, and `DISCARD`, enabling Option 1C coexistence |
| `third_party/vpp-patches-v26.06/README.md` | What 0106 changes | `internal/component/ike/dataplane/vpp_policy.go` | "An unmarked packet that is not ESP, AH or IKE is matched over the BYPASS and DISCARD entries and the PROTECT entries' selectors (addresses, protocol, ports), highest priority first: BYPASS passes it (`IPSec policy bypass`), DISCARD drops it (`IPSec policy discard`), PROTECT drops it (`IPSec cleartext matched protect`), no match passes it as before" | agrees | Documents priority-ordered cleartext matching across `BYPASS`, `DISCARD`, and `PROTECT` relied on by Option 1C (live 2026-12-31 probe confirmation owed as a `## Facts` row on `ipsec-8-ikev2-child-xfrm.md` in Phase 4) |
| `third_party/vpp-patches-v26.06/README.md` | What 0109 changes | `internal/component/ike/dataplane/vpp_policy.go` | "ESP, AH, and IKE evaluate BYPASS and DISCARD by priority (`ipsec_input_cleartext_verdict(NULL, bypass, discard)`): higher priority wins and DISCARD wins ties, matching 0106." | agrees | Documents strict priority ordering for ESP, AH, and IKE alongside `0106` cleartext priority ordering |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | SPD dispositions | `internal/component/ike/dataplane/vpp_policy.go` | "Template-free entries (`BYPASS`/`DISCARD`) upsert and match by selector (`vppSameSPDSelector`) in `recordedEntry` so changing or tearing down a `PolicyRoleCatchAll` entry succeeds cleanly even if the removal probe carries a different disposition." | departs | Departs under settled Option 1C: template-free supersede and fallback matching in `vpp_policy.go` preserve `PolicyRoleCatchAll` separately from `PolicyRoleOperator` and `PolicyRoleChildSA` by role and priority |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | SPD dispositions | `internal/component/ike/engine/apply.go` | "The operator's entries have changed by then, because a reload reconciles them first, so the refused commit leaves its own entries in the dataplane." | departs | Departs because transactional Steps 1..6 rollback restores prior running operator entries and state on any reload refusal |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Policy ownership | `internal/component/ike/dataplane/vpp_policy.go` | "Outbound policies and template-free (BYPASS/DISCARD) policies upsert by selector add-before-delete (`supersededSPDEntries`, `deleteSupersededSPDEntries`) while inbound PROTECT entries coexist per `(selector, SaID)` during make-before-break Child SA rekey (`RFC7296-2.8.1-1`)" | departs | Departs under settled Option 1C: `supersededSPDEntries` and `deleteSupersededSPDEntries` scope template-free and outbound upsert by `(Role, Priority, selector)` so `PolicyRoleCatchAll` coexists beside operator wildcards and wildcard peer `PROTECT` |
| `docs/guide/ipsec.md` | When the entry is not there | `internal/component/ike/engine/apply.go` | "A commit refused at the catch-all has already changed the `policy` entries, and Ze does not put the previous ones back." | departs | Departs because a refused reload now restores all prior Step 1..6 state (including operator `policy` entries) atomically to the running configuration |
| `docs/guide/ipsec.md` | When the entry is not there | `internal/component/ike/engine/final_entry_retry.go` | "**When Ze holds the discard back.** A commit can be refused at the catch-all while Ze still tries to install the one from the start. That commit has already changed the `policy` entries, so an entry of the running configuration can be missing." | departs | Departs under Option 7A: Ze holds `DISCARD` back only when undo failed to restore a running `BYPASS` entry (`spdDivergenceNotRestored`) |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | `RFC4301-5-1` | "[RFC4301-5-1] [MUST] If no policy is found in the SPD that matches a packet (for either inbound or outbound traffic), the packet MUST be discarded (§5)" | agrees | Closes persistent failed backend-switch gap (Item 4) and VPP wildcard/`PROTECT` catch-all deletion gap (Option 1C), and documents transient backend-switch cutover window (Option 8B) |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | `RFC4301-5.2-1` | "[RFC4301-5.2-1] [MUST] Since the SPD-I is just a part of the SPD, if a packet that is looked up in the SPD-I cannot be matched to an entry there, then the packet MUST be discarded. (§4.4.1)" | agrees | Closes failed backend-switch (`applyRestore` + `doctor-ipsec-spd-undo-incomplete`) and VPP wildcard/`PROTECT` catch-all deletion windows in `RFC4301-5.2-1` |
| `standards/rfc/short/rfc4301.md` | Compliance Checklist | `RFC4301-5.2-9` | "[RFC4301-5.2-9] [MUST] (No SAs are created in response to receipt of a packet that requires IPsec protection; only BYPASS or DISCARD cache entries can be created this way.) If there is no match, discard the traffic. (§5.2)" | agrees | Closes the same SPD-I failed-switch and VPP catch-all deletion windows in `RFC4301-5.2-9` |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Reload / first-apply configuration commit entering `applyConfigLocked(cfg, applyReload)` (`internal/component/ike/engine/apply.go`).
- Backend switch rollback entering `applyReloadWithBackendSwitch` -> `restoreBackendLocked(prevBackend, prevCfg)` (`apply.go`).
- VPP SPD policy add/remove entering `vppBackend.InstallPolicy` / `RemovePolicyParams` (`internal/component/ike/dataplane/vpp_policy.go`).
- Timed retry pass `retryNodeWideFinalEntry` -> `missingRunningEntry()` (`internal/component/ike/engine/final_entry_retry.go`).

### Transformation Path
1. **Transactional Reload & Reverse Undo (`applyConfigLocked`):** Captures pre-apply state (`s.applied`, `s.spdApplied`, `s.spdForward`, `s.installedSPD`, `s.spdRefused`, `s.policyInterfaceRefused`, `s.unmatchedAction`, `s.discardInForce`). Executes Steps 1..6 keeping committed fields unchanged until Step 6 succeeds. On refusal in Steps 2..6 (or reset to empty when `firstApply`), rolls back in strict order: (a) restore running `bypass` final entries + forward default first if Step 6 wrote `discard`, (b) undo Step 5 operator rules pinned to prior `s.spdForward`, (c) revert Step 4 `moveSPDForwardAnswer` to prior `s.spdForward`, (d) restore running `discard` final entries LAST, (e) undo Step 3 XFRM interface entries, (f) undo Step 2 application override guard, (g) undo Step 1 WAN policy interface binding.
2. **Undo Failure Accounting (`doctor-ipsec-spd-undo-incomplete`):** Every failed undo step populates its divergence/error bucket (`s.spdDiverged`, `s.finalUndoDiverged`, `s.undoDataplaneErrors`, `spdLeftover`) alongside selector, direction, priority, cause, and restart remediation; failure to restore a running `discard` updates `s.discardInForce` and `s.unmatchedRefused` (`doctor-ipsec-spd-catch-all-missing`).
3. **Failed Backend Switch Recovery (`restoreBackendLocked` -> `applyRestore`):** Calls `dataplane.Load(prevBackend)`; if that fails, records `s.backendRestoreFailed` for `answerSPDInstall`. Otherwise runs `applyRestore` (startup semantics: `installUnmatchedAtStart` + `installSPDPoliciesAtStart`, `AttachEventBus`, publish listeners + `s.reconcile(plan)` with `s.startupCfg = nil`, arming the 10-second retry if any final entry was refused).
4. **VPP Role/Priority Coexistence (`vpp_policy.go`, Option 1C):** Keys template-free supersede checks and `recordedEntry` fallback by `(role, priority, selector)` so `PolicyRoleCatchAll` (`-2147483648`), `PolicyRoleOperator`, and `PolicyRoleChildSA` (`-2000`) stay mutually independent in VPP and `desiredPolicies`.
5. **Narrow Retry Hold (`final_entry_retry.go`, Option 7A):** `missingRunningEntry()` inspects `s.spdDiverged` for `spdDivergenceNotRestored` entries belonging to a running `BYPASS` policy and holds `DISCARD` only when such undo divergence exists.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine (`applyConfigLocked`) ↔ Dataplane (`Dataplane`) | `InstallPolicy`, `RemovePolicyParams`, `SetPolicyInterface`, `SetForwardDefault` under `applyMu` | Design |
| Dataplane (`vppBackend`) ↔ VPP v26.06 API | Multiple SPD entries at identical selector separated by priority (`-1000`/`-2000` vs `-2147483648`) | Live VPP v26.06 verified |

### Changed-Wire Census

**Search evidence:** Searched `applyConfigLocked`, `restoreBackendLocked`, `undoSPDInstall`, `missingRunningEntry`, `supersededSPDEntries`, `recordedEntry`, and `IpsecSpdEntryAddDelV2` across `internal/` and `pkg/`. Zero IKEv2 wire formats, YANG schemas, GoVPP binary API schemas, or external plugin RPC (`pkg/plugin/rpc`) wire formats change; every modification is internal Go reload orchestration, doctor state accounting, and VPP SPD entry filtering in `internal/component/ike/engine` and `internal/component/ike/dataplane`.

### Integration Points
- `internal/component/ike/engine/apply.go` - transactional reload rollback across Steps 1..6 (including `firstApply` reload rollback) and `applyRestore` inside `restoreBackendLocked`.
- `internal/component/ike/engine/spd_policy.go`, `unmatched.go`, `unmatched_xfrm_interface.go`, `doctor_spd_install.go` - forward-pinning during Step 5 undo, bypass-before-discard Step 6 undo, and `finalUndoDiverged` / `undoDataplaneErrors` / `backendRestoreFailed` reporting in `answerSPDInstall`.
- `internal/component/ike/engine/final_entry_retry.go` - narrow `missingRunningEntry()` to `spdDivergenceNotRestored` on running `BYPASS` entries (Option 7A).
- `internal/component/ike/dataplane/vpp_policy.go` - priority-and-role-scoped `supersededSPDEntries` and `recordedEntry` fallback (Option 1C).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Reload rollback drives the same `Dataplane` interface methods and doctor check records (`answerSPDInstall`) under `applyMu` |
| No unintended coupling (components stay isolated) | Yes | `engine` passes `SPParams{Role, Priority}` without knowing VPP handle internals; `vpp_policy.go` honors `Role`/`Priority` purely inside `ze_vpp` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `undoSPDInstall`, `spdForward.pin`, `spdDiverged`, `spdLeftover`, `installUnmatchedAtStart`, and `installSPDPoliciesAtStart` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Control-plane reload/recovery only; ESP datapath untouched |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | Reuses existing `ipsec-spd-install` check (`doctor_spd_install.go`) and `codeDoctorIPsecSPDUndoIncomplete` / `codeDoctorIPsecSPDCatchAllMissing` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched `spdInstallCheckDecl`, `engineDoctorChecks`, `answerSPDInstall`; zero new plugins or switch tables |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Patched VPP v26.06 (`0109`) preserves multiple SPD entries sharing `0.0.0.0/0 -> 0.0.0.0/0` cleanly and evaluates them by strict descending priority (`-1000`/`-2000` ahead of `-2147483648`) without falling through `PROTECT` | `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (`Facts`, `SPD dispositions`), `third_party/vpp-patches-v26.06/README.md` (`What 0106 changes`, `What 0109 changes`), and the 2026-12-31 live VPP v26.06 `packet-generator` trace (new `## Facts` probe row owed in Phase 4) | Coexistence (Option 1C) would fail to protect or bypass cleanly | Live VPP v26.06 verification (2026-12-31) + `TestVPPWildcardOperatorAndProtectCoexistWithFinal` | validated |
| A-2 | Restoring running `bypass` catch-all rules before undoing operator rules and restoring running `discard` catch-all rules after undoing operator rules prevents transient traffic loss on all undo paths | Reload order analysis in `apply.go`, `unmatched.go`, `spd_policy.go` | Partial undo could transiently drop SSH/control bypasses | `TestRefusedCommitRestoresUnmatchedWithoutLockout` | unvalidated |
| A-3 | Three code paths reach `applyConfigLocked(cfg, applyReload)` with `s.spdApplied == false` (`firstApply == true`) outside a backend switch | Inspected `apply.go` (`emptyPolicyInterface`, `teardownEmptyPolicyInterfaceCatchAll`, failed startup) | Empty-to-nonempty refused first reload could retain half-installed state | `TestRefusedFirstReloadUnwindsToEmptyState` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | An undo step itself fails in the dataplane (kernel `-EACCES`/error or VPP disconnect), leaving a rejected bypass in force or a running bypass absent | Divergent selector in `answerSPDInstall` | Record in `s.spdDiverged` / `s.finalUndoDiverged` / `s.undoDataplaneErrors` (`doctor-ipsec-spd-undo-incomplete`), preserve `discardInForce` accuracy, keep `spdLeftover` shutdown guard, and hold `DISCARD` back if a running `BYPASS` is `spdDivergenceNotRestored` (Option 7A) |
| R-2 | `restoreBackendLocked` restores an incompatible previous backend that immediately refuses final entries while peers were stopped | Peers fail to come up after failed switch | Use startup semantics (`applyRestore`) so peers start cleanly while 10-second retry recovers missing final entries; record `s.backendRestoreFailed` if `dataplane.Load` fails |
| R-3 | Transient cutover window exists during a successful `vpn ipsec backend` switch (`Option 8B`) | Documented in `RFC4301-5-1`, `RFC4301-5.2-1`, `RFC4301-5.2-9` | Explicitly accepted under C-3 Option 8B as a rare maintenance edit |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A refused reload leaves rejected bypasses or missing final entries active in the kernel/VPP, or self-locks out SSH during rollback, or deletes VPP catch-alls on wildcard operator/tunnel teardown |
| How is it reverted? | Single commit revert restores prior sequential reload apply and XFRM/VPP behavior cleanly |
| Who else touches this path? | `spec-ipsec-vpp-final-entry-before-bind` (depends on Option 1C in `vpp_policy.go` before enabling VPP 10-second retry) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `applyConfigLocked` (`internal/component/ike/engine/apply.go`) | → | Reverse bypass-before-discard rollback across Steps 1..6 + `spdForward` pin | `TestRefusedCommitPutsTheOperatorEntriesBack` |
| `restoreBackendLocked` (`internal/component/ike/engine/apply.go`) | → | `applyRestore` + `backendRestoreFailed` doctor reporting | `TestFailedBackendSwitchRestoresPeersAndReportsCatchAll` |
| `vppBackend.InstallPolicy` / `RemovePolicyParams` (`internal/component/ike/dataplane/vpp_policy.go`) | → | Role/priority-scoped `supersededSPDEntries` and `recordedEntry` fallback (Option 1C) | `TestVPPWildcardOperatorAndProtectCoexistWithFinal` |
| `retryNodeWideFinalEntry` (`internal/component/ike/engine/final_entry_retry.go`) | → | Narrowed `missingRunningEntry()` reading `spdDivergenceNotRestored` on running `BYPASS` (Option 7A) | `TestRetryHoldsDiscardOnlyOnDivergedBypass` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A reload commit that adds, edits (same or new selector), and removes operator entries is refused at the node-wide final entry (`assertUnmatched`) while the dataplane accepts the operator entries | The dataplane and `s.installedSPD` hold the exact pre-commit operator entries, rejected bypasses are removed, and prior `s.spdRefused` findings remain intact (zero false state committed) | An entry the dataplane refuses to restore or remove is recorded in `s.spdDiverged` and reported under `doctor-ipsec-spd-undo-incomplete` |
| AC-2 | The refused reload commit also toggled `unmatched` (`bypass <-> discard`), and the dataplane accepted part of the candidate final entries before refusing | Every node-wide final entry and namespace forward default returns to the running disposition cleanly without ever placing `discard` ahead of restored running bypasses | A final entry whose undo step fails is recorded in `s.finalUndoDiverged` (`doctor-ipsec-spd-undo-incomplete`) and updates `s.discardInForce` / `s.unmatchedRefused` (`doctor-ipsec-spd-catch-all-missing`) |
| AC-3 | A reload commit (or `firstApply` arriving as a reload) fails at a later step after modifying `applyPolicyInterface`, `applyApplicationOverride`, `installXFRMInterfaceEntries`, or `moveSPDForwardAnswer` | Every earlier step rolls back to `s.applied` (or clean empty state when `firstApply`) including pinned `s.spdForward` and XFRM interface guards/exemptions | Failed undo steps record into `s.spdDiverged` / `s.undoDataplaneErrors` under `doctor-ipsec-spd-undo-incomplete` |
| AC-4 | On VPP (Option 1C), commits add, keep, or remove an operator wildcard entry, or a wildcard peer negotiates/tears down `PROTECT` entries (`RemoveSA` / `RemovePolicyParams`) | `PolicyRoleCatchAll` (`-2147483648`), `PolicyRoleOperator`, and `PolicyRoleChildSA` (`-2000`) remain independently installed in VPP and `desiredPolicies`; removing an operator wildcard when absent returns `ErrNotSupported` without deleting `PolicyRoleCatchAll` | None; both layers coexist by strict VPP priority |
| AC-5 | A `vpn ipsec backend` switch fails (`dataplane.Load` or candidate apply refusal) and restoring the prior backend refuses a final entry (or fails `dataplane.Load(prevBackend)`) | `applyRestore` brings up accepted SPD rules, operator bypasses, and peers immediately while reporting missing final entries for 10 s retry; if `Load(prevBackend)` fails, `s.backendRestoreFailed` surfaces under `doctor-ipsec-spd-undo-incomplete` | Missing final entries until recovered by the 10-second retry; transient cutover during successful backend switches per Option 8B |
| AC-6 | Timed retry checks `missingRunningEntry()` after a cleanly refused reload vs an undo failure on a running `BYPASS` entry (Option 7A) | Cleanly undone reloads let `DISCARD` retry proceed normally; an unrestored running `BYPASS` (`spdDivergenceNotRestored`) holds `DISCARD` back via `unmatchedHeldRefusal` | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Commits an invalid `unmatched` change alongside new `vpn ipsec policy` bypasses | `applyConfigLocked` refuses at Step 6 -> reverse bypass-before-discard rollback -> kernel/VPP matches prior config | `test/ipsec/ipsec-refused-commit-restores-spd.ci` and `TestRefusedCommitPutsTheOperatorEntriesBack` |
| 2 | Switches `vpn ipsec backend` to an unavailable backend | `applyReloadWithBackendSwitch` -> `restoreBackendLocked` (`applyRestore`) -> peers stay up and `ze doctor` reports exact failure | `TestFailedBackendSwitchRestoresPeersAndReportsCatchAll` |
| 3 | Runs overlapping wildcard operator policy and wildcard `PROTECT` peer on VPP | `vppBackend` role/priority scoping (Option 1C) -> both entries coexist without mutual deletion across commits and tunnel teardown | `TestVPPWildcardOperatorAndProtectCoexistWithFinal` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestRefusedCommitPutsTheOperatorEntriesBack` (`internal/component/ike/engine`) | Added, edited (same and new selector), and removed operator entries restored cleanly when Step 6 refuses; `s.spdRefused` preserved | |
| `TestRefusedCommitUndoFailureIsReported` (`internal/component/ike/engine`) | Failed restore/remove during undo records `spdDiverged`, `finalUndoDiverged`, `undoDataplaneErrors`, and accurate `discardInForce` under `doctor-ipsec-spd-undo-incomplete` | |
| `TestRefusedCommitRestoresUnmatchedWithoutLockout` (`internal/component/ike/engine`) | Toggling `bypass -> discard` and failing restores `bypass` before undoing operator rules; toggling `discard -> bypass` restores `discard` last | |
| `TestRefusedFirstReloadUnwindsToEmptyState` (`internal/component/ike/engine`) | All three `firstApply && phase == applyReload` paths unwind cleanly on Step 2..6 refusal | |
| `TestFailedBackendSwitchRestoresPeersAndReportsCatchAll` (`internal/component/ike/engine`) | Failed switch runs `applyRestore` starting peers + retrying refused catch-all; failed `Load(prevBackend)` emits `doctor-ipsec-spd-undo-incomplete` | |
| `TestVPPWildcardOperatorAndProtectCoexistWithFinal` (`internal/component/ike/dataplane`, real VPP) | All 6 operator wildcard cases plus wildcard peer `PROTECT` lifecycle leave `PolicyRoleCatchAll` and `desiredPolicies` intact under Option 1C | |
| `TestRetryHoldsDiscardOnlyOnDivergedBypass` (`internal/component/ike/engine`) | Replaces `TestRetryHoldsTheDiscardWhileARunningEntryIsMissing`: verifies Option 7A holds `DISCARD` only for `spdDivergenceNotRestored` on `BYPASS` | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| VPP `PolicyRoleCatchAll` priority (`PriorityUnmatched`) | `-2147483648` vs `order` `1..2147483647` (`-1..-2147483647`) | `2147483647` (`-2147483647`) | `0` refused at YANG/parse | `>2147483647` refused at YANG/parse |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ipsec-refused-commit-restores-spd` | `test/ipsec/ipsec-refused-commit-restores-spd.ci` | Refuse reload adding a bypass at catch-all step, verify rejected bypass absent from kernel/VPP, running bypasses kept, and failed backend switch reported cleanly | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| Wildcard peer `PROTECT` coexistence on VPP | `internal/component/ike/dataplane/vpp_real_cleartext_integration_test.go` (`test/interop-ipsec/`) | strongSwan / VPP packet-generator | Wildcard `PROTECT` + `PolicyRoleCatchAll` coexistence drops cleartext at `PROTECT`, encrypts outbound, and preserves final entry on teardown | |

## Subsystems changed
- `internal/component/ike/engine` - transactional Steps 1..6 reload rollback (including `firstApply` reload), `applyRestore` + `backendRestoreFailed` in `restoreBackendLocked`, expanded undo divergence reporting in `answerSPDInstall`, and narrowed Option 7A `missingRunningEntry()`.
- `internal/component/ike/dataplane` - role-and-priority-scoped `supersededSPDEntries` and `recordedEntry` fallback in `vpp_policy.go` (Option 1C).

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | Uses existing `vpn ipsec` schema |
| YANG validation constraints | N-A | No YANG changes |
| YANG custom validators | N-A | No YANG changes |
| CLI commands/flags | No | Uses existing `show vpn ipsec` and `ze doctor` |
| CLI grammar (keyword before value) | N-A | No CLI grammar changes |
| Editor autocomplete | N-A | No config syntax additions |
| Functional test for new RPC/API | Yes | `test/ipsec/ipsec-refused-commit-restores-spd.ci` and live VPP `vpp_real_cleartext_integration_test.go` |
| Pipe completeness | N-A | No command output format changes |
| Env var registration | N-A | No new `ze.*` env var |
| Doctor check for runtime dependencies | Yes | Extends `ipsec-spd-install` (`doctor_spd_install.go`) with `finalUndoDiverged`, `undoDataplaneErrors`, and `backendRestoreFailed` under `codeDoctorIPsecSPDUndoIncomplete` |
| Doctor code per problem class | Yes | Reuses registered `doctor-ipsec-spd-undo-incomplete` and `doctor-ipsec-spd-catch-all-missing` with exact selector/direction/priority/cause |
| Prometheus counters/metrics | No | Existing IPsec gauges unchanged |
| BGP family surface (new SAFI / capability / attribute) | N-A | IPsec subsystem only |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/ikev2-engine.md`, `standards/rfc/short/rfc4301.md` (`RFC4301-5-1`, `RFC4301-5.2-1`, `RFC4301-5.2-9`) |
| 2 | Config syntax changed? | No | Zero YANG changes |
| 3 | CLI command added/changed? | No | Zero CLI changes |
| 4 | API/RPC added/changed? | No | No RPC changes |
| 5 | Plugin added/changed? | No | No plugin registration changes |
| 6 | Has a user guide page? | Yes | `docs/guide/ipsec.md` ("When the entry is not there" and "When Ze holds the discard back") |
| 7 | Wire format changed? | No | No wire changes |
| 8 | Plugin SDK/protocol changed? | No | Internal IKE engine and dataplane only |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc4301.md` (close Path 4 failed-switch window and Path 5 VPP catch-all deletion; document Option 8B transient cutover) |
| 10 | Test infrastructure changed? | No | Uses existing test harnesses |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Verified `docs/comparison.md` and `website/compare/` unaffected |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` ("Facts" for the 2026-12-31 live `0106`/`0109` priority-coexistence measurement row, "SPD dispositions", "Policy ownership") and `docs/architecture/ike/ipsec-7-ikev2-engine.md` ("The timer for a refused final SPD entry") |
| 13 | Route metadata keys added/changed? | No | Not route metadata |
| 14 | Prometheus counters added/changed? | No | None added |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No new registrations |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Checked via `./le spec citation anchors`: updates `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `docs/architecture/ike/ipsec-7-ikev2-engine.md`, `docs/guide/ipsec.md`; other anchored pages checked and unaffected |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Verify `docs/guide/ipsec.md` examples and text match atomic rollback |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/ikev2-engine.md` | Scope/gap summary and RFC4301 closure notes | Docs & RFC sync phase |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/ipsec.md` | Currently states refused commits leave `policy` entries altered and holds `DISCARD` for any missing entry | Docs & RFC sync phase |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: rg -l "holds the discard back\|does not put the previous ones back" website/` | No website page carries the old wording | N-A |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: rg -l "holds the discard\|refused.*spd" docs/comparison.md website/compare/` | Not listed in comparison tables | N-A |
| Wiki (`grep -il "ipsec" ../wiki/*.md`) | `../wiki/ipsec.md` (when wiki checkout is synced) | Mirrors `docs/guide/ipsec.md` | wiki sync |

## Design presentation

### What changes

1. A refused `vpn ipsec` reload commit atomically rolls back Steps 1 through 6 (WAN interface bind, override guard, XFRM interface entries, forward answer, operator policies, and node-wide catch-alls) in bypass-before-discard order, reporting every failed undo step under `doctor-ipsec-spd-undo-incomplete`.
2. Failed `vpn ipsec backend` switches run `applyRestore` (startup install semantics + peers active + 10 s retry) and surface `backendRestoreFailed` under `doctor-ipsec-spd-undo-incomplete`.
3. On VPP, Option 1C scopes `supersededSPDEntries` and `recordedEntry` fallback by role and priority so `PolicyRoleCatchAll` coexists natively beside operator wildcard and wildcard peer `PROTECT` entries without mutual deletion.
4. Option 7A narrows `missingRunningEntry()` to hold `DISCARD` back only on `spdDivergenceNotRestored` running `BYPASS` entries, and Option 8B keeps cold teardown-then-load on successful backend switches.

### Before and after

1. **Before:** A reload refused at Step 6 left candidate operator policies, guards, and partial catch-alls active; VPP wildcard rules and wildcard peer `PROTECT` SAs deleted `PolicyRoleCatchAll`; and failed backend switches left no peers running and no doctor finding.
2. **After:** Refused reloads restore exact running state; VPP wildcard rules and `PolicyRoleCatchAll` coexist cleanly by priority; failed backend switches restore peers with retry/doctor findings; and `DISCARD` is held back only when an actual bypass undo failed.

### Alternatives set aside

| Alternative | Why set aside |
|---|---|
| Run `reconcileSPDPolicies` backwards without transactionally pinning `spdForward` or restoring final entries | Fails on Step 4 move, leaves partial catch-all DISCARDs cutting SSH, and drops `spdRefused` |
| Option 1B: port XFRM's `yieldFinal` / `reinstateFinal` to `vppBackend` across `RemovePolicyParams` and `RemoveSA` | Rejected by owner approval of Option 1C: patched VPP v26.06 (`0109`) supports priority-ordered multi-entry coexistence natively with zero `RemoveSA` changes |
| Option 7B: remove `missingRunningEntry()` DISCARD hold completely | Rejected by owner approval of Option 7A: keeping hold for genuine `spdDivergenceNotRestored` bypass divergence protects operator SSH |
| Option 8A: two-handle parallel backend load for successful `vpn ipsec backend` switches | Rejected by owner approval of Option 8B: rare maintenance backend switches retain cold cutover documented in `rfc4301.md` |

### Documents departed from

All departures below are approved (`Option 1C / 7A / 8B`, Thomas 2026-12-31):

- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, section `"SPD dispositions"`: departed from `"Template-free entries (`BYPASS`/`DISCARD`) upsert and match by selector (`vppSameSPDSelector`) in `recordedEntry` so changing or tearing down a `PolicyRoleCatchAll` entry succeeds cleanly even if the removal probe carries a different disposition."` under Option 1C (before: `vpp_policy.go` treated all template-free policies at one selector as mutually superseding and interchangeable in `recordedEntry`; after: `vpp_policy.go` scopes supersede and fallback matching by `(role, priority, selector)` so `PolicyRoleCatchAll` stays distinct from `PolicyRoleOperator` and `PolicyRoleChildSA`).
- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, section `"SPD dispositions"`: departed from `"The operator's entries have changed by then, because a reload reconciles them first, so the refused commit leaves its own entries in the dataplane."` (before: a commit refused at Step 6 left the rejected candidate's operator `policy` entries active in the dataplane; after: `applyConfigLocked` rolls back Steps 1..6 in reverse bypass-before-discard order so prior operator entries, `installedSPD`, and `spdRefused` are restored).
- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, section `"Policy ownership"`: departed from `"Outbound policies and template-free (BYPASS/DISCARD) policies upsert by selector add-before-delete (`supersededSPDEntries`, `deleteSupersededSPDEntries`) while inbound PROTECT entries coexist per `(selector, SaID)` during make-before-break Child SA rekey (`RFC7296-2.8.1-1`)"` under Option 1C (before: `supersededSPDEntries` replaced every outbound or template-free policy sharing a selector regardless of role or priority; after: `supersededSPDEntries` and `deleteSupersededSPDEntries` scope upsert matching by `(role, priority, selector)` so `PolicyRoleCatchAll`, `PolicyRoleOperator`, and `PolicyRoleChildSA` coexist natively).
- `docs/architecture/ike/ipsec-7-ikev2-engine.md`, section `"The timer for a refused final SPD entry"`: departed from `"The pass installs no DISCARD while an operator entry of the running configuration is neither installed in its running form nor recorded as refused (`missingRunningEntry`)."` under Option 7A (narrowed to `spdDivergenceNotRestored` running `BYPASS` in `s.spdDiverged`).
- `docs/guide/ipsec.md`, section `"When the entry is not there"`: departed from `"A commit refused at the catch-all has already changed the `policy` entries, and Ze does not put the previous ones back."` and `"**When Ze holds the discard back.** A commit can be refused at the catch-all while Ze still tries to install the one from the start. That commit has already changed the `policy` entries, so an entry of the running configuration can be missing."` due to full reload rollback and Option 7A.

### Choices for Thomas

| # | Question | Options | Decision |
|---|---|---|---|
| C-1 | How should Finding 1 and Item 9 keep final entries and overlapping operator wildcard / wildcard peer `PROTECT` entries apart on VPP? | `(a) (Recommended: Option 1C)` Scope `supersededSPDEntries` and `recordedEntry` by role/priority so `PolicyRoleCatchAll` (`-2147483648`) coexists natively in VPP alongside `PolicyRoleOperator` and `PolicyRoleChildSA` (`-2000`, proven live on VPP v26.06 with patch `0109`); `(b) (Option 1B)` Mirror XFRM's `yieldFinal` / `reinstateFinal` across `RemovePolicyParams` and `RemoveSA` | Approved Option 1C (Thomas, 2026-12-31: "recommendations are fine") |
| C-2 | What becomes of the timed-retry `DISCARD` hold (`missingRunningEntry` in `final_entry_retry.go`)? | `(a) (Recommended: Option 7A)` Narrow it to hold `DISCARD` only when `s.spdDiverged` holds an unrestored running `BYPASS` (`spdDivergenceNotRestored`); `(b) (Option 7B)` Remove the hold and its docs section altogether | Approved Option 7A (Thomas, 2026-12-31: "recommendations are fine") |
| C-3 | Should a successful `vpn ipsec backend` switch close its transient cutover window (`kernel <-> vpp`) or document it? | `(a) (Recommended: Option 8B)` Keep cold teardown-then-load for a successful backend switch, close failed-switch persistence via Item 4, and document the transient cutover window in `standards/rfc/short/rfc4301.md`; `(b) (Option 8A)` Refactor `dataplane` for two-handle parallel cutover | Approved Option 8B (Thomas, 2026-12-31: "recommendations are fine") |

## Implementation Steps

1. **Phase: VPP Priority-and-Role Coexistence (Option 1C, unblocks `spec-ipsec-vpp-final-entry-before-bind`)**
   - Scope `supersededSPDEntries` and `recordedEntry` template-free matching in `internal/component/ike/dataplane/vpp_policy.go` by `(Role, Priority, selector)`.
   - Verify `TestVPPWildcardOperatorAndProtectCoexistWithFinal` against fake and real VPP v26.06.
2. **Phase: Transactional Steps 1..6 Reload Rollback & `firstApply` Unwind (`apply.go`, `spd_policy.go`, `unmatched*.go`)**
   - Implement reverse bypass-before-discard rollback, `s.spdForward` pinning during Step 5 undo, and `firstApply && phase == applyReload` cleanup.
   - Verify `TestRefusedCommitPutsTheOperatorEntriesBack`, `TestRefusedCommitRestoresUnmatchedWithoutLockout`, and `TestRefusedFirstReloadUnwindsToEmptyState`.
3. **Phase: Divergence Doctor Reporting, `applyRestore`, and Narrowed Hold (Option 7A / 8B)**
   - Add `s.finalUndoDiverged`, `s.undoDataplaneErrors`, `s.backendRestoreFailed` in `doctor_spd_install.go`, implement `applyRestore` inside `restoreBackendLocked` (`apply.go`), and narrow `missingRunningEntry()` to `spdDivergenceNotRestored` on `BYPASS` (`final_entry_retry.go`).
   - Verify `TestRefusedCommitUndoFailureIsReported`, `TestFailedBackendSwitchRestoresPeersAndReportsCatchAll`, and `TestRetryHoldsDiscardOnlyOnDivergedBypass`.
4. **Phase: Functional Test & Doc/RFC Sync**
   - Add `test/ipsec/ipsec-refused-commit-restores-spd.ci`, update `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` (adding the 2026-12-31 live `0106`/`0109` priority-coexistence measurement row to `## Facts`, plus "SPD dispositions" and "Policy ownership"), `docs/architecture/ike/ipsec-7-ikev2-engine.md`, `docs/guide/ipsec.md`, and `standards/rfc/short/rfc4301.md`, and run `./le doc check`.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1..AC-6 all tested and passing |
| Bypass-before-discard ordering | Every rollback switching from `discard` back to `bypass` restores `bypass` BEFORE removing rejected operator bypasses |
| VPP coexistence purity | Operator wildcards and wildcard `PROTECT` entries never delete `PolicyRoleCatchAll` on install or fallback `RemovePolicyParams` |
| Compile-tag isolation | `go test -tags '!ze_vpp'` and `go test -tags '!ze_ike'` compile cleanly |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Engine rollback, `applyRestore`, and Option 7A tests | `./le test unit pkg path ./internal/component/ike/engine` |
| VPP Option 1C unit and real VPP integration tests | `./le test unit pkg path ./internal/component/ike/dataplane`, `vpp_real_cleartext_integration_test.go` on Rex Claude |
| Functional `.ci` and doc/RFC sync | `test/ipsec/ipsec-refused-commit-restores-spd.ci`, `./le doc check`, `./le rfc check` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| No rejected bypass left active on refused commit | `undoSPDInstall` removes all candidate-only rules before committing `s.installedSPD` unchanged |
| No transient lockout during rollback | Running `bypass` catch-all restored ahead of operator undo; running `discard` restored after |
| Doctor fidelity on undo failures | Every failed undo step reported in `ipsec-spd-install` with exact selector, direction, priority, and cause |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Real VPP refuses duplicate selector with distinct priority | Verify VPP patch `0109` active in test container (`ipsec_input.c` / `ipsec_spd_policy.c`) |
| Reload rollback drops pre-existing `s.spdRefused` findings | Check state snapshotting order in `applyConfigLocked` |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Known Limitations
- Under settled Option 8B, a successful `vpn ipsec backend` switch tears down the outgoing backend before initializing the incoming backend, leaving a transient cutover window documented in `standards/rfc/short/rfc4301.md`.
- Commits accepted by IKE that a separate subsystem subsequently rejects rely on coordinator `rollback`, not reload undo.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4301 Sections 5, 5.2 (`RFC4301-5-1`, `RFC4301-5.2-1`, `RFC4301-5.2-9`) | Refused reloads preserve running `unmatched discard`/`bypass` and operator rules atomically; failed backend switches restore peers and arm catch-all retry; VPP `PolicyRoleCatchAll` survives wildcard rules and `PROTECT` SAs | `unmatched bypass`; Option 7A narrowed `DISCARD` hold on bypass undo failure; Option 8B transient cold switch cutover | `TestRefusedCommitPutsTheOperatorEntriesBack`, `TestVPPWildcardOperatorAndProtectCoexistWithFinal` | `TestRetryHoldsDiscardOnlyOnDivergedBypass`, `TestFailedBackendSwitchRestoresPeersAndReportsCatchAll` |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-6 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread
- [ ] Feature code integrated (`internal/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-ipsec-refused-commit-restores-the-spd.md` only, in the same `./le commit create` script (commit A preserves the spec in history)
