// Design: docs/architecture/config/change-file-structural-ops.md -- what a save shows of the other logins of the account
// Related: editor_draft.go -- withOtherLogins
// Related: editor_saved_draft.go -- saveNotice

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

// TestSaveNoticeNamesUnshownLogin saves beside a change of another login of the
// account that cannot be shown.
//
// VALIDATES: the save stands, its answer says what is missing on the screen and
// what to do, and the next save that shows everything says nothing.
// PREVENTS: a view that lacks a change with nothing but a log line about it.
func TestSaveNoticeNamesUnshownLogin(t *testing.T) {
	store, _, configPath := noteStopStore(t, "versioned")
	other := resumeAt(t, store, configPath, 1)
	ed := resumeAt(t, store, configPath, 2)
	broken := config.StructuralOp{
		Type: config.StructuralOpRename, User: other.session.User, Source: other.session.Origin,
		Time: other.session.StartTime, ParentPath: []string{"nosuch"}, ListName: "entry", OldKey: "a", NewKey: "b",
	}
	saved := savedDraft{present: true, tree: ed.tree.Clone(), meta: config.NewMetaTree(), record: &config.DraftRecord{}}
	committed := committedLoadTree(t, ed, configPath)

	shown := ed.withOtherLogins(committed, saved, config.NewTree(), config.NewMetaTree(), []config.StructuralOp{broken})
	assert.Same(t, saved.tree, shown.tree)
	notice := ed.saveNotice()
	assert.Contains(t, notice, "Your changes are saved.")
	assert.Contains(t, notice, "Save it in that login, or type discard all there.")

	require.NoError(t, noteSetRouter(ed, noteFirstRouter))
	require.NoError(t, noteSetRouter(other, noteSecondRouter))
	require.NoError(t, ed.SaveDraft())
	assert.Empty(t, ed.saveNotice())
}
