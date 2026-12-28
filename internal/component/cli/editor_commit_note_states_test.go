// Design: docs/architecture/config/change-file-structural-ops.md -- what a session may do beside a commit that runs, was refused, or has no known end
// Related: editor_settle.go -- the states, the refusals and the notices
// Related: editor_publishing_note.go -- SettleFailedCommit
// Related: editor_commit_note_test.go -- the shared helpers, and a commit that stopped at one of its writes
// Related: editor_commit_note_readers_test.go -- what a reader and a resume make of a note

package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// noteStage stages the changes of ed, and answers the staged text.
func noteStage(t *testing.T, ed *Editor) string {
	t.Helper()
	result, content, err := ed.CommitSessionCandidate(time.Now())
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	return content
}

// notePublish has the daemon publish what is staged.
func notePublish(t *testing.T, ed *Editor) {
	t.Helper()
	require.NoError(t, storage.PromoteCandidate(ed.store, ed.originalPath))
}

// noteRollback puts the seed back, which is the text that the commit replaced.
func noteRollback(t *testing.T, ed *Editor) {
	t.Helper()
	createConfig(t, ed.store, ed.originalPath, savedReplaySeed)
}

// noteStopBeforeAnswer stages the changes of ed. The candidate then goes, and
// nobody reports why: the daemon stopped, and ze started again.
func noteStopBeforeAnswer(t *testing.T, ed *Editor) {
	t.Helper()
	noteStage(t, ed)
	require.NoError(t, storage.ClearCandidate(ed.store, ed.originalPath))
	require.Equal(t, noteNeither, noteStateNow(ed, ed.session.ID))
}

// noteCandidate answers the staged text, and nothing when none is staged.
func noteCandidate(t *testing.T, ed *Editor) string {
	t.Helper()
	data, _, staged, err := storage.ReadCandidateConfig(ed.store, ed.originalPath)
	require.NoError(t, err)
	if !staged {
		return ""
	}
	return string(data)
}

// TestCommitNoteStates answers a commit that nobody can tell the end of, with
// force, with a discard, or with a discard of one change after the other.
//
// VALIDATES: AC-41 (c): the cases are one to the operator. An edit is refused,
// and so is `commit now`, which lists the changes. A save succeeds, says the
// same again, and the draft shows the saved setting and none of the renames.
// Force applies all of the changes to the configuration as it is now, a discard
// leaves that configuration as it is, and the session then works as before.
// PREVENTS: changes applied a second time without a question, a forced commit
// that has the settings and not the renames, and a session that stays refused.
func TestCommitNoteStates(t *testing.T) {
	unfinished := []struct {
		name string
		stop func(t *testing.T, ed *Editor, stopping *resumeStopStore)
	}{
		{"not published", func(t *testing.T, ed *Editor, _ *resumeStopStore) {
			t.Helper()
			noteStopBeforeAnswer(t, ed)
		}},
		{"not published, and a colleague committed since", func(t *testing.T, ed *Editor, _ *resumeStopStore) {
			t.Helper()
			noteStopBeforeAnswer(t, ed)
			bob := resumeSessionEditor(t, ed.store, ed.originalPath, "bob", resumeEarlierStart)
			setHost(t, bob, "bob-edge")
			_, err := noteCommit(t, bob, false)
			require.NoError(t, err)
		}},
		{"published, no file cleaned, rolled back", func(t *testing.T, ed *Editor, _ *resumeStopStore) {
			t.Helper()
			noteStage(t, ed)
			notePublish(t, ed)
			noteRollback(t, ed)
		}},
		{"published, change file cleaned, rolled back", func(t *testing.T, ed *Editor, stopping *resumeStopStore) {
			t.Helper()
			content := noteStage(t, ed)
			notePublish(t, ed)
			all := stopping.counts
			stopping.counts = func(path string) bool { return path == DraftPath(ed.originalPath) }
			stopping.writes, stopping.stop = 0, 1
			require.ErrorIs(t, ed.MarkCommittedContent(content), errResumeStopped)
			stopping.counts, stopping.stop = all, 0
			require.Empty(t, noteStored(t, ed.store, ChangePath(ed.originalPath, "thomas")))
			noteRollback(t, ed)
		}},
	}
	answers := []struct {
		name   string
		forced bool
		answer func(t *testing.T, ed *Editor)
	}{
		{"force", true, func(t *testing.T, ed *Editor) {
			t.Helper()
			result, err := ed.CommitSessionForce()
			require.NoError(t, err)
			require.Empty(t, result.Conflicts)
			require.Empty(t, result.Warnings)
		}},
		{"discard all", false, func(t *testing.T, ed *Editor) {
			t.Helper()
			require.NoError(t, ed.DiscardSessionPath(nil))
		}},
		{"discard each", false, func(t *testing.T, ed *Editor) {
			t.Helper()
			require.NoError(t, ed.DiscardSessionPath([]string{"bgp", "router-id"}))
			require.Equal(t, noteNeither, noteStateNow(ed, ed.session.ID), "the renames are left")
			for _, name := range []string{"middle", "target", "sibling"} {
				require.NoError(t, ed.DiscardSessionPath(savedReuseDummy(name)))
			}
		}},
	}
	for _, tc := range unfinished {
		for _, saves := range []bool{false, true} {
			for _, then := range answers {
				t.Run(tc.name+map[bool]string{false: "/", true: "/saved, "}[saves]+then.name, func(t *testing.T) {
					store, stopping, configPath := noteStopStore(t, "versioned")
					ed := resumeAt(t, store, configPath, 1)
					noteSwap(t, ed)
					require.NoError(t, noteSetRouter(ed, noteFirstRouter))
					tc.stop(t, ed, stopping)
					require.Equal(t, noteNeither, noteStateNow(ed, ed.session.ID))
					committed := readActive(t, store, configPath)

					assert.Contains(t, ed.UnfinishedCommitNotice(), "An earlier commit of yours did not finish.")
					err := noteSetRouter(ed, noteSecondRouter)
					require.ErrorContains(t, err, "so this edit was not recorded")
					require.ErrorContains(t, err, "commit now force, or discard all")
					if saves {
						require.NoError(t, ed.SaveDraft())
						assert.Contains(t, ed.UnfinishedCommitNotice(), "An earlier commit of yours did not finish.")
						require.Equal(t, noteNeither, noteStateNow(ed, ed.session.ID))
						draftRebuildRequire(t, ed, noteUnswapped())
						assert.Contains(t, savedDraftSettings(savedDraftText(t, ed)), noteFirstRouter)
						assert.Equal(t, noteUnswapped(), draftRebuildLeaves(t, ed, ed.tree), "screen")
					}
					_, err = ed.CommitSession()
					require.ErrorContains(t, err, "an earlier commit of yours did not finish, so nothing was committed")
					for _, listed := range []string{"These changes may already have been applied", "router-id", noteFirstRouter, "sibling", "target"} {
						assert.ErrorContains(t, err, listed)
					}
					require.Equal(t, committed, readActive(t, store, configPath), "nothing was committed")

					then.answer(t, ed)
					names, router := noteUnswapped(), noteSeedRouter
					if then.forced {
						names, router = noteSwapped(), noteFirstRouter
					} else {
						assert.Equal(t, committed, readActive(t, store, configPath), "a discard publishes nothing")
					}
					noteRequireCommitted(t, ed, names, router)
					noteRequireClean(t, ed)
					assert.Empty(t, ed.UnfinishedCommitNotice())
					assert.False(t, store.Exists(DraftPath(configPath)))

					require.NoError(t, noteSetRouter(ed, noteSecondRouter))
					result, err := noteCommit(t, ed, true)
					require.NoError(t, err)
					assert.Equal(t, 1, result.Applied)
					noteRequireCommitted(t, ed, names, noteSecondRouter)
				})
			}
		}
	}
}

// TestCommitForcedOverUnfinishedNamesWhatDoesNotFit forces a commit whose
// renamed entry is gone from the configuration.
//
// VALIDATES: AC-41 (c): the forced commit is refused, and names the `discard`
// that drops the change which does not fit. The changes and the question stay.
// PREVENTS: a refusal that leaves the operator with no command to type.
func TestCommitForcedOverUnfinishedNamesWhatDoesNotFit(t *testing.T) {
	store, _, configPath := noteStopStore(t, "versioned")
	ed := resumeAt(t, store, configPath, 1)
	noteSwap(t, ed)
	noteStopBeforeAnswer(t, ed)
	const target = "dummy target { description original; mtu 1400; unit gone {} }"
	require.Contains(t, savedReplaySeed, target)
	createConfig(t, store, configPath, strings.Replace(savedReplaySeed, target, "", 1))

	_, err := ed.CommitSessionForce()
	require.ErrorContains(t, err, "does not fit the configuration as it is now, so nothing was committed")
	assert.ErrorContains(t, err, "discard interface dummy target")
	assert.Equal(t, noteNeither, noteStateNow(ed, ed.session.ID))
	assert.NotEmpty(t, ed.PendingChanges(ed.session.ID))
}

// TestCommitRefusedAsksNothing has the daemon refuse a staged commit, and the
// store the write of a direct one. The daemon clears the candidate that it
// refuses before it answers, or leaves that to the editor.
//
// VALIDATES: AC-41 (a): the answer is the cause. The changes stay pending with
// no note, so the next commit publishes them without a question, and a discard
// drops them.
// PREVENTS: Ze asking about a commit that it knows did not happen.
func TestCommitRefusedAsksNothing(t *testing.T) {
	refusals := []struct {
		name   string
		staged bool
		refuse func(t *testing.T, ed *Editor, stopping *resumeStopStore)
	}{
		{"daemon cleared the candidate", true, func(t *testing.T, ed *Editor, _ *resumeStopStore) {
			t.Helper()
			noteStage(t, ed)
			require.NoError(t, storage.ClearCandidate(ed.store, ed.originalPath))
			_, err := ed.SettleFailedCommit(errDaemonRefused)
			require.ErrorIs(t, err, errDaemonRefused)
		}},
		{"daemon left the candidate", true, func(t *testing.T, ed *Editor, _ *resumeStopStore) {
			t.Helper()
			noteStage(t, ed)
			_, err := ed.SettleFailedCommit(errDaemonRefused)
			require.ErrorIs(t, err, errDaemonRefused)
		}},
		{"store", false, func(t *testing.T, ed *Editor, stopping *resumeStopStore) {
			t.Helper()
			all := stopping.counts
			stopping.counts = func(path string) bool { return path == ed.originalPath }
			stopping.writes, stopping.stop = 0, 1
			_, err := ed.CommitSession()
			require.ErrorIs(t, err, errResumeStopped)
			stopping.counts, stopping.stop = all, 0
		}},
	}
	for _, tc := range refusals {
		for _, discards := range []bool{false, true} {
			t.Run(tc.name+map[bool]string{false: "/commits again", true: "/discards"}[discards], func(t *testing.T) {
				store, stopping, configPath := noteStopStore(t, "file")
				ed := resumeAt(t, store, configPath, 1)
				noteSwap(t, ed)
				tc.refuse(t, ed, stopping)

				assert.Empty(t, noteCandidate(t, ed))
				assert.False(t, config.MayHoldPublishingNote([]byte(savedDraftText(t, ed))))
				assert.Empty(t, ed.UnfinishedCommitNotice())
				assert.NotEmpty(t, ed.PendingChanges(ed.session.ID))
				noteRequireCommitted(t, ed, noteUnswapped(), noteSeedRouter)
				if discards {
					require.NoError(t, ed.DiscardSessionPath(nil))
					noteRequireClean(t, ed)
					return
				}
				noteFinish(t, ed, noteNone, tc.staged)
			})
		}
	}
}

// TestCommitRunningRefuses leaves a staged commit without an answer, and has
// every action of its session, of a login two days later and of a colleague
// meet it.
//
// VALIDATES: AC-41 (b), A-12: an edit, a save, a commit, a discard and a resume
// are refused with "your commit is still being applied" and write nothing, and
// so is `discard session` of a colleague. A colleague's save is not refused, and
// the draft shows the changes. The time that passed plays no part. The
// refusal ends with the answer of the daemon, or when ze starts again.
// PREVENTS: changes taken away under a commit that the daemon applies, and a
// session refused for ever.
func TestCommitRunningRefuses(t *testing.T) {
	for _, answered := range []bool{true, false} {
		t.Run(map[bool]string{true: "daemon answers", false: "daemon stops"}[answered], func(t *testing.T) {
			store, _, configPath := noteStopStore(t, "versioned")
			ed := resumeAt(t, store, configPath, 1)
			later := resumeAt(t, store, configPath, 49)
			bob := resumeSessionEditor(t, store, configPath, "bob", resumeEarlierStart.Add(3*time.Hour))
			noteSwap(t, ed)
			content := noteStage(t, ed)
			require.Equal(t, noteRunning, noteStateNow(ed, ed.session.ID))
			draft := noteStored(t, store, DraftPath(configPath))
			filed := noteStored(t, store, ChangePath(configPath, "thomas"))

			for action, act := range map[string]func() error{
				"edit":            func() error { return noteSetRouter(ed, noteSecondRouter) },
				"save":            ed.SaveDraft,
				"commit":          func() error { _, err := ed.CommitSession(); return err },
				"forced commit":   func() error { _, err := ed.CommitSessionForce(); return err },
				"discard all":     func() error { return ed.DiscardSessionPath(nil) },
				"discard path":    func() error { return ed.DiscardSessionPath([]string{"interface"}) },
				"resume":          later.ResumeSession,
				"resume named":    func() error { return later.ResumeSessionChanges(ed.session.ID) },
				"discard session": func() error { return bob.DiscardOtherSession(ed.session.ID) },
			} {
				err := act()
				require.ErrorIs(t, err, errCommitRunning, action)
				assert.ErrorContains(t, err, "is still being applied", action)
				assert.Equal(t, draft, noteStored(t, store, DraftPath(configPath)), "%s wrote the draft", action)
				assert.Equal(t, filed, noteStored(t, store, ChangePath(configPath, "thomas")), "%s wrote the change file", action)
			}
			assert.Equal(t, content, noteCandidate(t, ed))
			assert.Empty(t, ed.UnfinishedCommitNotice(), "a commit that runs is no unfinished one")

			setHost(t, bob, "bob-edge")
			require.NoError(t, bob.SaveDraft())
			draftRebuildRequire(t, ed, noteSwapped())

			if !answered {
				require.NoError(t, storage.ClearCandidate(store, configPath))
				noteFinish(t, ed, noteNeither, true)
				return
			}
			notePublish(t, ed)
			require.NoError(t, ed.MarkCommittedContent(content))
			noteRequireClean(t, ed)
			noteFinish(t, ed, noteHappened, true)
		})
	}
}

// TestDiscardSessionOfUnfinishedCommit types `discard session` for a session
// whose commit was published, or has no known end.
//
// VALIDATES: AC-41: the changes and the note of that session go, and the
// committed configuration stays as it is.
// PREVENTS: a note that outlives the changes it is of, and published changes
// that their owner is told were discarded.
func TestDiscardSessionOfUnfinishedCommit(t *testing.T) {
	for _, published := range []bool{true, false} {
		t.Run(map[bool]string{true: "published", false: "no known end"}[published], func(t *testing.T) {
			store, _, configPath := noteStopStore(t, "versioned")
			ed := resumeAt(t, store, configPath, 1)
			bob := resumeSessionEditor(t, store, configPath, "bob", resumeEarlierStart)
			noteSwap(t, ed)
			names := noteUnswapped()
			if published {
				names = noteSwapped()
				noteStage(t, ed)
				notePublish(t, ed)
			} else {
				noteStopBeforeAnswer(t, ed)
			}

			require.NoError(t, bob.DiscardOtherSession(ed.session.ID))
			noteRequireCommitted(t, bob, names, noteSeedRouter)
			assert.Empty(t, noteStored(t, store, ChangePath(configPath, "thomas")))
			assert.False(t, store.Exists(DraftPath(configPath)))
			if published {
				assert.False(t, store.Exists(DiscardNoticePath(configPath, "thomas")), "nothing was discarded")
			}
		})
	}
}

// TestFailedCommitLeavesOtherCandidate has a commit fail while the candidate of
// a colleague is staged.
//
// VALIDATES: R-9, A-12: whichever way the commit fails, the candidate of the
// colleague stays, and the failed commit leaves no note of its own.
// PREVENTS: a colleague's commit that disappears while the daemon applies it.
func TestFailedCommitLeavesOtherCandidate(t *testing.T) {
	store, _, configPath := noteStopStore(t, "versioned")
	ed := resumeAt(t, store, configPath, 1)
	bob := resumeSessionEditor(t, store, configPath, "bob", resumeEarlierStart)
	noteSwap(t, ed)
	noteStage(t, ed)
	require.NoError(t, storage.ClearCandidate(store, configPath))
	setHost(t, bob, "bob-edge")
	theirs := noteStage(t, bob)

	_, err := ed.SettleFailedCommit(errDaemonRefused)
	require.ErrorIs(t, err, errDaemonRefused)
	require.Equal(t, theirs, noteCandidate(t, ed), "the answer to an earlier commit")

	ed.SetReloadNotifier(func() error { return errDaemonRefused })
	require.ErrorIs(t, ed.notifyReloadWithOrigin(true, sourceaccess.LocalCommitOrigin()), errDaemonRefused)
	require.Equal(t, theirs, noteCandidate(t, ed), "the reload that failed")

	_, _, err = ed.CommitSessionCandidate(time.Now())
	require.ErrorIs(t, err, storage.ErrCandidateExists)
	assert.Equal(t, theirs, noteCandidate(t, ed), "the commit that could not stage")
	assert.Equal(t, noteNone, noteStateNow(ed, ed.session.ID))
	assert.Equal(t, noteRunning, noteStateNow(ed, bob.session.ID))
	assert.NotEmpty(t, ed.PendingChanges(ed.session.ID))
}

// TestForcedCommitRefusedAsksAgain forces a commit over an unfinished one, and
// the daemon refuses it.
//
// VALIDATES: AC-41 (c): the note of the unfinished commit comes back as it was,
// so the next commit asks again.
// PREVENTS: a refusal that makes Ze forget that the changes may already have
// been applied.
func TestForcedCommitRefusedAsksAgain(t *testing.T) {
	store, _, configPath := noteStopStore(t, "versioned")
	ed := resumeAt(t, store, configPath, 1)
	noteSwap(t, ed)
	noteStopBeforeAnswer(t, ed)
	saved, noted := ed.readNoted(store)
	require.True(t, noted)
	earlier, _ := saved.record.NoteOf(ed.session.ID)

	// A colleague commits, so the two commits publish different texts.
	other := creationReviewOther(t, ed)
	require.NoError(t, noteSetRouter(other, noteSecondRouter))
	_, err := other.CommitSession()
	require.NoError(t, err)
	_, _, err = ed.CommitSessionCandidateForce(time.Now())
	require.NoError(t, err)
	saved, noted = ed.readNoted(store)
	require.True(t, noted)
	staged, _ := saved.record.NoteOf(ed.session.ID)
	require.NotEqual(t, earlier, staged)
	_, err = ed.SettleFailedCommit(errDaemonRefused)
	require.ErrorIs(t, err, errDaemonRefused)

	saved, noted = ed.readNoted(store)
	require.True(t, noted, "the note of the unfinished commit is gone")
	again, _ := saved.record.NoteOf(ed.session.ID)
	assert.Equal(t, earlier, again)
	_, err = ed.CommitSession()
	require.ErrorContains(t, err, "an earlier commit of yours did not finish")
}

// TestArtifactCandidateIsNoRunningCommit leaves a candidate in a store that no
// daemon uses.
//
// VALIDATES: AC-41 (b), the artifact: an editor that opens on the store takes
// the commit for one with no known end, so it shows none of its renames, and a
// save and a discard work beside the candidate.
// PREVENTS: a session told to wait for a daemon that is not there.
func TestArtifactCandidateIsNoRunningCommit(t *testing.T) {
	store, _, configPath := noteStopStore(t, "versioned")
	ed, err := NewOfflineSessionEditor(store, configPath, "thomas")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ed.Close() })
	noteSwap(t, ed)
	noteStage(t, ed)

	opened, err := NewOfflineSessionEditor(store, configPath, "thomas")
	require.NoError(t, err)
	t.Cleanup(func() { _ = opened.Close() })
	assert.Equal(t, noteUnswapped(), draftRebuildLeaves(t, opened, opened.tree))

	require.Equal(t, noteNeither, noteStateNow(ed, ed.session.ID))
	require.NoError(t, ed.SaveDraft())
	require.NoError(t, ed.DiscardSessionPath(nil))
	noteRequireClean(t, ed)
	noteRequireCommitted(t, ed, noteUnswapped(), noteSeedRouter)
}

// TestArtifactCommitOverLeftCandidate commits in a store that no daemon uses,
// and in which an earlier commit stopped after it staged its candidate.
//
// VALIDATES: AC-41, the artifact: `commit now force`, which the refusal names,
// goes through and applies the swap once. The next commit asks nothing.
// PREVENTS: a backup that refuses every commit, because a candidate stays in it
// that no daemon ever clears.
func TestArtifactCommitOverLeftCandidate(t *testing.T) {
	store, _, configPath := noteStopStore(t, "versioned")
	stopped, err := NewOfflineSessionEditor(store, configPath, "thomas")
	require.NoError(t, err)
	t.Cleanup(func() { _ = stopped.Close() })
	noteSwap(t, stopped)
	noteStage(t, stopped)

	ed, err := NewOfflineSessionEditor(store, configPath, "thomas")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ed.Close() })
	require.NoError(t, ed.ResumeSession())
	_, _, err = ed.CommitSessionCandidate(time.Now())
	require.ErrorContains(t, err, "an earlier commit of yours did not finish")
	_, content, err := ed.CommitSessionCandidateForce(time.Now())
	require.NoError(t, err)
	notePublish(t, ed)
	require.NoError(t, ed.MarkCommittedContent(content))
	noteRequireClean(t, ed)
	noteRequireCommitted(t, ed, noteSwapped(), noteSeedRouter)

	require.NoError(t, noteSetRouter(ed, noteSecondRouter))
	noteStage(t, ed)
}
