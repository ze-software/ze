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
| Updated | 2026-12-29 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

A `vpn ipsec` commit that is refused leaves the dataplane and Ze's records as they were before it. A backend switch that fails does not leave the router with no final entry and no finding.

This work was item 5 of `spec-ipsec-spd-final-discard-vpp-ospf-spd-i-gaps` (closed, called "the source spec" below), its AC-10, and two of its Known Limitations. The source spec landed the 10 second retry on Linux XFRM and its refusal records in `9a67a64046`; `docs/architecture/ike/ipsec-7-ikev2-engine.md`, "The timer for a refused final SPD entry", describes them. The design judge refused that design on 2026-12-29 (digest `7c13a152f054`), and it moved here. All facts below were read in the code on 2026-12-29. None was run.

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

By the same code, a final entry written again deletes the PROTECT entries of a peer that negotiated the wildcard. A PROTECT entry of such a peer deletes the final entry, with no record to put it back. XFRM handles both with the yield record, which is an argument for the second fix of finding 1. Confirm these cases on real VPP before the design relies on them.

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

### What the design owes

1. One undo for the whole table of leftovers, with the running configuration as its target, and the order of its steps. The undo never leaves a DISCARD in force without the running bypass entries above it.
2. The choice between the two fixes of finding 1.
3. What is reported when an undo step is refused, for each kind of leftover.
4. The restore after a failed backend switch.
5. Whether a first apply can arrive as a reload outside a backend switch. There the final entries go in first, so a refusal at a later step would leave them in force for a configuration that was refused.
6. A `departs` row for each page sentence the chosen order contradicts.
7. The end of the hold. The source spec's timed retry installs no DISCARD while a running operator entry is neither installed nor recorded as refused, because a refused commit can cause that state (its AC-13). Once a refused commit restores the entries, that state cannot arise from one, so this work removes the hold and its text. It also replaces the test `TestRetryHoldsTheDiscardWhileARunningEntryIsMissing`. First check that an undo step the dataplane refused cannot bring the state back.
8. The window of a backend switch that succeeds. `applyReloadWithBackendSwitch` releases the whole SPD of the old backend before the new one holds its final entry, so an unmatched packet can cross in between. The design closes that window, or states with evidence why the two backends cannot overlap.
9. A final entry on VPP that a tunnel's wildcard PROTECT entry deleted, with no commit involved. It has to come back when the tunnel goes down.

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

`internal/component/ike/engine` and `internal/component/ike/dataplane`. On 2026-12-29 another session holds uncommitted work in the VPP dataplane files, so the VPP part starts after that work lands.
