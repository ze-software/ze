// Design: docs/architecture/config/change-file-structural-ops.md -- an inserted member beside settings that are saved
// Related: editor_leaflist.go -- addedMembersAsInserts, forgetMemberDelete, keepOwners
// Related: editor_leaflist_test.go -- the same without a save in between, and the helpers

package cli

import (
	"io/fs"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// TestInsertBesideSavedMember inserts a member of a leaf-list in which the session
// has saved settings, in a committed list and in one that the session makes.
//
// VALIDATES: the draft and both commits hold the members of the screen, in its order.
// PREVENTS: an inserted member that a saved delete takes out without a word, one that
// lands in front of a member saved before it, and one with no place left once the
// member that made its list is deleted.
func TestInsertBesideSavedMember(t *testing.T) {
	type edit func(t *testing.T, ed *Editor, group string)
	save := func(t *testing.T, ed *Editor, _ string) {
		t.Helper()
		draftMarkerSave(t, ed, 1)
	}
	set := func(member string) edit {
		return func(t *testing.T, ed *Editor, group string) {
			t.Helper()
			newListSet(t, ed, group, member)
		}
	}
	remove := func(member string) edit {
		return func(t *testing.T, ed *Editor, group string) {
			t.Helper()
			newListDelete(t, ed, group, member)
		}
	}
	insert := func(member, position string) edit {
		return func(t *testing.T, ed *Editor, group string) {
			t.Helper()
			newListInsert(t, ed, group, member, position)
		}
	}
	deactivate := func(t *testing.T, ed *Editor, group string) {
		t.Helper()
		require.NoError(t, ed.DeactivateLeafListValue(savedReuseCommunity(group), "send", "large"))
	}
	for _, tc := range []struct {
		name  string
		edits []edit
		// committed is what a list with the committed member `standard` holds in the
		// end, and made what a list holds that the session makes. Nil skips it.
		committed, made []string
	}{
		{"saved, deleted, inserted again", []edit{set("large"), save, remove("large"), save, insert("large", config.InsertFirst)},
			[]string{"large", "standard"}, []string{"large"}},
		{"saved, deleted, inserted and deleted again", []edit{set("large"), save, remove("large"), save, insert("large", config.InsertFirst), remove("large")},
			[]string{"standard"}, nil},
		{"saved, another inserted last", []edit{set("large"), save, insert("extended", config.InsertLast)},
			[]string{"standard", "large", "extended"}, []string{"large", "extended"}},
		{"saved, two inserted with a save between", []edit{set("large"), save, insert("extended", config.InsertLast), save, insert("all", config.InsertLast)},
			[]string{"standard", "large", "extended", "all"}, []string{"large", "extended", "all"}},
		{"saved, another inserted, deleted", []edit{set("large"), save, insert("extended", config.InsertLast), remove("large")},
			[]string{"standard", "extended"}, []string{"extended"}},
		{"set again beside an insert", []edit{insert("extended", config.InsertFirst), set("large"), save, remove("large"), save, set("large")},
			[]string{"extended", "standard", "large"}, []string{"extended", "large"}},
		{"a committed member deleted, saved, set again", []edit{set("large"), save, remove("standard"), save, set("standard")},
			[]string{"large", "standard"}, nil},
		{"deactivated, another inserted last", []edit{set("large"), deactivate, insert("extended", config.InsertLast)},
			[]string{"standard", "!large", "extended"}, []string{"!large", "extended"}},
	} {
		for group, want := range map[string][]string{"first": tc.committed, "fresh": tc.made} {
			if want == nil {
				continue
			}
			t.Run(tc.name+"/"+group, func(t *testing.T) {
				staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
					ed := savedReuseSeedGroups(t)
					for _, edit := range tc.edits {
						edit(t, ed, group)
					}
					assert.Equal(t, want, newListSends(ed, ed.tree, group), "the screen")
					draftMarkerSave(t, ed, saves)
					if saves > 0 {
						assert.Equal(t, want, newListSends(ed, ed.tree, group), "the screen after the save")
						tree, _, err := ed.savedDraftToShow()
						require.NoError(t, err)
						assert.Equal(t, want, newListSends(ed, tree, group), "the draft")
						assert.Empty(t, ed.SaveNotice(), "everything fits")
					}
					assert.Equal(t, want, newListSends(ed, creationReviewCommit(t, ed, staged), group), "the commit")
				})
			})
		}
	}
}

// TestInsertAgainInMovedList adds a member again that the session deleted, in a list
// whose place or content its operations changed since the configuration.
//
// VALIDATES: the draft and both commits hold the members of the screen, in its order.
// PREVENTS: a saved delete that is not found because a rename that is not saved stands
// in between, and takes the member out at the next save; and a delete judged against
// a committed list that the session deleted, or without the members that a copy brought.
func TestInsertAgainInMovedList(t *testing.T) {
	bgp := []string{"bgp"}
	deletedAndSaved := func(t *testing.T, ed *Editor) {
		t.Helper()
		newListSet(t, ed, "first", "large")
		draftMarkerSave(t, ed, 1)
		newListDelete(t, ed, "first", "large")
		draftMarkerSave(t, ed, 1)
		require.NoError(t, ed.RenameListEntry(bgp, "group", "first", []string{"moved"}))
	}
	deletedAround := func(t *testing.T, ed *Editor) {
		t.Helper()
		require.NoError(t, ed.DeleteContainer([]string{"bgp", "group", "first", "session"}, "community"))
		newListSet(t, ed, "first", "standard")
		newListDelete(t, ed, "first", "standard")
	}
	for _, tc := range []struct {
		name  string
		edit  func(t *testing.T, ed *Editor)
		group string
		want  []string
	}{
		{"renamed, inserted", func(t *testing.T, ed *Editor) {
			t.Helper()
			deletedAndSaved(t, ed)
			newListInsert(t, ed, "moved", "large", config.InsertFirst)
		}, "moved", []string{"large", "standard"}},
		{"renamed twice, inserted", func(t *testing.T, ed *Editor) {
			t.Helper()
			deletedAndSaved(t, ed)
			require.NoError(t, ed.RenameListEntry(bgp, "group", "moved", []string{"again"}))
			newListInsert(t, ed, "again", "large", config.InsertFirst)
		}, "again", []string{"large", "standard"}},
		{"renamed, set beside an insert", func(t *testing.T, ed *Editor) {
			t.Helper()
			deletedAndSaved(t, ed)
			newListInsert(t, ed, "moved", "extended", config.InsertFirst)
			newListSet(t, ed, "moved", "large")
		}, "moved", []string{"extended", "standard", "large"}},
		{"container deleted, inserted", func(t *testing.T, ed *Editor) {
			t.Helper()
			deletedAround(t, ed)
			newListInsert(t, ed, "first", "standard", config.InsertFirst)
		}, "first", []string{"standard"}},
		{"container deleted, set", func(t *testing.T, ed *Editor) {
			t.Helper()
			deletedAround(t, ed)
			newListSet(t, ed, "first", "standard")
		}, "first", []string{"standard"}},
		{"copied, inserted at another place", func(t *testing.T, ed *Editor) {
			t.Helper()
			require.NoError(t, ed.CopyListEntry(bgp, "group", "first", []string{"twin"}))
			newListInsert(t, ed, "twin", "extended", config.InsertLast)
			newListDelete(t, ed, "twin", "standard")
			newListInsert(t, ed, "twin", "standard", config.InsertLast)
		}, "twin", []string{"extended", "standard"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			staleSavedOrNot(t, func(t *testing.T, saves int, staged bool) {
				ed := savedReuseSeedGroups(t)
				tc.edit(t, ed)
				assert.Equal(t, tc.want, newListSends(ed, ed.tree, tc.group), "the screen")
				draftMarkerSave(t, ed, saves)
				if saves > 0 {
					tree, _, err := ed.savedDraftToShow()
					require.NoError(t, err)
					assert.Equal(t, tc.want, newListSends(ed, tree, tc.group), "the draft")
					assert.Empty(t, ed.SaveNotice(), "everything fits")
				}
				assert.Equal(t, tc.want, newListSends(ed, creationReviewCommit(t, ed, staged), tc.group), "the commit")
			})
		})
	}
}

// refuseChangeStore refuses every write of a change file.
type refuseChangeStore struct {
	storage.Storage
	path string
}

func (s refuseChangeStore) AcquireLock(path string) (storage.WriteGuard, error) {
	guard, err := s.Storage.AcquireLock(path)
	if err != nil {
		return nil, err
	}
	return refuseChangeGuard{WriteGuard: guard, path: s.path}, nil
}

type refuseChangeGuard struct {
	storage.WriteGuard
	path string
}

func (g refuseChangeGuard) WriteFile(path string, data []byte, mode fs.FileMode) error {
	if path == g.path {
		return errChangeFileWrite
	}
	return g.WriteGuard.WriteFile(path, data, mode)
}

// TestRefusedMemberEditChangesNothing refuses the write of an edit of one member.
//
// VALIDATES: the editor is as it was before the edit: the tree of the screen, and who
// owns what in it.
// PREVENTS: a screen that shows an edit which nothing recorded, or that forgets a
// setting which is still pending.
func TestRefusedMemberEditChangesNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		before, edit func(t *testing.T, ed *Editor) error
	}{
		"insert after a set": {
			func(_ *testing.T, ed *Editor) error {
				return ed.SetValue(savedReuseCommunity("first"), "send", "large")
			},
			func(_ *testing.T, ed *Editor) error {
				return ed.InsertLeafListValue(savedReuseCommunity("first"), "send", "extended", config.InsertFirst, "")
			},
		},
		"insert after a delete": {
			func(t *testing.T, ed *Editor) error {
				t.Helper()
				newListSet(t, ed, "first", "large")
				return ed.DeleteByPath(append(savedReuseCommunity("first"), "send", "large"))
			},
			func(_ *testing.T, ed *Editor) error {
				return ed.InsertLeafListValue(savedReuseCommunity("first"), "send", "large", config.InsertFirst, "")
			},
		},
		"set beside an insert": {
			func(_ *testing.T, ed *Editor) error {
				return ed.InsertLeafListValue(savedReuseCommunity("first"), "send", "extended", config.InsertFirst, "")
			},
			func(_ *testing.T, ed *Editor) error {
				return ed.SetValue(savedReuseCommunity("first"), "send", "large")
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			ed := savedReuseSeedGroups(t)
			require.NoError(t, tc.before(t, ed))
			shown := func() string { return config.SerializeSetWithMeta(ed.tree, ed.meta, ed.schema) }
			want, working := shown(), ed.store
			ed.store = refuseChangeStore{Storage: working, path: ChangePath(ed.originalPath, ed.session.User)}
			require.ErrorIs(t, tc.edit(t, ed), errChangeFileWrite)
			assert.Equal(t, want, shown())
			ed.store = working
			require.NoError(t, tc.edit(t, ed), "the same edit is accepted afterward")
		})
	}
}

// TestUnreadableChangeIsNotStored gives each writer of the change file an operation
// that no reader takes, because it names nobody.
//
// VALIDATES: the write is refused, the file is the one from before, and the answer has
// a fix and nothing of the operation.
// PREVENTS: a change file that locks its account out of everything pending, and a
// refusal that quotes a secret.
func TestUnreadableChangeIsNotStored(t *testing.T) {
	const hidden = "hunter2"
	for name, write := range map[string]func(ed *Editor, guard storage.WriteGuard, path string, tree *config.Tree, meta *config.MetaTree, ops []config.StructuralOp) error{
		"an edit": func(ed *Editor, guard storage.WriteGuard, path string, tree *config.Tree, meta *config.MetaTree, ops []config.StructuralOp) error {
			return ed.writeChangeFile(guard, path, tree, meta, ops)
		},
		"a load": func(ed *Editor, guard storage.WriteGuard, path string, tree *config.Tree, meta *config.MetaTree, ops []config.StructuralOp) error {
			stage := &loadStage{guard: guard, changePath: path, tree: tree, meta: meta, ops: ops, written: true}
			return stage.flush(ed.schema)
		},
		"what a save leaves": func(ed *Editor, guard storage.WriteGuard, path string, tree *config.Tree, meta *config.MetaTree, ops []config.StructuralOp) error {
			return ed.writeChangeFileRemainder(guard, path, tree, meta, ops)
		},
	} {
		t.Run(name, func(t *testing.T) {
			ed := savedReuseSeedGroups(t)
			require.NoError(t, ed.DeactivatePath(savedReuseDummy("target")))
			path := ChangePath(ed.originalPath, ed.session.User)
			before := noteStored(t, ed.store, path)
			require.NotEmpty(t, before)

			guard, err := ed.store.AcquireLock(ed.originalPath)
			require.NoError(t, err)
			tree, meta, ops, err := ed.readChangeFile(guard, path)
			require.NoError(t, err)
			ops = append(ops, config.StructuralOp{
				Type: config.StructuralOpInsertMember, ParentPath: savedReuseCommunity("first"), ListName: "send",
				NewKey: hidden, Position: config.InsertLast,
			})
			err = write(ed, guard, path, tree, meta, ops)
			require.NoError(t, guard.Release())

			require.Error(t, err)
			assert.NotContains(t, err.Error(), hidden)
			assert.Contains(t, err.Error(), "a pending change cannot be stored")
			assert.Contains(t, err.Error(), "fix: ")
			assert.Equal(t, before, noteStored(t, ed.store, path))
		})
	}
}
