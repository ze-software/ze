package web

import (
	"io/fs"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/core/opererr"
)

// managerOverUnreadableDraft answers a manager whose next editor of alice opens
// over a saved draft nobody can read, with one unsaved change beside it.
func managerOverUnreadableDraft(t *testing.T) *EditorManager {
	t.Helper()
	mgr := newTestEditorManager(t)
	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "192.0.2.77"))
	require.NoError(t, mgr.SaveDraft("alice"))
	require.NoError(t, mgr.SetValue("alice", []string{"system"}, "host", "typed-before"))
	require.NoError(t, mgr.store.WriteFile(cli.DraftPath(mgr.configPath), []byte("set bgp router-id 192.0.2.99\n"), 0o600))
	mgr.mu.Lock()
	delete(mgr.sessions, "alice")
	mgr.mu.Unlock()

	return mgr
}

// changesOf answers the stored change file of alice, empty when there is none.
func changesOf(t *testing.T, mgr *EditorManager) string {
	t.Helper()
	text, err := mgr.store.ReadFile(cli.ChangePath(mgr.configPath, "alice"))
	if err != nil {
		require.ErrorIs(t, err, fs.ErrNotExist)
	}

	return string(text)
}

// requireUnreadDraft fails unless err is the operator error that names the
// command which clears an unreadable draft.
func requireUnreadDraft(t *testing.T, err error) {
	t.Helper()
	var refusal *opererr.Error
	require.ErrorAs(t, err, &refusal)
	assert.Contains(t, refusal.Problem(), "test.conf.draft cannot be read")
	assert.Equal(t, "discard saved all", refusal.Fix())
}

// TestPendingCountRefusesUnreadableDraft counts the changes of alice while
// nobody can read what she saved.
//
// VALIDATES: the answer is an operator error with the command that clears the
// draft, and no count.
// PREVENTS: a page that says one change waits while a saved one is out of sight.
// MUTATION: the draftUnread check removed from PendingCount.
func TestPendingCountRefusesUnreadableDraft(t *testing.T) {
	mgr := managerOverUnreadableDraft(t)

	count, err := mgr.PendingCount("alice")
	requireUnreadDraft(t, err)
	assert.Zero(t, count)
}

// TestDropPendingRefusesUnreadableDraft asks for a drop while nobody can read
// what alice saved.
//
// VALIDATES: the drop is refused with the command that clears the draft, before
// anybody chooses a path, and what is not saved stays.
// PREVENTS: a choice made without the saved changes, which then drops the rest.
// MUTATION: the draftUnread check removed from DropPending.
func TestDropPendingRefusesUnreadableDraft(t *testing.T) {
	mgr := managerOverUnreadableDraft(t)
	before := changesOf(t, mgr)
	require.Contains(t, before, "typed-before")

	asked := false
	err := mgr.DropPending("alice", func(*CandidateView) ([][]string, error) {
		asked = true
		return [][]string{{"system"}}, nil
	})
	requireUnreadDraft(t, err)
	assert.False(t, asked)
	assert.Equal(t, before, changesOf(t, mgr))
}

// TestEditCandidateRefusesUnreadableDraft edits alice's candidate while nobody
// can read what she saved.
//
// VALIDATES: the edit is refused with the command that clears the draft before
// the planner runs, and the unsaved change stays.
// PREVENTS: a candidate edit overwriting or landing atop an unreadable saved draft.
// MUTATION: the draftUnread guard omitted in EditCandidate.
func TestEditCandidateRefusesUnreadableDraft(t *testing.T) {
	mgr := managerOverUnreadableDraft(t)
	before := changesOf(t, mgr)
	require.Contains(t, before, "typed-before")

	asked := false
	err := mgr.EditCandidate("alice", func(*CandidateView) ([]contract.Edit, error) {
		asked = true
		return []contract.Edit{{Path: []string{"bgp"}, Leaf: "router-id", Value: "192.0.2.88"}}, nil
	})
	requireUnreadDraft(t, err)
	assert.False(t, asked)
	assert.Equal(t, before, changesOf(t, mgr))
}

// TestEditCandidateRefusedLaterEditStagesNothing gives two edits, of which the
// editor refuses the second.
//
// VALIDATES: the editor's refusal is answered, and the first edit is neither
// pending nor in the change file. A change made before stays.
// PREVENTS: a batch that stops half way and leaves its first edits for the next
// commit.
// MUTATION: EditCandidate calling SetValue for each edit, or the restore removed
// from Editor.ApplyEdits.
func TestEditCandidateRefusedLaterEditStagesNothing(t *testing.T) {
	mgr := newTestEditorManager(t)
	require.NoError(t, mgr.SetValue("alice", []string{"system"}, "host", "typed-before"))
	before := changesOf(t, mgr)
	good := contract.Edit{Path: []string{"bgp"}, Leaf: "router-id", Value: "192.0.2.77"}

	err := mgr.EditCandidate("alice", func(*CandidateView) ([]contract.Edit, error) {
		return []contract.Edit{good, {Path: []string{"system"}, Leaf: "no-such-setting", Value: "x"}}, nil
	})
	require.ErrorContains(t, err, "no-such-setting")
	assert.Equal(t, 1, mgr.ChangeCount("alice"))
	assert.Equal(t, before, changesOf(t, mgr))

	us, err := mgr.GetOrCreate("alice")
	require.NoError(t, err)
	assert.NotContains(t, us.editor.WorkingContent(), "192.0.2.77")

	require.NoError(t, mgr.EditCandidate("alice", func(*CandidateView) ([]contract.Edit, error) {
		return []contract.Edit{good}, nil
	}), "the same edit alone is taken")
	assert.Equal(t, 2, mgr.ChangeCount("alice"))
}
