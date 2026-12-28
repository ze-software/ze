// Design: docs/architecture/config/change-file-structural-ops.md -- a change that does not fit the committed configuration is one kind of question
// Related: editor_commit_unfitting.go -- unfittingChanges
// Related: editor_save_notice.go -- SaveNotice
// Related: editor_commit_questions_test.go -- questionRefused, questionBothWays

package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const unfittingNotice = "As things stand now, the next commit is refused:\n"

// unfittingForced forces the commit, which has to be refused, and answers what
// is printed. It checks that no file changed, and that the text to validate is
// refused with the same question.
func unfittingForced(t *testing.T, ed *Editor, staged bool) string {
	t.Helper()
	files := []string{ed.originalPath, DraftPath(ed.originalPath), ChangePath(ed.originalPath, ed.session.User)}
	before := make(map[string]string, len(files))
	for _, path := range files {
		before[path] = noteStored(t, ed.store, path)
	}

	_, err := ed.CommitCandidate(true)
	asked := RefusedConflicts(err)
	require.NotEmpty(t, asked, "force does not pass a change that does not fit: %v", err)
	var result *CommitResult
	if staged {
		result, _, err = ed.CommitSessionCandidateForce(time.Now())
	} else {
		result, err = ed.CommitSessionForce()
	}
	require.NoError(t, err)
	assert.Equal(t, asked, result.Conflicts)
	assert.Zero(t, result.Applied)
	for _, path := range files {
		assert.Equal(t, before[path], noteStored(t, ed.store, path), "a refused commit writes nothing: %s", path)
	}
	return commitConflictsText(result.Conflicts)
}

// TestUnfittingChangeNoticeAndRefusal has an API session commit something that a
// saved change of the operator does not fit any more.
//
// VALIDATES: AC-33: each save goes through and tells about it, also one with
// nothing new to save. The commit is refused with the change, the cause and the
// discard that drops it, saved or not, and a forced one with the same text. That
// discard ends it. A setting in the same entry is asked about beside it.
// PREVENTS: a raw error with no way out, and a save that says nothing.
func TestUnfittingChangeNoticeAndRefusal(t *testing.T) {
	const target = "interface dummy target"
	move := func(verb, to string) func(t *testing.T) *Editor {
		return func(t *testing.T) *Editor {
			t.Helper()
			ed := savedReplayEditor(t)
			savedReuseMove(t, ed, verb, "target", to)
			return ed
		}
	}
	for _, tc := range []struct {
		name    string
		open    func(t *testing.T) *Editor
		commits string
		beside  string // The question about a setting, which force passes.
		unfit   string
		discard string
	}{{
		name: "a rename whose source is gone", open: move("rename", "moved"), commits: "delete " + target,
		unfit: "  STALE " + target + ": you=rename " + target + " to interface dummy moved, committed=rename source missing\n" +
			"    fix: discard " + target + " drops your changes there\n",
		discard: target,
	}, {
		name: "a copy whose source is gone", open: move("copy", "moved"), commits: "delete " + target,
		unfit: "  STALE interface dummy moved: you=copy " + target + " to interface dummy moved, committed=copy source missing\n" +
			"    fix: discard interface dummy moved drops your changes there\n",
		discard: "interface dummy moved",
	}, {
		name: "a copy whose new name is taken", open: move("copy", "moved"), commits: "set interface dummy moved mtu 1500",
		unfit: "  STALE interface dummy moved: you=copy " + target + " to interface dummy moved, committed=copy destination already exists\n" +
			"    fix: discard interface dummy moved drops your changes there\n",
		discard: "interface dummy moved",
	}, {
		name: "a deactivated setting in a removed term",
		open: func(t *testing.T) *Editor {
			t.Helper()
			return activationSession(t, "set "+activationSetting, "deactivate "+activationSetting)
		},
		commits: "delete " + activationTerm,
		beside:  activationRemoved,
		unfit: "  STALE " + activationSetting + ": you=deactivate " + activationSetting + ", committed=path removed\n" +
			"    fix: discard " + activationSetting + " drops your changes there\n",
		discard: activationSetting,
	}} {
		t.Run(tc.name, func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				ed := tc.open(t)
				require.NoError(t, noteSetRouter(ed, noteFirstRouter))
				assert.Empty(t, ed.SaveNotice(), "everything fits")
				staleAPICommit(t, ed, tc.commits)
				assert.Equal(t, staleHeading+tc.beside+tc.unfit, questionRefused(t, ed, staged), "typed")

				model, err := NewModel(ed, FilesystemAuthorityOperatorLocal)
				require.NoError(t, err)
				for _, save := range []string{"first save", "nothing new to save"} {
					result, err := model.dispatchCommand("save")
					require.NoError(t, err, save)
					assert.Equal(t, "Changes saved to draft", result.statusMessage, save)
					assert.Equal(t, unfittingNotice+tc.beside+tc.unfit, result.output, save)
				}

				assert.Equal(t, staleHeading+tc.beside+tc.unfit, questionRefused(t, ed, staged), "saved")
				assert.Equal(t, staleHeading+tc.unfit, unfittingForced(t, ed, staged))

				require.NoError(t, ed.DiscardSessionPath(strings.Fields(tc.discard)))
				assert.Empty(t, ed.SaveNotice())
				staleCommits(t, ed, staged)
			})
		})
	}
}

// TestUnfittingChangesAreAllNamed removes the sources of a rename and of a copy.
//
// VALIDATES: AC-33 for more than one change: one commit names both.
// PREVENTS: a second refusal after the operator followed the first.
func TestUnfittingChangesAreAllNamed(t *testing.T) {
	questionBothWays(t, func(t *testing.T, staged bool) {
		ed := savedReplayEditor(t)
		savedReuseMove(t, ed, "rename", "target", "moved")
		savedReuseMove(t, ed, "copy", "sibling", "spare")
		staleAPICommit(t, ed, "delete interface dummy target", "delete interface dummy sibling")
		for _, text := range []string{questionRefused(t, ed, staged), unfittingForced(t, ed, staged)} {
			assert.Equal(t, 1, strings.Count(text, "committed=rename source missing\n"), text)
			assert.Equal(t, 1, strings.Count(text, "committed=copy source missing\n"), text)
			assert.Contains(t, text, "fix: discard interface dummy target drops")
			assert.Contains(t, text, "fix: discard interface dummy spare drops")
			assert.NotContains(t, text, commitNowForce)
		}
	})
}

// TestForcedCommitRefusesRenameThatDoesNotFit forces two renames that a commit
// used to pass.
//
// VALIDATES: AC-33 with force: an entry that the session made and renamed does
// not replace the one that somebody committed at the new name, and a rename there
// and back beside a new entry does not hide that its source is gone.
// PREVENTS: a forced commit that merges into an entry of somebody else, and one
// that answers success for a change it left out.
func TestForcedCommitRefusesRenameThatDoesNotFit(t *testing.T) {
	t.Run("the new name of a created entry is taken", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := savedReplayEditor(t)
			draftRebuildSet(t, ed, "fresh", "mtu", "1500")
			savedReuseMove(t, ed, "rename", "fresh", "moved")
			staleAPICommit(t, ed, "set interface dummy moved description theirs")

			text := unfittingForced(t, ed, staged)
			assert.Contains(t, text, "STALE interface dummy moved: you=rename interface dummy fresh to interface dummy moved, "+
				"committed=rename destination already exists\n")
			assert.Contains(t, text, "fix: discard interface dummy moved drops your changes there\n")
			assert.Equal(t, map[string]string{"description": "theirs"},
				draftRebuildLeaves(t, ed, committedLoadTree(t, ed, ed.originalPath))["moved"])
		})
	})
	t.Run("there and back, beside a new entry", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := savedReplayEditor(t)
			require.NoError(t, ed.CreateEntry(savedReuseDummy("made")))
			savedReuseMove(t, ed, "rename", "target", "moved")
			draftMarkerSave(t, ed, 1)
			savedReuseMove(t, ed, "rename", "moved", "target")
			staleAPICommit(t, ed, "delete interface dummy target")

			text := unfittingForced(t, ed, staged)
			assert.Contains(t, text, "STALE interface dummy target: ")
			assert.Contains(t, text, "committed=rename source missing\n")
			assert.Contains(t, text, "fix: discard interface dummy target drops your changes there\n")
		})
	})
}

// TestSaveNoticeNamesColleaguesPendingEntry saves a setting in an entry that only
// a colleague's pending change makes.
//
// VALIDATES: AC-33, the notice for that question: each save has it, with the ways
// out of the commit. A value that both of them set is left to the commit.
// PREVENTS: an operator who learns only at the commit that the entry is not there.
func TestSaveNoticeNamesColleaguesPendingEntry(t *testing.T) {
	ed := savedReplayEditor(t)
	other := creationReviewOther(t, ed)
	draftRebuildSet(t, other, "fresh", "description", "theirs")
	draftRebuildSet(t, other, "target", "mtu", "1600")
	draftMarkerSave(t, other, 1)
	require.True(t, ed.LoadDraft())
	draftRebuildSet(t, ed, "fresh", "mtu", "1500")
	draftRebuildSet(t, ed, "target", "mtu", "1700")
	for range 2 {
		draftMarkerSave(t, ed, 1)
		assert.Equal(t, unfittingNotice+
			"commit refused: interface dummy fresh is a pending change of alice, "+
			"and your commit would publish it with your settings alone, before theirs\n"+
			"    + interface dummy fresh mtu 1500\n"+
			"    fix: commit now force publishes interface dummy fresh with that only, or "+
			"discard interface dummy fresh mtu drops it\n", ed.SaveNotice())
	}
}

// TestLiveQuestionNamesOwnLogin meets a pending change of another login of the
// same account.
//
// VALIDATES: AC-50, the wording: the question says "another login of yours".
// PREVENTS: an operator told that they are in their own way, by account name.
func TestLiveQuestionNamesOwnLogin(t *testing.T) {
	open := func(t *testing.T) *Editor {
		t.Helper()
		ed := savedReplayEditor(t)
		other, err := NewEditorWithStorage(ed.store, ed.originalPath)
		require.NoError(t, err)
		t.Cleanup(func() { other.Close() }) //nolint:errcheck,gosec // Best effort cleanup.
		other.SetSession(NewEditSession("thomas", "web"))
		draftRebuildSet(t, other, "target", "mtu", "1600")
		return ed
	}
	t.Run("a deletion", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := open(t)
			require.NoError(t, ed.DeleteByPath(savedReuseDummy("target")))
			text := questionRefused(t, ed, staged)
			assert.Contains(t, text, "commit refused: another login of yours has pending changes in interface dummy target, which you delete\n")
			assert.NotContains(t, text, "thomas")
		})
	})
	t.Run("one setting", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := open(t)
			draftRebuildSet(t, ed, "target", "mtu", "1500")
			text := questionRefused(t, ed, staged)
			assert.Contains(t, text, "LIVE interface dummy target mtu: you=1500, another login of yours=1600\n")
			assert.NotContains(t, text, "thomas")
		})
	})
}
