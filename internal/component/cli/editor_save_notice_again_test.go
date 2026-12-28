// Design: docs/architecture/config/change-file-structural-ops.md -- a save says what it could not show
// Related: editor_draft.go -- withOtherLogins
// Related: editor_publishing_note.go -- clearLeftCandidate
// Related: editor_save_notice_test.go -- TestSaveNoticeNamesUnshownLogin

package cli

import (
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/pkg/zefs"
)

// TestSaveNoticeEndsWithItsReason saves after a save that could not show what
// another login typed, once that login has nothing unsaved any more.
//
// VALIDATES: the second save says nothing of the other login.
// PREVENTS: a notice that sends the operator to a login with nothing to save,
// after every save until the editor closes.
func TestSaveNoticeEndsWithItsReason(t *testing.T) {
	store, _, configPath := noteStopStore(t, "versioned")
	ed := resumeAt(t, store, configPath, 1)
	ed.loginsUnshown = errors.New("the rename does not fit")
	require.Contains(t, ed.saveNotice(), "What another login of yours typed")

	require.NoError(t, noteSetRouter(ed, noteFirstRouter))
	require.NoError(t, ed.SaveDraft())
	assert.Empty(t, ed.saveNotice())
}

// TestOfflineCommitClearsCandidateWithoutVersion commits in a store that no
// daemon owns, which holds a candidate pointer whose version is gone.
//
// VALIDATES: the commit clears the pointer and publishes.
// PREVENTS: a backup or an artifact in which every commit is refused, because
// the pointer counts as a candidate and nothing there ever clears it.
func TestOfflineCommitClearsCandidateWithoutVersion(t *testing.T) {
	configPath := writeTestConfig(t, savedReplaySeed)
	store := newTestTreeStore(t, configPath)
	createConfig(t, store, configPath, savedReplaySeed)
	pointer := zefs.KeyConfigCandidate.Key(filepath.Base(configPath))
	require.NoError(t, store.WriteKey(pointer, []byte("20250101-000000.000\n")))
	_, _, _, err := storage.ReadCandidateConfig(store, configPath)
	require.ErrorIs(t, err, fs.ErrNotExist, "the pointer has to name a version that is gone")

	ed, err := NewOfflineSessionEditor(store, configPath, "thomas")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, ed.Close()) })
	require.NoError(t, noteSetRouter(ed, noteFirstRouter))
	result, content, err := ed.CommitSessionCandidate(time.Now())
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	require.NoError(t, ed.NotifyReload())
	require.NoError(t, ed.MarkCommittedContent(content))
	assert.Contains(t, readActive(t, store, configPath), noteFirstRouter)
}
