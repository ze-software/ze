# Spec: single-owner-reload-reconcile-4-web-form-atomic-save

| Field | Value |
|-------|-------|
| Status | design |
| Scope | web |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | A web configuration form save applies fields one by one with no rollback, so when the third field is refused the first two remain applied in both the user's working tree and durable session change file. |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-07 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent umbrella: `plan/release/fixes/spec-single-owner-reload-reconcile.md` (Family S3, part 2 of 3).

## Task

**Root cause.** `(*EditorManager).ApplyFormEdits` (`internal/component/web/editor.go`) holds the per-user mutex across all fields of a form save, but loops over each field calling `us.editor.SetValue` or `us.editor.DeleteValue` directly. Each call mutates `cli.Editor`'s in-memory candidate (`e.tree`, `e.meta`) and writes through to the durable per-user change file (`writeThroughSet` / `writeThroughDelete` in `internal/component/cli/editor_draft.go`). On the first refused field, `ApplyFormEdits` returns that field and its error while leaving every earlier field applied in memory and persisted on disk.

**Goal.** Add an atomic batch-edit method `ApplyFieldEdits` to `contract.Editor` (`internal/component/cli/contract`) and implement it on `cli.Editor` by running the batch through the all-or-nothing staging the editor's `load` already uses (`Editor.load`, `loadStaged`, `loadStage` in `internal/component/cli/editor_load.go`): snapshot the candidate, hold the write-through lock once, route every edit's change-file read and write through the stage, write the change file once, and restore the snapshot on any refusal. `EditorManager.ApplyFormEdits` delegates the whole form save to that one call after skipping untouched secrets and absent deletes, so a refusal on any field leaves both the in-memory candidate and the durable change file byte-for-byte unchanged.

**Second defect, same mechanism.** When a change-file write returns an error after the storage layer already renamed the new file into place (the directory sync after the rename failed, `installBytesChecked` in `internal/component/config/storage/tree.go`), every editor write path today treats the write as not done: the in-memory candidate keeps (or is restored to) the old state while the file readers see holds the new one. The next session resume reads the file and shows edits the user was told had failed. This spec makes every editor change-file write answer from what the file holds after a failed write, so the in-memory candidate always matches the file (`ai/META-DECISIONS.md`, "Every Ze file writer publishes a named regular file by atomic rename ... and for what readers see when a write fails").

**Why it matters for shipping.** Operators editing a multi-field web form expect a rejected save to leave their candidate untouched rather than silently persisting a half-applied subset of the form, and a save reported as failed must never reappear later.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, boundaries
  → Constraint: `ConfigProvider` and the config editor are the single authority for config edits; the batch goes through `cli.Editor`, never a web-side tree surgery.
- [ ] `ai/doors/api-surfaces.md` - web UI adapter boundaries, `EditorManager`
  → Constraint: web config edits go through the config editor, not through commands; the web adapter keeps no validation of its own beyond what it already has (`judgeValue`).
- [ ] `ai/doors/commands-cli.md` - `cli.Editor`, `cli/contract` leaf boundary
  → Constraint: "One surface fixed, the other not": the atomic path lives in `cli.Editor`, shared by every surface that edits a candidate, and `cli/contract` stays a leaf.
- [ ] `ai/doors/hub-engine.md` - `cmd/ze/hub` wiring
  → Constraint: `cmd/ze/hub` `editorAdapter` (built only under `ze_web`) wraps `*cli.Editor` to satisfy `contract.Editor`; a new contract method is forwarded there, with no logic of its own.
- [ ] `docs/architecture/web-interface.md` - `## Per-User Editor` (edited in this same work)
  → Decision: each session has an isolated working tree and serialized access; the page gains the atomic save guarantee.
- [ ] `docs/architecture/storage-backends.md` - `## Facts` (file and directory durability barriers)
  → Constraint: a write can be visible before it is durable, and a failed directory sync after a rename leaves the new name visible with durability uncertain; the editor must answer from what readers see.

## Current Behavior (MANDATORY)

Verified at the producers on 2026-11-26, and again at HEAD (ba94733247) on 2026-12-07.

**Source files read:**
- [ ] `internal/component/web/editor.go` - `ApplyFormEdits` holds `us.mu` across the loop, refuses a non-`*config.Tree` or nil tree, skips a cleared field whose leaf the tree does not hold, skips an untouched secret (`untouchedSecret`), calls `judgeValue` then `us.editor.SetValue`, or `us.editor.DeleteValue`, per field, and returns on the first error with earlier fields still applied; its own comment says "The fields before it stay applied, because the editor holds no rollback."
  → Constraint: the order fields apply in is the order `parseConfigFormFields` sorts them, by path.
- [ ] `internal/component/cli/contract/contract.go` - `Editor` interface exposes only single-field `SetValue` and `DeleteValue` and holds no batch method.
- [ ] `internal/component/cli/editor_commands.go` - `SetValue` calls `setValue` (`refuseUnknownSetting`, leaf-list member routing, `normalizeLeafValue`, `decodeSecretValue`, then `writeThroughSet` in a session or a direct tree edit outside one) and frames an ancestor-key refusal with `FramedKeyRefusal`. `DeleteValue` calls `writeThroughDelete` in a session and deletes the leaf from `e.tree` outside one.
- [ ] `internal/component/cli/editor_draft.go` - `writeThroughSet` takes `e.draftLock()`, proves the path on `e.probeTree()`, opens the change file (`openChangeFile`), edits the change tree and metadata, writes the change file (`writeChangeFile`), and only then updates `e.tree` and `e.meta`. `writeChangeFile` returns any `guard.WriteFile` error without looking at what the file now holds. `openChangeFile`, `writeChangeFile` and `readCommittedTree` each answer from `e.loadStage` when a load is staged.
- [ ] `internal/component/cli/editor_load.go` - `Editor.load` is the editor's existing all-or-nothing batch: it clones `e.tree` and `e.meta`, saves `dirty` and `draftSaved`, runs `loadStaged`, and on any error restores all four and wraps the error "load refused, candidate unchanged". `loadStaged` holds the real write guard once, installs a `loadStage` as `e.loadStage` (so `draftLock` answers the stage and every write-through step edits one parsed change file in memory), and calls `loadStage.flush`, the load's single disk write. `probeTree` answers `e.tree` itself while staged, because the snapshot restores it.
  → Constraint: `TestLoadRefusedMidwayLeavesCandidateUnchanged` and `TestLoadWriteFailureLeavesCandidateUnchanged` (`editor_load_test.go`, with the `failingChangeWriteStore` helper) already prove the staging for a load; the batch reuses it rather than building a second copy.
- [ ] `internal/component/web/recovery_blocked_editor.go` - `recoveryBlockedEditor` is a production `contract.Editor` that refuses every edit with its stored reason; it must refuse the batch the same way.
- [ ] `cmd/ze/hub/editor_adapter.go` - `editorAdapter` forwards each `contract.Editor` method to `*cli.Editor`.
- [ ] `internal/component/config/storage/store.go` - `guard.WriteFile` writes through `g.access.WriteFile`; on the live tree that is `treeEncoding.WriteFile`.
- [ ] `internal/component/config/storage/tree.go` - `treeEncoding.WriteFile` publishes through `installBytesChecked`: a private staging file opened `O_CREAT|O_EXCL|O_NOFOLLOW` with a random `.ze-storage-` name in the tree's own folder, written, synced, closed, renamed into place with `renameat`, then the parent directory synced. A failure before the rename leaves the previous file intact; a failure of the parent sync after the rename returns an error while the new file is already the one readers see.

**Assumption A-1 verified at the code (2026-12-07):** on the live tree store, `writeChangeFile` publishes by atomic rename from a private staging file on the same filesystem, synced before the rename, with the parent directory synced after. It holds the `ai/META-DECISIONS.md` publication sequence. What it does not hold is the editor's answer when the error comes after the rename, which AC-5 fixes.

**Behavior to preserve:**
- `ApplyFormEdits` continues holding `us.mu` across the entire save so concurrent readers (`/config/diff`, commit) never observe a partial state (`TestConfigFormSaveIsOneEdit`, `internal/component/web/handler_config_test.go`).
- Untouched secret placeholders (`config.SecretDataPlaceholder` on `config.LeafHoldsSecret`) remain no-ops and never clobber stored secrets.
- Cleared fields whose leaf is not present in the working tree remain no-ops.
- The error text of a refused field (`FramedKeyRefusal` framing, `judgeValue` schema error text) is unchanged, and the returned `configFormField` is the refused field, so the web form highlights it.
- A load keeps its all-or-nothing behavior and its "load refused, candidate unchanged" wording.
- `internal/component/cli/contract` stays a true leaf with zero imports from `internal/component/*`.

**Behavior to change:**
- `contract.Editor` gains `ApplyFieldEdits`, taking a list of `FieldEdit` values and answering the index of the refused edit with its error, `-1` with no error on success, or `-1` with an error when the batch is refused as a whole (lock, storage write, an unavailable editor).
- `cli.Editor.ApplyFieldEdits` applies the edits in order through `SetValue` and `DeleteValue` inside the staging `load` uses, which is factored so `load` and the batch share one snapshot, stage, flush and restore helper.
- `EditorManager.ApplyFormEdits` skips untouched secrets and absent deletes against the tree as it stands before the save, runs `judgeValue` on every remaining set, then calls `us.editor.ApplyFieldEdits` once. The field it reports is the first one `judgeValue` refuses, else the edit the editor refuses: when two fields are bad, the one highlighted may differ from today's, and both are still refused fields.
- Every editor change-file write that returns an error reads the file back under the lock it still holds, and leaves the in-memory candidate matching what the file holds (AC-5).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| All-or-nothing load staging | `internal/component/cli/editor_load.go` `Editor.load`, `loadStaged`, `loadStage`, `probeTree` | Snapshots `e.tree`, `e.meta`, `dirty`, `draftSaved`; holds one guard; routes every write-through step's change-file read and write to one in-memory copy; writes once; restores the snapshot on any error | Extends: the snapshot, stage, flush and restore become one helper that `load` and `ApplyFieldEdits` both call, so the batch needs no clone or check of its own |
| Per-user web form save serialization | `internal/component/web/editor.go` `EditorManager.ApplyFormEdits`, `judgeValue`, `untouchedSecret` | Serializes a user's form save under `us.mu`, skips untouched secrets and absent deletes, then calls `SetValue`/`DeleteValue` one by one | Replaces the field-by-field loop with one `us.editor.ApplyFieldEdits` call |
| Write-through draft protocol | `internal/component/cli/editor_draft.go` `draftLock`, `openChangeFile`, `writeChangeFile`, `writeThroughSet`, `writeThroughDelete` | Holds the storage lock, reads the sparse change file, edits one leaf, writes the file, updates `e.tree`/`e.meta` | Extends: unchanged per edit inside the batch (the stage answers its lock and file); `writeChangeFile`'s error path reads the file back (AC-5) |
| Editor contract interface | `internal/component/cli/contract/contract.go` `Editor` | Decouples `web` from `cli` with zero `internal/component/*` imports | Extends: adds the value type `FieldEdit` and the method `ApplyFieldEdits` |
| Editor contract implementers | `cmd/ze/hub/editor_adapter.go` `editorAdapter`; `internal/component/web/recovery_blocked_editor.go` `recoveryBlockedEditor` | Forward to `*cli.Editor`; refuse every edit with the recovery reason | Extends: the adapter forwards `ApplyFieldEdits`; the blocked editor refuses it with `-1` and its reason |
| Atomic file publication | `internal/component/config/storage/tree.go` `installBytesChecked` | Private staging file, sync, rename, parent sync | Does not change: the editor reads its answer back on error; the storage layer's sequence already holds the rule |

## Data Flow (MANDATORY)

### Entry Point
- Browser POST to the config form handler -> `(*EditorManager).ApplyFormEdits(username, edits)`.

### Transformation Path
1. `ApplyFormEdits` acquires `us.mu` and verifies `us.editor.Tree()` is a non-nil `*config.Tree`.
2. For each field in order, tracking its index: a delete whose path or leaf the tree does not hold is skipped; a set carrying the untouched secret placeholder is skipped; a set `judgeValue` refuses returns that field and the refusal at once, with nothing applied; every other field becomes one `contract.FieldEdit`.
3. An empty batch returns success with nothing written.
4. `ApplyFormEdits` calls `us.editor.ApplyFieldEdits(batch)`.
5. Inside `cli.Editor.ApplyFieldEdits`, through the helper shared with `load`:
   - snapshot `e.tree`, `e.meta`, `dirty`, `draftSaved`;
   - in a session, take the write guard once and install the stage, so every edit's `draftLock`, `openChangeFile`, `readCommittedTree` and `writeChangeFile` answer from one parsed change file in memory;
   - apply each edit through `SetValue` or `DeleteValue`, the same calls a single-field edit makes, so the refusals and their framing are the same;
   - on the first refused edit at index i: drop the stage without writing, restore the snapshot, answer i and the refusal unchanged;
   - when every edit applied: flush the stage once. On success answer `-1` and no error. On a flush error, apply AC-5.
6. On an error with index i, `ApplyFormEdits` maps i back to its `configFormField` and returns it with the error; on `-1` with an error, it returns an empty field and the error, as it does for a tree it cannot read.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `web` -> `cli` | Through leaf package `internal/component/cli/contract` (`FieldEdit`, `Editor.ApplyFieldEdits`) and `cmd/ze/hub` `editorAdapter` | Yes, zero new component imports |

### Changed-Wire Census

No network protocol wire format, RPC message, EventBus payload, YANG leaf, or persisted file format changes in this spec.

**Search evidence:** `FieldEdit` and `ApplyFieldEdits` are in-process Go types and methods between `internal/component/web`, `cmd/ze/hub` and `internal/component/cli`. The change file is still serialized by `config.SerializeChangeFile` and parsed by `config.ParseCandidateChangeFile`, both unchanged; it is written once per save instead of once per field. Known control: `TestLoadWriteFailureLeavesCandidateUnchanged` already exercises the single-write path.

### Integration Points
- `contract.Editor` gains `ApplyFieldEdits`; its three production implementers (`cli.Editor`, `editorAdapter`, `recoveryBlockedEditor`) and every test fake implementing it gain the method.
- `docs/architecture/web-interface.md` `## Per-User Editor` states the atomic form save, and `docs/guide/config-editor.md` states the read-back on a failed write (Implementation Steps, phase 5).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | Form saves stay inside `EditorManager` -> `contract.Editor` -> `cli.Editor` write-through |
| No unintended coupling | Yes | `cli/contract` remains a pure leaf |
| No duplicated functionality | Yes | The batch reuses the load's staging, `SetValue` and `DeleteValue`; no second validator, clone or writer |
| Zero-copy preserved where applicable | Yes | Interactive form save; one snapshot clone per save, as a load takes |
| Registration over hardcoding, outbound | Yes | Generic across every YANG leaf and form |
| Registration over hardcoding, inbound | Yes | No form or field names hardcoded |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis | If wrong | Validated by | Status |
|----|-----------|-------|----------|--------------|--------|
| A-1 | `writeChangeFile` publishes by atomic rename from a private, synced staging file on the same filesystem, so a write that fails before the rename leaves the previous change file intact | Read at HEAD on 2026-12-07: `guard.WriteFile` -> `treeEncoding.WriteFile` -> `installBytesChecked` (staging `O_EXCL` file in the tree folder, sync, `renameat`, parent sync) | AC-3's on-disk half would not hold | `TestEditorApplyFieldEditsRollbackOnFailure` injects a write failure and compares the file bytes | verified at the code |
| A-2 | A form names each leaf once, so deciding which cleared fields to skip against the tree before the save gives the same answer as deciding it field by field during the save | `parseConfigFormFields` builds one field per leaf; a leaf delete does not remove a sibling leaf | A delete that an earlier delete made absent would be refused instead of skipped | `TestFormSaveRefusedFieldLeavesTreeUnchanged` saves a form clearing two leaves of one container | unvalidated |
| A-3 | Every write-through step a `SetValue` or `DeleteValue` reaches takes its lock and change file through `draftLock` and `openChangeFile`, so the stage serves every one | `load` already applies leaf sets, leaf-list members and deletes through the stage; `errLoadStage` refuses a step that reaches the guard behind it | A step writing behind the stage fails the batch with `errLoadStage` rather than writing early | The batch tests mix a scalar set, a leaf-list set and a delete | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation |
|----|------|--------------|------------|
| R-1 | The batch refuses an edit `set` accepts, or the reverse | A form refusal differs from the CLI's for the same leaf | The batch calls `SetValue` and `DeleteValue` themselves; `TestFormSaveRefusedFieldLeavesTreeUnchanged` compares the batch refusal text with `SetValue`'s for the same edit |
| R-2 | A later edit reads state an earlier edit staged and behaves differently from sequential calls | AC-2's diff differs from applying the same edits one by one | Edits apply in order to the staged change file and the live tree, as sequential calls would; AC-2's test compares the batch result with sequential application |
| R-3 | Factoring `load` onto the shared helper changes a load | A load test goes red | `load` keeps its wrapping and calls the same helper; `TestLoadRefusedMidwayLeavesCandidateUnchanged` and `TestLoadWriteFailureLeavesCandidateUnchanged` stay unchanged and green |
| R-4 | The read-back after a failed write itself fails, so the editor cannot know which file readers see | The read-back returns an error | The candidate stays as it was before the write and the error names both failures and the fix: reopen the configuration session, which reads the change file back (AC-5) |
| R-5 | When two fields are bad, the highlighted field moves from the first in path order to the first `judgeValue` refuses | A user report that the wrong field is highlighted | Both are refused fields and the save applies nothing; the order is stated in `## Per-User Editor` |

## Wiring Test (MANDATORY -- NOT deferrable)
| Entry Point | -> | Feature Code | Test |
|-------------|----|--------------|------|
| `EditorManager.ApplyFormEdits` with 3 edits where edit 3 is refused by `cli.Editor` | -> | `cli.Editor.ApplyFieldEdits` through the shared staging helper | `TestFormSaveRefusedFieldLeavesTreeUnchanged` (`internal/component/web/handler_config_test.go`) |

## Acceptance Criteria
| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `EditorManager.ApplyFormEdits` receives 3 edits where the 3rd is refused by `judgeValue`, or by `cli.Editor` (an unknown setting, a secret that does not decode, a refused ancestor key) | Returns the 3rd `configFormField` and the same refusal text a single `SetValue` of that edit returns; the user's working tree and per-user change file are byte-for-byte what they were before the save | Uncommitted edits already in the working tree and change file before the refused save stay; nothing from the refused save survives |
| AC-2 | `EditorManager.ApplyFormEdits` receives valid edits mixing a scalar set, a leaf-list set, a delete of a present leaf, a cleared field whose leaf is absent and an untouched secret placeholder | Every non-skipped edit is applied, the change file is written once, `/config/diff` shows each applied edit, and the tree and change file equal those that applying the same edits one by one produces | The untouched secret keeps its stored value and the absent delete stays a no-op, so a form never clobbers a secret and a cleared empty field is idempotent |
| AC-3 | The change-file write fails before publication during a session-backed `ApplyFieldEdits` | Answers `-1` and the storage error naming the change file; `e.tree`, `e.meta`, `dirty` and `draftSaved` equal their pre-call values and the change file bytes are unchanged | The previously saved candidate stays, in memory and on disk; none of the batch survives |
| AC-4 | Concurrent readers call `Diff` or `snapshotTree` while `ApplyFormEdits` runs | Readers observe the complete before-state or the complete after-state, never a half-saved form | Other users' sessions read and edit concurrently, because serialization is per user (`us.mu`) |
| AC-5 | A change-file write returns an error after the new file was renamed into place (a single `SetValue`, a `DeleteValue`, a load flush, or an `ApplyFieldEdits` flush) | The editor reads the change file back under the lock it holds. Finding the new bytes, it keeps the edit applied in memory and returns an error saying the edit is saved but the disk did not confirm it is durable, with the storage error and the fix (check the disk the configuration store is on). Finding the old bytes, the candidate is unchanged and the error says nothing was saved. The in-memory candidate equals what the change file holds in both cases | When the read-back itself fails, the candidate stays as it was before the write and the error names both failures and says to reopen the configuration session, which reads the change file back |
| AC-6 | `ApplyFieldEdits` on a `recoveryBlockedEditor` | Answers `-1` and the recovery reason; nothing is applied | None: a retired editor owns no candidate |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestFormSaveRefusedFieldLeavesTreeUnchanged` | `internal/component/web/handler_config_test.go` | AC-1 on a real `cli.Editor` with storage, for a `judgeValue` refusal and an editor refusal; A-2 | |
| `TestFormSaveAppliesEveryFieldOnce` | `internal/component/web/handler_config_test.go` | AC-2 against sequential application | |
| `TestEditorApplyFieldEditsRollbackOnRefusal` | `internal/component/cli/editor_load_test.go` | AC-1 inside `cli.Editor`, standalone and session-backed, A-3 | |
| `TestEditorApplyFieldEditsRollbackOnFailure` | `internal/component/cli/editor_load_test.go` | AC-3, with `failingChangeWriteStore` | |
| `TestChangeFileWriteErrorAfterRenameKeepsCandidateMatchingFile` | `internal/component/cli/editor_draft_test.go` | AC-5 for `SetValue`, `DeleteValue`, a load and `ApplyFieldEdits`: a test store whose write publishes the bytes then errors, one that errors without publishing, and one whose read-back errors | |
| `TestRecoveryBlockedEditorRefusesFieldEdits` | `internal/component/web/recovery_blocked_editor_test.go` | AC-6 | |
| `TestConfigFormSaveIsOneEdit` (existing) | `internal/component/web/handler_config_test.go` | AC-4 | |
| `TestLoadRefusedMidwayLeavesCandidateUnchanged`, `TestLoadWriteFailureLeavesCandidateUnchanged` (existing) | `internal/component/cli/editor_load_test.go` | R-3: load unchanged on the shared helper | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| number of edits | `0..N` | `0` (answers `-1`, writes nothing), `1`, `N` | N/A | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `workbench-form-save` (existing `.wb`) | `test/web/workbench-form-save.wb` | End-to-end browser form save continues passing with the atomic save | |

### Interop Tests (Scope: web)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N/A | - | - | Web/CLI editor transaction only; no network protocol peer | |

## Subsystems changed

- `internal/component/cli/contract` - the `FieldEdit` value type and `Editor.ApplyFieldEdits`.
- `internal/component/cli` - `Editor.ApplyFieldEdits` on the staging helper factored out of `load`; the read-back after a failed change-file write (AC-5); the tests above.
- `internal/component/web` - `EditorManager.ApplyFormEdits` delegates to one batch call; `recoveryBlockedEditor` refuses the batch; test fakes implementing `contract.Editor`; the tests above.
- `cmd/ze/hub` - `editorAdapter` forwards `ApplyFieldEdits`.

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** - add `FieldEdit` and `ApplyFieldEdits` to `contract.Editor`, forward it in `editorAdapter`, refuse it in `recoveryBlockedEditor`, update the test fakes, and add the failing tests above.
2. **Phase: Shared staging** - factor `Editor.load`'s snapshot, stage, flush and restore into one helper; `load` calls it with its own wrapping; `ApplyFieldEdits` calls it and answers the index of the refused edit.
3. **Phase: Read-back on a failed write** - the change-file write path (the stage's flush and `writeChangeFile`) reads the file back on error and the callers keep the in-memory candidate matching it (AC-5).
4. **Phase: `EditorManager.ApplyFormEdits`** - skip, judge, then delegate the batch; map the index back to its field; replace the "editor holds no rollback" comment.
5. **Phase: Docs** - `docs/architecture/web-interface.md` `## Per-User Editor` states the atomic save and which field is reported. `docs/guide/config-editor.md` (the `// Design:` page of `editor_load.go`) says today, under "Structural operations appear in the diff", that "a refused position or failed write leaves the candidate unchanged": that sentence and any other on the page claiming a failed write changes nothing are corrected to the AC-5 behavior, a refusal still leaving the candidate unchanged.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| concurrent-session-corruption | 2026-10-17 | `ApplyFormEdits` refused field leaves earlier fields applied |

## Work Not Done

Sibling children of `plan/release/fixes/spec-single-owner-reload-reconcile.md`:
- `plan/release/fixes/spec-single-owner-reload-reconcile-1-tx-conformance.md` (reload-wide pre-autoload verification and registered conformance suite)
- `plan/release/fixes/spec-single-owner-reload-reconcile-2-iface-reconcile.md` (iface owed-apply guard, VPP learned-address proof, carrier resync epoch, DHCPv6 `IFLA_CARRIER_CHANGES`)
- `plan/post-release/features/spec-single-owner-reload-reconcile-3-firewall-nft-ownership.md` (nftables `NFTA_TABLE_USERDATA` ownership marker and restart reclaim)
- `plan/post-release/features/spec-single-owner-reload-reconcile-5-isis-identity-purge.md` (IS-IS old-SystemID LSP purge on `SystemID` change)

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "**Config is YANG-modeled, and `ConfigProvider` is its single authority** for the editor, the web UI, subsystems and plugins." | agrees | `ApplyFieldEdits` applies every edit through `cli.Editor`'s own `SetValue` and `DeleteValue`, so the editor stays the single authority. |
| `ai/doors/commands-cli.md` | Traps | the door covering `internal/component/cli` | "One surface fixed, the other not." | agrees | The atomic batch and the read-back live in `cli.Editor`, shared by every surface, rather than as undo logic in `web`. |
| `ai/doors/api-surfaces.md` | Where it sits | the door covering `internal/component/web` | "Config edits from the web editor (`internal/component/web` `EditorManager`) and from the REST and gRPC config sessions go through the config editor, not through commands." | agrees | `EditorManager.ApplyFormEdits` goes only through `contract.Editor`, extended with `ApplyFieldEdits`. |
| `docs/architecture/web-interface.md` | Per-User Editor | the `// Design:` page of `web/editor.go`; a page this spec modifies | "Each session has an isolated working tree, change tracking, and serialized access via per-user mutex." | agrees | The serialization stays; the section gains the atomic save guarantee. |
| `docs/architecture/storage-backends.md` | Facts | the durability fact the read-back rests on | "A file write can become visible before it is durable. A failed sync leaves durability uncertain, and a rename needs a successful sync of the containing directory for the new name to survive a crash." | agrees | AC-5 answers from what the file holds after a failed write, because a rename can be visible before its directory sync succeeds. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures" | agrees | The commit-time data-plane refusal is untouched; a form save edits the candidate, and its commit still runs the same verdict. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a" | agrees | The data-plane mismatch verdict is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a" | agrees | The VPP firewall verifier is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane" | agrees | Data-plane selector values are untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively" | agrees | BGP next-hop policy is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Egress export chains configure next-hop rewriting" | agrees | BGP next-hop policy is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are" | agrees | BGP export chain compilation is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop" | agrees | BGP export chain folding is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | BGP explicit next-hop support is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to" | agrees | BGP originated-route next-hop handling is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts" | agrees | The implied-filter seam is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of" | agrees | No startup refusal is added; a form save acts on a running editor session's candidate. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that" | agrees | Start-time mismatch handling is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above" | agrees | Boot classification is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value" | agrees | The management plane at boot is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`)" | agrees | The BGP reactor's peer list is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an" | agrees | BGP peer failure reporting is untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every" | agrees | Commit behavior is untouched; the change ends before commit. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address`" | agrees | A leaf-list member edited through a form goes through the same `SetValue` leaf-list handling as `set`, so a batch applies member edits exactly as single calls do. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through" | agrees | MPLS ingress handling is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of" | agrees | The YANG cache is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in" | agrees | The YANG cache build is untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor" | agrees | Editor key handling is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "it keeps the line intact and places an inline" | agrees | The implied-filter display is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a" | agrees | No bus participant or message registration is added. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `send > to` list written" | agrees | Bus destinations are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `receive > from` list limits" | agrees | Bus `receive > from` semantics are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list" | agrees | Bus allow-lists are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the participant" | agrees | The commit refusal of a conflicting bus filter still runs at commit, after any form save. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between" | agrees | Bus arbitration is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default" | agrees | The bus defaults display is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | gNMI listeners are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal" | agrees | The bus `rib` block is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path" | agrees | No command or pipe is added; a form save is an editor call, not a command. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer" | agrees | Pipe operations are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is enabled, reserve" | agrees | The graceful-restart marker is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "In `\| text` and `\| table` output" | agrees | Output layout is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "BGP peer `capabilities` and `statistics` views" | agrees | BGP pipe operations are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "Interface admin state (`up`/`down`), MTU" | agrees | No command is added; interface changes stay configuration edits. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message" | agrees | No engine operation or plugin identity is added. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops" | agrees | Event delivery is untouched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an" | agrees | Plugin boot is untouched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "Narrow exception to the 2026-11-23 bus-filter" | agrees | Plugin grants are untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge" | agrees | Printer forms are untouched; the change file keeps its full block form. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into" | agrees | Printer forms are untouched; the change file keeps its full block form. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is" | agrees | Editor validation hints are untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares" | agrees | The batch runs `SetValue` and `DeleteValue` themselves, so a form save cannot create a deactivated entry beside an active one with the same key. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved" | agrees | Configuration restore is untouched; the per-user change file is written by its existing writer, once per save. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore, stage" | agrees | Live restore staging is untouched. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside" | agrees | The graceful-restart marker is untouched. |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "A reload that changes the certificate" | agrees | Managed listener certificates are untouched. |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Allow first provisioning and later edits" | agrees | The fleet device editor is untouched; this change is the daemon's own web editor. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "The proposed alarm defaults apply together" | agrees | Fleet alarms are untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Resource high at reconnect" | agrees | Fleet alarms are untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "When a critical alarm becomes visible again" | agrees | Fleet toasts are untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "For Force complete on a staged rollout" | agrees | Rollouts are untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-11-25 | "Add the device Alarms tab" | agrees | Fleet pages are untouched. |
| `docs/architecture/fleet-interface.md` | Design decisions | decision of 2026-12-07 | "Do not build the fleet interface in ze by default" | agrees | `editorAdapter` stays under `ze_web` and links nothing of `fleetui`. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command that parses" | agrees | Offline validation is untouched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The looking glass may serve plain HTTP" | agrees | Looking-glass transport is untouched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-23 | "The web and looking glass use the shared" | agrees | Listener certificate selection is untouched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-26 | "A certificate that cannot be presented never" | agrees | Listener startup is untouched. |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | decision of 2026-11-30 | "In `open` mode the RFC 8522 API" | agrees | The RFC 8522 API transport rule is untouched. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking" | agrees | Looking-glass authentication is untouched. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie (matching" | agrees | Login and session cookies are untouched. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the" | agrees | Looking-glass API authentication is untouched. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile" | agrees | Looking-glass RBAC is untouched. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "A browser that presents no credential" | agrees | Login redirects are untouched; the form save runs behind an already-authenticated session. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and the" | agrees | Authentication mode names are untouched. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public" | agrees | Looking-glass transport rules are untouched. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the" | agrees | The RFC 8522 API transport rule is untouched. |

## Design presentation

### What changes
- `contract.Editor` adds `FieldEdit` and `ApplyFieldEdits`.
- `cli.Editor.ApplyFieldEdits` runs the batch through the staging a load already uses: one lock, one change-file write, and the candidate restored on any refusal.
- `EditorManager.ApplyFormEdits` hands its whole save to that one call.
- Any editor change-file write that errors reads the file back, so the in-memory candidate always matches the file.

### Before and after
- **Before:** a form saving `description`, `hold-time` and an unknown `local-as` value applies the first two, writes them to the change file, and shows an error on `local-as`. `show | compare` lists two changes the user believes were refused.
- **After:** the same save shows the error on `local-as`, and `show | compare` lists nothing from the form.
- **Before:** a set whose change-file write fails after the rename (directory sync error) reports the set failed; reopening the session shows the value set.
- **After:** the set reports that the edit is saved but the disk did not confirm it is durable, with the storage error and the fix (check the disk holding the configuration store), and the value is shown at once, as the file holds it.

### Alternatives set aside
- **Per-field undo inside `EditorManager.ApplyFormEdits`:** rejected because each `SetValue`/`DeleteValue` writes through, so reverse calls from `web` would leave stale metadata entries, mis-restore leaf-list member operations, and could tear on a failed undo write.
- **A new clone-and-swap batch with per-edit checks refactored out of `SetValue` and `DeleteValue`:** rejected because `load` already holds a proven all-or-nothing stage; a second one is a copy that drifts (R-1).
- **Validating only in `web` before looping `SetValue`:** rejected because `cli.Editor` refuses things `judgeValue` cannot see (`refuseUnknownSetting`, `decodeSecretValue`, ancestor keys, storage errors).

### Documents departed from
None.

### Choices for Thomas
none

## Review Gate

- [ ] `/ze-review` passed on diff
- [ ] `/ze-review-spec` confirmed all acceptance criteria and subsystems

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Producer evidence re-read for every row
- [ ] No code snippets

### Goal Gates (MUST pass)
- [ ] AC-1 to AC-6 each proven by a named test
- [ ] Wiring Test table complete
- [ ] Targeted tests pass in the main checkout: `./le test unit pkg path ./internal/component/cli/`, `./le test unit pkg path ./internal/component/web/`, and `./le test functional web`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Functional `.wb` test passing

### Closure
- [ ] Owned journal row marked `fixed:` with commit and test evidence

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 |
| Checked at | ba94733247 |
| Verdict | CURRENT |
| Evidence | `internal/component/web/editor.go` `ApplyFormEdits` still applies field by field, and its comment says the earlier fields stay applied because the editor holds no rollback |
| Evidence | `internal/component/cli/contract/contract.go` `Editor` still has no batch method, and no `FieldEdit` type exists |

The defect still occurs at HEAD and the design fits `main`. The 2026-12-07 re-check replaced the earlier clone-and-swap design with the existing load staging, corrected the in-memory state names (`e.tree`, `e.meta`), added the two production `contract.Editor` implementers, and added AC-5 for the failed-write read-back.
