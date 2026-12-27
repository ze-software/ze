// Design: docs/architecture/config/change-file-structural-ops.md -- entries only `set` created.
// Related: editor_draft.go -- writeThroughRename and writeThroughCopy.
// Related: editor_create_entry.go -- prepareDraftReplay and planCreations.
// Related: editor_saved_replay_test.go -- the seed and the shared helpers.

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// savedReplaySetFresh creates an entry with leaf assignments alone, the way
// `set interface dummy fresh description new` does. No CreateEntry runs.
func savedReplaySetFresh(t *testing.T, ed *Editor) {
	t.Helper()
	fresh := []string{"interface", "dummy", "fresh"}
	require.NoError(t, ed.SetValue(fresh, "description", "new"))
	require.NoError(t, ed.SetValue(fresh, "mtu", "1500"))
}

// savedReplayRequireRenamed checks that the leaves moved to the new name.
func savedReplayRequireRenamed(t *testing.T, ed *Editor, tree *config.Tree) {
	t.Helper()
	assert.Nil(t, walkPath(tree, ed.schema, []string{"interface", "dummy", "fresh"}), "the old name must be gone")
	savedReplayRequireLeaves(t, ed, tree, "final", map[string]string{"description": "new", "mtu": "1500"})
}

// savedReplayRequireCopied checks that both names hold the leaves.
func savedReplayRequireCopied(t *testing.T, ed *Editor, tree *config.Tree) {
	t.Helper()
	for _, name := range []string{"fresh", "final"} {
		savedReplayRequireLeaves(t, ed, tree, name, map[string]string{"description": "new", "mtu": "1500"})
	}
}

// TestSavedReplaySetThenRename renames an entry that only `set` created, with
// no save in between.
// VALIDATES: the entry is saved and committed under its new name.
// PREVENTS: replay looking for a source the committed file never held.
func TestSavedReplaySetThenRename(t *testing.T) {
	ed := savedReplayEditor(t)
	savedReplaySetFresh(t, ed)
	require.NoError(t, ed.RenameListEntry([]string{"interface"}, "dummy", "fresh", []string{"final"}))
	require.NoError(t, ed.SaveDraft())
	savedReplayRequireRenamed(t, ed, savedReplayCommit(t, ed))
}

// TestSavedReplaySetSaveThenRename saves the entry before the rename.
// VALIDATES: a saved entry is committed under its new name.
// PREVENTS: a stale conflict about an entry nobody else touched.
func TestSavedReplaySetSaveThenRename(t *testing.T) {
	ed := savedReplayEditor(t)
	savedReplaySetFresh(t, ed)
	require.NoError(t, ed.SaveDraft())
	require.NoError(t, ed.RenameListEntry([]string{"interface"}, "dummy", "fresh", []string{"final"}))
	require.NoError(t, ed.SaveDraft())
	savedReplayRequireRenamed(t, ed, savedReplayCommit(t, ed))
}

// TestSavedReplaySetThenCopy copies an entry that only `set` created, with no
// save in between.
// VALIDATES: the entry and its copy are both saved and committed.
// PREVENTS: replay looking for a source the committed file never held.
func TestSavedReplaySetThenCopy(t *testing.T) {
	ed := savedReplayEditor(t)
	savedReplaySetFresh(t, ed)
	require.NoError(t, ed.CopyListEntry([]string{"interface"}, "dummy", "fresh", []string{"final"}))
	require.NoError(t, ed.SaveDraft())
	savedReplayRequireCopied(t, ed, savedReplayCommit(t, ed))
}

// TestSavedReplaySetSaveThenCopy saves the entry before the copy.
// VALIDATES: a saved entry and its copy are both committed.
// PREVENTS: a commit that fails after both saves succeeded.
func TestSavedReplaySetSaveThenCopy(t *testing.T) {
	ed := savedReplayEditor(t)
	savedReplaySetFresh(t, ed)
	require.NoError(t, ed.SaveDraft())
	require.NoError(t, ed.CopyListEntry([]string{"interface"}, "dummy", "fresh", []string{"final"}))
	require.NoError(t, ed.SaveDraft())
	savedReplayRequireCopied(t, ed, savedReplayCommit(t, ed))
}

// savedReplayCreations counts the creation records of the session's change file.
func savedReplayCreations(t *testing.T, ed *Editor) int {
	t.Helper()
	_, ops, err := ed.readChangeFileContent(ed.store, ChangePath(ed.originalPath, ed.session.User))
	require.NoError(t, err)
	count := 0
	for i := range ops {
		if ops[i].Type == config.StructuralOpCreateEntry {
			count++
		}
	}
	return count
}

// TestSavedReplayDeleteThenSetThenRename deletes a committed entry, sets it
// again and renames the new one, with and without a save before the rename.
// VALIDATES: the delete removes the committed entry and the new one is renamed.
// PREVENTS: the delete following the rename, which leaves the committed entry.
func TestSavedReplayDeleteThenSetThenRename(t *testing.T) {
	for _, saved := range []bool{false, true} {
		name := "unsaved"
		if saved {
			name = "saved"
		}
		t.Run(name, func(t *testing.T) {
			ed := savedReplayEditor(t)
			savedReplayDeleteAndSetAgain(t, ed)
			if saved {
				require.NoError(t, ed.SaveDraft())
			}
			require.NoError(t, ed.RenameListEntry([]string{"interface"}, "dummy", "target", []string{"final"}))
			require.NoError(t, ed.SaveDraft())
			require.NoError(t, ed.SaveDraft())
			draft := ed.tree
			for _, tree := range []*config.Tree{draft, savedReplayCommit(t, ed)} {
				assert.Nil(t, walkPath(tree, ed.schema, []string{"interface", "dummy", "target"}))
				savedReplayRequireLeaves(t, ed, tree, "final", map[string]string{"description": "original", "mtu": "1450"})
				assert.Nil(t, walkPath(tree, ed.schema, []string{"interface", "dummy", "final", "unit", "gone"}))
			}
		})
	}
}

// TestSavedReplaySetThenRenameTwice renames an entry only `set` created twice,
// saving in between.
// VALIDATES: the entry has one creation record and one final name.
// PREVENTS: a second record for an entry the first record already creates.
func TestSavedReplaySetThenRenameTwice(t *testing.T) {
	ed := savedReplayEditor(t)
	savedReplaySetFresh(t, ed)
	require.NoError(t, ed.RenameListEntry([]string{"interface"}, "dummy", "fresh", []string{"middle"}))
	require.NoError(t, ed.SaveDraft())
	require.NoError(t, ed.RenameListEntry([]string{"interface"}, "dummy", "middle", []string{"final"}))
	assert.Equal(t, 1, savedReplayCreations(t, ed))
	require.NoError(t, ed.SaveDraft())
	tree := savedReplayCommit(t, ed)
	savedReplayRequireRenamed(t, ed, tree)
	assert.Nil(t, walkPath(tree, ed.schema, []string{"interface", "dummy", "middle"}))
}

// TestSavedReplayToggleThenRename deactivates an entry only `set` created, then
// renames it.
// VALIDATES: the creation is recorded ahead of the operation that names the entry.
// PREVENTS: a deactivation replayed before its entry exists.
func TestSavedReplayToggleThenRename(t *testing.T) {
	ed := savedReplayEditor(t)
	savedReplaySetFresh(t, ed)
	require.NoError(t, ed.DeactivatePath([]string{"interface", "dummy", "fresh"}))
	require.NoError(t, ed.RenameListEntry([]string{"interface"}, "dummy", "fresh", []string{"final"}))
	require.NoError(t, ed.SaveDraft())
	tree := savedReplayCommit(t, ed)
	savedReplayRequireRenamed(t, ed, tree)
	assert.True(t, walkPath(tree, ed.schema, []string{"interface", "dummy", "final"}).IsInactive())
}

// TestSavedReplayCopyOfCommittedOrForeignEntry copies an entry the committed
// configuration holds and one only another session saved.
// VALIDATES: neither gets a creation record of this session.
// PREVENTS: this session claiming, and then committing, another session's entry.
func TestSavedReplayCopyOfCommittedOrForeignEntry(t *testing.T) {
	ed := savedReplayEditor(t)
	require.NoError(t, ed.SetValue([]string{"interface", "dummy", "target"}, "mtu", "1450"))
	require.NoError(t, ed.CopyListEntry([]string{"interface"}, "dummy", "target", []string{"copied"}))
	assert.Zero(t, savedReplayCreations(t, ed), "the committed configuration produces the source")

	other := creationReviewOther(t, ed)
	savedReplaySetFresh(t, other)
	require.NoError(t, other.SaveDraft())
	require.True(t, ed.LoadDraft())
	require.NoError(t, ed.CopyListEntry([]string{"interface"}, "dummy", "fresh", []string{"final"}))
	assert.Zero(t, savedReplayCreations(t, ed), "the source stays the other session's")
	assert.NotContains(t, pendingKinds(ed, ed.session.ID), "set interface dummy fresh")
}
