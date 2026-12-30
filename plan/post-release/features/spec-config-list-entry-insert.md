# Spec: config-list-entry-insert

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P3 |
| Subsystem | config-cli |
| Release reason | An absent capability, not incorrect behavior: today an operator reorders list entries by delete and re-add, which works and loses nothing. `plan/README.md` puts an additional capability in `post-release/features/`. The printers and the comparison rules it relies on are delivered (`docs/architecture/config/syntax.md`) |
| RFC gaps | - |
| Depends | spec-config-draft-replay-marker ("the marker spec" below; built, its closure is under way, documented in `docs/architecture/config/change-file-structural-ops.md`) landed first: Phases 2 and 3 of this spec needed its phases 2 to 4, Phase 4 its phase 5, Phase 6 its phase 6. Phase 1 (file mode) needed none of it |
| Phase | 5/5 (1: `aa92e746b6`, 2: `3d9fe7414d`, 3 and 4: `6b007a6b69`, 6: `3329509339` and `8affc69108`). Phase 5, the delta mode of the API sessions, is not built, by decision (C-3). The other phases keep their numbers |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-30 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Implement owner decision D-2 (Thomas, 2026-10-28): a Junos-style
`insert <list> <entry> before|after <entry>` that moves an existing list entry
next to another entry of the same list. It applies to every keyed list,
`ordered-by user` ones included (firewall chain terms have the same gap today), in
the SSH editor and on every other surface whose command language carries the editor
verbs. Thomas ordered the implementation on 2026-12-27: "yes, build the insert
command from its spec".

| Surface | Carries the editor's command language? | Owed here |
|---------|----------------------------------------|-----------|
| SSH editor, attached console, `ze config edit` (`internal/component/cli`) | Yes: `Model.dispatchCommandWords` | The list form of `cmdInsert`, its completion, its help, recording, replay and commit |
| Web CLI terminal and `POST /cli` (`internal/component/web`) | Yes: `executeTerminalEditorCommand` hands the typed line to `Editor.ExecuteConfigCommand`, which runs the same `Model.cmdInsert` | Nothing in web code for the move itself. A handler test and a browser test prove the list form there. The refusal of a user without the permission did change (AC-13) |
| REST, gRPC and gNMI config sessions (`internal/component/api` `ConfigSessionManager`, `internal/component/gnmi` `Set`) | No: `ConfigEditor` offers set, delete, diff and commit, and no rename, copy or insert | Nothing (C-3). The delta mode these sessions run in refuses a move at the `Editor` level, with an error (Transformation Path step 8) |
| MCP (`internal/component/mcp`) | No editor verb found | Not owed |
| Web editor forms (`handler_config_entry.go`, `fragment.go`) | No: forms and buttons | Not owed (Known Limitations) |
| Offline `ze config` (`internal/component/config/cli/main.go` `storageHandlers`) | Only `set`, `activate` and `deactivate`. `ze config rename` renames a stored configuration, not a list entry. There is no `insert`, `copy` or `delete` | Not owed (D-11) |

Grammar (`ai/rules/cli.md`, action before identifier, keyword before value): the
action `insert` first, then the path to the list, the entry being moved (its key
tokens), the keyword `before` or `after`, and the reference entry's key tokens.
For a leaf-list the existing form `insert <path> <member> first|last|before|after
[<ref>]` is unchanged; the schema node the path names decides which form applies.

Owner decision D-4 (Thomas, 2026-10-28) shapes what a move shows: on a list that is
not `ordered-by user` a move is no change in `show | compare`, diffs and prune, but
the committed file still records the new order; on an `ordered-by user` list a move
is a change.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/config/change-file-structural-ops.md` - structural ops in the per-user change file
  → Constraint: a move is one structural op line with the metadata prefix, never decomposed into leaf deletes and creates; a saved line is never rewritten, because the draft knows it by its text
  → Constraint: `PendingChange` exists in `config` and `cli/contract` with identical fields; a new kind is added to both or the cast loses it
  → Constraint: list position is restored after replay by `positionCreatedEntries`. In a list that holds a move this spec takes the session's positions from the order source instead (`### Documents departed from`); a list with no move keeps the page's rule
  → Constraint: the page says which lines take a mark in the `^` place, "every other line takes none". Its op table gains the `insert-entry` row, its mark table that line, and its position paragraph the case of a list that holds a move, in Phase 2
- [ ] `docs/architecture/config/change-file-structural-ops.md` - "The record of a saved draft", "A commit that did not finish", "How a change is taken out"
  → Decision: the draft is rebuilt from the committed configuration at every write: all operations, then all saved leaves, then the operations that waited. A saved operation is listed in it behind `# ze-held`, and none acts twice
  → Decision: a change that does not fit is left out of the draft, never guessed; it stays pending, a save gives a notice, and the commit asks
  → Constraint: questions are asked at commit and discard, never at save, through `contract.Conflict` and `RenderPendingChanges`. This spec adds rows to that table and no second way to ask
- [ ] `docs/architecture/config/syntax.md` - list order, printers, comparison
  → Decision: every printer writes entries in recorded order, and only an `ordered-by user` reorder is a change in a comparison
- [ ] `docs/architecture/config/yang-config-design.md` - editor sessions, delta sessions
  → Constraint: a session's changes are adopted whole with `resume session`; a recorded move is adopted with them
- [ ] `docs/architecture/web-interface.md` - the web terminal runs the CLI model's command producers
  → Decision: `insert` in the browser is the editor's `insert`; nothing is implemented twice
- [ ] `docs/architecture/api/architecture.md` - API sessions commit recorded changes onto the latest committed configuration
  → Constraint: an edit that records nothing is lost at an API commit, so an `Editor` mutator either records in delta mode or refuses. The move refuses (C-3)
  → Constraint: what another commit changed is never overwritten without a word. An editor shows it and asks; an API session is refused
- [ ] `docs/guide/config-editor.md` - the editor guide
  → Constraint: gains the list form, its conflicts and the D-4 note in the phase that delivers the command
- [ ] `docs/contributing/ze-go-style.md` - precondition for the implementing agent's first Go edit

**Key insights:**
- The Tree records entry order in `listOrder`; a move reorders that slice and changes no entry content. `MetaTree` holds no order.
- `Tree.RepositionListEntries` restores chosen keys to the positions another tree gives them. It is the replay step this spec reuses; it cannot place an entry before or after another by name, so one new Tree method does that.
- Moves are order-dependent: with a, b, c, the moves `a after b` then `b after c` give a, c, b, and running both again on that gives c, b, a. The marker spec's rebuild starts from the committed configuration each time, so every move runs exactly once and nothing here has to ask whether one is already in place.
- Running the moves in the ordinary replay is still not enough: `planCreations` runs a creation at the place of its later rename, so the ops do not run in the order they were typed. An order source, where they do, decides the places (Transformation Path step 5).
- A created entry and a moved entry of one list cannot take their places from two different trees. Committed a, b; the session creates y, moves it before a and copies it to x; another commit puts t first. Places from the candidate for x and from the order source for y give x, t, y, a, b, which nobody typed. In a list that holds a move, one source places both.
- The web terminal needs no code: D-7 is settled by the code.

## Current Behavior (MANDATORY)

This section describes the code before the marker spec's rebuild (its phases 3 and 4)
and before Phase 1 of this spec. What the marker spec replaces is not extended here:
`SaveDraft`'s replay on the saved draft, the repairs `discardSavedSessionPath` makes in
it, and the tolerant branch of `applyStructuralOps`.

**Source files read:** (re-audited 2026-12-27; symbols, not lines)
- [ ] `internal/component/config/tree.go`
  → Constraint: `AddListEntry` appends to `listOrder`; `RenameListEntry` keeps the position; `CopyListEntry` places the copy right after the source; `RemoveListEntry` drops the key; `RepositionListEntries` moves chosen keys after their nearest surviving unchosen predecessor in a source tree, and leaves every other key's relative order alone
  → Constraint: `InsertMultiValue` with `InsertFirst`, `InsertLast`, `InsertBefore`, `InsertAfter` is leaf-lists only
- [ ] `internal/component/config/tree_restore.go` - `RestoreListEntry` already calls `RepositionListEntries` to put one entry back where another tree has it
- [ ] `internal/component/config/meta.go` - `RenameListEntry` and `CopyListEntry` rebase subtrees; `SessionEntriesOrdered` takes the order from a Tree the caller passes
- [ ] `internal/component/config/list_key.go` - `WalkListEntryPath` and `ResolveListEntryTarget` read an entry address from the front of the words and report where it ends; an entry of a keyless list, or under one, is refused by name
- [ ] `internal/component/config/change_file.go` - 13 `StructuralOpType` values; `parseStructuralOp`, `formatStructuralLine`, `SourcePath`, `DestinationPath`, `targetPath`, `StructuralOp.PendingChange`, `PendingChange.ConflictPaths`, `PendingChange.Summary`
  → Constraint: `formatStructuralLine`, `PendingChange` and `ConflictPaths` panic on an unknown op or kind; `parseStructuralOp` answers "not an op" for an unknown token
- [ ] `internal/component/config/change_file_merge.go` - `CoalesceRenameOps`, `joinRename`, `namesEntryOf`, `namedPaths`
  → Constraint: two renames are joined only when neither is saved, no operation between them names either name, and the file holds no create-entry op. For a kind `namedPaths` does not list it answers the whole list, which would stop every join in that list
- [ ] `internal/component/config/change_base.go`, `internal/component/cli/editor_change_base.go` - `ChangeBase`, `takesBase`, `refuseOperationBase`; `openedText`, `deletionBase`, `changeBase`, `sessionMakes`
  → Constraint: `takesBase` answers no for an op it does not name. `changeBase` judges the entries around a path, never the entry at its end, so it gives an entry of a top-level list no mark. A move asks about the moved entry itself
- [ ] `internal/component/cli/editor_implicit_create.go` - `recordImplicitCreation` gives an entry that `set` made a creation record, after any delete of that key and before the first op that names it (`creationIndex`), marked as nobody's request. `withoutCommittedSources` ignores that record at a commit that finds the entry committed; `dropIdleSources` drops it when a discard leaves nothing that uses it
- [ ] `internal/component/cli/completer_insert.go` (Phase 1) - `completeInsertPath`
  → Constraint: with the operator's position inside an entry (`edit bgp peer mike`), it never reaches `insertEntryCompletions`, so Tab offers neither `before` nor `after`, nor an entry behind them, although `insert before zulu` names a move there
- [ ] `internal/component/cli/editor_commands.go` - `RenameListEntry`, `CopyListEntry` and `InsertLeafListValue` each split three ways: session write-through, delta recorder, plain tree
- [ ] `internal/component/cli/model_commands_edit.go` - `cmdInsert` reads the position from the end of the words and refuses a target that is no leaf-list (`errInsertFailedTargetIsNotA`); `listEntryMove` reads an address with `resolveListTarget` and expects `to` where the address ends
  → Constraint: `insert` for a list reads `before` or `after` where the entry address ends, as `listEntryMove` reads `to`, so a key spelled `before` stays exact
- [ ] `internal/component/cli/completer.go` - `cmdInsert` completes with `completeSetPath`, which knows no position keyword; `editor_help.go` says "Insert into a leaf-list at position"
- [ ] `internal/component/cli/editor_draft.go` - `writeThroughStructuralOp`, `SaveDraft`, `applyStructuralOps`, `applyStructuralOpsAroundEntries`, `applyReplayOpsAroundEntries`, `memberOpWaitsForEntries`, `applyMemberOp`, `applyStructuralOpsToMeta`, `pendingChangesConflict`, `isEntryMove`
  → Constraint: a replay orders its work as ops, leaf edits, held member ops, then `positionCreatedEntries`, and the ops stay in the change file until the commit
  → Constraint: an entry created by the leaf form of `set` (`set <list> <key> <leaf> <value>`) has no create-entry record until a rename or a copy names it; it exists only once the leaf edits are applied. The bare form (`set <list> <key>`) records one already
  → Constraint: in a strict run `applyToggleOp` and `applyMemberOp` fail on an absent target, and they wait for the leaf edits because `set` may create that target; creates, deletes, renames and copies run before the leaf edits
- [ ] `internal/component/cli/editor_create_entry.go` - `planCreations` rewrites a creation program under its final name and moves it to the rename's place; `positionCreatedEntries` then gives the created, copied and renamed destinations the positions the editor's candidate tree holds; `structuralOpConflicts` checks renames on a working copy; `rebaseCreationOperation` rewrites the key of a delete-entry and the parent path of every other op
- [ ] `internal/component/cli/editor_commit.go` - `commitSession` and `commitSessionCandidate` write whenever the session holds an entry or an op, and compare no trees first; `memberOpConflicts`, `memberOpStaleConflict`, `insertSummary`, `memberOpFix` report a stale member insert; `structuralOpUnderDiscard` drops an op when its source or destination path is under the discarded path; `reloadSessionView` rebuilds the view from the draft and the change file
- [ ] `internal/component/cli/editor_discard_saved.go` - `discardSavedSessionPath` restores leaf values in the draft and returns early when no leaf edit is affected, so it restores no list order
- [ ] `internal/component/cli/editor_pending_diff.go` - `unchangedPlainListReorders` hides a plain-list delete and re-create that changes nothing; `toggleBaselineActivation` refuses an op type it does not name
- [ ] `internal/component/cli/editor_leaflist.go` - `addedMembersAsInserts` turns members the session added by `set` into recorded inserts ahead of a positional insert: the precedent for recording what `set` created
- [ ] `internal/component/cli/editor_delta.go`, `editor_delta_record.go`, `editor_delta_conflicts.go` (commit b4417a4eca) - the third editor mode. `EnableDeltaTracking` is called only by `internal/component/api/config_session.go` `ConfigSessionManager`, for REST, gRPC and gNMI. `prepareDeltaCommit` re-reads the latest committed configuration and replays only `deltaMeta` entries and `deltaOps`, through `applyStructuralOpsAroundEntries`; with nothing recorded the commit is a no-op and the working tree is thrown away. `deltaStaleConflicts` reports what another commit changed
  → Constraint: no move reaches this mode through today's API surfaces, because `ConfigEditor` has no such method. The `Editor` method still needs a delta branch that refuses, or a future caller loses the move without a word (C-3)
- [ ] `internal/component/web/cli_editor.go`, `cli_terminal.go`, `editor.go` - `executeTerminalEditorCommand` sends `verbInsert` to `EditorManager.ConfigCommand` and `Editor.ExecuteConfigCommand`; `terminalAuthCommand` reads `cli.ConfigPermission`, the table the SSH editor reads, where `cmdInsert` maps to `config add`
- [ ] `internal/component/cli/contract/contract.go`, `internal/component/web/recovery_blocked_editor.go`, `cmd/ze/hub/editor_adapter.go` - the web editor interface. `insert` for leaf-lists reaches the editor through `ExecuteConfigCommand` and has no method there; `recoveryBlockedEditor.ExecuteConfigCommand` already refuses it with the recovery reason
- [ ] `internal/component/ike/engine/doctor_esp_form_fast_path.go` - `espFormOwnedTableAccept` prints editor lines that append `accept-esp`, and its comment waits for this spec to place it first
- [ ] `internal/plugins/policyroute/config.go` - sorts the rules of a policy route by the `order` leaf, then by name; their position in the configuration decides nothing until the `order` leaf is removed, in a direct fix after this spec lands (C-1)

**Behavior to preserve:**
- The leaf-list `insert` form, its change-file line and its conflicts.
- `rename` keeps the position, `copy` places the copy after the source.
- The committed file format, which holds no operation line, and the draft's format as the marker spec leaves it.
- D-4: a move on a list that is not `ordered-by user` prints no line in `show | compare`.
- `insert` needs the `config add` permission on every surface.

**Behavior to change:**
- `insert <list path> <entry> before|after <ref>` moves an existing entry, in the SSH editor and the web terminal, in plain and session mode. In delta mode the editor refuses the move (C-3).
- The per-user change file records the move as one `insert-entry` line; once saved, the shared draft lists it too, and every rebuild and commit applies it.
- The ESP form warning names the `insert` line that puts `accept-esp` first.

## Existing Mechanisms (MANDATORY)

Drawn from the Current Behavior reading above; each row names the mechanism the move reuses.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec |
|-----------|------------------------------------------|--------------------|-----------|
| List entry order in the Tree | `internal/component/config/tree.go` `listOrder`, `RenameListEntry`, `CopyListEntry` | Records entry order; nothing places an entry beside another by name | Extends: one method places an existing entry before or after another and changes no content |
| Position restore | `internal/component/config/tree.go` `RepositionListEntries`; `internal/component/cli/editor_create_entry.go` `positionCreatedEntries` | Gives chosen keys the positions a source tree holds, after replay | Extends: every replay places the moved entries with this same method; no second restore method is added. `positionCreatedEntries` leaves a list that holds a move to the order step, which places the created entries of that list too; every other list keeps its rule |
| The rebuild of the draft and the view | the marker spec, Transformation Path steps 4, 5 and 13: `applyStructuralOpsAroundEntries`, `creationReplayPlan`, `rebuildDraft`, and its one draft writer, `writeSavedDraft` | Builds the draft from the committed configuration: operations, saved leaves, operations that waited | Extends: the order step runs in it, once, for a save, a view, a resume, a discard and a commit alike. No path of its own |
| What a change was typed against | `internal/component/config/change_base.go` `ChangeBase`, `takesBase`, `refuseOperationBase`; `internal/component/cli/editor_change_base.go` `openedText`, `changeBase` | A digest or `^pending:<list>` in the `^` place of deletions, creations, inserted members and settings | Extends: the `insert-entry` line takes either form. No field for the place an entry stood at |
| The questions at commit | the marker spec, "What is asked, and when"; `contract.Conflict`, `commitConflictsText`, `RenderPendingChanges`; the reader of a committed text by its digest | Compares a deletion with the text it was typed against; refuses, lists the changes, names the way on | Extends: rows for a move, in the same shape (Transformation Path step 7) |
| When two renames become one | `internal/component/config/change_file_merge.go` `CoalesceRenameOps`, `namedPaths` | An operation between them that names either name keeps them two | Extends: `namedPaths` answers the moved entry and its reference |
| Entry address codec | `internal/component/config/list_key.go` `WalkListEntryPath`, `ResolveListEntryTarget` | Reads an entry address and where it ends, refuses keyless lists | Extends: the entry and the reference are read by it, with a refusal that says "moved" |
| The editor's `insert` verb | `internal/component/cli/model_commands_edit.go` `cmdInsert`, `listEntryMove`; `completer.go`; `editor_help.go` | Leaf-list form only | Extends: the same verb takes the list form when the path names a list entry; no new verb |
| Three-way editor mutators | `internal/component/cli/editor_commands.go` `RenameListEntry`, `CopyListEntry` | Session write-through, delta recorder, or plain tree | Extends: the move joins them, `Editor.InsertListEntry`. Its delta branch refuses in place of recording (C-3) |
| Change-file structural ops | `internal/component/config/change_file.go` `StructuralOpType`, `StructuralOp` | One line per rename, copy, member insert, toggle, creation or delete | Extends: one `insert-entry` line, one `insert` pending-change kind in `config` and `cli/contract` |
| Recording what `set` created | `internal/component/cli/editor_implicit_create.go` `recordImplicitCreation`, `creationIndex`, `withoutCommittedSources`, `dropIdleSources` | Gives the source of a rename or a copy a creation record when only `set` made it | Extends: a move calls it too, for every entry of the list that needs one. A move that names an entry counts as a use of its record |
| Stale member insert | `internal/component/cli/editor_commit.go` `memberOpStaleConflict`, `insertSummary` | Names the insert as typed, what is gone, and the fix | Extends: the same three parts for a list entry |
| Delta recording and replay | `internal/component/cli/editor_delta_record.go` `deltaRename`, `editor_delta.go` `prepareDeltaCommit`, `editor_delta_conflicts.go` `deltaStaleConflicts` | Records in memory, replays on the latest committed configuration | Declines: no API request moves an entry (C-3), so nothing is recorded, replayed or checked there. `insertNotRecorded` refuses the move |
| Web terminal | `internal/component/web/cli_editor.go` `executeTerminalEditorCommand` | Runs the CLI model's `insert` | Does not change: tests only. The permission check in front of it, `authorizeWebConfigMutation` (`handler_config.go`), now explains its refusal (AC-13) |
| ESP form fix lines | `internal/component/ike/engine/doctor_esp_form_fast_path.go` `espFormOwnedTableAccept` | Appends `accept-esp` last | Extends: adds the `insert` line |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "The settings of a draft and a committed config never contain one. A draft names the saved operations in its record, as comment lines" | agrees | A saved `insert-entry` line stands in the record of the draft, behind `# ze-held`, as every saved operation does. The marker spec changed the page for that, and this spec adds its line to the same rule. The committed file shows the move as line order alone |
| `docs/architecture/config/change-file-structural-ops.md` | Why not decompose into leaf edits | `// Design:` page of `change_file.go` | "A rename counts as exactly one pending change in the diff and count UI." | agrees | A move is one line and one pending change too, never a delete and a re-creation |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "A list that holds an `insert-entry` line is the exception. Its moved entries, and every entry that a creation or a copy makes in it, take their positions from the order source" | agrees | The page describes the order source since Phase 2, which changed it with the code. In a list with no move the rule stands as the marker spec left it: the saving session's from its candidate, the entries of others where they were |
| `docs/architecture/web-interface.md` | Per-User Editor | primary design doc of `internal/component/web` | "`insert` of an ordered leaf-list member and of a list entry before or after another" | agrees | The browser runs the CLI model's `insert`. Phase 6 added the list entry to this sentence |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "store the hash of the yang we pre-compiled" | agrees | No YANG module and no YANG cache code changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "A fresh download generates the built-in YANG cache on its first build." | agrees | No generated file is added; the op is hand-written Go |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "The interactive CLI and config editor follow shell key conventions" | agrees | `insert` is a typed line; no key binding changes, and a refused line stays editable as today |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "The client module MUST NOT define X's settings itself." | agrees | The command works on any list the schema holds and defines no setting |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | BFD leaves of a peer move with the peer entry whole; their module is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Standardize all BFD clients on the BGP form" | agrees | BFD client grammar is not read by list order code |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | A recorded move is a pending change like any other, so the offer lists it and `resume session` takes it over (AC-19) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "The adoption offer is by identity (account and origin)." | agrees | The `insert-entry` line carries the same user and source prefix, so it is selected by the same identity |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "the one typing the same changes needs; a user whose profile refuses it is offered nothing" | agrees | `resume session` keeps its `config set` gate; this spec adds no second gate for a session that holds a move |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | Moves are filtered by session key with the other ops, so no other user's move can be taken over |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "The config editor's session verbs are verb first" | agrees | `insert` is verb first too, and `discard session` drops a session's moves with its other changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "The allow and deny source lists of a service are checked by the service itself" | agrees | Access checks of a service socket are outside the editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | Source lists are leaf-lists, whose `insert` form keeps its behavior |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "is Ze's one named list of addresses and prefixes" | agrees | Moving an address group among its siblings changes neither its name nor its members |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | The verifier runs on the moved tree as on any commit and judges a rule by its content |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "may stand alone in any address list and means nobody" | agrees | No address list gains or loses a member by a move of its entry |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "is accepted and blocks nobody: writing" | agrees | A placeholder rule can be moved; whether it is accepted is decided as before |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "the group says nobody on purpose" | agrees | The meaning of a group holding `none` is not read here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "and the firewall keeps none of its own" | agrees | A moved firewall term keeps its group references; no set is declared or moved out of `policy` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "An address group names each source of its members by the form of its entries" | agrees | The leaves inside a group are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "A list may name a defined empty group alongside other members." | agrees | A leaf-list rule about members, not about the order of list entries |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "with `cidr`, `port-group` with `port`, `interface-group` with `interface`" | agrees | Group names and their leaves keep their spelling; `insert` reads list names from the schema |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Mixed-family groups with usable members remain valid." | agrees | Family checks look at a rule's members, which a move leaves alone |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "The longest matching prefix wins across service" | agrees | These lists are judged by prefix length, so no order the editor can write changes the answer |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Equal-length matches on both service lists deny access." | agrees | The tie is settled by a rule, not by position, so a move cannot change it |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "A management access change that would lock out the committing session requires a confirmed commit" | agrees | A moved firewall term can lock the operator out; the lockout check runs on the merged tree with the move in it, in every commit path |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | Startup pruning is not changed |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Investigate chained set lookups and XFRM marks" | agrees | The only IPsec line changed is the text of a doctor fix |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "An address group has at most one membership source" | agrees | A move adds no leaf to a group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "accepts HTTP and HTTPS without a scheme warning" | agrees | Fetching a group's members is outside the editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "modifier for the complement of membership" | agrees | The modifier stays with its group when the group moves |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Refuse inversion on an empty placeholder" | agrees | A content check of one group, run at commit as before |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "The 2026-12-12 row above is narrowed under the Linux" | agrees | The kernel limit on inverted dynamic groups does not depend on entry order |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "stay separate from unary `address-group`" | agrees | No group kind is added or merged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Sets filled from outside are not read by the editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "The two 2026-12-18 rows above are superseded where they add" | agrees | The command names no list, so a removed list needs nothing here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "When the same YANG structure or type is needed in two places" | agrees | No YANG is written |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "for the fixed MSS in firewall and policy routing rules" | agrees | No leaf is named or renamed |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Every service that contacts a configured server states the source address of its packets" | agrees | No service or server setting is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "The source address of the row above is set on each server" | agrees | A server entry moves whole, its `source-address` with it |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Ze has no built-in server." | agrees | The command contacts nothing |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | IPsec peer settings are not touched; only the ESP form warning changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Completion lists the well-known public DNS servers" | agrees | Completion of `insert` offers entries the configuration holds, since only an existing entry can move |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "On a service that binds its own listeners" | agrees | Listener selection is by name, not by position in the list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "startup never cuts or prunes" | agrees | Nothing at start changes; a committed move is part of the configuration Ze would run again |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "The shared draft of the session editor keeps the full text of every saved change" | agrees | A saved move is one more line the draft lists, and every rebuild runs it once, from the committed configuration |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Pending changes carry no numbers" | agrees | The `insert-entry` line has no number; it is new when the draft does not list its text |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "When Ze cannot tell what the operator meant" | agrees | A move that no longer fits, or whose entry somebody else placed elsewhere unseen, is asked about at the commit; a save only gives a notice (Transformation Path step 7). A change of the reference's place alone is not asked about: the insert names the reference wherever it stands (C-2 (a), Thomas, 2026-12-29) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "An entry renamed, saved, and renamed again shows as two pending changes." | agrees | Two renames with a move between them that names the entry stay two as well, by the same merge rule (AC-10) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "When you delete an entry in which a colleague had saved an edit" | agrees | A colleague's move of the entry is a pending change at it, so it stays pending and the commit asks |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "clears a shared draft that Ze cannot read" | agrees | The moves listed in such a draft go with its other lines, under the same question |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "confirms a discard that Ze stopped" | agrees | A move makes no entry, so discarding one is never stopped, and no form of `discard` is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Resuming a session that clashes with the current one saves the deletes and renames of both" | agrees | The moves of both sessions are saved with them, in the same order (AC-19) |
| `docs/architecture/web-interface.md` | Design decisions | primary design doc of `internal/component/web` | "No default: refuse to start Looking Glass" | agrees | The looking glass has no editor |
| `docs/architecture/web-interface.md` | Design decisions | primary design doc of `internal/component/web` | "Login form + session cookie" | agrees | The browser terminal keeps the login it has |
| `docs/architecture/web-interface.md` | Design decisions | primary design doc of `internal/component/web` | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | No looking glass route is added |
| `docs/architecture/web-interface.md` | Design decisions | primary design doc of `internal/component/web` | "RBAC profile against the underlying show commands" | agrees | A looking glass rule; in the web terminal `insert` is held to `config add` from the shared table |
| `docs/architecture/web-interface.md` | Design decisions | primary design doc of `internal/component/web` | "A browser that presents no credential to the web UI" | agrees | `POST /cli` and the terminal keep their login redirect |
| `docs/architecture/web-interface.md` | Design decisions | primary design doc of `internal/component/web` | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | No authentication mode is named |
| `docs/architecture/web-interface.md` | Design decisions | primary design doc of `internal/component/web` | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | No listener changes |
| `docs/architecture/web-interface.md` | Design decisions | primary design doc of `internal/component/web` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | The RFC 8522 API is read only and holds no configuration command |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "it keeps the line intact and places an inline" | agrees | The printers are unchanged; implied comments follow the entry they annotate |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "Everything on the bus is a participant named by its configuration path." | agrees | Neither the entry's path nor its key changes in a move, so no participant is renamed |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "replaces the destinations its messages have by registration" | agrees | Destination lists are leaf-lists and keep their members |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "list limits who may address a participant" | agrees | No bus filter is written |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "The bus enforces them when it receives the message" | agrees | The editor sends no new message on the bus |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "compile into one filter per participant" | agrees | The filter compiler gets the same entries; it refuses a disagreement and picks no winner by order |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "The bus does not arbitrate between participants" | agrees | A move gives no participant priority over another |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "One display shows every registered default beside what the operator wrote" | agrees | That display is not changed |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "Keep allowing plaintext gNMI on loopback" | agrees | gNMI gains no operation and no listener change |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | None of the three gains a way to move an entry |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No routing behavior is added |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "goes to a destination peer on the direct rail" | agrees | ADD-PATH origination is not read by the editor |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "The dissemination role graph is compiled once per input generation" | agrees | A commit of a move is one input generation like any commit |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "commits its recorded changes (delta against its starting configuration), never its whole candidate snapshot" | agrees | An API session holds no move: no request makes one, and the editor refuses one in delta mode (C-3), so its commit loses none and overwrites none. In a session of the SSH editor or the browser, when another commit changed the place of the moved entry, the commit shows the difference and asks for a forced commit as the confirmation (AC-21). The place is the entry directly before it, and which of the other entries stand before it. When the reference alone has another place in the list, Ze cannot tell whether the reference was moved or the entries around it, the moved one included. Nothing is asked then (C-2 (a), Thomas, 2026-12-29), so a move of those entries by the other commit is undone without a question. One more case is not seen: the other commit also adds an entry and moves the moved entry and its neighbor behind it, which leaves the list that adding the entry alone leaves (step 7) |
| `docs/architecture/config/syntax.md` | What a reader receives | `// Design:` page of `config/bgp_blocks.go` | "Every printer writes every list's entries in the order the tree recorded," | agrees | The move changes that record, and every printer, draft and file follows without a change |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` page of `config/bgp_blocks.go` | "The short form at the edge of the tree is a screen display only." | agrees | A move changes order, not the form an entry prints in; the change view and saved files keep the full form |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` page of `config/bgp_blocks.go` | "A list the printer groups into one multi-entry block" | agrees | A move keeps the number of entries, so a grouped list stays grouped as it was |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` page of `config/bgp_blocks.go` | "A validation hint whose line is the line that opens a context" | agrees | Hints are computed from the moved tree by the existing code |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` page of `config/bgp_blocks.go` | "A deactivated list entry never shares its key with another entry of the same list." | agrees | A move creates no key and no second entry. Where a list still holds such a pair today, `insert` reaches each entry by the address `rename` uses (AC-23), until `plan/release/fixes/spec-editor-refusal-names-the-active-entry.md` ends such pairs |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` page of `config/bgp_blocks.go` | "refuses a config name the folder's store holds as a stored config" | agrees | `insert` runs in whatever editor opened; which file `-f` accepts is unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` page of `config/bgp_blocks.go` | "of a BGP peer, a group and a dynamic group holds" | agrees | MD5 settings travel inside the peer entry |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` page of `config/bgp_blocks.go` | "A BGP configuration where the address of a single peer is inside the" | agrees | The check compares addresses, so peer order cannot pass or fail it |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` page of `config/bgp_blocks.go` | "A duplicate watchdog route, or a watchdog route of an address family Ze does not know" | agrees | A move neither creates nor removes a duplicate |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `config/apply_env.go` | "Every registered environment setting automatically exposes a matching GNU" | agrees | No environment setting is registered |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `config/apply_env.go` | "Configuration settings remain in their own configuration blocks" | agrees | No setting is added to any block |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `config/apply_env.go` | "The precedence order in the first 2026-12-24 row above is superseded" | agrees | The editor's `insert` reads no option and no variable |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `config/apply_env.go` | "An environment-only bootstrap variable" | agrees | Which configuration file is edited is chosen before `insert` runs |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `config/apply_env.go` | "Syslog accepts hostnames as well as addresses" | agrees | Logging is not touched |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `config/apply_env.go` | "Logging configuration lives under" | agrees | No log leaf or subsystem name is added |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `config/apply_env.go` | "supports multiple syslog hosts" | agrees | Syslog hosts are a list an operator may now reorder; every host still gets the logs |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to `config/apply_env.go` | "Start interfaces first, then configured SSH independently of BGP" | agrees | Start order comes from the service kind, not from list position |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to `config/apply_env.go` | "Start eligible routing protocols in ascending order of configured" | agrees | The order is by distance value, which a move leaves alone |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to `config/apply_env.go` | "Start configured SSH without waiting for VPP firewall programming." | agrees | SSH start is not changed |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to `config/apply_env.go` | "Stagger eligible routing protocol starts by one second" | agrees | Protocol start timing is not changed |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to `config/apply_env.go` | "govern configuration apply order on boot, recovery and live commits" | agrees | A committed move is applied by the same sequence; entry order inside one list is not that sequence |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to `config/apply_env.go` | "Order BGP in the routing configuration apply sequence by" | agrees | The peer kinds decide, not the order of the peer list |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "The pipe wins: a command path names the subject and stops" | agrees | A rule for operational commands; `insert` is an editor verb and takes no pipe |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "A pipe operation works on the answer of the command before it." | agrees | The answer is one status line; `show` and its compare pipe keep their implementation |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "When BGP graceful restart is enabled, reserve storage for its restart marker" | agrees | Restart storage is not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "a record holding scalar keys beside a nested list renders" | agrees | No operational answer is added |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "are retired into" | agrees | No BGP show command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "are declarative through configuration editing and" | agrees | The move is a configuration edit that takes effect at `commit`, and adds no request command |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "they change the machine's state directly, in place of the Unix commands" | agrees | No shell command is added or changed; `ze config insert` is not part of this work (D-11) |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "Each operational subject owns one rich, logically nested data tree." | agrees | No operational subject is added |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "are standard pipe commands across subjects" | agrees | No pipe is added |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "fits the terminal horizontally" | agrees | Nothing tabular is printed |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "Identity-keyed maps no longer exist in" | agrees | No answer rows are produced |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "Carry both fields with distinct meanings on all five commands" | agrees | Peer row fields are not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "Uniform route payload shape and pipe lookup" | agrees | Route rows are not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "keys declares one default selector" | agrees | `insert` has no selector: both entries are written in full |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "When the one word typed after a command names a view that command registers" | agrees | The editor's dispatch does no such rewrite and gains none |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "is refused by the dispatcher with a problem, a why and a fix" | agrees | The editor's refusals of an extra or wrong word carry the same three parts (AC-5, AC-12) |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "The type belongs to the command's key" | agrees | Entry keys are judged by the YANG key type through the list codec |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "the value is a registered BGP address-family name only" | agrees | No family value is read |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | No message mentions the old web meaning of `insert` |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "A command may not register a view" | agrees | No view is registered |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "A configured object whose name is the word of a child command" | agrees | An entry named `before` or `after` is still reached, because the keyword is read only where the address ends |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "is an IP form and only an IP form" | agrees | BGP RIB lookup is not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "it narrows the command's own data, in the daemon or the plugin" | agrees | No data is narrowed or filtered |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "The BGP peers are their own subject" | agrees | The peer selector is operational; `insert bgp peer` names configuration entries |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "answers the peer rows themselves, a list, not the overview record" | agrees | Peer answers are not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "answers the BGP summary as the summary command of the other NOSes does" | agrees | The BGP summary is not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "the state cell of each peer of" | agrees | Peer state text is not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "A transition row of" | agrees | Peer history is not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | The pending-change kind `insert` and the op word `insert-entry` are plain lowercase words |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "The key still accepts peer selectors" | agrees | `insert` takes an exact configuration key, never a selector |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "matching one remote IPv4 or IPv6 address" | agrees | No address filter is added |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "selects peers in remote AS 65001" | agrees | No AS filter is added |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "selects a configured name only" | agrees | The configured peer name is the list key `insert` takes too |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "A named commit holds announcements through its own action" | agrees | That commit holds routes; this one is the configuration commit |
| `docs/architecture/storage-backends.md` | Design decisions | anchored to `config/artifact/directory.go` | "Configuration restore uses the active saved filter records in an existing backup." | agrees | Backups hold committed files, whose format is unchanged |
| `docs/architecture/storage-backends.md` | Design decisions | anchored to `config/artifact/directory.go` | "During a live configuration restore, stage the selected configuration with its filter inputs." | agrees | Restore brings back a file with its line order; no step is added |
| `docs/architecture/storage-backends.md` | Design decisions | anchored to `config/artifact/directory.go` | "Keep the BGP graceful-restart marker beside the database" | agrees | No stored key is added; the change file is the existing one |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP" | agrees | The backend check judges which features are present, and a move adds none |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "by one verdict that is the same at each" | agrees | The verdict on a configuration does not depend on where its entries stand |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | The verifier reads the moved terms as it reads any |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "Every data-plane selector names the plane it programs" | agrees | No backend name is used |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | An export chain is a leaf-list, placed by the unchanged `insert` form |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "next-hop intent exposed in two authoring forms" | agrees | The rules of a policy statement can now be moved; what each rule does is unchanged |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "are BGP engine steps compiled into" | agrees | Built-in chain steps are not list entries an operator can move |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "use standard last-write-wins folding" | agrees | The fold reads the written order, which the operator chooses; the auto-appended step stays last |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "are refused on import chains at config load" | agrees | The refusal looks at the chain's direction, which a move keeps, since a move stays in one list |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | Route handling is not touched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "is published through one queryable implied-filter seam" | agrees | Implied members are added after the configuration is read and cannot be moved |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "Ze always starts." | agrees | Nothing is added to the start path |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "is superseded for the start: ze starts, that feature stays off" | agrees | Start-time exclusion is not changed |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "hold the boot: when one fails at boot, ze does not start in service" | agrees | No service changes how it fails |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "Each plugin registers its own implied entry in" | agrees | No plugin is added |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "ze keeps only the management plane running" | agrees | Boot failure handling is not touched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "Configuration apply order is independent of process startup." | agrees | The order of a list is data for its own subsystem, not an apply order |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "reaches the peers without the reactor lock" | agrees | The reactor is not touched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "choose their peers under the lock, release it, and then write" | agrees | No peer session is written to |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "An incomplete BGP peer definition, an undecodable peer family" | agrees | A move leaves a peer's definition as complete as it was |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "An accepted configuration commit retries every BGP neighbour" | agrees | Moving a peer changes no definition, so its session needs no new establishment |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | The leaf-list form that places these members is preserved word for word (AC-6) |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "Table-0 MPLS ingress pushes flow through" | agrees | Label forwarding is not touched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "authorization profiles that `docs/guide/authorization.md` promises" | agrees | `insert` needs `config add`, so the built-in `read-only` profile is refused it as before |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "A BGP prefix-list entry may name an address group" | agrees | Entries of a prefix-list are moved by their key; what they match is unchanged |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | Session acceptance is not touched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "left out because its configuration was refused" | agrees | A moved policy-route rule is still loaded whole; its position starts to decide when the `order` leaf is removed after this spec lands (C-1) |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "a service that fails a post-parse check (other than a policy route) is still left out alone" | agrees | The rescue path reads whole committed versions, whose format is unchanged |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "By default a long-lived stale route is to be withheld from every BGP neighbor" | agrees | Route advertisement is not touched, and a moved peer keeps its settings |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | anchored to `config/yang/coreyang/ze-types.yang` | "rule must declare an explicit disposition" | agrees | A rule moves whole, its disposition with it; which rule runs first follows the written order only once the `order` leaf is removed (C-1) |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | anchored to `config/yang/coreyang/ze-types.yang` | "then remove order from policy route once insert is done" | agrees | This spec gives the `insert` that moves a rule. The `order` leaf is removed in a direct fix right after it lands (C-1) |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | anchored to `config/plugin_map.go` | "runs inside the daemon only, for now" | agrees | The engine changes only the text of one doctor fix |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | anchored to `config/bus_validate.go` | "starts each declared external program in query mode" | agrees | `insert` parses no configuration file of its own and starts no program |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | anchored to `config/bus_validate.go` | "runs as one VRF-aware process serving all network instances" | agrees | No plugin process changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `config/cli/cmd_edit.go` | "Every engine operation names the message it carries or" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `config/cli/cmd_edit.go` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `config/cli/cmd_edit.go` | "At boot, a plugin that only an optional dependency edge loads" | agrees | Plugin loading is not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `config/cli/cmd_edit.go` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No grant is added |
| `docs/architecture/cli/command-completion.md` | Design decisions | anchored to `config/cli/cmd_edit.go` | "completes its value from that declaration" | agrees | `insert` follows the same idea: keys come from the tree and keywords from the node kind, with no list named in code |
| `docs/architecture/fleet-config.md` | Design decisions | anchored to `config/cli/cmd_edit.go` | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | Certificates are not touched |
| `docs/architecture/fleet-config.md` | Design decisions | anchored to `config/cli/cmd_edit.go` | "Allow first provisioning and later edits from the device" | agrees | A Config tab that runs the editor's command line gets `insert` with it; nothing is built for the fleet here |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `// Design:` page of `config/cli` tests | "The token-position rule for operational commands stays unchanged." | agrees | `insert` puts the keyword `before` or `after` ahead of the reference value, and no operational command changes |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `// Design:` page of `config/cli` tests | "The BGP Egress Peer Engineering and link-state exporter configuration paths are" | agrees | No configuration path changes |
| `docs/architecture/resolve.md` | Design decisions | anchored to `config/cli/import_host_dns.go` | "Ze itself never reads or uses" | agrees | Nothing is resolved |
| `docs/architecture/resolve.md` | Design decisions | anchored to `config/cli/import_host_dns.go` | "Ze CLI commands obtain their DNS servers from the local Ze configuration" | agrees | The command makes no DNS query |
| `docs/architecture/resolve.md` | Design decisions | anchored to `config/cli/import_host_dns.go` | "Local CLI DNS configuration lives in the standard" | agrees | No client file is added |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `config/cli` validate tests | "checks only the kernel capabilities it actually requires" | agrees | No interop scenario is added |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `config/cli` validate tests | "End the historical 4.2 api-flow comparison" | agrees | The ExaBGP comparison is not touched |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `config/cli` validate tests | "Repair the scoped VPN helper startup race" | agrees | No helper process is used by the new tests |
| `docs/architecture/appliance/self-update.md` | Design decisions | anchored to `config/cli/validate_route.go` | "The automatic update is for Linux only." | agrees | Updates are not touched |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `// Design:` page of `config/compiled_out_root.go` | "is a dependent gate of" | agrees | No build tag is added or changed |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `// Design:` page of `config/compiled_out_root.go` | "Every shipped optional feature is default-on and compile-out-able" | agrees | A verb form of the editor is not an optional feature; the editor ships in every build that has it today |
| `docs/architecture/address-group-owner.md` | Design decisions | anchored to `config` option files | "a list fed by DNS names becomes a member source of" | agrees | No firewall group list is used |
| `docs/architecture/address-group-owner.md` | Design decisions | anchored to `config` option files | "Move the bounded change log for sourced address groups" | agrees | That log records members, not configuration edits |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `// Design:` page of `config/lg_transport.go` | "The looking glass may serve plain HTTP" | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `// Design:` page of `config/lg_transport.go` | "The web and looking glass use the shared" | agrees | Certificate choice is not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `// Design:` page of `config/lg_transport.go` | "A certificate that cannot be presented never stops ze from starting." | agrees | Certificate failures are not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `// Design:` page of `config/lg_transport.go` | "answers on every listener the operator configures, HTTP or HTTPS" | agrees | The order of `server` entries decides nothing there |
| `docs/architecture/route-selection.md` | Design decisions | anchored to `config/loader.go` | "The BGP RIB resolves next hops against directly connected networks" | agrees | Next-hop resolution is not touched |
| `docs/architecture/fleet-alarms.md` | Design decisions | anchored to `config/loader_extract.go` | "After the configured offline grace period from declaration" | agrees | Alarms are not touched |
| `docs/architecture/mcp/overview.md` | Design decisions | `// Design:` page of `config/mcp_target.go` | "MCP gives no access to a caller that did not log in." | agrees | MCP gains no editor verb |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to `config/plugin_verify.go` | "Ze excludes BGP route-flap dampening (RFC 2439)" | agrees | No BGP option is added |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to `config/plugin_verify.go` | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | Re-advertisement is not touched |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to `config/plugin_verify.go` | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | Moving a peer or an interface entry changes no address, so nothing is sent again |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to `config/plugin_verify.go` | "A peer's link scope is published by the watch fan-out" | agrees | Link scope is not read by the editor |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to `config/plugin_verify.go` | "A commit that removes an address BGP uses is refused." | agrees | A move removes no address, and the check runs on the merged tree as before |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to `config/plugin_verify.go` | "The loss of its local address does not stop an established session." | agrees | Session life is not touched |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `// Design:` page of `config/rib_distance.go` | "the families implemented are the same in both side" | agrees | No address family is added |
| `docs/architecture/aaa-tacacs.md` | Design decisions | anchored to `config/schema.go` | "is handled as Nokia SR OS handles it, with nothing to configure" | agrees | Server health handling is not changed; an operator may now reorder the server list |
| `docs/architecture/provisioning/image-server.md` | Design decisions | anchored to `config/service_blocks.go` | "An enabled image server names the interfaces it listens on" | agrees | No image server setting changes |
| `docs/architecture/config/system-update.md` | Design decisions | `// Design:` page of `config/system/backend.go` | "A Ze release is named YY.WW.DR" | agrees | Release names are not touched |
| `docs/architecture/config/system-update.md` | Design decisions | `// Design:` page of `config/system/backend.go` | "is the build's number within its UTC day" | agrees | Build numbers are not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `web/auth.go` | "The proposed alarm defaults apply together." | agrees | No alarm is added |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `web/auth.go` | "Show a new alarm only if fresh samples qualify." | agrees | Alarm occurrences are not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `web/auth.go` | "show its toast to an authorized viewer of the affected device" | agrees | No toast is added; the web part is tests and the text of one refusal |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `web/auth.go` | "Leave unstarted devices on their prior version" | agrees | Rollouts are not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `web/auth.go` | "Add the device Alarms tab" | agrees | No tab is added |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `web/auth.go` | "Do not build the fleet interface in ze by default" | agrees | No fleet interface code is changed |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `// Design:` page of `ike/engine/register_firewall_observer.go` | "Static policy groups hold values without per-entry expiry." | agrees | Groups are not touched |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `// Design:` page of `ike/engine/register_firewall_observer.go` | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | A moved term keeps its group reference and its table |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `// Design:` page of `ike/engine/register_firewall_observer.go` | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | That insertion is a learned address in a kernel set, not the editor's `insert` |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `// Design:` page of `ike/engine/register_firewall_observer.go` | "group to at most one firewall table" | agrees | A move stays inside one chain, so no group reaches a second table |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `// Design:` page of `ike/engine/register_firewall_observer.go` | "flush and recreate a dynamic set only when its own" | agrees | A committed move changes rule order only, so the reload updates the chain in place and learned entries stay |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- The editor command line, `Model.cmdInsert`. The web terminal reaches the same function through `Editor.ExecuteConfigCommand`.

### Transformation Path
1. The command resolves the words with the schema: a path that names a list entry takes the list form, a leaf-list path the existing form.
2. The list's key codec reads the entry and the reference. Both must exist in the same list and differ. In a list that holds several entries under one written key, the typed key names the entry written first and the generated address (`edge#1`) names a repeat, as for `rename`, `copy` and `delete`; the status line and every conflict show that address. A list `rename` cannot address (keyless, under a keyless list, or inline) is refused by name.
3. Plain mode: the Tree places the entry and the editor marks itself dirty.
4. Session mode: missing creation records are written first, then one `insert-entry` op is written to the change file and applied to the candidate tree. Delta mode refuses the move (step 8).
   - **The creation records.** `recordImplicitCreation` already gives an entry that only `set` made its record, and the move calls it for each such entry of the list, in the order the candidate shows them. All of them need one, not only the two the line names, because the order source of step 5 has to hold them all. Once the list holds a move, the session's next creation, rename or copy in it calls it too.
   - **The mark**, in the `^` place, says what the moved entry was typed against. It is judged for the entry itself, not only for the entries around it as `changeBase` does for a setting. Its name is traced back through the session's own renames:
     - the committed text behind the screen holds the entry: the digest of that text;
     - only another session's pending change made it: `^pending:` and the list, as in `^pending:bgp/peer`;
     - this session made it: no mark. An entry the session made again under a name the committed text holds, after a delete or a rename of that one, gets the digest, so it is never taken for an entry that another commit made. After a delete, its commit asks only when another commit changed the place of the committed one. After a rename it never asks about the place: the committed entry keeps its place under its new name, so the move undoes nothing.
   - The line has no mark for the reference (C-2) and no field for the old place. A reference that is gone is seen without one, and the old place is read from the text the digest names.
5. **Replay**, the same for a save, a view, a resume, a discard and a commit. All start from the committed configuration, so each move runs once. Three steps are added to the marker spec's rebuild:
   - (a) Moves are left out of the plan that `creationReplayPlan` makes. The other ops, the saved leaves and the ops that waited run as that spec says, except that `positionCreatedEntries` leaves a list that holds a move to step (c).
   - (b) An order source is built: a copy of the committed tree on which the create, delete, rename, copy and move ops run once, in the order they are listed and under the names they were typed with. Toggles and member ops are skipped: they change no list order, and their target may exist only after the leaves. In a draft these are the ops of every session the draft lists; in a commit, the session's own. A rename, copy or delete whose target the source does not hold at its turn is skipped there, never guessed: it changes no order in it. The rebuilt tree treats it as the marker spec says.
   - (c) In each list that holds a move, `RepositionListEntries` gives the moved entries, and every entry an op created or copied there, the positions the order source holds, under their final keys.
   - A move whose entry or reference is absent at its turn in (b) waits for the leaves, as a copy of a colleague's saved entry does, and every later move in the same list waits with it, so they keep their order. They run on the rebuilt tree after (c).
   - A move that finds nothing even then does not fit. It is left out of the draft and the view, stays in the record as a pending change, and the commit asks (step 7).
   - When Ze cannot tell whether an earlier commit of the session was published (the marker spec's "neither" case), its moves stay out of the draft and the view with its other operations, and that spec's question covers them.
6. **A save** adds the line to the draft's record, behind `# ze-held`, and gives a notice for a move that a commit would refuse. It asks nothing. Saving again changes nothing. **A discard** takes the line out of the record and the draft is built again, so the entry stands at its committed place. A move makes no entry, so dropping one is never a reason to stop a discard.
7. **The commit asks** through the marker spec's questions, with rows of the same shape. `discard` names the moved entry, so it also drops the session's other changes to that entry, and the text says so.

   | What happened | Asked | How Ze knows | The refusal and the way on |
   |---------------|-------|--------------|----------------------------|
   | The moved entry or its reference has gone: deleted or renamed by another commit, or never committed because it is a colleague's pending entry | commit, and a notice at each save | STALE: the move does not fit the committed configuration with this session's changes alone, also when the shared draft can show it | It shows the insert as typed and names the entry that is not in the configuration, and the colleague when it is his pending entry. `discard <path>`, then `insert` again beside another entry. When this session made the moved entry, the `discard` drops the entry as well, and the text says to make it again before the `insert`. The move cannot be applied, so force refuses it with the same text |
   | This session deleted the reference after the move, and another commit deleted it too | commit, and a notice at each save | STALE: the place that the reference had is in no committed text any more. Not asked when an operation of the session gave the reference its place, or when the order comes out as the screen showed it | The same: it says that the reference is not in the configuration and that you deleted it after the insert, so its place is not known. Force refuses it with the same text |
   | Another commit changed the place of the moved entry | commit, and a notice at each save | STALE: the place in the text the digest names is not the place now, by the two comparisons below | It shows the insert as typed and what Ze sees, never who moved what. When the neighbor changed: what the entry stood after, and what it stands after now, or that it stands first; a neighbor that is gone is said to be gone. When entries changed side: which ones stood before it and now stand after it, and the reverse. `commit now force` applies the insert; `discard <path>` keeps the committed order |
   | The older text is not in the history, and the configuration changed since | commit | STALE: the digest names no stored text, so the two places cannot be compared | The same, and it says that Ze cannot tell whether the entry was moved in between |
   | The moved entry was a colleague's pending one when you typed, and it is committed now | commit | STALE: the line has `^pending:`, and the committed list holds the entry | It says where the entry stands now, and that Ze cannot tell whether that is the place you saw. `commit now force`; `discard <path>` |
   | You made the entry, and another commit made one with the same name | commit | STALE: the line has no mark, and the committed list holds the entry under the name you gave it first | It says that another commit created the entry. `commit now force`; `discard <path>` |
   | A colleague's pending change moves the same entry to another place, or deletes, renames or copies onto it | commit, of whichever comes first | LIVE (`pendingChangesConflict`): two different changes at one entry | As every LIVE question: `commit now force`, and the owner of what is dropped gets the notice |

   **The place of the moved entry changed when one of these differs between the two texts:**
   - *The neighbor:* the entry directly before it, or that it stands first. This sees a move of the entry alone, an entry placed directly before it, and a neighbor moved, deleted or renamed.
   - *The side:* of the entries both texts hold, the reference left out, the set that stands before it. This sees the entry moved together with its neighbor. Committed a, m, z, o, and you typed `insert z before a`. Another commit moves m after o and z after m, which gives a, o, m, z: m still stands directly before z, and o has changed side.

   **What this costs.** Another commit that moved only o, to between a and m, gives the same a, o, m, z. Ze cannot tell the two apart, so it asks there too.

   **What it cannot see.** An entry that only one of the texts holds has no old place, so it counts only as the neighbor. From a, m, z, another commit that adds n at the end and moves m and z behind it leaves a, n, m, z, as adding n between a and m does, and nothing is asked.

   **The reference rule (C-2, option (a)).** The place of the reference is not compared, so nothing is asked when the texts differ in that alone, unless the reference was the neighbor or is it now. "Before alpha" still says what the operator wants, and it is applied where alpha stands now. The price: from m, z, o with `insert z after o`, the list o, m, z comes from moving o first, or from moving m and z behind it. In the second case the commit undoes a move of z without a question.

   Nothing is asked in these cases either:
   - An entry was added, or one other than the reference was deleted, anywhere but directly before the moved entry, or the entries before it changed order among themselves with the neighbor the same.
   - The committed entry already stands directly on the asked side of the reference, with the limits that AC-21 gives.
   - Two sessions typed the same move, or a colleague has a pending setting inside the moved entry: neither changes the other's result.
   - The session deleted the moved entry afterwards: no place is left to write.
   - The session itself renamed, created, moved or deleted entries around it. Both sides of the comparison are committed texts, so a session never conflicts with itself.

   When a session moved one entry several times, the mark of its first line is compared, and one question is asked (`rename` b to c, `set` b again, then two moves of b is such a case, and it asks nothing when no other commit came between). Not the last line's: from the first move on, the screen showed the session's own place, so the operator never saw a place another commit gave the entry later. The reference left out of the comparison is the last line's, because that line decides where the entry goes.
8. **Delta mode** (REST, gRPC, gNMI) holds no move (C-3). `Editor.InsertListEntry` answers the error of `insertNotRecorded` before anything changes, because an API commit rebuilds the configuration from what the session recorded, and a move held in the tree alone would be lost. No request of the three surfaces reaches it.
9. The draft and the committed set-meta file print the new order.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Editor ↔ change file | One structural op line, with its mark in the `^` place | Yes (`parseStructuralOp`, `formatStructuralLine`, `writeOperationPrefix`) |
| Change file ↔ draft | The same line behind `# ze-held`, through the marker spec's one draft reader and writer | Yes (`readSavedDraft`, `writeSavedDraft`). That spec is built and its closure is under way |
| Change file ↔ draft content / commit | The order source, the reposition and the waiting moves: in the commit through `applyStructuralOpsAroundEntries`, in the draft and the view through `rebuildDraft` | Yes (`newEntryOrder`, `placeMoved`, `runWaitingMoves`) |
| Editor ↔ version history | The committed text a digest names, through the marker spec's reader, under the held lock | Yes (`ownChanges.textOf`, `ReadStoredTextLocked`) |
| Editor ↔ delta record | None for a move: it is refused before anything is recorded (C-3) | Yes (`insertNotRecorded`) |
| Web terminal ↔ editor | `ExecuteConfigCommand` with the typed line | Yes (`cli_editor.go`, `editor_transport.go`) |

### Changed-Wire Census

**Search evidence:** searched `internal/`, `cmd/` and `test/` on 2026-12-27 for `StructuralOpType` constants, `parseStructuralOp`, `formatStructuralLine`, `SerializeChangeFile`, `ParseCandidateChangeFile`, `readChangeFile`, and the literals `insert-member` and `create-entry`. Positive control: `insert-member` is written by `formatStructuralLine` and read by `parseStructuralOp`. The literals `insert-entry` and `move-entry` have no hit in Go code, so the token is free.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Per-user change file, `insert-entry` line | writer | `internal/component/config/change_file.go` `formatStructuralLine`, called by `SerializeChangeFile` from `Editor.writeChangeFile` and `DiscardSessionPath` | One case per op type, panic on an unknown one | Adds one line form: list, entry, `before` or `after`, reference. `takesBase` admits both forms of the mark on it, and `writeOperationPrefix` writes it. Every existing line is unchanged |
| Per-user change file, `insert-entry` line | reader | `internal/component/config/change_file.go` `parseStructuralOp`, called by the change-file parser behind `Editor.readChangeFile` and `ParseCandidateChangeFile` (`editor.go`) | Switch on the first word | Adds one case; `refuseOperationBase` judges a `^pending:` list on the path of the moved entry, its key included. An older build reads the line as no op and refuses the file by its ordinary parse error, so no build applies half a session. No released build exists |
| Shared draft, `# ze-held insert-entry` line | writer and reader | `internal/component/config/draft_record.go` `SerializeDraft`, `ParseDraft`, which use the change file's own line form | Marker spec, Changed-Wire Census | Gained with the change-file line: no code of its own, one row in `TestDraftRecordRoundTrip` |
| Draft and committed set-meta file | writer | `internal/component/config` `SerializeSetWithMeta` | Prints entries in `listOrder` | Preserved: line order alone carries the move |
| Draft and committed set-meta file | reader | `internal/component/config` `SetParser.ParseWithMeta` | Entries are added at first mention | Preserved |

### Integration Points
- `Tree` gains one placement method beside `RenameListEntry` and `CopyListEntry`.
- `Editor` gains one move method beside them. It records in a session, changes the tree in plain mode and refuses in delta mode.
- `applyStructuralOpsAroundEntries` gains the order step after `positionCreatedEntries`, which skips the lists that step places. A save, a view, a resume and a discard get it through the marker spec's rebuild and need no call of their own.
- `takesBase`, `namedPaths`, `recordImplicitCreation` and `dropIdleSources` each gain the `insert-entry` case.
- `contract.Editor`, `EditorManager`, `recoveryBlockedEditor` and `editorAdapter` gain nothing: the command line carries the move.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Same editor and change-file path as `rename` and `copy` |
| No unintended coupling (components stay isolated) | Yes | The only web code changed is the text of a permission refusal; the IKE engine prints a command and imports nothing new |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses the verb, the key codec, the creation record, `RepositionListEntries`, and the rebuild, the marks and the questions of the marker spec |
| Zero-copy preserved where applicable (refs, not copies) | Yes | The order source copies a tree only when the session holds a move; no packet path is touched |
| Registration over hardcoding, outbound | Yes | No new verb or command |
| Registration over hardcoding, inbound | Yes | The schema node kind selects the form, never a list name. The op joins the switches listed in Critical Review, which panic or refuse on an unknown op |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The set-meta draft and committed file reproduce any recorded order on parse, for every list kind | Read: `ListEntryKeys` (`internal/component/config/serialize.go`) prints recorded order in every form, and set lines add an entry at first mention; `docs/architecture/config/syntax.md` "What a reader receives". Not run on a moved list | A move is lost by a draft save or a commit | `TestInsertEntrySurvivesDraftAndCommit` (save, reload, both commit paths), the session rows of `TestInsertEntryRepeatedKey` (a list that repeats a key), `insert-entry-draft.et` (an `ordered-by user` list) | confirmed for lists with one key leaf. For a key of several leaves `TestInsertEntryMultiKeySaved` saves, opens again and commits a move (green on the Mac on 2026-12-30) |
| A-2 | `MetaTree` holds no entry order, so a move needs no metadata change | Read: `SessionEntriesOrdered` and `applyStructuralOpsToMeta` take the order from a Tree argument; `MetaTree.RenameListEntry` and `CopyListEntry` move subtrees by key only | Blame or session views show the old order | Reading; `TestInsertEntryKeepsMeta` guards it | confirmed |
| A-3 | The commit writes the file when only the order changed, although D-4 makes `show \| compare` empty for a plain list | Session mode read: `commitSession` and `commitSessionCandidate` stop only when the session holds no entry and no op, and compare no trees. Plain mode read: `save` stops only when the editor is not dirty. Not known by reading: whether a daemon promotes the staged candidate when its reload finds nothing to apply | A move on a plain list is accepted, then not committed | `test/editor/session/insert-entry-plain-list-commit.et` for the write; `test/reload/insert-entry-plain-list-daemon.ci` for the promotion | confirmed: the daemon's file holds the new order after `commit now`, and no candidate is left. The test goes red when the promotion skips the write of the file (`8affc69108`) |
| A-4 | Resolving the words as a list entry or as a leaf-list is unambiguous for every schema path | `WalkListEntryPath` reports an entry only when the address ends at one; `resolveLeafListValue` | A leaf-list insert is read as a move or the reverse | `TestInsertFormChosenBySchema` over a list, a leaf-list, a leaf-list inside a list entry, and one under a keyless list | confirmed: `cmdInsert` asks `WalkListEntryPath` first, and the test moves the entry or places the member on each of the four |
| A-5 | The editor verbs are outside the command registry `./le cli grammar` checks | Read: `internal/component/command/grammar` `CheckNode` walks `command.Node` trees, and no `insert` appears under `internal/component/command`; the editor dispatch is `dispatchCommandWords` in `model_commands.go` | The grammar gate refuses the new form | `./le cli grammar`, run by the main thread | confirmed: it ran on 2026-12-30 and never names `insert`. It is red for other work: `request bgp rib wire-inject`, `show system kernel-log`, `show interface`, `install remote`, and three texts in `ze-system-conf.yang` |
| A-6 | The browser has no separate keyless `insert <path>` | Read: no caller of `EditorManager.CreateEntry` is a terminal verb; `handler_config_entry.go` and `handler_inline_list.go` (the forms) are its only callers, and `executeTerminalEditorCommand` sends `insert` to the CLI model | Two meanings of one verb | Reading; `TestWebTerminalInsertUsesCLIOrdering` already runs the editor's `insert` in the browser terminal | confirmed |
| A-7 | Running a session's create, delete, rename, copy and move ops once, as recorded, on a copy of the configuration it started from gives the order the operator sees | Each op was applied to the candidate in that order when it was typed; entries `set` created, or created again after a delete, are recorded before the first op that names them (Transformation Path step 4); toggles and member ops change no list order | A commit writes another order than the editor shows | `TestInsertEntryReplayMatchesCandidate`, a table of op sequences comparing the committed order with the candidate order | confirmed for the operations of one session, by the eight rows of that table and by `TestInsertEntryThenDeleteReference`. Beside a colleague's uncommitted entry the order can differ, in the cases that Known Limitations and the structural-ops page name |
| A-8 | The marker spec lands as its Transformation Path says: every draft write rebuilds from the committed configuration, the saved lines stand in the draft, and a committed text can be read by its digest | Read: its Transformation Path, question table and phases on 2026-12-27, while it was being built | Steps 5 to 7 rest on functions that are not there, or work in another way | Before the first edit of Phase 2 and of Phase 4: read the landed functions named in Existing Mechanisms and compare them with those steps | confirmed by reading: `rebuildDraft` starts from the committed configuration, `writeSavedDraft` keeps the saved lines in the draft, and `ownChanges.textOf` reads a committed text by its digest (`ReadStoredTextLocked`) |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A move whose entry or reference another session deleted or renamed commits against a missing key | Commit pre-scan test | The commit asks, naming the insert as typed, what is gone and the way on (AC-8) |
| R-2 | Two users move the same entry to different places | Live conflict test | Two `insert` changes of one entry path with different values conflict (`pendingChangesConflict`, the same-path branch) (AC-9). The new kind is not an `isEntryMove` kind, so a leaf edit below the entry stays free of conflict |
| R-3 | The rename merge breaks a move typed between two renames of one entry | `TestInsertEntryBetweenRenames` | `namedPaths` answers the moved entry and the reference, so the renames stay two and the line keeps its text (AC-10). A move of other entries of that list stops no merge |
| R-4 | `positionCreatedEntries` or the creation plan undoes or reorders a move | `TestInsertEntryOfCreatedEntry` | Moves are left out of the creation plan. In a list that holds a move, created and moved entries are placed together, from the order source (AC-16); a list with no move keeps its rule (AC-24) |
| R-6 | Multi-key lists: token boundaries are ambiguous | Multi-key unit test | The key codec reads both addresses (AC-12) |
| R-8 | On a plain list the operator sees no diff after a move and believes it did nothing | User report | The status line states the new position and the guide documents D-4 |
| R-9 | Permission: a surface lets a user move an entry he may not edit | `TestInsertEntryPermission` | `insert` keeps `config add` in the one table SSH and web read. Settled by reading `configPermissions` and `terminalAuthCommand` |
| R-10 | A session deletes the reference it inserted beside, and the commit reports a conflict nobody else caused | `TestInsertEntryThenDeleteReference` | The delete runs after the move in the order source. Deleting an entry the session created keeps its creation record while a move names it (AC-18) |
| R-12 | A commit undoes, without a word, the place another commit gave the same entry | `TestInsertEntryMovedByAnother` | The commit compares the entry's place in the text the line was typed against with its place now, in both commit paths of a session: its neighbor, a neighbor that is gone included, and which entries stand before it, so that a move together with the neighbor is seen (AC-21). What stays unseen is stated in step 7: the reference rule (C-2), and an entry added in the same commit |
| R-13 | A session conflicts with its own renames, creations or deletes | `TestInsertEntryNoSelfConflict` | Both sides of the comparison are committed configurations, read before any op of the session runs (Transformation Path step 7) |
| R-14 | Building the order source fails on a toggle or a member op whose target only `set` creates | `TestInsertEntryReplayMatchesCandidate`, a row with a deactivated entry `set` created | The order source runs only ops that change which entries exist or where they stand |
| R-11 | An operator inserts a policy-route rule and expects the routing to change | An operator reports it between the two changes | The `order` leaf is removed right after this spec lands (C-1); until then Known Limitations says what decides the order there |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Entry order of one list; for an `ordered-by user` list (firewall terms) that is evaluation order, so a wrong move changes forwarding behavior |
| How is it reverted? | Revert the phase commits; no change file carries an `insert-entry` line before this lands |
| Who else touches this path? | The marker spec, which changes the draft, the view, discard, resume and the commit's questions, and landed first (Depends). `spec-api-config-session-commit-conflicts` is closed (`21e7d79846`): it delivered the delta record, the stale check and the refusals of the API surfaces, and this spec changes none of them (C-3). Any other spec editing `editor_draft.go`, `editor_commit.go` or `editor_create_entry.go` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Editor `insert bgp peer zulu before alpha`, then `show` | → | `cmdInsert` → `Editor` move → `Tree` placement → printer | `test/editor/commands/insert-list-entry.et` |
| Session editor move, `commit`, reload | → | change file `insert-entry` → order source → `RepositionListEntries` → set-meta file | `test/editor/session/insert-entry-commit.et` |
| Web terminal `insert` on a firewall term | → | `executeTerminalEditorCommand` → `ExecuteConfigCommand` → `cmdInsert` | `TestWebTerminalInsertListEntry` |
| `Editor.InsertListEntry` on a delta editor, which no API request calls (C-3) | → | `insertNotRecorded`: an error with a fix, and the order stays | `TestEditorInsertListEntry`, "delta refuses" |
| Change-file line round trip | → | `insert-entry` parse and serialize | `TestInsertEntryLineRoundTrip` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Peers zulu, alpha, mike; `insert bgp peer mike before zulu` | `show` lists mike, zulu, alpha, in the hierarchical and set forms alike | The relative order of zulu and alpha stays: neither was named as the moved entry |
| AC-2 | Same list; `insert bgp peer zulu after mike` | `show` lists alpha, mike, zulu | The relative order of alpha and mike stays, for the same reason |
| AC-3 | Firewall chain terms a, b, c (`ordered-by user`); `insert` term c before a | Order c, a, b; `show \| compare` shows term c removed at its old place and added before a; after commit the kernel rules follow that order | Terms a and b print as context: they did not move |
| AC-4 | A list that is not `ordered-by user` is moved, then `show \| compare`, then commit and reload | The status line names the new position, the pending count is 1 when every entry of the list is committed (each creation record of step 4 is one more pending change, `set` of that entry), `show \| compare` prints an empty comparison (D-4), and after reload `show` prints the new order | An empty comparison is permitted: D-4 says plain order is no change |
| AC-5 | Entry or reference absent; entry equals reference; `first` or `last` given; path names no list; the list is keyless | One refusal per case: the problem naming the word, why, and the exact form to type; the tree and the change file keep their content | The order stays as it was: a refused command changes nothing |
| AC-6 | Leaf-list `insert <path> <member> before <ref>`, `first` and `last` | The member lands where asked and the change file holds the same `insert-member` line as before this spec | None: this form keeps all of its behavior |
| AC-7 | Session: `set bgp peer <name> <leaf> <value>` creates peers xray and yankee, `insert bgp peer yankee before zulu`, `save`, reload, commit. The same with `set bgp peer whisky` typed after the move | yankee sits before zulu, and xray and then whisky stay last, in the view, the draft and the committed file | xray and whisky keep their places: they were not moved |
| AC-8 | A moves zulu before alpha and saves; B deletes or renames alpha, or zulu, and commits; A saves again, then commits | The save succeeds with a notice, and the draft shows the committed order, the move still pending. A's commit is refused with one stale question that names the insert as typed and the entry that is no longer in the configuration, and gives `discard` of zulu's path, then, when only alpha is gone, `insert` again beside another entry. It says that this `discard` drops A's other pending changes to zulu too and, when A's session made zulu, that zulu goes with them and has to be made again before the `insert`. `commit now force` is refused with the same text, because the move cannot be applied. The same when A deleted alpha too, after the move: the text says that its place is not known. Nothing is asked then when an operation of A had given alpha its place, or when the order comes out as A's screen showed it | A's other changes stay pending on the refused commit: the question is about one of them |
| AC-9 | Users A and B hold moves of zulu to different places, neither committed | Whoever commits first gets a live conflict that shows both inserts. The same when B has a pending delete or rename of zulu, or a rename or copy onto that name, in place of the move | The same move typed by both raises no conflict: the results agree. Nor does B's pending setting inside zulu, B's copy of zulu under another name, or an activation of zulu. When B's pending copy or rename made the name that A moved, A's move waits: B's commit asks nothing, and A's is refused as in AC-26 until B has committed |
| AC-10 | Session: rename zulu to yankee, move yankee before alpha, rename yankee to xray and alpha to bravo; with and without a `save` after each step; reload, commit | xray sits immediately before bravo. The two renames of zulu and the move show as three pending changes | None: the session made only these changes |
| AC-11 | Entries a, b, c; `insert` a after b, then b after c; `save` twice, then commit | The candidate, the draft after each save and the committed file all read a, c, b, and the draft lists each move once | None: every form must agree |
| AC-12 | A multi-key list: move one entry beside another by full key | Moved; a short or extra key word is refused by name with the full form | Entries that share the first key value and differ in another keep their places |
| AC-13 | Web terminal: the AC-1 and AC-3 commands, and a user without `config add` | The same order and status line as the SSH editor; the user without the permission gets a 403 that names `config add`, says that nothing was changed and says what to ask an administrator for. Before, the web configuration handler answered a bare "forbidden", for every permission it checks | None: one implementation of the move serves both. The refusal is web code (`authorizeWebConfigMutation`) |
| AC-14 | Tab after `insert bgp peer `, after an entry, and after `before`. The same with the operator's position inside the entry (`edit bgp peer mike`), after `insert ` and after `insert before ` | Entry keys; then `before` and `after`; then the other entries' keys. Inside the entry: `before` and `after`, beside the leaf-lists and lists of the entry that `insert` takes; then the other peers' keys, without mike. A finished line is accepted as offered | After a leaf-list path `first`, `last`, `before` and `after` are offered: that form takes all four |
| AC-15 | Removed by decision (C-3): a move in a delta session. The number is kept | Nothing is owed under this number. What the editor answers to such a move stays: `insert refused`, the reason and, as the fix, the `insert` line to type in the configuration editor, in the terminal or in the browser. The list reads as before, and a later commit of that session publishes its other changes alone | The order stays as it was: a refused move changes nothing |
| AC-16 | Committed terms a, b. Session creates term z, renames it y, moves y before a, copies y to x; another commit puts term t first | The committed list reads t, y, x, a, b: the order the session saw (y, x, a, b), with t kept ahead of it | t stays first: nobody asked to move it |
| AC-17 | Session saves a move of zulu, then discards the path of zulu, or everything. The same when the session made zulu with `set` | `show` and the draft list zulu at its committed place, the draft lists no move of it, and a later commit writes the committed order. No question is asked. A zulu the session made is gone, with no creation record left | Other moves of the session, and a colleague's, stay after a discard of zulu's path alone: they name other entries |
| AC-18 | Committed terms a, b, c, z. Session: `insert` term z before b, `delete` term b, commit; the same with z created in the session, and with the delete of z after its move | The list reads a, z, c: z sits where b was. When z itself was deleted, it reads a, b, c, with no conflict and no warning | None |
| AC-19 | A session with a recorded move ends; `resume session` in a new editor; commit. In a second case the resuming session deleted the moved entry | The new session shows the moved order, counts the change as its own and commits it; the shared draft lists the move already after the resume. In the second case the operations run in the order the sessions started: with the delete last, the entry is gone and nothing is asked; with the delete first, the move does not fit and the commit asks as in AC-8 | None |
| AC-20 | `ze doctor` reports `doctor-ipsec-esp-form-firewall` for a chain of Ze's own table | The fix lines add `accept-esp`, then `insert` it before the chain's first term, then commit; typing them clears the warning | The sentence for a table another producer owns stays: the editor cannot change that table |
| AC-21 | Committed peers alpha, mike, zulu, oscar. A moves zulu before alpha; another commit moves zulu elsewhere, or moves, deletes or renames the entry zulu stood after, or places an entry between the two, or moves mike after oscar and zulu after mike (alpha, oscar, mike, zulu); A commits. The same when that commit came after A opened the editor and before A typed the move, and when the text A typed against is no longer in the history | One stale question that names the insert as typed, the entry zulu stood after and the entry it stands after now, or that zulu stands first now. When the entry zulu stood after is gone, it says so. When mike and zulu moved together, it says that zulu still stands after mike, and that oscar stood after zulu and now stands before it. When the older text is missing, it says that Ze cannot tell whether zulu was moved. Every case asks: the place A saw is not the place the committed list has, and order alone does not say which entry was moved. `commit now force` applies A's insert | A commits without a question when the other commit added an entry first, last or between alpha and mike, or deleted an entry that is neither alpha nor mike: zulu still stands after mike, and no entry changed side. By the reference rule of step 7 (C-2) the same holds when only the place of alpha differs (mike, zulu, alpha, oscar), also when that list came from moving mike and zulu ahead of alpha. A reference that stood directly before the moved entry, or is put there, is its neighbor, and that is a conflict. The exception is an entry that already stands where the insert puts it, directly on the asked side of the reference, whoever put it there: nothing is asked. It is asked about all the same when A's session, before that insert, moved the reference, or deleted or renamed it and made another one under its name. Another commit that moves only oscar, to between alpha and mike, is asked about too: it leaves the same list as the move of mike and zulu. A's own renames, creations and moves raise no conflict: only committed configurations are compared |
| AC-22 | Committed peers a, b, c. Session: `delete` b, `set bgp peer b <leaf> <value>`, `insert bgp peer b before a`, `save` twice, reload, commit; and again with a peer x created by `set <leaf>`, renamed y, then moved before a | The candidate, the draft and the committed file read b, a, c, and b holds the leaves `set` after the delete, no more and no fewer. The second case reads y, a, b, c and y keeps the leaves set on x | None: every form must agree |
| AC-23 | A list that accepts several entries under one written key holds `edge` twice, at the addresses `edge` and `edge#1`, and an entry core; `insert` of `edge`, of `edge#1`, and of core before `edge#1`, in plain and session mode; the same command on `nlri` under a peer's `update` | The typed key moves the entry written first, the generated address moves the repeat, and the status line shows the address. `nlri` is refused by name, because `update` has no key | The other entry written `edge` stays where it was: it was not named |
| AC-24 | A session creates, renames and copies entries in a list and moves none, while the same session moves an entry of another list; `save`, commit | The list with no move reads as it did before this spec, in the candidate, the draft and the committed file | None: a list with no move keeps its rule |
| AC-25 | A creates peer x with `set` and moves it before alpha; another commit creates peer x first; A commits. The same when A moved a peer x that only another session's saved changes held, and that session committed first | One stale question that names the insert as typed. In the first case it says that another commit created x. In the second it says where x stands now, and that Ze cannot tell whether that is the place A saw. A forced commit behaves as in AC-21 | None |
| AC-26 | Marie saves peer x, made with `set`. A sees x in the shared draft, moves it before alpha, then moves zulu after x, and saves; marie saves again; A commits, then marie commits, then A commits | The draft shows x, zulu, alpha after every save. The line of the move of x has `^pending:bgp/peer`. A's first commit is refused, names x and marie, and force refuses it too; the second asks as in AC-25, and forced publishes x, zulu, alpha | Marie's settings stay hers and are published by her commit alone |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Moves a firewall term ahead of another and commits | editor → session op → commit → set-meta file → reload | `test/editor/session/insert-entry-commit.et` |
| 2 | Moves a peer in a draft, logs out, logs in, continues | change file → `SaveDraft` → `LoadDraft` → `resume session` | `test/editor/session/insert-entry-draft.et` |
| 3 | Moves a term from the web terminal | web terminal → `ExecuteConfigCommand` → editor | `test/web/cli-insert-list-entry.wb` |
| 4 | Types the fix `ze doctor` prints for a firewall that drops ESP | doctor fix → editor `insert` → commit → doctor clears | `TestESPFormFixPlacesAcceptFirst` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestTreeInsertListEntry` | AC-1, AC-2, AC-5 at the Tree | |
| `TestInsertEntryLineRoundTrip` | The `insert-entry` line, with metadata prefix, quoted keys, keys spelled `before` and `after`, and each form of the mark in the prefix: a digest, `^pending:bgp/peer`, none. A `^pending:` list that is not on the path of the moved entry is refused. The same line behind `# ze-held` is a row of `TestDraftRecordRoundTrip` | |
| `TestInsertEntryMark` | Transformation Path step 4: a digest for a committed entry, also after the session renamed it; `^pending:` for a colleague's; none for the session's own | |
| `TestInsertEntryPendingChange` | One pending change per move, the same fields in `config` and `cli/contract`, no panic in `ConflictPaths` or `Summary` | |
| `TestInsertEntryBetweenRenames` | R-3 at `CoalesceRenameOps`: a move of the entry or beside it keeps two renames two, and a move of other entries of the list does not | |
| `TestEditorInsertListEntry` | AC-1 and AC-2 in plain mode; one recorded change in a session; the refusal in delta mode, with its fix, the order unchanged and the editor not dirty (C-3) | |
| `TestDeltaInsertEntryRecordsNothing` | C-3: after a refused move, the commit of the API session publishes its other change, the peer that another session added meanwhile, and the order as it was | |
| `TestInsertFormChosenBySchema` | A-4, AC-6 | |
| `TestInsertEntryOfSetCreatedEntry` | AC-7, the leaf form of `set`; and an entry only another session saved gets no create-entry record | |
| `TestInsertEntryOfRecreatedEntry` | AC-22 | |
| `TestInsertEntryRepeatedKey` | AC-23, over a test schema with an addressable `ze:ordered` list, so it does not depend on the deactivated pairs the editor can still hold today | |
| `TestInsertEntryNoMoveKeepsPositions` | AC-24: sessions with creations, renames and copies and no move in the list give the order they give today | |
| `TestInsertEntryOfColleaguesEntry` | AC-26: waiting for the leaves, with a later move of the list behind it | |
| `TestInsertEntryStaleConflict` | AC-8: the notice at save, the draft without the move, the refusal without and with force | |
| `TestInsertEntryReferenceDeletedByBoth` | AC-8 when both sessions deleted the reference: the notice, the refusal without and with force, and the two cases that ask nothing | |
| `TestInsertEntryLiveConflict` | AC-9, when the user who moved commits first; a rename and a copy onto the name of the moved entry included | |
| `TestInsertEntryColleagueCommitsFirst` | AC-9, when the colleague commits first: the question holds the insert of the other user, and a forced commit takes that insert alone and tells its owner | |
| `TestInsertEntryOfColleaguesNewName` | AC-9 and AC-26 for a name that a colleague's copy or rename made: the move waits, and only the mover's commit is refused | |
| `TestInsertEntryKeepsColleagueChange`, `TestInsertEntryMeetsRenameOrCopy` | AC-9: which pending changes of a colleague meet the move, and which do not | |
| `TestInsertEntryStandsAsAsked` | AC-21, the entry that already stands where the insert puts it, and the question when the session first moved the reference, or deleted or renamed it and made another one of that name | |
| `TestInsertEntryMovedByAnother` | AC-21 in session mode, forced commit included, for a move of the entry, a move, a delete and a rename of its neighbor, an entry placed between them, the entry and its neighbor moved together, and an unrelated entry moved from one side of it to the other, which gives the same list and the same text; the text for a neighbor that is gone, and for an older text that is not in the history; AC-25, both cases; a conflict when the reference is the neighbor and moves; no conflict when the other commit added an entry first, in the middle away from the moved one, or last, or deleted an entry that is neither the neighbor nor the reference. In rows of their own, the reference rule (C-2): no conflict when only the place of a reference that is not the neighbor and does not become it differs (mike, zulu, alpha, oscar) | |
| `TestInsertEntryNoSelfConflict` | R-13: a session that created, renamed, moved or deleted the entry, its neighbor or its reference commits without a stale conflict; after a second move the first line's mark is the one compared, and one question is asked | |
| `TestInsertEntryFollowsRename` | AC-10 | |
| `TestInsertEntryReplayMatchesCandidate` | A-7, AC-11, R-14. Rows include: x by the leaf form of `set`, y by the bare form, then a move; x by the leaf form, renamed y, then moved; b deleted, set again, then moved; a committed b moved before a, then copied to c; a deactivated entry `set` created, then a move | |
| `TestInsertEntryMultiKeyList` | AC-12, in plain mode | |
| `TestInsertEntryMultiKeySaved` | AC-12 and A-1 in a session: the draft of two saves and the committed file | |
| `TestInsertEntryOfCreatedEntry` | AC-16 | |
| `TestInsertEntryDiscard` | AC-17 | |
| `TestInsertEntryThenDeleteReference` | AC-18 | |
| `TestInsertEntryResume` | AC-19 | |
| `TestInsertEntrySurvivesDraftAndCommit` | A-1 | |
| `TestInsertEntryKeepsMeta` | A-2 | |
| `TestInsertListCompletion` | AC-14; the rows with the position inside an entry come in Phase 2 | |
| `TestInsertEntryPermission` | R-9 on the SSH model and the web terminal | |
| `TestWebTerminalInsertListEntry` | AC-13 | |
| `TestESPFormFixPlacesAcceptFirst` | AC-20 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| N-A | No numeric input | N-A | N-A | N-A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `insert-list-entry` | `test/editor/commands/insert-list-entry.et` | AC-1, AC-2, AC-3, AC-5 | Passed on Linux on 2026-12-30, in `./le test functional editor`: exit 0 |
| `insert-entry-commit` | `test/editor/session/insert-entry-commit.et` | User story 1, AC-3 | Passed in the same run. It cannot pass on a Mac, where Ze has no firewall backend and refuses every firewall configuration |
| `insert-entry-plain-list-commit` | `test/editor/session/insert-entry-plain-list-commit.et` | AC-4, A-3 | Passed in the same run |
| `insert-entry-draft` | `test/editor/session/insert-entry-draft.et` | User story 2, AC-7, AC-10, AC-19 | Passed in the same run. It cannot pass on a Mac either |
| `insert-entry-plain-list-daemon` | `test/reload/insert-entry-plain-list-daemon.ci` | A-3 on a running daemon: after `commit now` the daemon has promoted the new order to its configuration file and leaves no candidate. A later reload is not covered: it reads the file and never writes it | Passed on the Mac on 2026-12-30, on dd5e04248f: `./le test bgp reload insert-entry-plain-list-daemon`, 1 of 1 |
| `cli-insert-list-entry` | `test/web/cli-insert-list-entry.wb` | AC-13 through the browser terminal | Passed on the Mac on 2026-12-30: `./le test web -v -p cli-insert-list-entry` |
| `firewall-insert-term` | `test/firewall/firewall-insert-term.ci` | AC-3 on a running daemon: the kernel rules stand in the order a, b, c before the commit and c, a, b after it | Passed on Linux on 2026-12-30: 1 of 1 ran, none skipped. It was then moved here from `test/draft/firewall/`, and `TestNFTCheckFilesOfTheSuites` passed with it in this place |

### Interop Tests (Scope: protocol)
N-A: an editor command; no wire-visible change.

### Proof of each criterion
Read in the tests on 2026-12-30. A test marked (new) was written that day, and
`TestInsertEntryLiveConflict` and `TestInsertEntryStandsAsAsked` gained rows. The Go tests are
in `internal/component/cli`, unless another directory is named.

What ran that day:
- On the Mac, the whole editor package, in 12 parts, over the code of dd5e04248f but for one
  guard that was split in two after it: green but for two tests of other work,
  `TestRootChangeViewKeepsTheHintOfAFoldedStatement` and
  `TestChangeViewUnderAPathPlacesTheHint`. On Linux the package was not run whole.
  `TestDeltaInsertEntryCommits`, red before, was removed (C-3).
- On the Mac, green: the tests with `Insert` in their name in the web package, those with
  `Insert`, `Reorder` or `LeafListPrints` in the config package, and
  `TestESPFormFixPlacesAcceptFirst`.
- The functional tests: the Status column of `### Functional Tests`.

| AC | Proof |
|----|-------|
| AC-1, AC-2 | `TestEditorInsertListEntry`, `TestInsertEntryAwayFromTheRoot`, `TestTreeInsertListEntry` (`internal/component/config`), `insert-list-entry.et` |
| AC-3 | `insert-list-entry.et` for the comparison, `insert-entry-commit.et` for the committed order, `firewall-insert-term.ci` (new) for the kernel rules |
| AC-4 | `TestInsertEntryReview`, `TestEditorInsertListEntry` ("session records", one pending change), `insert-entry-plain-list-commit.et`, `insert-entry-plain-list-daemon.ci` |
| AC-5 | `TestInsertEntryRefusals`, `TestInsertNamesTheWrongWord`, `TestInsertEntryUnaddressedLists` |
| AC-6 | `TestInsertFormChosenBySchema`, `TestInsertNamesTheWrongWordOfALeafList` |
| AC-7 | `TestInsertEntryOfSetCreatedEntry` |
| AC-8 | `TestInsertEntryStaleConflict`, `TestInsertEntryReferenceDeletedByBoth`, `TestInsertEntryDiscardNamesCopies` |
| AC-9 | `TestInsertEntryLiveConflict`, `TestInsertEntryColleagueCommitsFirst` (new), `TestInsertEntryKeepsColleagueChange`, `TestInsertEntryMeetsRenameOrCopy`, `TestInsertEntryOfColleaguesNewName` |
| AC-10 | `TestInsertEntryFollowsRename`, `TestInsertEntryBetweenRenames` (`internal/component/config`) |
| AC-11 | `TestInsertEntryReplayMatchesCandidate`, "two moves in a row" |
| AC-12 | `TestInsertEntryMultiKeyList`, `TestInsertEntryMultiKeySaved` (new) |
| AC-13 | `TestInsertEntryPermission` (there and in `internal/component/web`), `TestWebTerminalInsertListEntry` (`internal/component/web`), `cli-insert-list-entry.wb` |
| AC-14 | `TestInsertListCompletion`, `TestInsertCompletionOffersOnlyTargets` |
| AC-15 | Removed (C-3). The refusal: `TestEditorInsertListEntry`, "delta refuses", and `TestDeltaInsertEntryRecordsNothing` (new) |
| AC-16 | `TestInsertEntryOfCreatedEntry` |
| AC-17 | `TestInsertEntryDiscard` |
| AC-18 | `TestInsertEntryThenDeleteReference`, `TestInsertEntryWaitingThenDelete`, `TestInsertEntryDeletedListDropsWaitingMoves` |
| AC-19 | `TestInsertEntryResume`, `insert-entry-draft.et` |
| AC-20 | `TestESPFormFixPlacesAcceptFirst` (`internal/component/ike/engine`). It types the fix and reads the chain that the firewall builds. It does not see the warning go, because the check reads the kernel |
| AC-21 | `TestInsertEntryMovedByAnother`, `TestInsertEntryStandsAsAsked`, `TestInsertEntryNoSelfConflict`, `TestInsertEntryRemadeMovedByAnother` |
| AC-22 | `TestInsertEntryOfRecreatedEntry` |
| AC-23 | `TestInsertEntryRepeatedKey`, plain and session rows; `TestInsertEntryRefusals`, "keyless", for `nlri` |
| AC-24 | `TestInsertEntryNoMoveKeepsPositions` |
| AC-25 | `TestInsertEntryMovedByAnother`, "another commit made the same peer" and "a pending peer that was committed since" |
| AC-26 | `TestInsertEntryOfColleaguesEntry`, `TestInsertEntryOfColleaguesNewName` |

**Why AC-3 has a kernel test of its own.** The steps between the editor and the kernel each
have a proof, and none of them is about a commit whose only change is the order of the terms:

| Step | Its proof | What that proof lacks |
|------|-----------|-----------------------|
| The committed file holds the new order | `insert-entry-commit.et` | the daemon |
| A new order is a change, so the reload delivers it | `TestDiffMapsSeesAListReorder` (`internal/component/config`) | the firewall |
| The delivered order is the order of the terms | `TestParseChainTermOrderFollowsTheOperator` (`internal/component/firewall`) | an `insert` |
| A table that did not change is left alone (`Table.Equal`, `backend.Apply`) | `TestFirewallNFTPreservesUnchangedTopLevelTables` (`internal/plugins/firewall/nft`) | a table that differs in the order of its terms alone |
| The kernel has the rules in the order of the terms | `firewall-large-ruleset-reload.ci` | a reload that keeps the same terms |

A unit test that ends at the delivered map would leave the fourth step open. The new test uses
the fixtures `plugin/session-editor` and `netfilter/nft-check`, which were there already.

## Subsystems changed
- `internal/component/config` - the Tree placement method; the `insert-entry` op, its line, its pending change; the rename merge; the keyless refusal wording
- `internal/component/cli` - the list form of `insert`, its completion and help; the `Editor` move in plain and session mode, and its refusal in delta mode; the mark of a move, the order step in the replay every rebuild uses, and the questions about a move; the pending-change kind mirrored in `contract`
- `internal/component/web` - tests of the terminal; the refusal of a configuration change that the user has no permission for
- `internal/component/ike/engine` - the ESP form fix lines

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | Editor verb; no YANG node |
| YANG validation constraints | No | None |
| YANG custom validators | No | None |
| CLI commands/flags | Yes | The list form of the editor's `insert`, in `internal/component/cli` |
| CLI grammar (keyword before value) | Yes | Action first, keyword before the reference value. `./le cli grammar` does not judge editor verbs (A-5) |
| Editor autocomplete | Yes | AC-14 |
| Functional test for new RPC/API | Yes | The `.et`, `.ci` and `.wb` tests above |
| Pipe completeness | No | The command answers a one-line status, no data output |
| Env var registration | No | None |
| Doctor check for runtime dependencies | No | No runtime dependency |
| Doctor code per problem class | No new code | A refusal and a conflict are answered at the command, and neither outlives it. The existing `doctor-ipsec-esp-form-firewall` keeps its code and phase and gains the fix line of AC-20 |
| Prometheus counters/metrics | No | None |
| BGP family surface (new SAFI / capability / attribute) | No | Not BGP family work |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/configuration.md`, when it lists editor verbs |
| 2 | Config syntax changed? | No | The configuration file syntax is unchanged |
| 3 | CLI command added/changed? | Yes | `docs/guide/config-editor.md`, which `docs/guide/command-reference.md` points at for editor commands |
| 4 | API/RPC added/changed? | No | API sessions gain no operation |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | Yes | `docs/guide/config-editor.md` |
| 7 | Wire format changed? | No | None |
| 8 | Plugin SDK/protocol changed? | No | None |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | No | None |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Searched `docs/comparison.md` and `website/compare/` for reorder and editor entries: no hit |
| 12 | Internal architecture changed? | Yes | `docs/architecture/config/change-file-structural-ops.md`: the op row, the `insert-entry` line in the table of marks, the order step, and the position paragraph for a list that holds a move; `docs/architecture/web-interface.md`, "Per-User Editor": the browser terminal inserts list entries as well as leaf-list members |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No new verb |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `./le spec citation anchors spec plan/post-release/features/spec-config-list-entry-insert.md` at the start of Phase 1; every page it names is checked, and edited where it lists editor verbs or structural ops |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | The leaf-list `insert` text in `docs/guide/config-editor.md` gains a list example beside it; `docs/guide/ipsec.md` shows the `accept-esp` lines |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/configuration.md` | Missing: an entry can be moved in place | 1 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/config-editor.md`, `docs/guide/ipsec.md`, `docs/guide/firewall.md` | The editor guide limits `insert` to leaf-list members; the IPsec page appends `accept-esp` last; the firewall page can name the command that orders terms | 1, 2, 6 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: searched the four directories for "config editor" and "configuration editor"; the two hits describe commit, not entry order | Nothing | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: searched `docs/comparison.md` and `website/compare/` for "reorder" and "config editor" | Nothing | - |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `../wiki/cli.md`, `../wiki/command-reference.md`, `../wiki/configuration-reference.md` | They follow the editor guide | wiki sync |

## Design presentation

### What changes

An operator moves a list entry in one command, in the SSH editor, the console and
the browser terminal: `insert`, the list, the entry, `before` or `after`, the other
entry. The move stays with his other pending changes: it is saved, resumed,
discarded, checked against other users' commits and committed like a rename. On a
list whose order means something, such as firewall terms, `show | compare` shows
the move. On any other list it shows nothing, and the committed file still keeps
the new order.

A saved move is a change like the others in the shared draft: colleagues see the
new order there, and discarding the move puts the entry back. When Ze cannot apply
the move as it was meant, a save says so and goes on, and the commit stops and asks.

### Before and after

1. **Put a firewall term first.** Before: `delete firewall table wan chain input term allow-ssh`, then type every line of the term again, then the terms that must follow it. After: `insert firewall table wan chain input term allow-ssh before drop-all`, and the editor answers that `allow-ssh` now stands before `drop-all`.
2. **`insert` on a list today.** Before: `insert failed: target is not a leaf-list`. After: the entry moves.
3. **A wrong word.** Before: a usage line for leaf-lists. After: `insert firewall table wan chain input term allow-ssh first` is refused, says that a list entry is placed beside another entry, and gives the line to type with the first term's name.
4. **Another user removed or renamed the reference.** Each save goes through with a notice. The commit stops and shows the insert as it was typed, says that `drop-all` is no longer in the configuration, and gives two lines: `discard firewall table wan chain input term allow-ssh`, then the `insert` form to type beside another term. It says that the `discard` also drops your other pending changes to `allow-ssh`. If you made `allow-ssh` in this session, the `discard` removes the term too, and it says to make it again before the `insert`. `commit now force` gives the same answer, because there is no place to put the term.
5. **Another user moved the same entry first.** You typed `insert firewall table wan chain input term allow-ssh before drop-all`, when `allow-ssh` stood after `allow-dns`. Another commit has put it after `allow-ntp`. Your commit stops, shows your insert, says that the term stood after `allow-dns` and now stands after `allow-ntp`, and offers `commit now force` to apply yours or `discard` to keep theirs.
6. **Another user removed the entry yours stood after.** The same insert, but the other commit deleted `allow-dns`. Your commit stops, shows your insert, says that `allow-dns` is no longer in the configuration and that `allow-ssh` now stands after `allow-ntp`, and offers the same two answers. The other commit may also have moved `allow-ssh`, and the order alone cannot tell you, so Ze asks.
7. **`ze doctor` on a firewall that drops ESP.** Before: the fix adds `accept-esp` last and warns that it helps only when no earlier term drops ESP. After: the fix holds the `insert` line that puts it first.
8. **Another user moved only the reference.** You typed `insert firewall table wan chain input term allow-ssh before drop-all`, and another commit has put `drop-all` elsewhere in the chain. Your commit goes through, and `allow-ssh` stands directly before `drop-all`, where that now is. It asks when another term now stands directly before `allow-ssh`, or when a term other than `drop-all` has gone from one side of `allow-ssh` to the other.
9. **You moved a colleague's entry that is not committed yet.** Marie saved a new peer `edge`, and you typed `insert bgp peer edge before core`. The shared draft shows your order. Your commit stops until marie has committed `edge`, and names her. After her commit yours says where `edge` stands now, and that Ze cannot tell whether you saw it there; `commit now force` applies your move.
10. **Tab inside an entry.** Before: after `edit bgp peer mike`, Tab behind `insert` offers nothing that places the peer. After: it offers `before` and `after`, and then the other peers.
11. **Another user moved your term together with the one before it.** The chain was `drop-all`, `allow-dns`, `allow-ssh`, `allow-ntp`, and you typed `insert firewall table wan chain input term allow-ssh before drop-all`. The chain is now `drop-all`, `allow-ntp`, `allow-dns`, `allow-ssh`. Your commit stops, shows your insert, and says that `allow-ssh` still stands after `allow-dns`, but `allow-ntp` stood after it and now stands before it. It offers the two answers of example 5. The other user may have moved only `allow-ntp`: the chain is the same, so Ze asks in that case too, and says what it sees, not who moved what.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| A new `move` verb | D-2 names `insert`, and the verb exists |
| Record a delete and a re-creation | One command would be many pending changes, and another user's edit of the entry would conflict with it |
| Write the entry the moved one stood after into the `insert-entry` line | The digest in the line leads to the whole older text, so the entry before it can be read there. A second record of the same fact, with a form of its own for "stood first" and one for "not committed", would be one more thing to keep right |
| Record only the final order of the list | The commit could not tell which entry the operator moved, nor report a missing reference |
| Take the positions from the editor's candidate tree, as `positionCreatedEntries` does | The shared view also holds other users' saved changes, a resumed session has no such tree yet, and "before a" would be lost when another commit changed the list |
| Run the moves among the other operations, with no order source | A creation runs at the place of its later rename (`planCreations`), so a move would run on a list in another order than the one it was typed on |
| Let `commit now force` leave out a move that no longer fits, with a warning | Every other change that no longer fits is refused even with force, and names the `discard` that drops it. Leaving one out would drop a change the operator typed |
| Compare only the entry directly before the moved one | Another commit that moves the two together would be undone without a question (example 11) |
| Compare only which entries stand before the moved one | A neighbor that is deleted, or an entry placed directly before the moved one, would not be seen. Counting the entries that one text lacks would see them, and would also ask about every entry added first |
| Ask when the place of the reference differs | "Before `drop-all`" still says what the operator wants, and the commit applies it where `drop-all` stands now. An operator who meant that would have to force the commit for nothing. The price is in the reference rule of step 7. C-2 (a), Thomas, 2026-12-29 |
| Take moved entries from the order source and created entries of the same list from the candidate | Two sources for one list write an order nobody typed (Key insights, AC-16) |
| Commit without a question when the entry the moved one stood after is gone | A commit that deletes that entry and moves the other one as well would be overwritten without a word, which the API decision of 2026-12-14 forbids |
| A method on the web editor interface | The browser terminal already runs the typed line in the editor |

### Documents departed from

None today. When it was written, the design departed from "The shape" of
`docs/architecture/config/change-file-structural-ops.md` in two places. The page has changed
with the code since, so the two agree.

**Operations in the draft.** The page said that structural directives exist in change files
only. The draft also lists the saved ones, as `#` lines, the `insert-entry` line among them.
The committed format did not change. This was decided in the marker spec ("A", Thomas
2026-12-27), which changed the page. This spec adds a line to that list and decides nothing
more.

**Positions.** The page said that the copied and renamed destinations of a creation program
take their positions from the candidate tree, in every list. Phase 2 changed that: in a list that holds an `insert-entry` line, those destinations and the moved entries take
their positions from the order source, the committed list with the recorded ops run on it once.
A move is defined beside an entry of the latest committed list, and the candidate does not hold
what another commit added there. With one source for the moved entry and another for its copy,
AC-16 would commit x, t, y, a, b instead of t, y, x, a, b.
`TestInsertEntryNoMoveKeepsPositions` (AC-24) proves that a list with no move keeps the rule
the page had.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | `insert` moves the rules of a policy route in the configuration, but Ze sorts them by their `order` leaf and then by name (`policyroute/config.go`), so the traffic does not follow the move | (a) recommended: a direct fix after this spec lands removes the `order` leaf, and the rules run in the order they are written, as firewall terms do; (b) keep the `order` leaf, and the guide says `insert` does not change which rule runs first | (a). Thomas, 2026-12-27: "then remove order from policy route once insert is done". This spec's reading, not his words: a direct fix after it lands needs no spec of its own |
| C-2 | The chain is `allow-dns`, `drop-unknown`, `allow-ssh`, `accept-esp`. You type `insert firewall table wan chain input term accept-esp before allow-dns`. Before your commit, another commit makes the chain `drop-unknown`, `allow-dns`, `allow-ssh`, `accept-esp`. Does your commit ask? | (a) recommended, and what this spec describes: no. The chain becomes `drop-unknown`, `accept-esp`, `allow-dns`, `allow-ssh`, because the line says "before `allow-dns`". If you meant "first", `drop-unknown` still drops ESP and nothing told you; (b) yes. The commit stops and says that `allow-dns` stood first and now stands after `drop-unknown`. If you meant "beside `allow-dns`", you type `commit now force` for nothing | (a). Thomas, 2026-12-29: "Yes", to a list of four questions of which this was one |
| C-3 | Does this spec build the move for the delta mode, which the sessions of REST, gRPC and gNMI run in (Phase 5)? Those surfaces have no request that moves, renames or copies an entry, so no client could use it | (a) recommended: leave it out. The editor refuses a move in delta mode with an error, so none is lost; (b) build the recorder, the replay and the stale check now, for a request that does not exist | (a). Thomas, 2026-12-30, asked "leave API support out of insert?": "we do not need insert on the REST/gRPC API, so yes to leaving API support out of spec-config-list-entry-insert.md and finishing CLI and web insert locally (no push)". He names REST and gRPC. That gNMI goes with them is this spec's reading: its `Set` runs in the same sessions |

Two facts for C-2:
- `insert` refuses `first` (D-8), so "before the first entry" is the only way to say "first". The `accept-esp` line that `ze doctor` prints is such a case.
- Ze cannot always tell that only the reference was moved. The chain is `allow-dns`, `allow-ssh`, `rate-limit`, and you type `insert ... term allow-ssh after rate-limit`. The chain is then `rate-limit`, `allow-dns`, `allow-ssh`. Either somebody moved `rate-limit` up, or somebody moved both allow terms down on purpose. With (a) your commit asks in neither case, and undoes the second. With (b) it asks in both.

With (a) the line keeps one mark, for the moved entry, and the reference rule of step 7 stands as written.

## Implementation Steps

Each phase is sized at about 60 tool calls and ends with its scoped tests run by the main thread.

1. **Phase: Wiring, Tree and plain mode** -- write the five Wiring Test rows, red first; the Tree placement method; the `Editor` move in plain mode; the list form of `cmdInsert`, its refusals, completion and help; `docs/guide/config-editor.md` and `features/configuration.md`.
   - Tests: `TestTreeInsertListEntry`, `TestEditorInsertListEntry` (plain), `TestInsertFormChosenBySchema`, `TestInsertEntryMultiKeyList`, `TestInsertEntryRepeatedKey` (plain), `TestInsertListCompletion`, `insert-list-entry.et`
   - Verify: the editor test turns green; the main thread runs `./le cli grammar` once (A-5)
2. **Phase: Record, save and commit** -- the `insert-entry` op, its mark and its pending-change kind in every switch; the session write-through; the order source and the reposition step in the shared replay, with `positionCreatedEntries` limited to lists with no move; Tab with the position inside an entry (`completeInsertPath`); the structural-ops page: the op row, the mark and the position paragraph (`### Documents departed from`); `docs/guide/firewall.md`, and in `docs/guide/config-editor.md` the end of the sentence that says a session refuses a move.
   - Starts after: marker spec phases 2 (the lines, `takesBase`, the draft's record), 3 (the rebuild) and 4 (discard and the cleanup after a commit), which land 3 and 4 together. Extends `takesBase`, `refuseOperationBase`, `changeBase`, `applyStructuralOpsAroundEntries`, `creationReplayPlan`, `positionCreatedEntries`. Check A-8 first
   - Until Phase 4, a move that no longer fits stops the commit with the plain replay error, and a move of an entry whose place another commit changed is committed without a question. Phase 4 closes both gaps
   - Tests: `TestInsertEntryLineRoundTrip`, `TestInsertEntryMark`, `TestInsertEntryPendingChange`, the new rows of `TestInsertListCompletion`, `TestInsertEntryReplayMatchesCandidate`, `TestInsertEntrySurvivesDraftAndCommit`, `TestInsertEntryKeepsMeta`, `TestInsertEntryNoMoveKeepsPositions`, the session rows of `TestInsertEntryRepeatedKey`, `insert-entry-commit.et`, `insert-entry-plain-list-commit.et`
   - Verify: AC-3, AC-4, AC-11, AC-14, AC-23, AC-24
3. **Phase: Moves beside creations, renames and deletes** -- creation records for entries `set` created or created again after a delete, by the rule of Transformation Path step 4; the creation plan without moves; `namedPaths`; a delete of the entry or the reference after the move; a move of a colleague's saved entry, which waits for the leaves.
   - Starts after: marker spec phases 2 (the limits on rename merging) and 3 (which keeps `recordImplicitCreation`, `planCreations` and `withoutCommittedSources`). Extends those and `creationIndex`
   - Tests: `TestInsertEntryBetweenRenames`, `TestInsertEntryOfColleaguesEntry` (its save rows), `TestInsertEntryOfSetCreatedEntry`, `TestInsertEntryOfRecreatedEntry`, `TestInsertEntryFollowsRename`, `TestInsertEntryOfCreatedEntry`, `TestInsertEntryThenDeleteReference`, more rows in `TestInsertEntryReplayMatchesCandidate`
   - Verify: AC-7, AC-10, AC-16, AC-18, AC-22
4. **Phase: Questions, discard and resume** -- the rows and the two comparisons of Transformation Path step 7 in `commitSession` and `commitSessionCandidate`, and their notices at save; forced commit; tests of discard and resume, which the rebuild already does (`dropIdleSources` got its case in Phase 2).
   - Starts after: marker spec phase 5 (the questions, the notices, the reader of a committed text by its digest, `contract.Conflict` with its list of changes). Extends `askOwnChanges` with the question about the place (`askMoves`), `unfittingNow` with the one about a move that does not fit (`moveConflict`), and `askColleagues` and `pendingChangesConflict` with the LIVE rows (`withoutSameMove`, `moveWaits`, `insertMeetsEntryMove`). `structuralOpConflicts` judges renames and copies and never sees a move
   - Tests: `TestInsertEntryStaleConflict`, `TestInsertEntryReferenceDeletedByBoth`, the commit rows of `TestInsertEntryOfColleaguesEntry`, `TestInsertEntryOfColleaguesNewName`, `TestInsertEntryLiveConflict`, `TestInsertEntryKeepsColleagueChange`, `TestInsertEntryMeetsRenameOrCopy`, `TestInsertEntryMovedByAnother`, `TestInsertEntryStandsAsAsked`, `TestInsertEntryNoSelfConflict`, `TestInsertEntryDiscard`, `TestInsertEntryResume`, `insert-entry-draft.et`
   - Verify: AC-8, AC-9, AC-17, AC-19, AC-21, AC-25, AC-26
5. **Phase: Delta mode** -- not built, by decision (C-3). No work is left in it. What stays is the refusal of Transformation Path step 8, delivered in Phase 2.
   - Tests: `TestEditorInsertListEntry`, "delta refuses", and `TestDeltaInsertEntryRecordsNothing`. `TestDeltaInsertEntryCommits`, written for this phase and red since, was removed in b096f2acfc, with the approval of an independent test judge that cites C-3. It also stated that an API commit keeps an entry which another session added meanwhile. `TestDeltaInsertEntryRecordsNothing` covers that
6. **Phase: Web, doctor fix and close-out** -- the web terminal and permission tests, the web refusal that names the missing permission (`authorizeWebConfigMutation`, AC-13), and the "Per-User Editor" sentence of `docs/architecture/web-interface.md`; the ESP form fix lines, their comment, `docs/guide/ipsec.md` and the journal row; the daemon test; Critical Review.
   - Starts after: marker spec phase 6, which rewrites the "Per-User Editor" passage. The browser shows a question about a move in the commit modal that spec extends, with no code here
   - Tests: `TestWebTerminalInsertListEntry`, `TestInsertEntryPermission`, `TestESPFormFixPlacesAcceptFirst`, `cli-insert-list-entry.wb`, `insert-entry-plain-list-daemon.ci`
   - Verify: AC-13, AC-20, A-3

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | All four user stories pass end to end |
| Correctness | The list form is chosen from the schema node kind, never from word count or a list name |
| Correctness | The move changes recorded order only: entry contents, metadata and other lists are byte-identical before and after |
| Correctness | A move runs once per rebuild, on a tree made from the committed configuration: no path of this spec writes or repairs a draft in place |
| Correctness | In one list, created and moved entries take their places from one source, never from two |
| Correctness | Both places that are compared come from committed texts, never from the candidate or from a tree an op of the session has changed |
| Correctness | A mark is judged for the moved entry itself, in the change file, behind `# ze-held` and after a resume alike |
| Correctness | A delta session refuses a move before anything changes (C-3) |
| Correctness | Every switch names the op or the kind. In `config`: `isMemberOp`, `isToggleOp`, `SourcePath`, `DestinationPath`, `targetPath`, `PendingChange`, `ConflictPaths`, `Summary`, `parseStructuralOp`, `formatStructuralLine`, `takesBase`, `namedPaths`. In `cli`: `sessionMakes`, `idleSource`, `applyStructuralOps`, `applyMemberOp`, `applyStructuralOpsToMeta`, `structuralOpConflicts`, `toggleBaselineActivation`, `isPlainListReorderChange`, `pendingReviewChanges`, `RenderPendingChanges`, `rebaseCreationOperation`, `writeThroughMemberOp`, `editor_delta_record.go`, `editor_delta_conflicts.go` (three), `model_commands_session.go`, `pendingChangeKey` |
| Correctness | The op's source path is the moved entry, and its reference is in neither the source nor the destination path, so deleting or discarding the reference never drops the move without a word |
| Correctness | No operation line reaches a committed file |
| Naming | In this code "entry move" means rename or copy (`isEntryMove`, `entryMove`, `listEntryMove`). The new op is `insert-entry` and the kind is `insert`; it is never routed through `isEntryMove` |
| Data flow | No web product code changes, but for the text of the permission refusal (`authorizeWebConfigMutation`) |
| Operator errors and doctor codes | Every refusal is an `opererr` error with its fix on the last line; the ESP warning keeps its code (`ai/rules/user-facing-errors.md`) |
| Rule: test changes | Any changed `.wb` or `.et` expectation carries a `ze-test-judge` approval line |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Editor command | `test/editor/commands/insert-list-entry.et` passes |
| Session commit and draft | `insert-entry-commit.et`, `insert-entry-draft.et`, `insert-entry-plain-list-commit.et`, `insert-entry-plain-list-daemon.ci` pass |
| Refusal in delta mode (C-3) | `TestEditorInsertListEntry`, "delta refuses", and `TestDeltaInsertEntryRecordsNothing` pass, and `TestDeltaInsertEntryCommits` is gone |
| Kernel order of a moved term (AC-3) | `test/firewall/firewall-insert-term.ci` passes on Linux |
| Web parity | `TestWebTerminalInsertListEntry` and `cli-insert-list-entry.wb` pass |
| Doctor fix | `TestESPFormFixPlacesAcceptFirst` passes; the journal row is closed |
| Docs | `config-editor.md`, `ipsec.md`, `change-file-structural-ops.md` and `docs/architecture/web-interface.md` describe the list form |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Entry and reference keys are read by the list's key codec and checked to exist |
| Authorization | `config add` on SSH and web, a refused user proven by test, `top insert` included |
| Change file injection | A key holding spaces, quotes, `before` or `after` round-trips through the quote codec without being read as a keyword |
| Fail closed | On every list, a move that cannot be placed, or whose entry has another committed place than the operator saw (step 7, with the limits stated there), stops the commit with a question. A move that cannot be placed is refused with force too, never left out. Force passes the question about the place. A delta session refuses the move itself (C-3) |
| What a question shows | List keys and the insert as typed. A key the schema marks sensitive is masked as in every conflict (`DisplayValueAtPath`), and no digest is shown |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

| ID | Design point | Finding | Outcome | Decided by |
|----|--------------|---------|---------|------------|
| D-2 | Reordering entries | Only delete and re-add reorders; `insert` covers leaf-lists only | `insert <list> <entry> before\|after <entry>` on every keyed list | Thomas, 2026-10-28 |
| D-4 | What a move shows | Plain list order carries no meaning; `ordered-by user` order is behavior | Plain list: no change in compare, committed order still written; `ordered-by user`: a change | Thomas, 2026-10-28 |
| D-7 | The web terminal's `insert` | It once created a keyless entry. Today it runs the editor's `cmdInsert` (`executeTerminalEditorCommand`, `ExecuteConfigCommand`) and only the forms create keyless entries | Settled by the code: the browser gets the list form with no web change | Derived from D-2, read 2026-12-27 |
| D-8 | `first` and `last` | D-2 names before and after only | Refuse `first` and `last` for a list, naming the before/after form | Derived from D-2 |
| D-9 | How a move is replayed | The marker spec's rebuild runs each op once, from the committed configuration. The creation plan still runs a creation at the place of its later rename, so the ops do not run in the order they were typed | Moves run once on an order source, with the creates, deletes, renames and copies and without the toggles and member ops; `RepositionListEntries` carries the result, for the moved and the created entries of that list | This spec, 2026-12-27 |
| D-10 | Two commits that move the same entry | The API decision of 2026-12-14 says an overlapping edit is shown or refused, never overwritten, and list order has no recorded previous value today | The `insert-entry` line says what it was typed against, by the marker spec's mark, and the commit reads the entry's old place in that text. This replaces the design of the same day in which the line itself held the old place (`stood after <entry>`, `stood first`, `stood uncommitted`). The place is the neighbor and which entries stand before the moved one, because the neighbor alone misses a move of the two together (AC-21, example 11). A neighbor that is gone is asked about too | Derived from `docs/architecture/api/architecture.md`, 2026-12-14, and from the ruling on ambiguous changes in `docs/architecture/config/yang-config-design.md`, 2026-12-27 |
| D-14 | A move that no longer fits, and force | The marker spec refuses every change that no longer fits even with force, and names the `discard` that drops it | The same for a move (AC-8). Before, force was to leave it out with a warning | Derived from the marker spec, 2026-12-27 |
| D-15 | Only the place of the reference differs | The operator named a place beside an entry, not a line number. The same list can also come from a move of the entries around the reference | No question: the reference rule of step 7 | C-2, Thomas, 2026-12-29 |
| D-12 | Entries `set` created, or deleted and created again | They have no creation record, so a move that names one finds nothing in a run of the ops | `recordImplicitCreation` writes the missing records before the move, as it does for a rename (Transformation Path step 4, AC-7, AC-22) | This spec, 2026-12-27 |
| D-13 | Several entries under one written key | `rename`, `copy` and `delete` take the entry written first for the typed key, and the repeat for its generated address | `insert` follows them, through the same codec (AC-23) | Derived from `WalkListEntryPath`, read 2026-12-27 |
| D-11 | `ze config insert` from the shell | The shell has `ze config set`, `activate` and `deactivate`, and no `delete`, `copy` or entry `rename` | Not part of this work: the shell does not carry the editor's command language, and `ze config edit` does | Derived from D-2 |

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `error-names-no-fix-command.md` | 2026-11-12 | `espFormOwnedTableAccept` cannot name a command that puts `accept-esp` first (AC-20) |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Owner decision D-2 (Thomas, 2026-10-28): a Junos-style `insert <list> <entry> before\|after <entry>` for every list, `ordered-by user` included, in the editor and in web and gNMI where their command surface carries editor verbs | Delete and re-add only | Order is visible in every printer; it must be changeable |
| Owner decision D-4 (Thomas, 2026-10-28): a plain-list reorder is no change in compare, diffs and prune; an `ordered-by user` reorder is a change | - | Delivered in the printers and comparisons; this spec relies on it |
| A move is one structural op in the change file, `insert-entry` | Delete and re-create; the draft's line order alone | The structural-ops page forbids decomposition, and the change file holds ops, not order, so without the op a commit replays no move |
| One new Tree method to place an entry by name, and the existing `RepositionListEntries` for every replay | A second replay method; `RepositionListEntries` alone | Reposition needs a tree that already holds the order, so it cannot run the operator's command; it can carry the result anywhere, any number of times |
| The order source is built from the committed tree, for a draft as for a commit | The candidate, for the draft or for both | The entry stands beside the reference as the latest committed list has it, and the draft shows what a commit would write |
| In a list that holds a move, created entries take their places from the order source as well | Created entries from the candidate, as in other lists | One list needs one source (AC-16). A list with no move is unchanged (AC-24) |
| A mark for the moved entry, none for the reference | A mark for each | A missing reference is seen without one, and the place of the reference is not compared (C-2) |
| A session's own entry gets no mark, also inside a committed entry | The digest that `changeBase` gives there | "No mark" is what tells the commit that another commit made the same entry (AC-25). An enclosing entry that was removed is seen because the move finds no list |
| Reuse the `insert` verb, chosen by node kind | A new `move` verb | D-2 names `insert`, and the verb already exists |

## Known Limitations
- The rules of a policy route run in the order of their `order` leaf, then by name. Moving one changes the configuration text only. The direct fix that follows this spec removes the `order` leaf (C-1).
- An entry of a keyless list has no address the operator can type, so `insert` refuses it as `rename` and `copy` do. `nlri` under `update` is one.
- A generated address (`edge#1`) follows the written order when a hierarchical file is read again. If such a file is replaced by hand while a session holds a move of `edge#1`, the address can name another entry with the same written key. `rename`, `copy` and `delete` have the same limit.
- A forced commit can write another order than the screen shows when a move stands beside a colleague's uncommitted entry that the session then deletes. You `set` y, `insert` mike after the colleague's x, `delete` x, and force the commit: the screen shows mike, y, and the commit writes y, mike. `docs/architecture/config/change-file-structural-ops.md` ("The shape") describes the case.
- REST, gRPC, gNMI and MCP carry no editor verb (D-2's condition), and their sessions cannot hold a move (C-3). A client reorders by replacing the list.
- The web editor's forms carry no command language; a drag or up/down control there is not part of D-2.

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
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests (`./le test unit pkg path ./internal/component/config/`, the same for `./internal/component/cli/`, `./internal/component/web/` and `./internal/component/ike/engine/`), and the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied: lint fixed rather than disabled, the focused check for the changed behavior run once with its OUTPUT PASTED, and any red named with the one-line reason it is scaffolding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket, a direct fix Thomas ordered (C-1), or left out by his decision (C-3)

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-config-list-entry-insert.md` only, in the same `./le commit create` script (commit A preserves the spec in history)

## Implementation Summary

### What Was Implemented
- `Tree.InsertListEntry` places an entry beside another. `Editor.InsertListEntry` calls it in plain mode, records the move in a session and refuses it in a delta session.
- `insert <list path> <entry> before|after <entry>` in the editor (`Model.cmdInsertEntry`), with its refusals, Tab completion and help. The browser terminal runs the same function.
- The `insert-entry` line of the change file and of the draft, with its mark. The order source (`newEntryOrder`) that a save, a view, a resume, a discard and a commit all use.
- The commit's questions about a move (`askMoves`, `moveConflict`), and the notice at a save.
- The `insert` line in the fix of `doctor-ipsec-esp-form-firewall`, chosen each time the state is read.
- A 403 of the web configuration handlers that names the missing permission.

### Bugs Found/Fixed
- Saved edits lost when deletes, renames and copies were replayed: `d6e38aee25`, covered by the `TestSavedReplay*` and `TestSavedReuse*` tests. The two faults that commit names as owed are fixed since: `dropIdleSources` drops a creation that serves nothing, and a copy keeps what a colleague saved in its source (`dd5e04248f`).
- The warning of a blocked ESP site named a fix that a later firewall commit could make wrong. It now names `ze doctor` (`TestESPFormFastPathAcceptFixFollowsTheAppliedTables`).

### Documentation Updates
- With the code: `docs/guide/config-editor.md`, `docs/guide/firewall.md`, `docs/guide/ipsec.md`, `features/configuration.md`, `docs/architecture/config/change-file-structural-ops.md`, `docs/architecture/config/yang-config-design.md`, `docs/architecture/web-interface.md`, `docs/architecture/testing/ci-format.md`, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`.
- At closure: three passages of `docs/guide/config-editor.md` (the command table, the paragraph about the web CLI page, and the session paragraph about leaf-list members) and the command table of `docs/guide/web-interface.md`. They gave `insert` for leaf-list members only, or not at all.
- `docs/features.md` is generated from `features/*.md` and is in `.gitignore`, so it is in no commit. The copy on disk has the text of `features/configuration.md` about `insert`, which agrees with `insertNotRecorded`.
- `./le doc check all` exits 1 on 2026-12-30. The failure in it is two help texts of other work: the `failure-cause` leaves of `ze-plugin-callback:origin-intake` and `ze-plugin-engine:update-route`. It names no page of this spec.
- Public pages: the feature declaration in `aa92e746b6` and `2fac183fe4`. The website-only and comparison rows hold: a search for `insert`, `reorder` and entry order in `website/` (without `blog/` and `changes/`), `docs/comparison.md` and `website/data/comparisons` found nothing about the editor.
- Wiki pages behind until the next sync: `editor-workflow.md` (its `insert` section and command table give leaf-lists only), `cli.md` (one `insert` line), `backup-and-restore.md` (follows the editor guide).

### Deviations from Plan
- Phase 5, the delta mode, is not built (C-3).
- The mark of a move and the order source replace the first design, in which the line itself held the old place (D-10).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Four passages of two guides still limited `insert` to leaf-list members after the phase that changed the command | A page names a command in more places than the section about it | Closure, a search for the word in `docs/` | Corrected at closure |
| approach | Five of the seven commits of this work carry `Spec-work: config-draft-replay-marker`, and `aa92e746b6` carries no such line | The closure gate finds the files of a spec by that line, so it sees `d6e38aee25` alone | Closure, reading the trailers | The review record names the files of all seven commits |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| `insert` moves an entry of every keyed list | Done | `internal/component/cli/model_commands_insert.go` `Model.cmdInsertEntry` | A keyless or inline list is refused by name |
| Every surface with the editor's command language | Done | `internal/component/web/cli_editor.go` `executeTerminalEditorCommand` | The same producer for SSH, console, `ze config edit` and browser |
| The leaf-list form unchanged | Done | `internal/component/cli/model_commands_edit.go` `Model.cmdInsert` | The schema picks the form |
| D-4: what a move shows | Done | `internal/component/cli/editor_pending_diff.go` `isPlainListReorderChange` | |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 to AC-14 | Done | The table `### Proof of each criterion` | |
| AC-15 | Changed | `Editor.insertNotRecorded` | Removed by C-3. The refusal stays |
| AC-16 to AC-26 | Done | The table `### Proof of each criterion` | AC-20: the test does not see the warning go, because the check reads the kernel |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Every unit test of the plan | Done | `internal/component/cli`, `internal/component/config`, `internal/component/web`, `internal/component/ike/engine` | Each exists under the name listed |
| Every functional test of the plan | Done | The table `### Functional Tests` | Seven files |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/config`, `internal/component/cli`, `internal/component/web`, `internal/component/ike/engine` | Done | The directories of `## Subsystems changed` |
| `internal/component/ike/dataplane` | Changed | Not under `## Subsystems changed`. AC-20 needs it: the fix has to be chosen when the state is read (`espFormFastPath.state`) |

### Audit Summary
- **Total items:** 26 criteria, 4 requirements
- **Done:** 25 criteria, 4 requirements
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (AC-15, by Thomas's decision C-3)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| An operator moves an entry in one command | functional | `insert-list-entry.et`: the new order in both forms of `show`, on Linux, 2026-12-30 |
| The move is saved, resumed and committed | functional | `insert-entry-draft.et` and `insert-entry-commit.et`: the draft lists the line, a later login resumes it, the committed file has the order and no operation line |
| The order of firewall terms reaches the kernel | functional, on Linux | `firewall-insert-term.ci`: a, b, c before the commit, c, a, b after it, three rules each time. 1 of 1 ran, none skipped |
| A plain list keeps the new order although nothing differs | functional | `insert-entry-plain-list-daemon.ci`: the daemon's file has the new order and no candidate is left. It goes red when the promotion skips the write |
| The browser terminal does the same | browser | `cli-insert-list-entry.wb`: term a first before the move, term c first after the commit |
| No commit undoes a colleague's move without a word | unit, two editors on one store | `TestInsertEntryMovedByAnother`, `TestInsertEntryLiveConflict`, `TestInsertEntryColleagueCommitsFirst` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| none | The delta mode was left out by Thomas (C-3). The `order` leaf of a policy route goes in the direct fix he ordered to follow this spec (C-1) | - |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | Not recorded by the closing agent. The main thread records it once the owed commands passed |
| `./le spec review check` | Not run by the closing agent |
| Rounds | 2 |
| Reviewer lenses used | wiring and logic; security, authorization and edge cases; tests and documentation; design documents; Go style |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| docs-1 | ISSUE | The paragraph about the web CLI page said that `insert` takes leaf-list members only | `docs/guide/config-editor.md` | The paragraph names both forms |
| docs-2 | ISSUE | The command table of the browser terminal had no `insert` | `docs/guide/web-interface.md` | A row for it |
| docs-3 | ISSUE | The command table of the editor had no `insert`, and a session paragraph about leaf-list members said "`insert`" for both forms | `docs/guide/config-editor.md` | Two rows, and the paragraph names the member form |

Notes, with no fix:
- code-1: `insert <leaf-list> <value>` with no position answers a usage line, not the three-part refusal. It did so before this spec, and AC-6 keeps that form.
- spec-1: `internal/component/ike/dataplane` is not listed under `## Subsystems changed` (Files from Plan).

### Run 2
The closing agent read the three corrected places again, against `Model.cmdInsert` and `Model.cmdInsertEntry`. docs-1, docs-2 and docs-3 are resolved. 0 BLOCKER, 0 ISSUE. The agent wrote these corrections itself, so nobody else has read them.

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `test/editor/commands/insert-list-entry.et` | Yes | `ls`: 2.9K |
| `test/editor/session/insert-entry-commit.et` | Yes | `ls`: 1.5K |
| `test/editor/session/insert-entry-draft.et` | Yes | `ls`: 2.5K |
| `test/editor/session/insert-entry-plain-list-commit.et` | Yes | `ls`: 1.6K |
| `test/reload/insert-entry-plain-list-daemon.ci` | Yes | `ls`: 3.5K |
| `test/web/cli-insert-list-entry.wb` | Yes | `ls`: 3.7K |
| `test/firewall/firewall-insert-term.ci` | Yes | `ls`: 3.3K, not committed before this closure |
| `website/changes/fragments/config-list-entry-insert.md` | Yes | Written at closure |

### AC Verified (grep/test)
The closing agent ran no test. It read each producing function and each test named here. The runs are those of `### Proof of each criterion`.

| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1, AC-2 | The entry lands beside the reference, the others keep their order | `Tree.InsertListEntry`; `TestTreeInsertListEntry` compares the whole order and the identity of each payload |
| AC-3 | A moved term is a change, down to the kernel | `isPlainListReorderChange` answers false for `UserOrdered`; `firewall-insert-term.ci` |
| AC-4 | A plain list shows no change and commits its order | `isPlainListReorderChange`; `insert-entry-plain-list-daemon.ci` |
| AC-5 | One refusal per case, with the line to type | `cmdInsertEntry`, `insertPathRefusal`; the tests compare the last line and the unchanged content |
| AC-6 | The leaf-list form is as before | `splitMemberInsert`; `TestInsertFormChosenBySchema` |
| AC-7 | Entries that `set` made keep their order | `recordListCreations`; `TestInsertEntryOfSetCreatedEntry` |
| AC-8 | A move that does not fit is refused, with force too | `moveConflict`, `askLostPlace`; `TestInsertEntryStaleConflict`, `TestInsertEntryReferenceDeletedByBoth` |
| AC-9 | Two pending changes at one entry | `withoutSameMove`, `moveWaits`, `insertMeetsEntryMove`; the tests of the proof table |
| AC-10 | Renames around a move stay two | `namedPaths`; `TestInsertEntryBetweenRenames`, `TestInsertEntryFollowsRename` |
| AC-11 | Saving twice moves once | `newEntryOrder` starts from the committed tree; `insertRequireSaved` compares the text of both saves |
| AC-12 | A key of several leaves | `ParseListAddress` on both sides; `TestInsertEntryMultiKeyList`, `TestInsertEntryMultiKeySaved` |
| AC-13 | The browser terminal, and the named permission | `authorizeWebConfigMutation`; `TestWebTerminalInsertListEntry`, `TestInsertEntryPermission` |
| AC-14 | Completion of both forms | `completeInsertPath`, `insertInsideEntry`; `TestInsertListCompletion` |
| AC-15 | A delta session refuses before anything changes | `Editor.InsertListEntry` answers `insertNotRecorded` before it reads the tree; `TestDeltaInsertEntryRecordsNothing` |
| AC-16 | One order source for moved and created entries | `placeMoved`; `TestInsertEntryOfCreatedEntry` |
| AC-17 | A discarded move leaves nothing | `dropIdleSources`; `TestInsertEntryDiscard` |
| AC-18 | A deleted reference keeps its place for the moved entry | `standIn`, `settleWaiting`; `TestInsertEntryThenDeleteReference` |
| AC-19 | A resumed move | `TestInsertEntryResume`, `insert-entry-draft.et` |
| AC-20 | The doctor fix puts `accept-esp` first | `espFormConfigAccept`; `TestESPFormFixPlacesAcceptFirst` types every line |
| AC-21 | Another place now is a question | `askMove`, `changedPlace`, `standsAsAsked`; `TestInsertEntryMovedByAnother` compares the whole text |
| AC-22 | An entry made again holds only what was set since | `TestInsertEntryOfRecreatedEntry` |
| AC-23 | Several entries under one written key | `TestInsertEntryRepeatedKey`, in plain mode and in a session |
| AC-24 | A list with no move keeps its rule | `orderMadeEntries` skips only the lists of the order source; `TestInsertEntryNoMoveKeepsPositions` |
| AC-25 | Another commit made the entry, or a pending one was committed | `placeProblem`; two subtests of `TestInsertEntryMovedByAnother` |
| AC-26 | A colleague's pending entry | `runWaitingMoves`; `TestInsertEntryOfColleaguesEntry` |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Editor `insert` of a peer, then `show` | `test/editor/commands/insert-list-entry.et` | Yes: types the line and matches the order in two forms |
| Session move, commit, reload | `test/editor/session/insert-entry-commit.et` | Yes: reads the `insert-entry` line, commits, reopens |
| Web terminal, a firewall term | `test/web/cli-insert-list-entry.wb` | Yes: with a control before the move |
| A delta editor | No request reaches it (C-3) | `TestEditorInsertListEntry`, "delta refuses" |
| The change-file line | `test/editor/session/insert-entry-draft.et` | Yes, and `TestInsertEntryLineRoundTrip` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestInsertEntrySurvivesDraftAndCommit`, `TestInsertEntryMultiKeySaved` |
| A-2 | confirmed | `applyStructuralOpsToMeta` skips a move; `TestInsertEntryKeepsMeta` |
| A-3 | confirmed | `insert-entry-plain-list-daemon.ci` |
| A-4 | confirmed | `WalkListEntryPath` decides in `cmdInsert`; `TestInsertFormChosenBySchema` |
| A-5 | confirmed | The run of `./le cli grammar` that `### Assumptions` records |
| A-6 | confirmed | The reading that `### Assumptions` records, and `executeTerminalEditorCommand` |
| A-7 | confirmed | `TestInsertEntryReplayMatchesCandidate`. The limit beside a colleague's pending entry is in Known Limitations |
| A-8 | confirmed | The reading that `### Assumptions` records, and `ownChanges.textOf` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Feature declaration: `insert`, and no request in REST, gRPC and gNMI | `cmdInsertEntry`, `insertNotRecorded` | Yes |
| Editor guide, "Moving a list entry": both refusal texts and their fixes | The strings that `TestInsertEntryStaleConflict` and `TestInsertEntryMovedByAnother` compare | Yes |
| IPsec guide: the four fix lines, `accept-esp-2`, a chain with no term | `espFormConfigAccept`, `espFormChooseAcceptTerm` | Yes |
| Structural-ops page: the op row, the mark row, the order source, the questions | `takesBase`, `newEntryOrder`, `settleWaiting`, `askMoves` | Yes |
| Authorization guide: `insert` needs `config add` | `TestInsertEntryPermission` | Yes |
| No comparison page | `grep` for `insert` and `reorder` in `website/data/comparisons`, `website/compare`, `docs/comparison.md`: no hit | Yes |
