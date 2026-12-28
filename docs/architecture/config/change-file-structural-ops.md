# Change Files: structural operations

Renaming a keyed list entry is a first-class structural operation in a per-user
change file. It is not decomposed into leaf deletes and creates.

<!-- source: internal/component/config/change_file.go -- StructuralOp, change-file parse and serialize -->

A leaf or path activation whose target is created by pending assignments waits
until those assignments are applied. Later activations of the same address
keep their recorded order. The first missing ancestor is checked against the
editor's original committed view with the session's own deletions and moves
applied: an ancestor that exists there is still a stale removal and is refused,
so replay cannot resurrect another operator's
deleted entry. Saved assignments and their metadata remain in the draft; the
per-user change file retains the structural activation program.
<!-- source: internal/component/cli/editor_draft.go -- applyReplayOpsAroundEntries, activationTargetPath, activationTargetWasNew, SaveDraft -->

## The shape

A rename line carries the same metadata prefix as a leaf edit:

```
#user @source %time rename <parent> <list> <old> to <new>
```

`SaveDraft()` applies address-changing operations first, then replays the leaf
edits. Member and activation operations whose target those edits create follow
the edits in recorded order. It then writes a materialized draft. A rename
chain inside one session is coalesced:
`old -> mid -> new` becomes `old -> new`. "When two renames become one", below,
gives the limits.

The same recorded program covers the session editor's other structural verbs.
Each is one line and one pending change. Both `SaveDraft()` and the commit replay
it using the ordering above:

| Line | Recorded by | Pending change |
|------|-------------|----------------|
| `create-entry <entry path>` | creating an entry, or loading a new entry | `set <entry path>` |
| `create-source <path>` | renaming or copying an entry that `set` alone created, or inserting a leaf-list member under a container or entry that does not exist yet | `set <path>` |
| `copy-entry <parent> <list> <source> to <target>` | `copy` | `copy <source path> to <target path>` |
| `deactivate-leaf <parent> <leaf>` | `deactivate` on a leaf | `deactivate <path>` |
| `activate-leaf <parent> <leaf>` | `activate` on a leaf | `activate <path>` |
| `deactivate-path <path>` | `deactivate` on a container or list entry | `deactivate <path>` |
| `activate-path <path>` | `activate` on a container or list entry | `activate <path>` |

A copy and a rename conflict with any change whose path overlaps the source or
the target. A deactivate and an activate of the same node by two sessions
conflict, because the kinds differ even though neither carries a value. A
toggle that finds its node already in the asked state applies as a no-op, so a
replayed draft does not fail.
<!-- source: internal/component/cli/editor_draft.go -- applyStructuralOps, applyToggleOp, pendingChangesConflict -->

An entry that `set` alone created has no creation record, and needs none
while only its leaves are replayed. A rename or a copy is replayed before the
leaves, so recording one first adds a `create-source` line for its source. It
is a creation like `create-entry` to every reader. Its own word says that the
operator never asked for the entry itself, which decides the two cases below.
An inserted leaf-list member is recorded the same way when the container or
entry that holds it does not exist: one `create-source` line for that node, then
the insert. The rest of this paragraph is about a rename or a copy.
The record goes after the last operation that removed the entry and ahead of the
first later one that names it, so an entry deleted and set again is covered. An
entry gets no record when the recorded operations already produce it from the
committed configuration, when this session holds no change under it (another
session's saved entry stays that session's), or when the session opened with it
and another commit removed it since, which stays a stale conflict.

A path discard, or another user's forced commit, can take the leaves and the
last rename of such an entry and leave the `create-source` line, which stands at
the entry's first name. The line is then dropped with the renames, toggles and
deletions below the entry that only served it. It stays while the session holds
a leaf, an explicit creation, an inserted member or a copy of the entry. A
`create-entry` line always stays: the operator created that entry.

The other operations stay when they can act on an entry somebody else holds.
If the configuration holds the entry by then and a rename is left, every line
stays. The shared draft may lack that entry, or hold it for another session, so
the replay needs the `create-source` line, and the commit ignores it. With no
rename left, only the `create-source` line is dropped. If another session saved
the entry, the line is dropped and the toggles stay. A
rename then goes with the line: it moved this session's own entry and left the
other one in place. When the other sessions' change files cannot be listed or
read, the discard is refused.

When another commit adds an entry of that name before this one, the
configuration holds the source. The commit then ignores the `create-source`
line, and the rename or copy takes the committed entry with this session's
leaves over it. A pending change of another session at the source is a live
conflict instead, whichever session commits first.
<!-- source: internal/component/cli/editor_implicit_create.go -- recordImplicitCreation, recordedOpsProduce, creationIndex, dropIdleSources, withoutCommittedSources -->
<!-- source: internal/component/cli/editor_commit_force.go -- discardUserChanges, discardFromChangeFile -->
<!-- source: internal/component/cli/editor_leaflist.go -- writeThroughMemberOp -->

An entry with no leaf values still needs an owner. `create-entry` retains that
intent in the user's change file across draft saves and candidate staging; a
bare tree node alone does not participate in session commit. Replay uses the
same schema-aware entry addressing as the editor, including multi-key entries.
Metadata entry paths and structural-operation parents use `EditTokens`, not
space-joined strings. `MetaTree.SessionEntriesOrdered` expands stored multi-leaf
keys with the schema, while single string keys remain one token. It visits list
entries in the companion tree's recorded order, retaining metadata-only
deletions after the entries the tree holds. Draft and commit replay, copying
pending edits and rebuilding a session view all use this ordered traversal.
Read-only ownership queries can use `MetaTree.SessionEntries` without an order.
Every structural wire record uses the configuration key quote codec in both directions;
rendered pending paths use the same codec. Recorded creation paths canonicalize
default key leaves and key-pair order.
An entry's complete map key is one identity boundary, so a multi-key sibling
cannot be mistaken for an ancestor merely because its text has the same prefix.

The replay plan normalizes renames and copies of entries with a creation record
without changing the recorded intent. Operations up to the last deletion of the
source keep their address, so a deletion recorded for a committed entry never
follows the rename of the entry that replaced it. Creating, copying and then renaming an
entry can therefore be saved repeatedly without recreating a move's source or
losing a copy's source dependency. The complete ordered descendant program,
including deletions and toggles, follows an ancestor rename or copy; replay
does not resurrect a child created and then deleted before the move.
The complete creation program runs at the copy or rename's position in the
operation sequence, after any earlier deletion of its destination. List position
is restored separately after replay, so an empty copied or renamed entry cannot
be erased by a destination deletion that preceded the operator's command. A
source deleted and recreated before a copy contributes only its latest program.
Renames of pre-existing ancestors still need their committed source: an
implicitly materialized parent never hides another session's deletion.
The stale-rename scan follows prior entry-address operations on a copy of the
committed tree. A rename may therefore consume an earlier copy's destination,
while that copy still requires its original source and an unused destination.
A foreign entry at the rename's destination is still refused. A destination the
session itself deleted or renamed away earlier is free, also for an entry the
session created. Explicit creations
are handled by the creation plan; the scan never invents implicit ancestors.
Within a creation program, committed replay collapses an existing entry's
rename chain to its original source and final destination. Stale checks still
require that original source even for an identity chain; replay omits the
effect-free move. An intermediate-name copy reads the original source before
its producing renames and replays its copy-time descendant program at the
destination. Later source changes therefore cannot alter the copy.

Saving and reloading use a different input: the shared draft may already hold
an intermediate or final address. The recorded existing-entry lineage locates
its latest materialization, excluding independently owned addresses, and only
the remaining moves are applied. Metadata follows those same effective moves.
The shared tree is never rewound through a historical source: another session
may have created a new entry there. Already materialized copies retain their
earlier snapshot. A failed listing or read of the ownership records refuses
replay; it never means that an address has no independent owner. This needs no
saved replay cursor or new change-file syntax.
A rename whose entry is gone from the draft, and which a later deletion of the
same program covers, has nothing left to do and is skipped.
<!-- source: internal/component/cli/editor_create_entry.go -- prepareDraftReplay, materializedEntrySource, entryHasIndependentOwner, copyBeforeRenames -->

Stored CLI editors retain the shared materialized draft after a save or a
session-view rebuild, including another owner's saved entries and annotations.
The web factory explicitly constructs an isolated editor instead. Its save
retains the live candidate, and its rebuild starts from committed configuration
with only that session's intent. Both views retain complete ownership metadata
for replay and conflict checks; a view choice never changes what a commit owns.
<!-- source: internal/component/cli/editor.go -- NewEditorWithStorage, NewIsolatedEditorWithStorage -->
<!-- source: internal/component/cli/editor_view.go -- workingViewMetadata, projectSessionTree -->

An editor refuses to open a configuration that does not exist, except one
constructor: `NewIsolatedCreatingEditor` opens an isolated editor with an empty
baseline. No caller outside the package uses it yet. Opening and editing write
only the change file and the draft, whose names come from the configuration's
name alone. The first commit creates the file, its active version and its one
history entry. Changes that leave nothing, such as a leaf set and then deleted,
do not create an empty file: the commit is refused.

Such an editor remembers its baseline: whether the configuration existed when
the operator last took it as the one to commit over. The commit checks this
first, before it saves the draft, and again under the lock it writes with. If
the file was created or removed since, the commit is refused with
`ErrConfigCreated` or `ErrConfigRemoved`, even with force, and the candidate is
kept. A session with nothing pending is not refused: it takes the file as it is,
and its commit applies nothing. A staged commit is checked when it is staged and
not again when it is promoted.

A discard of all changes takes the file as the new baseline, and so does a path
discard that removes the last change. `RefreshCommittedView` does the same: its
caller has the operator accept the file first, and draws the review from the
accepted file after the call. The next commit is then made over that file, with
the usual stale conflicts. The notice of another operator's forced commit takes
the file too, when that commit left the session nothing pending. A path discard
or a notice that leaves a change keeps the baseline.

The check compares only whether the configuration exists. A file that was removed
and created again is not refused by it: only the stale check of each changed leaf
sees the difference.

The baseline is kept with the pending changes, because an idle editor is closed
and a daemon restarts while the changes stay in the store. The change file says
it with at most one line for each session:

| Line of the session | Its pending changes were made over |
|---------------------|------------------------------------|
| none | an existing configuration |
| `#user @source %time new-config` | no configuration |
| `#user @source %time mixed-config` | some over none, some over an existing one |

The line speaks only for a session that has pending changes, in the change file
or in the draft. It is no pending change itself: no count, review, conflict
check or commit reads it as one. It stays when a save moves the changes to the
draft. Accepting the absence of a file with changes pending writes `new-config`.
The line of a session goes when:

- the session commits, or discards its last change;
- the session accepts an existing file, or a notice that left it nothing pending;
- a later session of the account resumes it, and takes the joined baseline;
- another session drops its changes with `discard session`;
- an unreadable change file is removed, by the recovery at `/config/recover` or by
  `discard all`. Every line in the file goes with it.

Two limits follow:

- The removal of an unreadable change file drops the lines, while the draft may
  still hold saved changes: all of them after the recovery, and those of the
  account's other sessions after `discard all`. When such changes are resumed
  later, they read as made over an existing configuration.
- A path discard rebuilds the view over the file as it is now, but the changes
  that are left keep the older baseline. An edit made after that takes the older
  baseline too, although the operator saw the new file.

A resume can join the pending changes of several sessions of one account. The
baseline of the joined changes follows this rule:

- A session with nothing pending takes no part, whatever its line says.
- When all the other sessions have the same baseline, the joined changes have it.
- When two of them differ, the joined changes are `mixed-config`. A session that
  is already `mixed-config` therefore makes any join `mixed-config`.
- With nothing pending in any session, no line is written, and the editor takes
  the file as it is.

Changes that are `mixed-config` match no state of the file. An editor that may
create refuses every commit of them with `ErrConfigMixed`, plain, forced or
staged, whether the configuration exists or not, and keeps the candidate. The
line keeps the refusal over any number of reopens. `RefreshCommittedView` ends
it, and so does the discard of the last change, by the operator or by a forced
commit whose notice was shown.

`ResumeSession` joins every earlier session of the account and origin, and
`ResumeSessionChanges` joins one named session with the current one. Both write
the draft before the change file. When another session has saved changes, and the
line of the current session does not say the joined baseline yet, the resume
writes that line first. A failure between the draft and the change file then
leaves the saved changes with their line. `ResumeSessionChanges` runs in an open
editor, so it also gives that editor the joined baseline before the draft write:
a commit there after such a failure is refused as after a reopen.

An editor that did not ask to create checks no baseline, and its commits work as
they always did. It keeps the lines it finds, and a resume by it joins them by
the same rule. It writes a line of its own in one case: it edits beside resumed
`new-config` changes, over the existing file, so they become `mixed-config`.
<!-- source: internal/component/config/change_file_new_config.go -- SetBaseline, Baseline, parseBaselineLine, writeBaselineLines -->
<!-- source: internal/component/cli/editor_baseline_record.go -- markBaseline, takeBaseline, joinedBaseline, recordJoinedBaseline -->
<!-- source: internal/component/cli/editor_resume.go -- resumeSession -->
<!-- source: internal/component/cli/editor_draft.go -- ResumeSessionChanges -->
<!-- source: internal/component/cli/editor_commit.go -- DiscardSessionPath, DiscardOtherSession -->
<!-- source: internal/component/cli/editor_commit_force.go -- AckDiscardNotice -->
<!-- source: internal/component/cli/editor_change_recovery.go -- CorruptChangeFile.Discard -->
<!-- test: internal/component/cli/editor_baseline_mixed_test.go TestNoticeThatLeavesNothingPendingAcceptsTheFile, TestCommitAfterAFailedResumeInTheSameEditor, TestMixedBaselineIsRefused, TestDiscardEndsTheMixedBaseline, TestSessionWithNothingPendingTakesNoPart, TestResumeSessionChangesJoinsTheBaseline, TestEditorThatDidNotAskKeepsTheBaselineLine, TestFailedResumeKeepsTheBaseline -->

An active pointer that names a missing version is damage, not absence, and still
refuses to open. `Save`, `StageCandidate`, `CommitDelta`, `StageDeltaCandidate`
and a `Rollback` with no session refuse on this editor, because they do not make
the check.
<!-- source: internal/component/cli/editor_absent.go -- NewIsolatedCreatingEditor, readCommittedForCommit, refuseEmptyCreation, acceptCommittedView -->
<!-- test: internal/component/cli/editor_absent_test.go TestEditorOpensAbsentFile, TestEditorRefusesConfigCreatedMeanwhile, TestEditorRefusesConfigRemovedMeanwhile, TestCreatingEditorNeedsASessionToWrite -->
<!-- test: internal/component/cli/editor_baseline_record_test.go TestReopenedEditorRefusesConfigCreatedMeanwhile, TestReopenedEditorRefusesConfigRemovedMeanwhile, TestReopenedEditorCommitsOverUnchangedBaseline, TestRebuildsThatAcceptNothing -->

Browser recovery first rebinds the account's eligible web metadata and
operations, preserving every other owner. It privately runs the same shared
materialized replay to resolve saved addresses and list positions, then builds
the visible candidate from committed configuration with only the resumed
session's entries and operations. Rebinding does not consume the program.
Saving keeps this isolated candidate while writing the shared draft, and
candidate serialization excludes other sessions' contested metadata values.
<!-- source: internal/component/cli/editor_resume.go -- resumeSession, workingSessionMetadata -->
<!-- source: internal/component/cli/editor_draft.go -- SaveDraft -->

After draft or committed replay, copied and renamed destinations owned by the creation
program take their positions from the candidate tree. Later renames rebase those
destinations before positioning. The adjustment changes list order only: it
neither copies payloads nor transfers metadata, and unrelated entries retain
their relative order. This also preserves another user's entry at a historical
source instead of moving that entry to repair the current session's ordering.
<!-- source: internal/component/cli/editor_create_entry.go -- positionCreatedEntries -->
<!-- source: internal/component/config/tree.go -- RepositionListEntries -->

Saving a previously materialized creation under a new name also prunes its
superseded source. Only the creator's saved leaf metadata moves with that
creation; another session's independently acquired source ownership stays put.
Creation programs retain their ordered rename records rather than coalescing
away intermediate names. Repeated save–rename–save cycles therefore retain
the history needed to move the creator's saved leaves and remove every
superseded materialization.

Creation conflicts with deletion of the entry or an ancestor, but not with an
independent child leaf edit. Discard compares the old and remaining creation
programs' materialized entries, including copy and rename destinations,
superseded sources, and implicitly created list-entry ancestors. Historical
materializations remain eligible for pruning even when a later unsaved delete
has removed their live creation intent; discard cannot resurrect a saved entry.
It prunes otherwise unowned draft entries before consuming change-file ownership, so
failed pruning can be retried. A failed listing of the change files refuses the
save or discard; it never means that nobody else owns an entry. Committed entries and entries still owned by
other pending edits survive. Per-user ownership replacement uses the
config-scoped user identity, since storage listings and callers may spell the
same file as a storage key or an absolute path. Staging a candidate does not
consume creation or publish it before reload acceptance.
Unknown or malformed ownership paths fail resolution explicitly; they never
mean non-overlap. Conflict checks and draft pruning propagate that failure
before commit or ownership consumption. One case is exempt: a deletion in the
remaining program that the schema cannot address (an earlier build recorded
`delete-container <leaf> <value>`) removes no node, so it ends no creation.
Discard keeps the creation in the remaining footprint and logs the record,
which can only spare a materialization from pruning, so a stale record from
another session of the account cannot block discarding this one.
<!-- source: internal/component/cli/editor_create_entry.go -- creationFootprint -->

A session delete never records a path the schema cannot resolve, and never
writes its op before finding the parent it removes from: a refused delete
leaves the change file unchanged. During replay, a deletion whose parent the
tree does not hold has nothing left to remove and applies as a no-op. A
session that creates an entry's parent, deletes the entry and keeps the
parent therefore commits, because the deletion replays before the
assignments that rebuild that parent. Strict replay still refuses a deletion
whose parent the schema cannot address.
<!-- source: internal/component/cli/editor_commands.go -- refuseUnresolvableDelete, writeThroughDeleteNamed, writeThroughDeleteListEntry -->
<!-- source: internal/component/cli/editor_draft.go -- applyStructuralOps, deletionParentAbsent --> A resolved `EditPath` keeps canonical
tokens and only the multi-token entry boundaries needed by comparisons, not
a duplicate identity-token array. Rebase resolves each operand once.
<!-- source: internal/component/cli/editor_create_entry.go -- planCreations, structuralOpConflicts, rebaseCreatedMetadata, creationFootprint, pruneCreationMaterializations -->
<!-- source: internal/component/config/edit_path.go -- EditTokens, CanonicalEditPath, EditPathHasPrefix, ResolveEditPath, RebaseEditPath, RebaseEditTokens, FormatEditPath, ParseEditPath -->
<!-- source: internal/component/config/meta.go -- SessionEntries, SessionEntriesOrdered -->
<!-- source: internal/component/cli/editor_draft.go -- writeThroughCreate, applyStructuralOpsAroundEntries, applyStructuralOpsToMeta -->

Because the ops run before the leaf edits, a copy reads the committed source,
not the session's edited one. A copy therefore also writes this session's source
leaf edits, sets and deletes, under the target key, as a rename moves them to
the new key. The snapshot includes edits already saved to the draft, not just
those remaining in the change file, and never duplicates another session's
ownership. It also records the ordered member-operation program at the copy's
address, independently of subsequent source rebasing or member deletion.
A copied edit carries no previous value: the committed config holds
nothing at the target, so keeping the source's previous value would read as
stale at commit. When the session deleted or renamed away the target first, the
committed config still holds it, and the copied edit records that value.
<!-- source: internal/component/cli/editor_draft.go -- writeThroughCopy, copyPendingListEntry -->
<!-- source: internal/component/cli/editor_leaflist.go -- copySessionMemberOps -->

A leaf delete line creates no tree node, and the serializer reaches metadata
only through the tree. Parsing a change file therefore creates the empty
containers and list entries that lead to each metadata entry, so the next
write-through keeps a pending delete rather than dropping it.
<!-- source: internal/component/config/change_file.go -- ParseChangeFile, materializeMetaPaths -->

**Structural directives exist in change files only.** The settings of a draft and a
committed config never contain one. A draft names the saved operations in its
record, as comment lines (see "The record of a saved draft").

A user's change file can hold intent from several editing sessions. Saving one
session moves only its leaf entries into the draft and retains its structural
ops for commit. Other sessions' entries and ops remain owned by those sessions.

A leaf entry at or under a path that the session deleted is written to the draft
and also stays in the change file until publication. The delete is replayed at
every save, and each commit begins with a save, so the second replay runs on a
draft that already holds what the session set after the delete. Replayed alone,
it would remove those leaves. This holds for the deletion of a list entry, a
container and a whole list, at the recorded path and at the path a later rename
gave it. A later rename of an entry made after the deletion does not move the
deletion. A rename can also bring assignments under a deletion after a save
consumed them at the old name. The next save writes them back to the change
file, whole leaf by whole leaf. The inventory and the review identify a change by session, kind, path
and member, so a leaf held in both files is one change. Publication and discard
remove both copies.
When a replayed delete removes a node that its session set again, the saved
leaves of other sessions below that node are replayed too, with their owners.
They stay pending and stay out of the deleting session's commit. A delete with
nothing set after it still removes them from the draft.
A delete of an entry, a container or a list takes the session's own assignments
and earlier member operations below the node with it. A later rename or copy of
an entry above the node, or of one made there again, does not carry them, and
discarding the delete does not bring them back. A rename onto a name the session deleted puts the member
operations it carries behind that deletion, so they belong to the renamed entry
and follow the next rename or copy too. API sessions share this rule.
<!-- source: internal/component/cli/editor_leaflist.go -- rebaseSessionMemberOps -->
<!-- source: internal/component/cli/editor_saved_delete.go -- assignmentsUnderDelete, retainUnderDelete, dropDeletedAssignments, dropDeletedMemberOps, entryStart, otherOwnersUnderDelete -->
<!-- source: internal/component/cli/editor_session_cleanup.go -- consumeChangeEntriesOf -->

Accepted publication consumes only the committing session, on both the direct
and staged-candidate paths. A failed cleanup is reported beside the commit that
applied; it does not turn that publication into a refusal.
Explicit discard also removes matching saved leaf metadata. Each affected leaf
is restored from committed configuration, then its surviving saved owners are
replayed in their stored order, so discarded values cannot remain unowned in the
shared materialization or override another owner's saved value. Discarding a
saved delete puts the whole committed node back in the draft, children nobody
assigned included, and then replays the owners left below it. A delete below an
entry the session renamed is the exception: discarding it drops the operation,
so the commit keeps the content, but the saved draft does not show it again.
Discarding a saved copy of a committed entry removes the new name. Discarding a
saved rename of one removes the new name, puts the entry back under its
committed one, the first name of a merged rename chain, and replays the owners
left below both. The saved draft
is written before the change-file records are consumed. Both full and path
discard select the current session; another origin under the same account keeps
its ownership.
A failed saved cleanup preserves its cause in a typed operator error, tells the
operator to keep pending files and retry after repairing the reported problem,
and names `run show doctor` as the next check in either configuration editor.
<!-- source: internal/component/cli/editor_discard_saved.go -- discardSavedSessionPath, discardSavedFailure -->
<!-- source: internal/component/cli/editor_saved_delete.go -- restoreDeletedNodes, restoreMovedEntries -->
The cleanup warning keeps the cause and tells the operator to keep the session
files, review retained changes with `show | changes all`, and repair the reported
failure. Repeating the commit or discarding shared files is not a recovery step:
the commit already applied, and another session can still own those files.
<!-- source: internal/component/cli/editor_session_cleanup.go -- consumeSessionChangeEntries, cleanupSessionFiles -->

A per-user change file holds an unvalidated candidate. API edits may store a
leaf value or leaf-list member that commit will refuse. The editor restores
those values without judging their leaf constraints, so the operator can
replace them after a refused commit or a reconnect. Reading pending changes
uses the same decoder. Paths, list keys, token counts, secret encodings and
structural directive syntax still have to parse; an error keeps the file and
refuses the operation. The normal set and change-file parsers remain strict.
Saving and committing still run the candidate's validation before publishing it.
<!-- source: internal/component/config/change_file.go -- ParseCandidateChangeFile, ParseChangeFile -->
<!-- source: internal/component/cli/editor_draft.go -- readChangeFile, SaveDraft -->
<!-- source: internal/component/cli/editor.go -- readChangeFileContent -->

A whole assignment to a plain leaf-list uses the annotated command
`replace-members <path> [ members ]`. It requires session-source metadata and
targets a plain leaf-list. Its one metadata entry retains whole-list ownership,
including the sequence and quoted member boundaries, through change-file and
saved-draft replay. Ordinary `set <path> [ members ]` stays additive and records
one owner entry per member. The unannotated configuration parser does not accept
`replace-members`; committed annotations and ordinary singleton output retain
their existing `set` spelling.
<!-- source: internal/component/config/setparser_meta.go -- parseLineWithMeta, walkAndSetWithMeta -->
<!-- source: internal/component/config/serialize_set.go -- writeValueOrArrayAssignments, serializeSetMetaChild -->

Whole-leaf inactivity stays separate from member-operation ownership. Annotated
session assignments and per-member operations keep an `inactive <path>` marker
alongside their existing commands. Ordinary plain leaf-list set output uses
`nop <path> [ members ]`, followed by member `nop` lines only for independently
inactive members. Saving and reloading either form preserves the whole-leaf
flag, member flags and ordered repeats; activating the leaf leaves independent
member deactivations in place.
<!-- source: internal/component/config/serialize_set.go -- emitValueOrArrayNop, emitMetaValueOrArrayNop, serializeSetMetaChild -->
<!-- source: internal/component/config/setparser.go -- wholeLeafListNop, markNopInactive -->

The shared token codec records quoting for candidate reads. A bracket inside
a quoted member remains data, including when that member fails its leaf
constraints. A bare delimiter run that the strict parser refuses keeps that
refusal; deferring the member constraints cannot turn broken brackets into
editable values. The accepted older joined-member spelling keeps its existing
interpretation.
<!-- source: internal/component/config/list_key.go -- splitQuotedTokensMarked -->
<!-- source: internal/component/config/setparser_candidate.go -- candidateMembers -->
<!-- source: internal/component/config/setparser_meta.go -- parseLineWithMeta, walkAndSetWithMeta -->

## When two renames become one

`CoalesceRenameOps` joins `rename a to b` and `rename b to c` of one session into
`rename a to c`, at the place of the first. It leaves them as two when:

- one of them is saved. The caller passes the operations that the draft holds,
  and an operation is saved when its line is among them. Equal lines are counted,
  so a repeat of a saved line is a new operation. An API session passes none.
  When the draft cannot be read, a rename joins nothing;
- an operation between them names `b` or `c`, something inside one of them, or
  something that holds one. In `rename a to b`, `delete c`, `rename b to c`, the
  joined rename would run before the deletion that frees `c`. A swap of two names
  through a temporary one stays three renames for the same reason. An operation
  on a member of a leaf-list by the same session does not count, because the
  caller rewrites its address to the new name;
- the change file holds a creation record.

A key of several leaves is compared by its first value. Two such entries that
differ only in a later value count as one, which leaves two renames where one
would do.
<!-- source: internal/component/config/change_file_merge.go -- CoalesceRenameOps, joinRename, namesEntryOf, pathsMeet -->
<!-- test: internal/component/config/change_base_test.go TestRenameMergeLimits -->

## What a change was typed against

The `^` field of a line holds the previous value of a setting. A change with no
previous value can hold one of two marks there instead:

| Mark | The change was typed |
|------|----------------------|
| `^sha256:<64 lowercase hex>` | against the committed text with this SHA-256 |
| `^pending:<list>` | in an entry that only another session's pending change made |

`<list>` is the name of the innermost list and the names around it, joined by a
slash and without a key, so a rename of the entry leaves it right:

```
#user @source %time ^sha256:e3b0c442...b855 delete-entry interface dummy a
#user @source %time ^pending:interface/dummy set interface dummy a mtu 1500
```

| Line | Takes |
|------|-------|
| `delete-entry`, `delete-container`, `delete-list` | the digest |
| `create-entry`, `create-source`, `insert-member` | either mark |
| `set`, `nop`, `delete`, `replace-members` | either mark |
| every other line | none |

A line with no mark says that nothing is recorded, and is always accepted. The
reader refuses a digest of another form, a `^pending:` whose list the path of the
line does not enter, a mark on a line that takes none, a mark beside a previous
value, and a mark on a line with no user or no source. The refusal names the
line, and repeats nothing of it, because it can hold a secret. A previous value
that starts with `sha256:` or `pending:` is written in quotes, and a quoted `^`
field is always a previous value.
<!-- source: internal/component/config/change_base.go -- TextDigest, ChangeBase, refuseMisplacedBase, refuseSettingBase, takesBase, entryLists -->
<!-- source: internal/component/config/setparser_meta.go -- extractMeta -->
<!-- source: internal/component/config/serialize_set.go -- writeMetaPrefix -->
<!-- test: internal/component/config/change_base_test.go TestChangeFileDeletionDigest, TestSettingLineBase, TestPreviousValueThatLooksLikeABase -->

An editing session records the mark when the operator types the change. The
digest is that of the committed text its view was built from, not of the text on
disk at that moment. A deletion of an entry, a container or a list always has the
digest. For any other change with no previous value, `changeBase` judges the list
entries around it, from the innermost out:

1. The text behind the view holds the entry, at its name before this session's
   renames: the digest.
2. The view shows the entry, that text lacks it, and nothing this session recorded
   makes it: `^pending:` with the list of the entry.
3. Otherwise the session makes the entry itself, by a `set`, a `create`, a copy or
   a rename of an entry it made. The entry around it is judged next.

A change with no entry left to judge has no mark. The web editor shows no other
session's changes, so it never records `^pending:`.

A save, a resume and a rename keep the mark, and so does typing again over a
pending setting. A copy does not take the marks of its source: a copied change is
judged at the new address, where the copy made the entry, so only an entry around
the copy can give it a mark. An API session records none. No commit reads a mark
yet.
<!-- source: internal/component/cli/editor_change_base.go -- changeBase, settingBase, deletionBase, sessionMakes, shownEntries -->
<!-- source: internal/component/cli/editor_draft.go -- copyPendingListEntry, ResumeSessionChanges -->
<!-- test: internal/component/cli/editor_change_base_test.go TestDeletionDigestEveryRecorder, TestChangeBaseColleagueEntry, TestChangeBaseOwnEntry, TestChangeBaseLasts -->

## The record of a saved draft

`ParseDraft` and `SerializeDraft` read and write a draft that opens with a record
of itself. Each line of the record starts with `# `, so a reader that does not
know it skips it as a comment.

The editor reads the draft through `readSavedDraft` alone and writes it through
`writeSavedDraft` alone, so the settings and the record are always one write:

- A save makes the held operations of its session those of its change file.
- A commit and a discard of everything take out the operations and the baseline
  line of their session. A discard of a path, and a forced commit, take out the
  operations that leave the change file.
- A resume gives them to the new session.
- A commit, and a forced commit that overrides a saved change, remove a draft in
  which nobody has a setting or an operation left, and which holds no
  `# ze-publishing` and no `# ze-overridden` line. A discard writes such a draft
  and leaves it in place until the next commit.

The editor does not write the last three kinds of line yet, and no commit reads
the record.

A draft that cannot be read is never taken for one with nothing saved. The
session opens on the committed configuration and says so, and edits are recorded.
A save, a commit, a resume and a discard are refused. The refusal names the draft
and, when a line is broken, that line. It ends with the one command that removes
the draft from the store of this editor: the daemon's, an artifact or a backup.
<!-- source: internal/component/cli/editor_saved_draft.go -- readSavedDraft, writeSavedDraft, idle, setHeld, dropRecordOf, giveRecordTo, unreadableDraft, SetDraftClearCommand, DraftNotice -->
<!-- source: internal/component/config/draft_record.go -- KeepHeld -->
<!-- test: internal/component/cli/editor_saved_draft_test.go TestDraftMarkerEveryWriterKeepsRecord, TestDraftMarkerRenameBetweenSavesStaysTwo, TestDraftMarkerCommitKeepsOperationsOfColleague, TestUnreadableDraftRefusedNotIgnored, TestDraftRecordInvisibleToReaders, TestDeltaSessionWritesNoFile -->
<!-- test: internal/component/config/artifact/session_unreadable_draft_test.go TestArtifactSessionUnreadableDraftNamesItsCommand -->
<!-- test: internal/component/config/cli/saved_draft_record_test.go TestEditBackupUnreadableDraftNamesItsCommand, TestValidatePendingDraftWithRecord -->

| Line | Says |
|------|------|
| `# ze-draft` | the first line of the draft. With no line below it, nothing is saved |
| `# ze-held <line>` | a saved operation, or the `new-config` or `mixed-config` line of a session with saved changes, as the change file holds it |
| `# ze-publishing <session> <replaced> <published>` | a commit of the session was about to replace one stored text by another. Each is named by its digest. `none` in place of the first: there was no configuration. `unknown` in place of the second: the note names no text any more, because a resume put other changes beside those of the commit |
| `# ze-overridden <session> <line>` | the commit of the session takes this change from its owner. `done` in place of the session: that commit is known to have happened |
| `# ze-joined <session> <path>` | a resume gave the setting at this path to a session that also deletes or renames the entry around it |

`<session>` is `user@source%time`. For example:

```
# ze-draft
# ze-publishing thomas@ssh%2026-12-27T10:00:00Z none sha256:e3b0c442...b855
# ze-held #thomas @ssh %2026-12-27T10:00:00Z rename interface dummy a to b
# ze-overridden done #marie @local %2026-12-27T11:00:00Z delete-entry interface dummy c
# ze-joined thomas@ssh%2026-12-27T10:00:00Z interface dummy d mtu
```

The reader is strict, because a line it passed over would read as nothing saved:

- A text with another first line answers `ErrDraftNoHeader`, which no caller can
  take for a draft with nothing saved.
- Any other `#` line is refused, a comment included, and so is a record line
  below the first setting.
- A line must be the one the writer prints for what was read.
- There is one note at most, one baseline line for each session, and one
  `# ze-joined` line for each setting. Saved operations can repeat.

A refusal names the number of the line. The writer reads its own record back, and
answers an error rather than a draft that could not be read.
<!-- source: internal/component/config/draft_record.go -- DraftRecord, PublishingNote, OverriddenChange, JoinedSetting, ParseDraft, SerializeDraft, ErrDraftNoHeader -->
<!-- test: internal/component/config/draft_record_test.go TestDraftRecordRoundTrip, TestPublishingNoteForms, TestSerializeDraftRefusesWhatCannotBeRead, TestDraftRecordKeepHeld, TestDraftRecordInvisibleToReaders -->

## Why not decompose into leaf edits

- A mass of synthetic set and delete entries hides what the operator meant.
- A rename counts as exactly one pending change in the diff and count UI.
- Conflict detection can compare a rename against an overlapping leaf edit,
  which a decomposed form cannot express.

## Constraints

Default session comparison and graphical browser review use one path-qualified
renderer over typed pending records. Review reads current committed values under
the same storage guard as the session's durable intent and projects removed
values onto presentation copies. It never rewrites the metadata's original
`Previous` value or rebuilds the candidate. Rename ancestry uses the same
`committedPathOf` resolver as conflict checks. Deleting and recreating a plain
(non-user-ordered) list entry with semantically identical content produces no
diff in review while keeping the pending records intact so commit preserves the
recorded list order; user-ordered lists remain visible. Likewise, an activation
toggle (`deactivate` or `activate` on a path, leaf, or leaf-list member) whose
target's effective inactive state in the candidate equals committed, or was
reversed by a later toggle, is elided in review while keeping the recorded
structural ops intact in the change file. Explicit source, target
and format comparisons retain their parsed-tree representation.
The session count uses the same logical record collector as review, including
saved metadata and unsaved structural intent. It reads that user's known
change file directly instead of needing a census of other users' files.
<!-- source: internal/component/cli/editor_pending_diff.go -- PendingReview, pendingReviewChanges, RenderPendingChanges -->
<!-- source: internal/component/cli/editor.go -- pendingChanges, pendingSessionChanges -->
<!-- source: internal/component/cli/model_load.go -- cmdShowPipe, ShowPipeOpts -->

`PendingChange` has separate `config` and `contract` representations. Boundary
conversion preserves the owner, kind, paths, member and values. The `config`
representation also carries the session identifier used for internal selection
and deduplication. The read-only discard snapshot returns contract records;
regular editor adapters convert the configuration records.
<!-- source: internal/component/config/change_file.go -- PendingChange -->
<!-- source: internal/component/cli/contract/contract.go -- PendingChange -->
<!-- source: internal/component/cli/editor_pending_snapshot.go -- PendingDiscardChanges -->
<!-- source: cmd/ze/hub/editor_adapter.go -- PendingChanges -->

**`MetaTree.RenameListEntry` and `MetaTree.CopyListEntry` exist for subtree
rebase during a rename and a copy.** Neither is a general-purpose meta
manipulation entry point.
