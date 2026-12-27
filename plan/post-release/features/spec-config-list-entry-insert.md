# Spec: config-list-entry-insert

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli |
| Priority | P3 |
| Subsystem | config-cli |
| Release reason | An absent capability, not incorrect behavior: today an operator reorders list entries by delete and re-add, which works and loses nothing. `plan/README.md` puts an additional capability in `post-release/features/`. The printers and the comparison rules it relies on are delivered (`docs/architecture/config/syntax.md`) |
| RFC gaps | - |
| Depends | - |
| Phase | 1/6 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-27 |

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
| Web CLI terminal and `POST /cli` (`internal/component/web`) | Yes: `executeTerminalEditorCommand` hands the typed line to `Editor.ExecuteConfigCommand`, which runs the same `Model.cmdInsert` | Nothing in web code. A handler test and a browser test prove the list form there |
| REST, gRPC and gNMI config sessions (`internal/component/api` `ConfigSessionManager`, `internal/component/gnmi` `Set`) | No: `ConfigEditor` offers set, delete, diff and commit, and no rename, copy or insert | No command. The delta mode these sessions run in still owes the move at the `Editor` level (AC-15) |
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
  → Constraint: a move is one structural op line with the metadata prefix, never decomposed into leaf deletes and creates; the recorded intent is never rewritten to suit a replay
  → Constraint: structural directives exist in change files only; the draft and the committed set-meta file show a move as line order alone
  → Constraint: `PendingChange` exists in `config` and `cli/contract` with identical fields; a new kind is added to both or the cast loses it
  → Constraint: list position is restored after replay by `positionCreatedEntries`, from the candidate tree. In a list that holds a move this spec takes every position from the order source instead (`### Documents departed from`); a list with no move keeps the page's rule
  → Constraint: the page's op table gains the `insert-entry` row, and its position paragraph the case of a list that holds a move, in Phase 2
- [ ] `docs/architecture/config/syntax.md` - list order, printers, comparison
  → Decision: every printer writes entries in recorded order, and only an `ordered-by user` reorder is a change in a comparison
- [ ] `docs/architecture/config/yang-config-design.md` - editor sessions, delta sessions
  → Constraint: a session's changes are adopted whole with `resume session`; a recorded move is adopted with them
- [ ] `docs/architecture/web-interface.md` - the web terminal runs the CLI model's command producers
  → Decision: `insert` in the browser is the editor's `insert`; nothing is implemented twice
- [ ] `docs/architecture/api/architecture.md` - API sessions commit recorded changes onto the latest committed configuration
  → Constraint: an edit that records nothing is lost at an API commit, so every `Editor` mutator records in delta mode
  → Constraint: what another commit changed is never overwritten without a word. An editor shows it and asks; an API session is refused
- [ ] `docs/guide/config-editor.md` - the editor guide
  → Constraint: gains the list form, its conflicts and the D-4 note in the phase that delivers the command
- [ ] `docs/contributing/ze-go-style.md` - precondition for the implementing agent's first Go edit

**Key insights:**
- The Tree records entry order in `listOrder`; a move reorders that slice and changes no entry content. `MetaTree` holds no order.
- `Tree.RepositionListEntries` restores chosen keys to the positions another tree gives them. It is the replay step this spec reuses; it cannot place an entry before or after another by name, so one new Tree method does that.
- Replaying a sequence of moves twice does not give the same order: with a, b, c, the moves `a after b` then `b after c` give a, c, b, and replaying both on a, c, b gives c, b, a. `SaveDraft` replays every recorded op on the draft at each save, and every commit saves first, so an "already in place" check per move is not enough.
- A created entry and a moved entry of one list cannot take their places from two different trees. Committed a, b; the session creates y, moves it before a and copies it to x; another commit puts t first. Places from the candidate for x and from the order source for y give x, t, y, a, b, which nobody typed. In a list that holds a move, one source places both.
- The web terminal needs no code: D-7 is settled by the code.

## Current Behavior (MANDATORY)

**Source files read:** (re-audited 2026-12-27; symbols, not lines)
- [ ] `internal/component/config/tree.go`
  → Constraint: `AddListEntry` appends to `listOrder`; `RenameListEntry` keeps the position; `CopyListEntry` places the copy right after the source; `RemoveListEntry` drops the key; `RepositionListEntries` moves chosen keys after their nearest surviving unchosen predecessor in a source tree, and leaves every other key's relative order alone
  → Constraint: `InsertMultiValue` with `InsertFirst`, `InsertLast`, `InsertBefore`, `InsertAfter` is leaf-lists only
- [ ] `internal/component/config/tree_restore.go` - `RestoreListEntry` already calls `RepositionListEntries` to put one entry back where another tree has it
- [ ] `internal/component/config/meta.go` - `RenameListEntry` and `CopyListEntry` rebase subtrees; `SessionEntriesOrdered` takes the order from a Tree the caller passes
- [ ] `internal/component/config/list_key.go` - `WalkListEntryPath` and `ResolveListEntryTarget` read an entry address from the front of the words and report where it ends; an entry of a keyless list, or under one, is refused by name
- [ ] `internal/component/config/change_file.go` - 13 `StructuralOpType` values; `parseStructuralOp`, `formatStructuralLine`, `SourcePath`, `DestinationPath`, `targetPath`, `StructuralOp.PendingChange`, `PendingChange.ConflictPaths`, `PendingChange.Summary`
  → Constraint: `formatStructuralLine`, `PendingChange` and `ConflictPaths` panic on an unknown op or kind; `parseStructuralOp` answers "not an op" for an unknown token
  → Constraint: `CoalesceRenameOps` merges two renames of one entry into the first one's place, and does not merge when the file holds a create-entry op
- [ ] `internal/component/cli/editor_commands.go` - `RenameListEntry`, `CopyListEntry` and `InsertLeafListValue` each split three ways: session write-through, delta recorder, plain tree
- [ ] `internal/component/cli/model_commands_edit.go` - `cmdInsert` reads the position from the end of the words and refuses a target that is no leaf-list (`errInsertFailedTargetIsNotA`); `listEntryMove` reads an address with `resolveListTarget` and expects `to` where the address ends
  → Constraint: `insert` for a list reads `before` or `after` where the entry address ends, as `listEntryMove` reads `to`, so a key spelled `before` stays exact
- [ ] `internal/component/cli/completer.go` - `cmdInsert` completes with `completeSetPath`, which knows no position keyword; `editor_help.go` says "Insert into a leaf-list at position"
- [ ] `internal/component/cli/editor_draft.go` - `writeThroughStructuralOp`, `SaveDraft`, `applyStructuralOps`, `applyStructuralOpsAroundEntries`, `applyReplayOpsAroundEntries`, `memberOpWaitsForEntries`, `applyMemberOp`, `applyStructuralOpsToMeta`, `pendingChangesConflict`, `isEntryMove`
  → Constraint: `SaveDraft` orders its work as ops, leaf edits, held member ops, then `positionCreatedEntries`, and keeps the ops in the change file until the commit
  → Constraint: an entry created by the leaf form of `set` (`set <list> <key> <leaf> <value>`) has no create-entry record; it exists only once the leaf edits are applied. The bare form (`set <list> <key>`) records one already
  → Constraint: in a strict run `applyToggleOp` and `applyMemberOp` fail on an absent target, and they wait for the leaf edits because `set` may create that target; creates, deletes, renames and copies run before the leaf edits
- [ ] `internal/component/cli/editor_create_entry.go` - `planCreations` rewrites a creation program under its final name and moves it to the rename's place; `positionCreatedEntries` then gives the created, copied and renamed destinations the positions the editor's candidate tree holds; `structuralOpConflicts` checks renames on a working copy; `rebaseCreationOperation` rewrites the key of a delete-entry and the parent path of every other op
- [ ] `internal/component/cli/editor_commit.go` - `commitSession` and `commitSessionCandidate` write whenever the session holds an entry or an op, and compare no trees first; `memberOpConflicts`, `memberOpStaleConflict`, `insertSummary`, `memberOpFix` report a stale member insert; `structuralOpUnderDiscard` drops an op when its source or destination path is under the discarded path; `reloadSessionView` rebuilds the view from the draft and the change file
- [ ] `internal/component/cli/editor_discard_saved.go` - `discardSavedSessionPath` restores leaf values in the draft and returns early when no leaf edit is affected, so it restores no list order
- [ ] `internal/component/cli/editor_pending_diff.go` - `unchangedPlainListReorders` hides a plain-list delete and re-create that changes nothing; `toggleBaselineActivation` refuses an op type it does not name
- [ ] `internal/component/cli/editor_leaflist.go` - `addedMembersAsInserts` turns members the session added by `set` into recorded inserts ahead of a positional insert: the precedent for recording what `set` created
- [ ] `internal/component/cli/editor_delta.go`, `editor_delta_record.go`, `editor_delta_conflicts.go` (commit b4417a4eca) - the third editor mode. `EnableDeltaTracking` is called only by `internal/component/api/config_session.go` `ConfigSessionManager`, for REST, gRPC and gNMI. `prepareDeltaCommit` re-reads the latest committed configuration and replays only `deltaMeta` entries and `deltaOps`, through `applyStructuralOpsAroundEntries`; with nothing recorded the commit is a no-op and the working tree is thrown away. `deltaStaleConflicts` reports what another commit changed
  → Constraint: no move reaches this mode through today's API surfaces, because `ConfigEditor` has no such method. The `Editor` method still needs a delta branch, or a future caller loses the move without a word
- [ ] `internal/component/web/cli_editor.go`, `cli_terminal.go`, `editor.go` - `executeTerminalEditorCommand` sends `verbInsert` to `EditorManager.ConfigCommand` and `Editor.ExecuteConfigCommand`; `terminalAuthCommand` reads `cli.ConfigPermission`, the table the SSH editor reads, where `cmdInsert` maps to `config add`
- [ ] `internal/component/cli/contract/contract.go`, `internal/component/web/recovery_blocked_editor.go`, `cmd/ze/hub/editor_adapter.go` - the web editor interface. `insert` for leaf-lists reaches the editor through `ExecuteConfigCommand` and has no method there; `recoveryBlockedEditor.ExecuteConfigCommand` already refuses it with the recovery reason
- [ ] `internal/component/ike/engine/doctor_esp_form_fast_path.go` - `espFormOwnedTableAccept` prints editor lines that append `accept-esp`, and its comment waits for this spec to place it first
- [ ] `internal/plugins/policyroute/config.go` - sorts the rules of a policy route by the `order` leaf, then by name; their position in the configuration decides nothing until the `order` leaf is removed, in a direct fix after this spec lands (C-1)

**Behavior to preserve:**
- The leaf-list `insert` form, its change-file line and its conflicts.
- `rename` keeps the position, `copy` places the copy after the source.
- Committed and draft file formats: no structural directive outside the change file.
- D-4: a move on a list that is not `ordered-by user` prints no line in `show | compare`.
- `insert` needs the `config add` permission on every surface.

**Behavior to change:**
- `insert <list path> <entry> before|after <ref>` moves an existing entry, in the SSH editor and the web terminal, in plain, session and delta mode.
- The per-user change file records the move as one `insert-entry` line; drafts and commits apply it.
- The ESP form warning names the `insert` line that puts `accept-esp` first.

## Existing Mechanisms (MANDATORY)

Drawn from the Current Behavior reading above; each row names the mechanism the move reuses.

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec |
|-----------|------------------------------------------|--------------------|-----------|
| List entry order in the Tree | `internal/component/config/tree.go` `listOrder`, `RenameListEntry`, `CopyListEntry` | Records entry order; nothing places an entry beside another by name | Extends: one method places an existing entry before or after another and changes no content |
| Position restore | `internal/component/config/tree.go` `RepositionListEntries`; `internal/component/cli/editor_create_entry.go` `positionCreatedEntries` | Gives chosen keys the positions a source tree holds, after replay | Extends: every replay places the moved entries with this same method; no second restore method is added. `positionCreatedEntries` leaves a list that holds a move to the order step, which places the created entries of that list too; every other list keeps today's rule |
| Entry address codec | `internal/component/config/list_key.go` `WalkListEntryPath`, `ResolveListEntryTarget` | Reads an entry address and where it ends, refuses keyless lists | Extends: the entry and the reference are read by it, with a refusal that says "moved" |
| The editor's `insert` verb | `internal/component/cli/model_commands_edit.go` `cmdInsert`, `listEntryMove`; `completer.go`; `editor_help.go` | Leaf-list form only | Extends: the same verb takes the list form when the path names a list entry; no new verb |
| Three-way editor mutators | `internal/component/cli/editor_commands.go` `RenameListEntry`, `CopyListEntry` | Session write-through, delta recorder, or plain tree | Extends: the move joins them with the same split |
| Change-file structural ops | `internal/component/config/change_file.go` `StructuralOpType`, `StructuralOp` | One line per rename, copy, member insert, toggle, creation or delete | Extends: one `insert-entry` line, one `insert` pending-change kind in `config` and `cli/contract` |
| Recording what `set` created | `internal/component/cli/editor_leaflist.go` `addedMembersAsInserts` | Records session-added members as inserts before a positional insert | Extends to list entries: a new recording step writes the existing create-entry op ahead of a move. `writeThroughCreate` and `deltaCreate` cannot write it, because they stop when the candidate already holds the entry |
| Stale member insert | `internal/component/cli/editor_commit.go` `memberOpStaleConflict`, `insertSummary` | Names the insert as typed, what is gone, and the fix | Extends: the same three parts for a list entry |
| Delta recording and replay | `internal/component/cli/editor_delta_record.go` `deltaRename`, `editor_delta.go` `prepareDeltaCommit`, `editor_delta_conflicts.go` `deltaStaleConflicts` | Records in memory, replays on the latest committed configuration | Extends: one recorder beside `deltaRename`; replay and the stale check are the shared ones |
| Web terminal | `internal/component/web/cli_editor.go` `executeTerminalEditorCommand` | Runs the CLI model's `insert` | Does not change: tests only |
| ESP form fix lines | `internal/component/ike/engine/doctor_esp_form_fast_path.go` `espFormOwnedTableAccept` | Appends `accept-esp` last | Extends: adds the `insert` line |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "Structural directives exist in change files only." | agrees | The `insert-entry` line is written to the change file alone; draft and committed file show the move as line order |
| `docs/architecture/config/change-file-structural-ops.md` | Why not decompose into leaf edits | `// Design:` page of `change_file.go` | "A rename counts as exactly one pending change in the diff and count UI." | agrees | A move is one line and one pending change too, never a delete and a re-creation |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "program take their positions from the candidate tree." | departs | In a list that holds a move, the created, copied and renamed destinations take their positions from the order source, with the moved entries. In a list with no move the page's rule stands. See `### Documents departed from` |
| `docs/architecture/web-interface.md` | Per-User Editor | primary design doc of `internal/component/web` | "leaf-list insertion, list-aware navigation, display options, session visibility" | agrees | The browser keeps running the CLI model's `insert`; Phase 6 adds list entries to this sentence |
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
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "commits its recorded changes (delta against its starting configuration), never its whole candidate snapshot" | agrees | Delta mode records the move and replays it on the latest committed list (AC-15). When another commit changed the place of the moved entry, by moving it, or by moving, removing or adding the entry before it, a delta commit is refused, and the editor shows the difference and asks for a forced commit as the confirmation (AC-21) |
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
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `web/auth.go` | "show its toast to an authorized viewer of the affected device" | agrees | No toast is added; the web part is tests |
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
4. Session mode: missing creation records are written first, then one `insert-entry` op is written to the change file and applied to the candidate tree. Delta mode records the same ops in memory. The rule for the creation records:
   - It covers every entry of that list which the candidate holds, under which this session holds a change, and which a run of the recorded ops on the committed list does not produce. An entry deleted and then created again by `set` is one of them.
   - Each gets a create-entry record under the name it was created with. The record stands after any delete of that key, ahead of the first op that names the entry, and in the order the candidate shows the created entries.
   - Afterwards a strict run of the session's ops on the committed list gives the entries and the order the candidate shows for this session.
   - An entry that only another session's saved changes hold is not recorded here. A move beside it is a stale conflict until that session commits, because the reference is absent. A move of it is a stale conflict before that commit, because the entry is absent, and after it, because the entry was not committed when the move was typed (step 7); `commit now force` then applies the move.
5. Replay, in three steps that every commit, candidate and view rebuild shares:
   - (a) The ops other than moves, the leaf edits, the held toggles and member ops, and `positionCreatedEntries` run as today, except that `positionCreatedEntries` leaves a list that holds a move to step (c).
   - (b) An order source is built: a copy of the committed tree on which the session's create, delete, rename, copy and move ops run once, as recorded and in recorded order. Toggles and member ops are skipped: they change no list order, and their target may exist only after the leaf edits.
   - (c) In each list that holds a move, `RepositionListEntries` gives the moved entries and every entry the session created or copied there, under their final keys, the positions the order source holds. A copy of a committed entry counts as created there.
   - A commit stops on an op of step (b) that finds nothing to act on (step 7). A view rebuild skips that op, so the session still opens and its commit reports the conflict.
6. `SaveDraft` runs step (c) with the editor's candidate tree as the order source, so saving again changes nothing.
7. Two things are a stale conflict: a move whose entry or reference is absent at its turn in step 5b, and a move of an entry whose committed place another commit changed. For the second:
   - The op records the entry that stood directly before the moved one in the committed configuration when the move was typed, under its committed name. In delta mode that is the configuration the session started from. The record has three forms: a key, stood first, or not committed.
   - The moved entry is found there under its committed name, traced back through the session's own renames. The candidate is never read for the record, so an entry only this session created, renamed or moved is never the neighbor, and a session never conflicts with itself. A second move of one entry keeps the first record.
   - At commit, before any op of the session runs, the entry now directly before the moved one in the latest committed list is compared with the record. Any difference is the conflict: the entry was moved, its neighbor was moved, another entry was placed between them, the neighbor was deleted or renamed, or an entry that stood first is first no more, or the reverse.
   - When the recorded neighbor is gone, the conflict says that entry is gone and where the moved entry stands now.
   - An entry the session created has no committed place, so no neighbor is compared. If the latest committed list holds its key, another commit created the same entry, and that is a conflict too, unless this session itself freed that key by a rename or a delete.
   - A moved entry the session deleted afterwards is not compared: no place is left to write.
   - The editor offers `commit now force`, which applies the insert, or `discard`. A delta commit is refused, force or not.
8. The draft and the committed set-meta file print the new order.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Editor ↔ change file | One structural op line | Yes (`parseStructuralOp`, `formatStructuralLine`) |
| Change file ↔ draft / commit | `applyStructuralOpsAroundEntries` and `applyReplayOpsAroundEntries` | Yes (`editor_draft.go`) |
| Delta record ↔ API commit | `prepareDeltaCommit` through `applyStructuralOpsAroundEntries` | Yes (`editor_delta.go`) |
| Web terminal ↔ editor | `ExecuteConfigCommand` with the typed line | Yes (`cli_editor.go`, `editor_transport.go`) |

### Changed-Wire Census

**Search evidence:** searched `internal/`, `cmd/` and `test/` on 2026-12-27 for `StructuralOpType` constants, `parseStructuralOp`, `formatStructuralLine`, `SerializeChangeFile`, `ParseCandidateChangeFile`, `readChangeFile`, and the literals `insert-member` and `create-entry`. Positive control: `insert-member` is written by `formatStructuralLine` and read by `parseStructuralOp`. The literals `insert-entry` and `move-entry` have no hit in Go code, so the token is free.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Per-user change file, `insert-entry` line | writer | `internal/component/config/change_file.go` `formatStructuralLine`, called by `SerializeChangeFile` from `Editor.writeChangeFile` and `DiscardSessionPath` | One case per op type, panic on an unknown one | Adds one line form: list, entry, `before` or `after`, reference, and the neighbor the entry stood after in the committed configuration, under its committed name (or that it stood first, or that the committed configuration did not hold it). Every existing line is unchanged |
| Per-user change file, `insert-entry` line | reader | `internal/component/config/change_file.go` `parseStructuralOp`, called by the change-file parser behind `Editor.readChangeFile` and `ParseCandidateChangeFile` (`editor.go`) | Switch on the first word | Adds one case; an older build reads the line as no op and refuses the file by its ordinary parse error, so no build applies half a session. No released build exists |
| Draft and committed set-meta file | writer | `internal/component/config` `SerializeSetWithMeta` | Prints entries in `listOrder` | Preserved: line order alone carries the move |
| Draft and committed set-meta file | reader | `internal/component/config` `SetParser.ParseWithMeta` | Entries are added at first mention | Preserved |

### Integration Points
- `Tree` gains one placement method beside `RenameListEntry` and `CopyListEntry`.
- `Editor` gains one move method beside them, with the same three-way split.
- `applyStructuralOps` gains the case; `applyStructuralOpsAroundEntries` and `SaveDraft` gain the order step after `positionCreatedEntries`, which skips the lists that step places.
- `contract.Editor`, `EditorManager`, `recoveryBlockedEditor` and `editorAdapter` gain nothing: the command line carries the move.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Same editor and change-file path as `rename` and `copy` |
| No unintended coupling (components stay isolated) | Yes | Web code is unchanged; the IKE engine prints a command and imports nothing new |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses the verb, the key codec, the create-entry record, `RepositionListEntries` and the member-insert conflict shape |
| Zero-copy preserved where applicable (refs, not copies) | Yes | The order source copies a tree only when the session holds a move; no packet path is touched |
| Registration over hardcoding, outbound | Yes | No new verb or command |
| Registration over hardcoding, inbound | Yes | The schema node kind selects the form, never a list name. The op joins the switches listed in Critical Review, which panic or refuse on an unknown op |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The set-meta draft and committed file reproduce any recorded order on parse, for every list kind | Read: `ListEntryKeys` (`internal/component/config/serialize.go`) prints recorded order in every form, and set lines add an entry at first mention; `docs/architecture/config/syntax.md` "What a reader receives". Not run on a moved list | A move is lost by a draft save or a commit | `TestInsertEntrySurvivesDraftAndCommit` (save, reload, compare order) | unvalidated |
| A-2 | `MetaTree` holds no entry order, so a move needs no metadata change | Read: `SessionEntriesOrdered` and `applyStructuralOpsToMeta` take the order from a Tree argument; `MetaTree.RenameListEntry` and `CopyListEntry` move subtrees by key only | Blame or session views show the old order | Reading; `TestInsertEntryKeepsMeta` guards it | confirmed |
| A-3 | The commit writes the file when only the order changed, although D-4 makes `show \| compare` empty for a plain list | Session mode read: `commitSession` and `commitSessionCandidate` stop only when the session holds no entry and no op, and compare no trees. Plain mode read: `save` stops only when the editor is not dirty. Not known by reading: whether a daemon promotes the staged candidate when its reload finds nothing to apply | A move on a plain list is accepted, then not committed | `test/editor/session/insert-entry-plain-list-commit.et` for the write; `test/reload/insert-entry-plain-list-daemon.ci` for the promotion | unvalidated |
| A-4 | Resolving the words as a list entry or as a leaf-list is unambiguous for every schema path | `WalkListEntryPath` reports an entry only when the address ends at one; `resolveLeafListValue` | A leaf-list insert is read as a move or the reverse | `TestInsertFormChosenBySchema` over a list, a leaf-list, and a leaf-list inside a list entry | unvalidated |
| A-5 | The editor verbs are outside the command registry `./le cli grammar` checks | Read: `internal/component/command/grammar` `CheckNode` walks `command.Node` trees, and no `insert` appears under `internal/component/command`; the editor dispatch is `dispatchCommandWords` in `model_commands.go` | The grammar gate refuses the new form | `./le cli grammar`, run once by the main thread after Phase 1 | unvalidated |
| A-6 | The browser has no separate keyless `insert <path>` | Read: no caller of `EditorManager.CreateEntry` is a terminal verb; `handler_config_entry.go` and `handler_inline_list.go` (the forms) are its only callers, and `executeTerminalEditorCommand` sends `insert` to the CLI model | Two meanings of one verb | Reading; `TestWebTerminalInsertUsesCLIOrdering` already runs the editor's `insert` in the browser terminal | confirmed |
| A-7 | Running a session's create, delete, rename, copy and move ops once, as recorded, on a copy of the configuration it started from gives the order the operator sees | Each op was applied to the candidate in that order when it was typed; entries `set` created, or created again after a delete, are recorded before the first op that names them (Data Flow step 4); toggles and member ops change no list order | A commit writes another order than the editor shows | `TestInsertEntryReplayMatchesCandidate`, a table of op sequences comparing the committed order with the candidate order | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A move whose entry or reference another session deleted or renamed commits against a missing key | Commit pre-scan test | Stale conflict naming the insert as typed, what is gone and the fix (AC-8), in session and delta mode |
| R-2 | Two users move the same entry to different places | Live conflict test | Two `insert` changes of one entry path with different values conflict (`pendingChangesConflict`, the same-path branch) (AC-9). The new kind is not an `isEntryMove` kind, so a leaf edit below the entry stays free of conflict |
| R-3 | The rename merge breaks a move typed between two renames of one entry | `TestInsertEntryBetweenRenames` | `CoalesceRenameOps` rewrites the key in the moves it merges across (AC-10) |
| R-4 | `positionCreatedEntries` or the creation plan undoes or reorders a move | `TestInsertEntryOfCreatedEntry` | Moves are left out of the creation plan. In a list that holds a move, created and moved entries are placed together, from the order source (AC-16); a list with no move keeps today's rule (AC-24) |
| R-5 | A second save drifts, because a move sequence is not repeatable | Repeated `SaveDraft` test with two dependent moves | The draft takes positions from the candidate tree, never by running the moves again (AC-11) |
| R-6 | Multi-key lists: token boundaries are ambiguous | Multi-key unit test | The key codec reads both addresses (AC-12) |
| R-7 | A saved move survives its own discard, because the draft carries order without an owner | Discard test after a save | Discard rebuilds the order source from the moves the session still holds, and `RepositionListEntries` places the entries of the discarded moves with the entries still moved (AC-17) |
| R-8 | On a plain list the operator sees no diff after a move and believes it did nothing | User report | The status line states the new position and the guide documents D-4 |
| R-9 | Permission: a surface lets a user move an entry he may not edit | `TestInsertEntryPermission` | `insert` keeps `config add` in the one table SSH and web read. Settled by reading `configPermissions` and `terminalAuthCommand` |
| R-10 | A session deletes the reference it inserted beside, and the commit reports a conflict nobody else caused | `TestInsertEntryThenDeleteReference` | The delete runs after the move in the order source. In delta mode the delete of a session-created entry keeps its create record while a move names it (AC-18) |
| R-12 | A commit undoes, without a word, the place another commit gave the same entry | `TestInsertEntryMovedByAnother`, `TestDeltaInsertEntryStale` | The recorded neighbor makes it a stale conflict in all three commit paths, a neighbor that is gone included (AC-21) |
| R-13 | A session conflicts with its own renames, creations or deletes | `TestInsertEntryNoSelfConflict` | Both sides of the comparison are committed configurations, read before any op of the session runs (Data Flow step 7) |
| R-14 | Building the order source fails on a toggle or a member op whose target only `set` creates | `TestInsertEntryReplayMatchesCandidate`, a row with a deactivated entry `set` created | The order source runs only ops that change which entries exist or where they stand |
| R-11 | An operator inserts a policy-route rule and expects the routing to change | An operator reports it between the two changes | The `order` leaf is removed right after this spec lands (C-1); until then Known Limitations says what decides the order there |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Entry order of one list; for an `ordered-by user` list (firewall terms) that is evaluation order, so a wrong move changes forwarding behavior |
| How is it reverted? | Revert the phase commits; no change file carries an `insert-entry` line before this lands |
| Who else touches this path? | `spec-api-config-session-commit-conflicts` (closed in `21e7d79846`) works on the delta mode files; its commits landed first. Any other spec editing `editor_draft.go`, `editor_commit.go` or `editor_create_entry.go` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Editor `insert bgp peer zulu before alpha`, then `show` | → | `cmdInsert` → `Editor` move → `Tree` placement → printer | `test/editor/commands/insert-list-entry.et` |
| Session editor move, `commit`, reload | → | change file `insert-entry` → order source → `RepositionListEntries` → set-meta file | `test/editor/session/insert-entry-commit.et` |
| Web terminal `insert` on a firewall term | → | `executeTerminalEditorCommand` → `ExecuteConfigCommand` → `cmdInsert` | `TestWebTerminalInsertListEntry` |
| Delta session move, then `CommitDelta` | → | delta recorder → `prepareDeltaCommit` → shared replay | `TestDeltaInsertEntryCommits` |
| Change-file line round trip | → | `insert-entry` parse and serialize | `TestInsertEntryLineRoundTrip` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Peers zulu, alpha, mike; `insert bgp peer mike before zulu` | `show` lists mike, zulu, alpha, in the hierarchical and set forms alike | The relative order of zulu and alpha stays: neither was named as the moved entry |
| AC-2 | Same list; `insert bgp peer zulu after mike` | `show` lists alpha, mike, zulu | The relative order of alpha and mike stays, for the same reason |
| AC-3 | Firewall chain terms a, b, c (`ordered-by user`); `insert` term c before a | Order c, a, b; `show \| compare` shows term c removed at its old place and added before a; after commit the kernel rules follow that order | Terms a and b print as context: they did not move |
| AC-4 | A list that is not `ordered-by user` is moved, then `show \| compare`, then commit and reload | The status line names the new position, the pending count is 1, `show \| compare` prints an empty comparison (D-4), and after reload `show` prints the new order | An empty comparison is permitted: D-4 says plain order is no change |
| AC-5 | Entry or reference absent; entry equals reference; `first` or `last` given; path names no list; the list is keyless | One refusal per case: the problem naming the word, why, and the exact form to type; the tree and the change file keep their content | The order stays as it was: a refused command changes nothing |
| AC-6 | Leaf-list `insert <path> <member> before <ref>`, `first` and `last` | The member lands where asked and the change file holds the same `insert-member` line as before this spec | None: this form keeps all of its behavior |
| AC-7 | Session: `set bgp peer <name> <leaf> <value>` creates peers xray and yankee, `insert bgp peer yankee before zulu`, `SaveDraft`, reload, commit | yankee sits before zulu and xray stays last, in the draft and in the committed file | xray keeps its place: it was not moved |
| AC-8 | A moves zulu before alpha; B deletes alpha, or zulu, and commits; A commits | A's commit reports one stale conflict naming the insert as typed, the entry that is gone, and as the fix `discard` of zulu's path, then, when only alpha is gone, `insert` again beside another entry. It says that this `discard` drops A's other pending changes to zulu too. `commit now force` applies A's other changes and warns that this insert was left out | A's other changes stay pending on the refused commit: the conflict is about one of them |
| AC-9 | Users A and B hold moves of zulu to different places, neither committed | Whoever commits first gets a live conflict that shows both inserts | The same move typed by both raises no conflict: the results agree |
| AC-10 | Session: move zulu before alpha, then rename alpha to bravo and zulu to yankee, twice each, `SaveDraft`, reload, commit | yankee sits immediately before bravo | None: the session made only these changes |
| AC-11 | Entries a, b, c; `insert` a after b, then b after c; `SaveDraft` twice, then commit | The candidate, the draft and the committed file all read a, c, b | None: every form must agree |
| AC-12 | A multi-key list: move one entry beside another by full key | Moved; a short or extra key word is refused by name with the full form | Entries that share the first key value and differ in another keep their places |
| AC-13 | Web terminal: the AC-1 and AC-3 commands, and a user without `config add` | The same order and status line as the SSH editor; the user without the permission gets the access refusal naming `config add` | None: one implementation serves both |
| AC-14 | Tab after `insert bgp peer `, after an entry, and after `before` | Entry keys; then `before` and `after`; then the other entries' keys | After a leaf-list path `first`, `last`, `before` and `after` are offered: that form takes all four |
| AC-15 | Committed terms a, b, c. Delta session: move term c before a; another commit adds term d at the end; the delta commits | The committed list reads c, a, b, d | When a or c is gone, the commit answers the AC-8 stale conflict instead, and when b is gone or no longer stands directly before c, the AC-21 one |
| AC-16 | Committed terms a, b. Session creates term z, renames it y, moves y before a, copies y to x; another commit puts term t first | The committed list reads t, y, x, a, b: the order the session saw (y, x, a, b), with t kept ahead of it | t stays first: nobody asked to move it |
| AC-17 | Session saves a move of zulu, then discards the path of zulu, or everything | `show` and the draft list zulu at its committed place, and a later commit writes the committed order | Other moves of the session stay after a discard of zulu's path alone: they name other entries |
| AC-18 | Committed terms a, b, c, z. Session: `insert` term z before b, `delete` term b, commit; the same with z created in the session, and with the delete of z after its move | The list reads a, z, c: z sits where b was. When z itself was deleted, it reads a, b, c, with no conflict and no warning | None |
| AC-19 | A session with a recorded move ends; `resume session` in a new editor; commit | The new session shows the moved order, counts the change as its own and commits it | None |
| AC-20 | `ze doctor` reports `doctor-ipsec-esp-form-firewall` for a chain of Ze's own table | The fix lines add `accept-esp`, then `insert` it before the chain's first term, then commit; typing them clears the warning | The sentence for a table another producer owns stays: the editor cannot change that table |
| AC-21 | Committed peers alpha, mike, zulu, oscar. A moves zulu before alpha; another commit moves zulu elsewhere, or moves, deletes or renames the entry zulu stood after, or places an entry between the two; A commits, in session mode and in delta mode | One stale conflict that names the insert as typed, the entry zulu stood after and the entry it stands after now, or that zulu stands first now. When the entry zulu stood after is gone, it says so. Every case conflicts: the place A saw is not the place the committed list has, and order alone does not say which entry was moved. In the editor `commit now force` applies A's insert; a delta commit is refused, force or not | A commits without a question when the other commit moved only the reference alpha, to a place other than directly before zulu, or added an entry at the end: mike still stands directly before zulu, as A saw. A reference that stood directly before the moved entry, or is put there, is its neighbor, and that is a conflict. A's own renames, creations and moves raise no conflict: only committed configurations are compared |
| AC-22 | Committed peers a, b, c. Session: `delete` b, `set bgp peer b <leaf> <value>`, `insert bgp peer b before a`, `SaveDraft` twice, reload, commit; and again with a peer x created by `set <leaf>`, renamed y, then moved before a | The candidate, the draft and the committed file read b, a, c, and b holds the leaves `set` after the delete, no more and no fewer. The second case reads y, a, b, c and y keeps the leaves set on x | None: every form must agree |
| AC-23 | A list that accepts several entries under one written key holds `edge` twice, at the addresses `edge` and `edge#1`, and an entry core; `insert` of `edge`, of `edge#1`, and of core before `edge#1`, in plain and session mode; the same command on `nlri` under a peer's `update` | The typed key moves the entry written first, the generated address moves the repeat, and the status line shows the address. `nlri` is refused by name, because `update` has no key | The other entry written `edge` stays where it was: it was not named |
| AC-24 | A session creates, renames and copies entries in a list and moves none, while the same session moves an entry of another list; `SaveDraft`, commit | The list with no move reads as it did before this spec, in the candidate, the draft and the committed file | None: a list with no move keeps today's rule |
| AC-25 | A creates peer x with `set` and moves it before alpha; another commit creates peer x first; A commits. The same when A moved a peer x that only another session's saved changes held, and that session committed first | One stale conflict that names the insert as typed and says that another commit created x. Forced and delta commits behave as in AC-21 | None |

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
| `TestInsertEntryLineRoundTrip` | The `insert-entry` line, with metadata prefix, quoted keys, keys spelled `before`, `after` and `first`, and all three forms of the recorded neighbor: a key, stood first, not committed | |
| `TestInsertEntryPendingChange` | One pending change per move, the same fields in `config` and `cli/contract`, no panic in `ConflictPaths` or `Summary` | |
| `TestInsertEntryBetweenRenames` | R-3 at `CoalesceRenameOps` | |
| `TestEditorInsertListEntry` | AC-1 to AC-5 in plain, session and delta mode | |
| `TestInsertFormChosenBySchema` | A-4, AC-6 | |
| `TestInsertEntryOfSetCreatedEntry` | AC-7, the leaf form of `set`; and an entry only another session saved gets no create-entry record | |
| `TestInsertEntryOfRecreatedEntry` | AC-22 | |
| `TestInsertEntryRepeatedKey` | AC-23, over a test schema with an addressable `ze:ordered` list, so it does not depend on the deactivated pairs the editor can still hold today | |
| `TestInsertEntryNoMoveKeepsPositions` | AC-24: sessions with creations, renames and copies and no move in the list give the order they give today | |
| `TestInsertEntryStaleConflict` | AC-8, forced commit included | |
| `TestInsertEntryLiveConflict` | AC-9 | |
| `TestInsertEntryMovedByAnother` | AC-21 in session mode, forced commit included, for a move of the entry, a move, a delete and a rename of its neighbor, and an entry placed between them; the text for a neighbor that is gone; AC-25, both cases; a conflict when the reference is the neighbor and moves; no conflict when the other commit moved only a reference that is not the neighbor and does not become it, or added an entry at the end | |
| `TestInsertEntryNoSelfConflict` | R-13: a session that created, renamed, moved or deleted the entry, its neighbor or its reference commits without a stale conflict; a second move keeps the first record; a key the session freed and used again is no concurrent creation | |
| `TestInsertEntryFollowsRename` | AC-10 | |
| `TestInsertEntryReplayMatchesCandidate` | A-7, AC-11, R-14. Rows include: x by the leaf form of `set`, y by the bare form, then a move; x by the leaf form, renamed y, then moved; b deleted, set again, then moved; a committed b moved before a, then copied to c; a deactivated entry `set` created, then a move | |
| `TestInsertEntryMultiKeyList` | AC-12 | |
| `TestInsertEntryOfCreatedEntry` | AC-16 | |
| `TestInsertEntryDiscard` | AC-17 | |
| `TestInsertEntryThenDeleteReference` | AC-18 | |
| `TestInsertEntryResume` | AC-19 | |
| `TestInsertEntrySurvivesDraftAndCommit` | A-1 | |
| `TestInsertEntryKeepsMeta` | A-2 | |
| `TestDeltaInsertEntryCommits` | AC-15: recorded, replayed on a configuration another commit changed | |
| `TestDeltaInsertEntryStale` | AC-8, AC-15, AC-21, AC-25 in delta mode: entry gone, reference gone, entry moved by another commit, neighbor deleted, neighbor renamed; each refused with force too | |
| `TestInsertListCompletion` | AC-14 | |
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
| `insert-list-entry` | `test/editor/commands/insert-list-entry.et` | AC-1, AC-2, AC-3, AC-5 | |
| `insert-entry-commit` | `test/editor/session/insert-entry-commit.et` | User story 1, AC-3 | |
| `insert-entry-plain-list-commit` | `test/editor/session/insert-entry-plain-list-commit.et` | AC-4, A-3 | |
| `insert-entry-draft` | `test/editor/session/insert-entry-draft.et` | User story 2, AC-7, AC-10, AC-19 | |
| `insert-entry-plain-list-daemon` | `test/reload/insert-entry-plain-list-daemon.ci` | A-3 on a running daemon: the committed order survives the reload | |
| `cli-insert-list-entry` | `test/web/cli-insert-list-entry.wb` | AC-13 through the browser terminal | |

### Interop Tests (Scope: protocol)
N-A: an editor command; no wire-visible change.

## Subsystems changed
- `internal/component/config` - the Tree placement method; the `insert-entry` op, its line, its pending change; the rename merge; the keyless refusal wording
- `internal/component/cli` - the list form of `insert`, its completion and help; the `Editor` move in plain, session and delta mode; the order step in replay, draft, discard and resume; conflicts; the pending-change kind mirrored in `contract`
- `internal/component/web` - tests of the terminal; no product code
- `internal/component/ike/engine` - the ESP form fix lines

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | Editor verb; no YANG node |
| YANG validation constraints | No | None |
| YANG custom validators | No | None |
| CLI commands/flags | Yes | The list form of the editor's `insert`, in `internal/component/cli` |
| CLI grammar (keyword before value) | Yes | Action first, keyword before the reference value; `./le cli grammar` per A-5 |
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
| 12 | Internal architecture changed? | Yes | `docs/architecture/config/change-file-structural-ops.md`: the op row, the order step, the position paragraph for a list that holds a move, the recorded neighbor and why moves are not replayed twice; `docs/architecture/web-interface.md`, "Per-User Editor": the browser terminal inserts list entries as well as leaf-list members |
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

### Before and after

1. **Put a firewall term first.** Before: `delete firewall table wan chain input term allow-ssh`, then type every line of the term again, then the terms that must follow it. After: `insert firewall table wan chain input term allow-ssh before drop-all`, and the editor answers that `allow-ssh` now stands before `drop-all`.
2. **`insert` on a list today.** Before: `insert failed: target is not a leaf-list`. After: the entry moves.
3. **A wrong word.** Before: a usage line for leaf-lists. After: `insert firewall table wan chain input term allow-ssh first` is refused, says that a list entry is placed beside another entry, and gives the line to type with the first term's name.
4. **Another user removed the reference.** The commit stops and shows the insert as it was typed, says that `drop-all` is no longer in the configuration, and gives two lines: `discard firewall table wan chain input term allow-ssh`, then the `insert` form to type beside another term. It says that the `discard` also drops your other pending changes to `allow-ssh`.
5. **Another user moved the same entry first.** You typed `insert firewall table wan chain input term allow-ssh before drop-all`, when `allow-ssh` stood after `allow-dns`. Another commit has put it after `allow-ntp`. Your commit stops, shows your insert, says that the term stood after `allow-dns` and now stands after `allow-ntp`, and offers `commit now force` to apply yours or `discard` to keep theirs.
6. **Another user removed the entry yours stood after.** The same insert, but the other commit deleted `allow-dns`. Your commit stops, shows your insert, says that `allow-dns` is no longer in the configuration and that `allow-ssh` now stands after `allow-ntp`, and offers the same two answers. The other commit may also have moved `allow-ssh`, and the order alone cannot tell you, so Ze asks. An API client gets a refusal in both cases, with no force.
7. **`ze doctor` on a firewall that drops ESP.** Before: the fix adds `accept-esp` last and warns that it helps only when no earlier term drops ESP. After: the fix holds the `insert` line that puts it first.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| A new `move` verb | D-2 names `insert`, and the verb exists |
| Record a delete and a re-creation | One command would be many pending changes, and another user's edit of the entry would conflict with it |
| Run each recorded move again at every save, skipping one already in place | Two moves that depend on each other give another order the second time (Key insights) |
| Record only the final order of the list | The commit could not tell which entry the operator moved, nor report a missing reference |
| Take the positions at commit from the editor's candidate tree, as `positionCreatedEntries` does | The shared view also holds other users' saved changes, a resumed session has no such tree yet, and "before a" would be lost when another commit changed the list |
| Take moved entries from the order source and created entries of the same list from the candidate | Two sources for one list write an order nobody typed (Key insights, AC-16) |
| Commit without a question when the entry the moved one stood after is gone | A commit that deletes that entry and moves the other one as well would be overwritten without a word, which the API decision of 2026-12-14 forbids |
| A method on the web editor interface | The browser terminal already runs the typed line in the editor |

### Documents departed from

| Document | Section | Before | After | Why |
|----------|---------|--------|-------|-----|
| `docs/architecture/config/change-file-structural-ops.md` | The shape | The copied and renamed destinations of a creation program take their positions from the candidate tree, in every list | The same in a list with no `insert-entry` op. In a list that holds one, those destinations and the moved entries take their positions from the order source: the committed list with the session's ops run on it once | A move is defined beside an entry of the latest committed list, and the candidate does not hold what another commit added there. With one source for the moved entry and another for its copy, AC-16 commits x, t, y, a, b instead of t, y, x, a, b |

Phase 2 changes the page with the code. `TestInsertEntryNoMoveKeepsPositions` (AC-24) proves
that a list with no move keeps the rule the page states today.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | `insert` moves the rules of a policy route in the configuration, but Ze sorts them by their `order` leaf and then by name (`policyroute/config.go`), so the traffic does not follow the move | (a) recommended: a direct fix after this spec lands removes the `order` leaf, and the rules run in the order they are written, as firewall terms do; (b) keep the `order` leaf, and the guide says `insert` does not change which rule runs first | (a). Thomas, 2026-12-27: "then remove order from policy route once insert is done". Done as a direct fix after this spec lands, with no spec of its own |

## Implementation Steps

Each phase is sized at about 60 tool calls and ends with its scoped tests run by the main thread.

1. **Phase: Wiring, Tree and plain mode** -- write the five Wiring Test rows, red first; the Tree placement method; the `Editor` move in plain mode; the list form of `cmdInsert`, its refusals, completion and help; `docs/guide/config-editor.md` and `features/configuration.md`.
   - Tests: `TestTreeInsertListEntry`, `TestEditorInsertListEntry` (plain), `TestInsertFormChosenBySchema`, `TestInsertEntryMultiKeyList`, `TestInsertEntryRepeatedKey` (plain), `TestInsertListCompletion`, `insert-list-entry.et`
   - Verify: the editor test turns green; the main thread runs `./le cli grammar` once (A-5)
2. **Phase: Record, save and commit** -- the `insert-entry` op, its recorded neighbor and its pending-change kind in every switch; the session write-through; the order source and the reposition step in commit, candidate, draft and view rebuild, with `positionCreatedEntries` limited to lists with no move; the structural-ops page: the op row and the position paragraph (`### Documents departed from`); `docs/guide/firewall.md`.
   - Tests: `TestInsertEntryLineRoundTrip`, `TestInsertEntryPendingChange`, `TestInsertEntryReplayMatchesCandidate`, `TestInsertEntrySurvivesDraftAndCommit`, `TestInsertEntryKeepsMeta`, `TestInsertEntryNoMoveKeepsPositions`, the session rows of `TestInsertEntryRepeatedKey`, `insert-entry-commit.et`, `insert-entry-plain-list-commit.et`
   - Verify: AC-3, AC-4, AC-11, AC-23, AC-24
3. **Phase: Moves beside creations, renames and deletes** -- create-entry records for entries `set` created or created again after a delete, by the rule of Data Flow step 4; the creation plan without moves; the rename merge; a delete of the entry or the reference after the move.
   - Tests: `TestInsertEntryBetweenRenames`, `TestInsertEntryOfSetCreatedEntry`, `TestInsertEntryOfRecreatedEntry`, `TestInsertEntryFollowsRename`, `TestInsertEntryOfCreatedEntry`, `TestInsertEntryThenDeleteReference`, more rows in `TestInsertEntryReplayMatchesCandidate`
   - Verify: AC-7, AC-10, AC-16, AC-18, AC-22
4. **Phase: Conflicts, discard and resume** -- the stale check, neighbor comparison included, in `commitSession` and `commitSessionCandidate`; the live conflict; forced commit; discard of a saved move; resume.
   - Tests: `TestInsertEntryStaleConflict`, `TestInsertEntryLiveConflict`, `TestInsertEntryMovedByAnother`, `TestInsertEntryNoSelfConflict`, `TestInsertEntryDiscard`, `TestInsertEntryResume`, `insert-entry-draft.et`
   - Verify: AC-8, AC-9, AC-17, AC-19, AC-21, AC-25
5. **Phase: Delta mode** -- the delta recorder and its delete rule; the stale check of Phase 4 in `deltaStaleConflicts`. Read the state of `spec-api-config-session-commit-conflicts` before the first edit of a delta file.
   - Tests: `TestDeltaInsertEntryCommits`, `TestDeltaInsertEntryStale`, the delta rows of `TestEditorInsertListEntry`
   - Verify: AC-15, and AC-8, AC-18, AC-21, AC-22 and AC-25 in delta mode
6. **Phase: Web, doctor fix and close-out** -- the web terminal and permission tests, and the "Per-User Editor" sentence of `docs/architecture/web-interface.md`; the ESP form fix lines, their comment, `docs/guide/ipsec.md` and the journal row; the daemon test; Critical Review.
   - Tests: `TestWebTerminalInsertListEntry`, `TestInsertEntryPermission`, `TestESPFormFixPlacesAcceptFirst`, `cli-insert-list-entry.wb`, `insert-entry-plain-list-daemon.ci`
   - Verify: AC-13, AC-20, A-3

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | All four user stories pass end to end |
| Correctness | The list form is chosen from the schema node kind, never from word count or a list name |
| Correctness | The move changes recorded order only: entry contents, metadata and other lists are byte-identical before and after |
| Correctness | A move runs once per order source: no path applies recorded moves to a tree that already holds them |
| Correctness | In one list, created and moved entries take their places from one source, never from two |
| Correctness | The recorded neighbor and the entry it is compared with both come from a committed configuration, never from the candidate or from a tree an op of the session has changed |
| Correctness | Every switch names the op or the kind. In `config`: `isMemberOp`, `isToggleOp`, `SourcePath`, `DestinationPath`, `targetPath`, `PendingChange`, `ConflictPaths`, `Summary`, `parseStructuralOp`, `formatStructuralLine`. In `cli`: `applyStructuralOps`, `applyMemberOp`, `applyStructuralOpsToMeta`, `structuralOpConflicts`, `toggleBaselineActivation`, `isPlainListReorderChange`, `pendingReviewChanges`, `RenderPendingChanges`, `rebaseCreationOperation`, `writeThroughMemberOp`, `editor_delta_record.go`, `editor_delta_conflicts.go` (three), `model_commands_session.go`, `pendingChangeKey` |
| Correctness | The op's source path is the moved entry, and its reference and its recorded neighbor are in neither the source nor the destination path, so deleting or discarding either one never drops the move without a word |
| Correctness | No structural directive reaches a draft or a committed file |
| Naming | In this code "entry move" means rename or copy (`isEntryMove`, `entryMove`, `listEntryMove`). The new op is `insert-entry` and the kind is `insert`; it is never routed through `isEntryMove` |
| Data flow | No web product code changes |
| Operator errors and doctor codes | Every refusal is an `opererr` error with its fix on the last line; the ESP warning keeps its code (`ai/rules/user-facing-errors.md`) |
| Rule: test changes | Any changed `.wb` or `.et` expectation carries a `ze-test-judge` approval line |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Editor command | `test/editor/commands/insert-list-entry.et` passes |
| Session commit and draft | `insert-entry-commit.et`, `insert-entry-draft.et`, `insert-entry-plain-list-commit.et`, `insert-entry-plain-list-daemon.ci` pass |
| Delta mode | `TestDeltaInsertEntryCommits` and `TestDeltaInsertEntryStale` pass |
| Web parity | `TestWebTerminalInsertListEntry` and `cli-insert-list-entry.wb` pass |
| Doctor fix | `TestESPFormFixPlacesAcceptFirst` passes; the journal row is closed |
| Docs | `config-editor.md`, `ipsec.md`, `change-file-structural-ops.md` and `docs/architecture/web-interface.md` describe the list form |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Entry and reference keys are read by the list's key codec and checked to exist |
| Authorization | `config add` on SSH and web, a refused user proven by test, `top insert` included |
| Change file injection | A key holding spaces, quotes, `before` or `after` round-trips through the quote codec without being read as a keyword |
| Fail closed | On every list, a move that cannot be placed, or whose entry has another committed place than the operator saw, stops the commit with a conflict. In the editor a forced commit leaves out a move that cannot be placed, and says so. A delta commit has no such way past |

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
| D-9 | How a move is replayed | A move sequence is not repeatable, and the creation plan reorders ops | Moves run once on an order source, with the creates, deletes, renames and copies and without the toggles and member ops; `RepositionListEntries` carries the result, for the moved and the created entries of that list | This spec, 2026-12-27 |
| D-10 | Two commits that move the same entry | The API decision of 2026-12-14 says an overlapping edit is shown or refused, never overwritten, and list order has no recorded previous value today | The `insert-entry` line records the committed entry the moved one stood after, and all three commit paths compare it with the latest committed list. A neighbor that is gone is a conflict too (AC-21) | Derived from `docs/architecture/api/architecture.md`, 2026-12-14 |
| D-12 | Entries `set` created, or deleted and created again | They have no create-entry record, so a move that names one finds nothing in a run of the ops | The missing records are written before the move (Data Flow step 4, AC-7, AC-22) | This spec, 2026-12-27 |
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
| The order source is built from the committed tree, and `SaveDraft` alone uses the candidate | The candidate everywhere | A commit must place the entry beside the reference as the latest committed list has it |
| In a list that holds a move, created entries take their places from the order source as well | Created entries from the candidate, as today | One list needs one source (AC-16). A list with no move is unchanged (AC-24) |
| Reuse the `insert` verb, chosen by node kind | A new `move` verb | D-2 names `insert`, and the verb already exists |

## Known Limitations
- The rules of a policy route run in the order of their `order` leaf, then by name. Moving one changes the configuration text only. The direct fix that follows this spec removes the `order` leaf (C-1).
- An entry of a keyless list has no address the operator can type, so `insert` refuses it as `rename` and `copy` do. `nlri` under `update` is one.
- A generated address (`edge#1`) follows the written order when a hierarchical file is read again. If such a file is replaced by hand while a session holds a move of `edge#1`, the address can name another entry with the same written key. `rename`, `copy` and `delete` have the same limit.
- REST, gRPC, gNMI and MCP carry no editor verb (D-2's condition). A client reorders by replacing the list.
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
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket, or a direct fix Thomas ordered (C-1)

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
