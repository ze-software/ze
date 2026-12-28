// Design: docs/architecture/config/change-file-structural-ops.md -- a name used again after a delete or a move.
// Related: editor_saved_delete.go -- what a deletion takes, keeps and restores.
// Related: editor_create_entry.go -- conflicts, replay and pruning of moved entries.
// Related: editor_saved_replay_test.go -- the seed and the shared helpers.

package cli

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// savedReuseDummy is the address of one dummy interface.
func savedReuseDummy(name string) []string {
	return []string{"interface", "dummy", name}
}

// savedReuseMove renames or copies a dummy interface.
func savedReuseMove(t *testing.T, ed *Editor, verb, from, to string) {
	t.Helper()
	parent, target := []string{"interface"}, []string{to}
	if verb == "copy" {
		require.NoError(t, ed.CopyListEntry(parent, "dummy", from, target))
		return
	}
	require.NoError(t, ed.RenameListEntry(parent, "dummy", from, target))
}

// savedReuseRequireSeed checks that tree holds the seed and nothing else, and
// that the session has nothing pending.
func savedReuseRequireSeed(t *testing.T, ed *Editor) {
	t.Helper()
	assert.Empty(t, ed.PendingChanges(ed.session.ID))
	savedReplayRequireLeaves(t, ed, ed.tree, "sibling", map[string]string{"description": "untouched", "mtu": "1300"})
	savedReplayRequireLeaves(t, ed, ed.tree, "target", map[string]string{"description": "original", "mtu": "1400"})
	assert.NotNil(t, walkPath(ed.tree, ed.schema, []string{"interface", "dummy", "target", "unit", "gone"}))
	requireEditorListOrder(t, ed.tree, []string{"sibling", "target"})
}

// TestSavedReuseRenameOntoDeletedName renames a saved entry to a name the
// session deleted. The configuration holds neither name.
// VALIDATES: the leaf saved under the old name is committed under the new one.
// PREVENTS: a commit that reports success and writes an empty entry.
func TestSavedReuseRenameOntoDeletedName(t *testing.T) {
	ed := savedReplayEditor(t)
	require.NoError(t, ed.SetValue(savedReuseDummy("second"), "mtu", "1450"))
	require.NoError(t, ed.DeleteByPath(savedReuseDummy("second")))
	require.NoError(t, ed.SetValue(savedReuseDummy("first"), "mtu", "1500"))
	require.NoError(t, ed.SaveDraft())
	savedReuseMove(t, ed, "rename", "first", "second")
	want := map[string]string{"mtu": "1500"}
	for range 2 {
		require.NoError(t, ed.SaveDraft())
		savedReplayRequireLeaves(t, ed, ed.tree, "second", want)
	}
	tree := savedReplayCommit(t, ed)
	savedReplayRequireLeaves(t, ed, tree, "second", want)
	assert.Nil(t, walkPath(tree, ed.schema, savedReuseDummy("first")))
}

// TestSavedReuseDiscardDeletedAndRenamed discards a saved delete whose name was
// set again and then renamed.
// VALIDATES: the view is the committed configuration and nothing is pending.
// PREVENTS: a discard after which the session shows neither name.
func TestSavedReuseDiscardDeletedAndRenamed(t *testing.T) {
	for name, path := range map[string][]string{"all": nil, "list": {"interface", "dummy"}} {
		t.Run(name, func(t *testing.T) {
			ed := savedReplayEditor(t)
			require.NoError(t, ed.DeleteByPath(savedReuseDummy("target")))
			require.NoError(t, ed.SetValue(savedReuseDummy("target"), "mtu", "1450"))
			savedReuseMove(t, ed, "rename", "target", "final")
			require.NoError(t, ed.SaveDraft())
			require.NoError(t, ed.DiscardSessionPath(path))
			savedReuseRequireSeed(t, ed)
		})
	}
}

// TestSavedReuseMoveOntoDeletedCommittedName deletes a committed entry and puts
// a new one in its place, by rename and by copy, saved before the move or not.
// VALIDATES: the commit replaces the committed entry with the new one.
// PREVENTS: a stale conflict about an entry the session itself deleted.
func TestSavedReuseMoveOntoDeletedCommittedName(t *testing.T) {
	for _, verb := range []string{"rename", "copy"} {
		for _, saved := range []bool{false, true} {
			name := verb + "/unsaved"
			if saved {
				name = verb + "/saved"
			}
			t.Run(name, func(t *testing.T) {
				ed := savedReplayEditor(t)
				require.NoError(t, ed.DeleteByPath(savedReuseDummy("target")))
				savedReplaySetFresh(t, ed)
				if saved {
					require.NoError(t, ed.SaveDraft())
				}
				savedReuseMove(t, ed, verb, "fresh", "target")
				tree := savedReplayCommit(t, ed)
				want := map[string]string{"description": "new", "mtu": "1500"}
				savedReplayRequireLeaves(t, ed, tree, "target", want)
				assert.Nil(t, walkPath(tree, ed.schema, []string{"interface", "dummy", "target", "unit", "gone"}))
				if verb == "copy" {
					savedReplayRequireLeaves(t, ed, tree, "fresh", want)
					return
				}
				assert.Nil(t, walkPath(tree, ed.schema, savedReuseDummy("fresh")))
			})
		}
	}
}

// TestSavedReuseCopyAfterDeleteAndSet copies an entry that was edited, deleted
// and set again.
// VALIDATES: the copy holds what the source holds at that moment.
// PREVENTS: an edit from before the delete returning in the copy.
func TestSavedReuseCopyAfterDeleteAndSet(t *testing.T) {
	for _, saved := range []bool{false, true} {
		name := "unsaved"
		if saved {
			name = "saved"
		}
		t.Run(name, func(t *testing.T) {
			ed := savedReplayEditor(t)
			target := savedReuseDummy("target")
			require.NoError(t, ed.SetValue(target, "mtu", "1450"))
			if saved {
				require.NoError(t, ed.SaveDraft())
			}
			require.NoError(t, ed.DeleteByPath(target))
			require.NoError(t, ed.SetValue(target, "description", "new"))
			savedReuseMove(t, ed, "copy", "target", "final")
			tree := savedReplayCommit(t, ed)
			want := map[string]string{"description": "new"}
			savedReplayRequireLeaves(t, ed, tree, "target", want)
			savedReplayRequireLeaves(t, ed, tree, "final", want)
		})
	}
}

// TestSavedReuseMemberOpsBeforeDelete gives a rename and a copy a member
// operation recorded before the source was deleted.
// VALIDATES: neither takes the operation of the earlier entry along.
// PREVENTS: a member deactivation from before the delete applying to the new name.
func TestSavedReuseMemberOpsBeforeDelete(t *testing.T) {
	ed := savedReplayEditor(t)
	parent := config.EditTokens{"bgp", "group", "first", "session", "community"}
	ops := []config.StructuralOp{
		{Type: config.StructuralOpDeactivateMember, ParentPath: parent, ListName: "send", NewKey: "standard"},
		{Type: config.StructuralOpDeleteEntry, ParentPath: config.EditTokens{"bgp"}, ListName: "group", OldKey: "first"},
	}
	move := config.StructuralOp{Type: config.StructuralOpCopyEntry, ParentPath: config.EditTokens{"bgp"}, ListName: "group", OldKey: "first", NewKey: "second"}
	copied, err := copySessionMemberOps(ed.schema, ops, move, config.ChangeBase{})
	require.NoError(t, err)
	assert.Empty(t, copied)
	move.Type = config.StructuralOpRename
	require.NoError(t, rebaseSessionMemberOps(ed.schema, ops, move))
	assert.Equal(t, parent, ops[0].ParentPath)
}

// TestSavedReuseRenameThenDelete renames a committed entry, deletes it under its
// new name and saves before the commit.
// VALIDATES: the commit removes the entry.
// PREVENTS: a second save that looks for an entry the first one removed.
func TestSavedReuseRenameThenDelete(t *testing.T) {
	ed := savedReplayEditor(t)
	savedReuseMove(t, ed, "rename", "target", "middle")
	require.NoError(t, ed.DeleteByPath(savedReuseDummy("middle")))
	require.NoError(t, ed.SaveDraft())
	requireEditorListOrder(t, savedReplayCommit(t, ed), []string{"sibling"})
}

// TestSavedReuseDeactivateAfterDeleteAndSet deactivates an entry that was
// deleted and set again.
// VALIDATES: the committed entry holds the new leaves and is inactive.
// PREVENTS: a commit refused with "path not found".
func TestSavedReuseDeactivateAfterDeleteAndSet(t *testing.T) {
	for _, saved := range []bool{false, true} {
		name := "unsaved"
		if saved {
			name = "saved"
		}
		t.Run(name, func(t *testing.T) {
			ed := savedReplayEditor(t)
			savedReplayDeleteAndSetAgain(t, ed)
			require.NoError(t, ed.DeactivatePath(savedReuseDummy("target")))
			if saved {
				require.NoError(t, ed.SaveDraft())
			}
			tree := savedReplayCommit(t, ed)
			savedReplayRequireSetAgain(t, ed, tree)
			assert.True(t, walkPath(tree, ed.schema, savedReuseDummy("target")).IsInactive())
		})
	}
}

// TestSavedReuseDiscardSavedMove discards a saved rename or copy of a committed
// entry, as a whole and by the new name.
// VALIDATES: the new name is gone and the committed entry is back in its place.
// PREVENTS: a discarded move that stays in the shared draft.
func TestSavedReuseDiscardSavedMove(t *testing.T) {
	for _, verb := range []string{"rename", "copy"} {
		for scope, path := range map[string][]string{"all": nil, "path": savedReuseDummy("final")} {
			t.Run(verb+"/"+scope, func(t *testing.T) {
				ed := savedReplayEditor(t)
				savedReuseMove(t, ed, verb, "target", "final")
				require.NoError(t, ed.SetValue(savedReuseDummy("final"), "mtu", "1450"))
				require.NoError(t, ed.SaveDraft())
				require.NotNil(t, walkPath(ed.tree, ed.schema, savedReuseDummy("final")))
				require.NoError(t, ed.DiscardSessionPath(path))
				savedReuseRequireSeed(t, ed)
			})
		}
	}
}

// TestSavedReuseListingFailureStillSaves saves a rename while no other session's
// change file can be listed. One of them created an entry at the old name.
// VALIDATES: the save lists nothing and moves this session's entry alone; the
// other session's file is untouched, and its own save adds its entry.
// PREVENTS: a save that depends on, or swallows the failure of, a listing, and
// one that takes another account's unsaved entry.
func TestSavedReuseListingFailureStillSaves(t *testing.T) {
	ed := savedReplayEditor(t)
	fresh := savedReuseDummy("fresh")
	final := savedReuseDummy("final")
	require.NoError(t, ed.CreateEntry(fresh))
	require.NoError(t, ed.SaveDraft())
	savedReuseMove(t, ed, "rename", "fresh", "final")
	other := creationReviewOther(t, ed)
	require.NoError(t, other.CreateEntry(fresh))

	store := ed.store
	otherPath := ChangePath(ed.originalPath, other.session.User)
	before, err := store.ReadFile(otherPath)
	require.NoError(t, err)
	failing := &savedReuseListStore{Storage: store, failure: errors.New("injected listing failure")}
	ed.store = failing
	err = ed.SaveDraft()
	ed.store = store
	require.NoError(t, err)
	assert.Zero(t, failing.listed, "a save reads no other account's change file")
	after, err := store.ReadFile(otherPath)
	require.NoError(t, err)
	assert.Equal(t, before, after)
	saved := draftMarkerSaved(t, ed)
	assert.NotNil(t, walkPath(saved, ed.schema, final))
	assert.Nil(t, walkPath(saved, ed.schema, fresh))

	require.NoError(t, other.SaveDraft())
	saved = draftMarkerSaved(t, ed)
	assert.NotNil(t, walkPath(saved, ed.schema, final))
	assert.NotNil(t, walkPath(saved, ed.schema, fresh), "the other session owns this entry")
}

// savedReuseListStore fails every listing made under its lock, and counts them.
type savedReuseListStore struct {
	storage.Storage
	failure error
	listed  int
}

func (s *savedReuseListStore) AcquireLock(path string) (storage.WriteGuard, error) {
	guard, err := s.Storage.AcquireLock(path)
	if err != nil {
		return nil, err
	}
	return &savedReuseListGuard{WriteGuard: guard, owner: s}, nil
}

type savedReuseListGuard struct {
	storage.WriteGuard
	owner *savedReuseListStore
}

func (g *savedReuseListGuard) List(string) ([]string, error) {
	g.owner.listed++
	return nil, g.owner.failure
}
