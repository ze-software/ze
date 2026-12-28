// Design: docs/architecture/config/change-file-structural-ops.md -- what a commit asks before it validates or saves
// Related: editor_commit_questions.go -- commitQuestions, refusedQuestions
// Related: editor_draft_rebuild_test.go -- the same examples, as far as the save
// Related: conflicts_text_test.go -- the printer, and the fixes

package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// questionColleague is the account of creationReviewOther.
const questionColleague = "alice"

// questionBothWays runs test with a direct commit and with a staged one.
func questionBothWays(t *testing.T, test func(t *testing.T, staged bool)) {
	t.Helper()
	for name, staged := range map[string]bool{"direct": false, "staged": true} {
		t.Run(name, func(t *testing.T) { test(t, staged) })
	}
}

// questionRefused commits without force and answers what is printed. It checks
// that the refused commit changed no file, and that the text to validate is
// refused with the same question.
func questionRefused(t *testing.T, ed *Editor, staged bool) string {
	t.Helper()
	files := []string{
		ed.originalPath, DraftPath(ed.originalPath),
		ChangePath(ed.originalPath, ed.session.User), ChangePath(ed.originalPath, questionColleague),
	}
	before := make(map[string]string, len(files))
	for _, path := range files {
		before[path] = noteStored(t, ed.store, path)
	}

	_, err := ed.CommitCandidate(false)
	asked := RefusedConflicts(err)
	require.NotEmpty(t, asked, "the question comes before the validation: %v", err)
	var result *CommitResult
	if staged {
		result, _, err = ed.CommitSessionCandidate(time.Now())
	} else {
		result, err = ed.CommitSession()
	}
	require.NoError(t, err)
	require.NotEmpty(t, result.Conflicts)
	assert.Zero(t, result.Applied)
	assert.Equal(t, asked, result.Conflicts)
	for _, path := range files {
		assert.Equal(t, before[path], noteStored(t, ed.store, path), "a refused commit writes nothing: %s", path)
	}
	return commitConflictsText(result.Conflicts)
}

// questionForced forces the commit, and answers what is committed then.
func questionForced(t *testing.T, ed *Editor, staged bool) *config.Tree {
	t.Helper()
	_, err := ed.CommitCandidate(true)
	require.NoError(t, err)
	if !staged {
		result, err := ed.CommitSessionForce()
		require.NoError(t, err)
		require.Empty(t, result.Conflicts)
		require.Empty(t, result.Warnings)
		return committedLoadTree(t, ed, ed.originalPath)
	}
	result, content, err := ed.CommitSessionCandidateForce(time.Now())
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	require.NoError(t, storage.PromoteCandidate(ed.store, ed.originalPath))
	require.NoError(t, ed.MarkCommittedContent(content))
	return committedLoadTree(t, ed, ed.originalPath)
}

// questionLeft answers what a colleague still has pending after a forced commit
// of forcer. The colleague's editor shows the notice first, as its next look at
// the draft does, and that is when its view follows the stored files.
func questionLeft(t *testing.T, colleague *Editor, forcer, taken string) []string {
	t.Helper()
	notice := colleague.TakeDiscardNotice()
	assert.Contains(t, notice, taken)
	assert.Contains(t, notice, "discarded by "+forcer)
	return pendingKinds(colleague, colleague.session.ID)
}

// TestDeleteKeepsColleagueEditCommit commits the deletion of an entry in which a
// colleague has a change, saved or not, and a change in an entry that the
// colleague deletes.
//
// VALIDATES: AC-34, the commit: it is refused before anything is saved, names the
// colleague and the entry, and lists the change. Forced, it drops that change
// with a notice, and keeps the colleague's other change.
// PREVENTS: a colleague's work that disappears with an entry you delete, and an
// entry that comes back with your setting alone.
func TestDeleteKeepsColleagueEditCommit(t *testing.T) {
	target := savedReuseDummy("target")
	for _, saved := range []bool{false, true} {
		t.Run(map[bool]string{false: "typed", true: "saved"}[saved], func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				ed := savedReplayEditor(t)
				other := creationReviewOther(t, ed)
				draftRebuildSet(t, other, "target", "mtu", "1600")
				draftRebuildSet(t, other, "sibling", "mtu", "1310")
				if saved {
					draftMarkerSave(t, other, 1)
				}
				require.NoError(t, ed.DeleteByPath(target))

				assert.Equal(t, "Commit blocked by conflicts:\n"+
					"commit refused: alice has pending changes in interface dummy target, which you delete\n"+
					"    - interface dummy target mtu 1400\n"+
					"    + interface dummy target mtu 1600\n"+
					"    fix: commit now force applies your change and discards theirs, or "+
					"discard interface dummy target drops your changes there\n", questionRefused(t, ed, staged))

				tree := questionForced(t, ed, staged)
				assert.Equal(t, draftMarkerWant{"sibling": draftRebuildSibling()}, draftRebuildLeaves(t, ed, tree))
				assert.Equal(t, []string{"set interface dummy sibling mtu"},
					questionLeft(t, other, "thomas", "interface dummy target mtu"))
			})
		})
		t.Run("colleague deletes, "+map[bool]string{false: "typed", true: "saved"}[saved], func(t *testing.T) {
			questionBothWays(t, func(t *testing.T, staged bool) {
				ed := savedReplayEditor(t)
				other := creationReviewOther(t, ed)
				draftRebuildSet(t, ed, "target", "mtu", "1600")
				require.NoError(t, other.DeleteByPath(target))
				draftRebuildSet(t, other, "sibling", "mtu", "1310")
				if saved {
					draftMarkerSave(t, other, 1)
				}

				assert.Equal(t, "Commit blocked by conflicts:\n"+
					"commit refused: you have pending changes in interface dummy target, which alice deletes\n"+
					"    - interface dummy target\n"+
					"    - interface dummy target mtu 1400\n"+
					"    + interface dummy target mtu 1600\n"+
					"    fix: commit now force applies your change and discards theirs, or "+
					"discard interface dummy target mtu drops your changes there\n", questionRefused(t, ed, staged))

				tree := questionForced(t, ed, staged)
				assert.Equal(t, draftMarkerWant{
					"sibling": draftRebuildSibling(), "target": {"description": "original", "mtu": "1600"},
				}, draftRebuildLeaves(t, ed, tree))
				assert.Equal(t, []string{"set interface dummy sibling mtu"},
					questionLeft(t, other, "thomas", "interface dummy target"))
			})
		})
	}
}

// TestRenameKeepsColleagueLeafCommit commits beside a rename of another account.
// Neither editor looked at the draft since the other one saved.
//
// VALIDATES: AC-48, (a) to (c): each commit is refused, names the other user and
// lists the changes. Forced, it publishes the changes of the one who commits, and
// what the other had at both names goes with a notice.
// PREVENTS: a commit that misses a change which its editor has not seen, and a
// new name that is published with one setting and no warning.
func TestRenameKeepsColleagueLeafCommit(t *testing.T) {
	const renames = "thomas renames interface dummy sibling to interface dummy moved, and you have pending changes in "
	open := func(t *testing.T) (ed, other *Editor) {
		t.Helper()
		ed = savedReplayEditor(t)
		other = creationReviewOther(t, ed)
		savedReuseMove(t, ed, "rename", "sibling", "moved")
		draftRebuildSet(t, ed, "moved", "description", "mine")
		return ed, other
	}
	atOldName := func(t *testing.T) (ed, other *Editor) {
		t.Helper()
		ed, other = open(t)
		draftRebuildSet(t, other, "sibling", "mtu", "1600")
		draftMarkerSave(t, other, 1)
		draftMarkerSave(t, ed, 1)
		return ed, other
	}
	t.Run("a, the colleague commits", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed, other := atOldName(t)
			text := questionRefused(t, other, staged)
			assert.Contains(t, text, "commit refused: "+renames+"interface dummy sibling\n")
			assert.Contains(t, text, "    ~ rename interface dummy sibling to interface dummy moved\n")
			assert.Contains(t, text, "    + interface dummy moved description mine\n", "it goes with the rename")
			assert.Contains(t, text, "    + interface dummy sibling mtu 1600\n")
			assert.Contains(t, text, "or discard interface dummy sibling mtu drops your changes there\n")

			tree := questionForced(t, other, staged)
			assert.Equal(t, draftMarkerWant{
				"sibling": {"description": "untouched", "mtu": "1600"}, "target": draftRebuildTarget(),
			}, draftRebuildLeaves(t, other, tree))
			assert.Empty(t, questionLeft(t, ed, "alice", "interface dummy moved"))
		})
	})
	t.Run("b, the renamer commits", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed, other := atOldName(t)
			assert.Equal(t, "Commit blocked by conflicts:\n"+
				"commit refused: you rename interface dummy sibling to interface dummy moved, "+
				"and alice has pending changes in interface dummy sibling\n"+
				"    - interface dummy sibling mtu 1300\n"+
				"    + interface dummy sibling mtu 1600\n"+
				"    fix: commit now force applies your change and discards theirs, or "+
				"discard interface dummy moved drops your changes there\n", questionRefused(t, ed, staged))

			tree := questionForced(t, ed, staged)
			assert.Equal(t, draftMarkerWant{
				"moved": {"description": "mine", "mtu": "1300"}, "target": draftRebuildTarget(),
			}, draftRebuildLeaves(t, ed, tree))
			assert.Empty(t, questionLeft(t, other, "thomas", "interface dummy sibling mtu"))
		})
	})
	t.Run("c, a leaf at the new name", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed, other := open(t)
			draftMarkerSave(t, ed, 1)
			require.True(t, other.LoadDraft())
			draftRebuildSet(t, other, "moved", "mtu", "1600")
			text := questionRefused(t, other, staged)
			assert.Contains(t, text, "commit refused: "+renames+"interface dummy moved. "+
				"interface dummy moved is not committed, and would hold only your settings listed here\n")
			assert.Contains(t, text, "    + interface dummy moved mtu 1600\n")

			tree := questionForced(t, other, staged)
			assert.Equal(t, draftMarkerWant{
				"moved": {"mtu": "1600"}, "sibling": draftRebuildSibling(), "target": draftRebuildTarget(),
			}, draftRebuildLeaves(t, other, tree))
			assert.Empty(t, questionLeft(t, ed, "alice", "interface dummy moved"))
		})
	})
}

// TestDraftMarkerSharedCreationRenamedCommit commits the rename of an entry that
// a colleague created as well. The editor did not look at the draft since.
//
// VALIDATES: AC-14 (a): the commit is refused and lists the colleague's setting.
// Forced, it publishes the new name alone, and the setting is pending for nobody.
// PREVENTS: a forced commit that leaves in the draft what it said it discards.
func TestDraftMarkerSharedCreationRenamedCommit(t *testing.T) {
	questionBothWays(t, func(t *testing.T, staged bool) {
		ed := savedReplayEditor(t)
		other := creationReviewOther(t, ed)
		draftRebuildSet(t, ed, "fresh", "mtu", "1500")
		savedReuseMove(t, ed, "rename", "fresh", "moved")
		draftRebuildSet(t, other, "fresh", "description", "theirs")
		draftMarkerSave(t, other, 1)

		text := questionRefused(t, ed, staged)
		assert.Contains(t, text, "commit refused: you rename interface dummy fresh to interface dummy moved, "+
			"and alice has pending changes in interface dummy fresh\n    + interface dummy fresh description theirs\n")

		tree := questionForced(t, ed, staged)
		assert.Equal(t, draftMarkerWant{
			"moved": {"mtu": "1500"}, "sibling": draftRebuildSibling(), "target": draftRebuildTarget(),
		}, draftRebuildLeaves(t, ed, tree))
		assert.Empty(t, questionLeft(t, other, "thomas", "interface dummy fresh"))
		assert.False(t, takeOutDraftExists(ed))
	})
}

// TestContestedLeafLastSavedCommit commits a leaf for which a colleague saved
// another value, and the editor did not look at the draft since.
//
// VALIDATES: AC-32, the commit: it is refused with the value of both. A value
// that the colleague typed after saving is the one shown. Forced, both of the
// colleague's values go.
// PREVENTS: a commit that replaces a saved value which its editor never showed.
func TestContestedLeafLastSavedCommit(t *testing.T) {
	questionBothWays(t, func(t *testing.T, staged bool) {
		ed := savedReplayEditor(t)
		other := creationReviewOther(t, ed)
		draftRebuildSet(t, ed, "target", "mtu", "1500")
		draftMarkerSave(t, ed, 1)
		draftRebuildSet(t, other, "target", "mtu", "1600")
		draftMarkerSave(t, other, 1)
		assert.Equal(t, "Commit blocked by conflicts:\n"+
			"  LIVE interface dummy target mtu: you=1500, alice=1600\n"+
			"    - interface dummy target mtu 1400\n"+
			"    + interface dummy target mtu 1600\n"+
			"    fix: commit now force applies your change and discards theirs, or "+
			"discard interface dummy target mtu drops your changes there\n", questionRefused(t, ed, staged))

		draftRebuildSet(t, other, "target", "mtu", "1700")
		text := questionRefused(t, ed, staged)
		assert.Contains(t, text, "you=1500, alice=1700\n")
		assert.NotContains(t, text, "1600")

		target, set := walkPath(questionForced(t, ed, staged), ed.schema, savedReuseDummy("target")).Get("mtu")
		assert.True(t, set)
		assert.Equal(t, "1500", target)
		assert.Empty(t, questionLeft(t, other, "thomas", "interface dummy target mtu"))
		assert.False(t, takeOutDraftExists(ed))
	})
}

// TestQuestionListsChangesMasked has two accounts set one peer key.
//
// VALIDATES: AC-50: the question lists the setting, and shows neither key.
// PREVENTS: a password of a colleague on your screen.
func TestQuestionListsChangesMasked(t *testing.T) {
	questionBothWays(t, func(t *testing.T, staged bool) {
		md5 := []string{"bgp", "peer", "peer1", "connection", "md5"}
		ed := savedReplayEditor(t)
		other := creationReviewOther(t, ed)
		require.NoError(t, ed.SetValue(md5, "password", contestedKeyTyped))
		require.NoError(t, other.SetValue(md5, "password", contestedKeyTheirs))
		text := questionRefused(t, ed, staged)
		assert.Contains(t, text, "    + bgp peer peer1 connection md5 password "+config.SecretDataPlaceholder+"\n")
		for _, key := range []string{contestedKeyTyped, contestedKeyTheirs, "$9$"} {
			assert.NotContains(t, text, key)
		}
	})
}

// TestUnreadableColleagueCommit commits beside a change file of a colleague that
// does not parse.
//
// VALIDATES: the commit is refused and names the colleague. Forced, it publishes
// and leaves that file as it is. With nothing pending there is no question.
// PREVENTS: a commit that takes a file nobody can read for one with nothing in
// it, and one that a damaged file of somebody else stops for good.
func TestUnreadableColleagueCommit(t *testing.T) {
	questionBothWays(t, func(t *testing.T, staged bool) {
		ed := savedReplayEditor(t)
		const damaged = "#alice @ssh %2026-10-10T01:02:03Z create-entry\n"
		foreign := ChangePath(ed.originalPath, questionColleague)
		require.NoError(t, ed.store.WriteFile(foreign, []byte(damaged), 0o600))
		result, err := ed.CommitSession()
		require.NoError(t, err)
		require.Empty(t, result.Conflicts, "nothing is pending")

		draftRebuildSet(t, ed, "target", "mtu", "1500")
		assert.Equal(t, "Commit blocked by conflicts:\n"+
			"commit refused: the pending changes of alice cannot be read, so Ze cannot tell whether they conflict with yours\n"+
			"    fix: commit now force applies your changes and discards none of theirs, or "+
			"alice runs discard all, which drops what cannot be read\n", questionRefused(t, ed, staged))

		target, _ := walkPath(questionForced(t, ed, staged), ed.schema, savedReuseDummy("target")).Get("mtu")
		assert.Equal(t, "1500", target)
		assert.Equal(t, damaged, noteStored(t, ed.store, foreign))
	})
}

// TestQuestionWithUnfittingChangeNamesNoForce commits a contested setting
// together with a change that no longer fits the committed configuration.
//
// VALIDATES: the commit lists both, and no fix names force. AC-33: the forced
// commit is refused over the change that does not fit, with the same text.
// PREVENTS: advice to force a commit that force cannot pass.
func TestQuestionWithUnfittingChangeNamesNoForce(t *testing.T) {
	t.Run("a rename without its source", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := savedReplayEditor(t)
			other := creationReviewOther(t, ed)
			savedReuseMove(t, ed, "rename", "target", "moved")
			require.NoError(t, ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8"))
			require.NoError(t, other.SetValue([]string{"bgp"}, "router-id", "9.9.9.9"))
			without := strings.Replace(savedReplaySeed, "\tdummy target { description original; mtu 1400; unit gone {} }\n", "", 1)
			require.NotEqual(t, savedReplaySeed, without)
			require.NoError(t, ed.store.WriteFile(ed.originalPath, []byte(without), 0o600))

			text := questionRefused(t, ed, staged)
			assert.Contains(t, text, "LIVE bgp router-id: you=5.6.7.8, alice=9.9.9.9\n")
			assert.Contains(t, text, "fix: discard bgp router-id drops your changes there\n")
			assert.Contains(t, text, "STALE interface dummy target")
			assert.NotContains(t, text, commitNowForce)
		})
	})
	t.Run("an activation in a removed term", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed := activationSession(t, "set "+activationTerm+" when protocol udp", "deactivate "+activationTerm+" when protocol")
			seed := validBGPConfig + "\n" + setFlagFirewall
			without := strings.Replace(seed, "term allow { when { protocol tcp; destination-port 179; } }", "", 1)
			require.NotEqual(t, seed, without)
			require.NoError(t, ed.store.WriteFile(ed.originalPath, []byte(without), 0o600))

			text := questionRefused(t, ed, staged)
			assert.Equal(t, staleHeading+activationProtocolUnfit+activationProtocolContested, text)
			assert.NotContains(t, text, commitNowForce)
			assert.Equal(t, staleHeading+activationProtocolUnfit, unfittingForced(t, ed, staged))
		})
	})
}

// TestQuestionAfterChangeThenDelete changes something in an entry and then deletes
// the entry, in which a colleague has a pending change.
//
// VALIDATES: AC-34: the commit names the colleague and lists the change, whatever
// was typed in the entry before the deletion.
// PREVENTS: an older change taken for one that sets the entry again, so the entry
// goes with the colleague's work in it and nobody is asked.
func TestQuestionAfterChangeThenDelete(t *testing.T) {
	target := savedReuseDummy("target")
	for name, before := range map[string]func(t *testing.T, ed *Editor){
		"the entry deactivated": func(t *testing.T, ed *Editor) {
			t.Helper()
			require.NoError(t, ed.DeactivatePath(target))
		},
		"another setting deactivated": func(t *testing.T, ed *Editor) {
			t.Helper()
			activationRun(t, ed, "deactivate interface dummy target description")
		},
		"a unit created": func(t *testing.T, ed *Editor) {
			t.Helper()
			require.NoError(t, ed.CreateEntry(changeBaseUnit("target", "made")))
		},
		"a setting typed": func(t *testing.T, ed *Editor) {
			t.Helper()
			draftRebuildSet(t, ed, "target", "description", "mine")
		},
		"deleted and set again": func(t *testing.T, ed *Editor) {
			t.Helper()
			require.NoError(t, ed.DeleteByPath(target))
			require.NoError(t, ed.CreateEntry(target))
		},
	} {
		t.Run(name, func(t *testing.T) {
			staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
				ed := savedReplayEditor(t)
				other := creationReviewOther(t, ed)
				draftRebuildSet(t, other, "target", "mtu", "1600")
				before(t, ed)
				draftMarkerSave(t, ed, saves)
				require.NoError(t, ed.DeleteByPath(target))
				text := questionRefused(t, ed, staged)
				assert.Contains(t, text, "alice has pending changes in interface dummy target, which you delete\n")
				assert.Contains(t, text, "    + interface dummy target mtu 1600\n")
				conflicts, err := ed.detectConflicts()
				require.NoError(t, err)
				assert.NotEmpty(t, conflicts, "the status line after an edit says it as well")
			})
		})
	}
}

// TestQuestionAfterDeleteSetAgain deletes the whole list, sets one entry of it
// again, and commits beside a pending change of a colleague.
//
// VALIDATES: AC-22 beside AC-34: a change in the entry that was set again asks
// nothing and stays pending for the colleague. One in the entry that was not set
// again asks, and so does another value for the very setting that was set again.
// PREVENTS: a colleague's edit that is dropped although its entry is published,
// and an entry that is deleted with a colleague's edit in it because another one
// was set again.
func TestQuestionAfterDeleteSetAgain(t *testing.T) {
	open := func(t *testing.T, name, leaf, value string) (ed, other *Editor) {
		t.Helper()
		ed = savedReplayEditor(t)
		other = creationReviewOther(t, ed)
		require.NoError(t, ed.DeleteByPath([]string{"interface", "dummy"}))
		draftRebuildSet(t, ed, "target", "mtu", "1450")
		draftRebuildSet(t, other, name, leaf, value)
		return ed, other
	}
	t.Run("in the entry set again", func(t *testing.T) {
		ed, other := open(t, "target", "description", "theirs")
		result, err := ed.CommitSession()
		require.NoError(t, err)
		require.Empty(t, result.Conflicts)
		assert.Equal(t, draftMarkerWant{"target": {"mtu": "1450"}},
			draftRebuildLeaves(t, ed, committedLoadTree(t, ed, ed.originalPath)))
		assert.Equal(t, []string{"set interface dummy target description"}, pendingKinds(other, other.session.ID))
		assert.Empty(t, other.TakeDiscardNotice())
	})
	t.Run("in the entry not set again", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed, _ := open(t, "sibling", "mtu", "1310")
			text := questionRefused(t, ed, staged)
			assert.Contains(t, text, "alice has pending changes in interface dummy, which you delete\n")
			assert.Contains(t, text, "    + interface dummy sibling mtu 1310\n")
		})
	})
	t.Run("the setting itself", func(t *testing.T) {
		questionBothWays(t, func(t *testing.T, staged bool) {
			ed, _ := open(t, "target", "mtu", "1600")
			text := questionRefused(t, ed, staged)
			assert.Contains(t, text, "  LIVE interface dummy target mtu: you=1450, alice=1600\n")
			assert.NotContains(t, text, "which you delete")
		})
	})
}
