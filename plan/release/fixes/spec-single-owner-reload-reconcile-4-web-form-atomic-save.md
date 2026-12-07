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

**Root cause.** `(*EditorManager).ApplyFormEdits` (`internal/component/web/editor.go`) holds the per-user mutex across all fields of a form save, but loops over each field calling `us.editor.SetValue` or `us.editor.DeleteValue` directly. Each call mutates `cli.Editor`'s working tree and writes through to the durable per-user change file (`writeThroughSet` / `writeThroughDelete` in `internal/component/cli/editor_draft.go`). On the first refused field, `ApplyFormEdits` returns that field and its error while leaving every earlier field applied in memory and persisted on disk.

**Goal.** Add an atomic batch-edit method `ApplyFieldEdits(edits []contract.FieldEdit) (int, error)` to `contract.Editor` (`internal/component/cli/contract/contract.go`) and implement it on `cli.Editor` (`internal/component/cli/`). All edits validate and apply against cloned working-tree and sparse-change-file copies under a single draft lock; only when every edit succeeds does `cli.Editor` write the updated change file once and swap the new working tree into place. `EditorManager.ApplyFormEdits` delegates the whole form save to `us.editor.ApplyFieldEdits` after pre-filtering untouched secrets and absent deletes, so a refusal on any field leaves both the working tree and durable session change file byte-for-byte unchanged.

**Why it matters for shipping.** Operators editing a multi-field web form expect a rejected save to leave their candidate untouched rather than silently persisting a half-applied subset of the form.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, boundaries
  → Constraint: `ConfigProvider` and the config editor are the single authority for config edits; the batch goes through `cli.Editor`, never a web-side tree surgery.
- [ ] `ai/doors/api-surfaces.md` - web UI adapter boundaries, `EditorManager`
  → Constraint: web config edits go through the config editor, not through commands; the web adapter keeps no validation of its own beyond what it already has (`judgeValue`).
- [ ] `ai/doors/commands-cli.md` - `cli.Editor`, `cli/contract` leaf boundary
  → Constraint: "One surface fixed, the other not": the atomic path lives in `cli.Editor`, shared by every surface that edits a candidate, and `cli/contract` stays a leaf.
- [ ] `ai/doors/le-tooling.md` - unit test conventions
  → Constraint: the browser proof runs through `./le test functional web` (`.wb`).
- [ ] `docs/architecture/web-interface.md` - `## Per-User Editor` (edited in this same work)
  → Decision: each session has an isolated working tree and serialized access; the page gains the atomic save guarantee.

## Current Behavior (MANDATORY)

Verified at the producers on 2026-11-26, and again at HEAD on 2026-12-07.

**Source files read:**
- [ ] `internal/component/web/editor.go` - `ApplyFormEdits` holds `us.mu` across the loop, calls `judgeValue`, then `us.editor.SetValue` / `us.editor.DeleteValue` per field, returning on the first error with earlier fields still applied; its own comment says "The fields before it stay applied, because the editor holds no rollback."
- [ ] `internal/component/cli/contract/contract.go` - `Editor` interface exposes only single-field `SetValue` and `DeleteValue` and holds no batch/atomic edit method.
- [ ] `internal/component/cli/editor_commands.go` - `SetValue` and `DeleteValue` validate (`refuseUnknownSetting`), normalize, decode `$9$` secrets, frame ancestor-key refusals (`FramedKeyRefusal`), and call `writeThroughSet` / `writeThroughDelete` when a session is attached.
- [ ] `internal/component/cli/editor_draft.go` - `writeThroughSet` acquires `e.draftLock()`, validates the path on a probe tree, opens the sparse change file (`openChangeFile`), applies one leaf to `changeTree` and `changeMeta`, writes the change file (`writeChangeFile`), and updates `e.workingTree`.

**Behavior to preserve:**
- `ApplyFormEdits` continues holding `us.mu` across the entire save so concurrent readers (`/config/diff`, commit) never observe a partial state (`TestConfigFormSaveIsOneEdit`).
- Untouched secret placeholders (`config.SecretDataPlaceholder` on `config.LeafHoldsSecret`) remain no-ops and never clobber stored secrets.
- Cleared fields whose leaf is not present in the working tree remain no-ops.
- Exact error framing (`FramedKeyRefusal`, `judgeValue` schema error text) and the returned failing `configFormField` stay unchanged so the web form highlights the exact offending field.
- `internal/component/cli/contract` stays a true leaf with zero imports from `internal/component/*`.

**Behavior to change:**
- `contract.Editor` gains `ApplyFieldEdits(edits []FieldEdit) (int, error)` (returning the failing index and error, or `-1, nil` on success).
- `cli.Editor.ApplyFieldEdits` validates and applies all edits to a cloned working tree (and, when a session is attached, to the in-memory `changeTree` / `changeMeta` / `changeOps` under a single `e.draftLock()`), writing the change file once and swapping `e.workingTree` only when every edit succeeds.
- `EditorManager.ApplyFormEdits` pre-validates every non-skipped edit with `judgeValue`, builds the `[]contract.FieldEdit` slice preserving field indices, and calls `us.editor.ApplyFieldEdits`. On any refusal, zero fields are applied in memory or persisted to storage.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Per-user web form save serialization | `internal/component/web/editor.go` `EditorManager.ApplyFormEdits`, `judgeValue`, `untouchedSecret` | Serializes a user's form save under `us.mu`, skips untouched secrets and absent deletes, then calls `SetValue`/`DeleteValue` one by one | Replaces the field-by-field loop with a single `us.editor.ApplyFieldEdits` call so refusal leaves the tree and change file unchanged |
| Write-through draft protocol | `internal/component/cli/editor_draft.go` `draftLock`, `openChangeFile`, `writeChangeFile`, `writeThroughSet` | Holds storage lock, reads sparse change file (`changeTree`, `changeMeta`, `changeOps`), mutates one leaf, writes change file, updates `e.workingTree` | Extends: `ApplyFieldEdits` acquires `draftLock` once, opens the sparse change file once, stages every edit onto clones of `changeTree`/`changeMeta`/`changeOps` and `e.workingTree`, and writes/swaps only if every edit succeeds |
| Editor contract interface | `internal/component/cli/contract/contract.go` `Editor` | Decouples `web` from `cli` with zero `internal/component/*` imports | Extends: adds value struct `FieldEdit` (`Path []string`, `Leaf string`, `Value string`, `Delete bool`) and `ApplyFieldEdits([]FieldEdit) (int, error)` |
| Working tree clone | `internal/component/config/tree.go` `(*Tree).Clone` | Deep-clones a `*config.Tree` (already used by `EditorManager.snapshotTree` and `viewTree`) | Extends: used by `cli.Editor.ApplyFieldEdits` to stage all edits on a throwaway clone before swapping into `e.workingTree` |

## Data Flow (MANDATORY)

### Entry Point
- Browser POST to config form handler -> `(*EditorManager).ApplyFormEdits(username, edits)`.

### Transformation Path
1. `ApplyFormEdits` acquires `us.mu` and verifies `us.editor.Tree()` is a non-nil `*config.Tree`.
2. For each field in `edits` (tracking original index):
   - A delete is skipped if its path or leaf is absent in the tree; otherwise it is appended as a delete `contract.FieldEdit`.
   - A set is skipped if it is an untouched secret placeholder; otherwise `m.judgeValue` runs and a refusal returns that field immediately (zero mutations have occurred); otherwise it is appended as a set `contract.FieldEdit`.
3. If the effective edit list is empty, `ApplyFormEdits` returns success.
4. `ApplyFormEdits` calls `us.editor.ApplyFieldEdits(batch)`, which answers the failing index and error.
5. Inside `cli.Editor.ApplyFieldEdits`:
   - Clone `e.workingTree` into a staged tree.
   - If a session is attached: acquire `e.draftLock()` once and open `changeTree`, `changeMeta`, `changeOps` and the committed tree.
   - Apply each `FieldEdit` in order to the staged tree (and to the change tree, metadata and operations when session-backed), running the exact same schema, secret and leaf-list checks as `SetValue` and `DeleteValue` (including `FramedKeyRefusal`).
   - On the first error at index `i`: release `draftLock` without calling `writeChangeFile` and without assigning `e.workingTree`, returning `i` and the error.
   - When all edits succeed: if session-backed, call `e.writeChangeFile` once (returning its error without swapping `e.workingTree` if the write fails); then swap the staged tree into `e.workingTree`, mark the editor dirty, and return `-1` with no error.
6. On an error, `ApplyFormEdits` maps the failing index back to the original `configFormField` and returns it with the error.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `web` -> `cli` | Through leaf package `internal/component/cli/contract` (`FieldEdit`, `Editor.ApplyFieldEdits`) | Yes, zero new component imports |

### Changed-Wire Census

No network protocol wire format, RPC message, EventBus payload, YANG leaf, or persisted file format changes in this spec.

**Search evidence:** `contract.FieldEdit` and `Editor.ApplyFieldEdits` are in-process Go types/methods between `internal/component/web` and `internal/component/cli`; the sparse change file format written by `writeChangeFile` is unchanged.

### Integration Points
- `internal/component/cli/contract/contract.go`: `FieldEdit` struct and `Editor.ApplyFieldEdits` method.
- `internal/component/cli/editor_commands.go` & `editor_draft.go`: `(*Editor).ApplyFieldEdits` implementation.
- `internal/component/web/editor.go`: `(*EditorManager).ApplyFormEdits` delegates to `ApplyFieldEdits` (plus update test fakes implementing `contract.Editor`).
- `docs/architecture/web-interface.md`: update `## Per-User Editor` to document atomic form-save rollback semantics.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers | Yes | Form saves stay inside `EditorManager` -> `contract.Editor` -> `cli.Editor` write-through draft protocol |
| No unintended coupling | Yes | `cli/contract` remains a pure leaf with zero `internal/component/*` imports |
| No duplicated functionality | Yes | Reuses `Tree.Clone()`, `openChangeFile`/`writeChangeFile`, and `SetValue`/`DeleteValue` validation helpers |
| Zero-copy preserved where applicable | Yes | Interactive browser form save path only |
| Registration over hardcoding, outbound | Yes | Generic across every YANG leaf and form |
| Registration over hardcoding, inbound | Yes | No form or field names hardcoded |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis | If wrong | Validated by | Status |
|----|-----------|-------|----------|--------------|--------|
| A-1 | `writeChangeFile` publishes by atomic rename, so a failed write leaves the previous change file intact on disk | `ai/META-DECISIONS.md` ("Every Ze file writer publishes a named regular file by atomic rename") | AC-3's on-disk half would not hold: a torn change file after a failed write | Read `writeChangeFile` and its storage writer at implementation; `TestEditorApplyFieldEditsRollbackOnFailure` injects a write failure and compares the file bytes | unvalidated |
| A-2 | The per-edit helpers behind `SetValue` and `DeleteValue` can run against a staged tree and staged change records without writing through | `writeThroughSet` already validates on a probe tree before touching the change file | The batch would need its own copy of the checks, which the design forbids | Phase 2 factors the per-edit work so both the single-field path and the batch call it | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation |
|----|------|--------------|------------|
| R-1 | The batch path and the single-field path drift, so a form refuses what `set` accepts or the reverse | A form refusal text differs from the CLI's for the same leaf | Both paths call one per-edit helper; `TestFormSaveRefusedFieldLeavesTreeUnchanged` compares the batch refusal with the `SetValue` refusal for the same edit |
| R-2 | A later edit in the batch reads state an earlier edit staged (a leaf-list member added twice, a rename) and behaves differently from sequential calls | AC-2 diff differs from applying the same edits one by one | Edits apply in order to the staged tree and staged change records, exactly as sequential calls would; AC-2's test compares the batch result with sequential application |

## Wiring Test (MANDATORY -- NOT deferrable)
| Entry Point | -> | Feature Code | Test |
|-------------|----|--------------|------|
| `EditorManager.ApplyFormEdits` with 3 edits where edit 3 is refused by `cli.Editor` | -> | `cli.Editor.ApplyFieldEdits` clone-and-swap | `TestFormSaveRefusedFieldLeavesTreeUnchanged` (`internal/component/web/editor_test.go`) |

## Acceptance Criteria
| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `EditorManager.ApplyFormEdits` receives 3 edits where the 3rd field is refused by `judgeValue` OR by `cli.Editor` (e.g. invalid path, unknown setting, or secret decode error) | Returns the 3rd `configFormField` and its refusal error, and preserves the user's working tree and persisted per-user change file byte-for-byte identical to before the save (fields 1 and 2 are not applied) | Prior uncommitted edits already present in the user's working tree and sparse change file before the refused save remain preserved; zero fields from the refused form save survive |
| AC-2 | `EditorManager.ApplyFormEdits` receives 3 valid edits (mix of sets, deletes, and untouched secret placeholders) | All non-skipped edits apply atomically in one `writeChangeFile` write, untouched secrets keep their stored values unchanged, and `/config/diff` shows every applied edit | Untouched secret placeholders (`config.SecretDataPlaceholder`) and cleared fields whose leaf is absent from the working tree remain permitted as no-ops so stored secrets are never clobbered and absent deletes stay idempotent |
| AC-3 | `writeChangeFile` fails during a session-backed `ApplyFieldEdits` | `ApplyFieldEdits` returns the storage error and preserves `e.workingTree` identical to its pre-call state (in-memory view never diverges from durable intent) | The prior committed and previously saved draft state in `e.workingTree` remains intact; none of the failed batch's staged mutations survive in memory |
| AC-4 | Concurrent readers call `Diff` or `snapshotTree` while `ApplyFormEdits` runs | Readers observe either the complete before-state or the complete after-state under `us.mu`, never a half-saved form | Other users' independent `EditorManager` sessions remain permitted to read and edit concurrently because serialization is scoped per user mutex (`us.mu`) |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestFormSaveRefusedFieldLeavesTreeUnchanged` | `internal/component/web/editor_test.go` | AC-1, AC-2 (exercises both `judgeValue` refusal and `cli.Editor` refusal on a real `cli.Editor` with storage) | |
| `TestEditorApplyFieldEditsRollbackOnFailure` | `internal/component/cli/editor_draft_test.go` | AC-1, AC-2, AC-3 (both standalone and session-backed write-through editors, verifying working tree and sparse change file bytes stay unchanged on refusal or write failure) | |
| `TestConfigFormSaveIsOneEdit` (existing) | `internal/component/web/editor_test.go` | AC-4 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `len(edits)` | `0..N` | `0` (no-op, returns `-1, nil`), `1`, `N` | N/A | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `workbench-form-save` (existing `.wb`) | `test/web/workbench-form-save.wb` | End-to-end browser form save continues passing with atomic save | |

### Interop Tests (Scope: web)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N/A | - | - | Web/CLI editor transaction only; no network protocol peer | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add `FieldEdit` and `ApplyFieldEdits` to `contract.Editor`, update test mocks implementing `contract.Editor`, and add failing `TestFormSaveRefusedFieldLeavesTreeUnchanged` and `TestEditorApplyFieldEditsRollbackOnFailure`.
2. **Phase: Atomic `cli.Editor.ApplyFieldEdits`** -- implement staged clone-and-swap apply in `internal/component/cli/editor_commands.go` and `editor_draft.go` (single `draftLock`, single `writeChangeFile`, swap `e.workingTree` only on full success), with the per-edit checks factored so `SetValue`, `DeleteValue` and the batch share them.
3. **Phase: `EditorManager.ApplyFormEdits`** -- delegate the save batch to `us.editor.ApplyFieldEdits`, preserving field-index error mapping and secret/absent-delete skipping.
4. **Phase: Docs** -- update `docs/architecture/web-interface.md` (`## Per-User Editor`) to state that `ApplyFormEdits` applies atomically and leaves the working tree and change file unchanged on refusal, and remove the "editor holds no rollback" comment on `ApplyFormEdits`.

## Files to Modify
- `internal/component/cli/contract/contract.go`
- `internal/component/cli/editor_commands.go`
- `internal/component/cli/editor_draft.go`
- `internal/component/cli/editor_draft_test.go`
- `internal/component/web/editor.go`
- `internal/component/web/editor_test.go`
- Test stubs implementing `contract.Editor` (found by compile in `internal/component/web/` and `internal/component/ssh/`)
- `docs/architecture/web-interface.md`

## Files to Create
- None.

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
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "**Config is YANG-modeled, and `ConfigProvider` is its single authority** for the editor, the web UI, subsystems and plugins." | agrees | `ApplyFieldEdits` validates every edit against the YANG schema on a cloned working tree inside `cli.Editor`, preserving `ConfigProvider` and `cli.Editor` as the single editor authority. |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | anchored to `contract.go`, `editor_draft.go` | "Metadata entry paths and structural-operation parents use `EditTokens`, not space-joined strings." | agrees | `ApplyFieldEdits` stages every field edit through the same `EditTokens` and change-file helpers under one `draftLock`. |
| `ai/doors/commands-cli.md` | Traps | the door covering `internal/component/cli/contract/contract.go`, `editor_commands.go`, `editor_draft.go`, `editor_draft_test.go` | "One surface fixed, the other not." | agrees | Putting atomic batch staging on `cli.Editor` (`ApplyFieldEdits`) keeps all validation and write-through persistence logic in one shared editor producer rather than duplicating undo logic in `web`. |
| `docs/architecture/config/yang-config-design.md` | 1. Key Principle | the `// Design:` page of `editor_commands.go`, `editor_draft.go`; anchored to both | "YANG defines format. Extensions declare behavior. Implementation executes behavior." | agrees | `ApplyFieldEdits` preserves every YANG schema validation and extension check executed by `SetValue` / `DeleteValue` while making multi-field application all-or-nothing. |
| `docs/architecture/web-interface.md` | Per-User Editor | anchored to `editor_draft.go`; the `// Design:` page of `web/editor.go`; a page this spec modifies | "Each session has an isolated working tree, change tracking, and serialized access via per-user mutex. Operations: `SetValue`, `DeleteValue`, `ApplyFormEdits`, `Commit`, `Discard`, `Diff`, `ChangeCount`, `ReadTree`." | agrees | `ApplyFormEdits` delegates to `cli.Editor.ApplyFieldEdits` so a refused field never leaves earlier fields in the working tree or sparse change file, and this section is updated to document the atomic guarantee. |
| `ai/doors/api-surfaces.md` | Where it sits | the door covering `internal/component/web/editor.go`, `editor_test.go` | "Config edits from the web editor (`internal/component/web` `EditorManager`) and from the REST and gRPC config sessions go through the config editor, not through commands." | agrees | `EditorManager.ApplyFormEdits` continues to go exclusively through `contract.Editor` (`cli.Editor`), extending it with `ApplyFieldEdits`. |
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
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address`" | agrees | A leaf-list member edited through a form goes through the same `cli.Editor` leaf-list handling as `set`, so a batch applies member edits exactly as single `SetValue` calls do. |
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
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge" | agrees | Printer forms are untouched; the sparse change file keeps its full block form. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into" | agrees | Printer forms are untouched; the sparse change file keeps its full block form. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is" | agrees | Editor validation hints are untouched. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares" | agrees | `ApplyFieldEdits` runs the same per-edit refusals as `SetValue` and `DeleteValue`, so a form save cannot create a deactivated entry beside an active one with the same key. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved" | agrees | Configuration restore is untouched; the per-user change file is written by its existing writer, once per save. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore, stage" | agrees | Live restore staging is untouched. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside" | agrees | The graceful-restart marker is untouched. |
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
- `contract.Editor` adds `FieldEdit` and `ApplyFieldEdits([]FieldEdit) (int, error)`.
- `cli.Editor.ApplyFieldEdits` stages all edits onto a cloned working tree and (when session-backed) sparse change file under one `draftLock`, writing once and swapping `e.workingTree` only when every edit succeeds.
- `EditorManager.ApplyFormEdits` delegates its validated field batch to `us.editor.ApplyFieldEdits`, so any refused field leaves both the in-memory working tree and durable change file unchanged.

### Before and after
- **Before:** Submitting a web form whose 3rd field failed validation inside `cli.Editor` left fields 1 and 2 applied in the user's working tree and written to the change file.
- **After:** If any field in the form save is refused (or if persisting the change file fails), neither the working tree nor the per-user change file changes.

### Alternatives set aside
- **Per-field undo inside `EditorManager.ApplyFormEdits`:** Rejected because `cli.Editor` writes through to the sparse change file on every `SetValue`/`DeleteValue`, so trying to undo from `web` via reverse `SetValue`/`DeleteValue` calls would leave stale metadata entries, fail to restore leaf-list member operations accurately, and risk leaving a torn change file if an undo write failed.
- **Validating only in `web` before looping `SetValue`:** Rejected because `cli.Editor` performs additional checks (`refuseUnknownSetting`, `decodeSecretValue`, `walkOrCreateIn`, storage write errors) that `judgeValue` does not cover.

### Documents departed from
None.

### Choices for Thomas
none

## Review Gate

- [ ] `/ze-review` passed on diff
- [ ] `/ze-review-spec` confirmed all acceptance criteria and files

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Producer evidence re-read for every row
- [ ] No code snippets

### Goal Gates (MUST pass)
- [ ] AC-1 to AC-4 each proven by a named test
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
| Checked at | ab1b1789a4 |
| Verdict | CURRENT |
| Evidence | `internal/component/web/editor.go` `ApplyFormEdits` still applies field by field, and its comment says the earlier fields stay applied because the editor holds no rollback |
| Evidence | `internal/component/cli/contract/contract.go` `Editor` still has no batch method, and no `FieldEdit` type exists |

The defect still occurs at HEAD and the design fits `main`.
