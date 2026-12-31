# Spec: ipsec-refused-commit-restores-the-spd

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | ipsec |
| Release reason | IPsec ships Experimental in the first release, so what a refused `vpn ipsec` commit leaves behind is post-release work. |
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
| Forward projections, and the recorded answer (`spdForward`) | Any refusal after step 4 | Nothing is wrong between them: the record and the dataplane agree. The design states whether the undo takes this move back or keeps it |
| Operator entries, `installedSPD` and `spdRefused` | A refusal at step 6 | The next accepted commit, because `installedSPD` names the rejected entries |
| Node-wide final entries already rewritten to the candidate's disposition | A refusal at step 6 after the first entry | The next accepted commit. The timed retry of the source spec also rewrites them to the running disposition, but only on Linux, while the node-wide refusal is recorded and the retry is not held |

An interface refusal does not change the operator entries on a reload. Step 3 returns before step 5, and the second interface pass, after step 6, finds every entry already held. The earlier AC-10 named "an interface's final entry" as a second case. That case does not exist.

The source spec fixed two defects of the interface refusal record, because its retry depends on them.

### Findings that broke the earlier design

1. **VPP deletes the final entry when an operator entry has the same selector.**
   - `supersededSPDEntries` (`internal/component/ike/dataplane/vpp_policy.go`) selects every other template-free entry at the selector just written, whatever its role, and the install deletes them. On a removal, `recordedEntry` looks for the exact entry first, then takes any template-free entry at the selector.
   - XFRM keeps the final entry aside with `yieldFinal` and puts it back with `reinstateFinal` (`policy_final.go`). VPP has no such record.
   - No check refuses an operator entry for having the selector of the final entry. `verifySPDOrder` compares operator entries with each other and with the configured peers. `verifyICMPOverlap` refuses a wildcard bypass only beside some peers, for another reason.
   - So with "old forms last", an accepted commit that deletes such an entry deletes the final entry written just before, and reports nothing. A refused commit that adds one leaves neither: the add deleted the final entry, and the undo removes the add.
   - Two possible fixes, neither decided. The reconcile counts the selectors of the final entries as kept, and the undo writes the running final entry back. Or VPP gets the yield record that XFRM has.
2. **The undo must restore the running final entries too.** On a reload, `installUnmatchedEntries` stops at its first refusal and leaves the entries it already wrote. It takes back only the namespace's forward default. Example: `unmatched bypass` runs, and a commit sets `discard` and adds a bypass for SSH. The IPv4 IN entry goes in as DISCARD, and OUT is refused. An undo of the operator entries alone removes the SSH bypass, keeps the inbound DISCARD, and so cuts SSH.
3. **The undo must pin the right forward answer.** `moveSPDForwardAnswer` may have recorded a new answer in the same commit. `undoSPDInstall` derives the old forms from the dataplane it is handed. So a later caller must pin that dataplane to the answer recorded last (`spdForward`), as the reconcile does. If the undo also takes back step 4, it does that after the operator entries.
4. **On a reload, the interface entries go in before the operator entries.** An interface refusal therefore returns before the operator entries change, as stated above. The interface entries that went in still have to be undone.

### What VPP does today with an operator wildcard entry

An operator entry with protocol any and `0.0.0.0/0` or `::/0` on both sides has the selector of the final entry of that family. Its `direction` decides whether it meets the IN entry, the OUT entry or both.

| Case | Result at that selector |
|------|-------------------------|
| Start | The final entry goes in first. The operator entry then deletes it, and stands alone |
| A later `vpn ipsec` commit that leaves the operator entry unchanged | The reconcile skips the operator entry. The final entry goes in and deletes it. `installedSPD` still names it, and nothing reports it. Under `discard`, the traffic of an operator bypass is then cut |
| A commit that adds the operator entry | It goes in, then the final entry deletes it. The commit is reported as applied, and the entry is not in force |
| A commit that removes the operator entry | The reconcile removes what stands there, then the final entry goes in. For a moment there is neither. If the final entry is refused, there is neither afterward, and no finding |
| A commit that adds the operator entry and is refused at another operator entry | `undoSPDInstall` removes it, and the apply returns before the final entry is written. There is neither, and no finding |
| An address event installs a final entry that the start could not. No timed retry runs on VPP, for this reason | The final entry deletes the operator entry that the start installed |

By the same code, a final entry written again deletes the PROTECT entries of a peer that negotiated the wildcard. A PROTECT entry of such a peer deletes the final entry, with no record to put it back. In addition, `forgetSPDEntry` (`vpp_policy.go`) calls `forgetDesiredPolicyLocked` (`vpp_restored.go`, landed in `7ccb495c5c`), so any superseded or fallback-deleted final entry or operator wildcard is also dropped from `b.desiredPolicies` and lost across a VPP restart replay.

### Live VPP verification (2026-12-31)

Confirmed live on patched VPP v26.06 (`ze-vpp-deployment:latest`, Docker unprivileged container on `Rex Claude`) against `HEAD` (`986a9291df`) via `vppBackend` over GoVPP `/run/vpp/api.sock` and `packet-generator` traces:

1. **All 6 cases of the operator wildcard table plus selector-fallback and wildcard peer PROTECT verified on `vppBackend`:**
   - **Start** (`finalDiscardIn` then `opWildcardBypassIn`): VPP held only `opWildcardBypassIn` (`priority -1000`); `finalDiscardIn` was deleted and `desiredPolicies` shrank to `1`.
   - **Later commit leaving operator wildcard unchanged**: re-asserting `finalDiscardIn` deleted `opWildcardBypassIn` from VPP (`priority -2147483648` only; `desiredPolicies=1`).
   - **Commit adding operator wildcard**: installing `opWildcardBypassIn` then asserting `finalDiscardIn` deleted `opWildcardBypassIn` (`priority -2147483648` only; `desiredPolicies=1`).
   - **Commit removing operator wildcard (including `recordedEntry` fallback):** removing `opWildcardBypassIn` left 0 wildcard entries in VPP until `assertUnmatched`; more severely, calling `RemovePolicyParams(opWildcardBypassIn)` when only `finalDiscardIn` stood in VPP (after cases 2 or 3) returned `nil` and **deleted `finalDiscardIn`** (`entries=[] desiredPolicies=0`) because `recordedEntry` falls back to any template-free entry matching the selector via `vppSameSPDSelector`.
   - **Refused commit undo (`final -> opWildcard -> undo RemovePolicyParams`):** installing `opWildcardBypassIn` deleted `finalDiscardIn`, and removing `opWildcardBypassIn` in undo left `entries=[] desiredPolicies=0`.
   - **Address event asserting final entry over start's operator wildcard:** asserting `finalDiscardIn` deleted `opWildcardBypassIn` (`priority -2147483648` only; `desiredPolicies=1`).
   - **Wildcard peer `PROTECT` (IN and OUT) vs final `DISCARD` (IN and OUT):** installing IN and OUT wildcard `PROTECT` entries (`priority -2000`) deleted BOTH IN and OUT `finalDiscard` from VPP and `desiredPolicies`; subsequent `RemovePolicyParams` on both `PROTECT` entries left `entries=[] desiredPolicies=0` (neither final entry returned). Conversely, asserting IN and OUT `finalDiscard` while wildcard `PROTECT` was up deleted BOTH IN and OUT `PROTECT` entries (`desiredPolicies=2`).
2. **Native VPP v26.06 priority coexistence and packet trace (key architectural finding):**
   - Directly installing operator wildcard (`-1000`, BYPASS or DISCARD) and final (`-2147483648`, DISCARD or BYPASS) in the same VPP SPD confirmed VPP v26.06 natively keeps BOTH entries at the identical `0.0.0.0/0 -> 0.0.0.0/0` selector, evaluates descending priority (`-1000` before `-2147483648`), and preserves `-2147483648` intact when `-1000` is deleted. Thus VPP itself does NOT restrict an SPD to one entry per selector: the deletion comes solely from Ze's `supersededSPDEntries` and `recordedEntry` in `vpp_policy.go`.
   - Directly installing wildcard `PROTECT` (`priority -2000`, IN `sa=1` and OUT `sa=2` plus outbound `tunnel-encap-bypass`) alongside final `BYPASS` (`priority -2147483648`, IN and OUT) in SPD 3 (`pg3`): an inbound cleartext packet (`100.64.51.10 -> 100.64.47.1`) hit `policy 14` (`PROTECT -2000`), recorded `IPSec cleartext matched protect: 1` in `ipsec4-input-feature`, and was **dropped** in `null-node` without falling through to final `BYPASS` (`policy 15 -2147483648`). An outbound cleartext packet (`100.64.99.10 -> 100.64.47.2` routed out `pg3`) matched `policy 12` (`PROTECT -2000`), encrypted through `esp4-encrypt`, and exited `pg3` via `policy 16` (`tunnel-encap-bypass`). Patched VPP v26.06 (`0109-ipsec-inbound-bypass-discard-l4-match.patch`) enforces strict priority order across `PROTECT`, `BYPASS`, and `DISCARD` in both directions.

### The earlier design (refused, not decided)

Kept so that nothing is lost. Each part names the finding that breaks it.

1. The new forms of the operator entries go in, as today. The old forms stay.
2. The node-wide final entry follows, as today.
3. When it is in, the old forms come out, and `installedSPD` and `spdRefused` take the new configuration's values. Records change on success only. (Broken on VPP by finding 1.)
4. When a step after 1 refuses, `undoSPDInstall` takes back what step 1 wrote. It restores a form that was replaced in place, and removes a form the running configuration does not hold. (Not enough: findings 1, 2 and 3.)
5. An undo step the dataplane refuses is folded into `spdDiverged` with `recordSPDReconcile`, and `ze doctor` reports it under the existing `doctor-ipsec-spd-undo-incomplete`.

Its reasons, which the next design weighs again:

- `reconcileSPDPolicies` run backwards is not a usable undo. It is all or nothing, so one refused step would put the rejected entries back and record no divergence.
- The final entry was not moved ahead of the operator entries. That order would put a new DISCARD in force before the bypass entries the same commit adds, and cut their traffic.
- A commit that removes nothing until the last step that can refuse has passed has fewer entries to put back.

Its assumption A-4 was that the old and new forms can both be in the SPD while the final entry is asserted. Finding 1 shows it is wrong on VPP when a form has the selector of the final entry.

Its risk R-7 stands: an undo can itself be refused, so a rejected bypass can stay in force. It must then be reported with its selector, priority and cause.

### Failed backend switch

`teardownForBackendSwitchLocked` stops the peers, releases the SPD and clears every record. When the new backend then fails, `restoreBackendLocked` loads the previous one and applies the previous configuration as a reload.

- If that reload is refused at the final entry, nothing is recorded. The router has no complete set of final entries, no operator entry, no peer and no listener. Only the Error line says so, under `doctor-ipsec-spd-undo-incomplete`.
- If the previous backend does not load, there is no dataplane at all, and again only the Error line says so.
- **A record alone would do harm.** It would arm the 10 second retry, which would install the DISCARD with no operator bypass above it, and could cut the operator off.
- The restore needs an apply of its own. It installs what it can, as a start does, records what was refused, and also starts the peers.

### What the design owes (and proposed answers)

1. **One undo for the whole table of leftovers, with the running configuration as its target, and the order of its steps. The undo never leaves a DISCARD in force without the running bypass entries above it.**
   - *Proposed design:* Perform reload mutations inside a rollback-aware orchestrator in `applyConfigLocked` (`internal/component/ike/engine/apply.go`) that tracks every step applied and mutates `s.installedSPD`, `s.spdRefused`, `s.policyInterfaceRefused`, `s.policyInterfaceRefusalCode`, `s.unmatchedAction`, `s.unmatchedRefused`, and `s.discardInForce` only once all 6 steps succeed. On any refusal in steps 2 through 6, run a unified undo against `s.applied` (or empty when `firstApply`; see item 5) in this exact order:
     1. If step 6 (`assertUnmatched` / `installUnmatched`) partially turned a running `bypass` catch-all into `discard`, restore the running `bypass` final entries and namespace forward default FIRST so a partial candidate `discard` cannot cut running bypass traffic while operator rules are put back.
     2. Undo step 5 operator entries via `undoSPDInstall` (`spd_policy.go`), pinned to the prior `s.spdForward` answer (`s.spdForward.pin(dp)`), restoring every replaced running entry and removing every candidate-only entry.
     3. Restore step 4 (`s.moveSPDForwardAnswer` back to `s.spdForward` if changed) after step 5 undo completes (since `undoSPDInstall` needs the prior forward answer to match what was installed before step 4).
     4. Restore running `discard` final entries LAST (once running bypasses are back in place!), restoring any final entries step 6 partially replaced or deleted.
     5. Undo step 3 (`installXFRMInterfaceEntries`: prune candidate-only XFRM interface catch-alls and exemptions, restore `s.applied` interface entries and source guards).
     6. Undo step 2 (`applyApplicationOverride` back to `s.applied.ApplicationOverride`).
     7. Undo step 1 (`applyPolicyInterface` back to `s.applied.Interface`, preserving any pre-existing `s.policyInterfaceRefused` state).
2. **The choice between the two fixes of finding 1.**
   - *Proposed design options (see Choice 1 below):* Keeping only an engine-level keep-list is insufficient because it neither prevents VPP `PROTECT`/final collisions (item 9) nor unblocks VPP's 10 second timer (`spec-ipsec-vpp-final-entry-before-bind`). Two complete fixes exist:
     - **Option 1B (VPP yield record mirroring `policy_final.go`):** Port `yieldFinal` / `reinstateFinal` to `vppBackend` (`vpp_policy.go` and `vpp.go` `RemoveSA`), plus add-before-delete replacement on removal and preserving yielded finals across `desiredPolicies`. Keeps XFRM's 1-entry-per-selector `DisplacedFinalEntry` model in `ListPolicies`.
     - **Option 1C (Priority-and-role-scoped coexistence on VPP, now proven live by 2026-12-31 VPP verification):** Because patched VPP v26.06 (`0109`) natively supports multiple entries per selector sorted strictly by priority (`PROTECT -2000` > `BYPASS -2147483648` drops inbound cleartext and encrypts outbound cleartext), scope `supersededSPDEntries` and `recordedEntry`'s template-free fallback in `vpp_policy.go` by **priority and role** (so `PolicyRoleCatchAll` at `PriorityUnmatched` never supersedes or deletes `PolicyRoleOperator` or `PolicyRoleChildSA` entries and vice versa, and `RemovePolicyParams` on a missing operator wildcard returns `ErrNotSupported` instead of deleting the catch-all). Same-`(role, priority, selector)` entries still upsert cleanly. Zero remove/reinstate race window, zero `RemoveSA` changes needed, and `desiredPolicies` stays whole automatically.
3. **What is reported when an undo step is refused, for each kind of leftover.**
   - *Proposed design:* Surface every refused undo step under `doctor-ipsec-spd-undo-incomplete` (`Error` log plus structured `ze doctor` finding in `ipsec-spd-install`) alongside its selector, direction, priority, cause, and remediation command:
     - Operator entries: existing `spdDiverged` (`spdDivergenceNotRestored`, `spdDivergenceNotTakenBack`) plus `spd_left.go` ledger retention so shutdown keeps the catch-all below stranded rules.
     - Node-wide final entries: record failed undo in `finalUndoDiverged` (using `spdDivergence` with `PolicyRoleCatchAll`) under `doctor-ipsec-spd-undo-incomplete`, AND if the running `discard` entry could not be restored, set `s.discardInForce.Store(false)` and populate `s.unmatchedRefused` under `doctor-ipsec-spd-catch-all-missing` so `refuseImplicitDiscard` and doctor both reflect reality.
     - XFRM interface entries / source guards: record in `spdDiverged` / `spdLeftover` under `doctor-ipsec-spd-undo-incomplete` and record `interfaceCatchAllRefused` if an interface's final entry is missing.
     - VPP policy interface binding / application override guard: record in `s.undoDataplaneErrors` under `doctor-ipsec-spd-undo-incomplete`, and update `s.policyInterfaceRefused` if restoring the running WAN interface binding failed.
4. **The restore after a failed backend switch.**
   - *Proposed design:* Give `restoreBackendLocked` (`internal/component/ike/engine/apply.go`) a dedicated `applyRestore` path instead of `applyReload`: install the previous config's SPD, XFRM interface entries, catch-all, and operator entries with startup's install-all-and-report semantics (`installUnmatchedAtStart`, `installSPDPoliciesAtStart`), call `dataplane.AttachEventBus`, publish listeners and run `s.reconcile(plan)` immediately (`s.startupCfg = nil`) so peers come up even if the final entry is refused, and clear `backendRestoreFailed` only when restore succeeds. If `dataplane.Load(prevBackend)` itself fails, store `s.backendRestoreFailed` so `ipsec-spd-install` (`doctor-ipsec-spd-undo-incomplete`) reports the backend outage instead of relying on an Error log line alone.
5. **Whether a first apply can arrive as a reload outside a backend switch.**
   - *Confirmed YES.* Code inspection shows three non-switch paths reach `applyConfigLocked(cfg, applyReload)` with `s.spdApplied == false` (`firstApply == true`): (a) starting on VPP with an empty `vpn ipsec {}` block (`emptyPolicyInterface` skips `assertUnmatched` and leaves `s.spdApplied == false`), (b) running `teardownEmptyPolicyInterfaceCatchAll` after an empty `vpn ipsec {}` reload (resets `s.spdApplied = false`), then adding `vpn ipsec` config in a later reload, and (c) starting with no `vpn` root or a failed startup `OnConfigure` and then applying `vpn ipsec` by reload.
   - *Proposed design:* When `firstApply && phase == applyReload` fails after setting `s.spdApplied = true` or mutating `applyPolicyInterface` / `applyApplicationOverride` / `installUnmatched` / `installXFRMInterfaceEntries`, reset `s.spdApplied = false` and undo back to the empty state (`s.applied == nil`).
6. **A `departs` row for each page sentence the chosen order contradicts.**
   - `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `"SPD dispositions"` and `"Policy ownership"` (and `"VPP recovery on vpp/reconnected and vpp/adopted"` if catch-all / wildcard retention changes replay wording).
   - `docs/architecture/ike/ipsec-7-ikev2-engine.md`, `"The timer for a refused final SPD entry"` (once the retry hold in item 7 is narrowed or removed).
   - `docs/guide/ipsec.md`, `"When the entry is not there"` and `"When Ze holds the discard back"`.
7. **The end of the hold (`missingRunningEntry` in `internal/component/ike/engine/final_entry_retry.go`).**
   - *Proposed design (see Choice 2 below):* Even once refused-commit undo is implemented, a failed undo step (`spdDivergenceNotRestored` where the dataplane refused to restore a running bypass entry that a rejected commit overwrote) can still leave that running bypass absent while `unmatchedRefused != nil`. Therefore either:
     - **Option 7A (narrow the hold):** Replace `missingRunningEntry()`'s comparison of `s.applied.Policies` vs `s.installedSPD` with a check over `s.spdDiverged` for `spdDivergenceNotRestored` on a `BYPASS` entry (only holding `DISCARD` back when undo actually diverged by losing a running bypass), replacing `TestRetryHoldsTheDiscardWhileARunningEntryIsMissing` with tests proving clean undo lets retry proceed while diverged undo holds `DISCARD`.
     - **Option 7B (remove the hold entirely):** Delete `missingRunningEntry()` and `unmatchedHeldRefusal()` and remove `"When Ze holds the discard back"` from `docs/guide/ipsec.md`.
8. **The window of a backend switch that succeeds.**
   - `applyReloadWithBackendSwitch` (`internal/component/ike/engine/apply.go`) today stops peers, calls `releaseSPD` + `CloseBackend()` (`teardownForBackendSwitchLocked`) BEFORE `dataplane.Load(wantName)` and `applyConfigLocked(cfg, applyReload)`. Even though Linux XFRM and VPP inspect disjoint forwarding paths except across LCP host interfaces, any switch (`kernel <-> vpp` or `kernel -> noop`) tears down the active SPD before the incoming backend binds or installs its final entries.
   - *Proposed options (see Choice 3 below):*
     - **Option 8A (two-handle cutover):** Refactor `dataplane` so `Load` / `applyConfig` can initialize and install final + operator entries on the incoming backend instance BEFORE releasing and closing the outgoing backend (zero gap when `prev != want`, e.g. `kernel <-> vpp`).
     - **Option 8B (keep cold cutover, close failure window via item 4):** Keep single-slot `dataplane` teardown-then-load, close the persistent failed-switch gap via item 4, and document the sub-second switch cutover in `standards/rfc/short/rfc4301.md`.
9. **A final entry on VPP that a tunnel's wildcard PROTECT entry deleted, with no commit involved. It has to come back when the tunnel goes down.**
   - *Proposed design:* Solved automatically by the Finding 1 choice:
     - Under **Option 1C** (recommended), installing wildcard `PROTECT` never deletes `PolicyRoleCatchAll`, so the final entry (`-2147483648`) stays installed in VPP beneath `PROTECT` (`-2000`) and needs no reinstatement on `RemovePolicyParams` or `RemoveSA`.
     - Under **Option 1B**, extend `vpp_policy.go` and `vpp.go` `RemoveSA` with `yieldFinal` / `reinstateFinal` (upserting the yielded final entry add-before-delete when the wildcard `PROTECT` leaves) and keep the yielded final entry recorded in `desiredPolicies` across restart replay.

### Choices for Thomas

| # | Question | Options | Recommendation |
|---|---|---|---|
| 1 | How should Finding 1 and Item 9 keep final entries and overlapping operator wildcard / wildcard peer PROTECT entries apart on VPP? | **Option 1B:** Mirror XFRM's `yieldFinal` / `reinstateFinal` (`policy_final.go`) in `vppBackend` across `RemovePolicyParams` and `RemoveSA`, keeping 1 entry per selector in VPP. **Option 1C:** Scope `supersededSPDEntries` and `recordedEntry` by role/priority so `PolicyRoleCatchAll` (`-2147483648`) coexists natively in VPP alongside `PolicyRoleOperator` and `PolicyRoleChildSA` (`-2000`, proven live on VPP v26.06 with patch `0109`). | **Option 1C** (no `RemoveSA` reinstatement complexity, zero teardown gap, and proven on VPP v26.06; pick Option 1B only if XFRM-identical single-entry `DisplacedFinalEntry` readback on VPP is required). |
| 2 | What becomes of the timed-retry `DISCARD` hold (`missingRunningEntry` in `final_entry_retry.go`)? | **Option 7A:** Narrow it to hold `DISCARD` only when `s.spdDiverged` holds an unrestored running bypass (`spdDivergenceNotRestored`). **Option 7B:** Remove the hold and its docs section altogether. | **Option 7A** (preserves protection against cutting operator access in the rare undo-failure edge case while ending false holds from clean refused commits). |
| 3 | Should a successful `vpn ipsec backend` switch close its transient cutover window (`kernel <-> vpp`) or document it? | **Option 8A:** Refactor `dataplane` to bring up the target backend and its final entries before releasing the old backend's SPD. **Option 8B:** Keep cold teardown-then-load for a successful backend switch and record the cutover window in `standards/rfc/short/rfc4301.md`. | **Option 8B** if `vpn ipsec backend` switches stay rare maintenance edits, or **Option 8A** if zero-window RFC4301 closure across backend switches is required in release. |

Outside this spec: a commit that IKE accepted and another component then refused. For that case `rollback` applies the previous configuration again.

### Acceptance criteria

| AC | Was | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|----|-----|-------------------|-------------------|-----------------------------|
| AC-1 | AC-10 | A commit that adds, edits and removes operator entries is refused at the node-wide final entry, while the dataplane accepts the operator entries | The dataplane and `installedSPD` hold exactly the operator entries they held before the commit, a rejected bypass is not in force, and each `spdRefused` finding stays | An entry the dataplane refuses to restore or remove is recorded in `spdDiverged` and reported under `doctor-ipsec-spd-undo-incomplete` |
| AC-2 | new | The same commit also changes `unmatched`, and the dataplane accepts some of the final entries | Every final entry has the running disposition again. Traffic that passed before the commit passes after it | As AC-1, for a final entry |
| AC-3 | new | A commit is refused at a later step after it changed the guard, the binding or a bound XFRM interface | The guard, the binding, the interface entries, the source guards and their records are those of the running configuration | As AC-1, for each |
| AC-4 | new | On VPP, a commit adds, keeps or removes an operator wildcard entry, and is accepted or refused | The selector holds the operator entry when the configuration then running has one, and the final entry when it does not | None |
| AC-5 | new | A backend switch fails, and the previous backend refuses the final entry | What the dataplane accepts is in force, the operator bypass entries included, the peers run, and `ze doctor` reports the final entry | The refused final entry, until the retry installs it |

### Tests

- `TestRefusedCommitPutsTheOperatorEntriesBack` (AC-1), in `internal/component/ike/engine`: an added, an edited (same and new selector) and a removed entry.
- `TestRefusedCommitUndoFailureIsReported` (AC-1), same package: a refused restore and a refused removal, through `answerSPDInstall`.
- AC-2 to AC-5 need tests, which the design names. AC-4 needs real VPP evidence.
- The existing `TestUnmatchedDiscardRefusalLeavesThresholdAndSPDEntriesUnchanged` refuses every install, the operator entry included, so it cannot show this defect.

### What an operator sees

- Before: a commit that adds the bypass `pass-mgmt` is refused because the kernel refuses the final entry, and `pass-mgmt` passes its traffic in the clear.
- After: the commit is refused with the same text, and `pass-mgmt` is not in the kernel.

### Pages to change with the code

- `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`: the order of a reload in "SPD dispositions", and the yield record, which the policy ownership text describes for the kernel only.
- `docs/guide/ipsec.md`, "When the entry is not there": what a refused commit leaves.
- `standards/rfc/short/rfc4301.md`: the annotations of `RFC4301-5-1`, `RFC4301-5.2-1` and `RFC4301-5.2-9` name five paths with no final entry. This spec closes two: the change of `vpn ipsec backend`, and the VPP entry that deletes the catch-all.

Until `9a67a64046`, two sentences in the first two pages put the final entry before the operator entries, which was wrong for a reload:

- `ipsec-8-ikev2-child-xfrm.md`, "SPD dispositions": a refused discard install "fails a reload before the operator's entries, the cookie threshold or any peer change".
- `ipsec.md`, "When the entry is not there": "The catch-all is installed before the `policy` entries, the peers and the cookie threshold of the same configuration, so a refused apply leaves the previous entries and threshold in place."

That commit corrected both to what the code does now. This spec changes them again when it changes the behavior.

### Subsystems

`internal/component/ike/engine` (`apply.go`, `register.go`, `spd_policy.go`, `unmatched.go`, `unmatched_xfrm_interface.go`, `final_entry_retry.go`, `doctor_spd_install.go`) and `internal/component/ike/dataplane` (`vpp.go`, `vpp_policy.go`, `vpp_restored.go`, `policy_final.go`). Phase 5 VPP recovery work in `vpp_restored.go` landed in `7ccb495c5c`, and the dataplane files are committed and clean on `HEAD`.
