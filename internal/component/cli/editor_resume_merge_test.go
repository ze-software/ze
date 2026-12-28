// Design: docs/architecture/config/change-file-structural-ops.md -- what a resume joins, and what it says of it
// Related: editor_resume_merge.go -- which setting stays, and the joined lines
// Related: editor_resume_notice.go -- the text about a replaced value
// Related: editor_resume_unfinished_test.go -- a resume that stopped, and the shared helpers

package cli

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// resumeFileText answers a stored file, and nothing for one that is not there.
func resumeFileText(t *testing.T, store storage.Storage, path string) string {
	t.Helper()
	if !store.Exists(path) {
		return ""
	}
	data, err := store.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

// resumeJoinedOf answers the settings that the record marks for the session of
// ed, and checks that no other session has one.
func resumeJoinedOf(t *testing.T, ed *Editor) []string {
	t.Helper()
	_, _, record, err := config.ParseDraft(savedDraftText(t, ed), config.NewSetParser(ed.schema))
	require.NoError(t, err)
	var settings []string
	for _, joined := range record.Joined {
		assert.Equal(t, ed.SessionID(), joined.Session())
		settings = append(settings, joined.Path().String())
	}
	return settings
}

// TestDraftMarkerResume lets two sessions set the mtu of one interface, 1400 in
// the older one and 1500 in the later one, and resumes one from the other.
//
// VALIDATES: AC-17: 1500 stays, whichever session resumes and whichever value
// was saved. The operator is told, once, that 1400 was replaced. What was not
// saved is still not saved.
// PREVENTS: the value of the resuming session replacing a newer one, and a
// value replaced without a word.
func TestDraftMarkerResume(t *testing.T) {
	for _, olderSaved := range []bool{false, true} {
		for _, laterSaved := range []bool{false, true} {
			for _, laterResumes := range []bool{true, false} {
				name := map[bool]string{true: "older saved", false: "older not saved"}[olderSaved] +
					map[bool]string{true: ", later saved", false: ", later not saved"}[laterSaved] +
					map[bool]string{true: ", later resumes", false: ", older resumes"}[laterResumes]
				t.Run(name, func(t *testing.T) {
					store, configPath := resumeTestStore(t)
					older := resumeAt(t, store, configPath, 1)
					draftRebuildSet(t, older, "sibling", "mtu", "1400")
					if olderSaved {
						draftMarkerSave(t, older, 1)
					}
					later := resumeAt(t, store, configPath, 2)
					draftRebuildSet(t, later, "sibling", "mtu", "1500")
					if laterSaved {
						draftMarkerSave(t, later, 1)
					}
					ed, other := later, older
					if !laterResumes {
						ed, other = older, later
					}

					require.NoError(t, ed.ResumeEarlierSession(other.SessionID()))

					want := map[string]string{"description": "untouched", "mtu": "1500"}
					savedReplayRequireLeaves(t, ed, ed.tree, "sibling", want)
					mine := ed.PendingChanges(ed.SessionID())
					require.NotEmpty(t, mine)
					for _, change := range mine {
						assert.Equal(t, "1500", change.Value)
					}
					assert.Empty(t, ed.PendingChanges(other.SessionID()))
					unsaved := resumeFileText(t, store, ChangePath(configPath, "thomas"))
					assert.Equal(t, !laterSaved, strings.Contains(unsaved, "mtu 1500"), "what is not saved")
					assert.NotContains(t, unsaved, "mtu 1400")
					saved := resumeFileText(t, store, DraftPath(configPath))
					assert.Equal(t, laterSaved, strings.Contains(saved, "mtu 1500"), "what is saved")

					notice := ed.TakeDiscardNotice()
					assert.Equal(t, 1, strings.Count(notice, "mtu 1400"), notice)
					assert.Equal(t, 1, strings.Count(notice, "mtu 1500"), notice)
					assert.Contains(t, notice, "the change of the later session was kept")
					assert.Empty(t, ed.TakeDiscardNotice(), "it is said once")

					committed := creationReviewCommit(t, ed, false)
					savedReplayRequireLeaves(t, ed, committed, "sibling", want)
				})
			}
		}
	}
}

// TestDraftMarkerResumeSays covers the other forms of two changes to one leaf.
//
// VALIDATES: AC-17: the text says which side is a deletion, and equal values
// are not mentioned.
// PREVENTS: a replaced value that is printed as an empty one.
func TestDraftMarkerResumeSays(t *testing.T) {
	remove := func(t *testing.T, ed *Editor) {
		t.Helper()
		require.NoError(t, ed.DeleteValue(savedReuseDummy("sibling"), "mtu"))
	}
	set := func(value string) func(*testing.T, *Editor) {
		return func(t *testing.T, ed *Editor) {
			t.Helper()
			draftRebuildSet(t, ed, "sibling", "mtu", value)
		}
	}
	for _, tc := range []struct {
		name         string
		older, later func(*testing.T, *Editor)
		says         []string // Nothing is said when it is empty.
		mtu          string
	}{
		{"later deletes", set("1400"), remove, []string{"mtu 1400", "the later session deleted it"}, ""},
		{"older deletes", remove, set("1500"), []string{"mtu 1500", "the earlier session had deleted it"}, "1500"},
		{"equal values", set("1500"), set("1500"), nil, "1500"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, configPath := resumeTestStore(t)
			tc.older(t, resumeAt(t, store, configPath, 1))
			ed := resumeAt(t, store, configPath, 2)
			tc.later(t, ed)

			require.NoError(t, resumeOffered(ed))

			mtu, _ := walkPath(ed.tree, ed.schema, savedReuseDummy("sibling")).Get("mtu")
			assert.Equal(t, tc.mtu, mtu)
			notice := ed.TakeDiscardNotice()
			if len(tc.says) == 0 {
				assert.Empty(t, notice)
			}
			for _, text := range tc.says {
				assert.Contains(t, notice, text)
			}
		})
	}
}

// TestDraftMarkerResumeNoticeNotWritten resumes over a store that refuses the
// notice.
//
// VALIDATES: AC-17: the resume fails, and both values are still pending, each
// under its own session.
// PREVENTS: a value replaced when nobody can be told.
func TestDraftMarkerResumeNoticeNotWritten(t *testing.T) {
	store, configPath := resumeTestStore(t)
	older := resumeAt(t, store, configPath, 1)
	draftRebuildSet(t, older, "sibling", "mtu", "1400")
	ed := resumeAt(t, store, configPath, 2)
	draftRebuildSet(t, ed, "sibling", "mtu", "1500")
	before := resumeFileText(t, store, ChangePath(configPath, "thomas"))
	require.Contains(t, before, "mtu 1400")

	ed.store = noticeFailingStore{Storage: store}
	require.ErrorIs(t, ed.ResumeEarlierSession(older.SessionID()), errNoticeWrite)
	ed.store = store

	assert.Equal(t, before, resumeFileText(t, store, ChangePath(configPath, "thomas")))
	assert.Len(t, ed.PendingChanges(older.SessionID()), 1)
	assert.Len(t, ed.PendingChanges(ed.SessionID()), 1)
}

// TestResumeMergesSessions joins a session that deletes or renames an entry
// with one that sets a leaf in it at its old name.
//
// VALIDATES: AC-43: the entry holds that leaf only, beside the renamed entry in
// the rename case. The operation is saved from the resume on, a leaf that was
// not saved is still not saved, and the record marks the leaf. The same in both
// directions.
// PREVENTS: an entry that comes back with one setting and no question at the
// commit, and a setting that is lost with the entry around it.
func TestResumeMergesSessions(t *testing.T) {
	for _, rename := range []bool{false, true} {
		for _, saved := range []bool{false, true} {
			for _, setterResumes := range []bool{true, false} {
				name := map[bool]string{true: "rename", false: "delete"}[rename] +
					map[bool]string{true: ", saved leaf", false: ", leaf not saved"}[saved] +
					map[bool]string{true: ", setter resumes", false: ", remover resumes"}[setterResumes]
				t.Run(name, func(t *testing.T) {
					store, configPath := resumeTestStore(t)
					remover := resumeAt(t, store, configPath, 1)
					want := draftMarkerWant{"sibling": draftRebuildSibling()}
					if rename {
						savedReuseMove(t, remover, "rename", "target", "moved")
						want["moved"] = draftRebuildTarget()
					} else {
						require.NoError(t, remover.DeleteByPath(savedReuseDummy("target")))
					}
					setter := resumeAt(t, store, configPath, 2)
					draftRebuildSet(t, setter, "target", "mtu", "1500")
					if saved {
						draftMarkerSave(t, setter, 1)
					}
					ed, other := setter, remover
					if !setterResumes {
						ed, other = remover, setter
					}

					require.NoError(t, ed.ResumeEarlierSession(other.SessionID()))

					if saved {
						want["target"] = map[string]string{"mtu": "1500"}
					}
					draftRebuildRequire(t, ed, want)
					want["target"] = map[string]string{"mtu": "1500"}
					assert.Equal(t, want, draftRebuildLeaves(t, ed, ed.tree), "the view")
					assert.Equal(t, []string{"interface dummy target mtu"}, resumeJoinedOf(t, ed))
					own, _ := savedDraftRecord(t, ed, "thomas")
					require.Len(t, own, 1)
					assert.True(t, strings.HasPrefix(own[0], ed.SessionID()+" "), own[0])
					assert.Empty(t, ed.TakeDiscardNotice(), "no value was replaced")

					draftMarkerSave(t, ed, 2)
					draftRebuildRequire(t, ed, want)
					assert.Equal(t, []string{"interface dummy target mtu"}, resumeJoinedOf(t, ed), "after a save")
				})
			}
		}
	}
}

// TestResumeSavesOperationsOldestFirst joins an unsaved delete of target with an
// unsaved rename of sibling to target. The change file is written here, because
// typing the rename is refused while the other session's delete is pending.
//
// VALIDATES: C-7: both operations are saved, those of the session that started
// first in front, and the change file keeps both. The rename that comes second
// finds the name free. One that comes first does not fit, and stays pending.
// PREVENTS: a resume that drops one of two operations that clash.
func TestResumeSavesOperationsOldestFirst(t *testing.T) {
	for _, tc := range []struct {
		name         string
		older, later config.StructuralOpType
		want         draftMarkerWant
	}{
		{
			"delete is older", config.StructuralOpDeleteEntry, config.StructuralOpRename,
			draftMarkerWant{"target": draftRebuildSibling()},
		},
		{
			"rename is older", config.StructuralOpRename, config.StructuralOpDeleteEntry,
			draftMarkerWant{"sibling": draftRebuildSibling()},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, configPath := resumeTestStore(t)
			older, later := resumeAt(t, store, configPath, 1), resumeAt(t, store, configPath, 2)
			operation := func(ed *Editor, kind config.StructuralOpType) config.StructuralOp {
				op := config.StructuralOp{
					Type: kind, User: ed.session.User, Source: ed.session.Origin, Time: ed.session.StartTime,
					ParentPath: config.EditTokens{"interface"}, ListName: "dummy", OldKey: "target",
				}
				if kind == config.StructuralOpRename {
					op.OldKey, op.NewKey = "sibling", "target"
					return op
				}
				base, err := ed.deletionBase()
				require.NoError(t, err)
				op.Base = base
				return op
			}
			ops := []config.StructuralOp{operation(later, tc.later), operation(older, tc.older)}
			content := config.SerializeChangeFile(config.NewTree(), config.NewMetaTree(), ops, later.schema)
			require.NoError(t, store.WriteFile(ChangePath(configPath, "thomas"), []byte(content), 0o600))

			ed := resumeAt(t, store, configPath, 3)
			require.NoError(t, resumeOffered(ed))

			words := map[config.StructuralOpType]string{
				config.StructuralOpDeleteEntry: "delete-entry interface dummy target",
				config.StructuralOpRename:      "rename interface dummy sibling to target",
			}
			both := []string{ed.SessionID() + " " + words[tc.older], ed.SessionID() + " " + words[tc.later]}
			own, _ := savedDraftRecord(t, ed, "thomas")
			assert.Equal(t, both, own)
			assert.Len(t, ed.PendingChanges(ed.SessionID()), 2)
			draftRebuildRequire(t, ed, tc.want)
			assert.Equal(t, tc.want, draftRebuildLeaves(t, ed, ed.tree), "the view")
		})
	}
}

// TestResumeLeavesOtherAccounts resumes beside a colleague who has a saved and
// an unsaved setting and operation, some in the entries that the sessions touch.
//
// VALIDATES: the change file of the colleague and their lines of the draft are
// what they were, in their order. Their saved value still wins where it was
// saved last.
// PREVENTS: a resume that takes, moves or reorders what somebody else has
// pending.
func TestResumeLeavesOtherAccounts(t *testing.T) {
	store, configPath := resumeTestStore(t)
	older := resumeAt(t, store, configPath, 1)
	draftRebuildSet(t, older, "sibling", "mtu", "1400")
	draftMarkerSave(t, older, 1)
	draftRebuildSet(t, older, "target", "description", "older")

	bob := resumeSessionEditor(t, store, configPath, "bob", resumeEarlierStart)
	draftRebuildSet(t, bob, "sibling", "mtu", "1600")
	require.NoError(t, bob.CreateEntry(savedReuseDummy("bob-saved")))
	draftMarkerSave(t, bob, 1)
	draftRebuildSet(t, bob, "target", "mtu", "1610")
	require.NoError(t, bob.CreateEntry(savedReuseDummy("bob-new")))

	ed := resumeAt(t, store, configPath, 2)
	draftRebuildSet(t, ed, "target", "description", "later")
	draftRebuildSet(t, ed, "sibling", "description", "later")

	ofBob := func() []string {
		var lines []string
		for line := range strings.SplitSeq(savedDraftText(t, ed), "\n") {
			if strings.Contains(line, "#bob ") {
				lines = append(lines, line)
			}
		}
		return lines
	}
	saved, unsaved := ofBob(), resumeFileText(t, store, ChangePath(configPath, "bob"))
	require.Len(t, saved, 2, "one setting and one operation")
	require.Contains(t, unsaved, "mtu 1610")
	require.Contains(t, unsaved, "bob-new")

	require.NoError(t, resumeOffered(ed))

	assert.Equal(t, saved, ofBob())
	assert.Equal(t, unsaved, resumeFileText(t, store, ChangePath(configPath, "bob")))
	savedReplayRequireLeaves(t, ed, draftMarkerSaved(t, ed), "sibling",
		map[string]string{"description": "untouched", "mtu": "1600"})
}
