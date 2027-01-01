# Change Files: structural operations

Renaming a keyed list entry is a first-class structural operation in a per-user
change file. It is not decomposed into leaf deletes and creates.

<!-- source: internal/component/config/change_file.go -- StructuralOp, change-file parse and serialize -->

A leaf or path activation whose target is created by pending assignments waits
until those assignments are applied. Later activations of the same address
keep their recorded order. A commit looks for the first missing ancestor in the
texts that the session worked over, each with the session's own deletions and
moves applied:

- the committed text behind the view;
- for each setting of the session under that ancestor, what it was typed over: the
  text that its digest names ("What a change was typed against", below), or the
  place of its previous value.

An ancestor that one of them holds was removed by somebody else, and the commit is
refused, so it cannot bring back an entry that another operator deleted. The text
behind the view alone does not tell this: a refresh can have replaced the one that
still held the entry. The text of a digest is the committed one, or one that the
history still stores. When neither has it, nobody can tell whether the ancestor
was there, and the commit is refused as well. Both refusals are the question about a
change that does not fit, with `discard <path>` of the activation as the fix. The
changes of an API session carry no digest, so its commit looks in the text behind
the view alone.

A save does not judge this. It leaves an activation with no
target out of the draft and keeps its line, so the commit can judge it.
<!-- source: internal/component/cli/editor_draft.go -- applyStructuralOpsAroundEntries, activationTargetPath, activationTargetWasNew, SaveDraft -->
<!-- source: internal/component/cli/editor_activation_baseline.go -- activationBaselines, targetIsNew, typedOver, storedText, textGone -->
<!-- source: internal/component/config/storage/history.go -- ReadStoredTextLocked -->
<!-- test: internal/component/cli/editor_activation_refreshed_view_test.go TestActivationRefusedAfterViewRefresh, TestActivationForcedAfterViewRefresh, TestActivationCommitsAfterViewRefresh, TestActivationWithoutItsTextIsRefused -->

## The shape

A rename line carries the same metadata prefix as a leaf edit:

```
#user @source %time rename <parent> <list> <old> to <new>
```

A commit applies its session's address-changing operations to the committed
configuration first, then the leaf edits. Member and activation operations whose
target those edits create follow the edits in recorded order. A rename
chain inside one session is coalesced:
`old -> mid -> new` becomes `old -> new`. "When two renames become one", below,
gives the limits.

`SaveDraft()` adds the changes of its session to the saved ones, and then builds
the draft from the committed configuration and everything that is saved:

1. The saved operations of every session, planned for each session on its own. The
   session whose last operation stands last in the record goes last, because it can
   act on what the others made. An operation whose target is not there yet waits.
2. The saved leaves of every session. The value saved last to a leaf wins.
   A screen adds what its account has not saved, in the order of the change file,
   so a list entry added before a reconnection keeps its place after it.
3. The operations that waited: a copy, a member operation or an activation, and
   what depends on them. The leaves at and under a place that such an operation
   changed are applied again after it. A copy also waits when its source is there but
   not complete: the source is not committed, and another session saved something in it.
   Every later operation on that source then waits behind the copy.

No operation meets a tree that has it already, so a save never judges whether one
was applied, and saving again gives the same draft. That holds with several sessions
too: an operation that is saved keeps its place in the record, and only a new one goes
behind what the others saved. An operation that does not
fit is left out of the draft and logged. Its line stays, so the next save tries
it again and the commit of its session judges it. A leaf with no place in the
tree refuses the save, because it would be lost.
<!-- source: internal/component/cli/editor_saved_draft.go -- setHeld -->
<!-- source: internal/component/cli/editor_draft_rebuild.go -- plannedOperations -->
<!-- test: internal/component/cli/editor_insert_entry_test.go TestInsertEntrySavedAgainAfterColleague, TestDraftLaterOperationOnColleaguesEntry -->

The changes of one leaf-list, whole lists and single members, are printed in the
order they were saved, after the committed line, and are applied in that order. A
save puts a whole list last, so a member that was deleted before it is there when
the list names it.
<!-- source: internal/component/config/serialize_set.go -- writeStoredLeafListLines, writeLeafListChangeLine -->
<!-- source: internal/component/cli/editor_draft_rebuild.go -- saveLeaf, wholeReplaces -->
<!-- test: internal/component/config/leaflist_stored_order_test.go TestLeafListPrintsStoredOrder, TestLeafListCommittedLineComesFirst -->
<!-- test: internal/component/cli/editor_member_resave_test.go TestSavedMemberDeleteThenWholeList, TestWholeListAfterSavedListAndDelete, TestColleagueMemberDeleteThenWholeList -->

An operation acts on the saved leaves once, at the save that adds it: a rename
moves those of its own session, and a deletion takes them. What another session
saved stays where that session typed it.
<!-- source: internal/component/cli/editor_draft_rebuild.go -- rebuildDraft, saveOperations, saveLeaf -->
<!-- test: internal/component/cli/editor_draft_rebuild_test.go TestDraftRebuildTwoUsers, TestDraftMarkerEveryKindSavedRepeatedly, TestDraftRebuildEveryNodeKind, TestDraftRebuildSkipsWhatDoesNotFit, TestContestedLeafLastSaved -->

The same recorded program covers the session editor's other structural verbs.
Each is one line and one pending change:

| Line | Recorded by | Pending change |
|------|-------------|----------------|
| `create-entry <entry path>` | creating an entry, or loading a new entry | `set <entry path>` |
| `create-source <path>` | renaming or copying an entry that `set` alone created, or inserting a leaf-list member under a container or entry that does not exist yet | `set <path>` |
| `copy-entry <parent> <list> <source> to <target>` | `copy` | `copy <source path> to <target path>` |
| `insert-entry <parent> <list> <entry> before\|after <reference>` | `insert` of a list entry beside another | `insert <entry path> before\|after <reference>` |
| `deactivate-leaf <parent> <leaf>` | `deactivate` on a leaf | `deactivate <path>` |
| `activate-leaf <parent> <leaf>` | `activate` on a leaf | `activate <path>` |
| `deactivate-path <path>` | `deactivate` on a container or list entry | `deactivate <path>` |
| `activate-path <path>` | `activate` on a container or list entry | `activate <path>` |

A copy and a rename conflict with any change whose path overlaps the source or
the target. The move of a list entry is the exception, because a place is in no copy:

- A copy of the moved entry itself does not conflict with the move, and neither does a
  rename or a copy inside it. A copy or a rename of what is around its list does.
- A move under the new name that a colleague's copy or rename gives waits for that
  colleague, so neither commit has a LIVE question about it.
- Two sessions that moved one entry conflict only when their last moves of it differ.
- An activation or a deactivation of the moved entry does not conflict with the move.

A deletion of an entry, a list or a container conflicts with every
change inside it, whichever of the two sessions deletes. A session that deleted an
entry and set it again publishes that entry, so its commit asks nothing about a
colleague's other change in it, which stays pending for the colleague. In a deleted
list this holds for each entry that was set again, and for no other. Only what was
typed after the last deletion counts: an operation from before it stays recorded, and
does not bring the entry back. A deactivate and an
activate of the same node by two sessions conflict, because the kinds differ even
though neither carries a value. A
toggle that finds its node already in the asked state applies as a no-op, because
another session can have asked for the same state.
<!-- source: internal/component/cli/editor_draft.go -- applyStructuralOps, applyToggleOp, pendingChangesConflict, belowDeletion -->
<!-- source: internal/component/cli/editor_draft.go -- insertMeetsEntryMove -->
<!-- source: internal/component/cli/editor_commit_questions.go -- withoutSameMove, moveWaits -->
<!-- test: internal/component/cli/editor_insert_entry_question_test.go TestInsertEntryKeepsColleagueChange, TestInsertEntryOfColleaguesNewName, TestInsertEntryMeetsRenameOrCopy -->
<!-- source: internal/component/cli/editor_set_again.go -- setAgain, deletedAround -->
<!-- test: internal/component/cli/editor_commit_questions_test.go TestQuestionAfterChangeThenDelete, TestQuestionAfterDeleteSetAgain -->

An entry that `set` alone created has no creation record, and needs none
while only its leaves are replayed. A rename or a copy is replayed before the
leaves, so recording one first adds a `create-source` line for its source. It
is a creation like `create-entry` to every reader. Its own word says that the
operator never asked for the entry itself, which decides the two cases below.
An inserted leaf-list member is recorded the same way when the container or
entry that holds it does not exist: one `create-source` line for that node, then
the insert. An insert also records each member that the session set in the list before
it as an insert, because a commit runs the operations before the settings. The setting
of a member that is not saved goes then. A saved one stays in the draft and adds
nothing, because the member is there already. So the insert can take the last setting
that made the node, and a later delete or discard can take any other. A node that only
settings of the session made therefore gets the same line at the first insert. When the
session had saved the deletion of a member that the configuration does not hold, an
insert of that member comes with a setting of it, which takes the place of the deletion
at the next save.
The rest of this paragraph is about a rename or a copy.
The record goes after the last operation that removed the entry and ahead of the
first later one that names it, so an entry deleted and set again is covered. An
entry gets no record when the recorded operations already produce it from the
committed configuration, when this session put nothing in it (another
session's saved entry stays that session's, also when this session copies, moves,
activates or deactivates it, or had an entry of that name before and deleted or renamed
it), or when the session opened with it
and another commit removed it since, which stays a stale conflict. A recorded copy
produces its entry also when only a colleague has the source.

The record does not say that this session alone fills the entry. A colleague can have
saved something there too, whichever of the two made it. A copy of an entry that this
session created, with a `create-entry` or a `create-source` line, is replayed as a second
creation, with what this session changed before the copy. That would lose what somebody
else put in the entry. So the copy is replayed as a copy, and reads its source, when:

- in the draft and the view, another session has a setting or an inserted member in the
  source, or made the source, an entry around it or one in it by a copy or a rename. The
  copy then runs behind the settings and the member operations of the others,
  and has the content that it gets when the colleague commits first;
- in those and in a commit, the configuration holds the source, because another commit made
  that entry too. The copy then holds what that commit put there, without a question, after
  a `create-entry` as after a `create-source`. An entry that this session deleted and
  created again is not that one, and its copy holds nothing of it.

A commit before that of the colleague asks, and a forced one publishes the entry and the
copy with this session's changes alone. A leaf that both of you set in the source has your
value in your copy, in the draft and in the commit, also when the colleague's was saved
later.

A rename or a copy inside the source, made before the copy, is not repeated on the copy,
which has its result already. A later rename of the source, or of an entry around that
operation, takes it behind the copy, and only then is it repeated there.

Three limits hold for the draft alone, until the commit:

- A copy that waits reads its source after all settings, so it also shows what this session
  set in the source after the copy.
- Two inserts of one leaf-list, by two sessions, that name each other's member can wait for
  each other, and the draft then has neither.
- When a creation is planned before a colleague's copy that makes the same entry, the draft
  leaves the colleague's copy out.
<!-- source: internal/component/cli/editor_create_entry.go -- staysCopy, filledIn, movesBehind -->
<!-- test: internal/component/cli/editor_copy_contested_test.go TestCopyOfEntryChangedInside, TestCopyThenRenameInside -->
<!-- source: internal/component/cli/editor_draft_rebuild.go -- filledByOthers, lacksSettings, membersFirst -->
<!-- source: internal/component/cli/editor_implicit_create.go -- sessionChangesUnder, runProducing -->
<!-- test: internal/component/cli/editor_copy_contested_test.go TestCopyOfContestedEntryKeepsItsContent, TestCopyOfContestedEntryBeforeTheColleague, TestCopyOfContestedEntryColleagueLeaves, TestCopyOfOwnRenamedEntryStaysClean, TestCopyOfCreatedEntryReadsTheCommittedOne, TestCopyOfEntryWithInsertedMembers, TestCopyThenRenameBesideCreation, TestCopyOfEntryUnderAFormerName -->

A path discard, or another user's forced commit, can take the leaves and the
last rename of such an entry and leave the `create-source` line, which stands at
the entry's first name. The line is then dropped with the renames, toggles and
deletions below the entry that only served it. It stays while the session holds
a leaf, an explicit creation, an inserted member or a copy of the entry. A
`create-entry` line always stays: the operator created that entry.

The other operations stay when they can act on an entry somebody else holds.
If the configuration holds the entry by then and a rename is left, every line
stays. The draft and the commit both ignore the `create-source` line while the
configuration holds its entry. With no
rename left, only the `create-source` line is dropped. If another session saved
the entry, the line is dropped and the toggles stay. A
rename then goes with the line: it moved this session's own entry and left the
other one in place. What another session saved is read from the draft. An entry
that somebody else has not saved does not count, because this session never saw it.

When another commit adds an entry of that name before this one, the
configuration holds the source. The commit then ignores the `create-source`
line, and the rename or copy takes the committed entry with this session's
leaves over it. A pending change of another session at the source is a live
conflict instead, whichever session commits first.
<!-- source: internal/component/cli/editor_implicit_create.go -- recordImplicitCreation, recordedOpsProduce, creationIndex, dropIdleSources, readOtherContent, withoutCommittedSources -->
<!-- source: internal/component/cli/editor_overridden.go -- takeFromOwner, dropLines -->
<!-- source: internal/component/cli/editor_leaflist.go -- writeThroughMemberOp, addedMembersAsInserts, forgetMemberDelete -->
<!-- source: internal/component/cli/editor_implicit_create.go -- recordImplicitContainer -->
<!-- test: internal/component/cli/editor_leaflist_test.go TestInsertAfterSetInNewList, TestDiscardAfterSetAndInsertInNewList, TestInsertAgainAfterDeleteOfNewMember -->
<!-- test: internal/component/cli/editor_leaflist_saved_test.go TestInsertBesideSavedMember -->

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
rendered pending paths use the same codec. In an `insert-member` line, a reference
member named `first` or `last` is always quoted, because the bare word is a
position. Recorded creation paths canonicalize
default key leaves and key-pair order.
An entry's complete map key is one identity boundary, so a multi-key sibling
cannot be mistaken for an ancestor merely because its text has the same prefix.

The replay plan normalizes renames and copies of entries with a creation record
without changing the recorded intent. Operations up to the last one that deleted
the source or renamed it away keep their address, so a deletion recorded for a
committed entry never follows the rename of the entry that replaced it. Creating, copying and then renaming an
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
rename chain to its original source and final destination, unless an operation
between two of the renames names that destination. In `rename a to b`, `delete c`,
`rename b to c` the two stay two: joined, they would meet the `c` that the
deletion removes. Stale checks still
require that original source even for an identity chain; replay omits the
effect-free move. An intermediate-name copy reads the original source before
its producing renames and replays its copy-time descendant program at the
destination. Later source changes therefore cannot alter the copy.

<!-- source: internal/component/cli/editor_create_entry.go -- planCreations, usesAddress, copyBeforeRenames -->
<!-- test: internal/component/cli/editor_draft_rebuild_test.go TestDraftRebuildReplaceBesideCreation -->

A save uses this plan on the committed configuration, as a commit does, and so
does the view of a session. The view is what the draft would be if each session
of the account saved now: `readPending` adds the unsaved changes of the account
to the saved ones in memory, through the functions of a save, and `rebuildDraft`
computes the tree. Where two sessions of the account set one leaf, the value of
the session that looks shows. The view is computed again:

- when an editor opens and a draft exists;
- when another session saved the draft, also the first one after the editor opened
  with none;
- when the draft that the view shows is gone, because the last saved change was
  discarded or committed;
- after a discard, a resume or a forced commit that changed what is pending.

Each time, the committed text it was computed from becomes the text behind the
screen, which the next change is typed against. A save shows the draft it wrote
with what the other logins of the account have not saved. It does not move that
text, because the commit compares it with the text it finds. An editor that opens
with no draft shows the committed configuration, and not what an earlier session
of the account left unsaved: that is what a resume takes over.

An open terminal editor with a session looks at the draft every two seconds. It remembers whether the
draft it shows was there, and when that draft was written, so it finds a first
draft and a removed one as well as a newer one. It then says "Draft updated by
another session". A draft that was there when the editor opened, and one that its
own save, resume or discard wrote or removed, is not reported.
<!-- source: internal/component/cli/editor_draft.go -- sawDraft, showChangedDraft, withOtherLogins -->
<!-- source: internal/component/cli/editor.go -- buildEditor -->
<!-- source: internal/component/cli/model.go -- handleDraftPoll, draftPollInterval -->

A change file that does not parse does not keep its owner out: the view then
shows what is saved, and every edit, save and commit names the file. A view that
cannot be computed is left as it is, and the notice of an unreadable draft says
why. No list of change files is read for a view or for the pending changes that
a discard names.

An editor that opened with no draft and has moved or deleted no entry also shows
who committed each line. Those names are left out in every other view, because a
draft holds none and they do not follow a rename.
<!-- source: internal/component/cli/editor_view.go -- readPending, showPending, showSavedDraft, owners -->
<!-- source: internal/component/cli/editor_draft_rebuild.go -- addUnsaved -->
<!-- source: internal/component/cli/editor_draft.go -- LoadDraft, checkDraftChanged -->
<!-- source: internal/component/cli/editor_commit.go -- reloadSessionView -->
<!-- test: internal/component/cli/editor_session_view_test.go TestSessionViewRefresh, TestSessionViewUnparsableChangeFile, TestPendingSnapshotFollowsUnsavedOperations -->

An ordinary CLI editor shows the saved changes of every session. The web factory
constructs an isolated editor instead: its save keeps the live candidate, and its
rebuild leaves the other sessions out (`alone`). Both keep the owners of every
saved change for conflict checks; a view choice never changes what a commit owns.
<!-- source: internal/component/cli/editor.go -- NewEditorWithStorage, NewIsolatedEditorWithStorage -->
<!-- source: internal/component/cli/editor_view.go -- workingViewMetadata, showPending -->
<!-- test: internal/component/cli/editor_session_view_test.go TestDraftMarkerIsolatedEditor -->

A rename is refused while another session has a pending setting in the entry, at
its old or its new name, also when that session is of the same account. So a
rename never moves what another session typed. A setting that another session
types at the old name afterward stays there.
<!-- source: internal/component/cli/editor_draft.go -- writeThroughRename, validateRenameLiveConflict -->
<!-- test: internal/component/cli/editor_session_view_test.go TestRenameTwoSessionsOfOneAccount -->

An editor refuses to open a configuration that does not exist, except one
constructor: `NewIsolatedCreatingEditor` opens an isolated editor with an empty
baseline. The web editor of a configuration file other than the hub's own uses it
(`newFileEditorFactory`). Opening and editing write
only the change file, the draft and the notice log of the account, whose names come
from the configuration's name alone. The first commit creates the file, its active version and its one
history entry. Changes that leave nothing, such as a leaf set and then deleted,
do not create an empty file: the commit is refused.

Such an editor remembers its baseline: whether the configuration existed when
the operator last took it as the one to commit over. A commit first finishes an
earlier commit of the account that did not end. It then checks the baseline, before
it saves the draft, and again under the lock it writes with. If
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
and created again is not refused by it. The stale check of each changed leaf sees
the difference, and so does the digest that a deletion, or a setting added in a
committed entry, carries: the commit then asks.

The baseline is kept with the pending changes, because an idle editor is closed
and a daemon restarts while the changes stay in the store. The change file says
it with at most one line for each session. The record of the draft holds a copy for
each session that saved something, and it is read only when the change file has no
line for that session:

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
- another session of the account resumes it, and takes the joined baseline;
- another session drops its changes with `discard session`;
- an unreadable change file is cleared, and the draft lists no saved change of
  that session ("Clearing a change file that nobody can read", below).

One limit follows. A path discard rebuilds the view over the file as it is now,
but the changes that are left keep the older baseline. An edit made after that
takes the older baseline too, although the operator saw the new file.

**Clearing a change file that nobody can read.** Only the changes that were not
saved are lost. The recovery at `/config/recover` and `discard all` in the editor
write the file again from what the saved draft lists for the account:

- the saved operations, renames for example. Saved settings are in the draft alone,
  so they need no line;
- the `new-config` or `mixed-config` line of each session that has something saved.
  Changes saved over no configuration therefore still count as made over none, and
  their commit is refused when somebody has created the configuration since.

With nothing to write, the file is removed. The recovery keeps what every session
of the account saved. `discard all` also drops what its own session saved.

What is pending for nobody is not written back: the changes of a commit that was
published, and those that a forced commit took. Their lines stay in the draft, so
the next command still cleans up and the owner is still told.

A draft that nobody can read either does not say what was saved. `discard all` then
changes neither file, and its refusal names the command that clears the draft. The
recovery removes the change file, with the saved operations in it, and the form and
the audit record say so.

`discard all` writes the draft first and the change file second. When the second
write fails, the file still cannot be read, so every edit is refused, and the same
`discard all` finishes it.
<!-- source: internal/component/cli/editor_change_recovery.go -- savedChanges, CorruptChangeFile.Discard -->
<!-- source: internal/component/cli/editor_commit.go -- DiscardSessionPath -->
<!-- test: internal/component/cli/editor_unreadable_change_saved_test.go TestUnreadableChangeFileKeepsSaved, TestUnreadableChangeFileKeepsBaseline, TestUnreadableChangeFileLeavesTakenChanges, TestUnreadableChangeFileAndDraft, TestUnreadableChangeFileWriteFails, TestUnreadableChangeFileWrittenThenFails -->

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

When another session has saved changes, and the line of the current session does
not say the joined baseline yet, a resume writes that line before anything else.
An open editor takes the joined baseline at that point too, so a commit there
after a resume that failed is refused as after a reopen, once it has something to
publish. The copy of the line in the draft's record counts where the change file
has none: a resume that stopped before its last write took the line out there.

An editor that did not ask to create checks no baseline, and its commits work as
they always did. It keeps the lines it finds, and a resume by it joins them by
the same rule. It writes a line of its own in one case: it edits beside resumed
`new-config` changes, over the existing file, so they become `mixed-config`.
<!-- source: internal/component/config/change_file_new_config.go -- SetBaseline, Baseline, parseBaselineLine, writeBaselineLines -->
<!-- source: internal/component/cli/editor_baseline_record.go -- markBaseline, takeBaseline, joinedBaseline, pendingBaseline, recordJoinedBaseline -->
<!-- source: internal/component/cli/editor_resume.go -- resume -->
<!-- test: internal/component/cli/editor_resume_unfinished_test.go TestResumeUnfinishedKeepsTheBaseline -->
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

The browser resumes by itself when it opens the editor of an account ("A resume",
below). The visible candidate is computed from committed configuration with only
the entries and operations of the resumed session.
Saving keeps this isolated candidate while writing the shared draft, and
candidate serialization excludes other sessions' contested metadata values.
<!-- source: internal/component/cli/editor_resume.go -- ResumeSession -->
<!-- source: internal/component/cli/editor_view.go -- workingViewMetadata -->
<!-- source: internal/component/cli/editor_draft.go -- SaveDraft -->

A commit publishes the entries of a list in the order that the draft of its session
shows. Its replay runs the operations before the settings, so an entry that `set` made
would else stand behind one that was copied or created after it. After the replay, the
entries that the commit made at the end of a list therefore take their order from the
candidate. They stay behind the committed entries, also when the candidate shows one of
those elsewhere or not at all, because a colleague moved or deleted it and did not
commit that.

In a save, every entry that a change of the saving session makes takes its position
from that session's candidate, and later renames rebase it first. The entries that
other sessions made keep the position they had in the draft. Both stand behind an entry
that somebody committed since that candidate or draft was computed. A copy of an entry
that is itself only pending stays behind that entry, whoever made it. The adjustment
changes list order only: it neither copies payloads nor transfers metadata, and
unrelated entries retain their relative order.
<!-- source: internal/component/cli/editor_create_entry.go -- orderMadeEntries, positionCreatedEntries, withUnseen -->
<!-- test: internal/component/cli/editor_list_order_test.go TestSessionSetThenCopyKeepsOrder, TestSessionProgramsKeepOrder, TestSessionOrderBesideColleague, TestCopyOfColleaguesEntryKeepsOrder -->

A list that holds an `insert-entry` line is the exception. Its moved entries, and
every entry that a creation or a copy makes in it, take their positions from the
order source: a copy of the committed configuration on which the creations,
deletions, renames, copies and moves run once, in the order they are listed and
under the names typed. The candidate cannot give them, because it does not hold
what another commit added to the list. Toggles and member operations change no
order and are skipped, and so is an operation whose target is missing at its turn.
The creation program holds no move. A copy of an entry has the lists below it in
the order they had when it was made, so a list that holds a move there makes its
copy one that holds a move too.

For the order source to know every entry of the list, `insert` first gives each
entry that only `set` made its `create-source` line, in the order the screen shows
them. Once a list holds a move, the next creation, rename or copy in it does the
same. A load runs the operations for that once for each list, not once for each
entry it makes, until a deletion, a rename or a copy changes what it knows.

A rollback in a session and a `load` that replaces give each `ordered-by user` list, at
every depth, the order of the version they load. They record it as `insert-entry` lines,
through the function of the command, so a draft, a commit and its questions meet
ordinary moves. The moves of a list come after its deletions and creations, and name
only the entries that do not stand right already. All of them share the one staged
change file of the load. A `load` that merges moves nothing.
<!-- source: internal/component/cli/editor_load.go -- loadOrder, longestAscending, keepEntries -->
<!-- test: internal/component/cli/editor_rollback_session_test.go TestSessionRollbackRestoresListOrder, TestSessionRollbackRestoresNestedListOrder, TestSessionRollbackLargeListBatched -->

An entry that settings alone made, such as one of a colleague who moved nothing,
is not in the order source. In the draft and the view it stands behind the
committed entries, and takes its place among the other new ones as in a list
without a move: from the candidate for the saving session, and from the draft
before the save for the others. A move whose entry or reference no operation made, because a colleague
saved it as settings, waits for those settings, and every later move in that list
waits with it. One that finds nothing even then is left out of the draft and the
view, and stays pending. A save, the view, a resume, a discard and a commit all
order a list this way.

A move that waits runs after every deletion, but the screen ran it before the
later ones. Two rules make the result the same when its session then deletes
something that the move names. The moves of another session are left as they are.

- **The moved entry is deleted.** Its move is over. It never stops the commit, and it
  does not act on an entry that is set again under that name. When the list goes, or
  something around it, all its waiting moves are dropped.
- **The reference is deleted.** What was moved beside it stays where the screen showed
  it. The order source keeps a stand-in at the place of the deleted entry, the waiting
  moves run beside that, and the stand-in is taken out at the end. Its key is random,
  because an entry can have any fixed one, and it is never printed or stored. The entry next to the reference
  cannot take its part, because another waiting move can take that one elsewhere.

A copy made in a list where a move waits gets a waiting move of its own, directly
behind its source. The screen ran the earlier moves before the copy, so without it the
source could go elsewhere and leave the copy behind. No line records this move. It
follows a later rename of the source or the copy, and the two rules above hold for it.
<!-- source: internal/component/cli/editor_insert_entry.go -- keepCopyBehind -->
<!-- test: internal/component/cli/editor_insert_entry_test.go TestInsertEntryCopyWhileMoveWaits -->

A move beside a deleted entry whose own move finds nothing does not fit: nobody can
tell the place. That is so in a commit when the deleted entry was itself moved beside
an entry that only a colleague has. A copy of that deleted entry stops the commit in
the same way.

In three cases a save can still show another order than the screen before it. All need a
colleague's saved entry in the list. In the first two a move waits, and no tree holds
the place of the deleted reference any more:

- The session made the reference after the colleague saved. What was moved beside it
  comes before the colleague's entry, not after it.
- The reference is itself a colleague's saved entry, and no move placed it. What was
  moved beside it comes before all entries of colleagues, not between two of them.
- The session deleted an entry, set it again and then renamed it. It can come out on
  the other side of a colleague's entry. Without the rename, an entry that was deleted
  and made again takes its place among those from the candidate, because the draft before
  the save still has it where it stood before the deletion. Under a new name it is not
  recognized as such an entry.

A commit does not read the draft for the order, so these differences last until the
commit at most:

- When the colleague's entries were committed first, the commit runs the operations on
  a list that has them. What was moved beside the deleted reference then stands on the
  side of them that the screen showed. A renamed entry that no move placed stands
  behind them, as every new entry does.
- When they were not, the list is published without them, and they go to its end when
  the colleague commits. What was moved beside a deleted entry of the colleague that no
  move placed then stands behind everything the session had in the list at the
  deletion, also behind an entry that the screen showed after it.

A view that leaves the other sessions out, as in the browser, also ignores what they
deleted when it orders a list. The same holds for a session whose operations a rebuild
leaves out.
<!-- source: internal/component/cli/editor_insert_entry.go -- placeUnrecordedIn, deletedAddresses -->
<!-- test: internal/component/cli/editor_insert_entry_test.go TestInsertEntryIsolatedViewWithoutColleague, TestInsertEntryStandInLeavesEveryKey -->

The mark of an `insert-entry` line says what the operator saw of the moved entry:
the digest when the committed text held it, `^pending:` when only a colleague's
pending change made it, and nothing when the session made it. The place of the
reference is not compared, so the line has no mark for it.

A move that does not fit, and one whose entry has another place now than when it was
typed, are questions of the commit (`### When the configuration moved under a change`).
<!-- source: internal/component/cli/editor_insert_entry.go -- writeThroughInsertEntry, newEntryOrder, settleWaiting, standIn, copied, placeMoved, placeUnrecorded, runWaitingMoves, moveBase -->
<!-- test: internal/component/cli/editor_insert_entry_test.go TestInsertEntryWaitingThenDelete, TestInsertEntryThenDeleteReference, TestInsertEntryOfColleaguesEntry -->
<!-- source: internal/component/cli/editor_list_creations.go -- recordListCreations, producedEntries -->
<!-- source: internal/component/cli/editor_create_entry.go -- positionCreatedEntries -->
<!-- source: internal/component/config/tree.go -- RepositionListEntries -->

Creation programs retain their ordered rename records rather than coalescing
away intermediate names. The draft is built from the whole program, so it never
holds the old name of a created entry that was saved and then renamed.

Creation conflicts with deletion of the entry or an ancestor, but not with an
independent child leaf edit. A discarded creation leaves the draft with the
entries it made, the entries around it included, because nothing in the record
makes them any more. Committed entries stay, and so do entries that another
pending change makes. A save reads no other account's file. Staging a candidate
does not consume creation or publish it before reload acceptance.
Unknown or malformed ownership paths fail resolution explicitly; they never
mean non-overlap. Conflict checks and discards propagate that failure
before a commit or a write. The one exempt case, a deletion that the schema cannot
address, is in "How a change is taken out", below.
<!-- source: internal/component/cli/editor_create_entry.go -- creationChangesConflict -->
<!-- source: internal/component/cli/editor_take_out.go -- takeOut, settleDraft -->

A session delete never records a path the schema cannot resolve, and never
writes its op before finding the parent it removes from: a refused delete
leaves the change file unchanged. During replay, a deletion whose parent the
tree does not hold has nothing left to remove and applies as a no-op. A
session that creates an entry's parent, deletes the entry and keeps the
parent therefore commits, because the deletion replays before the
assignments that rebuild that parent. Strict replay still refuses a deletion
whose parent the schema cannot address.
<!-- source: internal/component/cli/editor_commands.go -- refuseUnresolvableDelete, writeThroughDeleteNamed, writeThroughDeleteListEntry -->
<!-- source: internal/component/cli/editor_draft.go -- applyStructuralOps, deletionParentAbsent -->

A resolved `EditPath` keeps canonical
tokens and only the multi-token entry boundaries needed by comparisons, not
a duplicate identity-token array. Rebase resolves each operand once.
<!-- source: internal/component/cli/editor_create_entry.go -- planCreations, structuralOpConflicts, rebaseCreatedMetadata -->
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
A copied edit carries no previous value: the committed text behind the view holds
nothing at the target, so keeping the source's previous value would read as
stale at commit. When the session deleted or renamed away the target first, that
text still holds it, and the copied edit records its value there.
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
session moves its leaf entries into the draft. It copies its structural ops there
too, as lines of the record, and keeps them in the change file for the commit.
Other sessions' entries and ops remain owned by those sessions.

A saved leaf is in the draft only, also one that its session set at or under a
path it had deleted. The delete stays in the change file, and the draft is built
with the delete first and the leaf after it. A change that a failed save left in
both files is one change in the inventory and the review, which identify it by
session, kind, path and member. The next save puts that right.

A colleague's saved leaves below a deleted entry stay pending, with their owners,
and stay out of the deleting session's commit. The draft holds the entry with
those leaves, and with what the deleting session set there again.
A delete of an entry, a container or a list takes the session's own assignments
and earlier member operations below the node with it. A later rename or copy of
an entry above the node, or of one made there again, does not carry them, and
discarding the delete does not bring them back. A rename onto a name the session deleted puts the member
operations it carries behind that deletion, so they belong to the renamed entry
and follow the next rename or copy too. API sessions share this rule.

One change file holds every login of an account. A delete of an entry, a container
or a list in one login takes only what that login typed there. The settings that
another login typed in it and did not save stay in the file with their owner, and
that login can still save them.
<!-- source: internal/component/cli/editor_saved_delete.go -- restoreOtherAssignments -->
<!-- test: internal/component/cli/editor_delete_other_login_test.go TestDeleteKeepsWhatAnotherLoginTyped -->
<!-- source: internal/component/cli/editor_leaflist.go -- rebaseSessionMemberOps -->
<!-- source: internal/component/cli/editor_saved_delete.go -- dropDeletedAssignments, dropDeletedMemberOps, entryStart -->
<!-- test: internal/component/cli/editor_draft_rebuild_test.go TestDraftMarkerDeleteThenSetOneCopy, TestDeleteKeepsColleagueEdit -->
<!-- source: internal/component/cli/editor_session_cleanup.go -- consumeChangeEntriesOf -->

Accepted publication consumes only the committing session, on both the direct
and staged-candidate paths. A failed cleanup is reported beside the commit that
applied; it does not turn that publication into a refusal.
Both full and path discard select the current session; another origin under the
same account keeps its ownership. What each of them takes, and what the draft
shows afterward, is in "How a change is taken out", below.
A failed saved cleanup preserves its cause in a typed operator error, tells the
operator to keep pending files and retry after repairing the reported problem,
and names `run show doctor` as the next check in either configuration editor.
<!-- source: internal/component/cli/editor_discard_saved.go -- discardSavedFailure -->
The cleanup warning keeps the cause, says that the configuration is in use, and
names `save` as the fix. The operator has nothing to review or to repair: the note
of the commit is still in the draft, so the next command of the account that
changes something finishes the cleanup ("A commit that did not finish", below).
Repeating the commit is not needed.
<!-- source: internal/component/cli/editor_session_cleanup.go -- consumeSessionChangeEntries, cleanupSessionFiles, sessionCleanupWarning -->
<!-- test: internal/component/cli/editor_session_cleanup_warning_test.go TestSessionCleanupWarningRecoveryAdvice -->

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
| `insert-entry` | either mark, judged for the moved entry alone |
| `set`, `nop`, `delete`, `replace-members` | either mark |
| every other line | none |

A line with no mark says that nothing is recorded, and is always accepted. The
reader refuses a digest of another form, a `^pending:` whose list the path of the
line does not enter, a mark on a line that takes none, a mark beside a previous
value, and a mark on a line with no user or no source. The refusal names the
line, and repeats nothing of it, because it can hold a secret. A previous value
that starts with `sha256:` or `pending:` is written in quotes, and a quoted `^`
field is always a previous value. It is read back whole, however long it is. Only
the user and the source of a line are cut, at 256 bytes.
<!-- source: internal/component/config/change_base.go -- TextDigest, ChangeBase, refuseMisplacedBase, refuseSettingBase, takesBase, entryLists -->
<!-- source: internal/component/config/setparser_meta.go -- extractMeta -->
<!-- source: internal/component/config/serialize_set.go -- writeMetaPrefix -->
<!-- test: internal/component/config/change_base_test.go TestChangeFileDeletionDigest, TestSettingLineBase, TestPreviousValueThatLooksLikeABase -->
<!-- test: internal/component/config/change_text_readback_test.go TestPreviousValueOfAnyLength, TestLongPreviousSecretReadsBack -->

An editing session records the mark when the operator types the change. The
digest is that of the committed text its view was built from, not of the text on
disk at that moment. A deletion of an entry, a container or a list always has the
digest. For any other change with no previous value, `changeBase` judges the list
entries around it, from the innermost out:

1. The text behind the view holds the entry, at its name before this session's
   renames: the digest.
2. The view shows the entry, that text lacks it, and nothing this session recorded
   makes it, but a pending change behind the view is in it: `^pending:` with the
   list of the entry.
3. Otherwise the session makes the entry itself, by a `set`, a `create`, a copy or
   a rename of an entry it made. So it does when no change of anybody is in the
   entry any more: the session deleted what it had set there, and the empty entry is
   still on its screen. The entry around it is judged next.

A change with no entry left to judge has no mark. A `create-source` line of an entry
is judged for that entry as well, by rule 2 alone: when only a colleague's pending
change makes the entry, the mark names its list. A digest says nothing there, because
the text can hold an entry of that name that the session deleted and set again.

The web editor shows no other
session's changes, so it never records `^pending:`.

A save, a resume and a rename keep the mark, and so does typing again over a
pending setting. A copy does not take the marks of its source: a copied change is
judged at the new address, where the copy made the entry, so only an entry around
the copy can give it a mark. An API session records none. A session commit reads
the marks ("When the configuration moved under a change", below), and the digest
of a setting also where the target of an activation is not there (the start of
this page).
<!-- source: internal/component/cli/editor_change_base.go -- changeBase, settingBase, deletionBase, sessionMakes, shownEntries -->
<!-- source: internal/component/cli/editor_implicit_create.go -- creationRecord, pendingEntryBase -->
<!-- source: internal/component/cli/editor_draft.go -- copyPendingListEntry -->
<!-- source: internal/component/cli/editor_resume.go -- resume -->
<!-- test: internal/component/cli/editor_change_base_test.go TestDeletionDigestEveryRecorder, TestChangeBaseColleagueEntry, TestChangeBaseOwnEntry, TestChangeBaseLasts -->

The previous value comes from the same committed text, at the address the leaf had
before this session's renames. A value that somebody committed after the session
read that text is not recorded, so the commit finds another value than the
recorded one and reports a stale conflict with both. Typing again records the same
previous value. After the view is built again over the newer text (a refresh, a
discard, a resume, a poll that finds a changed draft) or the session commits, a
change records the newer value. A `save` does not move the text: in the terminal
editor it shows the colleague's committed values, and a change typed over one of
them is still reported. An edit is refused while the committed config on disk does
not read or parse, although no previous value is taken from it.
<!-- source: internal/component/cli/editor_change_base.go -- openedValue, openedText -->
<!-- source: internal/component/cli/editor_draft.go -- writeThroughSet, writeThroughDelete, copyPendingListEntry -->
<!-- source: internal/component/cli/editor_view.go -- showView -->
<!-- test: internal/component/cli/editor_contested_typing_test.go TestContestedLeafCommittedBeforeTyping, TestContestedLeafTypedAgain -->

A page that changes many entries at once gives its sets and deletions to
`ApplyEdits`. The change file then holds the same lines as after one command for
each, with the same marks. The edits share the staged change file of a session
load: it is read once and written once, and when one edit is refused, none of
them is recorded.
<!-- source: internal/component/cli/editor_edits.go -- ApplyEdits, stageEdits -->
<!-- source: internal/component/cli/editor_load.go -- loadStage -->
<!-- test: internal/component/cli/editor_edits_test.go TestApplyEditsRecordsWhatSingleEditsRecord, TestApplyEditsReadsAndWritesOnce, TestApplyEditsLeavesNothingAfterError -->

## The record of a saved draft

`ParseDraft` and `SerializeDraft` read and write a draft that opens with a record
of itself. Each line of the record starts with `# `, so a reader that does not
know it skips it as a comment.

The editor reads the draft through `readSavedDraft` alone and writes it through
`writeSavedDraft` alone, so the settings and the record are always one write:

- A save makes the held operations of its session those of its change file, and
  writes the settings that "The shape" describes.
- A commit and a discard of everything take out the settings, the operations and
  the baseline line of their session, and its `# ze-joined` lines. A discard of a
  path takes out the changes at or under that path, and a forced commit the changes
  it overrides ("How a change is taken out", below).
- A resume first saves the operations of every session it joins, and then gives
  them to the resuming one. It also writes the `# ze-joined` lines. A discard takes
  out each line whose setting, or whose deletion and rename, is gone. A save takes
  out each line under a name that the session deleted or renamed after the resume:
  what it set there again is meant.
- A commit, a forced commit or a discard that leaves nothing in the draft that
  anybody needs removes it. Nothing is left when nobody has a setting or an
  operation in it, and it holds no `# ze-publishing` and no `# ze-overridden` line.
- A commit writes the `# ze-publishing` line of its session before it publishes or
  stages, and its cleanup takes the line out ("A commit that did not finish",
  below). A forced commit writes a `# ze-overridden` line for each change it
  overrides in the same write ("What a forced commit took", below).

The settings of a draft that holds operations are not its whole content. A member
that was deleted and inserted again has its delete among the settings and its
insert in the record. So `show saved`, a comparison with the draft and
`ze config validate --pending` answer the content rebuilt from the committed
configuration, never the settings alone.

A saved delete stays in the draft when nothing else is left in its container. Its
line is printed although the settings hold no such container, because a draft that
lost it would bring the deleted value back.
<!-- source: internal/component/cli/editor_saved_content.go -- SavedDraftConfiguration -->
<!-- source: internal/component/config/serialize_set.go -- writeAbsentContainerDeletes -->

A draft that cannot be read is never taken for one with nothing saved. The
session opens on the committed configuration and says so, and edits are recorded.
A save, a commit, a resume and a discard are refused. So are `show saved` and
every comparison with the draft: its text is never printed, because its secrets
cannot be told from the rest. The refusal names the draft
and, when a line is broken, the number of that line. It holds nothing of the line,
and neither does the log. It ends with the one command that removes
the draft. In an editing session that is `discard saved all`, for a backup too. A
session in an artifact names the command that deletes the key, and an editor
without a session `ze data rm`, because neither takes `discard saved all`.

`discard saved all` acts only on a draft that cannot be read, and asks first. The
question gives the number of the damaged line and the accounts that the draft still
names (`DescribeUnreadDraft`). An account is taken from the start of each line
alone, so one whose lines all lost their start is missing, and the question says
that this can be. A name that no account can have is left out. The question also
says that an earlier commit can be forgotten, unless the record can be read and
holds no publishing note. The refusal in an artifact says the same, because its
command does not ask.

When the line can be a good setting of an external plugin whose schema Ze does not
hold (`pluginsBehind`), the refusal and the question name the plugin and say to start
Ze with it working first.

`discard force saved all` checks the draft again under the lock and removes it. It
finishes no earlier commit and reads no change file before that, because both can
depend on what is damaged. The removal is its only write, so a stop leaves the whole
draft or none. Afterwards the view is computed from the committed configuration and
the change file. When that file cannot be read, the removal still counts, and a
warning names `discard all`. Lines about changes that a forced commit or a confirmed
discard took go with the draft. A change that its owner still had in the change file
is then pending for that owner again. A store in a file writes the removal when the
lock goes, so a failure there is a failure of the command. Another session that is
open is told that its saved settings are gone (`checkDraftChanged`).
<!-- source: internal/component/cli/editor_discard_draft.go -- discardSaved, askSavedDiscard, showClearedDraft -->
<!-- source: internal/component/config/draft_record.go -- DescribeUnreadDraft -->
<!-- test: internal/component/cli/editor_discard_draft_test.go TestDraftUnreadable, TestDraftUnreadableKeepsItsOwnCommand, TestDraftUnreadableWithChangeFile, TestDraftUnreadableRemovalFails, TestDraftUnreadableReleaseFails, TestDraftUnreadableOfUnknownPlugin, TestDraftUnreadableRemovedByAnother -->
<!-- test: internal/component/config/draft_unread_test.go TestDescribeUnreadDraft -->

The refusal over a change file that does not parse gives the file and the number
of the line in the same way, with `discard all` as the way out.

The browser opens its editor over such a draft too. It shows the committed
configuration with what the account has not saved, and the notification bar
repeats the refusal. Each request and each pass of the notices compares the digest
of the draft with that of the text that was refused, and parses nothing while they
are equal. No time is compared, so a draft that was replaced at once is seen too.
Another text gets one resume, and what was saved comes back when it can be read.
<!-- source: internal/component/cli/editor_unread_text.go -- unreadText, DraftStillUnreadable -->
<!-- test: internal/component/cli/editor_unread_text_test.go TestUnreadableDraftShowsNoText, TestUnreadableChangeFileShowsNoText -->
<!-- test: internal/component/web/editor_unread_text_test.go TestUnreadableDraftIsParsedOnce -->
<!-- source: internal/component/cli/editor_saved_draft.go -- readSavedDraft, writeSavedDraft, savedDraftToShow, idle, setHeld, dropRecordOf, unreadableDraft, SetDraftClearCommand, DraftNotice, UnreadDraftNotice -->
<!-- source: internal/component/cli/editor_resume.go -- showWithoutDraft -->
<!-- source: internal/component/web/editor.go -- GetOrCreate, resumeAgain -->
<!-- source: internal/component/config/draft_record.go -- KeepHeld -->
<!-- test: internal/component/cli/model_show_unreadable_test.go TestShowRefusesUnreadableDraft -->
<!-- test: internal/component/web/editor_unreadable_draft_test.go TestEditorOverUnreadableDraft -->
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
- There is one note and one baseline line at most for each session, and one
  `# ze-joined` line for each setting. Saved operations can repeat.

A refusal names the number of the line. The writer reads the whole draft back, the
record and the settings, and answers an error rather than a draft that could not be
read. Nothing is written then. For a setting the error names its path, never its
value, the kind of fault that the reader met, and the `discard <path>` that drops the
change. A setting of the committed configuration is in no session, so the error gives
its `delete <path>` instead. When the line names no setting that the schema knows, the
error has the kind of fault and `discard all`.

Every writer of the change file makes the same check: an edit, a load, and what a save,
a discard, a resume or a cleanup leaves in it. The file then stays as it was, and after a
refused edit so does the screen. The refusal gives the number of the line and nothing of
its text, because that can hold a secret.
<!-- source: internal/component/cli/editor_session_cleanup.go -- changeFileText, writeChangeFileRemainder -->
<!-- source: internal/component/cli/editor_draft.go -- writeChangeFile -->
<!-- source: internal/component/cli/editor_load.go -- flush -->
<!-- source: internal/component/cli/editor_leaflist.go -- keepOwners -->
<!-- test: internal/component/cli/editor_leaflist_saved_test.go TestUnreadableChangeIsNotStored, TestRefusedMemberEditChangesNothing -->
<!-- source: internal/component/config/draft_record.go -- DraftRecord, PublishingNote, OverriddenChange, JoinedSetting, ParseDraft, SerializeDraft, ErrDraftNoHeader -->
<!-- test: internal/component/config/draft_record_test.go TestDraftRecordRoundTrip, TestPublishingNoteForms, TestSerializeDraftRefusesWhatCannotBeRead, TestDraftRecordKeepHeld, TestDraftRecordInvisibleToReaders -->
<!-- test: internal/component/config/change_text_readback_test.go TestSerializeDraftReadsItsSettingsBack, TestDeletedFlagReadsBack -->
<!-- test: internal/component/config/presence_value_readback_test.go TestUnreadableDraftSaysTheKindOfFault -->
<!-- test: internal/component/cli/editor_flag_delete_draft_test.go TestFlagSetAndDeletedByTwoSessions -->

## How a change is taken out

A discard, a forced commit and the cleanup after a commit never repair the draft.
They take lines out of the change file and out of the draft's record, and the
draft is then built again from the committed configuration and what is still
saved. So the draft shows a renamed entry again at the name it had before that
rename, which is the committed one unless an earlier saved rename stays. It shows
a deleted entry with all its content, and a colleague's settings where the
colleague typed them. When nothing is left in the draft that anybody needs, it is removed.
<!-- source: internal/component/cli/editor_take_out.go -- takeOut, takeOutSession, settleDraft -->
<!-- source: internal/component/cli/editor_session_cleanup.go -- cleanupSessionDraft -->
<!-- source: internal/component/cli/editor_saved_draft.go -- idle, removeSavedDraft -->

The change file and the record are judged separately, because after a write that
failed the two do not hold the same changes. A path discard takes, from its own
session only:

- the operations whose source or target is at or under the path;
- the settings at or under the path;
- with a rename or a copy that goes, what the session set or did at the name it
  made, then at the next name when that entry was renamed or copied again. A
  deletion or a rename that takes the entry away ends this: what the session set
  at the name after it stays;
- the `create-source` lines that no longer serve anything.

A change of one member of a leaf-list has the path of the list and that member,
whether it is a setting or an operation. An assignment of the whole list has the path
of the list alone, so the path of a member does not take it.

When nothing was at the path, `DiscardPending` answers `ErrNothingDiscarded`, and the
terminal and the browser refuse the command without an audit row. They do not count
the pending changes: a discarded deletion can bring as many settings back as it took
changes. `DiscardSessionPath` answers no error then.
<!-- source: internal/component/cli/editor_commit.go -- DiscardPending, DiscardSessionPath, discardOwn -->
<!-- source: internal/component/cli/model_commands_commit.go -- cmdDiscardSession, nothingDiscarded -->
<!-- source: internal/component/web/editor.go -- discardPendingPath -->
<!-- test: internal/component/cli/model_commands_discard_test.go TestDiscardCommandOfOneMember, TestDiscardCommandOfWholeList, TestDiscardCommandThatBringsSettingsBack, TestDiscardCommandUnderUnsavedRename -->
<!-- test: internal/component/web/cli_discard_path_test.go TestWebDiscardThatBringsSettingsBack -->

The path is the one that the screen shows. The draft has what is saved at the names
of the last save, so a rename that is not saved is followed in memory to find it. The
draft gets nothing of that rename, nor of any other change that is not saved:

- When the rename stays, a saved setting is taken by its new path and not by the old
  one.
- When the rename goes with the discard, a setting that was saved before it stays
  pending, at its old name again. A discard of the old name takes both.
- An operation on a member of a leaf-list goes from the draft whenever its line goes
  from the change file, also with the rename. The rename had rewritten that line.
- What a deletion that is not saved took from the screen is under no path by itself.
  It stays in the draft until that deletion is saved.

A forced commit, and a discard that takes from others, name a saved setting at the
path it has in the draft, because that is what everybody else sees.
<!-- source: internal/component/cli/editor_take_out.go -- savedRule, carried -->
<!-- test: internal/component/cli/editor_discard_unsaved_rename_test.go TestDiscardSettingUnderUnsavedRename, TestDiscardUnderUnsavedRenameWriteFails, TestDiscardMemberUnderUnsavedRename, TestDiscardBesideUnsavedDeletion, TestForcedCommitTakesMemberUnderUnsavedRename -->

The discard of everything, and `discard session <id>`, take all that the session
has. A forced commit takes the changes it overrides, by the same rules for a
rename, a copy and a `create-source` line.
<!-- source: internal/component/cli/editor_take_out.go -- takeOutPath, takeOutOverridden, takeOperations, takeAlong, takeSettings -->
<!-- source: internal/component/cli/editor_commit.go -- structuralOpUnderDiscard, DiscardSessionPath, DiscardOtherSession -->

A deletion that the schema cannot address (an earlier build recorded
`delete-container <leaf> <value>`) lies under no path. A path discard keeps and
logs it, so it does not block the discard of other changes. A discard of
everything takes it.

### A discard that takes a colleague's change

A rename or a copy makes an entry, and somebody else can have set something in it.
When a rename or a copy goes, the discard rebuilds the draft twice in memory, with
the operations of the session as they were and as they are left, in the order of the
draft. What others set, removed or made in the entry does not count, because it alone
would make the entry again. An entry that is in the first draft and not in the second
one is lost.

Other accounts see only what was saved. For them the saved operations count, so a
rename that was never saved asks nothing. The other logins of the session's account
see its unsaved operations too, so for them all of them count.

With a lost entry, the discard reads the change file of every account and lists what
each other session has at or under it, saved or not. Another login of the same
account is another session. When a colleague had saved a rename or a copy of the lost
entry, the name it made is lost too. One that the colleague had not saved is lost for
the logins of that account alone, because nobody else sees it. Then:

- Nobody has anything there: the discard goes on.
- Somebody has, and the daemon is applying their commit: the discard is refused, also
  with `force`, until that commit ended.
- Somebody has: it is refused with a `DiscardQuestion`, which names them, lists the
  changes masked, and gives the command with `force`. Nothing is written.
- A change file does not parse: the question says so. Confirmed, the discard leaves
  that file as it is.
- The files cannot be listed, or one cannot be read from the store: the discard is
  refused, also with `force`.

An entry that `set` alone made is never lost to others, and a discard that takes no
rename and no copy reads no other file. Settings of the committed configuration that
this build does not know do not refuse a discard.

A confirmed discard writes one `# ze-overridden done` line for each change it takes,
in its first write. From then on the change is pending for nobody, and "What a forced
commit took" below says how its owner finishes it after a stop.

No diff of the session shows what it took from others, so the discard keeps that
text, masked, for the audit row. The caller takes it once with `TakeDiscardAudit`. A
question, a refusal and a failure leave no text. In the web terminal and the CLI bar
only the row of `discard <path>` reads what is left, so the others have their row
also when the change file of the user cannot be read. When the view cannot be
computed again after a discard, the discard still counts: the answer is a warning and the
row is written. A store in one file writes when the lock goes. When that write fails, the
answer is an error, and no row is written.

When the review of a session cannot be computed, its rows list its own changes as the
files hold them, never the screen, which also has what colleagues saved. After `discard
all` over a change file that nobody can read, the row lists what the session had saved,
and says that the changes that were not saved are not listed.
<!-- source: internal/component/cli/editor_pending_diff.go -- unreviewedChanges -->
<!-- test: internal/component/cli/editor_take_out_test.go TestDiscardAllRowOverUnreadableChanges -->

An artifact has no `force`. `session discard` there answers the same losses, with the
commands that remove the files that hold them.
<!-- source: internal/component/cli/editor_discard_question.go -- askDiscard, entriesLost, discardLosses, lossOf, takeDiscarded, takenAudit, WithDiscardAudit, showAfterDiscard, releaseDiscard -->
<!-- source: internal/component/config/cli/artifact_session.go -- artifactDiscardRefusal, artifactFileClear -->
<!-- source: internal/component/cli/contract/discard.go -- ParseDiscard, DiscardQuestion -->
<!-- source: internal/component/cli/editor_take_out.go -- writeDiscard, settleDraft -->
<!-- test: internal/component/cli/editor_discard_question_test.go TestDiscardAsksForColleague, TestDiscardAsksNothing, TestDiscardFinishedLater, TestDiscardAsksWhenSourceWasDeleted, TestDiscardOfUnsavedMoveAsksNothing, TestDiscardAsksForUnsavedNameBeyond, TestDiscardSessionOverOwnUnreadableChanges, TestDiscardWaitsForColleaguesCommit -->
<!-- test: internal/component/cli/editor_take_out_test.go TestDiscardAllOverUnreadableConfiguration, TestDiscardNotStored -->
<!-- source: internal/component/cli/editor_draft_rebuild.go -- refuseUnaddressable -->

### The order of the writes

Each action writes under one lock, in this order:

| Action | Writes | A stop in between leaves |
|--------|--------|--------------------------|
| Discard | the draft, then the change file | what the change file holds, the operations among it, still pending. The same discard, repeated, finishes. A save first puts those operations back in the draft |
| Confirmed discard that takes from others | the draft with a line for each change it takes, the change file, for each owner that owner's change file and notice, then the draft without the lines | after the first write, the same as for a discard, and the lines say what the next action of each owner drops. The discard reports success with a warning that names the owners who are left |
| Commit | the draft with the note of the commit, the configuration, the change file without the changes of the session, the draft without them and without the note | before the configuration, a commit nobody can tell the end of; after it, a commit that applied, with a warning. The note tells the two apart ("A commit that did not finish", below) |
| Forced commit | the draft with the note and a line for each overridden change, the configuration, the change file of the session, for each owner of an overridden change that owner's change file and notice, then the draft without the changes of all of them, the note and the lines | the same as for a commit. After the configuration, the lines say what the next action of each owner drops ("What a forced commit took", below) |

The draft goes last in a cleanup, because its note is what says that the changes in
the change file are published. When the draft cannot take the note, the commit is
refused and nothing is published.

A commit that the daemon applies does its cleanup after the daemon accepted it. A
draft that loses nothing is not written, except that a commit also removes one
that holds nothing.

In a forced commit, an owner whose change file or notice cannot be written does not
stop the cleanup of the others. The lines of that owner stay in the draft as `done`,
and the warning of the commit names the owner and gives the cause.
<!-- source: internal/component/cli/editor_take_out.go -- writeDiscard -->
<!-- source: internal/component/cli/editor_commit.go -- commitSession, cleanupCommittedSession -->
<!-- source: internal/component/cli/editor_session_cleanup.go -- cleanupSessionFiles, cleanupSessionDraft -->
<!-- source: internal/component/cli/editor_overridden.go -- overriddenLines, cleanupCommit, takeFromOwner, finishOverridden, dropOwnLines, takenBy, joinOverridden -->
<!-- source: internal/component/cli/editor_overridden_change.go -- recordedKeys, dropChanges -->
<!-- source: internal/component/cli/editor_commit_force.go -- tellOverridden, overriddenNotDiscarded -->

## A commit that did not finish

The note names two texts by their digest: the one the commit was to replace, and
the one it was to publish. Nothing else is stored about the commit. What became of
it is judged from what is stored now, in this order:

| State | How it is known | What follows |
|-------|-----------------|--------------|
| published | the stored configuration is the text to publish | the next action of the account cleans up, and says nothing |
| running | that text is staged as the candidate | an edit, a save, a commit, a discard and a resume of the session are refused, and so is `discard session` of a colleague |
| not known | anything else | an edit and a commit are refused, a save works and says so. `commit now force` applies the changes to the configuration as it is now, `discard all` drops them, and so does `discard <path>` one by one |

The stored configuration is read past a rescue, which runs an earlier text than the
stored one. The replaced text does not prove that nothing was published, because a
rollback can have put it back. No clock takes part: *running* ends with the answer
of the daemon, or when `ze` starts again and clears the candidate. In an artifact or
a backup no daemon applies anything, so a candidate there is no running commit.
<!-- source: internal/component/cli/editor_settle.go -- publication, readPublication, settleForEdit, settleForCommit -->
<!-- test: internal/component/cli/editor_commit_note_states_test.go TestCommitNoteStates, TestCommitRunningRefuses, TestDiscardSessionOfUnfinishedCommit, TestArtifactCandidateIsNoRunningCommit -->
<!-- test: internal/component/cli/editor_commit_note_test.go TestCommitUnfinishedInARescue -->

`settle` does the cleanup under the lock of the action that needs it, before that
action reads the change file of the account. For a commit whose end is not known it
puts the operations that the draft lists and the change file lacks back in the
change file, so that a forced commit never has the settings without the renames.
It settles for every login of the account. The save of a colleague settles nothing
of theirs. A function that only reads judges the note in memory and writes nothing.

The changes of a published commit are pending for nobody: no list, count, conflict
check or resume has them. The operations of a commit whose end is not known stay out
of the shared draft and the view, because a second run could undo them. Its saved
settings stay in. The check of a save has both, as the forced commit would, and so
has `ze config validate --pending`.

The view is therefore not what a commit publishes. In the terminal it also has what
colleagues saved, and a commit publishes the changes of its own session alone. Each
caller that validates before it commits takes the text from `CommitCandidate`: the
committed configuration with those changes. So a mistake that a colleague saved does
not refuse your commit, and a value that a colleague saved does not hide a mistake of
yours. `CommitCandidate` settles and asks first, so `commit now` and `commit verify`
never answer a validation error in place of the question. For a forced commit the
text has the operations of the unfinished one. `show | errors` judges the view.

The view can also be older than the last commit of a colleague. So `commit verify`,
in the terminal and in the browser, judges the text of `CommitCandidate`, and the live
verify of the daemon gets that text. The lockout guard compares the configuration that
is committed now with the one that the commit publishes. Each session commit runs it
under the lock that it publishes with, and an API commit does so over its own merge.
The verify of an API session makes that merge too (`VerifyDelta`), and writes nothing.
<!-- source: internal/component/cli/editor_commit.go -- VerifySession, LockoutConfigMaps, commitSession -->
<!-- source: internal/component/cli/editor_delta.go -- prepareDeltaCommit, VerifyDelta -->
<!-- test: cmd/ze/hub/api_verify_colleague_test.go TestAPIVerifyAnswersWhatTheCommitAnswers -->
<!-- source: internal/component/web/editor_commit_window.go -- verifyCommitFrom -->
<!-- test: internal/component/cli/commit_verify_colleague_test.go TestVerifySessionJudgesWhatTheCommitStages, TestLockoutMapsHaveTheCommitOfAColleague -->
<!-- test: internal/component/web/commit_verify_colleague_test.go TestWebVerifyAnswersWhatCommitNowAnswers, TestWebVerifyGivesTheDaemonWhatACommitPublishes -->

A commit asks three times, with the same code: in `CommitCandidate` before anything is
validated, at the start of the commit before it saves, and under the lock that it
publishes with. The first two refuse before anything is saved, so the changes stay
where they were, in the change file or in the draft. A commit that only the last one
refuses has saved them to the draft, and they stay pending there.

Each look reads the stored files under the lock and not the memory of the editor, so
a change that a colleague saved a moment ago counts.
It first finishes an earlier commit, then checks that the configuration was neither
created nor removed meanwhile. A session with changes is refused when the committed
configuration holds a line this build does not know, also with `force` and before any
question. The refusal names each line (`sessionLinesRefusal`), and a save of something
new and an edit that reads the committed configuration give the same one. Then the commit asks about:

| What it found | The question | `force` |
|---------------|--------------|---------|
| a pending change of a colleague that conflicts with yours (LIVE) | names the colleague and lists the change. The changes that meet one deletion, rename or copy are one question | takes the listed changes from the colleague |
| a change file of a colleague that does not parse | names the colleague, because nobody can tell what is in it | commits, and leaves the file as it is |
| a committed value that moved since you read it (STALE) | shows your value, the committed one and the earlier one | applies yours |
| a change of yours that no longer fits the committed configuration (STALE) | names the change | does not pass it |
| an entry, container or list that you delete was committed again or changed since (STALE) | names who committed it, where the text does, and lists the difference | deletes it |
| an entry you set something in was removed from the configuration (STALE) | lists everything you set in it | publishes the entry with that only |
| an entry in which only a creation that Ze recorded for you is left, a `create-source` line, was removed, or is or was only a colleague's pending change (STALE or LIVE) | says that your commit would publish it with no settings | publishes the entry with no settings. The colleague's changes stay pending, except a setting that you deleted |
| an entry you set something in is only a colleague's pending change (LIVE), or was one and is not committed (STALE) | names the colleague, and lists everything you set in it | publishes the entry with that only. The colleague's changes stay pending, except a setting that both of you set |
| an entry you moved has another place than when you typed the move, or Ze cannot tell (STALE) | shows the insert as typed and both places | applies your insert |
| a resume joined your deletion or rename of an entry with a setting of another session in it (LIVE) | lists the setting | publishes the entry with that only |

A colleague's copy of an entry that only your session makes is not a question at your
commit. Their copy cannot be committed before your entry is, so one order is possible,
and it gives both what the draft shows. A question would leave neither able to commit:
theirs waits for yours, and yours would be refused because of theirs. Your commit still
asks when they made that entry too without knowing of yours, when you changed something
at the name they copied it to, and when you rename or delete the entry. Something they set in
your entry, knowing that it is yours, waits for your commit as the copy does.
<!-- source: internal/component/cli/editor_commit_questions.go -- withoutWaitingCopies, copyWaits -->

A LIVE question about another login of the same account says "another login of yours"
in place of the account name.

A change that no longer fits is a rename, a copy, an activation, a deactivation, a
change to one member of a leaf-list or a move of a list entry. A move does not fit when
the moved entry or its reference is not there, also when only a colleague's pending
change makes it: the question then names the colleague. The commit is run on a copy of the configuration
to find it, and again without what the first `discard` would drop, so one refusal
names every such change. The fix is the `discard <path>` that drops it, or
`discard all` where no path does. An activation in an entry that was removed, with a
setting there, gives two questions: one for the setting and one for the activation.

A forced commit takes the pairs of changes that the last look found, and nothing
else. It applies every change of the session or none. So when one of them does not
fit, no question of that commit names `force`, and the forced commit is refused with
the text of that change alone, as conflicts and not as an error. Over a commit that did
not finish it is an error, which says that the change may already have been applied. A
commit through the API asks none of this about colleagues: it checks its own changes
against the committed configuration.

A save asks nothing. `SaveNotice` tells what the next commit is refused over, at each
save, also with nothing new to save. It has the changes that do not fit, the settings in
a removed entry, those in a colleague's pending entry and a moved entry that has another
place now. It leaves the other rows to
the commit. A session with an unfinished commit is told of that one instead. The
terminal prints the notice, an artifact session has it in `warnings`, and the web editor
shows it as the answer of `save`, in its terminal and with the button.
<!-- source: internal/component/cli/editor_commit_unfitting.go -- unfittingChanges, unfittingNow, unfitConflict -->
<!-- source: internal/component/cli/editor_save_notice.go -- SaveNotice, refusedNext -->
<!-- test: internal/component/cli/editor_commit_unfitting_test.go TestUnfittingChangeNoticeAndRefusal, TestUnfittingChangesAreAllNamed, TestForcedCommitRefusesRenameThatDoesNotFit, TestSaveNoticeNamesColleaguesPendingEntry, TestLiveQuestionNamesOwnLogin -->
<!-- test: internal/component/config/cli/artifact_session_notice_test.go TestArtifactSaveWarnsOfUnfittingChange -->
<!-- source: internal/component/web/cli_editor.go -- executeTerminalEditorCommand -->
<!-- test: internal/component/web/graphical_actions_test.go TestWebSaveTellsWhatTheNextCommitRefuses -->
<!-- source: internal/component/cli/editor_commit_questions.go -- askForCommit, commitQuestions, refusedQuestions, colleagueChanges -->
<!-- test: internal/component/cli/editor_commit_questions_test.go TestDeleteKeepsColleagueEditCommit, TestRenameKeepsColleagueLeafCommit, TestContestedLeafLastSavedCommit, TestUnreadableColleagueCommit, TestQuestionWithUnfittingChangeNamesNoForce -->
<!-- test: internal/component/cli/editor_commit_own_changes_test.go TestCommitIsJudgedByItsOwnChanges -->

### When the configuration moved under a change

The last six rows compare the marks of the session's own changes with the
committed configuration, read as the older texts are and before any migration.

- **A deletion.** With the digest of the committed text, nothing is asked. Otherwise
  the text it was typed over is read from the history, and the node is compared in
  both (`SubtreeDifference`), at the address it had before the session's renames. A
  node that is gone asks nothing. Of two deletions of one node the later one counts,
  and one of a node around it answers for both.
- **A setting or a creation with a digest.** It asks about the outermost entry
  around it that the configuration lacks and that text held.
- **A setting or a creation with `^pending:`.** It asks about the outermost entry
  that the mark covers, that the configuration lacks, and that nothing of this
  session makes. The changes of the other sessions say who makes it. When a question
  about a rename, a copy or a contested setting finds the same entry, the two are
  one question.
- **An inserted leaf-list member.** It is judged by its mark as a setting is, and the
  question lists it as one. When nothing makes the container of its list any more, the insert does not fit,
  and that is the only question about it. A deactivation or an activation of a member
  makes no entry: alone in a removed one it does not fit.
- **A creation that Ze recorded.** A `create-source` line with a mark is judged after
  every setting, creation and member above, so one of those words the question about an
  entry that has both. With `^pending:`, the entry that the line itself makes is judged
  too. The question never lists the line, because nobody typed it. It waits while the
  commit asks about something else of yours in the entry: an insert that does not fit,
  or a setting whose committed value is gone. The next commit asks about what is left.
  The `discard` of the entry takes your copies of it as well, and the question says so.
  A copy made before you renamed the entry stays, and the next commit asks about its
  source.
  A forced commit publishes the entry although nothing is in it: the committed text has
  no line for a leaf-list whose last member went, so the entry gets a line of its own.
  <!-- source: internal/component/cli/editor_commit.go -- deletionsOfLists -->
  <!-- test: internal/component/cli/editor_implied_creation_test.go TestImpliedCreationForcedPerDeletion, TestLastMemberDeletedLeavesNoRecord -->
- **A joined setting.** A `# ze-joined` line, while the session still has the setting
  and what removes its entry. The fix names a `discard` for each setting, because a
  discard of the entry would take the deletion or the rename as well.
- **A move.** Each moved entry that still stands is one question. The mark of its first
  move names the text, and the place there is compared with the place now: the entry
  directly before it, and then which of the entries that both texts hold stand before
  it. The reference of its last move is left out of the second comparison, so a
  reference that alone has another place asks nothing. Without a mark, an entry that the
  configuration holds is one that another commit made too. With `^pending:`, it is one
  that a colleague committed since, and its place on the screen is not known. A save
  tells of a changed place only. An entry that already stands directly on the asked side
  of the reference asks nothing, unless the session moved, deleted or renamed the
  reference before that. An entry that the session deleted, set again and moved is
  compared as the committed one of that name. One that it renamed away is not: that one
  keeps its committed place under the new name.
- **A move whose reference is gone twice.** The session deleted the reference after the
  move, and another commit deleted it too. Nothing then says where the moved entry goes,
  so force does not pass the question. It is not asked when an operation of the session
  gave the reference its place, or when the order comes out as it was on the screen.

An entry that the session itself deleted or renamed away, and set again, asks
nothing. When a text is not in the history, or cannot be read, or an older build
wrote a deletion without a digest, the commit asks and says that it cannot tell.
None of these questions adds a pair of changes for a forced commit to take.
<!-- source: internal/component/cli/editor_commit_stale.go -- askOwnChanges, askDeletion, missingAround, asksAbout, tookAway -->
<!-- source: internal/component/cli/editor_commit_moves.go -- askMoves, askMove, losesPlace, standsAsAsked, changedPlace, moveConflict, madeFrom -->
<!-- test: internal/component/cli/editor_insert_entry_question_test.go TestInsertEntryStaleConflict, TestInsertEntryLiveConflict, TestInsertEntryMovedByAnother, TestInsertEntryReferenceDeletedByBoth, TestInsertEntryRemadeMovedByAnother, TestInsertEntryStandsAsAsked, TestInsertEntryDiscardNamesCopies, TestInsertEntryNoSelfConflict, TestInsertEntryDiscard, TestInsertEntryResume -->
<!-- source: internal/component/cli/editor_commit_pending.go -- askPending, colleaguesWith, joinMoves, takeContested -->
<!-- source: internal/component/cli/editor_commit_joined.go -- askJoined, dropMeantSettings, dropSpentSettings -->
<!-- test: internal/component/cli/editor_commit_stale_test.go TestDeletionComparedWithHistory, TestSettingInRemovedEntry, TestInsertInRemovedEntry, TestJoinedSettingAsks -->
<!-- test: internal/component/cli/editor_implied_creation_test.go TestImpliedCreationOfCopySource, TestImpliedCreationOfMovedEntry, TestImpliedCreationBesideContestedDeletion, TestImpliedCreationOfDeletedMember, TestImpliedCreationBesideUnfittingInsert, TestImpliedCreationInRemovedGroup -->
<!-- test: test/editor/session/implied-creation-copy.et -->
<!-- test: test/editor/session/implied-creation-member.et -->
<!-- source: internal/component/cli/editor_commit_candidate.go -- CommitCandidate -->
<!-- source: internal/component/cli/editor_saved_content.go -- SavedDraftConfiguration -->
<!-- test: internal/component/cli/editor_commit_unfinished_check_test.go TestCommitAsksBeforeItValidates -->
<!-- test: internal/component/web/editor_commit_unfinished_check_test.go TestWebCommitAsksBeforeItValidates -->
<!-- test: internal/component/config/cli/artifact_session_advice_test.go TestArtifactCommitAsksWithItsOwnCommands, TestValidatePendingHasUnfinishedOperations -->
<!-- source: internal/component/cli/editor_settle.go -- settle, finishPublished, restoreUnfinished, publishedSessions -->
<!-- source: internal/component/cli/editor_draft_rebuild.go -- leavesOut -->
<!-- test: internal/component/cli/editor_commit_note_test.go TestCommitUnfinishedCleanup, TestCommitUnfinishedFirstCommit, TestCommitUnfinishedColleagueCommits -->
<!-- test: internal/component/cli/editor_commit_note_readers_test.go TestPublishedChangesArePendingForNobody, TestPublishedCommitFinishedByNextLook -->

A daemon can answer an error after it made the configuration active. Whoever staged
the commit of an editing session gives such an error to `SettleFailedCommit`, and never
clears the candidate itself. A writer without an editing session has no note to judge, so
it clears its own candidate: an API commit and an upload in the browser, for example. In one hold of the lock it clears the candidate, when the staged
text is that of this commit, and compares the stored text:

- the text to publish: the commit goes on as a success, with the error as a warning;
- the replaced text: nothing was published. The note goes, the changes stay
  pending, and the next commit asks nothing;
- another text, or a candidate that could not be cleared: the note stays.

When the refused commit was itself forced over one whose end is not known, the note
of that one comes back. A candidate is not cleared while the commit to an explicit
configuration file is half done. The file can hold the new text by then, and the
next start of `ze` finishes that commit from the candidate.
<!-- source: internal/component/cli/editor_publishing_note.go -- notePublication, resolveFailedCommit, SettleFailedCommit, dropNote -->
<!-- source: internal/component/config/storage/pointer.go -- ClearCandidateTextWithGuard, refuseHalfFileCommit -->
<!-- test: internal/component/cli/editor_commit_note_states_test.go TestCommitRefusedAsksNothing, TestFailedCommitLeavesOtherCandidate, TestForcedCommitRefusedAsksAgain -->
<!-- test: internal/component/cli/editor_commit_note_test.go TestCommitDaemonErrorAfterPublication, TestCommitReleaseFailsAfterStaging -->

One limit: when the replaced text or a colleague's text took the place of a commit
that was published and not cleaned up, Ze asks, although the commit happened. A
forced commit then applies the changes once more. The question lists them and says
that they may already have been applied.

## What a forced commit took

A forced commit writes one `# ze-overridden` line for each change it takes from a
colleague, in the same write as its note. The settings that go with a rename or a
copy have a line too. A line names the committing session and holds the change as
the change file prints it. So the end of the commit decides about the lines:

| The commit | The lines |
|------------|-----------|
| applied, and the cleanup finished | are gone, with the changes |
| applied, and the cleanup did not finish | say `done` in place of the session once the note goes. Until then the note says that the commit applied |
| was refused | go with the note. The changes stay pending for their owners |
| has no known end | stay beside the note. The changes stay pending for their owners, and a conflict with them is asked about |

A commit that applied can lose its known end later, when another commit replaces the
configuration. A save or a commit in the editor by anybody writes `done` in the lines
first, so the changes stay gone. A commit through the API does not open the draft:
when it is the first thing to happen after Ze stopped, the last row holds.

A change that an applied commit took is pending for nobody. No list, count, conflict
check, resume or rebuilt draft has it, also before its owner comes back.

The next action of the owner finishes the work in `settle`, before anything else:
it takes the change out of the owner's change file, writes the notice, and then
strikes the line from the draft. A stop between two of these writes leaves the line,
and the action after it goes on from there. The committing user does not have to
come back, and no save writes the change file of another account.

Only the change that the line holds goes. A value that the owner typed since is
another change and stays. The text of a line is parsed before it is compared,
because a secret is encoded anew each time it is printed.

A confirmed discard writes its lines as `done` at once, because no commit has to
happen first. From there they are the same lines.

A notice has one line for each change that went, with the path as the owner typed
it, not the path at which it met the forced commit. For a discard the log stores
`discard:<user>`, and the notice reads "Your change at <path> was discarded by
<user>, who discarded the rename or copy that made its entry". A `done` line names
nobody, so the late notice reads "Your change at <path> was discarded by a forced
commit or a confirmed discard".
<!-- source: internal/component/cli/editor_commit_force.go -- tellOverridden, PendingDiscardNotice -->

A resume takes the lines along on both sides: those that its sessions wrote as
committers, and those about changes that its sessions own.

## A resume

`ResumeSession` takes over every earlier session of the account and origin, and
`ResumeSessionChanges` the sessions it is given. The browser and an artifact
command use the first, `resume session` the second. Both are one function,
`resume`. It takes the sessions in the order they started, the resuming one
included:

- Every operation of each session is saved, also one that was not saved before.
  Each acts on the saved settings of its own session. The operations of the
  oldest session go first, each session's in the order they were typed. Together they
  take the places that the operations of these sessions had among those of colleagues,
  so a resume with nothing new leaves the draft as it was.
- A setting that was not saved stays not saved.
- Of two values for one setting, that of the later session stays. A saved value
  stays saved below a later one that is not.
- In a leaf-list the later session wins too. Its whole list replaces the member
  changes that an earlier session did not save. One stays: the delete of a member
  of a bracket list that the new list does not name, because the committed list
  can hold that member deactivated. The members that the later session saved are
  added to, or taken out of, a whole list that an earlier session did not save,
  because the next save writes that list after them.
- A setting at or below a name that another of the sessions deletes or renames
  away stays at that name, and gets a `# ze-joined` line.
- The changes of other accounts, and of this account from another origin, are not
  touched.

A resume settles first, and is refused beside a commit that still runs. The note of a
commit whose end is not known goes to the resuming session, whose next commit then
asks. When other changes join those of the commit, the note names no text to
publish any more, because that text could not show that all of them are applied.
<!-- source: internal/component/cli/editor_resume.go -- refuseRunning, joinedNote -->
<!-- test: internal/component/cli/editor_commit_note_readers_test.go TestResumeCarriesUnfinishedNote, TestUnfinishedCommitOfAnotherOrigin -->

The writes go in this order, under one lock:

1. The change file with the joined baseline line, where that is due.
2. The draft, with every operation saved under the id of its own session.
3. The notice of the values that are replaced.
4. The change file, under the resuming session. The settings of a session that
   started later keep their id, because a repeat would else take them for older
   ones.
5. The draft, under the resuming session.
6. The change file once more, when write 4 left settings under a later id.

After a failure the resume can be repeated, in the same login or in a later one,
also with a save in between: nothing is lost, and no operation acts twice. A
failure between 4 and 5 leaves one operation under two sessions. The change file
is then the newer of the two, and `FollowOwners` gives the saved operation the
session that the change file names. A joined line can then be there for a setting
that its own session put back after its own delete. The line of a session that has
no change of its own, left by a resume that stopped, goes at the next one.

The notice names each setting that two sessions changed, with both values, a
secret masked, or says that one side deleted it. Equal values are not named. It is
one entry in the notice log of the account, so the limit of that log cannot cut
it, and a repeat adds only what does not wait there yet. When it cannot be
written, the resume stops and both values are still pending. `resume session`
prints it in its answer, and the browser in the notification bar. An artifact
command writes no notice: its `warnings` have the text.
<!-- source: internal/component/cli/editor_resume.go -- resume, saveJoinedOperations, joinChangeFile, joinDraft, leftJoined -->
<!-- source: internal/component/cli/editor_resume_merge.go -- resumedLeaves, replaces, settle, foldSavedMembers, putLeaf, markJoined -->
<!-- test: internal/component/cli/editor_member_resave_test.go TestResumedMemberDeleteAndWholeList -->
<!-- source: internal/component/cli/editor_resume_notice.go -- tellReplaced, resumeNoticeText, SetReplacedReport -->
<!-- source: internal/component/config/draft_record.go -- FollowOwners -->
<!-- source: internal/component/config/cli/artifact_session.go -- artifactSessionOperation -->
<!-- test: internal/component/cli/editor_resume_unfinished_test.go TestResumeUnfinished -->
<!-- test: internal/component/cli/editor_resume_merge_test.go TestDraftMarkerResume, TestDraftMarkerResumeSays, TestDraftMarkerResumeNoticeNotWritten, TestResumeMergesSessions, TestResumeSavesOperationsOldestFirst, TestResumeLeavesOtherAccounts -->
<!-- test: internal/component/cli/editor_resume_secret_test.go TestDraftMarkerResumeMasksSecrets -->
<!-- test: internal/component/config/draft_follow_owners_test.go TestDraftRecordFollowOwners -->
<!-- test: internal/component/config/artifact/session_replaced_value_test.go TestArtifactSessionNamesReplacedValues -->
<!-- test: internal/component/web/editor_unreadable_draft_test.go TestWindowNoticesNameReplacedValue -->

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

The move of an entry in a plain list is not in the review either. An audit row names it,
and an entry that was deleted and recreated, because the commit writes the new order.
`Editor.Diff` answers that text for a session. Toggles that undo each other are in neither.
<!-- source: internal/component/cli/editor_pending_diff.go -- pendingAudit -->
<!-- source: internal/component/web/editor.go -- auditDiff -->
<!-- test: internal/component/cli/editor_audit_row_test.go TestAuditRowNamesMoveInPlainList -->
<!-- test: internal/component/web/audit_row_order_test.go TestWebAuditRowNamesMoveInPlainList -->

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
