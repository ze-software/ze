# Spec: config-draft-replay-marker

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | cli, config, web |
| Priority | P1 |
| Subsystem | config-cli |
| Release reason | A commit that answers success can publish a configuration the operator did not type: a setting lost, an old one kept, or an entry nobody asked for |
| RFC gaps | - |
| Depends | - |
| Phase | 6/6 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-30 |

This spec changes how the session editor saves, discards and cleans up after a
commit. It adds forms of `discard` to the editor (`discard force ...` and
`discard saved all`). It adds no configuration setting and no YANG.

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

In an editing session, a rename, copy, delete, creation, activation or member
insert is one line in the user's change file, called an operation here. It stays
there until the commit publishes it. `save` applies the file to the shared draft,
and every commit begins with a save. The draft does not say which operations it
already holds, so each save runs all of them again and guesses from entry names
which ones are done. A name cannot answer that: it may have been deleted, taken
by another entry, or set again since.

Three operator sequences go wrong. In each, `sibling` and `target` are committed.

1. `set interface dummy sibling mtu 1310`, `save`, `delete interface dummy target`,
   `rename interface dummy sibling to target`, `commit`. The commit reports
   success. `target` keeps its old mtu, and a `sibling` holding only the mtu appears.
2. `delete interface dummy target`, `rename interface dummy sibling to target`,
   then `save` more than once. The draft loses the renamed content, or the save fails.
3. `rename interface dummy target to mid`, `delete interface dummy mid`,
   `set interface dummy target ...`, `save`, `commit`. The new `target` is lost.

"Rename not applied yet" and "rename already applied" can leave the same
operations and the same names, and they need opposite handling. No better guess
from names closes this. The three sequences were first traced by reading the code.
Their tests then ran on the unchanged code on 2026-12-27, unit and `.et`, and failed
as described here (A-1).

**Rulings by Thomas, 2026-12-27.** Three, in order:

1. He was shown that the design page says replay "needs no saved replay cursor or
   new change-file syntax", and was asked whether to add a marker to the user's
   pending-change file that records how far the draft has caught up, so each save
   replays only what is new, and to update the page to match. He answered "agree".
2. C-1: yes, the shared draft also lists the operation numbers it holds.
3. A judge then refused the design built on those two, because its rules for
   repairing the draft in place contradicted each other. He was shown three
   options. A: the draft keeps the full text of every saved change and is rebuilt
   from the committed configuration each time, the same way a commit does it.
   B: rebuild with numbers only. C: keep adjusting in place with a rule per case.
   He answered "A". He was told that it means rewriting most of this spec and
   settling details such as the order in which different users' changes apply.

He then answered C-2: "two changes" (`### Choices for Thomas`).

**Rulings on C-3 to C-6, 2026-12-27.** He was shown the four recommendations in a
table and asked whether he was happy with all four. He answered "LGTM":

- C-3: you delete an entry in which a colleague had saved an edit. Their edit
  stays pending, and you are asked at commit. For that case this replaces the
  warning at discard (case 4 below).
- C-4: the change numbers are dropped, now that the draft holds the full text of
  each change. This supersedes his two earlier answers about numbers: "agree" to
  the marker in the pending-change file (1 above) and C-1 (2 above).
- C-5: `discard saved all` clears a shared draft that Ze cannot read. It names the
  users who would lose saved settings, and asks first.
- C-6: `discard force <path>` confirms a discard that Ze stopped. He was also told
  that `discard force all` works the same way, and that the web shows the same
  message with a checkbox.

**Ruling on ambiguous changes, 2026-12-27.** He said: "any ambigous changes should
require confirmation", and confirmed ("lgtm") this reading of it: when Ze cannot
tell what the operator meant, or a commit would override something a colleague did
that the operator has not seen, it stops, says what the problem is, and goes on
only if the operator confirms. It never guesses or drops a change silently. The
question is asked at commit or discard, never at `save`. He was shown four cases:

1. You delete an entry and a colleague commits a new one under the same name: the
   commit is refused until you confirm.
2. Two people save different values for one setting: you are told there are two
   before one is published.
3. Your rename no longer applies because the entry is gone: you are told, and you
   decide.
4. You discard a delete that had also removed a colleague's saved edits: you are
   told before it happens. (Replaced by C-3: the delete no longer removes them.)

The page `change-file-structural-ops.md` has no Design decisions section. The row
goes to that section of `docs/architecture/config/yang-config-design.md`, in Phase 1.

**Rulings on C-7 to C-9, 2026-12-27.** He was shown the three recommendations and
answered "lgtm, all three":

- C-7: resuming a session that clashes with the current one saves the deletes and
  renames of both, "in the order they happened". Colleagues see them in the shared
  draft before he types `save`. He was told that the alternative was to refuse the
  resume until one side is discarded.
- C-8: `discard force session <id>` confirms discarding a whole session when Ze
  stops it.
- C-9: `discard force saved all` confirms `discard saved all`.

He was also told, as a behaviour that will change and not as a question, that the
later session's value wins when two resumed sessions set the same value
differently, that the SSH editor does the opposite today, and that the guide and
the web already say the new rule. He did not object. This is not a ruling.

**Rulings of 2026-12-29.** He answered "Yes" to three questions that concern this
spec:

- The daemon's own web editor passes the audit text of a discard on
  (`TakeDiscardAudit` in `cmd/ze/hub/editor_adapter.go`). Without it the browser
  refuses `discard saved all`, and an audit row cannot list what a confirmed discard
  took from others.
- `discard session <id>` writes an audit row, forced or not.
- A configuration that no parser reads is shown with what follows a secret keyword
  hidden (`MaskUnreadText`).

Everything else in this spec is the design's own choice. Two of those choices touch
C-7:

- **A resume that does not clash saves too.** The question he saw spoke of a clash.
  One rule is simpler than two: if only a clash saved, an interrupted resume would
  have to be finished in two ways (Transformation Path 11). A clash changes only what
  the commit asks: it does not publish, without a question, an entry that one of the
  sessions removed and that holds only what another one set.
- **"In the order they happened" is exact within one session only.** A line carries
  the start time of its session and no time of its own. So the session that started
  first goes first, with its changes in the order they were typed. Changes typed in
  turn in two sessions that were open together are not interleaved.

**Goal.** The draft is always the committed configuration plus the saved changes
it lists. No code decides from a name whether an operation was applied. The
rules that repaired the draft in place are removed, not kept beside the rebuild.

**Two more defects taken in**, both found by reading:

- Renames are merged across an operation that needs the name in between.
  `rename a to b`, `delete c`, `rename b to c` is refused as "rename destination
  already exists", and so is swapping two names through a temporary one.
- A forced commit that discards another user's pending copy leaves the settings
  that user copied pending at the new name. Their next commit publishes the entry
  with only those.

**A colleague's saved edits below a deleted entry.** Today the save of the delete
drops them without a word. With the rebuild it costs nothing to keep them, so they
stay pending and the question moves to the commit of the delete (C-3).

**What was run.** The tests of the three examples, unit and `.et`, on the unchanged
code on 2026-12-27. They failed as described above (A-1). Every other statement here
about how today's code behaves was traced by reading, the order of a commit's writes
included.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/config/change-file-structural-ops.md` - governs change files, the draft and replay
  → Decision: an operation is one line in the change file; draft and committed file never hold one
  → Constraint: the draft is written before change-file records are consumed, so a failure can be retried. This design keeps that, except in the cleanup after a commit
  → Constraint: a delete followed by setting the node again keeps other sessions' saved leaves below it
- [ ] `docs/architecture/web-interface.md`, "Per-User Editor" - the isolated web editor uses the same save and rebuild
  → Constraint: the web candidate is built from the committed configuration and that session's own intent
- [ ] `docs/architecture/config/yang-config-design.md`, "Design decisions" and the candidate-data paragraphs
  → Decision: `resume session` moves another session's changes to the adopting one, by account and origin
- [ ] `docs/architecture/testing/ci-format.md`, editor tests - `restart=editor`, `session=`, `expect=key`
  → Constraint: a second named session needs its own user, origin or start time
- [ ] `ai/rules/simplicity.md`, `ai/rules/principles.md`
  → Constraint: no compatibility shim before the first release, and no silent wrong answer

**Key insights:** (minimal context to resume after compaction)
- Draft and change file are two writes. On the tree store each is published by itself, so a crash can leave the first without the second.
- Another session's commit removes the whole draft when no saved leaf has an owner left, even when it held saved operations.
- So a record of what the draft holds is right only when it is written in the draft, in the same write as the content.
- A saved leaf is stored in the draft alone, with its owner. The saved operations were not in the draft, so the draft could not be rebuilt. With their lines in it, it can.
- A commit takes only list order from the draft's tree. It replays every operation on the committed configuration and takes the leaves from the draft's ownership metadata. That is why example 1 publishes a wrong result: the metadata sat at the wrong name.
- A saved leaf's address cannot be computed from the operations, because the leaf may have been typed before or after a rename. So a new rename moves, and a new delete strikes, the saved leaves of the session that typed it, once each. A colleague's leaf always stays at the address they typed. That is the only thing that still depends on "new or already held".
- Replaying one session after another cannot work. A saves `delete x`, B saves `set x mtu 1`, A saves again: A then runs after B and B's leaf is lost from the content. With the opposite order the mirror case fails. All operations first, then all leaves, works for both.
- "Already held" is answered by comparing lines. A set of lines is not enough: delete, set, save, delete again gives two equal delete lines, and the second is new. Delete and rename lines are only ever appended, and only a discard or a publication removes them. So the lines are compared as an ordered list that keeps repeats: of equal lines, the first ones are the held ones.
- On every daemon commit there is a moment when the new configuration is active and the committer's changes are still in the draft, with the lock free. A colleague's save in that moment would apply them twice. So this is not only a failure case.

## Current Behavior (MANDATORY)

**Source files read:** (all in the working tree when this section was written, with edits that are committed since)
- [ ] `internal/component/cli/editor_draft.go` - `SaveDraft` reads the change file, takes the draft or the committed configuration as base, plans, replays all of the session's operations tolerating "already applied", applies the leaves, writes the draft, then the change file. `writeThroughRename` merges a rename chain (`config.CoalesceRenameOps`) and rewrites member operations to the new address. `openChangeFile` and `writeChangeFile` are the one route every recorded edit takes. `applyStructuralOpsToMeta` moves the saved leaves of **every** owner with a rename, because `MetaTree.RenameListEntry` (`config/meta.go`) moves the whole entry; only `rebaseCreatedMetadata`, for a created entry, moves one session's. `validateRenameLiveConflict` refuses to record a rename when another session already has a pending change in the entry, so a colleague's leaf is in the way only when it was typed after the rename
- [ ] `internal/component/cli/editor_create_entry.go` - `planCreations` normalizes creations for replay on the committed configuration. `prepareDraftReplay` guesses the rest from names: `materializedEntrySource`, `entryHasIndependentOwner`, `producesEntry`, `deletedLater`. `pruneCreationMaterializations` removes entries a repeated replay left at an old name
- [ ] `internal/component/cli/editor_saved_delete.go` - `assignmentsUnderDelete` and `retainUnderDelete` keep saved leaves in the change file too, because the delete runs again at the next save. `restoreDeletedNodes` and `restoreMovedEntries` undo a discarded saved operation
- [ ] `internal/component/cli/editor_implicit_create.go` (as committed in f8c2135092) - `recordImplicitCreation` inserts a `create-source` line (`StructuralOp.Implied`) into the middle of the list. `dropIdleSources` drops it at a path discard or a forced commit, reads the change file of every other account through `readOtherContent`, and refuses the discard when one cannot be read. `withoutCommittedSources` leaves such a line out of a replay when the committed configuration holds the entry
- [ ] `internal/component/cli/editor_leaflist.go` - member operations are recorded, dropped (`dropSessionMemberOps`) and rewritten in place (`rebaseSessionMemberOps`). A deleted member takes its operations out of the file, saved or not
- [ ] `internal/component/cli/editor_commit.go` - commit and staged candidate save first, then replay every operation on the committed configuration. `reloadSessionView` replays every session's operations of the account onto the draft. `DiscardSessionPath` and `DiscardOtherSession` undo in the draft, then drop the records
- [ ] `internal/component/cli/editor_commit_force.go` - `discardUserChanges` rewrites the draft, then the change file. `discardFromDraft` undoes leaves only, so another user's saved delete or rename loses its record and stays applied in the draft. A discarded copy or rename leaves that user's leaves at the new name. The list of what a forced commit overrode is `Editor.overridden`, in memory only, so when a write fails after publication (`overriddenNotDiscarded`) those changes stay pending for good
- [ ] `internal/component/cli/editor_parse.go` `parseEditingConfig` - reads the committed configuration and leaves out a field this build does not know. Opening, resuming, the view, the discard snapshot and a discard use it. A commit, and a save with no draft yet, use the strict `parseConfigWithFormat`
- [ ] `internal/component/cli/editor_pending_diff.go` `RenderPendingChanges` - the one renderer of pending changes, for the review, the browser and the discard audit: one line per old and new value, secrets masked. The conflict texts (`model_commands_commit.go` `commitConflictsText`, `web/cli_terminal.go` `formatCommitConflicts`) do not use it
- [ ] `internal/component/cli/editor_discard_saved.go` - does nothing for a discarded activation or member operation, so a saved one stays applied in the draft. A leaf is restored from the committed configuration at the leaf's own path, which is wrong below a kept delete or rename; today the repeated replay hides it. A discard can write the draft twice: here, then in `pruneDiscardedCreations`. A draft that does not parse refuses every discard, so no command clears it
- [ ] `internal/component/cli/session_editor.go`, `editor.go` `NewOfflineSessionEditor` - a session does not open when `LoadDraft` cannot read the draft, and the error names no way out
- [ ] `internal/component/config/meta.go` `SetEntry`, `serialize_set.go` `writeMetaLeafLineFormat` - when two users saved the same leaf, the draft holds both lines in the order of their first save, and a reader takes the last line. The saver's own view shows the value just saved. After A, B, A the view of A shows A's value and the file gives B's
- [ ] `internal/component/cli/editor_commit.go` `appendStructuralOpConflict`, `memberOpConflicts` - a commit reports a stale rename and a stale member operation as a conflict. A copy, or an activation or deactivation of an entry, container or leaf, whose target is gone ends the commit with a bare "not found" error. A delete is compared with nothing, so it removes an entry a colleague committed since
- [ ] `internal/component/cli/editor_commit.go` `entryStaleConflicts`; `editor_draft.go` `writeThroughSet` - a setting is stale only when it had a previous value or has a committed one now. With neither, nothing stored says whether its entry was committed when it was typed, and the commit makes a missing entry again with that setting alone. The previous value comes from the file committed at typing time, while the view was built from `Editor.originalContent`, the committed text read when the session opened or last rebuilt its view
- [ ] `internal/component/cli/editor.go` `pendingChanges`, `editor_draft.go` `liveOverlaps`, `pendingChangesConflict` - the check for colleagues' pending changes takes their saved leaves from the editor's memory, so one saved since the last refresh is missed; it skips a change file it cannot read; and a delete does not conflict with an edit below the deleted entry
- [ ] `internal/component/cli/model_commands.go`, `model_commands_commit.go` - `discard all`, `discard <path>` and `discard session <id>` act at once. No form of discard asks
- [ ] `internal/component/cli/editor_session_cleanup.go` - `cleanupSessionDraft` removes the draft when no leaf owner is left, and writes nothing when the committer owned no leaf
- [ ] `internal/component/cli/editor_commit.go` `commitSession`, `commitSessionCandidate`, `publishCommitted`, `MarkCommittedContent`; `internal/component/config/storage/pointer.go`, `restore.go` - the order of a commit. Direct: save under one lock; then under a second lock conflicts, backup of the replaced text, version, active pointer (the commit point), plain file, draft cleanup, change-file cleanup. Staged: candidate version and pointer, **lock released**, daemon reload, `PromoteCandidate` under its own lock, cleanup under another. A failed cleanup is a warning (`sessionCleanupWarning`), and nothing records that the changes were published. The daemon clears a stale candidate when it starts (`cmd/ze/hub/main.go`)
- [ ] `internal/component/config/storage/history.go` `contentDigest`, `objectKey`, `readVersionEntry` - every version is stored under the SHA-256 of its bytes. Reading one by that digest alone is not offered outside the package
- [ ] `internal/component/config/prune.go` `SubtreesEqual` - compares one entry of two configurations by decoded values, so two `$9$` spellings of one secret are equal, and compares order only in user-ordered lists. For a container or a whole list the same comparison is private (`pruneChildEqual`). No function in the tree gives a stable fingerprint of one entry: the printed text of a secret carries a random salt (`config/secret/secret.go` `Encode`)
- [ ] `internal/component/cli/editor_resume.go` - `resumeSession` gives the orphaned sessions' leaves and operations the new session id, draft first. The two writes are separate, so a failure leaves the draft under the new id and the change file under the old one. The editor's `resume session` is another implementation, `ResumeSessionChanges` in `editor_draft.go`: there the resumed session's value replaces the current one, while the web keeps the later one
- [ ] `internal/component/web/handler_config_commit.go` `HandleConfigDiscardWithAuthorizerAndAudit`, `writeCommitModal`; `cli_terminal.go` `runWebDiscard`; `graphical_actions.go` - the ways to discard in the browser. The Discard button posts with `hx-swap="none"` and htmx drops the body of a refusal, so a question answered as an error would not be seen. A commit refusal is shown as a modal
- [ ] `internal/component/config/cli/artifact_session.go` - `request config artifact session discard` calls the same `DiscardSessionPath`. `commit` beside it takes `force`, `discard` does not
- [ ] `internal/component/cli/editor_view.go`, `editor_pending_snapshot.go` - the web view replays all operations on the committed configuration; the discard snapshot plans a replay to find saved leaves
- [ ] `internal/component/cli/editor_commands.go` - `storeLeaf` writes a whole list and keeps the inactive marks that the target already has
- [ ] `internal/component/cli/editor_load.go` - `loadStage` stages the change file of a load and writes it once, in `flush`
- [ ] `internal/component/cli/editor_delta.go`, `editor_delta_record.go` - API sessions keep operations in memory and use neither file
- [ ] `internal/component/cli/editor.go` - session `rollback` is a load into the candidate and never writes the draft. A direct rollback and `Discard` write neither file
- [ ] `internal/component/config/change_file.go` - `StructuralOp`, the line parser and printer, `CoalesceRenameOps`. `parseStructuralOp` copies user, origin and time into the operation and ignores a `^` value; `formatStructuralLine` never prints one
- [ ] `internal/component/config/setparser_meta.go`, `serialize_set.go` - a line starting with `#` and a space is skipped by `ParseWithMeta` and by `DetectFormat`, and is not printed back
- [ ] `internal/component/config/storage/store.go`, `rename_config.go` - guard writes are separate; renaming a configuration moves its draft and change files

**Behavior to preserve:**
- What a session's commit publishes in every case that is right today, on the direct and the staged path. The commit keeps replaying the full list on the committed configuration.
- The draft is written before change-file records are consumed, at a save and a discard. The cleanup after a commit is the exception (Transformation Path 3 and 9). A resume consumes no record.
- Other sessions' saved leaves below a node that its deleter set again stay with their owner (`TestSavedReplayKeepsOtherSessionEdit`).
- An entry created by two sessions stays for the second when the first renames it.
- Pending changes and review list each change once after any number of saves (`TestSavedReplayPendingOnceAfterSave`).
- The words of an operation, from the verb on, so existing file expectations still match.
- API sessions keep their changes in memory and write neither file.

**Behavior to change:**
- A save, a discard, a forced commit and the cleanup after a commit rebuild the draft from the committed configuration and the changes it lists.
- Discarding a saved operation undoes it whatever its kind, and a leaf goes back to what the kept operations leave there.
- When two users saved the same leaf, the draft shows the value saved last, in the view and in the file.
- A saved change that no longer fits the committed configuration stops nobody else's save. Its owner is told at the next save and at the commit.
- No save, discard or forced commit reads another account's change file to rebuild the draft. `TestSavedReuseListingFailureRefusesSave` proves a refusal whose cause no longer exists, so its replacement goes to the test judge.
- Changes that a commit published are not applied a second time when its cleanup failed or has not run yet. Where Ze cannot tell whether they were published, only `commit now force` applies them.
- A session opens on a draft that cannot be read and says so, and `discard saved all` clears it (C-5). A draft that an earlier build wrote is one of these.
- `resume session` also saves the unsaved deletes, renames, copies and other operations of the sessions it joins, whether or not they clash (C-7, and Task for the case without a clash).
- In the editor, when the session you are in and one you resume set the same leaf, the value of the later session stays. Today the resumed value replaces yours, also when it is older. The guide's rule for `resume session all` is extended to the session you are in, and the browser does this already (Before and after, 9).
- Every resume says which values it replaced, old and new, secrets masked. Today the value that loses goes without a word, in the editor, the browser and an artifact.
- Clearing an unreadable change file keeps the account's saved changes: their lines come back from the draft.
- A commit asks before it overrides what the operator has not seen: a deleted entry that was committed again or changed since, a colleague's pending edit below a deleted entry, a colleague's value saved a moment ago. It also asks before it publishes an entry that one resumed session removed and another one had a setting in, and before it brings back an entry that was removed from the committed configuration after you set something in it. The same holds for an entry that only a colleague's pending change had made when you set something in it: the commit asks while that entry is not committed and your own commit does not create it. `commit now force` confirms.
- A commit that the daemon answers with an error after it published the configuration is cleaned up like a successful one. Today its changes stay pending, and the next commit applies them again.
- A discard that would take an entry from under a colleague's edits asks first (C-6).
- Every question lists the settings it is about, with old and new value, secrets masked.
- A rename moves the saved leaves of the session that typed it, and nobody else's. A colleague's leaf at the old name stays there, pending.
- What a forced commit overrode stays overridden when a write after the commit fails.
- The warning after a failed cleanup changes. `sessionCleanupWarning` says today "do not repeat the commit" and "Keep the session files", and names `show | changes all`. All three go. The new text says that the configuration is in use, what could not be written, and that the next command typed in the session finishes it. Nobody has to keep or repair a file. `overriddenNotDiscarded` keeps the words "not discarded" and no longer says that the changes stay pending: it names the colleague, and says that their next command drops them.
- A save on top of an existing draft now reads the committed configuration strictly, so a line this build does not know refuses it, as it refuses the commit today.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Recorded operation line | `internal/component/config/change_file.go` `StructuralOp`, `ParseChangeFile`, `SerializeChangeFile` | One line per operation: user, origin, time, words | Extends: a deletion line also carries the SHA-256 of the committed text it was typed against, in the `^` place where a leaf line keeps its previous value and which `extractMeta` already reads. A line that sets, adds or creates something inside a committed entry, and has no previous value, carries the same digest there. Inside an entry that only another session's pending change made, it carries `^pending:` and the list of that entry in the same place (Transformation Path 1) |
| Committed text behind the screen | `Editor.originalContent`; `editor_implicit_create.go` `recordImplicitCreation`, which uses it to tell an entry the session opened with | The committed text read at opening and at a rebuild of the view | Extends: every rebuild of the view sets it, and an edit is compared with it, in place of the file committed at typing time |
| Version history by content | `internal/component/config/storage/history.go` `readVersionEntry`; `Editor.createBackup` | Keeps every committed text under its SHA-256. A commit stores the text it replaces | Extends: one reader that takes the digest, under the held lock, with the same hash check |
| Comparison of one entry | `internal/component/config/prune.go` `SubtreesEqual`, `pruneChildEqual` | Compares decoded values, so it neither sees nor needs the spelling of a secret. Answers yes or no | Extends: also offered for a container and a whole list, and it answers which settings differ, as records that `RenderPendingChanges` prints. A changed order in a user-ordered list is said in words |
| Text of pending changes | `cli/editor_pending_diff.go` `RenderPendingChanges` | Prints old and new value of each change, secrets masked, for the review, the browser and the audit | Used as it is: every question lists its changes with it |
| Reader of the committed configuration for editing | `cli/editor_parse.go` `parseEditingConfig` | Leaves out a field this build does not know, so a user can still open, look and discard | Used as it is by every rebuild except that of a save and a commit |
| List of overridden changes | `Editor.overridden`; `editor_commit_force.go` `discardOverridden` | Kept in memory until the cleanup removes them from the colleague's file | Extends: also written in the draft, so a failed cleanup is finished later (Transformation Path 8 and 9) |
| Notice log of an account | `cli/editor_commit_force.go` `writeDiscardNotice`, `PendingDiscardNotice`, `AckDiscardNotice`; `web/window_notices.go` `pushDiscardNotice` | One file per account in the store. It tells the owner of each change that a forced commit dropped, once per open session: in the editor at its next check, in the browser's notification bar | Extends: a resume writes the values it replaced here (Transformation Path 11), and a confirmed discard what it dropped. Each kind has its own words, because today's text always names a forced commit |
| Question in the browser | `web/handler_config_commit.go` `writeCommitModal`; `web/component_config_recovery.templ` | A commit refusal is a modal; recovery is a form with a checkbox | Extends: a stopped discard is that modal with that checkbox |
| Header line in a set-format file | `internal/component/config/stamp.go` `FormatSchemaStamp` | A `#` line that carries data and that the set parser skips | Extends the practice: the draft's header, each saved operation and the note stand in the draft as such lines |
| Commit replay | `editor_draft.go` `applyStructuralOpsAroundEntries`; `editor_create_entry.go` `creationReplayPlan` | Runs one session's planned operations on the committed configuration, then its leaves, then the operations that waited for a leaf | Extends: the draft rebuild uses it with the planned operations of every session, and skips what does not fit where a commit refuses |
| Rebuild of one session's view | `editor_view.go` `projectSessionTree` | Committed configuration plus one session's changes, for the web | Extends: the same rebuild with one session's part of the record. A save validates this tree |
| Refusal and confirmation at commit | `editor_commit_force.go` `CommitSessionForce`, `discardOverridden`, `TakeDiscardNotice` | A LIVE or STALE conflict refuses; `commit now force` goes on, and the overridden colleague gets a notice | Extends: the new cases are conflicts of these two kinds. No new way to confirm a commit |
| One route for recorded edits | `editor_draft.go` `openChangeFile`, `writeChangeFile`; `editor_load.go` `loadStage` | Every edit, a staged load included, reads and writes the change file here | Extends: a new deletion gets its digest here, a setting, member or creation from its recorder, as a previous value does today, and a change file is read here together with the draft's notes (Transformation Path 3) |
| Tolerant replay | `editor_draft.go` `applyStructuralOps`, `renameAlreadyApplied`, `copyAlreadyApplied` | Accepts an operation that looks done | Replaces: removed. A rebuild starts where nothing is done yet |
| Guessing from names | `editor_create_entry.go` `prepareDraftReplay`, `materializedEntrySource`, `entryHasIndependentOwner`, `producesEntry`, `deletedLater` | Searches for an entry's latest name | Replaces: removed |
| Leaves kept under a delete | `editor_saved_delete.go` `assignmentsUnderDelete`, `retainUnderDelete`, `otherOwnersUnderDelete`; the `keep` argument of `consumeChangeEntriesOf` | Keep saved leaves alive while a delete is replayed | Replaces: removed, leaves are always applied after the deletes |
| Pruning | `editor_create_entry.go` `pruneCreationMaterializations`, `pruneDiscardedCreations`, `creationFootprint` | Removes from the draft an old name or an entry that nothing creates any more | Replaces: removed, a rebuild never makes it. The log entry of `creationFootprint` for a deletion the schema cannot address moves to the rebuild |
| Undo of a discarded saved change | `editor_saved_delete.go` `restoreDeletedNodes`, `restoreMovedEntries`, `restoreMovedName`; `editor_commit_force.go` `restoreCommittedValue` | Restores committed content piece by piece | Replaces: removed. The change leaves the record and the draft is rebuilt |
| Saved leaves follow a new rename or delete | `editor_draft.go` `applyStructuralOpsToMeta`; `editor_create_entry.go` `rebaseCreatedMetadata` | Moves and strikes the ownership of saved leaves | Extends: it gets the new operations only, and acts on the leaves of the session that typed them only, for a rename as `rebaseCreatedMetadata` does today for a created entry. `MetaTree.RenameListEntry`, which moves every owner, is no longer used for this. `buildCommitMeta` calls the same function for the annotations of the committed file, which belong to no pending session. There a rename still moves all of them, and a delete strikes them |
| List positions | `editor_create_entry.go` `positionCreatedEntries`; `config/tree.go` `RepositionListEntries` | Places created entries as the candidate shows them | Extends: for other sessions' entries the draft before the rebuild gives the place |
| Creation record for a `set` entry | `editor_implicit_create.go` `recordImplicitCreation`, `dropIdleSources`, `withoutCommittedSources` | Adds `create-source` before a rename or copy, and drops it when it serves nothing | Extends: `dropIdleSources` takes the others' changes from the draft's record, not from their change files |
| Conflicts at commit | `editor_create_entry.go` `structuralPreSaveConflicts`, `structuralOpConflicts`; `editor_commit.go` `memberOpConflicts` | Report a rename or member operation that no longer fits | Extends: also a copy, an activation or deactivation, a delete of something that changed, and a setting in an entry that was removed (`entryStaleConflicts`). A save shows the same answer as a notice |
| Unreadable change file | `errChangeFileUnparsable`, `/config/recover`, `discard all` | Refuses every edit and offers one way out, which removes the file | Extends: the file is then written again from the account's saved lines in the draft. The unreadable draft gets its own way out |
| Taking over an earlier session | `editor_resume.go` `resumeSession` (web, artifact); `editor_draft.go` `ResumeSessionChanges` (editor) | Two implementations that give leaves and operations the new session id, with different rules for a leaf that both sessions set | Replaces both by one (Transformation Path 11) |
| Stored configuration in rescue mode | `config/storage/pointer.go` `ReadAuthorityConfigWithGuard` | Reads the stored active version, past the earlier version a rescue runs | Used as it is, to compare a note |
| Rename merging | `internal/component/config/change_file.go` `CoalesceRenameOps`; the `merged` loop of `planCreations` | Merges a rename chain into its first rename, whatever stands between. Merges nothing in a change file that holds a creation record | Extends: not into a saved rename, and not when an operation between the two names either name. The creation exception stays for unsaved chains, because the plan needs the ordered records |
| `commit verify` | `cli/model_commands_commit.go` `cmdCommitVerify`; `web/editor_commit_window.go` `verifyCommitFrom`; `cli/editor_commit.go` `VerifySession` | Validates the session's view and applies nothing. The live verify of the daemon gets the view too | Extends: all three take the text of `CommitCandidate`, which asks the questions of the commit first (AC-54) |
| Lockout check | `config.CheckCommitLockoutContent`; `cli/editor_commit.go` `LockoutConfigMaps` | Refuses a commit that would lock out its own session. `LockoutConfigMaps` compares the configuration read at opening with the view, and `commit verify` does not run the check | Extends: it compares what is committed now with what the commit would publish, and `commit verify` runs it, in the terminal (`checkVerifyLockout`) and in the browser (`checkLockout`) |
| Verify of an API session | `internal/component/api/config_session.go` `ConfigSessionManager.Verify` | Validates the session's own candidate against the configuration read at opening | Extends: it asks `Editor.VerifyDelta`, which makes the merge of the commit with the same checks and writes nothing |

## Design documents

The design approved on 2026-12-27 departed from several sections of these pages. The
full list of those departures is this table in commit 77cf278017. The pages were
corrected in this spec's commits, and the table now quotes them as corrected. One
departure came after that approval, with AC-54: what `commit verify` judges. It is under
`### Documents departed from`, and its page is corrected too. Three rows still read
`departs`: there the page kept the quoted sentence and states the limit of this design
beside it or in a later section.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "`SaveDraft()` adds the changes of its session to the saved ones, and then builds the draft from the committed configuration and everything that is saved:" | agrees | This is the rebuild that Thomas chose with "A" on 2026-12-27 (Transformation Path 4 and 5) |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "No operation meets a tree that has it already, so a save never judges whether one was applied, and saving again gives the same draft." | agrees | No code decides from a name whether an operation was applied (Task, AC-2, AC-4) |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "an operation that is saved keeps its place in the record, and only a new one goes behind what the others saved." | agrees | A save with nothing new changes nothing in the draft, whoever saved last (AC-10) |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "A rename line carries the same metadata prefix as a leaf edit:" | agrees | A rename line does not change. A deletion line, and a line that adds something inside a committed entry, also use the `^` place, for the digest of the committed text they were typed against, and a line inside a colleague's pending entry for `^pending:`. The page says so |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "A save reads no other account's file." | agrees | Who owns a saved change stands in the draft. A draft that cannot be read, or that has no header, refuses the save (AC-20) |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "A draft names the saved operations in its record, as comment lines" | agrees | They are the `# ze-held` lines, which no configuration parser reads (Thomas, "A", 2026-12-27). A committed configuration holds none |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "A failed cleanup is reported beside the commit that applied; it does not turn that publication into a refusal." | agrees | Still a warning. The note in the draft lets the account's next action finish the cleanup |
| `docs/architecture/web-interface.md` | Per-User Editor | anchored to `cli/editor_pending_snapshot.go` | "No other account's change file is listed or read." | agrees | The discard snapshot reads the draft and the account's own file (Transformation Path 13) |
| `docs/architecture/web-interface.md` | Per-User Editor | anchored to `cli/editor_resume.go` | "The shared draft is built again from the committed configuration and what is still saved, and is removed when nobody has anything saved" | agrees | The whole draft is rebuilt after a discard, operations included (Transformation Path 10, AC-8) |
| `docs/architecture/web-interface.md` | Per-User Editor | `// Design:` page of `cli/editor_change_recovery.go` | "What the account saved stays: the file is written again from the saved draft, with the saved structural instructions" | agrees | The saved operations come back from the draft, so the browser recovery loses only unsaved work (AC-19, Transformation Path 12) |
| `docs/architecture/web-interface.md` | Per-User Editor | `// Design:` page of `web/handler_config_commit.go` | "A discard that would take the changes of others answers a `contract.DiscardQuestion`, changes nothing and writes no audit row." | agrees | The modal shows the question with a checkbox, and the terminal prints the command with `force` (C-6, AC-35) |
| `docs/architecture/web-interface.md` | Per-User Editor | anchored to `web/editor_commit_window.go` | "It judges the text that the commit would publish (`CommitCandidate`), never the user's view, which can be older than the commit of a colleague." | agrees | `commit verify` gives the refusal of the commit, the lockout check included (AC-54) |
| `docs/architecture/api/architecture.md` | API Config Session Delta Commits | anchored to `cli/editor_delta.go` | "So a verify gives the refusal that the commit would give, and the live verify of the daemon gets the merged text, never the session's own candidate." | agrees | The verify of an API session follows the same rule (AC-54) |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` page of `web/editor.go` | "The daemon's own web editor passes on the audit text of a discard" | agrees | `editorAdapter` forwards `TakeDiscardAudit` to the editor (ruling of 2026-12-29) |
| `docs/architecture/web-interface.md` | Design decisions | `// Design:` page of `web/editor.go` | "`discard session <id>` writes an audit row, forced or not" | agrees | The row lists what the session lost, and what others lost with it (ruling of 2026-12-29) |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Decisions | `// Design:` page of `config/mask_unread_text.go` | "So `MaskUnreadText` hides everything after a keyword that can name a secret, up to the end of the line" | agrees | A configuration that no parser reads is shown that way (ruling of 2026-12-29) |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Design decisions | `// Design:` page of `config/mask_unread_text.go` | "A configuration that no parser reads is shown with what follows a secret keyword hidden" | agrees | The editor shows such a text through `MaskUnreadText` (ruling of 2026-12-29) |
| `docs/architecture/web-interface.md` | Per-User Editor | `// Design:` page of `web/handler_config_commit.go` | "Explicit discard-all also removes this user's persisted intent from an older browser session." | agrees | It still does. When it would take an entry from a colleague, it asks first in the modal and lists the colleague's changes (C-6, AC-35) |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `web/auth.go` | "The proposed alarm defaults apply together." | agrees | Alarms are not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `web/auth.go` | "Thomas chose the following rule for Resource high at reconnect." | agrees | Alarms are not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `web/auth.go` | "When a critical alarm becomes visible again after its cause clears" | agrees | Alarms are not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `web/auth.go` | "For Force complete on a staged rollout" | agrees | Rollouts are not touched |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `web/auth.go` | "Add the device Alarms tab" | agrees | No fleet page changes |
| `docs/architecture/fleet-interface.md` | Design decisions | anchored to `web/auth.go` | "Do not build the fleet interface in ze by default" | agrees | No build tag changes |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | anchored to `config/yang/coreyang/ze-types.yang` | "rule must declare an explicit disposition" | agrees | Commit validation unchanged |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | anchored to `config/yang/coreyang/ze-types.yang` | "the rules of a `policy route` run in the order they are written" | agrees | No rule is sorted. A saved `insert` is one more operation line, which each rebuild runs from the committed configuration, and a commit gives new entries the order of the screen (AC-5) |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "By default a long-lived stale route is to be withheld from every BGP neighbor that did not advertise LLGR" | agrees | No routing changes |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "so the next command of the account that changes something finishes the cleanup" | agrees | No file has to be kept or repaired by hand after a failed cleanup (AC-38, Transformation Path 3) |
| `docs/architecture/config/change-file-structural-ops.md` | A commit that did not finish | `// Design:` page of `change_file.go` | "`commit now force` applies the changes to the configuration as it is now, `discard all` drops them, and so does `discard <path>` one by one" | agrees | This is the way out where Ze cannot tell whether the commit happened, after a refusal that lists the changes (AC-41) |
| `docs/architecture/web-interface.md` | Per-User Editor | anchored to `cli/editor_parse.go` | "is obsolete. This does not make that source valid for commit: publication keeps" | agrees | A view, a reopening, the snapshot and a discard rebuild from the lenient reader. A save and a commit read strictly (AC-49) |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file_new_config.go` | "Only the changes that were not saved are lost." | agrees | An unreadable change file is written again from the draft, with the saved operations and the `new-config` or `mixed-config` line of each session that has something saved (Transformation Path 12, AC-19) |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file_new_config.go` | "The record of the draft holds a copy for each session that saved something, and it is read only when the change file has no line for that session:" | agrees | So saved changes keep what they were made over, also after the change file was cleared (Transformation Path 12) |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `editor_absent.go` | "It then checks the baseline, before it saves the draft, and again under the lock it writes with." | agrees | An unfinished commit of the account is settled before that check. With the check first, an editor whose creating commit was published and whose cleanup failed would get `ErrConfigCreated` for ever, over the file it created itself |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `editor_baseline_record.go` | "a resume writes that line before anything else." | agrees | The joined baseline line goes first, in the same case (Transformation Path 11). Only settling comes before it |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `editor_absent.go` | "Opening and editing write only the change file, the draft and the notice log of the account" | agrees | A resume says in the log what it replaced, and settling says there what a colleague's forced commit or confirmed discard took. Neither writes the configuration |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `editor_absent.go` | "The stale check of each changed leaf sees the difference, and so does the digest that a deletion, or a setting added in a committed entry, carries: the commit then asks." | agrees | The commit asks as in AC-31 and AC-52. The baseline check itself stays as it was |
| `docs/architecture/config/change-file-structural-ops.md` | A resume | `// Design:` page of `editor_baseline_record.go` | "Every operation of each session is saved, also one that was not saved before." | agrees | C-7. The browser reopens a session through the same resume, and unsaved settings stay unsaved (AC-17) |
| `docs/architecture/config/change-file-structural-ops.md` | A resume | `// Design:` page of `editor_baseline_record.go` | "nothing is lost, and no operation acts twice." | agrees | The draft is written under the old session ids before the change file gets the new one, and once more after it. So a repeat recognises each operation (AC-42) |
| `docs/architecture/config/change-file-structural-ops.md` | A resume | `// Design:` page of `editor_baseline_record.go` | "Of two values for one setting, that of the later session stays." | agrees | The resume names each value it replaced (AC-17) |
| `docs/architecture/config/change-file-structural-ops.md` | A resume | `// Design:` page of `editor_baseline_record.go` | "A setting at or below a name that another of the sessions deletes or renames away stays at that name, and gets a `# ze-joined` line." | agrees | The line makes the commit ask (AC-43) |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `editor_absent.go` | "The notice of another operator's forced commit takes the file too, when that commit left the session nothing pending." | agrees | The notice of a confirmed discard does the same. The notice of a resume never does, because a resume leaves changes pending |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "It copies its structural ops there too, as lines of the record, and keeps them in the change file for the commit." | agrees | The leaves move to the draft. The operation lines stand in both files until the commit |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "a rename moves those of its own session, and a deletion takes them. What another session saved stays where that session typed it." | agrees | An operation acts on the saved leaves once, at the save that brings it in (AC-4, AC-47) |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "another origin under the same account keeps its ownership." | departs | Still true, with the exception of the entry that only the dropped rename or copy made: a change of any other session in it goes with it, after the question (AC-35) |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "The operations that waited: a copy, a member operation or an activation, and what depends on them." | agrees | Same order: operations, then leaves, then what waited, over the changes of every session together. A copy runs again at each rebuild, so it shows its source as it is now (AC-28, Transformation Path 5) |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "A colleague's saved leaves below a deleted entry stay pending, with their owners, and stay out of the deleting session's commit." | agrees | Dropping them at a save would be silent, which Thomas's ruling of 2026-12-27 on ambiguous changes forbids (C-3, AC-34) |
| `docs/architecture/config/change-file-structural-ops.md` | How a change is taken out | `// Design:` page of `change_file.go` | "A change file does not parse: the question says so. Confirmed, the discard leaves that file as it is." | agrees | A discard that takes an entry away names the file and asks, and `discard force` goes on (AC-35) |
| `docs/architecture/config/change-file-structural-ops.md` | How a change is taken out | `// Design:` page of `change_file.go` | "The files cannot be listed, or one cannot be read from the store: the discard is refused, also with `force`." | agrees | The same rule stands in Transformation Path 10, "When force does not help" |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "The entries that other sessions made keep the position they had in the draft." | agrees | The saving session's entries take theirs from its candidate (Rules of the rebuild, "List order") |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "A save uses this plan on the committed configuration, as a commit does, and so does the view of a session." | agrees | Every rebuild starts from the committed configuration and runs each operation at the address it recorded. Nothing is searched for in the draft |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "A saved leaf is in the draft only, also one that its session set at or under a path it had deleted." | agrees | The leaf leaves the change file at the save, like every other leaf, and nothing is written back (AC-22) |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "A rename chain inside one session is coalesced:" | departs | Two limits are added. Nothing is merged into a saved rename, so the two stay two changes until the commit (Thomas on C-2: "two changes"; that they stay so until the commit is this design's choice). Nothing is merged when an operation between the two names either name (AC-29). A file that holds a creation record keeps its renames separate, as today |
| `docs/architecture/config/change-file-structural-ops.md` | When two renames become one | `// Design:` page of `change_file.go` | "Equal lines are counted, so a repeat of a saved line is a new operation." | agrees | Nothing is merged into a saved rename, so two renames with a save between them stay two changes (Thomas on C-2, AC-12). A change carries no number: its line says whether it is saved (C-4, AC-21) |
| `docs/architecture/config/change-file-structural-ops.md` | When two renames become one | `// Design:` page of `change_file.go` | "an operation between them names `b` or `c`, something inside one of them, or something that holds one." | agrees | Such an operation keeps the two renames apart, and so does a creation record in the file (AC-29) |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "The draft is built from the whole program, so it never holds the old name of a created entry that was saved and then renamed." | agrees | A rebuild never makes the old name, so there is nothing to prune (AC-13) |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "Creation programs retain their ordered rename records rather than coalescing away intermediate names." | agrees | The records stay separate and in order, and the commit plans creations from them |
| `docs/architecture/config/change-file-structural-ops.md` | How a change is taken out | `// Design:` page of `change_file.go` | "They take lines out of the change file and out of the draft's record, and the draft is then built again from the committed configuration and what is still saved." | agrees | One rule for a discard, a forced commit and the cleanup after a commit. No leaf is restored by itself, and nothing in the draft is compared or pruned (Transformation Path 9 and 10) |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "Structural directives exist in change files only." | departs | They exist in change files and, behind `# ze-held`, in the saved draft (Thomas, "A", 2026-12-27). Never in a committed configuration |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "A change that a failed save left in both files is one change in the inventory and the review" | agrees | A save writes the draft and then the change file, so a stop between them leaves a change in both, and the repeat finishes it (AC-7, Transformation Path 7). The page gives the order of a save in no sentence of its own |
| `docs/architecture/config/change-file-structural-ops.md` | How a change is taken out | `// Design:` page of `change_file.go` | "The same discard, repeated, finishes." | agrees | The rebuilt draft is written before the change file, so a failed discard can be repeated (AC-7) |
| `docs/architecture/config/change-file-structural-ops.md` | How a change is taken out | `// Design:` page of `change_file.go` | "The draft goes last in a cleanup, because its note is what says that the changes in the change file are published." | agrees | The cleanup after a commit writes the change files first, the committer's and those of the users it overrode (Transformation Path 3 and 9) |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "A discarded creation leaves the draft with the entries it made, the entries around it included, because nothing in the record makes them any more." | agrees | The rebuild makes only what the changes that stay make |
| `docs/architecture/config/change-file-structural-ops.md` | How a change is taken out | `// Design:` page of `change_file.go` | "Somebody has: it is refused with a `DiscardQuestion`, which names them, lists the changes masked, and gives the command with `force`. Nothing is written." | agrees | This is the discard of a rename or a copy that alone made an entry in which somebody else has a change (C-6, C-8, AC-35) |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "Conflict checks and discards propagate that failure before a commit or a write." | agrees | A path that cannot be resolved is never taken for one that meets nothing. A deletion that the schema cannot address is the exception (next row) |
| `docs/architecture/config/change-file-structural-ops.md` | How a change is taken out | `// Design:` page of `change_file.go` | "A path discard keeps and logs it, so it does not block the discard of other changes." | agrees | Every rebuild skips such a deletion and logs it too, whichever session holds it (Rules of the rebuild, AC-15) |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "The draft and the commit both ignore the `create-source` line while the configuration holds its entry." | agrees | A rebuild starts from the committed configuration, as the commit does |
| `docs/architecture/config/change-file-structural-ops.md` | How a change is taken out | `// Design:` page of `change_file.go` | "the operations whose source or target is at or under the path;" | agrees | After `rename a to b`, `save`, `rename b to c`, `save`, the discard of `c` takes the second rename only, so the draft shows `b` (AC-12) |
| `docs/architecture/config/change-file-structural-ops.md` | The shape | `// Design:` page of `change_file.go` | "An operation that does not fit is left out of the draft and logged. Its line stays, so the next save tries it again and the commit of its session judges it." | agrees | The save tells the owner, and the commit is refused with the `discard <path>` that drops the change (AC-33) |
| `docs/architecture/config/change-file-structural-ops.md` | Change Files: structural operations | `// Design:` page of `change_file.go` | "It leaves an activation with no target out of the draft and keeps its line, so the commit can judge it." | agrees | The same rule for an activation (AC-33) |
| `docs/architecture/config/change-file-structural-ops.md` | What a change was typed against | `// Design:` page of `change_file.go` | "A deletion of an entry, a container or a list always has the digest." | agrees | The commit reads the older text by this digest, and asks when what you deleted has changed since (AC-31) |
| `docs/architecture/config/change-file-structural-ops.md` | What a change was typed against | `// Design:` page of `change_file.go` | "The view shows the entry, that text lacks it, and nothing this session recorded makes it, but a pending change behind the view is in it: `^pending:` with the list of the entry." | agrees | A setting typed in a colleague's pending entry says so in the `^` place (Transformation Path 1, AC-52) |
| `docs/architecture/config/change-file-structural-ops.md` | What a change was typed against | `// Design:` page of `change_file.go` | "A value that somebody committed after the session read that text is not recorded, so the commit finds another value than the recorded one and reports a stale conflict with both." | agrees | An edit is compared with the text its screen was built from (Transformation Path 1, AC-32) |
| `docs/architecture/config/change-file-structural-ops.md` | A commit that did not finish | `// Design:` page of `change_file.go` | "an entry, container or list that you delete was committed again or changed since (STALE)" | agrees | The commit is refused with the difference, and `commit now force` deletes it (AC-31) |
| `docs/architecture/config/change-file-structural-ops.md` | A commit that did not finish | `// Design:` page of `change_file.go` | "an entry you set something in is only a colleague's pending change (LIVE), or was one and is not committed (STALE)" | agrees | The commit is refused and lists your settings (AC-52) |
| `docs/architecture/config/change-file-structural-ops.md` | A commit that did not finish | `// Design:` page of `change_file.go` | "A save asks nothing." | agrees | The question comes at the commit or the discard, as Thomas ruled on 2026-12-27. The save only tells what the next commit is refused over |
| `docs/architecture/config/change-file-structural-ops.md` | What a forced commit took | `// Design:` page of `change_file.go` | "The next action of the owner finishes the work in `settle`, before anything else:" | agrees | A `# ze-overridden` line stays in the draft until then, and no save writes another account's change file (AC-51) |
| `docs/architecture/config/change-file-structural-ops.md` | The record of a saved draft | `// Design:` page of `change_file.go` | "A draft that cannot be read is never taken for one with nothing saved." | agrees | The session opens on the committed configuration and says so. A draft without the header counts as one that cannot be read (AC-20) |
| `docs/architecture/config/change-file-structural-ops.md` | The record of a saved draft | `// Design:` page of `change_file.go` | "`discard saved all` acts only on a draft that cannot be read, and asks first." | agrees | `discard force saved all` confirms (C-5, C-9, AC-20) |
| `docs/architecture/doctor-and-health-checks.md` | The phase decides what a check may read | `// Design:` page of `internal/component/cli/doctor_codes.go` | "So a check registers at the phase whose process holds the state it reads. Config and kernel state read the same from both." | agrees | The draft is in the store, which both routes read, so its check takes a config phase, `pre-config` |
| `docs/architecture/config/yang-config-design.md` | Layer 4: The BGP peer pipeline | primary design doc of `internal/component/config` | "`Editor.SaveDraft` validates the committed configuration with this session's changes, which is what its commit would write, so a colleague's saved mistake never refuses a save." | agrees | The check of Transformation Path 6. Another commit can still come between, so `validateStagedTree` runs at each commit write |
| `docs/architecture/config/change-file-structural-ops.md` | Why not decompose into leaf edits | `// Design:` page of `change_file.go` | "A rename counts as exactly one pending change in the diff and count UI." | agrees | One recorded rename is one change |
| `docs/architecture/web-interface.md` | Per-User Editor | anchored to `cli/editor_pending_snapshot.go` | "The unsaved changes are added to the saved ones as a save adds them, so a saved setting is named at the entry's present name." | agrees | The snapshot makes the same rebuild in memory and writes nothing (Transformation Path 13) |
| `docs/architecture/web-interface.md` | Per-User Editor | anchored to `cli/editor_resume.go` | "A resume holds one storage guard but consists of separate writes" | agrees | The writes are listed under "A resume" in the change-file page. After a failure between them, the next save recognises each operation by its text, and resuming again finishes the rest (AC-42) |
| `standards/rfc/short/rfc7950.md` | Compliance Checklist | governing standard of `internal/component/config` | "[RFC7950-8.1-2] [MUST] The running configuration datastore MUST always be valid. (Section 8.1)" | agrees | The draft is not the running configuration. A commit validates the merged configuration as before; this spec changes only what reaches it |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "store the hash of the yang we pre-compiled" | agrees | No YANG or cache change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "A fresh download generates the built-in YANG cache on its first build." | agrees | No generated file |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "The interactive CLI and config editor follow shell key conventions" | agrees | No key binding change |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "The client module MUST NOT define X's settings itself." | agrees | No setting is defined |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | BFD leaves are data to the editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Standardize all BFD clients on the BGP form" | agrees | Grammar unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | The offer reads the same pending changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "The adoption offer is by identity (account and origin)." | agrees | Adoption still goes by account and origin, and whether the other connection is open is not checked (AC-17). One case is refused for as long as it lasts: a session whose commit the daemon is applying (Transformation Path 3). That asks whether a commit runs, not whether a connection is open |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "the one typing the same changes needs; a user whose profile refuses it is offered nothing" | agrees | No permission changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | Session identity is still the operation's user, origin and time |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "The config editor's session verbs are verb first" | agrees | The new forms are verb first too: `discard force ...` and `discard saved all`, under the `config discard` permission. No session verb is renamed, and `discard session <session-id>` keeps its form |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "The allow and deny source lists of a service are checked by the service itself" | agrees | Outside the editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | Outside the editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "is Ze's one named list of addresses and prefixes" | agrees | Groups are data to the editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | Commit validation unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "may stand alone in any address list and means nobody" | agrees | No value is interpreted |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "is accepted and blocks nobody: writing" | agrees | Commit validation unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "the group says nobody on purpose" | agrees | Commit validation unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "and the firewall keeps none of its own" | agrees | No named set is touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "An address group names each source of its members by the form of its entries" | agrees | No leaf name changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "A list may name a defined empty group alongside other members." | agrees | Commit validation unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "with `cidr`, `port-group` with `port`, `interface-group` with `interface`" | agrees | No list name changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Mixed-family groups with usable members remain valid." | agrees | Commit validation unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "The longest matching prefix wins across service" | agrees | No matching rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Equal-length matches on both service lists deny access." | agrees | No matching rule changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "A management access change that would lock out the committing session requires a confirmed commit" | agrees | The lockout check runs on the merged configuration in both commit paths, as before |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | Startup is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Investigate chained set lookups and XFRM marks" | agrees | IPsec is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "An address group has at most one membership source" | agrees | Groups are data to the editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "accepts HTTP and HTTPS without a scheme warning" | agrees | Nothing is fetched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "modifier for the complement of membership" | agrees | Groups are data to the editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Refuse inversion on an empty placeholder" | agrees | Commit validation unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "The 2026-12-12 row above is narrowed under the Linux" | agrees | Commit validation unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "stay separate from unary `address-group`" | agrees | No group kind is touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Groups are data to the editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "The two 2026-12-18 rows above are superseded where they add" | agrees | No list is named in code |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "When the same YANG structure or type is needed in two places" | agrees | No YANG changes. The new words belong to the editor's `discard`, which is not a YANG command |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "for the fixed MSS in firewall and policy routing rules" | agrees | No leaf is named |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Every service that contacts a configured server states the source address of its packets" | agrees | No service setting is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "The source address of the row above is set on each server" | agrees | No service setting is added |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Ze has no built-in server." | agrees | Nothing is contacted |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | IPsec is not touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Completion lists the well-known public DNS servers" | agrees | Only the words after `discard` gain completions. The values of this row are completed as before |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "On a service that binds its own listeners" | agrees | No listener is touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "startup never cuts or prunes" | agrees | Startup reads committed versions, whose format is unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "The shared draft of the session editor keeps the full text of every saved change" | agrees | The draft lists every saved line and is rebuilt from the committed configuration at each write (Transformation Path 4, 5). A change that does not fit is skipped there and refused at the commit. A new rename or delete acts once on the saved leaves of its own session |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Pending changes carry no numbers" | agrees | Lines are compared as text, repeats counted, so a second equal delete is a new line (AC-21). The digest on a line names the committed text it was typed against, and `^pending:` says that it was typed in a colleague's pending entry. Neither numbers the change nor says what the draft holds |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "When Ze cannot tell what the operator meant" | agrees | No save asks. The commit and the discard ask in the cases of the table under Transformation Path, a setting in a colleague's entry that is not committed included (AC-52). A resume keeps the later of two values and says which one it replaced (AC-17), so nothing is dropped silently |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "An entry renamed, saved, and renamed again shows as two pending changes." | agrees | Nothing is merged into a saved rename (AC-12) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "When you delete an entry in which a colleague had saved an edit" | agrees | A delete strikes only the saved leaves of the session that typed it. The colleague's edit stays pending, and the commit asks (AC-34) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "clears a shared draft that Ze cannot read" | agrees | As ruled, for the shared draft of a configuration (AC-20). The draft inside an artifact, one account's private copy, is cleared with the artifact's existing key delete, which does not ask |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "`discard force <path>` confirms a discard that Ze stopped." | agrees | The three forms, with `force` before the path, in the editor, the web terminal and the CLI bar, and the checkbox in the browser (AC-35, AC-44). `request config artifact session discard` has no confirming form: its refusal prints the commands that clear the way |
| `docs/architecture/config/yang-config-design.md` | Design decisions | primary design doc of `internal/component/config` | "Refusing a resume because the two sessions touch the same entry" | agrees | No resume is refused for a clash, and the operations of both sessions are saved (AC-43). The order is exact within one session. Between two sessions that were open together, the one that started first goes first (Task) |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `cli/editor.go` | "No default: refuse to start Looking Glass" | agrees | The looking glass has no editor |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `cli/editor.go` | "Login form + session cookie" | agrees | Login unchanged |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `cli/editor.go` | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | No route changes |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `cli/editor.go` | "RBAC profile against the underlying show commands" | agrees | No permission changes |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `cli/editor.go` | "A browser that presents no credential to the web UI" | agrees | Login unchanged |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `cli/editor.go` | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | No mode is named |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `cli/editor.go` | "The looking glass is a public service that needs neither TLS nor authentication." | agrees | No listener changes |
| `docs/architecture/web-interface.md` | Design decisions | anchored to `cli/editor.go` | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | No listener changes |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "it keeps the line intact and places an inline" | agrees | Implied display unchanged |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "Everything on the bus is a participant named by its configuration path." | agrees | The bus is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "replaces the destinations its messages have by registration" | agrees | The bus is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "list limits who may address a participant" | agrees | The bus is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "The bus enforces them when it receives the message" | agrees | The bus is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "compile into one filter per participant" | agrees | The bus is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "The bus does not arbitrate between participants" | agrees | The bus is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "One display shows every registered default beside what the operator wrote" | agrees | The bus is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "Keep allowing plaintext gNMI on loopback" | agrees | No listener changes |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | No access changes |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "Route distribution that is not normal BGP distribution is controlled on the bus only" | agrees | No routing changes |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "goes to a destination peer on the direct rail" | agrees | No routing changes |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "The dissemination role graph is compiled once per input generation" | agrees | The bus is not touched |
| `docs/architecture/api/architecture.md` | Design decisions | anchored to `config/api_credential.go` | "commits its recorded changes (delta against its starting configuration), never its whole candidate snapshot" | agrees | API sessions keep their in-memory operations and use no draft (AC-23). The row also says that on an overlap SSH and the web show the difference and ask for confirmation. Every question of this spec does: it lists the changed settings with old and new value (AC-50) |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` page of `config/bgp_blocks.go` | "The short form at the edge of the tree is a screen display only." | agrees | Printers unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` page of `config/bgp_blocks.go` | "A list the printer groups into one multi-entry block" | agrees | Printers unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` page of `config/bgp_blocks.go` | "A validation hint whose line is the line that opens a context" | agrees | Hints unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` page of `config/bgp_blocks.go` | "A deactivated list entry never shares its key with another entry of the same list." | agrees | No key is created. Operations keep their recorded addresses |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` page of `config/bgp_blocks.go` | "refuses a config name the folder's store holds as a stored config" | agrees | Which file opens is unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` page of `config/bgp_blocks.go` | "of a BGP peer, a group and a dynamic group holds" | agrees | No leaf changes |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` page of `config/bgp_blocks.go` | "A BGP configuration where the address of a single peer is inside the" | agrees | Commit validation unchanged |
| `docs/architecture/config/syntax.md` | Design decisions | `// Design:` page of `config/bgp_blocks.go` | "A duplicate watchdog route, or a watchdog route of an address family Ze does not know" | agrees | Startup is not touched |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `config/apply_env.go` | "Every registered environment setting automatically exposes a matching GNU" | agrees | No environment setting |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `config/apply_env.go` | "Configuration settings remain in their own configuration blocks" | agrees | No setting |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `config/apply_env.go` | "The precedence order in the first 2026-12-24 row above is superseded" | agrees | No setting |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `config/apply_env.go` | "An environment-only bootstrap variable" | agrees | Which file opens is unchanged |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `config/apply_env.go` | "Syslog accepts hostnames as well as addresses" | agrees | Logging is not touched |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `config/apply_env.go` | "Logging configuration lives under" | agrees | Logging is not touched |
| `docs/architecture/config/environment.md` | Design decisions | anchored to `config/apply_env.go` | "supports multiple syslog hosts" | agrees | Logging is not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to `config/apply_env.go` | "Start interfaces first, then configured SSH independently of BGP" | agrees | Startup is not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to `config/apply_env.go` | "Start eligible routing protocols in ascending order of configured" | agrees | Startup is not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to `config/apply_env.go` | "Start configured SSH without waiting for VPP firewall programming." | agrees | Startup is not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to `config/apply_env.go` | "Stagger eligible routing protocol starts by one second" | agrees | Startup is not touched |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to `config/apply_env.go` | "govern configuration apply order on boot, recovery and live commits" | agrees | Replay order builds the text of a commit, not the order it is applied in |
| `docs/architecture/hub-architecture.md` | Design decisions | anchored to `config/apply_env.go` | "Order BGP in the routing configuration apply sequence by" | agrees | Apply order is not touched |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "The pipe wins: a command path names the subject and stops" | agrees | `discard` is an editor verb that changes the draft, and `force` confirms that change. It is neither scope nor presentation of an answer, so it is no pipe |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "A pipe operation works on the answer of the command before it." | agrees | No pipe changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "When BGP graceful restart is enabled, reserve storage for its restart marker" | agrees | Another marker, in its own storage |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "a record holding scalar keys beside a nested list renders" | agrees | No answer changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "are retired into" | agrees | No show command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "are declarative through configuration editing and" | agrees | This spec makes the commit of an interface edit publish what was typed |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "they change the machine's state directly, in place of the Unix commands" | agrees | No shell command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "Each operational subject owns one rich, logically nested data tree." | agrees | No show command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "are standard pipe commands across subjects" | agrees | No pipe changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "fits the terminal horizontally" | agrees | No rendering changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "Identity-keyed maps no longer exist in" | agrees | No answer changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "Carry both fields with distinct meanings on all five commands" | agrees | No answer changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "Uniform route payload shape and pipe lookup" | agrees | No answer changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "keys declares one default selector" | agrees | No selector changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "When the one word typed after a command names a view that command registers" | agrees | No dispatch changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "is refused by the dispatcher with a problem, a why and a fix" | agrees | The new refusals carry the same three parts (AC-19, AC-20) |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "The type belongs to the command's key" | agrees | No selector changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "the value is a registered BGP address-family name only" | agrees | No selector changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | No spelling is retired. A draft of an earlier build is refused with a way out (AC-20), and nothing converts it. A change file of an earlier build is read, because only its deletion lines lack something: their commit asks |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "A command may not register a view" | agrees | No view is registered |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "A configured object whose name is the word of a child command" | agrees | No command tree changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "is an IP form and only an IP form" | agrees | No show command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "it narrows the command's own data, in the daemon or the plugin" | agrees | No pipe changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "The BGP peers are their own subject" | agrees | No show command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "answers the peer rows themselves, a list, not the overview record" | agrees | No show command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "answers the BGP summary as the summary command of the other NOSes does" | agrees | No show command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "the state cell of each peer of" | agrees | No show command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "A transition row of" | agrees | No show command changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "Every operational JSON key and every displayed CLI table heading is plain English" | agrees | No key or heading is added |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "The key still accepts peer selectors" | agrees | No selector changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "matching one remote IPv4 or IPv6 address" | agrees | No selector changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "selects peers in remote AS 65001" | agrees | No selector changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "selects a configured name only" | agrees | No selector changes |
| `docs/architecture/api/commands.md` | Design decisions | `// Design:` page of `config/archive/cmd/archive.go` | "A named commit holds announcements through its own action" | agrees | That commit holds routes, not configuration |
| `docs/architecture/storage-backends.md` | Design decisions | anchored to `config/artifact/directory.go` | "Configuration restore uses the active saved filter records in an existing backup." | agrees | Backups are read as before; a backed-up draft carries its record with it |
| `docs/architecture/storage-backends.md` | Design decisions | anchored to `config/artifact/directory.go` | "During a live configuration restore, stage the selected configuration with its filter inputs." | agrees | Restore is not touched |
| `docs/architecture/storage-backends.md` | Design decisions | anchored to `config/artifact/directory.go` | "Keep the BGP graceful-restart marker beside the database" | agrees | No stored key is added; the record sits inside the draft |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP" | agrees | Commit validation unchanged |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "by one verdict that is the same at each" | agrees | Commit validation unchanged |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | Commit validation unchanged |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "Every data-plane selector names the plane it programs" | agrees | No backend is named |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No routing changes |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "next-hop intent exposed in two authoring forms" | agrees | No routing changes |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "are BGP engine steps compiled into" | agrees | No routing changes |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "use standard last-write-wins folding" | agrees | No routing changes |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "are refused on import chains at config load" | agrees | Commit validation unchanged |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "applies only to forwarded routes and preserves the originator-chosen next hop" | agrees | No routing changes |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "is published through one queryable implied-filter seam" | agrees | Implied display unchanged |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "Ze always starts." | agrees | Startup reads no draft and no change file |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "is superseded for the start: ze starts, that feature stays off" | agrees | Startup is not touched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "hold the boot: when one fails at boot, ze does not start in service" | agrees | Startup is not touched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "Each plugin registers its own implied entry in" | agrees | No plugin is added |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "ze keeps only the management plane running" | agrees | Startup is not touched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "Configuration apply order is independent of process startup." | agrees | Apply order is not touched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "reaches the peers without the reactor lock" | agrees | The reactor is not touched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "choose their peers under the lock, release it, and then write" | agrees | The reactor is not touched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "An incomplete BGP peer definition, an undecodable peer family" | agrees | Startup is not touched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "An accepted configuration commit retries every BGP neighbour" | agrees | What follows an accepted commit is unchanged |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | Member edits keep their form (AC-5, AC-25) |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "Table-0 MPLS ingress pushes flow through" | agrees | No routing changes |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "authorization profiles that `docs/guide/authorization.md` promises" | agrees | No permission changes |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "A BGP prefix-list entry may name an address group" | agrees | Entries are data to the editor |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | No session changes |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "left out because its configuration was refused" | agrees | Startup is not touched |
| `docs/architecture/core-design.md` | Design decisions | `// Design:` page of `config/backend_gate.go` | "a service that fails a post-parse check (other than a policy route) is still left out alone" | agrees | Committed versions keep their format |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | anchored to `config/plugin_map.go` | "runs inside the daemon only, for now" | agrees | IPsec is not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | anchored to `config/bus_validate.go` | "starts each declared external program in query mode" | agrees | No program is started |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | anchored to `config/bus_validate.go` | "runs as one VRF-aware process serving all network instances" | agrees | No plugin process changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `config/cli/cmd_edit.go` | "Every engine operation names the message it carries or" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `config/cli/cmd_edit.go` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `config/cli/cmd_edit.go` | "At boot, a plugin that only an optional dependency edge loads" | agrees | No plugin loading changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | anchored to `config/cli/cmd_edit.go` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | No grant is added |
| `docs/architecture/cli/command-completion.md` | Design decisions | anchored to `config/cli/cmd_edit.go` | "completes its value from that declaration" | agrees | Only the words after `discard` gain completions. The values of this row are completed as before |
| `docs/architecture/fleet-config.md` | Design decisions | anchored to `config/cli/cmd_edit.go` | "A reload that changes the certificate a serving hub's managed listener presents" | agrees | Certificates are not touched |
| `docs/architecture/fleet-config.md` | Design decisions | anchored to `config/cli/cmd_edit.go` | "Allow first provisioning and later edits from the device" | agrees | A fleet editor that saves uses the same draft code and gets the same fix |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `// Design:` page of `config/cli` tests | "The token-position rule for operational commands stays unchanged." | agrees | The new words stand in fixed places before the path, as `all` and `session` do |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `// Design:` page of `config/cli` tests | "The BGP Egress Peer Engineering and link-state exporter configuration paths are" | agrees | No configuration path changes |
| `docs/architecture/resolve.md` | Design decisions | anchored to `config/cli/import_host_dns.go` | "Ze itself never reads or uses" | agrees | Nothing is resolved |
| `docs/architecture/resolve.md` | Design decisions | anchored to `config/cli/import_host_dns.go` | "Ze CLI commands obtain their DNS servers from the local Ze configuration" | agrees | Nothing is resolved |
| `docs/architecture/resolve.md` | Design decisions | anchored to `config/cli/import_host_dns.go` | "Local CLI DNS configuration lives in the standard" | agrees | Nothing is resolved |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `config/cli` validate tests | "checks only the kernel capabilities it actually requires" | agrees | No interop scenario is added |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `config/cli` validate tests | "End the historical 4.2 api-flow comparison" | agrees | Not touched |
| `docs/architecture/testing/interop.md` | Design decisions | anchored to `config/cli` validate tests | "Repair the scoped VPN helper startup race" | agrees | Not touched |
| `docs/architecture/appliance/self-update.md` | Design decisions | anchored to `config/cli/validate_route.go` | "The automatic update is for Linux only." | agrees | Not touched |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `// Design:` page of `config/compiled_out_root.go` | "is a dependent gate of" | agrees | No build tag changes |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `// Design:` page of `config/compiled_out_root.go` | "Every shipped optional feature is default-on and compile-out-able" | agrees | A correction of the editor, not an optional feature |
| `docs/architecture/address-group-owner.md` | Design decisions | anchored to `config` option files | "a list fed by DNS names becomes a member source of" | agrees | Groups are data to the editor |
| `docs/architecture/address-group-owner.md` | Design decisions | anchored to `config` option files | "Move the bounded change log for sourced address groups" | agrees | Another log |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `// Design:` page of `config/lg_transport.go` | "The looking glass may serve plain HTTP" | agrees | No listener changes |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `// Design:` page of `config/lg_transport.go` | "The web and looking glass use the shared" | agrees | Certificates are not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `// Design:` page of `config/lg_transport.go` | "A certificate that cannot be presented never stops ze from starting." | agrees | Certificates are not touched |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `// Design:` page of `config/lg_transport.go` | "answers on every listener the operator configures, HTTP or HTTPS" | agrees | No listener changes |
| `docs/architecture/route-selection.md` | Design decisions | anchored to `config/loader.go` | "The BGP RIB resolves next hops against directly connected networks" | agrees | No routing changes |
| `docs/architecture/fleet-alarms.md` | Design decisions | anchored to `config/loader_extract.go` | "After the configured offline grace period from declaration" | agrees | Alarms are not touched |
| `docs/architecture/mcp/overview.md` | Design decisions | `// Design:` page of `config/mcp_target.go` | "MCP gives no access to a caller that did not log in." | agrees | No access changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to `config/plugin_verify.go` | "Ze excludes BGP route-flap dampening (RFC 2439)" | agrees | No routing changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to `config/plugin_verify.go` | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | No routing changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to `config/plugin_verify.go` | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | No routing changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to `config/plugin_verify.go` | "A peer's link scope is published by the watch fan-out" | agrees | No routing changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to `config/plugin_verify.go` | "A commit that removes an address BGP uses is refused." | agrees | The check runs on the merged configuration as before |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | anchored to `config/plugin_verify.go` | "The loss of its local address does not stop an established session." | agrees | No routing changes |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `// Design:` page of `config/rib_distance.go` | "the families implemented are the same in both side" | agrees | No routing changes |
| `docs/architecture/aaa-tacacs.md` | Design decisions | anchored to `config/schema.go` | "is handled as Nokia SR OS handles it, with nothing to configure" | agrees | No login changes |
| `docs/architecture/provisioning/image-server.md` | Design decisions | anchored to `config/service_blocks.go` | "An enabled image server names the interfaces it listens on" | agrees | No setting changes |
| `docs/architecture/config/system-update.md` | Design decisions | `// Design:` page of `config/system/backend.go` | "A Ze release is named YY.WW.DR" | agrees | Not touched |
| `docs/architecture/config/system-update.md` | Design decisions | `// Design:` page of `config/system/backend.go` | "is the build's number within its UTC day" | agrees | Not touched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An edit typed in a session editor (SSH, attached console, `ze config edit --backup`, web), or a `load`, records a line in the account's change file.
- `save`, `commit`, `discard`, `resume session`, opening an editor and a forced commit by another user read the change file and the draft.

### Transformation Path
The draft's **record** is two things: the saved leaves with their owners, as today,
and the line of each saved operation, behind `# ze-held`. The rest of the draft is
computed from it. The first line of every draft is the **header** `# ze-draft`. A
draft without it cannot be read, so a draft whose record is missing is never taken
for one that holds no saved operation. A draft can also hold one kind of **note**,
`# ze-publishing`: a commit of the named session was about to publish (step 8). And
it can hold `# ze-overridden` lines: changes that a forced commit, or a confirmed
discard, took from another user and that may still stand in that user's file.
Last, `# ze-joined` lines: settings that a resume put into one session together with
the delete or rename of another session that removes their entry (step 11).

Whether an unfinished commit happened is found by comparing the **stored**
configuration (`ReadAuthorityConfigWithGuard`) with the two digests in its note.
The active read is not used, because in rescue mode it answers an earlier version.

1. **Type.** An edit goes to the change file as today. It is compared with the committed text its screen was built from (`Editor.originalContent`), not with the file committed at typing time, so a commit made after you opened the editor and before you typed is asked about too. Opening, every rebuild of the view, and the refresh after a colleague's save build the view as in step 13 and set that text with it. A leaf's previous value is read from it, and a deletion stores its SHA-256.
   - **A setting in a committed entry.** A line that sets a leaf, adds or inserts a member, or creates something, and has no previous value, stores the same digest when that text holds a list entry around it, looked up at its committed address. A line with nothing there belongs to an entry that this session made. Nothing stored today tells the two apart, because the previous value is empty in both.
   - **A setting in a colleague's pending entry.** The same line can stand in an entry that the screen shows, that the committed text behind the screen lacks, and that no change of this session made. Then only another session's pending change made it, or nothing makes it any more (the table below). The line says so in the same place, with `^pending:` and the list that the entry belongs to, its name without keys, as in `^pending:interface/dummy`. With several such entries around the setting it is the list of the innermost. This form replaces the digest, also when an entry further out is committed, because its check covers that entry too (the table below).
   - **Who made an entry.** A creation or a copy makes it. So does something set in it, unless the line itself says that the entry was there already, by either form. A `create-source` line makes nothing, because the operator never asked for it. So the second setting typed in a colleague's entry says the same as the first, also when the colleague has dropped the entry in between. When the screen still shows an entry and no change of anybody is left in it, the session itself left it behind, so the session makes it. The entries around a change are judged from the innermost one out. Two users who each create `x` with `set`, neither seeing the other, both made it, and neither line says anything. The browser shows one session's changes alone, so there an entry that is not committed is always your own. A rename makes the new name only when the old one was committed or made. So renaming an entry that a colleague has dropped does not silence the question, which then names the new entry. At the commit only what this session made counts, because a commit publishes nobody else's changes.
   - **How it lasts.** Both forms are part of the line, like the previous value, so a save and a resume carry them, and so does a rename: the digest is looked up at the committed address, and a list keeps its name when an entry in it changes its key. A copied setting is judged again at its new address, where the copied entry counts as new, made by the copy. Typing again over your own pending setting keeps what its line had.
   - **In the file** both stand in the `^` place, which is free on such a line. A previous value that itself looks like one of them is written in quotes, so they are never confused.
2. **Merge.** Two renames become one only when neither is saved and no operation between them names either name. In a change file that holds a creation record none are merged, as today.
3. **Settle.** Before an account does anything with its change file, typing an edit included, it finishes its own unfinished commit. The `# ze-publishing` note names a session, the SHA-256 of the stored text the commit was about to replace, and that of the text it was about to publish. Checked in this order:
   - *Stored is the published text.* The commit happened. The lines and leaves the draft lists for that session leave the change file, then the draft, and the note goes.
   - *The staged candidate holds the published text.* The commit is running. A candidate with another text belongs to another commit and does not count. A save, commit, discard or resume of that session's changes, `discard session` typed by someone else included, and an edit in that session, are refused with "your commit is still being applied". No time limit ends the refusal, because an apply has no fixed longest duration, and a second application could start beside the first. The candidate ends it: it goes when the daemon has answered, and a candidate left by a daemon that stopped goes when `ze` starts again, as today. Until then nobody can commit anything, as today, because one candidate can be staged at a time. The refusal says both. An artifact has no daemon and admits one editor at a time, so a candidate found in it runs nothing and does not count here: a save and a discard work. A backup keeps its candidate on purpose, so a commit in the artifact is refused beside it, as today. The refusal is the design's own choice.
   - *Neither of these.* Another publication followed before the cleanup was done: a rollback, a restore, a hub push, an API commit, or a colleague's commit. Or the daemon stopped before the commit was published. Ze cannot tell whether this one happened. That the replaced text is stored proves nothing, because a rollback puts it back. The note stays, and one rule holds whatever the failed cleanup had already written:
     - **The draft says what that commit held.** A cleanup writes the change file first, so that file can have lost the lines already. The account's next save, commit, discard or resume first writes back the lines that the draft lists for the session and the file lacks, compared as in step 4. From then on it makes no difference where the cleanup stopped.
     - The shared draft and the session's view show the committed configuration with the session's saved settings, and without its deletes, renames, copies, creations, activations and member operations. The session is told when it opens and at each save.
     - `commit now` is refused. It lists the changes, and says that they may already have been applied.
     - `commit now force` applies all of them, settings and operations, to the configuration as it is now: once more, if they had been applied. A change that no longer fits it is refused even then, with the `discard <path>` that drops it, like any other (the table below).
     - To decline, `discard all` drops them from both files, and `discard <path>` drops one. When nothing listed for the session is left, the note goes too, so the session works as before. The committed configuration stays as it is.
     - What that commit had overridden stays pending for its owners, and a conflict with it is asked about. Its `# ze-overridden` lines go with the note.
     - A new edit in the session is refused and names `commit now force` and `discard all`. The refused edit follows what an unreadable change file does today.

   **A colleague never writes another account's change file here, and never touches its note, except by `discard session <id>` (below).** A colleague's rebuild applies the operations of the session a note names only while that commit is running. In every other case it leaves them out and copies lines, leaves and note into the new draft. The saved settings can stay in the content: applied to a configuration that has them, they give the same value. For the same reason a colleague's commit does not count as pending what a note shows as published. In the "neither" case the changes do count as pending, and a conflict with them is asked about like any other.

   **What others took from this account is finished here too.** A `# ze-overridden` line that names a committing session shares the fate of that session's note. When the note goes because its commit happened, the session is struck from the lines that are left, so a later commit of that session cannot take them away. A line with no session is done, and so is one whose note shows the commit as published. A discard writes its lines with no session. For each line about this account that is done, the account's own next action removes exactly that text from its change file and from what the draft lists for it, tells the user with the existing notice (once: not again when the notice log already has it), and then strikes the line from the draft. A value the user typed since is other text, and stays. Until then a done line counts as pending for nobody. So no save ever writes another account's change file. Only the cleanup of a forced commit, a confirmed discard, and `discard session <id>` of another account's session do, the last two under the `config discard` permission, as today. `discard session` treats the note of the session it names as its owner's own `discard all` would: refused while that commit runs, the cleanup finished when it was published, and the changes and the note dropped in the "neither" case.
4. **Save, the record.** The session's new operations are the lines of its change file that the draft lacks, compared as text, in order, repeats counted. A line that the draft lists under another session id of the same account, where the change file has the same line under this session's id only, is held too: a resume changed the id in the file and did not reach the draft (step 11). The draft takes the id of the file, for the line and for a note that names the other session, and nothing acts again. Each acts once on the saved leaves of this session: a rename moves them, a delete strikes them. A leaf of any other session, one of the same account included, stays at the address where it was typed. So when a colleague sets a leaf in `a` after this session typed `rename a to b`, the draft shows `b` with the committed content and an `a` that holds only her setting, and the commit of either asks (LIVE, as today). A leaf she sets in `b`, having seen the renamed entry, stays at `b`, and the moved leaves join it there. Typing a rename follows the same rule in the change file and in the editor's memory (`writeThroughRename`). Then the session's unsaved leaves join the record, each as the last value of its leaf. The session's operation lines become exactly those in its change file. One that is saved already keeps its place among the lines of the other sessions, and only a new one goes behind them, so a save with nothing new changes nothing (AC-10).
5. **Rebuild.** The committed configuration is read first. A save and a commit read it strictly and refuse, naming the line, when it holds one this build does not know. A view, an opening, a resume, the discard snapshot, a discard, a settling and a cleanup read it with `parseEditingConfig`, as today, so such a line never stops a user from looking or discarding. A draft they write without that line harms nothing: the draft's content is only shown, and a commit takes the committed text itself. Then, over all sessions together: (a) the operations, each session's planned on its own as a commit plans them; (b) the saved leaves, in their stored order; (c) the operations that waited.
6. **Check.** The save validates the committed configuration with this session's changes alone, which is what its commit would publish. Another user's change can therefore not refuse it. In the "neither" case of step 3 the check includes the operations that the draft leaves out and that still fit, because `commit now force` would publish them.
7. **Write.** The draft goes out in one write, then the change file without the session's leaves. The save answers success, with a notice for each of the session's own changes that a commit would refuse.
8. **Commit.** It replays the change file's operations and the draft's leaves on the committed configuration, as today. Before that it asks what the table below lists, and it asks three times: before it validates, before it saves, and again under the lock it publishes with. So a commit refused by one of the first two saves nothing. Only a question that came up in the moment after them is asked after the save. With nothing left to ask, it writes the `# ze-publishing` note into the draft, under the lock it holds, and then publishes or stages. In the same write a forced commit lists what it overrides, one `# ze-overridden` line per change: the committing session, then the colleague's line as their file or the draft holds it. What a dropped rename or copy takes along is listed too. If that write fails, the commit is refused and nothing is published. An error does not by itself say that nothing was published: the daemon can answer one after it has made the candidate active. So after an error the commit clears the candidate if it staged one, never one of another commit, and compares the stored text. *The published text:* the commit happened, step 9 runs, and the answer says that the configuration is stored and gives the error as a warning. *Still the replaced text:* nothing was published, and the note and these lines go. Here, unlike in step 3, that text is enough: the comparison follows the answer at once, and no rollback can be published while the candidate is staged. *Another text,* or a removal that fails: the note stays, and the account is asked at its next action (step 3, "neither").
9. **After a commit**, direct or staged, the committer's cleanup does not compare anything: it knows that its commit succeeded, whatever was published after it. It removes what the draft lists for the session. The committer's change file is written first, then the change file and the notice of each overridden user, and the draft last. The note and the list of what was overridden are in the draft, so a failure before its write leaves both standing: step 3 finishes the committer's part at the committer's next action, and each overridden user's part at that user's own. With the draft first, they would be gone while the change files still held the lines. The draft is rebuilt on the new committed configuration, without everything `commit now force` overrode. A `# ze-overridden` line stays only for a user whose file or notice could not be written, and the forcer is warned (`overriddenNotDiscarded`). The draft is removed when the record is empty and no such line is left. A draft that held only operations of others is no longer removed.
10. **Discard.** What is dropped leaves the record, the draft is rebuilt and written once, then the change file is written. `dropIdleSources` runs before that write, on the record in memory.
    - **When it asks.** The question is decided before any leaf is applied, because a leaf brings its entry back and would hide the loss. The operations alone are run on the committed configuration twice, with the ones to drop and without them. A discard asks when a name that a dropped rename or copy made exists in the first result and not in the second, and another session has a change at or below that name, saved or not. The operations to drop count in the first run also where a note leaves them out of the draft. A delete, rename or copy that another session made of that name is left out of both runs: it is the change the question is about, and a delete would otherwise hide the name. So discarding `rename a to b` asks when a colleague has deleted `b`.
    - **Who sees which name.** The two runs are made for two views. Every other account sees saved operations only. The account whose session loses its changes also sees that session's unsaved ones. A colleague can have saved a rename or a copy of the lost entry. The name that made is lost with it, and so is what a third user set there.
    - **When force does not help.** While the daemon applies the commit of somebody who would lose a change, the discard is refused, forced or not, because that change can still be published. It is also refused, forced or not, when the change files cannot be listed, or when one cannot be read because the store does not answer. A change file that does not parse is a question, and force passes it.
    - **An entry made by `set` or by a creation never asks here.** A colleague's settings in it stand by themselves: the entry stays in the draft with them, and nothing of theirs is lost. When they were typed in your entry, the colleague is told at the next save and asked at the commit (the table below).
    - **Confirmed**, the colleague's changes there are dropped with a notice. The draft is written first, with a `# ze-overridden` line for each, then this session's change file, then the file and the notice of each colleague, and then the draft a second time, without the lines that are done. A line stays only for a colleague whose file or notice could not be written, or for all of them when the second write of the draft fails. The answer then warns and names them, and the next action of each one does what is left (step 3).
11. **Resume**, one implementation for the editor, the web and an artifact (C-7). It saves the same whether or not the sessions clash. The sessions involved are the resumed ones and the resuming one. They are taken oldest first, each one's operations in the order they were typed, and both files keep that order. A line carries the start time of its session and no time of its own, so between two sessions that were open together the start decides. Settling comes first (step 3). Then, as today, the `new-config` or `mixed-config` line: when another of the sessions has saved changes, and the line of the resuming session does not say the joined baseline yet, the change file gets that line before anything else is written, and an open editor takes the joined baseline too (`recordJoinedBaseline`). Then these writes, in this order and under the same lock, with the notice of the replaced values (below) between the first two:
    - The draft: the unsaved operations of each session involved are saved under its own id (step 4), so each acts on its own leaves only. A setting that one of them typed at the old name of another's rename stays at the old name, and shows there in the draft. Unsaved settings stay unsaved. For each setting, saved or not, at or below a name that a delete or the old name of a rename of *another* of these sessions removes, the same write adds a `# ze-joined` line: the new session id and the path of the setting. The check of step 6 is not made, because the commit makes it.
    - The change file, with the new session id on every operation and on the settings, and the joined baseline line. Only the settings of a session that started later than the resuming one keep their id for now, with the same baseline line for that session: under the new id, a repeat after a failure would take them for older than what that session saved.
    - The draft, with the new id on lines, leaves, a note, the `# ze-overridden` lines of that note, and the `# ze-joined` lines of an earlier resume. Of two values for one setting, the later session's stays, saved or not. A note left in the "neither" case comes along. When a second session has changes too, that note no longer names a text, so the merged commit asks, and no later publication can settle it for changes it never covered.
    - The change file once more, only when settings of a later session kept their id: they get the new one now.

    **What a resume says.** Where two of the sessions hold a different value for one setting, or one of them deletes the same leaf that the other sets, the older side is replaced. (A deleted entry with a setting in it is the case of the `# ze-joined` line below, and nothing is replaced there.) The resume tells the account so: each setting with the old and the new value, through `RenderPendingChanges`, secrets masked. Where one side is a deletion, the text says that. Equal values are not mentioned, and a resume that replaced nothing says nothing. No question is asked, because nothing is published yet, and the operator can set the old value again.
    - *How it travels.* One entry in the account's notice log, for all the values of that resume, so the limit on the log, its newest 64 lines as today, cannot cut a part of it. Its text names the resume, and no forced commit. It is written after the first draft write and before the change file gets the new session id, which is the first write that loses a value. When it cannot be written, the resume stops there, and no value is lost. After a failure further on, the notice can be early, and it is never missing. A repeat adds only the settings that no waiting entry of the log lists with the same two values. An artifact command writes no log: it changes the artifact as a whole or not at all, so its answer is enough.
    - *Where it shows.* In the editor, in the answer of `resume session`, below what was taken over: it prints what waits in the log, and that editor does not show it a second time. In the browser, which resumes by itself when it reopens your work, in the notification bar, like the notice of a forced commit. In an artifact, in the `warnings` of the answer of the session command that resumed. `commit` sets that field today, so it adds its own warnings to those of the resume and overwrites none.

    After a failure between the change file and the second write of the draft, every operation is already in the draft, so step 4 recognises it under the new id. The saved settings are still pending under the old session, and `resume session` again takes them.

    **A `# ze-joined` line makes the commit ask.** Such a setting brings back an entry that the operator removed in the other session, with that setting only. Before the resume the two sessions were a LIVE conflict. After it everything has one session id, and the lines look like those of one session that deleted the entry and then set it again, which means it. The line keeps the difference. The commit asks while the session holds both the setting and a delete or rename that removes a name at or above it. The line goes at the draft write that finds one of the two gone: discarded, struck or published.
12. **Clearing an unreadable change file**, by `discard all` or `/config/recover`: the file is written again from the draft's held operations and baseline marks for that account. `discard all` leaves out its own session. What was published, or taken by a forced commit, is not written back. When the draft cannot be read either, `discard all` changes neither file and names the command that clears the draft, and `/config/recover` removes the change file and says that the saved draft cannot be read either. It leaves the draft as it is. A recovery form that promised to keep the saved changes is refused when the draft has become unreadable since. Each session that keeps saved changes also gets its `new-config` or `mixed-config` line back from the draft's record. With nothing to write, the file is removed. Unsaved changes in it are lost, as today. A save writes the copy of that line in the draft with the changes. Accepting the configuration as it is (`takeBaseline`, which `RefreshCommittedView` can reach with saved changes) changes the copy too, before the change file. When the second write fails, the operator gets the error and the open editor keeps refusing, as today. A reopened editor then reads the old line, which counts, and refuses as well. Where there was no old line, it reads the copy, which says what the operator had just accepted.
13. **Session view, reopening, discard snapshot.** The same rebuild in memory, with the account's unsaved changes added. A view settles in memory and writes nothing. Reopening in the browser, and every artifact session command, resumes (step 11) as today. The web shows one session's changes alone.

**An editor that may create its configuration** (`NewIsolatedCreatingEditor`, `cli/editor_absent.go`). It remembers whether the configuration existed when its changes were made, and refuses a commit when that is no longer so. Five rules follow:

- **Settling comes first.** Step 3 runs before the editor reads or checks that baseline, at a resume and at a commit, and a note whose commit happened takes the session's `new-config` mark with it. The check then still comes before the save, and again under the lock of the commit. Otherwise a first commit whose cleanup failed leaves the mark beside the configuration it created, and a reopened editor refuses every commit.
- **The note can say that there was no configuration before.** That is a word of its own in the place of the replaced digest, never a digest. "Still the replaced text" then means that no configuration is stored. An active pointer that names a missing version is damage, not absence, and is an error.
- **The note is written after `refuseEmptyCreation`**, so a commit refused because it leaves nothing writes none.
- **The digest of an empty text stands for no configuration.** It is compared as an empty configuration and is not looked up in the history, which holds none because a first commit makes no backup.
- **A resume never picks one of two baselines.** When it joins a session with the mark to one that has pending changes and no mark, neither wins: the joined session gets the `mixed-config` line, every commit is refused with `ErrConfigMixed`, force included, and the candidate is kept until the operator accepts the file as it is or discards all. The change of ids keeps the mix. A session with nothing pending takes no part. The rule was agreed with the session that builds this editor, which writes it on `change-file-structural-ops.md`.

Every rebuild and every commit reads the committed configuration through this editor's readers (`readCommitted`, `readCommittedForCommit`), so that no configuration reads as an empty one here and as an error in every other editor.

Rules of the rebuild:

- **What does not fit is skipped, never guessed.** The line stays in the record, so the next rebuild tries it again.
- **A deletion that the schema cannot address removes no node.** An earlier build could record one (`delete-container <leaf> <value>`). Whichever session holds it, every rebuild, and both runs of a discard, skip it and log it, as a discard does today. So it blocks no save, view or discard, its own session's or another's. The line stays until `discard all` or `discard session <id>` drops it, and a commit of its own session refuses it, as today.
- **An operation whose target is not there waits** for step (c): an activation, a member operation as today, and a copy. When a copy runs there, it replaces what the leaves alone put at its new name, and those leaves are applied again. This is how a copy of an entry that a colleague created and saved shows up.
- **The last save wins where two sessions collide**, for operations and for the value of one leaf. This decides only what the shared draft shows. The commit asks.
- **Every saved leaf stays in the file.** The entry it belongs to is created when nothing else makes it, because the printer reaches a leaf's owner only through its entry.
- **List order.** The saving session's created entries take their place from its candidate, other sessions' from the draft before the rebuild. With neither, they stay where the replay puts them.
- **A dropped rename or copy takes along what the session holds at the name it made**, leaves and operations, one name after the other. This is one rule for `discard <path>` and for a colleague's `commit now force`.

What is asked, and where. No save asks. Each text names the entry, the other user when the committed file or the pending change names one, and the command that goes on. It also lists every setting it is about through `RenderPendingChanges`: old and new value, secrets masked. A colleague's pending changes are listed from their records, and what changed in a deleted entry from the comparison of the two texts. Where Ze has nothing to list (the older text is not in the history, or a file cannot be read), the text says so. The two conflict printers, of the editor and of the web, print the list:

| Case | Asked at | What Ze finds | To go on |
|------|----------|---------------|----------|
| An entry you deleted was committed again, or changed, since | commit | STALE. The committed file has the digest on the deletion line: nothing changed, no question. Otherwise Ze reads the older file from the history by that digest and compares the deleted entry in both, at its committed address, with `SubtreesEqual`. Different, or only in the newer file: it asks. The older file is not in the history (the file was edited outside Ze) or does not parse: it asks, and says it cannot tell. The entry is already gone: nothing is asked, because both wanted the same. A deleted list is judged entry by entry. Only the changes after the last deletion count. An entry that you deleted and set again asks nothing about another pending change of a colleague in it, which stays pending | `commit now force` |
| You set something in an entry that has since been removed from the committed configuration, by an API commit, a restore, a hub push, or a colleague's commit that could not see your change | commit, and a notice at each save | STALE. Only a line with a digest is looked at, so an entry you made yourself never asks. Every list entry around the setting is committed now, at its committed address: no question. Otherwise Ze reads the older text by the digest, and asks when a list entry that is missing now was there. An entry that this session itself deletes or renames away, and sets again, does not count. The older text is not in the history or does not parse: it asks, and says it cannot tell. A colleague's session commit that removes the entry asks first about your pending setting (the next LIVE rows). Forced, it drops the setting with a notice, so nothing is left to ask you | `commit now force` publishes the entry with the listed settings only; `discard <path>` drops them |
| You set something in an entry that only a colleague's pending change had made, and that entry is not committed now: the change is still pending, or was discarded, or was committed and the entry then removed | commit, and a notice at each save | The same check as the row above for a line with `^pending:`. It looks at every list entry around the setting, from the outermost to the one in the named list, at its committed address. It asks when one of them is not committed and this session's own changes do not make it (Transformation Path 1, "Who made an entry"). All of them committed, or made by this session: no question. No older text is needed. The exception for an entry that this session deletes or renames away holds here too. *Another session's change still makes the entry, saved or not:* LIVE. The text names that user, and says that your commit would publish the entry with your settings alone, before theirs. *Nobody's does:* STALE. The text says that the entry was another user's pending change when you typed, and that it is not in the configuration. *Nobody's does, but a colleague still has a setting in it:* STALE too. The entry can have been your own: you made it, discarded your settings while hers stayed, and typed again. A discarded line leaves no trace, so Ze cannot tell, and asks. The text then says only that no pending change creates the entry and that it is not in the configuration. It does not call the entry another user's. When another LIVE row also finds this entry, one question is asked, with both texts | `commit now force` publishes the entry with the listed settings only, and the colleague's changes stay pending, except one that another LIVE row drops; `discard <path>` drops your settings; or wait for the colleague's commit |
| An earlier commit of yours did not finish: the configuration was published again since, by a rollback, a restore, a hub push, an API commit or a colleague's commit, or the daemon stopped first | commit; a notice when the session opens and at each save | STALE: your `# ze-publishing` note stands, the text it was to publish is not the stored one, and no staged candidate holds it | The refusal lists the changes and says that they may already have been applied. `commit now force` applies them to the configuration as it is now, once more if so; `discard all` drops them |
| A colleague has a pending edit at or below what you deleted, or the reverse | commit, of whichever comes first | LIVE: a new row of `pendingChangesConflict` | `commit now force`; the colleague gets the notice |
| A colleague has a pending change at or below the old or the new name of your rename or copy, or the reverse | commit, of whichever comes first | LIVE, as today, read from the stored draft. When the colleague goes first and the new name is not committed, the text says that force drops the rename and publishes that entry with the listed settings only. One exception, a copy that waits for you (AC-28): the colleague copied an entry that is not committed and that only your session makes. Your commit asks nothing about that copy. It cannot be committed before your entry is, so only one order is possible, and a question would leave neither of you able to commit. A setting that the colleague typed in the entry, knowing that it is yours (its line has the `^pending:` mark), asks nothing at your commit either: nothing of it is lost, and it waits for your commit as the copy does. Three cases still ask: the colleague made the entry too, without knowing of yours; you changed something at the copy's new name; a rename of yours takes the entry away. Once the copy is pending, that rename is refused when you type it | `commit now force`; the rename or the colleague's change is dropped with a notice to its owner |
| You resumed a session, and one of the joined sessions has a setting in an entry that another one deletes or renames | commit | LIVE: a `# ze-joined` line whose setting and whose delete or rename the session still holds (Transformation Path 11). The text names the entry, says that your own delete or rename removes what it held, and lists the settings that would bring it back | `commit now force` publishes the entry with those settings. They are the session's own, so nothing is dropped and nobody gets a notice. `discard <path>` of a setting drops it |
| Two users hold different values for one setting | commit | LIVE, as today, but read from the stored draft under the lock, not from the editor's memory | `commit now force` |
| Your rename, copy, activation or member insert no longer fits | commit, and a notice at each save | STALE, now also for a copy and an activation | `discard <path>`: it cannot be applied, so force refuses it with the same text. A forced commit applies every change or none, so while one change does not fit, no other question of that commit names force either |
| A colleague's pending-change file does not parse | commit | LIVE, naming the user: Ze cannot tell what it holds. When the files cannot be listed, or the store cannot read one, nothing is asked: the commit fails with that error, forced or not | `commit now force` |
| Your discard takes away an entry that a colleague has edits in | discard | A dropped rename or copy made the entry, the operations that stay do not, and a colleague's change lies at or below it (Transformation Path 10) | `discard force <path>`, `discard force all`, `discard force session <id>` |
| You ask to clear a draft that cannot be read | `discard saved all` | Always asks. It names the users found in the `#user` prefix of the lines, and says there can be others when a line has no readable prefix. When the draft holds a `# ze-publishing` note, or may hold one because the header or a `#` line cannot be read, it also says that an earlier commit may already have been applied and that Ze will not ask about it again. When a line can belong to an external plugin whose schema Ze does not hold, it names the plugin and says to start Ze with that plugin working first | `discard force saved all` removes the whole draft, `#` lines included |

The forms of `discard`:

- `force` stands right after `discard`, before what is discarded. `discard force` alone and `discard saved` alone are refused and name the valid forms. Tab completion offers `force`, `saved`, `all` and `session`, and after `force` what `discard` takes.
- `force` where nothing had to be asked does the plain discard.
- A bare `discard` in a session of the editor is refused. In the web terminal and the CLI bar it means everything, as before.
- `discard saved all` is refused when the draft can be read, and names `discard all`. It also works in a session of `--backup`. An artifact keeps its `key delete` command.
- All forms need the `config discard` permission, as `discard session` does today.
- `discard session <id>` writes an audit row, forced or not. It lists what that session lost, and what others lost with it. A confirmed `discard force <path>` or `discard force all` lists what it took from others in its row. The row of `discard force saved all` names the draft and the users found in it, because their settings cannot be listed.
- In the browser, the Discard button and the two graphical discard actions show the question in the commit modal, with a checkbox. The web terminal and CLI bar take the same words as the editor.
- `request config artifact session discard` gets no form that confirms. An artifact is one account's private copy, and a colleague's change is in it only when it was imported with one. A discard there that has to ask is refused, changes nothing, names the entry and the colleague, and gives the way out as complete commands, ready to paste, one for each file in the artifact that holds a change the question is about:
  - The colleague's unsaved settings and operations, and a change file that cannot be read: `ze request config artifact key delete artifact <id> key file/active/<name>.change.<account>`.
  - The colleague's saved settings, which stand in the draft only: `ze request config artifact key delete artifact <id> key file/active/<name>.draft`. The refusal says that this drops every saved setting in the artifact's draft, your own and those of other accounts. Your own would go with this discard anyway, because the artifact's discard always drops the whole session. Your saved operations are still in your change file.
  - A saved operation of the colleague stands in both files, so both commands are printed.
  - After the last of these commands, the same discard finds no colleague's change at that name, and succeeds.

  The refusal fills in the id, the name and the account. It builds the keys with `ChangePath` and `DraftPath`, so an account is spelled there as the store spells it. A draft in an artifact that cannot be read is cleared with the second command, and its refusal gives that in place of `discard saved all`, with the sentence about an earlier commit where the table above asks for it.

  When your own change file in the artifact is damaged, every session action but `discard` is refused and names `session discard`. That drops the unsaved changes and what you saved there.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Change file ↔ editor | Set-format lines; a deletion line, and a line that adds something inside a committed entry, gain a digest in the `^` place; a line that adds something inside a colleague's pending entry gains `^pending:` and the list there | No |
| Draft ↔ editor | Set-format lines with ownership prefix; the header, the record's operation lines and the notes are `#` lines at the top | No |
| Draft ↔ other readers (`ze config validate --pending`, `show` of the saved draft, backup) | They parse the text and skip the lines, or copy the bytes | No |
| Editor ↔ version history | A committed text read by its SHA-256, under the held lock, hash checked | No |
| Two files under one storage guard | Separate writes, draft first. Settling and the cleanup after a commit write the change files first (Transformation Path 3, 9), and a resume writes draft, change file, draft, after the baseline line where one is due, and the change file once more where settings of a later session kept their id (11) | No |
| Commit ↔ daemon | The candidate pointer. After an error the stored text says whether the commit was published. When it was not, the places that clear a refused candidate also remove the note of its commit and the list of what it overrode | No |

### Changed-Wire Census

**Search evidence:** Go code under `internal/` and `cmd/`, tests under `test/`.
Terms: `SerializeChangeFile`, `ParseChangeFile`, `ParseCandidateChangeFile`,
`ChangePath(`, `DraftPath(`, `.draft`, `EditorDraftSuffix`,
`EditorChangeSeparator`, `StructuralOp{`, and the operation verbs in `.et`, `.ci`
and `.wb` files. Positive control: the search finds the known writer
`writeChangeFile`, its reader `readChangeFile`, and the test expectation
`insert-entry` in `test/editor/session/insert-entry-commit.et`. No shell or
Python reader was found. API sessions build operations in memory and appear in
neither wire.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Operation line in a change file | writer | `config/change_file.go` `formatStructuralLine`, `SerializeChangeFile` | Prints prefix, then verb and words | Change: a deletion, a creation and a member insert print their digest between the time and the verb. A creation and a member insert, and the `create-source` line, print `^pending:` there instead where it applies |
| Setting line in a change file and in the draft | writer and reader | `config/serialize_set.go` `writeMetaPrefix`; `config/setparser_meta.go` `extractMeta` | They print and read the `^` previous value | Change: a digest is a field of its own, `^sha256:` and 64 lowercase hex characters without quotes. So is `^pending:` and the name of a list. A previous value of either form is printed in quotes. Anything else after `^` is a previous value, as today |
| Operation line in a change file | writer | `cli/editor_draft.go` `writeChangeFile`; `cli/editor_load.go` `loadStage.flush` | Every recorded edit ends here | Change: give a new deletion its digest. The recorders of a setting, member or creation (`writeThroughSet`, `writeThroughCreate`, the recorders in `editor_leaflist.go`) give theirs, the digest or `^pending:`, because there an empty place means an entry of the session's own |
| Operation line in a change file | writer | `cli/editor_session_cleanup.go` `writeChangeFileRemainder`; `cli/editor_commit.go` `DiscardSessionPath`; `cli/editor_commit_force.go` `discardFromChangeFile`; `cli/editor_draft.go` `ResumeSessionChanges`; `cli/editor_resume.go` `resumeSession` | They rewrite operations read from the file and create none | Preserve: digests and `^pending:` pass through. The two resume writers become one (Transformation Path 11) |
| Operation line in a change file | writer | `cli/editor_change_recovery.go` `discardGuarded` (`/config/recover`); the unreadable-file branch of `cli/editor_commit.go` `DiscardSessionPath` | Both remove the whole file | Change: the file is written again from the lines the draft lists for the account (Transformation Path 12) |
| Operation line in a change file | reader | `config/change_file.go` `ParseChangeFile`, `ParseCandidateChangeFile` | The one decoder | Change: a digest that is not `sha256:` and 64 lowercase hex characters is an error naming the line, and so is a `^pending:` that names no list on the path of its line. A deletion with no digest, as an earlier build wrote it, is read, and its commit asks because Ze cannot tell |
| Operation line in a change file | reader | `cli/editor_draft.go` `readChangeFile`; `cli/editor.go` `readChangeFileContent`; `cli/editor_change_recovery.go` `InspectCorruptChangeFile` | All call the decoder | Preserve: the new errors take the existing unreadable-file route |
| Operation line in a change file | writer | `internal/test/fixture/ui_fixture_web_recover_change_file.go` | Writes a corrupt file on purpose | Preserve: still corrupt |
| Operation line in a change file | reader | Tests that match the text: `config/change_file_test.go`, `cli/editor_create_entry_review_test.go` (`TestSessionCreationReviewUnresolvableOwner`), `cli/editor_test.go`, `cli/model_commands_test.go`, `web/handler_config_delete_test.go`, `test/editor/session/*.et` | Some match the prefix and the verb together; most match from the verb on | Change the first kind where the line is a deletion; preserve the rest |
| `mixed-config` line in a change file, and `ErrConfigMixed` | writer and reader | `config/change_file_new_config.go` `writeBaselineLines`, `parseBaselineLine`; `cli/editor_baseline_record.go` `joinedBaseline`, `recordJoinedBaseline`, `markBaseline`; `cli/editor_absent.go` `ErrConfigMixed` | It says that a session holds changes made over no configuration beside changes made over an existing one. An editor that may create its configuration refuses every commit of them with `ErrConfigMixed`, force included. The line and the error belong to the fleet-ui-6 work. It is no pending change | Preserve: every change-file writer above keeps it, like `new-config`. The one resume carries it: sessions with different lines, or with one already mixed, give a mixed one. `recordJoinedBaseline` writes it first where it does today, and the change-file write of Transformation Path 11 repeats it under the joined session. Until the last draft write, the draft's record still holds the lines of the old sessions, so a failure between the two loses none |
| `new-config` line in a change file | writer and reader | `config/change_file_new_config.go` `writeBaselineLines`, called by `SerializeChangeFile`; `config/change_file.go` `ParseChangeFile` | It says that a session made its pending changes while no configuration existed. It is no pending change | Preserve: every change-file writer above keeps it, and removes the file only when `changeFileEmpty` (`cli/editor_baseline_record.go`) says so. `MetaTree.RemoveSession` drops the mark, so a change of session id reads the marks first |
| `new-config` line in a change file | writer | `cli/editor_baseline_record.go`: `markBaseline`, called by `writeChangeFile`; `takeBaseline`, called by `acceptCommittedView`; `recordJoinedBaseline`, which asks `joinedBaseline` and is called by both resumes | `markBaseline` changes the parsed file, and its caller writes it. `takeBaseline` and `recordJoinedBaseline` write the change file by themselves | Preserve. The one resume keeps the write of `recordJoinedBaseline` before its own writes (Transformation Path 11). `takeBaseline` also changes the copy in the draft's record, when the session has saved changes (12) |
| `new-config` line in a change file | writer | The rewrite of an unreadable change file (Transformation Path 12) | The marks of the account's other sessions cannot be read from such a file, and the draft holds none | Change: the draft's record also keeps the mark of each session that has saved changes, and the rewrite takes it from there |
| Draft file | writer | `cli/editor_draft.go` `SaveDraft`, `ResumeSessionChanges`; `cli/editor_resume.go` `resumeSession`; `cli/editor_discard_saved.go` `discardSavedSessionPath`; `cli/editor_create_entry.go` `pruneDiscardedCreations`; `cli/editor_commit_force.go` `discardFromDraft`; `cli/editor_session_cleanup.go` `cleanupSessionDraft` | Each parses, edits and prints the draft; the printer drops `#` lines | Change: all use one draft writer that prints the header and takes the record, the notes, the `# ze-overridden` and the `# ze-joined` lines, so none can drop them (AC-11) |
| Draft file | writer | Tests that seed a draft by hand: `cli/editor_web_final_regression_test.go`, `cli/editor_flex_test.go`, `web/backup_system_test.go`, `web/backup_http_test.go`, `config/artifact/http_policy_test.go`, `config/cli/pending_history_parity_test.go` | They write set lines with no header | Change where an editor reads the draft: the seeded text gains the header line. Preserve where the bytes are only copied, or are broken on purpose |
| Draft file | reader and writer | A build from before this spec | It skips every line that starts with `#` and a space, and does not print one back | None: a draft it wrote has no header, so this build refuses it and `discard saved all` clears it (AC-20). No conversion |
| Draft file | reader | The same functions; `cli/editor_draft.go` `readDraftOrConfig`, `validateRenameLiveConflict`; `cli/editor_commit.go` commit, candidate and `reloadSessionView`; `cli/editor_pending_snapshot.go` | They parse the draft | Change: those that replay or write read the record with the content |
| Draft file | reader | `cli/editor_draft.go` `LoadDraft`, `checkDraftChanged`; `cli/editor_saved_draft.go` `savedDraftToShow`; `config/cli/config_validation_source.go` | They parse the text or compare it | The last two answer the content rebuilt from the committed configuration when the record holds operations, because the settings alone are not it; AC-24 covers what they show. Change the first two: they use the draft reader, so a missing header is found, and they rebuild the view with its committed text (Transformation Path 1) |
| Notice log of an account | writer and reader | `cli/editor_commit_force.go` `writeDiscardNotice`, `PendingDiscardNotice`, `AckDiscardNotice`, `TakeDiscardNotice`; shown by `web/window_notices.go` `pushDiscardNotice` | One line per dropped change: time, shown, path and the user who forced | Change: an entry says its kind, a forced commit, a confirmed discard, or a resume. That of a resume holds the lines to show, masked before they are written. A line that an earlier build wrote reads as a forced commit |
| Draft file | reader | `config/cli/artifact_session.go`; `config/storage/rename_config.go`; backup and restore | They copy or move whole files | Preserve: the record travels with the content |

### Integration Points
- `config.StructuralOp` and `config.MetaEntry` - gain one field, which holds the digest or the list of `^pending:`. The parser and printer own its text form.
- The draft's header, record and notes - parsed and printed in `internal/component/config`, beside the schema stamp. One reader and one writer in `internal/component/cli`. The reader settles the notes of the account that reads.
- `internal/component/config/storage` - one reader of a committed text by digest, under the held lock. The stored text for a note is read by `ReadAuthorityConfigWithGuard`, which exists.
- The places that clear a refused candidate - `cli/editor.go` `handleReloadResult`, and the refused web commit in `web/editor.go` - also compare the stored text (Transformation Path 8). When nothing was published they remove the note and its `# ze-overridden` lines. The daemon's `clearStaleCandidateOnBoot` clears the candidate only, which ends "still being applied": the account's next action deals with the note (Transformation Path 3).
- `internal/component/config/prune.go` - the comparison of one entry, container or list, and the settings that differ.
- `contract.Conflict` - gains the list of changes. `commitConflictsText` and `formatCommitConflicts` print it.
- `contract.Editor`, `cmd/ze/hub/editor_adapter.go`, `web/recovery_blocked_editor.go` - the discard calls gain "confirmed" and answer a question, so every implementation changes. `config/cli/artifact_session.go` never confirms and answers the refusal.
- Readers that must skip the new lines: `ze config validate --pending`, `show saved`, `compare saved`, backup, the configuration rename.
- `spec-config-list-entry-insert`, Phase 2 - see `## Key Design Decisions`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | |
| No unintended coupling (components stay isolated) | No | |
| No duplicated functionality (extends existing, does not recreate) | No | |
| Zero-copy preserved where applicable (refs, not copies) | No | |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The three operator sequences fail today as described | Traced by reading `SaveDraft` and `prepareDraftReplay`, then run on the unchanged code on 2026-12-27 | The defect is elsewhere and the design has to be judged again | `TestDraftMarkerExample1`, `2` and `3`, red before any other code | confirmed: the main session ran the three on the unchanged code on 2026-12-27, and unit and `.et` were red. Example 1 commits `target` with mtu 1300 and a `sibling` holding only mtu 1310. Example 2's draft is wrong after saves 1 and 3, and its commit fails with "path not found: interface". Example 3 commits no `target` |
| A-2 | A `#` line at the top of a draft is skipped by every reader | `ParseWithMeta` and `DetectFormat` skip it; the schema stamp is one | Another carrier in the draft is needed | `TestDraftRecordInvisibleToReaders` | confirmed by the two tests of that name, in `config` and in `cli`, and by `TestValidatePendingDraftWithRecord`: the format detection, the parser, `show` and the comparison with the saved draft, and `ze config validate --pending` answer the same with the record and without it |
| A-3 | Every new deletion goes through `writeChangeFile` or `loadStage.flush`, and every recorder of a setting, member or creation is named in the census | Census above | A deletion has no digest, and its commit asks without a cause. A setting has neither a digest nor `^pending:`, and its commit brings back a removed entry without a question | `TestDeletionDigestEveryRecorder`, `TestLoadedDeletionComparedWithHistory` | confirmed by these two tests: they cover every command that records one of these, and a load that sets or that deletes an entry, a list or a container |
| A-4 | At each save the draft holds the session's view as of the last save, so the new records, run in order, give the view again | Reading of the recorders: each checks its edit against the view | A new operation meets a draft it does not fit | `TestDraftMarkerEqualsView`: for each sequence, the draft of the only session equals its candidate after every save | confirmed by that test: for each kind of operation, and for entries made, renamed and deleted between saves, the draft equals the view after the save and after the next change, list order included. A container that a delete left empty has no line in any file, so the view is compared in its written form |
| A-5 | Rollback, restore of a configuration, a confirmed commit's revert and `Discard` change the committed configuration only, and leave draft and change files alone | Reading of `rollback` and `Discard`. A search of `config/storage` and `config/confirm` finds draft and change files only in the configuration rename and in the census that skips them when it lists the configurations of an artifact | A draft and change file could come from different moments. The record is inside the draft, so the pair still says what the draft holds | `TestDraftMarkerCommittedReplaced` | confirmed by that test: a rollback, a restore, the revert of a confirmed commit, and a `Discard` without a session leave draft and change file as they were. The next save applies the pending rename and setting once to the new configuration. A rename whose entry is gone is left out and told, and the commit refuses it |
| A-6 | Running every session's operations before every leaf gives the draft each user expects | Walked by hand over the sequences of AC-14, AC-27 and AC-28 | An order between sessions would be needed after all, and Key insights shows that none works | `TestDraftRebuildTwoUsers`, one case per AC | confirmed by that test for AC-14, AC-27 and AC-28, and by `TestDeleteKeepsColleagueEdit` and `TestRenameKeepsColleagueLeaf` for a leaf at a deleted or renamed entry: whoever saves last, the draft is the same. An operation whose target only a leaf makes, such as the copy of AC-28, runs after the leaves (Transformation Path 5, step c) |
| A-7 | A save costs less than the commit of the same changes on any configuration | By construction: a commit starts with a save and then parses the committed file and replays again. New at a save: one parse of the committed file, the replay of all saved operations, and a second replay for the check. Gone: the listing and parsing of every change file, and the pruning | A save is slow on a large configuration | The order of steps in `commitSession`, and `BenchmarkDraftRebuild` for the cost of the new part | confirmed by construction: a commit starts with a save, and then parses the committed file and replays again, so it does all that a save does and more. Measured on 2026-12-28: one rebuild takes 0.95 ms, one parse of the committed text 8.4 ms, and a save rebuilds twice. Limits: the configuration was made up, 1,000 interfaces with 100 saved renames and 100 saved settings, not the largest one in the test tree, and neither a whole save nor a whole commit was timed |
| A-8 | The committed text a deletion, or a setting with a digest, was typed against is in the history when another commit replaced it, and the untouched entry then compares equal, whatever the spelling of its secrets | Read: texts are stored by SHA-256, and only the texts of withdrawn candidates and failed versions are removed (`sweepObject`, `removeVersionLocked`); every session commit records the text it replaces (`createBackup`); `SubtreesEqual` compares decoded values. A plain file edited outside Ze is not in the history | A commit asks without a cause. It never stays silent when it should ask | `TestDeletionComparedWithHistory`: a sensitive leaf spelled again, a text missing from the history, each kind of store. Phase 5 | confirmed: `TestDeletionBesideRespelledSecret` deletes a peer whose key was committed again, in a plain file in the live store and in a blob store. The same key in another spelling asks nothing, and another key asks. `TestDeletionComparedWithHistory` has the text missing from the history. The versioned and the explicit store have no run of their own, and by reading they need none: one function reads the older text through the guard (`ReadStoredTextLocked`), the guard reads from plain files or from the blob store, and a store bound to an explicit file hands out the guard of the store it wraps |
| A-9 | The bytes a commit hands to publication are the bytes the next read of the stored configuration returns | Read: a versioned commit makes the version with exactly these bytes the active one (`CommitConfigWithGuard`, `promoteCandidateLocked`); a plain file is written once with them; a daemon on an explicit file promotes the same candidate, and a staged candidate holds the same bytes, so the note is compared with it too. The active read is an exception in rescue mode, so the note is compared with `ReadAuthorityConfigWithGuard` | A finished commit is taken for "neither", and the next commit of that session asks | `TestCommitUnfinishedCleanup`, direct and staged, versioned and plain file, and during a rescue. Phase 4 | confirmed by `TestCommitUnfinishedCleanup`: a plain file, a versioned store and an explicit file, each direct and staged. For an explicit file, a stop between the write of the file and the promotion counts as a running commit until the next start of `ze` |
| A-10 | No root configuration node is named `force` or `saved` | A text search of every `.yang` file under `internal` found no node `saved`, and `force` only as a leaf of commands. The module of an external plugin cannot be searched | `discard <path>` cannot name that node or what is below it. `discard all` still works | `TestDiscardKeywordsAreNoRootNode`, over the loaded schema. Phase 5 | confirmed by that test for the modules its program loads: no keyword of `discard` is a root node. For the others by the text search, repeated on 2026-12-29: no node `saved` in any `.yang` file, and `force` only as a leaf in two command modules. An external plugin stays outside both |
| A-11 | The words of an operation, its user and origin, and a deletion's digest are enough to recognise it after a resume changed only the session's start time | Reading of `resume` (`editor_resume.go`): it changes the time, and nothing else in a line. Repeats are counted in order (`DraftRecord.FollowOwners`) | After an interrupted resume an operation acts a second time on the saved leaves | `TestResumeUnfinished`. Phase 3 | confirmed by that test: a resume stopped at each of its writes and then repeated, in the same or a later login, with or without a save between, gives the draft and the change file of one that nothing stopped. Equal deletes of two sessions are one of its cases |
| A-12 | A candidate with the text of a commit's note is staged exactly while that commit is applied, and goes at the daemon's answer or at the next start of `ze`. No other publication happens meanwhile | Read: `promoteReloadCandidate`, `handleReloadResult` and `clearStaleCandidateOnBoot` end it. A second stage and `RestoreConfig` refuse with `ErrCandidateExists`. The candidate of a `commit confirmed` is promoted before its window opens | A session is refused for too long, or a change is applied twice | `TestCommitNoteStates`. Phase 4 | confirmed, with one correction, by `TestCommitNoteStates`, `TestCommitRunningRefuses` and `TestArtifactCandidateIsNoRunningCommit`. The daemon clears a candidate that it refuses before it answers. From then until the editor settles the refused commit (`SettleFailedCommit`), the commit counts as "neither" |
| A-13 | The daemon can answer an error for a commit it has published | Read: in `runReloadContext` the acceptance step follows the promotion, and `promoteCandidateLocked` answers the error of clearing the candidate after it made the version active | The comparison of Transformation Path 8 is not needed, and does no harm | `TestCommitDaemonErrorAfterPublication`. Phase 4 | confirmed by that test. There is one more such error: `recoverFileCommit` can fail to remove its intent after the promotion |

The phase that proves the others first: A-1 in Phase 1, A-2 and A-3 in Phase 2, A-4, A-6 and A-7 in Phase 3, A-5 in Phase 4.

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A draft writer prints the draft without its record | A saved rename or delete counts as new and acts on the saved leaves again | One draft writer that requires the record; one test per caller (AC-11) |
| R-2 | Two equal lines are confused: a new delete is taken for the saved one | Leaves set between two deletes of one entry come back after a save | Lines are compared in order with repeats counted (AC-21) |
| R-3 | A crash between the two writes | Draft new, change file old | Save: the operations are listed as held, and the leaves are applied a second time with the same values. Discard: the operations return as pending without the dropped leaves, and the discard can be repeated (AC-7) |
| R-4 | A resume writes the change file and then fails to write the draft | The change file has the operations under the new id, the draft lists them under the old one, and the next save would take every one for new | Resume saves the operations first, and a save recognises them by their text (AC-42) |
| R-5 | A commit publishes and its cleanup has not run, or failed | A swap of two names fits the new configuration again, and is undone silently, in the shared draft by a colleague's save or in the configuration by the next commit | The `# ze-publishing` note (AC-38, AC-40, AC-41) |
| R-9 | A note outlives its commit and blocks the session | "your commit is still being applied" while no commit runs | The refusal needs a staged candidate with the text the note names. The daemon's answer ends it, or the next start of `ze`, which clears a leftover candidate. Otherwise the session can force or discard (AC-41) |
| R-10 | A `# ze-overridden` line drops a change that its owner still wants, or outlives its use | A colleague's change disappears with no forced commit or discard behind it | The line removes exactly the text it holds, always with a notice, and only when its commit is known to have happened. The owner's next action strikes it (AC-51) |
| R-11 | A `# ze-joined` line is lost, or outlives its use | An entry with one setting is published without a question, or a commit asks about a clash that is gone | The one draft writer carries it (AC-11), and drops it when the session no longer holds both the setting and the delete or rename (AC-43) |
| R-7 | A change that no longer fits is left out of the draft without a word | The draft lacks a renamed entry | A notice at each of its owner's saves, and the commit asks (AC-33) |
| R-8 | Commits ask too often, and people learn to type `force` | A question with no colleague and no change behind it | Same digest, no question; otherwise the entry itself is compared, not the file (AC-31) |
| R-6 | Removing the name search breaks a creation case it covered | A red in `editor_create_entry_review_test.go` | All those tests stay unweakened. A test that asserts an internal step rather than the operator's result goes to the test judge |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | An operator's commit publishes the wrong configuration, or a save is refused. The running configuration changes only through a commit |
| How is it reverted? | One commit revert, and the old defects return. The older build reads the pending files without an error. `parseStructuralOp` ignores the digest of an operation, and `formatStructuralLine` does not print it, so the older build's next write of a change file removes those digests. On a setting it takes the digest, or `^pending:` and its list, for a previous value, so its commit asks. It skips the draft's `#` lines, and its next write of the draft removes them, header included. An overridden change whose removal had failed is then pending again for its owner. Going forward again afterwards, a commit asks about each deletion that lost its digest, and a draft that lost its header is refused until `discard saved all` clears it, with its saved settings. The committed configuration has the same format in both |
| Who else touches this path? | `spec-config-list-entry-insert` Phase 2 (after this spec); the replay work of d6e38aee25 and f8c2135092 in `internal/component/cli`, which this spec builds on and partly removes |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `save` and `commit now` in an SSH session, example 1 | → | `SaveDraft` with the draft's record | `test/editor/session/draft-replay-set-save-delete-rename.et` |
| `save` twice in an SSH session, example 2 | → | `SaveDraft` with nothing new | `test/editor/session/draft-replay-delete-rename-save-twice.et` |
| `save` and `commit now`, example 3 | → | `SaveDraft`, then the commit replay | `test/editor/session/draft-replay-rename-delete-set.et` |
| `discard` of a saved operation | → | the line leaves the record, and the draft is rebuilt | `test/editor/session/draft-replay-discard-saved.et` |
| `save` of a rename under a colleague's saved setting, then `discard` | → | step 4 of the save, the question of a discard | `test/editor/session/draft-rename-colleague-edit.et` |
| `commit now` after a colleague changed what you deleted | → | the conflict check, with the older text from the history | `test/editor/session/draft-delete-changed-asks.et` |
| `commit now` after an API commit removed the entry you set something in | → | `entryStaleConflicts`, with the older text from the history | `TestSettingInRemovedEntry` |
| `discard <path>`, then `discard force <path>` | → | the question of a discard | `test/editor/session/draft-discard-force.et` |
| Opening a session on an unreadable draft, `discard saved all`, `discard force saved all` | → | `NewSessionEditor`, the clearing of the draft | `test/editor/session/draft-unreadable-cleared.et` |
| Discard button in the browser | → | `HandleConfigDiscardWithAuthorizerAndAudit`, the modal with its checkbox | `TestWebDiscardAsksInModal` |
| `request config artifact session discard` | → | `artifactSessionOperation` | `TestArtifactSessionDiscardRefused` |
| `resume session` after a saved rename | → | the one resume (Transformation Path 11), `reloadSessionView` | `test/editor/session/draft-replay-resume.et` |
| Web editor save and reopen | → | `resumeSession`, `showPending` | `TestDraftMarkerIsolatedEditor` |
| Another user's `commit now force` | → | `discardUserChanges` | `test/editor/session/draft-replay-forced-commit.et` |

## Acceptance Criteria

"Draft" is the saved draft read back from storage. "Committed" is the committed file read back.
A number missing from the table was merged into another criterion: 6 into 31, 9 and
37 into 10, 16 into 15, 18 into 17, 30 into 26, 36 into 7, 39 into 27, 45 and 46
into 35.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Example 1 | Draft and committed hold `target` with the old `sibling` description and mtu 1310, and `sibling` is gone | Earlier values may remain as history in the committed file, as for any commit |
| AC-2 | Example 2, saved three times, then committed | Each save succeeds, the draft is the same after the second and third, and `target` holds what `sibling` held in draft and committed | None: a save with nothing new changes nothing |
| AC-3 | Example 3 | Draft and committed hold `target` with exactly the leaf set after the delete, and `mid` is gone | None |
| AC-4 | Two separate runs with one session each, which reach the same operations and the same names. In run 1 the draft already holds the rename, in run 2 it does not. The session saves | In both runs the draft has the renamed entry with its content, and the commit publishes that entry. In run 2 the rename moves the saved leaves of the session that typed it. In run 1 it moves nothing, because it did so at the earlier save. No other session's leaf is moved in either (AC-47) | Both change files keep the rename until the commit, which needs it |
| AC-5 | Each kind of operation (delete of an entry, container and list, rename, copy, create, leaf and path activation, member insert and activation), saved three times, then committed | The committed file holds the settings, inactive marks and list order that the same edits give when they are committed directly. New entries have the order of the screen, whether `set` or an operation made them | Metadata times differ, since the commits run at different times |
| AC-7 | A save or a discard writes the draft and then fails to write the change file (for a forced commit see AC-51). For the save, one case is a committed list that holds `a`: `delete <list> a`, `insert <list> a before b` | The error says so, and repeating the command finishes it. After a repeated save, draft and committed are those of one clean save, and in the list case both hold `a` before `b`. If a save comes before the repeated discard, the operations return to the draft, still pending, without the leaves that were dropped | Until the repeat, leaves of a save are in both files, and operations of a discard stay visible as pending changes |
| AC-8 | Another user commits while your saved operations are pending, and no saved leaf has an owner any more | The draft stays, rebuilt on the new committed configuration with your operations. It is removed only when no user has anything saved and no `# ze-overridden` line is left | None |
| AC-10 | Two sessions, once of one account and once of two, have saved operations and leaves. One saves again, discards or commits | Each session's operations are in the draft once. The other session's lines, leaves and content stay as the rebuild gives them, and each session commits only its own. A save with nothing new changes nothing in the draft, whoever saved last | None |
| AC-11 | Each function that rewrites the draft (Changed-Wire Census) runs on a draft with a record | The record afterwards holds the same lines, less those the function dropped or published. The header, a note, every `# ze-overridden` line of another account and every `# ze-joined` line that still applies are kept too, a colleague's save included | None |
| AC-12 | `rename a to b`, `save`, `rename b to c`, `save` | After the first save the draft holds `b`, after the second `c`. Before and after the second save there are two pending changes. `discard ... c` leaves the first, and the draft shows `b`. The commit publishes `c` with the content of `a` | Two renames with no save between them stay one change, as today |
| AC-13 | `set` creates an entry, `save`, then rename or copy it, `save`, `commit` | Draft and committed hold the entry at the new name with its leaves, inactive marks and members. After a copy they hold both, and the copying session owns its leaves at both names | Another session's pending leaf on a source that is committed stays at the old name with its owner. It is not in the copy, and the commit of either asks (LIVE), as today |
| AC-14 | Two sessions create the same entry with `set`, the first renames its own and saves. (a) The first commits, without and with force. (b) The second discards its settings, and the first commits. (c) The first discards its rename | The draft holds the renamed entry, and the second session's entry with that session's leaves. (a) Refused, naming the second session and its settings; forced, it publishes the renamed entry and drops the second session's settings with a notice. (b) No question. (c) No question: the second session's entry was never made by the rename, and stays | None: a save reads no other account's change file |
| AC-15 | Discard, whole or by path, of a saved operation of each kind, and of a saved leaf below a delete or a rename that is kept | The draft shows what the committed configuration and the kept changes give, and a later commit publishes the same. The leaf below the kept delete is absent, and below the kept rename it has the value from the old name. A deletion that the schema cannot address, held by this session, an earlier one of the account or a colleague, refuses neither the discard nor a save. The path is the one on the screen, also after a rename that is not saved, and it can name one member of a leaf-list. A `discard <path>` with nothing of yours there is refused, changes nothing and writes no audit row | The kept operation stays pending |
| AC-17 | `resume session` of a session with saved and unsaved operations; the browser reopens such a session after it was evicted; an artifact session command does the same | The resuming session shows and commits the same content. The shared draft lists every operation of both sessions, the unsaved ones included, and the next save finds no new one. Unsaved settings stay unsaved. Where two of the sessions set one leaf, the later session's value stays, and the resume names that leaf with the old and the new value, a sensitive one masked: in the answer of `resume session`, in the browser's notification bar, in the `warnings` of the artifact command. After a failed resume and its repeat, each replaced value has been named, and none waits in the notice log twice. Equal values are not mentioned. When this notice cannot be written, the resume fails and both values are still pending. The three give the same result | Session ids change. The web candidate leaves out other sessions' drafts, as today |
| AC-19 | A change file with a line that does not parse, a malformed digest and a `^pending:` that names no list of its path included | Every edit, save and commit is refused with an error that names the line and `discard all`. `discard all`, and `/config/recover`, clear the unsaved changes of the account. The saved changes of its other sessions stay pending, in the draft and in the change file | The recovering account's own saved changes stay after `/config/recover`, and go with `discard all` |
| AC-20 | A draft that does not parse, a record or note line included; a draft without the header, as an earlier build wrote it or with its `#` lines removed | It is never read as a draft with no saved operation. A session opens on the committed configuration and says so. Edits are recorded. Save, commit, resume and every discard but one are refused with an error that names the draft, the line and `discard saved all`. That command names the users found in the file, says that others can be missing from the list, and asks. `discard force saved all` removes the whole draft. When the draft holds, or may hold, the note of an unfinished commit, the question says that Ze will not ask about that commit again; when it can be read whole and holds none, it does not say so. Unsaved settings, and every delete, rename and copy, are still pending in the pending-change files, and show in the draft again after the next save of their account. In an artifact the refusal gives, in place of `discard saved all`, the complete `ze request config artifact key delete artifact <id> key file/active/<name>.draft` with its values filled in, and that command clears the draft. `ze doctor` reports such a draft of a stored configuration, names it, and gives `discard saved all` as the fix; it reports nothing for a readable or absent one. Ze never writes a draft or a change file that it cannot read back: the command is refused with its fix, and the file stays as it was | Saved settings are lost: they were in the draft only |
| AC-21 | Lines with equal text. One session: delete an entry, set a leaf in it, save, delete it again, save. The same with a rename that is typed again after a delete and a new creation. Deactivate, activate, deactivate, each followed by a save | After the second delete the draft and the commit have no such entry. The second rename moves the leaves set after the first one. The entry ends deactivated | None |
| AC-22 | Delete an entry, set it again, `save` | The leaves are in the draft only, one copy, and a second save keeps them. The commit publishes the entry with those leaves. Another session's saved leaves below the entry stay pending for it | The delete stays in the change file for the commit |
| AC-23 | A REST, gRPC or gNMI session with a rename, copy and delete commits | The committed file is as before this spec, and neither a change file nor a draft is written | None |
| AC-24 | `show` of the saved draft, `ze config validate --pending`, and a comparison with the saved draft, on a draft with a record | They answer the configuration, without the record line | None |
| AC-25 | A committed list member is deactivated and saved. Then it is deleted, and either the whole list is set with it again and saved, or the delete is discarded | Draft, view and committed show the member active in both cases | None: the deactivation was dropped when the member was deleted, so discarding the delete does not bring it back (Known Limitations) |
| AC-26 | A forced commit overrides another user's saved delete, or their pending copy or rename, on whose new name that user has leaves, saved or not | The draft shows the entry as the new committed configuration has it. The leaves at the new name go with the copy or rename. The owner gets the discard notice, and the owner's next commit keeps the forced result and publishes nothing at that name | The owner's other changes stay |
| AC-27 | One account has a saved operation. For a deleted entry, another account saves a leaf in it, and the first saves another change. For a deactivated member or entry, another account sets the whole list, discards its own saved change there, or deletes the entry and sets it again. For a renamed entry, another account discards its own saved change below it. Then the first account saves and commits | After every one of these saves and discards, whoever saved last, the draft shows the first account's operation applied, where the entry still exists, and every leaf the other account has saved. The deleted entry is there with that leaf only. The first account's commit publishes its operation, after the question of AC-34 where a leaf lies below a delete, or of AC-48 where one lies at a name of a rename | A commit that meets a real conflict with the other account's published change is refused with that conflict, as today |
| AC-28 | User B copies an entry that user A created with `set` and saved, sets a leaf on the copy, and saves. A saves again | The draft holds the copy with A's content and B's leaf after both saves. B's save tells B that the source is not committed. B's commit is refused until A's commit, then publishes the copy | None |
| AC-29 | `rename a to b`, `delete c`, `rename b to c`; and swapping `a` and `b` through a temporary name. Each with and without a save in between, and with a creation record in the file | The commit publishes `c` with the content of `a`; and the two entries with their contents exchanged | None |
| AC-31 | You delete an entry, a container or a list, typed or by a `load`, then edit something else, save, or resume the session. A colleague commits a new entry under that name, or commits a change to the entry you deleted, also after you opened the editor and before you typed the delete. You commit, directly and staged | The commit is refused. It names the entry, the colleague where the committed file names one, and `commit now force`. The forced commit removes the entry. A delete whose entry a colleague deleted and committed first asks nothing. A delete whose entry nobody touched commits without a question, also when another part of the configuration was committed since, and when a secret in the entry is stored in another spelling. The refusal shows neither a secret nor the digest. When the older text is not in the history, the commit asks and says it cannot tell | None |
| AC-32 | Two users save different values for one leaf; the second saves after the first user's editor last read the draft. The first commits. In a second case a colleague commits a value for a leaf after you opened the editor and before you set it | The second case is refused like the first. The draft shows the value saved last, also after A, B, A. The commit is refused naming both values and the colleague, and `commit now force` goes on. A sensitive value is masked, as in every conflict today. The value a change was typed over is compared whole, however long it is, so a long private key that nobody else touched asks nothing | None |
| AC-33 | A colleague's commit removes the source of your saved rename, copy or activation, or takes the new name. Then the colleague saves, you save, and you commit with and without force | Both saves succeed. Yours carries a notice. Each commit is refused with the change, the cause and the `discard <path>` that drops it, and that command works | The change stays pending until you drop it |
| AC-34 | You delete an entry in which a colleague has a saved edit, and save | The edit stays pending for the colleague. Your commit is refused and names them; forced, it drops the edit with a notice. If you discard the delete instead, the entry and their edit are both back | None |
| AC-35 | You discard a saved rename or copy while a colleague has an edit at the new name, or while another account's change file does not parse. You do it in the editor, with the Discard button, a graphical discard action, the web terminal, the CLI bar, or `request config artifact session discard` | The discard changes nothing, writes no audit record, and names the entry and the colleague or the file. The editor, the terminal and the bar print the confirming `discard force ...` command; the buttons show the question in the modal, with a checkbox. Confirmed, it drops their edit there with a notice. In two cases the discard is refused, also with `force`: the daemon still applies the commit of somebody who would lose a change, and the change files cannot be listed or the store cannot read one. The artifact command cannot confirm: it prints one complete `key delete` command for each file inside the artifact that holds the colleague's change, their change file, the draft, or both. For the draft it says that every saved setting in it goes too. Run as printed, the commands work, and then the discard succeeds. A discard that takes no entry away asks nothing, whatever the state of other files | A file that does not parse is left as it is |
| AC-38 | A commit that swaps two names applies, direct or staged, but its cleanup fails: before the draft is written, or between the two files. Or the daemon answers with an error after it has made the new configuration active. Then the same session makes another change, saves and commits | After the daemon's error the commit answers that the configuration is stored, with the error as a warning, and cleans up at once. Otherwise the next edit finishes the cleanup before it is recorded. The swap is applied once, and the second commit publishes the other change alone | The warning of the first commit |
| AC-40 | A staged commit that swaps two names is active, and the committer's cleanup has not run yet. A colleague saves in between, or saves and commits a change elsewhere. After a cleanup that failed, a colleague saves (their commit then is AC-41 (c)) | The draft shows the swap once, with the colleague's change. The colleague's save writes neither the committer's change file nor the note, and drops nothing of the committer's. The colleague's commit is not refused over the changes already published. The committer's cleanup then succeeds and removes its own lines and the note | After a failed cleanup, the note until the committer's next action |
| AC-41 | (a) The daemon refuses a staged commit, or a commit fails before publication. (b) The daemon is still applying a staged commit, however long that takes and also when the clock is set in between, and the same session edits, saves, commits or discards, or another account types `discard session` for it. (c) A rollback, or a colleague's commit, replaces the configuration while the note of an unfinished commit of renames and settings stands. Three cases: that commit was not published, because the daemon stopped first, and here also with nothing published since; it was, and its cleanup wrote neither file; it was, and its cleanup had already written the change file. The rollback puts back exactly the text that the commit had replaced | (a) The changes stay pending, and the next commit publishes them without a question. (b) Refused with "your commit is still being applied", and nothing is applied a second time; a colleague's save is not refused. The refusal ends when the daemon has answered. A candidate that is left because the daemon stopped, or because clearing it failed, goes at the next start of `ze`, which the refusal says, and then (c) holds. In an artifact a candidate does not count as a running commit: a save and a discard work beside it. `discard session` from another account finishes the cleanup when the commit was published, and in the cases of (c) drops the changes and the note. (c) The same in all three cases, also after a save in between. A save checks the changes with the pending operations included, so a setting that is valid only with a pending rename is accepted, and one that `commit now force` would publish as invalid is refused. Dropping the listed changes one by one with `discard <path>` also ends the state, at the last one. The shared draft and the session's view show the committed configuration with the session's saved settings, and none of its operations. The session is told when it opens and at each save, and the save succeeds and loses no pending change. An edit is refused and names `commit now force` and `discard all`. `commit now` is refused, lists every change of that commit, and says that they may already have been applied. Force applies all of them, settings and operations, to the current configuration, and refuses one that no longer fits, naming its `discard <path>`. `discard all` drops them from both files and leaves the committed configuration as it is. After either the session works as before | (c) The note, until that commit or discard |
| AC-42 | `resume session` writes the change file and fails to write the draft after it. Then the session saves without repeating the resume, or repeats it, from the same login or a later one. In one case the resuming session had itself saved a leaf in an entry that the other session deletes | Each delete and rename acts once: leaves set after a saved delete stay, and so does the resuming session's own leaf. After the repeat one session holds all the changes. In the case of the deleted entry its commit then asks (AC-43) | Before the repeat, the saved settings of the old session stay pending under its id and are offered again |
| AC-43 | Two sessions of one account and origin. One has an unsaved delete of an entry, or an unsaved rename of it. The other has a leaf in that entry at its old name, saved in one case and unsaved in another. One of them resumes the other, in both directions. It then commits: without force; with force; after `discard` of the leaf; after `discard` of the delete or rename. A session that itself deletes an entry and then sets a leaf in it is the control | View and draft show the entry with that leaf only, beside the renamed entry in the rename case. The commit without force is refused: it names the entry, says that the session's own delete or rename removes what it held, and lists the leaf. Forced, it publishes the entry with that leaf only. After either discard the commit asks nothing and publishes what is left. The control asks nothing (AC-22). The question also stands after a save, and after another resume in a later login | The unsaved operations of the resumed sessions are in the shared draft from the resume on |
| AC-44 | `discard force`, `discard saved`, `discard saved all` on a readable draft; `discard force <path>` where nothing had to be asked; Tab after `discard` and after `discard force`; `help discard`; a user without `config discard` | The first three are refused and name the valid forms. The fourth is the plain discard. Tab and help show the forms. The user is refused | None |
| AC-47 | `a` is committed. You type `rename a to b` and do not save. A colleague sets a leaf in `a` and saves. You save, and then discard the rename. In a second case the colleague sets the leaf in `b`, after your save | After your save the draft holds `b` with the committed content, and an `a` with the colleague's leaf only. After the discard it holds `a` with the committed content and her leaf, and no `b`. No question is asked. Her commit publishes `a` with her leaf and no `b`. In the second case the discard asks (AC-35) | None |
| AC-48 | The first case of AC-47, without the discard. (a) The colleague commits, without and with force. (b) You commit, without and with force. (c) The second case of AC-47: the colleague commits with force | Without force each commit is refused, names the other user and lists the change. (a) Forced, it publishes `a` with her leaf, and no `b`. Your rename goes with your leaves at `b`, and you get the notice. (b) Forced, it publishes `b`, and her leaf goes with a notice to her. (c) The refusal says that `b` is not committed and would hold the listed settings only; forced, `b` is published with those and `a` stays | None |
| AC-49 | The committed configuration holds a line this build does not know, and your session has saved changes. You open the editor, view, reopen in the browser, discard one change and then all, save, and commit | Opening, view, reopening and both discards work, and what you discarded is gone from the draft. A commit, forced or not, a save of something new and a `set` are refused with one text (`sessionLinesRefusal`), which names each line. An API session gets the same text at its commit. The fix is to import a corrected copy, because a session reads the version in the store and not a file somebody edits. The text gives the commands and names the store: the folder of the daemon's store, the backup, or the artifact. It does not offer `commit now force`, because force does not pass this refusal in a session. The committed configuration keeps the line, and after the import the same session saves and commits | None |
| AC-50 | Each question of this spec: AC-31, AC-32, AC-34, AC-35, AC-41, AC-43, AC-48 and AC-52, in the editor, the web terminal, the CLI bar and the modal, with a sensitive leaf among the changes | The text lists every setting the question is about, with its old and new value, in the lines the review uses. The sensitive value is masked. For AC-31 these are the settings that differ between the text you deleted from and the current one. Where nothing can be listed, the text says why | None |
| AC-51 | A forced commit, direct or staged, is published, and then the write of the colleague's change file, of the notice, or of the draft fails. The colleague then types a command, saves or commits; the forcing user never comes back, or commits again and is refused. The same with `discard force <path>` | The forced commit answers success, with a warning that names the colleague and says "not discarded". The colleague's next action drops the overridden change before anything else, and tells them once. Their commit does not publish it. A value the colleague typed since stays. No save writes another account's change file. One case is different: the write of the draft failed too, and another publication followed before the forcing user or the colleague acted. Then Ze cannot tell whether the forced commit was applied (Transformation Path 3, "neither"). A change that the cleanup had already taken out of the colleague's file stays out, and they were told. A change still there stays pending, and a conflict with it is asked about. A `discard force` has no such case, because its lines do not depend on a commit | The `# ze-overridden` line, until the colleague's next action |
| AC-52 | `interface dummy a` is committed without an mtu. You type `set interface dummy a mtu 1500`, or add a list member in `a`, or create something in it. You commit at once, or after a save, a resume, or a rename of `a`. Before that commit `a` leaves the committed configuration by an API commit, a restore, a hub push, or a colleague's commit made after you opened the editor and before you typed. You commit, directly and staged. In a second case `x` is only a colleague's pending entry, saved, and you set its mtu and then its description. Then her `x` is still pending; or she discards it; or she commits it, and an API commit or a rollback removes it. Again you commit at once, or after a save, a resume, or a rename of `x`. Controls: you made the entry yourself, also when the older text is missing from the history; you and the colleague each made `x` with `set`, neither seeing the other, and hers is still pending or discarded; the colleague has committed `x`; you deleted `a` yourself and set it again; only another part of the configuration changed | Your commit is refused. It names `a`, says that it was removed from the configuration while you were editing, and lists your settings, no secret and no digest shown. Forced, it publishes `a` with those settings only. `discard <path>` drops one, and with none left nothing is asked. When the older text is not in the history, it asks and says it cannot tell. In the second case the refusal names `x`, or its new name after a rename, and lists both settings. While her `x` is pending it names the colleague, and says that your commit would publish `x` with your settings alone, before hers; forced, her changes stay pending. Otherwise it says that `x` was another user's pending change when you typed and is not in the configuration. Force and `discard <path>` work as above. When you also copied `x` to `y`, the question about `x` stands and none is added about `y`. The controls ask nothing | After a rename of the committed `a`, the refusal is the one for a rename that no longer fits (AC-33), which force does not pass |
| AC-53 | You open the editor while no saved draft exists, and a colleague then saves. In a second case the draft exists when you open, and the colleague discards the last saved change, which removes it (AC-8) | The next look at the draft (`checkDraftChanged`) shows the colleague's change, or shows it gone, and says that another session updated the draft. Your own unsaved changes stay on the screen. A draft that was already there when you opened, or that your own resume or save wrote, is not reported | None |
| AC-54 | A colleague commits after you opened the editor. You type `commit verify` in the terminal or in the browser, or verify an API session, and then commit | `commit verify` gives the refusal that the commit gives: its questions, the validation and the lockout check. The live verify of the daemon gets the text that the commit would publish, with what the colleague committed. The committed configuration does not change | Two refusals of `commit now` are not checked: the one beside an open confirmed commit, and the one of a first commit that would publish an empty configuration |

### Proof per criterion

Recorded on 2026-12-29 from the bodies of the tests, unless a row says that a part
was not read. The main session ran the tests added last on 2026-12-29 on the Linux
server, before d6d0b8c30e committed them: all were green, and each was seen
to fail under a named break of the product code. They are the tests of A-3 and A-5,
and those added to AC-10, AC-12, AC-13, AC-27, AC-28, AC-31 and AC-33. The tests of
round 6 were added on 2026-12-30 from their diff and their comments. Their runs are under
`### Round 6` and `### AC Verified`.

| AC | Proof | Part without proof |
|----|-------|--------------------|
| AC-1, AC-2, AC-3 | `TestDraftMarkerExample1`, `2` and `3` | - |
| AC-4 | `TestDraftMarkerTwoHistoriesHeld`, `TestDraftMarkerTwoHistoriesNew` | - |
| AC-5 | `TestDraftMarkerEveryKindSavedRepeatedly`. The order of new entries: `TestSessionSetThenCopyKeepsOrder`, `TestSessionProgramsKeepOrder`. An inserted member beside a set one: `TestInsertAfterSetInNewList`, `TestInsertBesideSavedMember`, `TestInsertAgainInMovedList`, `TestInsertOutlivesSettingBesideIt` | - |
| AC-7 | `TestDraftMarkerChangeFileWriteFails`, `TestDraftMarkerDiscardWriteFails`, `TestDiscardUnderUnsavedRenameWriteFails` | - |
| AC-8 | `TestDraftMarkerDraftRemoved`, `TestDraftMarkerCommitKeepsOperationsOfColleague` | - |
| AC-10 | `TestDraftMarkerTwoSessions` (save and discard, one account and two), `TestCommitRebuildsDraftOfOthers` (commit, two accounts), `TestTwoLoginsOfOneAccountCommit` (the commit of one of two logins of one account), `TestInsertEntrySavedAgainAfterColleague` (a save with nothing new), `TestDraftLaterOperationOnColleaguesEntry`, `TestSessionOrderBesideColleague` | - |
| AC-11 | `TestDraftMarkerEveryWriterKeepsRecord` | - |
| AC-12 | `TestDraftMarkerRenameChainAcrossSave`, `TestDraftMarkerRenameBetweenSavesStaysTwo`, `TestDiscardSecondRenameKeepsTheFirst` (the discard of the second rename leaves the first) | - |
| AC-13 | `TestDraftMarkerSetCreatedThenMoved` (the leaves, for a rename and a copy), `TestRenamedEntryKeepsMarksAndMembers` (inactive marks and members, and a colleague's leaf on a committed source) | - |
| AC-14 | `TestDraftMarkerSharedCreationRenamed`, `TestDraftMarkerSharedCreationRenamedCommit`, `TestDraftRebuildTwoUsers` | - |
| AC-15 | `TestDraftMarkerDiscardEveryKind`. After an unsaved rename: `TestDiscardSettingUnderUnsavedRename`, `TestDiscardMemberUnderUnsavedRename`, `TestDiscardBesideUnsavedDeletion`. One member: `TestDiscardCommandOfOneMember`, `TestDiscardCommandOfWholeList`. The refusal and the audit row: `TestDiscardCommandUnderUnsavedRename`, `TestDiscardCommandThatBringsSettingsBack`, `TestWebDiscardThatBringsSettingsBack`, `discard-path.et` | - |
| AC-17 | `TestDraftMarkerResume`, `TestDraftMarkerResumeSays`, `TestDraftMarkerResumeNoticeNotWritten`, `TestDraftMarkerIsolatedEditor`, `TestDraftMarkerResumeMasksSecrets`, `TestArtifactSessionNamesReplacedValues`, `TestWindowNoticesNameReplacedValue`, `TestInsertEntryResumedAfterColleague` (the order in the draft) | - |
| AC-19 | `TestChangeFileDeletionDigest`, `TestUnreadableChangeFileKeepsSaved`, `TestUnreadableChangeFileKeepsBaseline`, `TestUnreadableChangeFileLeavesTakenChanges`, `TestUnreadableChangeFileAndDraft`, `TestUnreadableChangeFileWriteFails`, `TestUnreadableChangeFileWrittenThenFails`, `TestConfigRecoveryKeepsSavedRename`, `TestConfigRecoveryRewrittenThenRefreshFails`, `TestConfigRecoveryOverUnreadableDraftSaysSo`, `TestConfigRecoveryRefusesAPromiseItCannotKeep`, `TestArtifactSessionOwnChangeFileUnreadable`. That none is written: `TestUnreadableChangeIsNotStored`, `TestRefusedMemberEditChangesNothing` | - |
| AC-20 | `TestDraftUnreadable`, `TestDraftUnreadableKeepsItsOwnCommand`, `TestDraftUnreadableWithChangeFile`, `TestDraftUnreadableRemovalFails`, `TestDoctorUnreadableDraft`, `TestWebDiscardSavedThroughHubEditor`, `draft-unreadable-cleared.et`, `TestArtifactSessionUnreadableDraftNamesItsCommand` (`session resume` over a draft without its header), `TestEditBackupUnreadableDraftNamesItsCommand`. That none is written: `TestSerializeDraftReadsItsSettingsBack`, `TestDeletedFlagReadsBack`, `TestFlagSetAndDeletedByTwoSessions` | - |
| AC-21 | `TestDraftRebuildEqualLines` | - |
| AC-22 | `TestDraftMarkerDeleteThenSetOneCopy`, `TestDeleteKeepsColleagueEdit` | - |
| AC-23 | `TestDeltaSessionWritesNoFile` | - |
| AC-24 | `TestDraftRecordInvisibleToReaders`, `TestValidatePendingDraftWithRecord`, `TestValidatePendingReadsSavedOperations` | - |
| AC-25 | `TestDraftMarkerDroppedMemberOperation` | - |
| AC-26 | `TestDraftMarkerForcedCommitUndoesOperation`, `TestForcedDiscardTakesMovedLeaves`, `TestForcedCommitTakesMemberUnderUnsavedRename` | - |
| AC-27 | `TestDraftRebuildTwoUsers`, `TestDeleteKeepsColleagueEdit` (the saves), `TestColleagueDiscardsBelowARename` (the colleague discards a change below a renamed entry, or in the list of a deactivated member, and the first account then commits) | - |
| AC-28 | `TestSaveSaysTheSourceIsNotCommitted` (the draft, the notice at the save, the refusal, and the owner's commit that is not asked about the copy), `TestDraftRebuildTwoUsers` (the draft after both saves). Limits of the exception for a waiting copy: `TestSaveSaysTheSourceIsNotCommitted` (a setting of the copier in the entry, a change of the owner at the new name, the owner's rename of the entry before and after the copy, and the owner's delete of the entry, where the owner's commit asks) and `TestSavedReplayCopyKeepsForeignCommittedLeaves` (the copier made the entry too). `TestCopyOfColleaguesEntryKeepsOrder` (the copy stays behind its source) | - |
| AC-29 | `TestRenameMergeLimits`, `TestDraftRebuildReplaceBesideCreation` | - |
| AC-31 | `TestDeletionComparedWithHistory`, `TestDeletionDigestEveryRecorder`, `TestLoadedDeletionComparedWithHistory` (a load that deletes), `TestDeletionBesideRespelledSecret` (a secret in another spelling, and another secret) | - |
| AC-32 | `TestContestedLeafLastSaved`, `TestContestedLeafLastSavedCommit`, `TestContestedLeafCommittedBeforeTyping`, `TestPreviousValueOfAnyLength`, `TestLongPreviousSecretReadsBack` | - |
| AC-33 | `TestUnfittingChangeNoticeAndRefusal`, `TestForcedCommitRefusesRenameThatDoesNotFit`, `TestRenameThenMemberConflictFixKeepsRename` (a member insert, the commit without force), `TestForceOverAMemberConflict` (a member insert that no longer fits, with force) | - |
| AC-34 | `TestDeleteKeepsColleagueEdit`, `TestDeleteKeepsColleagueEditCommit` | - |
| AC-35 | `TestDiscardAsksForColleague`, `TestDiscardAsksForUnreadableColleague`, `TestWebDiscardAsksInModal`, `TestWebDiscardPrintsWhatToType`, `TestArtifactSessionDiscardRefused`, `draft-discard-force.et` | - |
| AC-38, AC-40 | `TestCommitUnfinishedCleanup`, `TestCommitUnfinishedFirstCommit`, `TestCommitDaemonErrorAfterPublication`, `TestCommitUnfinishedColleagueCommits` | - |
| AC-41 | `TestCommitRefusedAsksNothing` (a), `TestCommitRunningRefuses` (b), `TestCommitNoteStates`, `TestDiscardSessionOfUnfinishedCommit`, `TestArtifactCandidateIsNoRunningCommit` | - |
| AC-42 | `TestResumeUnfinished` | - |
| AC-43 | `TestResumeMergesSessions`, `TestJoinedSettingAsks` | - |
| AC-44 | `TestDiscardForms`, `TestDiscardKeywordsAreNoRootNode` | - |
| AC-47 | `TestRenameKeepsColleagueLeaf`, `TestRenameBesideColleagueLeafEnds` | - |
| AC-48 | `TestRenameKeepsColleagueLeafCommit`, `TestRenameBesideColleagueLeafEnds` | - |
| AC-49 | `TestSessionRefusesUnknownCommittedLine` (save, `set`, each commit, forced and staged, the API, the review, then an import and a commit), `TestWebOverUnknownCommittedLine` (the commit in the terminal, the CLI bar and with the button; the discard of a path with its audit row), `TestLineCorrectionNamesItsStore` (the backup and the artifact, the text only), `TestObsoleteFieldStillDiscards` (a later login takes the changes over; the discard of a path and of all), `TestResumeSessionKeepsCommittedSetInspection` (opening, view and reopening of a web session, with nothing pending) | Reopening in the browser with changes pending over such a line. The commands in the texts for the backup and the artifact are compared as text and were not run |
| AC-50 | `TestQuestionListsChanges`, one each in `cli`, `web` and `config/cli`; `TestQuestionListsChangesMasked` | - |
| AC-51 | `TestOverriddenFinishedLater` | - |
| AC-52 | `TestSettingInRemovedEntry`, `TestInsertInRemovedEntry` (an inserted list member) | - |
| AC-53 | `TestFirstDraftAfterOpenIsShown`, `TestRemovedDraftLeavesView` | - |
| AC-54 | `TestCommitVerifyRefusesALockout`, `TestVerifySessionJudgesWhatTheCommitStages`, `TestLockoutMapsHaveTheCommitOfAColleague`, `TestWebVerifyAnswersWhatCommitNowAnswers`, `TestWebVerifyGivesTheDaemonWhatACommitPublishes`, `TestWebVerifyRefusesALockout`, `TestAPIVerifyAnswersWhatTheCommitAnswers` (the session manager that REST and gRPC share) | - |

Behaviors that no criterion names have a test as well:
- A commit is judged by its own session's changes, forced or not: `TestCommitIsJudgedByItsOwnChanges`
- A configuration that no parser reads is shown without its secrets: `TestShowUnparsedHidesSecrets`
- A rollback and a `load` that replaces restore the order of `ordered-by user` lists: `TestSessionRollbackRestoresListOrder`, `TestSessionRollbackRestoresNestedListOrder`
- A load takes entries whose key has several leaves: `TestSessionLoadMultiLeafKeyEntry`
- An audit row names a move that the review leaves out: `TestAuditRowNamesMoveInPlainList`, `TestWebAuditRowNamesMoveInPlainList`

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Replaces one interface by another in several steps, saving on the way, and commits | edit → change file → save → draft with record → commit → committed file | `draft-replay-set-save-delete-rename.et` |
| 2 | Saves as often as they like | save with nothing new → same draft | `draft-replay-delete-rename-save-twice.et` |
| 3 | Changes their mind about a saved rename | discard → record without the line → draft rebuilt → change file | `draft-replay-discard-saved.et` |
| 4 | Loses the connection after saving and takes the work over | new session → `resume session` → commit | `draft-replay-resume.et` |
| 5 | Is overridden by a colleague's forced commit | forced commit → owner's draft and change file → notice | `draft-replay-forced-commit.et` |
| 6 | Deletes an entry that a colleague then changes, is asked, and decides | commit → comparison with the older text → refusal → `commit now force` | `draft-delete-changed-asks.et` |
| 7 | Discards a rename under which a colleague has an edit, is asked, and confirms | discard → rebuild in memory → question → `discard force <path>` → notice to the colleague | `draft-discard-force.et`, `TestWebDiscardAsksInModal` |
| 8 | Finds the shared draft unreadable and gets back to work | open → message → `discard saved all` → question → `discard force saved all` → save | `draft-unreadable-cleared.et` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestDraftMarkerExample1` | AC-1, A-1: draft and committed, direct and staged commit | |
| `TestDraftMarkerExample2` | AC-2, A-1 | |
| `TestDraftMarkerExample3` | AC-3, A-1 | |
| `TestDraftMarkerTwoHistoriesHeld`, `TestDraftMarkerTwoHistoriesNew` | AC-4: the pair with equal operations and names | |
| `TestDraftMarkerEveryKindSavedRepeatedly` | AC-5, one case per kind | |
| `TestDraftMarkerEqualsView` | A-4: draft equals candidate after every save, over the sequences of the other tests | |
| `TestDeletionDigestEveryRecorder` | AC-31, AC-52, A-3: every command that records a deletion, a setting, a member or a creation, and a load; the digest unchanged after an edit, a save, a rename and a resume; none in an entry of the session's own or on a copied setting; the same for `^pending:` in a colleague's pending entry, on the first and on a later setting | |
| `TestDraftMarkerChangeFileWriteFails` | AC-7, R-3: failure injected between the two writes | |
| `TestDraftMarkerDraftRemoved` | AC-8 | |
| `TestFirstDraftAfterOpenIsShown`, `TestRemovedDraftLeavesView` | AC-53 | |
| `TestDraftMarkerTwoSessions` | AC-10: one account and two; a save, a discard and a commit | |
| `TestDraftMarkerEveryWriterKeepsRecord` | AC-11, R-1: one case per draft writer | |
| `TestDraftMarkerRenameChainAcrossSave` | AC-12, back to the first name included | |
| `TestDraftMarkerSetCreatedThenMoved` | AC-13 | |
| `TestDraftMarkerSharedCreationRenamed` | AC-14 | |
| `TestDraftMarkerDiscardEveryKind` | AC-15, a deletion the schema cannot address included, in each session; `TestDiscardAllRecoversFromUnresolvableOp` stays green | |
| `TestDraftMarkerDiscardWriteFails` | AC-7, R-3: draft written, change file not; the discard is repeated, or a save comes first | |
| `TestDraftMarkerDiscardLeafUnderKept` | AC-15 | |
| `TestDraftMarkerResume` | AC-17: the editor, the web and an artifact; a leaf that both sessions set, the older one resumed into the later and the reverse, with what each of the three says, a sensitive leaf, equal values, a leaf one side deletes, and a notice that cannot be written | |
| `TestDraftMarkerIsolatedEditor` | AC-17: the browser saves twice, is evicted and reopens | |
| `TestChangeFileDeletionDigest` | AC-19, AC-31, AC-52: round trip, malformed, absent, for the digest and for `^pending:`; a previous value that looks like either stays a previous value | |
| `TestUnreadableChangeFileKeepsSaved` | AC-19: `discard all` and `/config/recover` | |
| `TestDraftRecordRoundTrip`, `TestDraftUnreadable` | AC-20: a broken setting, record line and note line, no header; the text of the question with a readable, an unreadable and no note; nothing left after the clearing | |
| `TestDoctorUnreadableDraft` | AC-20: reported when it does not parse or has no header, silent when readable or absent | |
| `TestDraftRebuildEqualLines` | AC-21, R-2 | |
| `TestDraftMarkerDeleteThenSetOneCopy` | AC-22 | |
| `TestDeltaSessionWritesNoFile` | AC-23 | |
| `TestDraftRecordInvisibleToReaders`, `TestValidatePendingDraftWithRecord` | AC-24, A-2 | |
| `TestDraftMarkerRenameBetweenSavesStaysTwo` | AC-12: a third name, and back to the first | |
| `TestDraftMarkerCommitKeepsOperationsOfColleague` | AC-8 | |
| `TestDraftRecordKeepHeld` | AC-11: equal lines are counted, those of others stay | |
| `TestUnreadableDraftRefusedNotIgnored`, `TestArtifactSessionUnreadableDraftNamesItsCommand`, `TestEditBackupUnreadableDraftNamesItsCommand` | AC-20: every refusal, the notice at open, and the command run as printed | |
| `TestDraftMarkerDroppedMemberOperation` | AC-25: the whole-list and the discard case | |
| `TestDraftMarkerForcedCommitUndoesOperation` | AC-26 | |
| `TestDraftRebuildTwoUsers` | A-6, AC-14, AC-27, AC-28: one case per AC and per action of the other account | |
| `TestDraftMarkerCommittedReplaced` | A-5: rollback, restore, and the revert of a confirmed commit, each with saved operations pending | |
| `TestRenameMergeLimits` | AC-29: name in between, swap, saved rename, creation record | |
| `TestForcedDiscardTakesMovedLeaves` | AC-26 | |
| `TestDeletionComparedWithHistory` | AC-31, A-8: committed again, changed, changed between opening and typing, already gone, untouched, other part changed, secret spelled again, text missing, container and whole list | |
| `TestSettingInRemovedEntry` | AC-52: each way to remove the entry; a colleague's entry still pending, discarded, committed, and committed then removed; two unseen `set` entries, which never ask; each kind of line, a nested entry of each sort inside the other, and the controls | |
| `TestContestedLeafLastSaved` | AC-32, a sensitive leaf and a commit between opening and typing included | |
| `TestUnfittingChangeNoticeAndRefusal` | AC-33, R-7: rename, copy, activation, member insert | |
| `TestDeleteKeepsColleagueEdit` | AC-34 | |
| `TestDiscardAsksForColleague` | AC-35: rename, copy, unreadable file, a `set` entry that asks nothing, nothing to ask | |
| `TestRenameKeepsColleagueLeaf` | AC-47, AC-48: discard and force, by either user; the leaf at the old and at the new name; a sibling session of the same account | |
| `TestObsoleteFieldStillDiscards` | AC-49 | |
| `TestQuestionListsChanges` | AC-50: one case per question and per printer, a secret and a changed list order included | |
| `TestOverriddenFinishedLater` | AC-51, R-10: failure injected at each write, for a forced commit and a forced discard; the draft write failed and a third publication came first | |
| `TestCommitUnfinishedCleanup` | AC-38, AC-40, A-9, R-5: failure injected at each write; a daemon error after publication, in the editor and in the browser; a colleague's save before the cleanup and after one that failed, a colleague's commit before the cleanup | |
| `TestCommitNoteStates` | AC-41, R-9: refused commit; running commit, with the clock moved by a day while the apply is held; a candidate of another commit, which stays; a candidate left by a daemon that stopped, before and after the next start; a candidate in an artifact; `discard session` in each state; the three "neither" cases, each forced, discarded, and saved first; two sessions resumed with such a note | |
| `TestResumeUnfinished` | AC-42, A-11, R-4: failure injected at each write, then a save, and a repeat from the same and from a later login; the `# ze-joined` line is there once after the repeat; AC-17: a saved and an unsaved replaced value are each named, and stand in the notice log once | |
| `TestResumeMergesSessions` | AC-43: view and draft for a delete and a rename, saved and unsaved leaf, both directions | |
| `TestJoinedSettingAsks` | AC-43: the commit without and with force, after each discard, after a save and a later resume, and the control that asks nothing | |
| `TestDiscardForms`, `TestDiscardKeywordsAreNoRootNode` | AC-44, A-10: refusals, permission, completion, help | |
| `TestWebDiscardAsksInModal` | AC-35: each way to discard in the browser, and the audit | |
| `TestArtifactSessionDiscardRefused` | AC-35, and AC-20 for an artifact: the printed commands are run as printed, for a colleague's saved setting, unsaved change, saved operation and unreadable file, and the discard then succeeds; the refusals are the ones the command declares | |
| `BenchmarkDraftRebuild` | A-7 | |

The existing tests in `editor_saved_replay*_test.go`, `editor_create_entry*_test.go`
and `editor_structural_copy_commit_test.go` stay as they are. Six kinds cannot, and
each goes to the test judge: a test that expects no `#` line in the draft, a test
that matches the whole prefix of a deletion line, `TestSavedReuseListingFailureRefusesSave`,
a test that expects the save of a delete to drop a colleague's edit, a test that
writes a draft by hand with no header (Changed-Wire Census), and a test that expects
a resumed operation to stay unsaved.

### Boundary Tests (numeric inputs)
N-A: no numeric input. The one fixed-length field is the digest: 64 characters are
accepted, 63 and 65 refused (`TestChangeFileDeletionDigest`).

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `draft-replay-set-save-delete-rename` | `test/editor/session/*.et` | Example 1: the committed file holds the renamed interface with the new mtu | |
| `draft-replay-delete-rename-save-twice` | `test/editor/session/*.et` | Example 2: two saves succeed and the content is there | |
| `draft-replay-rename-delete-set` | `test/editor/session/*.et` | Example 3: the new interface is committed | |
| `draft-replay-discard-saved` | `test/editor/session/*.et` | A saved rename is discarded and the old name is back | |
| `draft-replay-resume` | `test/editor/session/*.et` | A later session takes over saved work and commits it | |
| `draft-replay-forced-commit` | `test/editor/session/*.et` | A colleague's forced commit removes a saved delete from the draft | |
| `draft-rename-colleague-edit` | `test/editor/session/*.et` | A colleague saves a setting in the entry you are renaming; you discard the rename, they commit, and no entry of the new name appears (AC-47) | |
| `draft-delete-changed-asks` | `test/editor/session/*.et` | You delete an interface, a colleague commits a change to it, your commit asks, and `commit now force` removes it (AC-31) | |
| `draft-delete-colleague-edit` | `test/editor/session/*.et` | You delete an interface with a colleague's saved edit; the commit names them, and discarding the delete brings both back (AC-34) | |
| `draft-discard-force` | `test/editor/session/*.et` | A discard that takes an entry from a colleague asks, and `discard force <path>` goes on (AC-35) | |
| `draft-unreadable-cleared` | `test/editor/session/*.et` | The session opens on an unreadable draft, says so, and the draft is cleared (AC-20) | |

### Interop Tests (Scope: protocol)
N-A: no protocol behavior changes.

## Subsystems changed
- `internal/component/cli` - the rebuild in save, view, resume, snapshot, discard, forced commit and cleanup; the one draft reader and writer; the doctor check for an unreadable draft; the questions; the notice of the values a resume replaced; the new forms of `discard` with help and completion; removal of the guessing rules
- `internal/component/config` - the digest on a deletion line and on a setting in a committed entry, `^pending:` on one in a colleague's pending entry, the draft's header, record and notes, the limits on rename merging, the comparison of a container or list; `config/storage` reads a version by its digest; `config/cli` answers a refused artifact discard with its way out
- `internal/component/web` - the discard button, the graphical discard actions, the terminal and the CLI bar show the question and take the confirmation; the recovery form's text; the notification bar shows what a resume replaced; a refused commit removes its note
- `internal/component/api` - the verify of an API session judges the text that its commit would publish
- `cmd/ze/hub` - the daemon's web editor passes on the audit text of a discard
- `test/editor` - the session tests above

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No setting, no RPC and no command leaf. `discard` is a verb of the editor |
| YANG validation constraints | N-A | No YANG change |
| YANG custom validators | N-A | No YANG change |
| CLI commands/flags | Yes | `cli/model_commands.go`, `model_commands_session.go`, `model_commands_commit.go`; `editor_help.go`; `web/cli_terminal.go` |
| CLI grammar (keyword before value) | Yes | `force` and `saved` stand before the path; clearing the draft needs the explicit `all` (AC-44) |
| Editor autocomplete | Yes | `cli/completer.go` `completeDiscardPath` (AC-44) |
| New ways an existing command fails | Yes | `request config artifact session`: the refusals of this spec are declared with their fix through `command.RegisterFailures`. The editor's verbs are no registered commands |
| Functional test for new RPC/API | Yes | The `.et` tests for the editor; `TestArtifactSessionDiscardRefused` for the artifact command |
| Pipe completeness | N-A | No output |
| Env var registration | N-A | No setting |
| Doctor check for runtime dependencies | N-A | No new file, socket or service; the draft and change file exist today |
| Doctor code per problem class | Yes | An unreadable shared draft stops every editor of a configuration until someone clears it, so `ze doctor` reports it: a check in `internal/component/cli`, which owns the draft reader and already declares doctor codes (`doctor_codes.go`), registered through `diagnostic.RegisterDoctorCheck`, code `doctor-config-draft-unreadable` (AC-20). It reads the drafts of the configuration directory in the store, in the `pre-config` phase, so a committed configuration that is refused does not hide it. Every other new refusal and notice answers the person who typed the command, and names its fix. No log line is added: the one for a deletion the schema cannot address exists today |
| Prometheus counters/metrics | No | No running state |
| BGP family surface (new SAFI / capability / attribute) | N-A | Not BGP |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/configuration.md`: the evidence for saved drafts gains the new tests |
| 2 | Config syntax changed? | No | Committed and typed syntax are unchanged |
| 3 | CLI command added/changed? | Yes | `docs/guide/config-editor.md` (the table of commands, the discard and resume paragraphs); `docs/guide/command-reference.md` (`request config artifact session discard`: when it refuses, and the way out) |
| 4 | API/RPC added/changed? | Yes | `docs/guide/command-reference.md`: `request config artifact session discard` can refuse, as row 3 says. No RPC or argument is added |
| 5 | Plugin added/changed? | No | None |
| 6 | Has a user guide page? | Yes | `docs/guide/config-editor.md` |
| 7 | Wire format changed? | No | A storage file format, not a protocol; its page is in row 12 |
| 8 | Plugin SDK/protocol changed? | No | None |
| 9 | RFC behavior implemented, changed, or newly proven? | No | None |
| 10 | Test infrastructure changed? | No | None |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | None |
| 12 | Internal architecture changed? | Yes | `docs/architecture/config/change-file-structural-ops.md`: every `departs` row; `docs/architecture/web-interface.md`, "Per-User Editor": its `departs` rows and the question at a discard; `docs/architecture/config/yang-config-design.md`, "Design decisions": Thomas's rulings, in Phase 1, and "Layer 4: The BGP peer pipeline": its `departs` row, in Phase 6; `docs/architecture/doctor-and-health-checks.md`: the new check |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Run `./le spec citation anchors` at implementation. Known: the anchors on the row 12 page that name the removed functions |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/config-editor.md`: session edits, discard and forced commit |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/configuration.md` | The proof of saved drafts lacks repeated saves | 6 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/config-editor.md`, `docs/guide/web-interface.md`, `docs/guide/command-reference.md`, `docs/guide/health-checks.md` | Missing: the doctor code for an unreadable draft; saving repeatedly is safe; two renames around a save show as two changes until the commit; when a commit or a discard asks, and how to confirm; `discard saved all`; what `resume session` saves, and that it says which values it replaced; what to do when Ze cannot tell whether an earlier commit was applied. Wrong afterwards: the forced-commit passage, where it says what happens to a colleague's changes that could not be discarded; "once saved your view does not show the content again before the commit"; the list of forms after `discard`; the web guide's text on Discard and on recovery | 6 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: search for "saved draft" and "change file" in the four directories | Nothing | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | none: the same search in `docs/comparison.md` and `website/compare/` | Nothing | - |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `editor-workflow.md`, `web-ui.md` | Follow the guide | wiki sync |

## Design presentation

### What changes

You can save as often as you like while you delete, rename, copy and create
entries, and the commit publishes what you typed. The saved draft now keeps the
text of every saved change. At each save it is built again: the committed
configuration, then all the changes it lists. Nothing is patched, so nothing can
be applied twice.

```
 your pending-change file         saved draft (shared)              committed configuration
 +-----------------------+  save  +----------------------------+     +-------------------+
 | unsaved settings      | -----> | every user's saved         | <-- | read at each      |
 | deletes, renames, ... |        | settings and changes       |     | rebuild           |
 +-----------------------+        | = committed + those        |     +-------------------+
            |                     +----------------------------+               ^
            |                                    | your settings               |
            +------------------------------------+----------- commit ----------+
```

When Ze cannot tell what you meant, or your commit would undo something a
colleague did that you have not seen, it stops and says so. `save` never asks.

### Before and after

1. **A saved setting, then a replacement.** The committed configuration has
   `dummy sibling { description untouched; mtu 1300; }` and `dummy target { mtu 1400; }`.
   You type `set interface dummy sibling mtu 1310`, `save`,
   `delete interface dummy target`, `rename interface dummy sibling to target`, `commit`.
   Before: success is reported, `target` has mtu 1300, and a `sibling` with only
   mtu 1310 appears. After: `target` has the description and mtu 1310, and `sibling` is gone.
2. **Saving twice.** `delete interface dummy target`,
   `rename interface dummy sibling to target`, `save`, `save`.
   Before: the draft loses the content, or the second save fails. After: the
   second save changes nothing.
3. **Reusing a name.** `rename interface dummy target to mid`,
   `delete interface dummy mid`, `set interface dummy target mtu 1500`, `save`, `commit`.
   Before: the new `target` is lost. After: it is committed with mtu 1500.
4. **The two files.** You type `delete interface dummy target`, then
   `rename interface dummy sibling to target`. Your pending-change file holds two
   lines. The rename line is as before:
   `#thomas @ssh %2026-12-27T10:00:00Z rename interface dummy sibling to target`.
   The delete line also carries `^sha256:` and 64 characters, which say what the
   committed file was. Before: a save changes the draft and leaves no trace of the
   two lines in it. After: the draft starts with the line `# ze-draft`, then
   a copy of both lines, each behind `# ze-held`.
5. **A colleague changed what you delete.** You type `delete interface dummy target`.
   Marie commits `set interface dummy target mtu 1500`. You type `commit now`.
   Before: the commit removes `target`, and nobody is told. After:
   "commit refused: interface dummy target was changed by marie since you deleted
   it", then the difference, in two lines: `- interface dummy target mtu 1400` and
   `+ interface dummy target mtu 1500`, then "`commit now force` deletes it anyway,
   `discard interface dummy target` keeps it." When marie has only saved the 1500,
   and not committed it, the text is "commit refused: marie has pending changes in
   interface dummy target, which you delete", with the same two lines.
6. **Your discard takes an entry from a colleague.** `a` is committed. You saved
   `rename interface dummy a to b`. Marie sees `b` in the shared draft and saves
   `set interface dummy b mtu 1500`. You type `discard interface dummy b`. Before:
   `b` goes, and marie's setting is left without its entry. After: "discard stopped:
   your rename made interface dummy b, and marie has pending changes in it, which go
   with it", then the line `+ interface dummy b mtu 1500`, then "`discard force
   interface dummy b` goes on." If you go on, `a` is back, `b` and her setting are
   gone, and she is told.
7. **A draft that cannot be read.** Before: no editor opens. After: it opens on the
   committed configuration and says that the shared draft cannot be read. `discard
   saved all` answers that thomas and marie, and perhaps others, lose saved
   settings, and names `discard force saved all`. When the draft holds, or may hold,
   the note of a commit that did not finish, it adds that Ze will not ask about that
   commit again.
8. **A commit whose end Ze did not see.** You commit `delete interface dummy a` and
   `rename interface dummy b to a`, and clearing your pending changes fails with a
   warning. Marie then commits a new `dummy b`, and you type `commit now`. Before:
   the two changes run again, marie's `b` replaces `a`, and nobody is told. After:
   "commit refused: an earlier commit of yours may already have been applied, because
   the configuration was published again before Ze had finished it", then its pending
   changes, in two lines: `- interface dummy a` and
   `~ rename interface dummy b to interface dummy a`, then "`commit now force`
   applies these changes to the configuration as it is now, once more if they were
   applied before. `discard all` drops them, and the committed configuration stays
   as it is."
9. **Two of your sessions set one leaf.** Over SSH you typed
   `set interface dummy x mtu 1400`, and the line dropped. In a new login you type
   `set interface dummy x mtu 1500`, then `resume session all`. Before: your 1500 is
   replaced by the older 1400. After: 1500 stays. `docs/guide/config-editor.md` says
   that the command takes the sessions "oldest first, so where two of them set the
   same leaf the later value stands", and this applies it to the session you are in
   as well. Thomas was told of this change and did not object; it was not put to him
   as a question. New since then: the answer of the resume also says that the later
   value was kept, with the lines `- interface dummy x mtu 1400` and
   `+ interface dummy x mtu 1500`. Before, nobody is told which value was lost.
10. **A colleague edits the entry you are renaming.** `a` is committed. You type
    `rename interface dummy a to b` and do not save yet. Marie saves
    `set interface dummy a mtu 1500`. You save, then discard the rename, and marie
    commits. Before: your save moves her setting to `b`, and her commit publishes a
    `b` that nobody asked for. After: her setting stays in `a`, and her commit
    publishes `a` with mtu 1500. While your rename stands, the shared draft shows
    `b`, and an `a` with only her setting, and the commit of either of you asks.
11. **A forced commit that could not finish.** Your `commit now force` overrides
    marie's unsaved change, and her file cannot be written. Before: you get a
    warning, her change stays pending, and her next commit publishes it over yours.
    After: you get a warning, and her next command drops the change and tells her.
12. **Two of your sessions disagree about an entry.** Over SSH you typed
    `rename interface dummy a to b`, did not save, and the line dropped. In a new
    login you type `set interface dummy a mtu 1500`, then `resume session all`, then
    `commit now`. Before: the commit publishes `b`, and an `a` with only mtu 1500,
    without a word. After: the shared draft shows the same two from the resume on,
    and the commit answers "commit refused: your rename removes interface dummy a, and
    another session you resumed set something in it", then the line
    `+ interface dummy a mtu 1500`, then "`commit now force` publishes interface dummy
    a with that only, `discard interface dummy a mtu` drops it."
13. **Someone removed the entry you set something in.** `a` is committed without an
    mtu. Marie types `set interface dummy a mtu 1500` and saves. An API commit removes
    `a`. Marie types `commit now`. Before: an `a` with only mtu 1500 is published,
    and nobody is told. After: "commit refused: interface dummy a was removed from the
    configuration while you were editing", then the line
    `+ interface dummy a mtu 1500`, then "`commit now force` publishes interface dummy
    a with that only, `discard interface dummy a mtu` drops it." For an entry that
    she made herself, nothing is asked. The same question comes for a colleague's
    entry that is not committed: marie saves a new `x`, you set only the mtu of `x`,
    and commit. Before: your commit publishes `x` with the mtu alone. After: "commit
    refused: interface dummy x is a pending change of marie, and your commit would
    publish it with your settings alone, before hers". When she has discarded `x`,
    the text says instead that `x` was another user's pending change when you typed
    and is not in the configuration. When she has committed `x`, nothing is asked.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep repairing the draft in place, with a rule for each case (option C) | The rules contradicted each other in the design a judge refused. Thomas chose A |
| A number on each operation and the numbers in the draft (option B, and C-1) | The draft keeps the full text now, so the text says which changes are saved. Thomas dropped the numbers (C-4) |
| Replay one session after another | A colleague's setting on an entry you delete is lost or kept depending on who saved last (Key insights) |
| Every change in the pending-change files only, and the draft built from all of them | Unsaved work of other users would appear in the shared draft, or each file would need a mark that a crash can make false |
| A mark in the pending-change file only | Two writes: after a crash, or after a colleague's commit removes the draft, the mark is false |
| Compare the lines as a set | Delete, set, save, delete again: the second delete looks saved, and the entry comes back (AC-21) |
| A fingerprint of the deleted entry on the deletion line | No function gives a stable one, and one made from a password would be stored beside the change. The digest of the whole file and the existing history do the same work |
| After a failed cleanup, look for the published text in the history instead of writing a note | A commit of renames can give the same text as an older version, and then the history says "published" about a commit that was not |
| Clean up inside the lock that publishes | On a staged commit the daemon's reload stands between them, and a failed write needs the note anyway |
| Refuse a resume when two of the sessions touch the same entry, until one side is discarded | Thomas chose to save the changes of both (C-7) |
| Resume and save nothing | The unsaved delete of one session is then new in the joined one, and the next `save` drops the other's saved setting without a word. The ruling on ambiguous changes forbids that |

### Documents departed from

The pages below are corrected. The quotes are the words they held when the design was
approved on 2026-12-27, and what follows each quote is what changed.

`docs/architecture/config/change-file-structural-ops.md`, "The shape". The corrected words stand there and in the sections after it:

- "This needs no saved replay cursor or new change-file syntax", "The recorded existing-entry lineage locates its latest materialization" and "Already materialized copies retain their earlier snapshot" are replaced: the draft lists every saved change, and each save builds it again from the committed configuration. Thomas chose this ("A").
- "A rename whose entry is gone from the draft" is removed: nothing is searched for or skipped that way. A change that does not fit is left out of the draft, stays pending, and is asked about at the commit.
- "A failed listing or read of the ownership records refuses replay", "A failed listing of the change files refuses the save or discard" and "When the other sessions' change files cannot be listed or read, the discard is refused" become: a save reads no other account's file. A discard that would take an entry from under others asks, and names a change file that does not parse. When the files cannot be listed, or the store cannot read one, it is refused, also with `force`.
- "A leaf entry at or under a path that the session deleted is written to the draft and also stays in the change file until publication" and "The next save writes them back to the change file" are removed: a saved leaf is in the draft only.
- "A delete with nothing set after it still removes them from the draft" becomes: a colleague's saved leaves below a deleted entry stay pending, and the commit asks (C-3).
- "A rename chain inside one session is coalesced" gains its limits: not into a saved rename, not across an operation that names either name, and not in a file with a creation record.
- "take their positions from the candidate tree" holds for the saving session. Other sessions' entries keep their place.
- "Saving a previously materialized creation under a new name also prunes its superseded source" and "remove every superseded materialization" are removed: a rebuild never makes the old name.
- "Structural directives exist in change files only", "A normal draft and a committed config never contain one" and "so the materialized draft and commit formats are unchanged" become: the draft also lists the saved ones, as `#` lines. The committed format does not change.
- "Each affected leaf is restored from committed configuration" and "discarding it drops the operation, so the commit keeps the content, but the saved draft does not show it again" become: what is discarded leaves the record and the draft is built again, so it always shows what the commit would publish.
- "Repeating the commit or discarding shared files is not a recovery step:", with the advice before it to keep the session files and review them, becomes: the next command in the session finishes the cleanup. Before: after a failed cleanup you keep the files and repair them. After: you go on working. Only when Ze cannot tell whether the commit was applied does it list the changes and offer `commit now force` or `discard all`.
- "Discard compares the old and remaining creation programs' materialized entries", "Historical materializations remain eligible for pruning", "It prunes otherwise unowned draft entries" and "Conflict checks and draft pruning propagate that failure" are replaced. Before: a discard works out which entries the dropped changes had made, removes from the draft those that nobody else needs, and can be repeated when that removal fails. After: the dropped changes leave the record, the draft is built again and written once, and the discard can be repeated when a write fails. "Committed entries and entries still owned by other pending edits survive" gains its exception, the entry that only the dropped rename or copy made, after a question.
- "Discard keeps the creation in the remaining footprint and logs the record" becomes: a deletion that the schema cannot address is skipped and logged by every rebuild and every discard. Before and after, such a line of another session of the account blocks no discard.
- "Discarding a saved rename of one removes the new name, puts the entry back under its committed one, the first name of a merged rename chain, and replays the owners left below both" becomes: the entry goes back to the name it had before that rename.
- "so the replay needs the `create-source` line", "Saving and reloading use a different input", "The delete is replayed at every save" and, in "Change Files: structural operations", "an ancestor that exists there is still a stale removal and is refused" become: a save, a reload and a commit all start from the committed configuration. Before: a save works on a draft that may hold a change already. After: it never does, and a stale activation is refused by the commit alone.
- "Browser recovery first rebinds the account's eligible web metadata and operations" becomes: recovery first saves the operations of each session under its own id, then changes the ids.
- "Publication and discard remove both copies" becomes: a saved leaf has one copy, in the draft.
- "Every line in the file goes with it", "When such changes are resumed later, they read as made over an existing configuration" and "The change file says it with at most one line for each session" become: the draft keeps a copy of the line, and clearing an unreadable change file brings it back. Example: a session saved changes while no configuration existed, and its change file is then damaged and cleared. Before: resumed later, the changes pass for changes to an existing configuration. After: they still count as made over none, so the commit is refused when somebody has created the configuration since.
- "The commit checks this first, before it saves the draft" becomes: the commit first finishes an earlier commit of the account that was not cleaned up, and then checks. Example: your first commit creates the configuration, and its cleanup fails. With the check first, every later commit would be refused, because the configuration exists and your changes still say that it did not. After: the cleanup is finished, the line goes with it, and the next commit is accepted.
- "Both write the draft before the change file" and "`ResumeSessionChanges` joins one named session with the current one" become: one resume does both, and writes the draft, the change file and the draft again. Before: a failure after the first write leaves an operation that nobody can recognise as saved. After: every operation is in the draft under its own session before any id changes.
- "Opening and editing write only the change file and the draft" gains the account's notice log. Before: a resume replaces a value without a word. After: it writes there which one.
- "only the stale check of each changed leaf sees the difference" becomes: a deletion, and what was typed inside a committed entry, see it as well. Before: a configuration removed and created again while you edit is noticed only where you changed a leaf. After: the commit also asks about an entry you deleted that is different now, or one you set something in that is gone.
- "Saving one session moves only its leaf entries into the draft" becomes: it also copies the operation lines there. "Metadata follows those same effective moves" becomes: only the saved leaves of the session that typed the rename move.
- "another origin under the same account keeps its ownership" gains the same exception as other users have: its change in an entry that only the dropped rename or copy made goes with the entry, after a question.
- New: a deletion, and what is typed inside a committed entry with no previous value, carry the digest of the committed text the editor showed, so the commit can ask when that entry has changed or gone since. What is typed inside an entry that only a colleague's pending change made says that in the same place, and the commit asks while the entry is not committed and the commit itself does not create it.
- New: a rename moves only the saved leaves of the session that typed it, what a forced commit overrode is listed in the draft until its owner's file is clean, and a setting that a resume joined to another session's delete or rename of its entry is listed there so that the commit asks.

`docs/architecture/web-interface.md`, "Per-User Editor", corrected as follows:

- "A failed listing needed for that replay is also an error" is removed. Before: evicting your editor and opening the discard detail reads every account's file. After: it reads the draft and your own file.
- The restore of the shared draft's affected values "from committed configuration plus the surviving saved owners" becomes: the draft is built again from the committed configuration and every change that stays.
- "Structural instructions retained in that file after saving are lost too" becomes: they come back from the draft. Example: you saved a rename, and your file is then damaged. Before: recovery loses the rename. After: it is still pending.
- "`commit verify` validates the user's view and applies nothing" becomes: it applies nothing, and judges the text that the commit would publish, with the questions, the validation and the lockout check of the commit (AC-54, added on 2026-12-30). Example: marie commits after you opened the editor, and her commit clashes with your change. Before: `commit verify` calls your change valid, and `commit now` refuses it. After: both give the same refusal. The verify of an API session follows the same rule.
- New: a discard that has to ask shows its question in the modal, with a checkbox.
- New: reopening your work also saves the unsaved deletes, renames and copies in it to the shared draft (C-7). Before: they stayed unsaved. Where two sessions set one leaf differently, the notification bar says which value was replaced, and by which.

`docs/architecture/config/yang-config-design.md`, "Layer 4: The BGP peer pipeline". The page said that a save validates "the shared draft base plus this session's entries" and that this agrees with the commit "only while no other session holds a saved draft". It now says that a save validates the committed configuration with this session's changes, which is what its commit would publish. Before: a colleague's saved mistake can make your save fail. After: it cannot. The validation at each commit write stays.

Two forms were set aside while the resume and the artifact command were designed. A
`# ze-resumed` note in the draft would finish an interrupted resume, but the text of
the saved operations already shows it. A `force` word on `request config artifact
session discard` would confirm for a case that needs an artifact imported with a
colleague's pending work in it: a refusal that prints the exact commands of the way
out is enough.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Where "the draft already holds this" is written. You agreed to a marker in the user's pending-change file. The research found that a marker only there is wrong after a crash between the two writes, and after another user's commit removes the draft | (a) recommended: the pending-change file numbers each change, and the draft lists the numbers it holds, so the list is always as true as the draft; (b) all in the pending-change file, accepting those two cases. AC-7, AC-8, AC-10, AC-11, AC-20 and AC-24 would then be rewritten | (a), Thomas, 2026-12-27: yes, the shared draft also lists the operation numbers it holds. Superseded the same day: by "A" (the draft keeps the full text) and by C-4 (no numbers) |
| C-2 | After renaming an entry, saving, then renaming it again: should that show as one pending change or two? | (a) two pending changes; (b) one | (a), Thomas, 2026-12-27: "two changes" |
| C-3 | You delete `dummy x`, in which marie has a saved edit, and you save. What happens to her edit | (a) recommended: it stays pending. Your commit asks first and names her, and `commit now force` drops it with a notice to her. If you discard your delete, nothing is lost. The rebuild gives this at no cost; (b) your save drops it, and only the discard of your delete tells you. Her edit is gone by then, and she was not told | (a), Thomas, 2026-12-27: "LGTM" |
| C-4 | Does each delete, rename and copy still get a number? You agreed to numbers before the draft kept the full text | (a) recommended: no numbers. A change is new when its line is not in the draft yet; (b) keep them, since that is what you agreed to | (a), Thomas, 2026-12-27: "LGTM". This supersedes "agree" and C-1 |
| C-5 | The saved draft cannot be read. Today no session opens and no command helps | (a) recommended: the editor opens on the committed configuration and says so. `discard saved all` names the users whose saved settings are in the draft and asks, in the form of C-6. Then it removes the draft. Unsaved changes, deletes and renames survive in the pending-change files; (b) `discard all` does it, which would drop the other users' saved settings under a command that promises to drop yours | (a), Thomas, 2026-12-27: "LGTM" |
| C-6 | How do you confirm a discard? Example: you discard `rename a to b`, and marie has a saved edit in `b` | (a) recommended: `discard force <path>`, `discard force all`, `discard force session <id>`. The word stands before the path because a path can end in an entry named `force`. The web shows the same text with a checkbox, as `/config/recover` does; (b) `discard <path> force`, which reads like `commit now force` but cannot discard an entry named `force` without quoting rules | (a), Thomas, 2026-12-27: "LGTM", for `discard force <path>`. He was told of `discard force all` and the checkbox before. `discard force session <id>` was not shown to him, so it is C-8 |
| C-7 | What does `resume session` save? Example: over SSH you saved `set interface dummy x mtu 1400`. In a second login you typed `delete interface dummy x`, did not save it, and the line dropped. You log in again and type `resume session all`. The browser does the same by itself when it reopens your work | (a) recommended: the unsaved deletes, renames, copies and other operations of the joined sessions are saved, those of the oldest session first, also when you resume one session only. Each acts only on what its own session had typed, so the mtu survives the delete: before you typed `save`, marie sees in the shared draft an `x` that holds only mtu 1400, and so do you. Your unsaved settings stay unsaved, and nothing is committed; (b) the resume is refused when two of the sessions touch the same entry. It names `x` and both sessions, and you first drop one side with `discard session <id>` | (a), Thomas, 2026-12-27: "lgtm, all three", for a resume that clashes with the current session. (b) is rejected. Saving also when nothing clashes is the design's own choice (Task) |
| C-8 | How do you confirm dropping another session's changes when that takes an entry from a third person? Example: alice left with `rename interface dummy a to b` saved, and marie has a saved edit in `b`. You type `discard session <alice's id>` | (a) recommended: Ze stops, names marie, and `discard force session <alice's id>` goes on, in the form you chose in C-6; (b) no way to confirm: marie has to discard her edit first | (a), Thomas, 2026-12-27: "lgtm, all three" |
| C-9 | The words that confirm clearing a draft that cannot be read. Example: `discard saved all` answers that thomas and marie, and perhaps others, lose saved settings | (a) recommended: `discard force saved all`, which puts `force` where C-6 puts it; (b) typing `discard saved all` a second time, which a repeated command can do by accident | (a), Thomas, 2026-12-27: "lgtm, all three" |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- write the three example tests and the two-histories pair, unit and `.et`, and run them on the unchanged code. Add Thomas's rulings to "Design decisions" of `docs/architecture/config/yang-config-design.md`
   - Tests: `TestDraftMarkerExample1`, `TestDraftMarkerExample2`, `TestDraftMarkerExample3`, `TestDraftMarkerTwoHistoriesHeld`, `TestDraftMarkerTwoHistoriesNew`, and the first three `.et` tests
   - Verify: the three examples fail with the result the Task describes, and at least one of the two-histories pair fails. An example that passes, or fails another way, breaks A-1: stop and return to the design
2. **Phase: Lines and files** -- the digest on a deletion line and on a line that adds something inside a committed entry, `^pending:` on one inside a colleague's pending entry, with the previous value read from the text behind the screen; the draft's header, record, note, `# ze-overridden` and `# ze-joined` lines, each parsed strictly and covered by `TestDraftRecordRoundTrip`; one draft reader and one draft writer used by every draft writer of the census; the limits on rename merging
   - Tests: `TestChangeFileDeletionDigest`, `TestDeletionDigestEveryRecorder`, `TestDraftRecordRoundTrip`, `TestDraftMarkerEveryWriterKeepsRecord`, `TestDraftRecordInvisibleToReaders`, `TestDeltaSessionWritesNoFile`, `TestRenameMergeLimits`
   - The `new-config` and `mixed-config` lines (Census): every change-file writer keeps them, the draft's record holds the line of a session with saved changes, and the note has its form for "no configuration before"
   - Starts after the commit of `editor_absent.go`, `editor_baseline_record.go` and `change_file_new_config.go`, which this phase builds on
   - Verify: tests fail → implement → tests pass. Replay is unchanged so far
   - Implementation notes, package 2c (one reader and one writer of the draft). Landed in ae6f407b3a, with its new tests green:
     - `editor_saved_draft.go` holds `readSavedDraft`, `writeSavedDraft`, and what a writer does to the record: `setHeld` (save), `dropRecordOf` (commit, discard of everything), `KeepHeld` (discard of a path, forced commit), `giveRecordTo` (both resumes). A rename reads the draft through `readSavedDraftForEdit`, which records the rename even when the draft cannot be read
     - The unreadable draft was planned for phase 5. Its refusal, and the notice of a session that opens without it, came forward: a strict reader needs an answer for a draft it refuses. `discard saved all`, `discard force saved all` and `TestDoctorUnreadableDraft` stay in phase 5. `TestUnreadableDraftRefusedNotIgnored` covers the refusals, and `TestDraftUnreadable` stays for the texts of the question
     - The refusal prints `ze data rm file/active/<name>.draft`, which works while the daemon is stopped. An artifact and a backup print the command for their own store (`SetDraftClearCommand`)
     - `artifactOperationFailure` printed `ze show doctor` after the fix of any error that was not an artifact refusal. It now prints an operator error as it is
     - A discard that leaves nothing saved still leaves a draft with only its header, as it left an empty one before. The commit cleanup and the forced commit remove it. Phase 4 decides it for a discard, with AC-8
     - A rename a to b, save, rename b to a gives the committed content after any number of saves, and holds two operations. `TestDraftMarkerRenameBetweenSavesStaysTwo` checks it
3. **Phase: Rebuild** -- save, view, resume and snapshot build the draft from the committed configuration; the one resume, in place of `ResumeSessionChanges` and `resumeSession`, with its notice of the values it replaced
   - Tests: Phase 1, `TestDraftRebuildTwoUsers`, `TestDraftRebuildEqualLines`, `TestDraftMarkerEqualsView`, `TestDraftMarkerEveryKindSavedRepeatedly`, `TestDraftMarkerResume`, `TestResumeUnfinished`, `TestResumeMergesSessions`, `TestContestedLeafLastSaved`, `TestDeleteKeepsColleagueEdit`, `BenchmarkDraftRebuild`, `TestDraftMarkerIsolatedEditor`, `TestDraftMarkerChangeFileWriteFails`, `TestDraftMarkerTwoSessions` for a save, `TestDraftMarkerRenameChainAcrossSave`, `TestDraftMarkerSetCreatedThenMoved`, `TestDraftMarkerSharedCreationRenamed` and `TestRenameKeepsColleagueLeaf` for a save, `TestDraftMarkerDeleteThenSetOneCopy`
   - Remove in this phase: `prepareDraftReplay` with `entryMove`, `materializedEntrySource`, `entryHasIndependentOwner`, `producesEntry` and `deletedLater`; `assignmentsUnderDelete`, `retainUnderDelete`, `otherOwnersUnderDelete` and the `keep` argument of `consumeChangeEntriesOf`; `applyStructuralOps`' tolerant branch with `renameAlreadyApplied` and `copyAlreadyApplied`
   - Keep: `planCreations`, `copyBeforeRenames`, `recordImplicitCreation`, `withoutCommittedSources`, `dropDeletedAssignments`, `entryStart`, `recordedDeletions`, `positionCreatedEntries`
   - The one resume keeps `recordJoinedBaseline`, with its write before all others, and a mix of baselines (Transformation Path, "An editor that may create its configuration"). `TestDraftMarkerResume` gains the case of a marked and an unmarked session, in both directions, and of a session with nothing pending
   - Verify: the wiring tests pass
   - Implementation notes, package 3a (rebuild and save). Landed in 30b15cec9d, as 3b to 4b-1 did. The runs before that commit had no red but the known ones of other work, which its message counts:
     - `editor_draft_rebuild.go` holds `rebuildDraft`, and `saveOperations` and `saveLeaf`, which add the changes of a session to the saved ones. `SaveDraft` uses them, and checks a second rebuild with its own changes alone
     - `planCreations` joined `rename a to b` and `rename b to c` in front of a `delete c` or a `rename c` between them when the session also held a creation. The rename then did not fit and was lost. It now keeps the two apart there (`usesAddress`), for the draft and the commit (AC-29, `TestDraftRebuildReplaceBesideCreation`)
     - `walkMetaReadOnly` did not enter a freeform block, so a save with a setting in one was refused. `TestDraftRebuildEveryNodeKind` saves a value in each node kind. A named entry of a flex container has no path in `walkPath` or `walkOrCreateTree` either, so no editor command reaches one, and no Ze module declares a flex container
     - An empty container that a delete leaves in the view has no line in a draft or in a committed file. The draft is right, and `TestDraftMarkerEqualsView` compares the view in its written form
   - Implementation notes, package 3b (view and pending snapshot):
     - `editor_view.go` holds `readPending` (the saved changes with the unsaved ones of one account added, by `addUnsaved`) and `showPending` (the view). `reloadSessionView`, `LoadDraft` and `checkDraftChanged` use the view, and `readPendingDiscardChanges` uses the read alone. `projectSessionTree`, `prepareDraftReplay` with its helpers, `otherOwnersUnderDelete` and the tolerant argument of the replay around entries are gone
     - Typing a rename (`writeThroughRename`) moves a whole entry, which could hold leaves of another session of the account. By reading, it never does: `validateRenameLiveConflict` refuses the rename while any other session, of the same account too, has a pending setting at the old or the new name. `TestRenameTwoSessionsOfOneAccount` pins it. If a later package lets such a rename through, it MUST move the leaves of its own session only
     - Closed in 5a: `Previous` of a new change is read from the text behind the screen, no longer from the configuration on disk
     - Closed in 3d, except for API sessions: each refresh of the text behind the screen also moved the baseline that a commit reads to tell a new activation target from one that somebody removed. A commit now also reads the digests and the previous values of the settings there. The changes of an API session carry no digest, so its commit still judges by the text it opened with
     - `applyStructuralOps` keeps its tolerant branch, with `renameAlreadyApplied` and `copyAlreadyApplied`, for three files: the conflict scans in `editor_create_entry.go`, the creation records in `editor_implicit_create.go`, and the activation baseline (`editor_activation_baseline.go` since 3d). None of them replays over the draft, and none passes a member operation or an activation, so the tolerant lines of `applyMemberOp` and `applyToggleOp` serve a test alone (`editor_leaflist_sequence_test.go`). Phase 4 decides
   - Implementation notes, package 3c (the one resume, and the web session over an unreadable draft):
     - `editor_resume.go` holds `resume`, the one path of `ResumeSession` and `ResumeSessionChanges`; `editor_resume_merge.go` which setting stays and the joined lines; `editor_resume_notice.go` the notice. `resumeSession`, `resumeSessionMetadata` and `giveRecordTo` are gone
     - Two additions to Transformation Path step 11. A session can resume one that started after it. The settings of the later one keep their id in the first change-file write, and a last change-file write gives them the new one: under the new id a repeat would take them for older than what the later session saved. And the change file and the draft name different sessions after a stop between their writes, so `DraftRecord.FollowOwners` gives a saved operation the session of its line in the change file. Step 4 alone would not recognise it
     - A session with no change of its own that stopped after the first draft write left a `# ze-joined` line that nothing took out (`leftJoined`, found by writing `TestResumeUnfinished`)
     - Known and accepted: after a stop at the last write, or after a stop, a save and a repeat, a setting that its own session put back after its own delete can get a joined line. The commit then asks once more than it has to. In the same case a value that its own session had replaced can be named in the notice
     - Closed in 4b: the resume settles first (step 3), and moves the `# ze-publishing` note and its `# ze-overridden` lines to the new session id
     - The web tells that the draft cannot be read through `cli.UnreadDraftNotice` and `cli.IsUnreadableDraft`, not through a new method of `contract.Editor`
     - Tests in place of single names above: `TestDraftMarkerResume` is split (`TestDraftMarkerResumeSays`, `TestDraftMarkerResumeNoticeNotWritten`, `TestDraftMarkerResumeMasksSecrets`), and `TestArtifactSessionNamesReplacedValues` and `TestWindowNoticesNameReplacedValue` hold its artifact and web parts. New: `TestEditorOverUnreadableDraft`, `TestResumeSavesOperationsOldestFirst`, `TestResumeLeavesOtherAccounts`, `TestResumeUnfinishedKeepsTheBaseline`, `TestDraftRecordFollowOwners`
   - Implementation notes, package 3d (what the review of phase 3 found):
     - `editor_activation_baseline.go`: a commit judges a missing activation target by each text that the session's settings there were typed over, read from the store or its history (`storage.ReadStoredTextLocked`). A text that nothing stores refuses the commit, with `discard <entry>`. `TestActivationRefusedAfterViewRefresh`, `TestActivationForcedAfterViewRefresh`, `TestActivationCommitsAfterViewRefresh`, `TestActivationWithoutItsTextIsRefused`
     - The changes of one leaf-list are printed in the order they were saved, and a save puts a whole list last (`writeStoredLeafListLines`, `saveLeaf`). A resume puts the members that a later session saved into an earlier list that is not saved (`foldSavedMembers`). `TestLeafListPrintsStoredOrder` and `editor_member_resave_test.go`
     - `editor_unread_text.go`: a refusal over a draft or a change file gives the number of the line and none of its text. `TestUnreadableDraftShowsNoText`, `TestUnreadableChangeFileShowsNoText`, `TestUnreadableDraftBannerShowsNoText`
     - The web compares the digest of an unreadable draft and parses it again only when it changed (`cli.DraftStillUnreadable`, `TestUnreadableDraftIsParsedOnce`). Until then its view does not follow the commits of others. The recovery page keeps the editor open over such a draft (`TestRecoveryOverUnreadableDraft`)
     - A delete in one login keeps what another login of the account typed there and did not save (`restoreOtherAssignments`, `TestDeleteKeepsWhatAnotherLoginTyped`)
     - Closed in 30b15cec9d: in an API session, a deactivated member of a plain leaf-list that was deleted came back active when the whole list was set (`TestDeltaDeletedInactiveMemberStaysDeleted`)
4. **Phase: Taking changes out** -- discard, forced commit, cleanup after a commit, the `# ze-publishing` note, the unreadable change file
   - Tests: `TestDraftMarkerDiscardEveryKind`, `TestDraftMarkerDiscardWriteFails`, `TestDraftMarkerDiscardLeafUnderKept`, `TestDraftMarkerTwoSessions` for a discard and a commit, `TestDraftMarkerDroppedMemberOperation`, `TestDraftMarkerForcedCommitUndoesOperation`, `TestForcedDiscardTakesMovedLeaves`, `TestDraftMarkerDraftRemoved`, `TestCommitUnfinishedCleanup`, `TestCommitNoteStates`, `TestDraftMarkerCommittedReplaced`, `TestUnreadableChangeFileKeepsSaved`, `TestDraftMarkerSharedCreationRenamed` and `TestRenameKeepsColleagueLeaf` for a commit and a discard, `TestObsoleteFieldStillDiscards`, `TestOverriddenFinishedLater` for a forced commit, and the discard, resume, forced-commit and `draft-rename-colleague-edit` `.et` tests
   - Remove in this phase: `restoreDeletedNodes`, `restoreMovedEntries`, `restoreMovedName`, `restoreCommittedValue`, `pruneDiscardedCreations`, `pruneCreationMaterializations`, `creationFootprint`
   - The editor that may create its configuration: settling before its baseline check, the note after `refuseEmptyCreation`, and the marks after the rewrite of an unreadable change file. `TestCommitUnfinishedCleanup` gains a first commit whose cleanup fails, then a reopened editor that commits again; `TestUnreadableChangeFileKeepsSaved` gains a marked session
   - Verify: tests fail → implement → tests pass. Phases 3 and 4 land together: between them a discard still repairs a draft that a save now rebuilds
   - Implementation notes, package 4a (discard, forced commit and cleanup):
     - `editor_take_out.go` holds the one removal: `takeOut` (a path, or the overridden changes of one owner) and `takeOutSession` (everything of one session) change the change file and the record in memory, and `settleDraft` rebuilds the draft or removes it. `DiscardSessionPath`, `DiscardOtherSession`, `discardOverridden` and `cleanupSessionDraft` use it. The helpers named under "Remove in this phase", with `discardSavedSessionPath` and `dropChangeFileSession`, are gone
     - A dropped rename or copy takes the settings and the operations of its session at the name it made, and then at the next name of the chain (`takeAlong`). What the session set there after a deletion or a rename took the entry away stays
     - Order of writes. A discard: the draft, then the change file. A forced commit, since 4b: the draft with the note and the overridden lines, the configuration, the change file of the committer, each owner's change file and notice, then the draft once more (Transformation Path 9)
     - After a stop, or a failed last draft write, a forced commit leaves overridden changes in the draft. The `# ze-overridden` lines of 4b finish it at the owner's next action
     - AC-8: the last saved change that goes takes the draft with it, for a discard too. This closes the point that package 2c left open
     - AC-53: the editor remembers whether the draft it shows was there (`sawDraft`), and `checkDraftChanged` reports a first draft and a removed one. `LoadDraft` takes the time of the draft before it reads it
     - A save shows what the other logins of the account have not saved (`withOtherLogins`)
     - `dropIdleSources` reads what others saved from the draft in memory, and lists no change file. The files of the other accounts are read only when a discard takes away an entry that a rename or a copy made: phase 5 asks the question of AC-35 there (`editor_discard_question.go`)
     - Known: a rename that goes only because its `create-source` line served nothing any more does not ask for those files. A commit whose draft stays for others is reported to the committer at the next poll as a change by another session, as before
     - The four `.et` tests are in `test/editor/session`: `draft-replay-discard-saved`, `draft-replay-resume` (owed by phase 3), `draft-replay-forced-commit` (a rename onto the deleted name against the colleague's saved delete, because two changes at different paths below a delete did not conflict before phase 5) and `draft-rename-colleague-edit`
   - Implementation notes, package 4b-1 (the note of a commit). Phases 3a to 4b-1 landed in 30b15cec9d:
     - `editor_settle.go` judges and settles the note. `editor_publishing_note.go` writes it, and compares the stored text after an answer of the daemon. There is one note for each session
     - Order of writes: the draft with the note, the configuration, the change file, the draft last
     - Every caller that staged a commit gives the daemon's error to `SettleFailedCommit`, and never clears the candidate itself. A refused forced commit puts back the note it went over. A second staged commit that is refused while the first one runs keeps the note of the first
     - `ClearCandidateTextWithGuard` clears the candidate of one text only, and refuses while a commit to an explicit file is half done. `clearLeftCandidate` lets an offline commit clear a candidate that was left behind
   - Implementation notes, package 4b-2 (what a forced commit takes). Landed in 30910af52d:
     - The `# ze-overridden` lines are written, told to their owners and struck
     - A commit is validated by the changes of its own session, with the operations of an unfinished commit in it when it is forced (`CommitCandidate`). What a colleague saved neither refuses it nor hides a mistake in it
     - The web banner keeps a notice and the standing text about an unfinished commit side by side (`WindowNotices`)
   - Implementation notes, package 4c (the unreadable change file). Landed in f63d4084ef:
     - `/config/recover` and `discard all` write the file again from the draft (`savedChanges` in `editor_change_recovery.go`, Transformation Path 12)
5. **Phase: Questions** -- the conflicts at commit with the notices at save; the discard forms in the editor, the browser and the artifact command, with help, completion and the artifact command's declared failures; the unreadable draft and its doctor check
   - Tests: `TestDeletionComparedWithHistory`, `TestSettingInRemovedEntry`, `TestDoctorUnreadableDraft`, `TestJoinedSettingAsks`, `TestUnfittingChangeNoticeAndRefusal`, `TestDiscardAsksForColleague`, `TestDiscardForms`, `TestDiscardKeywordsAreNoRootNode`, `TestWebDiscardAsksInModal`, `TestArtifactSessionDiscardRefused`, `TestDraftUnreadable`, `TestQuestionListsChanges`, `TestRenameKeepsColleagueLeaf` and `TestOverriddenFinishedLater` for a discard that asks, and the last four `.et` tests
   - Verify: tests fail → implement → tests pass
   - Implementation notes, package 5a (the questions of a commit). Landed in 2e9fbd04ed, 2cdde89e97, 608bb9c4bd, e4d2fcf791, fed23c7d07 and 6a7b362a2b:
     - `editor_commit_questions.go` collects every question under one lock. `editor_commit_stale.go` asks about deleted entries and removed ones, `editor_commit_pending.go` about an entry that only a colleague's pending change makes, `editor_commit_joined.go` about what a resume joined, and `editor_commit_unfitting.go` finds the changes that force does not pass. `editor_set_again.go` holds the rule for a deletion whose entry was set again. `config/prune_difference.go` gives the settings that differ
     - The questions come before the validation and before the save, so a refused commit leaves every file as it was (Transformation Path 8)
     - `contract.Conflict` gained `Problem`, `Changes` and `Unforceable`. One printer, `ConflictsText`, serves the editor and the web
     - The notice at a save shows in the web terminal too
     - A forced commit refuses two renames that no longer fit
     - Added after the rest of 5a, in d6d0b8c30e: a commit asks nothing about a colleague's copy that waits for it (`withoutWaitingCopies` and `copyWaits` in `editor_commit_questions.go`). Before, the owner's commit was refused over the copy and the copier's commit until the owner's, so neither could commit, against AC-28. What the copier typed in the entry knowing that it is the owner's (`^pending:`) makes nothing, so it asks nothing and waits too. The question stays when the copier made the entry too, without knowing of the owner's, because the copy could then go first. It also stays for a change of the owner at the new name, for a delete of the owner that meets the copy, and for a rename that takes the entry away. Once the copy is pending, that rename is refused when it is typed, so it meets a copy only when it was typed first. An entry that is committed already is not part of the exception
   - Implementation notes, packages 5b and 5c (the questions of a discard). Landed in 063110beb9, f8fdaa1715 and 86ee163485:
     - `contract/discard.go` holds the one grammar (`ParseDiscard`), the request and the question. `editor_discard_question.go` decides what others lose, in two views, with the saved operations in the order of the draft. It refuses a discard that would take a change which the daemon is still publishing
     - `editor_discard_draft.go` clears an unreadable draft. It reads no change file before the removal, and the removal is its only write. The doctor check is `doctor-config-draft-unreadable`. A draft that can belong to an external plugin whose schema is not there is a warning
     - The browser shows the question in the commit modal. The answer names its target with a response header, so the markup of the Discard button did not change
     - The artifact command refuses and prints the commands of the way out
     - The audit text of a discard has one source, `TakeDiscardAudit`, joined to the session's own changes by `WithDiscardAudit`. The hub adapter passes it on
     - `MaskUnreadText` hides what follows a secret keyword in a configuration that no parser reads, and every stored secret, password hash and private key in it. It is for display only
   - Outside review of 063110beb9, f8fdaa1715, 86ee163485 and d6d0b8c30e, 2026-12-29: 0 blocker, 3 issues. All three are fixed in 5dde78e634:
     - In the web terminal and the CLI bar, `discard saved all`, `discard session <id>` and `discard all` read the remaining changes after the discard, for the audit row. When the change file could not be read, the operator got an error and no row was written, although the discard had happened. Now only the row of `discard <path>` reads them (`terminalAuditDetail`, `TestWebDiscardWritesItsRowWithoutAReview`)
     - A copy that a colleague had not saved was not followed. (A rename there is refused when it is typed.) A setting of another login of that colleague at the new name then stayed pending under an entry that was gone. The name now goes for the logins of that account alone (`goneNames.typed` in `editor_discard_question.go`, `TestDiscardAsksForUnsavedNameBeyond`)
     - `discard session <id>` answered an error, with no audit row, when the user's own change file could not be read, although the discard had happened. It is a warning now, and the row is written (`showAfterDiscard`, `TestDiscardSessionOverOwnUnreadableChanges`)
     - Wording: a note of package 5a called d6d0b8c30e uncommitted, and `docs/guide/config-editor.md` used an account name in an example
     - `MaskUnreadText` and `copyWaits` were reviewed clean
   - Second review, 2026-12-29, over 5dde78e634 and the first fix for AC-49: 5 issues, fixed in f084bb3c63. The reviewer's own list was not kept, so the issues cannot be named one by one. The fixes that the diff shows, each seen red under a break:
     - A save and an edit over an unknown line (`readCommittedTreeFrom`), a commit (`parseForCommit`), an API commit (`prepareDeltaCommit`) and the review (`pendingReviewChanges`)
     - A discard whose view could not be computed again (`warnUnshown`), and one that the store could not write (`releaseDiscard`)
   - Third review, 2026-12-29: 3 issues, fixed in f084bb3c63. The commands of the refusal name the folder of the store, the steps for a backup were corrected, and the audit row of `discard all` lists what went
   - Closure reviews, 2026-12-29. The first closing agent found 1 issue and fixed it: when the review of the pending changes failed, `Editor.Diff` answered the whole screen, so the audit row of `discard all` over an unreadable change file named what a colleague had saved, which stays pending. The row now lists the session's own changes (`unreviewedChanges`, `TestDiscardAllRowOverUnreadableChanges`). A second closing agent, which wrote none of the code, reviewed that fix: 0 blocker, 0 issue. The findings are under `## Review Gate`
   - Round 6, 2026-12-30, over the whole change set: 4 blocker, 7 issues, and 6 more issues in the fixes. All are fixed in 2fac183fe4, and listed under `### Round 6`
6. **Phase: Pages** -- the governing page, the web page passage, the guides and the feature declaration
   - Verify: no page or source anchor names a removed function
   - Implementation notes: each package updated its pages in its own commit, from 947314e74d to 86ee163485. d6d0b8c30e corrected "Conflict Detection" in `docs/guide/web-interface.md`, which now says when a commit and a discard ask and how to confirm each

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | No code decides from a name whether an operation was applied to the draft; content and record are always one write |
| Naming | Every refusal and question names the entry, file or line it is about in words an operator uses, and no `# ze-` word appears in one |
| Data flow | Only the draft writer prints a draft; only the draft reader settles notes; the commit still replays everything on the committed configuration |
| Operator errors and doctor codes | Every refusal is an `opererr` error with its fix on the last line (`ai/rules/user-facing-errors.md`) |
| Rule: `ai/rules/simplicity.md` | Every function on the removal list is gone, with no second route left |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Three operator examples right | The first three `draft-replay-*` `.et` tests, red before and green after |
| Guessing rules removed | `rg` for each name on the removal lists of Phases 3 and 4 finds nothing in `internal/component/cli` |
| One draft writer, one resume | `rg "DraftPath\("` beside `WriteFile` finds one site, and `rg "ResumeSessionChanges\|resumeSessionMetadata"` finds one implementation |
| Page agrees with the code | `rg "replay cursor" docs/architecture/config/change-file-structural-ops.md` finds nothing |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | The header, the record, the notes and the digest are parsed strictly. A bad line or a missing header is an error, never "nothing held" |
| Ownership | No session can drop another account's change, except through `commit now force`, `discard session <id>`, `discard force` and `discard force saved all`, each under its existing permission. Settling touches the reading account's own files and note only (`discard session <id>` settles for the session it names), and removes only what a commit published, or what a `# ze-overridden` line says was taken from this account. Only the cleanup of a forced commit, a confirmed discard and `discard session <id>` write another account's file |
| Secrets | Digests are of whole files, stay in files with mode 0600, and are never shown. The notice log gets only masked values. No question, notice or error prints a sensitive value or the text of a line that cannot be read |
| Resource use | The record holds one line per saved operation. At most one publishing note per session, and one `# ze-joined` line per joined setting |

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
- A record of what a file holds belongs in that file. Put anywhere else, it is a second fact that a crash or a deletion can make false.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Saved lines are compared as text, in order, repeats counted | A set of lines; a number per line | A set confuses two equal deletes. The order is enough, because delete and rename lines are only appended, and a saved rename is never merged |
| One note only, for a commit that was about to publish | No note, and a refusal after a failure | Every daemon commit passes a moment in which the new configuration is active and the committer's changes are still listed. A colleague's save then would undo a swap of names, with no failure anywhere (AC-40) |
| The digest of the whole committed file, in the note and on a deletion line | A version stamp; a fingerprint per entry | A stamp does not exist for a configuration kept as a plain file. The digest is what the history already uses, and it says nothing about one secret |
| The same digest on a line that adds something inside a committed entry | A flag that says the entry was committed; a creation record for every new entry | A flag cannot say which of two nested entries was committed, and both need a new field. A creation record would add a pending change to every `set`. The digest, its place in the line and its reader exist already |
| `^pending:` and the list, in the place of the digest, for a setting in a colleague's pending entry | The digest there too; the colleague's name or change; the entry's key | The committed text never held the entry, so its digest answers nothing. Whose change it was does not decide, only whether the entry is committed or made by this commit. Who still holds it is read at the commit, for the text. A key would be wrong after a rename. The line says what it was typed in, not what the draft holds |
| Only the account that owns the change file settles its note, `discard session <id>` excepted | Any session settles any note | A colleague's save would write another user's file. It is enough that the save leaves the published operations out. `discard session` writes that file on purpose, as today |
| After "neither", the draft leaves the operations out and the owner decides | Apply them again; record the outcome of every commit in the note as well | Applying again can undo a rename silently. The case needs a cleanup that failed and a second publication before the owner's next action, so a question with a way out is enough |
| The replaced text found stored again also counts as "neither" | Take it as proof that nothing was published | After a rollback it is the same text, and the changes just rolled back would be published again without a word. The price is a question after a daemon that stopped in the middle of a commit |
| In "neither", the draft says what the commit held, and the change file is completed from it | Take a change file that lacks the lines as proof that the commit was published, and finish the cleanup without a question | Lines are missing only when the commit held an operation and the cleanup got as far as the first file. Every other case needs the question anyway, so the proof would be a second rule that spares one question. With no rule, `commit now force` would publish the saved settings without the renames they belong to |
| "your commit is still being applied" | Let the session change what is being published | The cleanup would then remove or keep the wrong lines. The staged candidate says whether the commit runs, and no time limit does: loading the configuration and rolling it back have no fixed longest duration, and a clock that is set would move the limit. `commit confirmed` changes nothing here, because its candidate is made active before the window opens. This is the design's own choice |
| What a forced commit overrides is listed in the draft, and its owner's next action removes what the cleanup could not | The list in memory, as today; the forcing user's next action removes it | The list in memory is gone when the editor closes. The forcing user may never come back, while the owner cannot publish without acting first. Whoever loses a change is told. When a third publication hides whether the forced commit was applied, nothing more is removed, and the conflict is asked about again (AC-51) |
| A rename moves its own session's leaves only | Move every session's, as today | After a discard or a colleague's force, the moved leaves of the others would stand at a name nobody asked for, and their commit would publish it (AC-47) |
| A discard asks when the operations alone no longer make the entry | Look for the entry in the rebuilt draft | A colleague's leaf brings its entry back, so the question would never be asked |
| A header line in every draft | Read a draft without a record as "no saved operations" | Its operations would count as new and act on the saved leaves again, so a deletion could strike settings typed after it. A refusal with a way out costs the saved settings of a draft from an earlier build, once, before the first release |
| Resume saves the operations first, then changes the ids | Keep them unsaved, with their old order; a note that finishes an interrupted resume | An unsaved delete of one session would strike the saved leaves of the other at the next save (AC-43). With every operation in the draft, its text is enough to recognise it after a failure, for one resumed session as for several (AC-42) |
| A `# ze-joined` line keeps the clash of two sessions that a resume joined, so the commit asks | Publish it, as if one session had typed both; leave the setting under its old session id; ask at every delete that is followed by a setting | Published, it is an entry nobody asked for. Under its old id the setting could not be left when it belongs to the resuming session. The last alternative would ask about example 3, where the operator's intent is clear |
| `spec-config-list-entry-insert`, Phase 2 | - | It has to change. A move is one more operation line: listed in the draft once saved, and run at every rebuild from the committed configuration, never twice on one draft. Wrong there now: that directives exist in change files only; that a save replays every operation on the draft; that a discard undoes a move in the draft; that a rename chain merges across a move that names it; and any row that says no directive reaches a draft. A move of a colleague's saved entry waits for the leaves, as a copy does |

## Known Limitations
- Deleting a list member drops the session's saved deactivation of it, as today. Discarding that delete brings the member back active, not deactivated as it was saved. Draft and commit agree on it (AC-25).
- When the daemon answers a commit with an error although it published it, and a rollback is published before the editor has compared the stored text, moments later, the commit counts as refused, and its changes stay pending.
- When the daemon refuses a staged commit and removing the candidate fails too, that session is told "your commit is still being applied" until `ze` starts again. Nobody can commit in that time, as today. Then its commit asks (AC-41).
- Clearing an unreadable draft makes a change listed in a `# ze-overridden` line pending again for its owner. Its `# ze-joined` lines are lost too, but so are the saved settings they are about, so only an unsaved one is then committed without the question. Ze no longer asks about a commit whose note was in it, and the question says so (AC-20).
- A container that was removed is made again without a question by a setting in it: outside a list entry it has no existence apart from its settings (AC-52).
- A setting typed by an earlier build has neither a digest nor `^pending:`, so it counts as part of an entry of the session's own (AC-52).
- `ErrConfigCreated`, `ErrConfigRemoved` and `ErrConfigMixed` refuse even a forced commit, so for them `commit now force` does not go on as AC-41 (c) says. Only the editor that may create its configuration reaches them, and `discard all` is the way out.
- A rollback or restore shows in the shared draft at the next save, discard or commit, not at once.
- A saved leaf at the new name of a rename that no longer fits stands in the shared draft in an entry that holds only that leaf. Its owner is told at each save, and the commit asks (AC-33).
- Two sessions of one account that start at the same origin in the same second have one session id, as today. Ze takes them for one session.
- A draft edited by hand so that one `# ze-held` line is removed and the header stays is not detected. That operation counts as new and acts on the saved leaves again.
- After a failed cleanup and another publication, Ze asks even when the commit was published (AC-41). Forcing then applies the changes once more, so a swap of two names is undone. The question lists the changes and says that they may already have been applied.
- In a configuration that cannot be parsed, a secret after a misspelled keyword is still shown. It looks like any other word there. A stored secret, a password hash and a private key are hidden wherever they stand.
- After a forced commit that stopped, an API commit can come before anybody acts. The `# ze-overridden` lines then stay, and Ze cannot tell whether the forced commit was applied (AC-51, the case of another publication).
- A colleague deletes an entry of a list, and you then make another change to an entry that you had moved there. The shared draft can show an entry that was made again as the last one. Your commit asks, and publishes the right order.
- A `rollback` in the terminal compares the old version with your screen, which also shows the moves that colleagues saved. When such a move already gives a list the old order, Ze records no move of yours, so your commit leaves the committed order as it was.
- When a discard stops between its two writes and you repeat it, a setting that was saved has no row in the audit log: the first write had already taken it out of the draft.
- After a resume that stopped halfway, beside a commit that was published and not cleaned up, Ze can ask one question more than needed (the order in `settleSaved`). Such a stop is rare.
- `commit verify` does not check two refusals of `commit now`: the one beside an open confirmed commit, and the one of a first commit that would publish an empty configuration (AC-54).
- You delete one of the settings that a colleague saved in their new entry, copy that entry, and they discard it. Your commit then publishes the entry and the copy empty, without a question. Found by reading, and older than this spec's last fixes. Owned by `plan/release/fixes/spec-commit-asks-about-implied-creation.md`.
- You insert a list member in a colleague's new entry, where the container of that list did not exist yet, and delete that member again. Your commit then publishes the entry without the colleague's settings, although you have nothing left in it. Found by reading too, and as old. The same spec owns it.
- When three users work on one pending entry and two of them copy it, the two copies can trade places in the shared draft at the next save. Only their order differs, never what they hold.
- You and a colleague set the same leaf in an entry that is not committed, and you copy the entry. The copy has your value, also when the colleague saved theirs later.
- You copy an entry in which a colleague has something saved, and then set something in the entry. The shared draft and your screen after a save show that in the copy too. Your commit publishes the copy without it. The same holds for an entry that is only yours, inside an entry that the colleague made by a copy or a rename: they copied `dummy target` to `fresh`, you set `fresh unit 10`, copy it to unit 20, and set something more in unit 10.
- Two users insert a member in one leaf-list, and each names the other's member. The shared draft can then show neither. Only the draft is affected.
- You create an entry, and a colleague copied another entry to that same name. The shared draft can leave the colleague's copy out. Only the draft is affected.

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
- [ ] Every AC row demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests (`./le test unit pkg path ./internal/component/cli/`, the same for `./internal/component/config/` and `./internal/component/web/`), `./le test functional editor`, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied: lint fixed rather than disabled, the focused check for the changed behavior run once with its OUTPUT PASTED, and any red named with the one-line reason it is scaffolding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.et` tests for end-to-end behavior
- [ ] Interop tests for protocol features: N-A, no protocol behavior

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

## Implementation Summary

### What Was Implemented
- The shared draft lists every saved operation, and each save, view, discard, resume and cleanup rebuilds it from the committed configuration (`rebuildDraft`, `writeSavedDraft`)
- One removal for discard, forced commit and cleanup (`editor_take_out.go`), and one resume (`resume` in `editor_resume.go`)
- A note about a commit under way, which the next command settles (`editor_settle.go`)
- The questions of a commit and of a discard, with `force` to confirm, in the editor, the browser and, as a refusal with commands, the artifact session
- `discard saved all`, `discard force saved all`, and the doctor code `doctor-config-draft-unreadable`
- A refusal over a line this build does not know, with the commands that correct it (`sessionLinesRefusal`)
- From round 6: every draft and change file is read back before it is written (`SerializeDraft`, `changeFileText`)
- From round 6: a commit gives new list entries the order of the screen (`orderMadeEntries`), and a rollback or a `load` that replaces restores the order of `ordered-by user` lists (`loadOrder`)
- From round 6: `discard <path>` follows a rename that is not saved, takes one member of a list, and refuses a path with nothing of yours (`ErrNothingDiscarded`)
- From round 6: `commit verify` judges what the commit would publish, in the terminal, the browser and the API

### Bugs Found/Fixed
- The three operator sequences of `## Task`: `TestDraftMarkerExample1`, `2` and `3`
- The findings of the reviews, listed in Phase 5 of `## Implementation Steps` with their tests
- close-1, found at closure: the audit row of `discard all` over an unreadable change file named a colleague's change as discarded. `TestDiscardAllRowOverUnreadableChanges`
- Round 6, 17 findings, with the test of each under `### Round 6`. The four that stop an operator: a shared draft that nobody could read after a flag was saved and deleted; the same, or a false question, after a long secret was replaced; a commit that published a setting Ze had called discarded; a commit that gave new list entries another order than the screen

### Documentation Updates
- `docs/architecture/config/change-file-structural-ops.md`, `docs/architecture/web-interface.md`, `docs/architecture/config/yang-config-design.md`, `docs/guide/config-editor.md`, `docs/guide/web-interface.md`, `docs/guide/command-reference.md`, `docs/guide/health-checks.md`, `docs/guide/audit.md` and `features/configuration.md`, in the commits of the packages and in the fix of close-1
- The eight decision rows of 2026-12-27 in `docs/architecture/config/yang-config-design.md` keep the path of this spec as the source of the decision, as rows of other closed specs do. A decision row, its source included, changes only with Thomas
- `./le doc check all` fails at closure on two rows of the journal (`behavior-change-leaves-repository-users-stale.md`, `command-takes-an-untyped-positional-value.md`), whose rule points are gone. This spec changed neither, and the output names no page of this spec
- Comparison and website-only pages: a search for "saved draft" and "shared draft" in the use cases, FAQ, labs, guides and comparison pages finds nothing
- Pages under `checked` in the news fragment: read by the first closing agent. The second searched them for the subject and found nothing
- Wiki pages left behind until the next wiki sync: `editor-workflow.md`, `web-ui.md`, `audit.md`, `health-checks.md`

### Deviations from Plan
- AC-49 planned the text of `unknownLinesRefusal`, whose fix is to edit the file. A session reads the version in the store, so the fix is an import, with a text of its own (`sessionLinesRefusal`)
- The audit rows of a discard were added on Thomas's answers of 2026-12-29

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `Editor.Diff` fell back to the diff of the whole screen when the review failed | The screen also has what colleagues saved, so an audit row named their changes as the user's | First closing review | `unreviewedChanges` lists the session's own changes |
| approach | AC-49 was taken as proven by the discards alone | A save and a commit in a session gave the parser's error, and the browser could do neither | Reading the test bodies for the proof table | Fixed in f084bb3c63 |
| approach | The gate was called clean after 5 rounds | The rounds had read single commits and fixes. A reading of the whole change set found 4 BLOCKER and 7 ISSUE | Round 6 | Fixed in 2fac183fe4 |
| approach | A save read back the record of the draft, and not its settings | A setting that no reader takes was stored, and locked every user out | Round 6, p6-1 and p7-1 | `SerializeDraft` and `changeFileText` read back all they write |
| approach | "Nothing was discarded" was judged by the number of pending changes | A discarded deletion can bring as many settings back | Two reviews of the fixes | The discard says what it took |
| approach | The first run of the round 6 tests was taken as green | With the word `vet`, `./le test unit pkg` runs no test | The main session, before the next run | Run again without it |
| approach | The list of the second review was not kept | Its 5 issues cannot be named one by one, only the fixes | Closure | Stated in `## Implementation Steps` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| The draft is the committed configuration plus the saved changes it lists | Done | `rebuildDraft` in `internal/component/cli/editor_draft_rebuild.go` | |
| No code decides from a name whether an operation was applied | Done | - | No name of the removal lists of Phases 3 and 4 is left in a `.go` file under `internal` |
| Renames are not merged across an operation that needs the name | Done | `internal/component/config/change_file_merge.go` | AC-29 |
| A forced commit takes the settings at the new name of a copy with it | Done | `takeAlong` in `internal/component/cli/editor_take_out.go` | AC-26 |
| A colleague's edit below a deleted entry stays pending | Done | `internal/component/cli/editor_commit_questions.go` | AC-34 |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 to AC-48, AC-50 to AC-54 | Done. Round 6 found AC-5, AC-10, AC-15, AC-20, AC-32 and AC-52 broken in cases that no test had, and 2fac183fe4 fixed them | The table `### Proof per criterion` | That table has no open part for these |
| AC-49 | Done, with a proof gap | The same table | No test reopens in the browser with changes pending over such a line. The commands for a backup and an artifact were compared as text and not run |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Every Go test that the TDD plan and the proof table name | Done | `internal/component/cli`, `internal/component/config`, `internal/component/web`, `cmd/ze/hub` | 116 of the 117 names from before round 6 are in the tree. The 49 tests that round 6 added are in 2fac183fe4 |
| `TestSavedReuseListingFailureRefusesSave` | Changed | - | Replaced, as `## Current Behavior` says: the refusal it proved has no cause any more |
| The eleven `.et` tests | Done | `test/editor/session` | |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/cli`, `internal/component/config`, `internal/component/web`, `test/editor` | Done | The directories of `## Subsystems changed`. `cmd/ze/hub/editor_adapter.go` changed too, on Thomas's answer of 2026-12-29 |

### Audit Summary
- **Total items:** 5 requirements, 44 criteria (AC-54 came with round 6), 117 Go tests named before round 6 and 49 added by it, 11 `.et` tests and the extended `discard-path.et`
- **Done:** all but the one below
- **Partial:** none. AC-49 is done, with the proof gap named above
- **Skipped:** none
- **Changed:** `TestSavedReuseListingFailureRefusesSave`

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Example 1 publishes what was typed | functional | `test/editor/session/draft-replay-set-save-delete-rename.et`: the committed file has `target` with mtu 1310, and a fresh editor finds no `sibling`. Red on the unchanged code (A-1) |
| Example 2 survives repeated saves | functional | `test/editor/session/draft-replay-delete-rename-save-twice.et`. Red on the unchanged code (A-1) |
| Example 3 keeps the new `target` | functional | `test/editor/session/draft-replay-rename-delete-set.et`. Red on the unchanged code (A-1) |
| Nobody's work is undone without a word | functional | `draft-delete-changed-asks.et`, `draft-delete-colleague-edit.et`, `draft-discard-force.et`, `draft-rename-colleague-edit.et`, and `test/web/discard-asks.wb` in the browser |
| An unreadable draft does not lock everybody out | functional | `test/editor/session/draft-unreadable-cleared.et` |
| An audit row names only what the discard dropped | fault scenario | `TestDiscardAllRowOverUnreadableChanges`: green on 2026-12-29, and red when `Editor.Diff` falls back to the screen again. The red row held the colleague's mtu 1450 |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| The fleet label page cannot drop pending label changes while the committed configuration holds a line this build does not know (`candidateView`, called by `DropPending`) | The page belongs to the fleet interface, which ships after the first release. The editor and the web editor discard there | `plan/post-release/features/spec-fleet-ui-0-umbrella.md`, listed under its Owned journal rows (`plan/journal/guard-blocks-its-own-authors-repair.md`) |
| A commit publishes a colleague's pending entry without asking, when only a creation that Ze recorded by itself is left of your changes there: the two cases under `## Known Limitations` | Found by reading at closure, and not run. It needs a failing test first, and a choice between a question and a dropped creation | `plan/release/fixes/spec-commit-asks-about-implied-creation.md`, listed under its Owned journal rows (`plan/journal/guard-added-to-one-half-of-a-pair.md`) |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | tmp/review/config-draft-replay-marker-cc7a4fbb-ffc3-4daf-8c39-b8d437367a0c.md |
| `./le spec review check` | The artifact above is the record of round 6, over the whole change set of 310 files. The record of round 5 covered twelve files. In round 5, the one row added to `plan/post-release/features/spec-fleet-ui-0-umbrella.md` was recorded by its patch, which this command takes no keyword for |
| Rounds | 6: three outside reviews, the first closing agent, the second closing agent over close-1, and the round over the whole change set with the reviews of its fixes, the four reviews of the fix of the copies included. The code was not clean after round 5 |
| Reviewer lenses used | logic and wiring, callers of `Editor.Diff`, locking, secrets, unreadable files, documentation, style. In round 6 the change set by part: rebuild and saves, commits and questions, insert and copy, discard and recovery, browser and hub, the config package, change file and load |

### Findings fixed
Rounds 1 to 4. Those of round 6 are under `### Round 6`.

| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| review-1 | ISSUE | 3 issues of the first outside review | Phase 5 notes | 5dde78e634 |
| review-2 | ISSUE | 5 issues of the second. The reviewer's list was not kept | Phase 5 notes | f084bb3c63 |
| review-3 | ISSUE | 3 issues of the third | Phase 5 notes | f084bb3c63 |
| close-1 | ISSUE | The row of `discard all` named a colleague's change when the review failed | `Editor.Diff` in `internal/component/cli/editor.go` | `unreviewedChanges`, in the commit that carries the fix |

### Run 5 (second closing agent, over close-1)
0 BLOCKER, 0 ISSUE. close-1 is resolved:
- Callers. A commit over an unreadable change file is refused before its row is written, and `discard <path>` is refused too, so neither reaches the new text. The AI panel, the API and the hub print it where they printed the whole screen
- Locking. `PendingReview` has released the lock before `unreviewedChanges` takes it, and nothing is written under it
- Secrets. The values go through `RenderPendingChanges`, which masks them. The error of a file that does not parse gives a line number and none of its text (`newUnreadText`)
- With an unreadable draft as well, the text says that the changes cannot be listed. `discard all` is refused then, so no row holds it

NOTEs, which do not block:
- close-2: `SaveDraft` drops the error of `guard.Release`. A store in one file writes when the lock goes, so a save can report success on a full disk. Older than this spec
- close-3: the commands of `howToCorrect` write `fixed.conf` in the current folder, over a file of that name, and other users can read it under the usual umask. The text says to delete it after
- close-4: `features/configuration.md` said that an editing session refuses `insert`. Corrected in 2fac183fe4. The copy of that text in `docs/features.md` belongs to the insert spec
- close-5: no test reads the row while the change file is readable, a colleague has something saved, and the committed configuration is not readable. `TestDiscardAllOverUnreadableConfiguration` covers that failure with one user only
- close-6: the news fragment said more than `SaveNotice` does about a save, and "the later value" where the rule is the session that started later. Both corrected

### Round 6 (the whole change set, 2026-12-30)
Thomas allowed a sixth round on 2026-12-30: "1 yes". Seven reviewers read the change
set in parts and found 4 BLOCKER and 7 ISSUE. Three reviewers then read the fixes: 5
distinct ISSUEs. One read the second round of fixes: 1 ISSUE. All 17 are fixed in
2fac183fe4. p6-2 is p7-1 again, found by a second reviewer.

A last reader took the three small edits that no reviewer of the fixes had read: the
placing of copies in `rebuildDraft`, the live verify before the lockout check in
`verifyCommitFrom`, and `writeLine` in `writeMetaLeafLineFormat`. No finding in them.
Beside them it found one ISSUE in older code, fixed in 4905d50075: you copy an entry that a
colleague saved and did not commit, twice, and both copies were empty in the draft and on
the screen. The first copy counted as a change of yours to that entry
(`sessionChangesUnder`). `TestCopiesOfOneColleaguesEntryKeepItsContent` was red on the old
file and is green now.

The check of 4905d50075 found the same loss by another way: you copy an entry that is not
committed, after you changed something in it yourself, and the copy lacked what the
colleague had saved there. The fix is dd5e04248f. It was reviewed twice before its last edits.
The reviews found four more ISSUEs, all fixed in that commit:
- The colleague had only inserted list members.
- The entry was one that you had created yourself, and another commit made it too.
- You renamed the source after the copy, in a session that had also created an entry.
- You renamed or copied something inside the source before the copy, in such a session. The
  commit was refused.

In the draft and on the screen a copy now stays a copy, and reads its source, for as long as
another session has something saved in it (`staysCopy`, `filledByOthers`). In a commit it
does so when the configuration holds the source by then (`filledIn`). The tests are in
`editor_copy_contested_test.go`, with three rows added to `TestSessionSetThenCopyKeepsOrder`.
They are green now. A run of all of them over the product files from before the fix, with
4905d50075 in them, was red in:
- `TestCopyOfContestedEntryKeepsItsContent`, all 16 rows that it had then
- `TestCopyOfContestedEntryColleagueLeaves`, the row in which the copier deletes the entry
- `TestCopyOfCreatedEntryReadsTheCommittedOne`, `TestCopyOfEntryWithInsertedMembers`,
  `TestCopyThenRenameBesideCreation` and `TestCopyOfEntryChangedInside`
- two of the three added rows: `create block, copy a to a2, copy a to a3` and
  `create block, copy a to a2, rename a to c`

The others were red in no run, neither there nor over an earlier round of the fix, so they
are guards: `TestCopyThenRenameInside`, `TestCopyOfOwnRenamedEntryStaysClean`,
`TestCopyOfContestedEntryBeforeTheColleague`, the row of
`TestCopyOfContestedEntryColleagueLeaves` in which the colleague discards, and the added row
`delete a, create a, copy a to a2`.

A wider run then found a fault that the fix of the copies had made itself. It is fixed in
dd5e04248f too: you insert a list member in a new entry, delete the container that holds it,
rename the entry and discard it. The creation that Ze had recorded for the container stayed
pending, and a commit published the entry. `sessionChangesUnder` had stopped counting the
creations that Ze records, and counts them again. Two rows of
`TestSavedReuseDiscardRenameOfInsertedMember` were green before the fix of the copies, red
over each round of it, and are green now.

An independent reviewer read that last edit: 0 BLOCKER, 2 ISSUE. Both are fixed in dd5e04248f
as well. Another independent reviewer read these two fixes: 0 BLOCKER, 1 ISSUE. It is in the
draft and the view only, and it is documented and not changed in the code (`## Known
Limitations`, the row about a copy that also shows what you set later). The two fixes:
- You make an entry, delete it or rename it, and save. A colleague makes one of that name, you
  copy it, and they discard it. Your commit published the entry and the copy empty, without a
  question. `sessionChangesUnder` no longer counts what you had in the entry before you deleted
  it or renamed it away, so the commit is refused with "copy source missing".
  `TestCopyOfEntryUnderAFormerName`
- A colleague made the entry by a copy or a rename, and you changed something in it and copied
  it. After a save the copy had only your change in the draft, until the colleague committed.
  `filledByOthers` now counts such a copy or rename. The row "an entry that the colleague copied
  and the copier changed" of `TestCopyOfContestedEntryKeepsItsContent`

Both tests were red on the product files from before these two fixes, and are green now.

Each test in the table was seen red on the product files from before its fix, and is green
now, unless the row says otherwise.

| # | Severity | What an operator met | Fix | Test |
|---|----------|----------------------|-----|------|
| p1-1 | BLOCKER | You save a setting, rename its entry without a save, and discard the setting at the new name. Ze said "Discarded", and the next commit published it | A discard follows the unsaved rename in memory to find what is saved (`savedRule`) | `TestDiscardSettingUnderUnsavedRename`, `TestDiscardUnderUnsavedRenameWriteFails`, `TestDiscardBesideUnsavedDeletion` |
| p3-1 | BLOCKER | You `set` a firewall term and then copy or create another. The screen showed the first one first, and the commit put it last, without a question | The commit gives the entries it makes the order of the screen (`orderMadeEntries`) | `TestSessionSetThenCopyKeepsOrder`, `TestSessionProgramsKeepOrder`, `TestSessionOrderBesideColleague` |
| p6-1 | BLOCKER | One user saved a flag, such as `disable`, and another deleted it and saved. Nobody could read the shared draft any more | A flag is printed without a value (`writeDeleteMetaLines`). No draft and no change file is written that cannot be read back (`SerializeDraft`, `changeFileText`) | `TestDeletedFlagReadsBack`, `TestFlagSetAndDeletedByTwoSessions`, `TestSerializeDraftReadsItsSettingsBack`, `TestUnreadableChangeIsNotStored`, `TestRefusedMemberEditChangesNothing` |
| p7-1 | BLOCKER | You replaced a long private key. Its earlier value was cut at 256 bytes when it was read back, so the file could not be read, or the commit asked about a change nobody had made | A previous value is read back whole (`extractMeta`) | `TestPreviousValueOfAnyLength`, `TestLongPreviousSecretReadsBack` |
| p1-2 | ISSUE | The same as p1-1 for one member of a list. The change stayed in the draft for everybody to see, and no commit applied it | The operation goes from the draft and the change file together (`savedRule`) | `TestDiscardMemberUnderUnsavedRename`, `TestForcedCommitTakesMemberUnderUnsavedRename` |
| p2-1 | ISSUE | A colleague removed an entry in which you had inserted a list member. Your commit brought the entry back without a question (AC-52) | An inserted member is asked about as a setting is (`typedChanges`) | `TestInsertInRemovedEntry` |
| p2-2 | ISSUE | You set one member of a new list and inserted another. No commit passed, forced or not, and a save lost both | The insert records what made the container (`recordImplicitContainer`) | `TestInsertAfterSetInNewList`, `TestInsertBesideSavedMember`, `TestInsertAgainAfterDeleteOfNewMember`, `TestDiscardAfterSetAndInsertInNewList` |
| p3-2 | ISSUE | You saved again with nothing new after a colleague's save. The draft then showed your move undone, and the commit still published it | A saved operation keeps its place in the record, also in a resume (`setHeld`, `joinOperations`) | `TestInsertEntrySavedAgainAfterColleague`, `TestInsertEntryResumedAfterColleague`, `TestDraftLaterOperationOnColleaguesEntry` |
| p5-1 | ISSUE | After a colleague's commit, `commit verify` in the browser called a change valid that `commit now` refused. The lockout check was missing as well | Every `commit verify` judges the text that the commit would publish, the lockout check included (`VerifySession`, `verifyCommitFrom`, `checkVerifyLockout`, `VerifyDelta`) | `TestWebVerifyAnswersWhatCommitNowAnswers`, `TestWebVerifyGivesTheDaemonWhatACommitPublishes`, `TestWebVerifyRefusesALockout`, `TestVerifySessionJudgesWhatTheCommitStages`, `TestCommitVerifyRefusesALockout`, `TestLockoutMapsHaveTheCommitOfAColleague`, `TestAPIVerifyAnswersWhatTheCommitAnswers` |
| p7-2 | ISSUE | `rollback` in a session said "Rolled back" and left the firewall terms in the new order | A rollback and a `load` that replaces give `ordered-by user` lists the order of the version they load (`loadOrder`) | `TestSessionRollbackRestoresListOrder`, `TestSessionRollbackUndoesCommittedInsert`, `TestSessionRollbackRestoresNestedListOrder`, `TestSessionRollbackLargeListBatched`. `TestSessionRollbackLeavesOrderWithoutMeaning` is a guard, green on both |
| p7-3 | ISSUE | A load or a rollback with an entry whose key has several leaves was refused, and the fix did not help | The key is split into its leaves (`loadTree`) | `TestSessionLoadMultiLeafKeyEntry` |
| fix-1 | ISSUE | A copy of a colleague's pending entry changed places with its source in the draft | Copies of pending entries are placed after the entries they came from (`noteCopy`) | `TestCopyOfColleaguesEntryKeepsOrder` |
| fix-2 | ISSUE | `discard <list> <member>` did not find a member that `set` had made | A member has a path of its own, set or inserted | `TestDiscardCommandOfOneMember`, `TestDiscardMemberAsItWasTyped`, `TestConflictFixNamesTheMember`. `TestDiscardCommandOfWholeList` is a guard, green on both |
| fix-3 | ISSUE | A discard that brought as many settings back as it took changes was answered as "nothing discarded" | The discard itself says whether it took something (`ErrNothingDiscarded`), and nobody counts | `TestDiscardCommandThatBringsSettingsBack`, `TestWebDiscardThatBringsSettingsBack` |
| fix-4 | ISSUE | You deleted a member and saved, renamed the entry, and inserted the member again. The next save lost it | The saved delete is looked for behind the unsaved rename (`forgetMemberDelete`) | `TestInsertAgainInMovedList` |
| fix-5 | ISSUE | You deleted a setting beside an inserted member. The member then had no place, and no commit passed | The container is recorded for any insert in a node that only settings made (`recordImplicitContainer`) | `TestInsertOutlivesSettingBesideIt` |
| fix-6 | ISSUE | At the second save, your own new entries beside a copy changed places in the draft | `rebuildDraft` places your entries, those of others and the copies one after the other | A row added to `TestCopyOfColleaguesEntryKeepsOrder`. No kept log shows that row red alone |

NOTEs fixed in the same commit:
- The audit row names a move in a plain list, which the review leaves out: `TestAuditRowNamesMoveInPlainList`, `TestWebAuditRowNamesMoveInPlainList`
- A list member named `first` or `last` is read back as a member: `TestInsertMemberReferenceNamedAsPosition`
- Statements of the pages and comments that were no longer true

The other NOTEs are left as they are. Those of this spec that an operator can meet are
under `## Known Limitations`. `formatChangeEntry` in `model_commands_session.go` has only
its tests as callers, and removing it needs a test judge.

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| The files that the commits of this spec added | yes | 118 names from `git show --diff-filter=A` over its commits, each found on disk with a size on 2026-12-29 |
| The eleven `draft-*.et` files in `test/editor/session` | yes | `ls -la`: 1475 to 3249 bytes |
| `test/web/discard-asks.wb` | yes | `ls -la`: 2463 bytes |
| `website/changes/fragments/config-draft-replay-marker.md` | yes | Read and corrected at closure |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-49, and the discards of AC-12, AC-15, AC-19, AC-35 and AC-44 | The named tests pass with the fix of close-1 | 2026-12-29, step `target`: `./le test unit pkg path ./internal/component/cli/` with the names `TestDiscard`, `TestObsoleteFieldStillDiscards`, `TestSessionRefusesUnknownCommittedLine`, `TestUnreadableChangeFile` and two more: exit 0 |
| AC-19 | The new test sees the defect | Step `cut`, with the old fallback put back by an overlay: exit 1, on the three assertions about the row |
| AC-35, AC-49 in the browser | The discard and unknown-line tests of the web package pass | Step `web`: exit 0 |
| All others | Each named test is in the tree | A comparison of the 117 names with the test functions: one is missing, `TestSavedReuseListingFailureRefusesSave`, which was replaced. The logs of f084bb3c63 show exit 0 for `cli`, `artifact` and `web2` on Linux, but do not name the filter that was used. On the Mac, the run of the commit had one red, `TestDeltaInsertEntryCommits`, which belonged to the insert spec and was removed in b096f2acfc |
| The criteria that round 6 changed: AC-5, AC-7, AC-10, AC-15, AC-17, AC-19, AC-20, AC-26, AC-28, AC-32, AC-52 and AC-54 | The tests that the proof table names for them pass on the fixed code | 2026-12-30, on the Mac, over a frozen copy of the changed files: the editor package in six parts with the race detector, and the new tests of the config, web and hub packages. What was red on the old code is under `### Round 6` |
| The whole editor package | Not green: two tests are red, both of other work | 2026-12-30, on the Mac, in 12 parts by test name, over the code of dd5e04248f but for one guard in `filledByOthers`, which was then split in two without a change of meaning. The copy tests were run again after that: green. The two red tests, `TestRootChangeViewKeepsTheHintOfAFoldedStatement` and `TestChangeViewUnderAPathPlacesTheHint`, were red before close-1. On Linux the package was not run whole: the parts met the limit of 20 minutes of the test program on a busy server, and no test was named as failed. An earlier run also had `TestDeltaInsertEntryCommits` red, which belonged to the API part of the insert spec that Thomas declined, and was removed in b096f2acfc |
| The web, config, `ze config` and hub packages | Not green | 2026-12-30. In web and config, the failing tests have the same names over the old product files (`web-old`, `config-old`). Round 6 had broken one more, `TestDeviceCommitUsesTheLocalOrigin`, and that is fixed. For `ze config` and the hub, the session state records that the failures are there on the old product files too. Again on dd5e04248f: web has 8 red, all of them failures of the old code. `ze config` has 6 red, and the same 6 with the editor files from before that commit: `TestCmdSetValueRefusal`, `TestDumpConfigWithoutBGPBlock`, `TestRepositoryConfigsValidate`, `TestSharedRootHelpIsTheOwners`, `TestSharedRootsKeepDefinitionOrder` and `TestValidateSeesListenerOfEmptyList`. In the hub, the tests with `Web`, `Editor`, `Draft`, `Discard`, `Rescue`, `Verify`, `Lockout` or `Commit` in their name have one red, `TestSessionEditorRefusesUndeclaredClient`. It is red with the editor files from before that commit too, and was red on the old product files before round 6 (`hub-old`) |
| REST, gRPC and gNMI | Green | 2026-12-30, on Linux: `./le test unit pkg` over the three packages, exit 0 |
| Lint | No finding in the packages that round 6 changed | 2026-12-30: 0 issues for the api, cli, cli/contract, config and web packages. 0 issues for the editor package again in the commit gate of dd5e04248f |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `save`, `commit now`, `discard`, `discard force`, `discard saved all`, `resume session all`, `commit now force` in an SSH session | The eleven `draft-*.et` files | The commands that each file types were listed: every one types the command of its row in `## Wiring Test`. The start of the example 1 file, up to its commit, was read. 2026-12-29, on Linux, HEAD plus the four Go files of the fix: `./le test functional editor` executed 268 tests, skipped 0 and answered exit 0. The eleven `draft-*.et` files are among them, each with PASS. Again on 2026-12-30 with the fixes of round 6: 268 of 268. And once more that day over the code of dd5e04248f, but for the guard that was split after it: exit 0 |
| `discard <path>` with nothing of yours there, and after a rename that is not saved | `test/editor/session/discard-path.et`, extended in round 6 | 2026-12-30, on Linux, in the run of 268: PASS |
| Discard in the browser | `test/web/discard-asks.wb`, `TestWebDiscardAsksInModal` | The step `web` ran the Go test. `./le test web -v -p discard-asks` ran the `.wb` file on the Mac after the fix: PASS, 1 of 1, all 53 steps passed. Again on 2026-12-30, on Linux, with the fixes of round 6: PASS |
| `commit` and its forms in the browser terminal | `test/web/cli-commit-grammar.wb` | 2026-12-30, on the Mac: PASS, 1 of 1. On Linux its browser did not start |
| `request config artifact session discard` | `TestArtifactSessionDiscardRefused` | Run after the fix, with `TestLineCorrectionNamesItsStore`: `./le test unit pkg path ./internal/component/config/cli/`, exit 0 |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 to A-13 | confirmed | The Status column of `### Assumptions` names the test or the reading for each. A-7 and A-12 were confirmed with the limits written there. None was broken |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| The rows of a session whose review fails, in `docs/architecture/config/change-file-structural-ops.md` and `docs/guide/audit.md` | `unreviewedChanges`, `cmdDiscardSession` | yes |
| When `save` tells about the next commit, in `docs/guide/config-editor.md` | `SaveNotice`, `refusedNext` | yes |
| The page no longer speaks of a replay cursor | `grep -c "replay cursor"` on the design page answers 0 | yes |
| No comparison page is wrong | The search under `### Documentation Updates` finds nothing | yes |

## Core Insight
A fallback in an audit row has to answer less, never something else. The whole screen
was a fuller answer than the session's own changes, and it was a false one.
