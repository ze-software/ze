// Design: docs/architecture/config/change-file-structural-ops.md -- what a reader, a notice and a resume make of the note of a commit
// Related: editor_settle.go -- publishedSessions, UnfinishedCommitNotice, restoreUnfinished
// Related: editor_resume.go -- joinedNote and refuseRunning
// Related: editor_commit_note_states_test.go -- the shared helpers

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// TestUnfinishedCommitNotices opens the editor over an unfinished commit and
// saves in it.
//
// VALIDATES: AC-41 (c): the session is told when it opens and at each save, a
// later login is told which session to resume, and nobody else is told.
// PREVENTS: a save that says nothing, so that the next commit is the first to
// mention a commit made long before.
func TestUnfinishedCommitNotices(t *testing.T) {
	store, _, configPath := noteStopStore(t, "versioned")
	ed := resumeAt(t, store, configPath, 1)
	noteSwap(t, ed)
	noteStopBeforeAnswer(t, ed)

	model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	model.OfferResume()
	assert.Contains(t, model.ViewportContent(), "An earlier commit of yours did not finish")
	for range 2 {
		result, err := model.dispatchCommand("save")
		require.NoError(t, err)
		assert.Equal(t, "Changes saved to draft", result.statusMessage)
		assert.Contains(t, result.output, "An earlier commit of yours did not finish")
		assert.Contains(t, result.output, "commit now force applies its changes")
	}

	later, err := NewModel(resumeAt(t, store, configPath, 2), FilesystemAuthorityOperatorLocal)
	require.NoError(t, err)
	later.OfferResume()
	assert.Contains(t, later.ViewportContent(), "The last commit of your earlier session")
	assert.Contains(t, later.editor.UnfinishedCommitNotice(), "Take its changes over with resume session "+ed.session.ID)

	bob := resumeSessionEditor(t, store, configPath, "bob", resumeEarlierStart)
	assert.Empty(t, bob.UnfinishedCommitNotice())
}

// TestPublishedChangesArePendingForNobody looks at a published commit before its
// cleanup, with the functions that only read. Every editor opens before the
// commit.
//
// VALIDATES: AC-40: no count, list, review, view or offer of a resume has the
// changes, in the session itself, a later login or a colleague's.
// PREVENTS: changes that look pending while the router uses them, and a resume
// that applies them again.
func TestPublishedChangesArePendingForNobody(t *testing.T) {
	store, _, configPath := noteStopStore(t, "versioned")
	ed := resumeAt(t, store, configPath, 1)
	later := resumeAt(t, store, configPath, 2)
	bob := resumeSessionEditor(t, store, configPath, "bob", resumeEarlierStart)
	noteSwap(t, ed)
	require.NoError(t, noteSetRouter(ed, noteFirstRouter))
	require.NoError(t, ed.SaveDraft())
	session := ed.session.ID
	require.NotEmpty(t, ed.PendingChanges(session))
	require.NotEmpty(t, ed.SessionChanges(session))
	require.NotEmpty(t, bob.PendingChanges(""))
	require.Contains(t, later.ResumableSessions(), session)
	noteStage(t, ed)
	notePublish(t, ed)
	require.Equal(t, noteHappened, noteStateNow(ed, session))
	before := noteStored(t, store, DraftPath(configPath))

	assert.Empty(t, ed.PendingChanges(session))
	assert.Empty(t, ed.PendingChanges(""))
	assert.Empty(t, bob.PendingChanges(""))
	assert.Empty(t, ed.SessionChanges(session))
	assert.Empty(t, bob.SessionChanges(""))
	assert.Empty(t, later.ResumableSessions())
	assert.Empty(t, ed.UnfinishedCommitNotice())

	guard, err := store.AcquireLock(configPath)
	require.NoError(t, err)
	review, reviewErr := ed.pendingReviewChanges(guard, nil)
	saved, savedErr := bob.readSavedDraft(guard)
	view, viewErr := bob.readPending(guard, saved, "thomas", "")
	require.NoError(t, guard.Release())
	require.NoError(t, reviewErr)
	assert.Empty(t, review)
	require.NoError(t, savedErr)
	require.NoError(t, viewErr)
	assert.False(t, view.saved.meta.HasSession(session), "the saved settings")
	assert.Empty(t, view.saved.record.Held, "the saved operations")
	assert.Empty(t, view.operations, "the operations of the change file")
	assert.Equal(t, before, noteStored(t, store, DraftPath(configPath)), "a reader writes nothing")
}

// TestPublishedFirstCommitLeavesNoBaseline reads the view of an account whose
// commit created the configuration and was not cleaned up.
//
// VALIDATES: the line that says the changes were made over no configuration is
// not in the view any more.
// PREVENTS: an editor that counts as changed, because a line of a published
// commit is left in its change file.
func TestPublishedFirstCommitLeavesNoBaseline(t *testing.T) {
	store, configPath := newAbsentStore(t)
	ed := openCreatingEditor(t, store, configPath, "alice")
	setHost(t, ed, "edge-one")
	noteStage(t, ed)
	notePublish(t, ed)
	require.NotEqual(t, config.ChangeBaselineExisting, resumeChangeFileBaseline(t, ed, ed.session.ID))

	guard, err := store.AcquireLock(configPath)
	require.NoError(t, err)
	saved, savedErr := ed.readSavedDraft(guard)
	view, viewErr := ed.readPending(guard, saved, "alice", "")
	require.NoError(t, guard.Release())
	require.NoError(t, savedErr)
	require.NoError(t, viewErr)
	assert.Empty(t, view.changes.BaselineSessions())
	assert.False(t, view.saved.meta.HasSession(ed.session.ID))
}

// TestPublishedCommitFinishedByNextLook refreshes the view, or resumes in a later
// login, after a commit that was published and not cleaned up.
//
// VALIDATES: AC-38: either one cleans up first, so it shows the committed names
// and has nothing pending.
// PREVENTS: a refresh or a resume that applies the renames a second time.
func TestPublishedCommitFinishedByNextLook(t *testing.T) {
	for _, resumes := range []bool{false, true} {
		t.Run(map[bool]string{false: "refresh", true: "resume"}[resumes], func(t *testing.T) {
			store, _, configPath := noteStopStore(t, "versioned")
			ed := resumeAt(t, store, configPath, 1)
			later := resumeAt(t, store, configPath, 2)
			noteSwap(t, ed)
			noteStage(t, ed)
			notePublish(t, ed)
			if resumes {
				ed = later
				require.NoError(t, ed.ResumeSession())
			} else {
				require.NoError(t, ed.RefreshCommittedView())
			}
			noteRequireClean(t, ed)
			assert.False(t, store.Exists(DraftPath(configPath)))
			assert.Equal(t, noteSwapped(), draftRebuildLeaves(t, ed, ed.tree))
		})
	}
}

// TestResumeCarriesUnfinishedNote resumes a session whose commit has no known
// end, alone or together with another that has changes.
//
// VALIDATES: AC-42, AC-41: the resuming session has the one note, and Ze asks it
// as it would have asked the other. With changes of one session the note still
// names the text to publish. With those of several it names none, because no
// text can then show that all of them are applied.
// PREVENTS: a resume that makes Ze forget the question, and changes that count
// as published because a part of them is.
func TestResumeCarriesUnfinishedNote(t *testing.T) {
	for _, several := range []bool{false, true} {
		t.Run(map[bool]string{false: "one session", true: "several"}[several], func(t *testing.T) {
			store, _, configPath := noteStopStore(t, "versioned")
			first := resumeAt(t, store, configPath, 1)
			noteSwap(t, first)
			noteStopBeforeAnswer(t, first)
			saved, noted := first.readNoted(store)
			require.True(t, noted)
			before, _ := saved.record.NoteOf(first.session.ID)
			if several {
				second := resumeAt(t, store, configPath, 2)
				setHost(t, second, "thomas-edge")
				require.NoError(t, second.SaveDraft())
			}

			ed := resumeAt(t, store, configPath, 3)
			require.NoError(t, ed.ResumeSession())
			saved, noted = ed.readNoted(store)
			require.True(t, noted)
			require.Len(t, saved.record.Publishing, 1)
			note, found := saved.record.NoteOf(ed.session.ID)
			require.True(t, found)
			replaced, _ := before.Replaced()
			carried, _ := note.Replaced()
			assert.Equal(t, replaced, carried)
			published, named := note.Published()
			assert.Equal(t, !several, named)
			if !several {
				want, _ := before.Published()
				assert.Equal(t, want, published)
			}
			assert.Contains(t, ed.UnfinishedCommitNotice(), "An earlier commit of yours did not finish.")
			noteFinish(t, ed, noteNeither, true)
		})
	}
}

// TestUnfinishedCommitOfAnotherOrigin has the account of an unfinished commit
// work from another place.
//
// VALIDATES: AC-41, AC-42: a resume there leaves the note and the changes with
// the session that has them, and an edit and a commit are not refused.
// PREVENTS: a browser that is held up by a terminal session, and one that takes
// its changes.
func TestUnfinishedCommitOfAnotherOrigin(t *testing.T) {
	store, _, configPath := noteStopStore(t, "versioned")
	first := resumeAt(t, store, configPath, 1)
	noteSwap(t, first)
	noteStopBeforeAnswer(t, first)
	saved, noted := first.readNoted(store)
	require.True(t, noted)
	notes := saved.record.Publishing

	web, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = web.Close() })
	web.SetSession(NewEditSession("thomas", "web"))
	require.NoError(t, web.ResumeSession())
	assert.Empty(t, web.UnfinishedCommitNotice())
	require.NoError(t, noteSetRouter(web, noteSecondRouter))
	result, err := noteCommit(t, web, false)
	require.NoError(t, err)
	assert.Equal(t, 1, result.Applied)

	noteRequireCommitted(t, web, noteUnswapped(), noteSecondRouter)
	saved, noted = first.readNoted(store)
	require.True(t, noted)
	assert.Equal(t, notes, saved.record.Publishing)
	assert.Equal(t, noteNeither, noteStateNow(first, first.session.ID))
}

// TestUnfinishedBaselineKeepsItsOrigin has a terminal session of alice edit
// after her browser session created a configuration that was replaced since. The
// cleanup had taken the browser's line out of the change file.
//
// VALIDATES: the line comes back under the browser session, whose changes it is
// about.
// PREVENTS: a line under a session that does not exist, so that the changes of
// the browser forget that they were made over no configuration.
func TestUnfinishedBaselineKeepsItsOrigin(t *testing.T) {
	base, configPath := newAbsentStore(t)
	store := &resumeStopStore{Storage: base, counts: func(path string) bool { return path == DraftPath(configPath) }}
	browser := openCreatingEditor(t, store, configPath, "alice")
	setHost(t, browser, "edge-one")
	content := noteStage(t, browser)
	notePublish(t, browser)
	store.writes, store.stop = 0, 1
	require.ErrorIs(t, browser.MarkCommittedContent(content), errResumeStopped)
	store.stop = 0
	createConfig(t, store, configPath, bobConfig)
	require.Equal(t, noteNeither, noteStateNow(browser, browser.session.ID))
	require.Equal(t, config.ChangeBaselineExisting, resumeChangeFileBaseline(t, browser, browser.session.ID))

	terminal := resumeSessionEditor(t, store, configPath, "alice", resumeEarlierStart)
	require.NoError(t, terminal.CreateEntry(savedReuseDummy("alice-lo")))

	assert.NotEqual(t, config.ChangeBaselineExisting, resumeChangeFileBaseline(t, terminal, browser.session.ID))
}

// TestPublishedChangeHoldsNoColleagueRename renames an entry in which a
// colleague has a published setting that still waits for its cleanup.
//
// VALIDATES: the changes of a published commit are pending for nobody, so the
// check of a rename for the settings of others does not count them.
// PREVENTS: a rename refused over a change that is in the configuration already.
func TestPublishedChangeHoldsNoColleagueRename(t *testing.T) {
	store, _, configPath := noteStopStore(t, "versioned")
	ed := resumeAt(t, store, configPath, 1)
	other := creationReviewOther(t, ed)
	require.NoError(t, ed.SetValue([]string{"interface", "dummy", "target"}, "mtu", "1450"))
	noteStage(t, ed)
	require.Error(t, other.RenameListEntry([]string{"interface"}, "dummy", "target", []string{"moved"}),
		"the setting is pending while the commit runs")
	notePublish(t, ed)
	require.NoError(t, other.RefreshCommittedView())
	require.NoError(t, other.RenameListEntry([]string{"interface"}, "dummy", "target", []string{"moved"}))
}
