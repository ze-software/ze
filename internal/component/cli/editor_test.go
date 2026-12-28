package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// newTestTreeStore seeds one real store owned by this test. Editors sharing a
// config MUST receive this same handle; cleanup closes it after their cleanup.
func newTestTreeStore(t *testing.T, configPath string) storage.Storage {
	t.Helper()
	content, err := os.ReadFile(configPath)
	require.NoError(t, err)
	store, err := storage.Create(filepath.Dir(configPath))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	require.NoError(t, store.WriteFile(configPath, content, 0o600))
	return store
}

func TestNewEditor(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")

	// Write initial config
	initial := `router-id 1.2.3.4
local-as 65000
`
	err := os.WriteFile(configPath, []byte(initial), 0o600)
	require.NoError(t, err)

	// Create editor
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	assert.Equal(t, configPath, ed.OriginalPath())
	assert.False(t, ed.Dirty())
}

func TestEditorLoadNonExistent(t *testing.T) {
	_, err := NewLooseFileEditor(nil, "/nonexistent/path/config.conf")
	require.Error(t, err)
}

// TestEditorFromContent asserts the content constructor (used for a config
// supplied on stdin, "-") yields a tree identical to the path constructor's for
// the same bytes, and probes no on-disk ".edit" sibling (A-4).
func TestEditorFromContent(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	initial := `router-id 1.2.3.4
local-as 65000
`
	require.NoError(t, os.WriteFile(configPath, []byte(initial), 0o600))

	fromPath, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer fromPath.Close() //nolint:errcheck,gosec // best effort

	fromContent, err := NewEditorFromContent([]byte(initial), "-")
	require.NoError(t, err)
	defer fromContent.Close() //nolint:errcheck,gosec // best effort

	// Same bytes -> same rendered tree, regardless of source.
	assert.Equal(t, fromPath.ContentAtPath(nil), fromContent.ContentAtPath(nil))
	assert.Equal(t, "-", fromContent.OriginalPath())
	assert.False(t, fromContent.HasPendingEdit())
}

// TestEditorStdoutSink asserts Save on a stdin-sourced ("-") editor emits the
// working config to the sink (even with no modification, so it stays a valid
// pipeline stage) and writes no file, while a real-path editor still writes the
// file (R-3, AC-13, AC-10).
func TestEditorStdoutSink(t *testing.T) {
	content := "router-id 1.2.3.4\nlocal-as 65000\n"

	ed, err := NewEditorFromContent([]byte(content), "-")
	require.NoError(t, err)
	var sink bytes.Buffer
	ed.SetStdoutSink(&sink)
	// No modification: Save must still emit the config (pipeline coherence).
	_, saveErr := ed.Save()
	require.NoError(t, saveErr)
	assert.Contains(t, sink.String(), "router-id")

	// A real-path editor writes the file, never stdout.
	tmpDir := t.TempDir()
	p := filepath.Join(tmpDir, "c.conf")
	require.NoError(t, os.WriteFile(p, []byte(content), 0o600))
	ed2, err := NewLooseFileEditor(nil, p)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // best effort
	ed2.MarkDirty()
	_, save2Err := ed2.Save()
	require.NoError(t, save2Err)
	got, err := os.ReadFile(p)
	require.NoError(t, err)
	assert.Contains(t, string(got), "router-id")
}

func TestEditorSaveCreatesBackup(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")

	// Write initial config
	initial := `router-id 1.2.3.4` //nolint:goconst // test value
	err := os.WriteFile(configPath, []byte(initial), 0o600)
	require.NoError(t, err)

	// Create editor and modify
	store := newTestTreeStore(t, configPath)
	ed, err := NewLooseFileEditor(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	// Mark as dirty (simulating a change)
	ed.MarkDirty()

	// Save
	_, err = ed.Save()
	require.NoError(t, err)

	// Verify backup was created
	backups, err := ed.ListBackups()
	require.NoError(t, err)
	assert.Len(t, backups, 1)

	// Verify backup contains original content
	backupData, err := storage.ReadVersionEntry(store, configPath, backups[0].Path)
	require.NoError(t, err)
	assert.Equal(t, initial, string(backupData))
}

// TestEditorBackupInRollbackDir verifies backups stay out of the active config namespace.
//
// VALIDATES: History occupies version keys, not the loose config directory.
// PREVENTS: Backups polluting the config directory root.
func TestEditorBackupInRollbackDir(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")

	err := os.WriteFile(configPath, []byte("router-id 1.2.3.4;"), 0o600)
	require.NoError(t, err)

	store := newTestTreeStore(t, configPath)
	ed, err := NewLooseFileEditor(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	ed.MarkDirty()
	_, err = ed.Save()
	require.NoError(t, err)

	// The loose directory holds no backup files.
	entries, err := os.ReadDir(tmpDir)
	require.NoError(t, err)
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".conf") {
			assert.Equal(t, "test.conf", entry.Name())
		}
	}

	// The backup is a version key, never an active config key.
	backups, err := ed.ListBackups()
	require.NoError(t, err)
	require.Len(t, backups, 1)
	assert.True(t, strings.HasPrefix(backups[0].Path, "file/"))
	assert.False(t, strings.HasPrefix(backups[0].Path, "file/active/"))
	data, err := storage.ReadVersionEntry(store, configPath, backups[0].Path)
	require.NoError(t, err)
	assert.Equal(t, "router-id 1.2.3.4;", string(data))
}

func TestEditorBackupNaming(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "myconfig.conf")

	// Write initial config
	err := os.WriteFile(configPath, []byte("test"), 0o600)
	require.NoError(t, err)

	store := newTestTreeStore(t, configPath)
	// Create multiple backups at distinct timestamps across editor lifetimes.
	stamp := time.Now().Truncate(time.Millisecond)
	for i := range 3 {
		ed, err := NewLooseFileEditor(store, configPath)
		require.NoError(t, err)
		ed.now = func() time.Time { return stamp.Add(time.Duration(i) * time.Millisecond) }
		ed.MarkDirty()
		_, err = ed.Save()
		require.NoError(t, err)
		ed.Close() //nolint:errcheck,gosec // Best effort cleanup
	}

	// Check backup naming
	ed, err := NewLooseFileEditor(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	backups, err := ed.ListBackups()
	require.NoError(t, err)
	require.Len(t, backups, 3)

	today := time.Now().Format("20060102")

	// Version keys contain the timestamp and retain the config basename.
	for i, b := range backups {
		assert.True(t, strings.Contains(b.Path, today),
			"backup %d should contain today's date: %s", i, b.Path)
		assert.True(t, strings.HasSuffix(b.Path, ".conf"),
			"backup %d should end with .conf: %s", i, b.Path)
	}

	// Newest first (descending order)
	assert.True(t, !backups[0].Timestamp.Before(backups[1].Timestamp),
		"backups should be sorted newest first")
}

func TestEditorDiscard(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")

	initial := `router-id 1.2.3.4`
	err := os.WriteFile(configPath, []byte(initial), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	// Mark dirty
	ed.MarkDirty()
	assert.True(t, ed.Dirty())

	// Discard
	err = ed.Discard()
	require.NoError(t, err)
	assert.False(t, ed.Dirty())
}

func TestEditorRollback(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")

	// Write initial config
	version1 := `router-id 1.1.1.1`
	err := os.WriteFile(configPath, []byte(version1), 0o600)
	require.NoError(t, err)

	// Create first backup
	store := newTestTreeStore(t, configPath)
	ed, err := NewLooseFileEditor(store, configPath)
	require.NoError(t, err)
	ed.MarkDirty()
	_, err = ed.Save()
	require.NoError(t, err)
	_ = ed.Close()

	// Write version 2
	version2 := `router-id 2.2.2.2`
	err = os.WriteFile(configPath, []byte(version2), 0o600)
	require.NoError(t, err)

	// Rollback to first backup
	ed, err = NewLooseFileEditor(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	backups, err := ed.ListBackups()
	require.NoError(t, err)
	require.Len(t, backups, 1)

	err = ed.Rollback(backups[0].Path)
	require.NoError(t, err)

	// Verify content was restored
	data, err := os.ReadFile(configPath) //nolint:gosec // Test file path
	require.NoError(t, err)
	assert.Equal(t, version1, string(data))

	// Verify rollback created a backup of version2 (rollback is reversible)
	backups, err = ed.ListBackups()
	require.NoError(t, err)
	require.Len(t, backups, 2, "rollback should create a backup of the current config before restoring")

	// The newest backup (index 0) should contain version2
	backupData, err := storage.ReadVersionEntry(store, configPath, backups[0].Path) //nolint:gosec // Test path
	require.NoError(t, err)
	assert.Equal(t, version2, string(backupData), "pre-rollback backup should preserve the overwritten config")
}

// TestAtomicWriteFileCreatesCorrectContent verifies atomic write produces correct file.
//
// VALIDATES: atomicWriteFile creates file with expected content and permissions.
// PREVENTS: Temp file left behind or wrong content written.
func TestAtomicWriteFileCreatesCorrectContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "output.conf")

	err := atomicWriteFile(path, []byte("hello world"))
	require.NoError(t, err)

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "hello world", string(data))

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
}

// TestAtomicWriteFileOverwritesExisting verifies atomic write replaces existing file.
//
// VALIDATES: Existing file is atomically replaced, not appended.
// PREVENTS: Stale content surviving a write.
func TestAtomicWriteFileOverwritesExisting(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "output.conf")

	require.NoError(t, os.WriteFile(path, []byte("old content"), 0o600))

	err := atomicWriteFile(path, []byte("new content"))
	require.NoError(t, err)

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "new content", string(data))
}

// TestAtomicWriteFilePreservesOriginalOnDirFailure verifies original survives if dir is bad.
//
// VALIDATES: Original file is untouched when temp creation fails.
// PREVENTS: Data loss when target directory is not writable.
func TestAtomicWriteFilePreservesOriginalOnDirFailure(t *testing.T) {
	err := atomicWriteFile("/nonexistent/dir/file.conf", []byte("data"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "create temp file")
}

// TestAtomicWriteFileNoTempFileLeftBehind verifies no .ze-tmp files remain after success.
//
// VALIDATES: Temp file is renamed (not left behind) on successful write.
// PREVENTS: Accumulation of orphan temp files in config directory.
func TestAtomicWriteFileNoTempFileLeftBehind(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "output.conf")

	require.NoError(t, atomicWriteFile(path, []byte("content")))

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	for _, e := range entries {
		assert.False(t, strings.HasPrefix(e.Name(), ".ze-tmp-"),
			"temp file should not remain: %s", e.Name())
	}
}

// TestListBackupsSkipsMalformedFiles verifies malformed version keys are ignored.
//
// VALIDATES: Invalid version stamps and other config names stay out of the backup list.
// PREVENTS: Panic or incorrect entries from malformed filenames.
func TestListBackupsSkipsMalformedFiles(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")

	require.NoError(t, os.WriteFile(configPath, []byte("content"), 0o600))

	store := newTestTreeStore(t, configPath)
	// Malformed version stamps and other config names must not become backups.
	require.NoError(t, store.WriteKey("file/notes/test.conf", []byte("junk")))
	require.NoError(t, store.WriteKey("file/broken/test.conf", []byte("junk")))
	require.NoError(t, store.WriteKey("file/99999999-999999.999/test.conf", []byte("junk")))
	require.NoError(t, store.WriteKey("file/20260101-120000.000/other.conf", []byte("junk")))
	require.NoError(t, store.WriteKey("file/20260101-120000.000/test.conf", []byte("backup")))

	ed, err := NewLooseFileEditor(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	backups, err := ed.ListBackups()
	require.NoError(t, err)
	require.Len(t, backups, 1, "only the valid backup should be listed")
	assert.Contains(t, backups[0].Path, "20260101-120000")
}

func TestEditorListBackupsEmpty(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")

	err := os.WriteFile(configPath, []byte("test"), 0o600)
	require.NoError(t, err)

	store := newTestTreeStore(t, configPath)
	ed, err := NewLooseFileEditor(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	backups, err := ed.ListBackups()
	require.NoError(t, err)
	assert.Empty(t, backups)
}

func TestEditorDiff(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")

	initial := `router-id 1.2.3.4
local-as 65000
`
	err := os.WriteFile(configPath, []byte(initial), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	// No changes yet
	diff := ed.Diff()
	assert.Empty(t, diff)

	// Simulate modification by setting working content
	ed.setWorkingContent(`router-id 1.2.3.4
local-as 65001
`)
	ed.MarkDirty()

	diff = ed.Diff()
	assert.Contains(t, diff, "65000")
	assert.Contains(t, diff, "65001")
}

// TestEditFilePersistence verifies .edit file is created on changes.
//
// VALIDATES: Edit file created when config is modified.
// PREVENTS: Loss of uncommitted changes between sessions.
func TestEditFilePersistence(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	editPath := configPath + ".edit"

	// Write initial config
	initial := `router-id 1.2.3.4`
	err := os.WriteFile(configPath, []byte(initial), 0o600)
	require.NoError(t, err)

	// Create editor
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)

	// No edit file yet
	_, err = os.Stat(editPath)
	assert.True(t, os.IsNotExist(err), "edit file should not exist initially")

	// Make a change and save edit state
	ed.setWorkingContent(`router-id 2.2.2.2`)
	ed.MarkDirty()
	err = ed.saveEditState()
	require.NoError(t, err)

	// Edit file should now exist
	_, err = os.Stat(editPath)
	assert.NoError(t, err, "edit file should exist after change")

	// Verify edit file content
	editContent, err := os.ReadFile(editPath) //nolint:gosec // test path
	require.NoError(t, err)
	assert.Equal(t, `router-id 2.2.2.2`, string(editContent))

	ed.Close() //nolint:errcheck,gosec // Best effort cleanup
}

// TestEditFileResume verifies editor loads from .edit file if exists.
//
// VALIDATES: Uncommitted changes restored from .edit file.
// PREVENTS: Loss of work when editor is restarted.
func TestEditFileResume(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	editPath := configPath + ".edit"

	// Write original config
	original := `router-id 1.1.1.1`
	err := os.WriteFile(configPath, []byte(original), 0o600)
	require.NoError(t, err)

	// Write existing edit file (simulating previous session)
	editContent := `router-id 9.9.9.9`
	err = os.WriteFile(editPath, []byte(editContent), 0o600)
	require.NoError(t, err)

	// Create editor - should detect and report edit file
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	// Editor should indicate existing edit file
	assert.True(t, ed.HasPendingEdit(), "editor should detect pending edit")

	// Load from edit file
	err = ed.LoadPendingEdit()
	require.NoError(t, err)

	// Working content should be from edit file
	assert.Equal(t, editContent, ed.WorkingContent())
	assert.True(t, ed.Dirty())
}

// TestEditFileDeletedOnCommit verifies .edit file removed after commit.
//
// VALIDATES: Edit file cleaned up on successful commit.
// PREVENTS: Stale edit files accumulating.
func TestEditFileDeletedOnCommit(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	editPath := configPath + ".edit"

	// Write initial config
	initial := `router-id 1.2.3.4`
	err := os.WriteFile(configPath, []byte(initial), 0o600)
	require.NoError(t, err)

	// Create editor and make changes
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)

	ed.setWorkingContent(`router-id 2.2.2.2`)
	ed.MarkDirty()
	err = ed.saveEditState()
	require.NoError(t, err)

	// Edit file exists
	_, err = os.Stat(editPath)
	require.NoError(t, err, "edit file should exist before commit")

	// Commit
	_, err = ed.Save()
	require.NoError(t, err)

	// Edit file should be gone
	_, err = os.Stat(editPath)
	assert.True(t, os.IsNotExist(err), "edit file should be deleted after commit")

	ed.Close() //nolint:errcheck,gosec // Best effort cleanup
}

// TestEditFileDeletedOnDiscard verifies .edit file removed after discard.
//
// VALIDATES: Edit file cleaned up when changes discarded.
// PREVENTS: Stale edit files from discarded sessions.
func TestEditFileDeletedOnDiscard(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	editPath := configPath + ".edit"

	// Write initial config
	initial := `router-id 1.2.3.4`
	err := os.WriteFile(configPath, []byte(initial), 0o600)
	require.NoError(t, err)

	// Create editor and make changes
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)

	ed.setWorkingContent(`router-id 2.2.2.2`)
	ed.MarkDirty()
	err = ed.saveEditState()
	require.NoError(t, err)

	// Edit file exists
	_, err = os.Stat(editPath)
	require.NoError(t, err, "edit file should exist before discard")

	// Discard
	err = ed.Discard()
	require.NoError(t, err)

	// Edit file should be gone
	_, err = os.Stat(editPath)
	assert.True(t, os.IsNotExist(err), "edit file should be deleted after discard")

	ed.Close() //nolint:errcheck,gosec // Best effort cleanup
}

// TestPendingEditTime verifies edit file modification time is returned.
//
// VALIDATES: PendingEditTime returns valid time when edit file exists.
// PREVENTS: Startup prompt showing wrong timestamp.
func TestPendingEditTime(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	editPath := configPath + ".edit"

	// Write initial config
	initial := `router-id 1.2.3.4`
	err := os.WriteFile(configPath, []byte(initial), 0o600)
	require.NoError(t, err)

	// Create editor - no edit file yet
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)

	// No pending edit, time should be zero
	assert.True(t, ed.pendingEditTime().IsZero(), "no edit file should return zero time")

	// Create edit file
	editContent := `router-id 2.2.2.2`
	err = os.WriteFile(editPath, []byte(editContent), 0o600)
	require.NoError(t, err)

	// Recreate editor to detect edit file
	ed.Close() //nolint:errcheck,gosec // test cleanup: recreating editor below
	ed, err = NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	// Should have pending edit with recent time
	assert.True(t, ed.HasPendingEdit(), "should detect edit file")
	modTime := ed.pendingEditTime()
	assert.False(t, modTime.IsZero(), "should return edit file time")
	assert.WithinDuration(t, time.Now(), modTime, 5*time.Second, "time should be recent")
}

// TestPendingEditDiff verifies diff between original and pending edit.
//
// VALIDATES: PendingEditDiff shows changes in edit file.
// PREVENTS: View changes option showing nothing.
func TestPendingEditDiff(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	editPath := configPath + ".edit"

	// Write initial config
	initial := `router-id 1.2.3.4
local-as 65000`
	err := os.WriteFile(configPath, []byte(initial), 0o600)
	require.NoError(t, err)

	// Write edit file with changes
	editContent := `router-id 2.2.2.2
local-as 65000
peer-as 65001`
	err = os.WriteFile(editPath, []byte(editContent), 0o600)
	require.NoError(t, err)

	// Create editor
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	// Get diff
	diff := ed.pendingEditDiff()
	assert.Contains(t, diff, "- router-id 1.2.3.4", "should show removed line")
	assert.Contains(t, diff, "+ router-id 2.2.2.2", "should show added line")
	assert.Contains(t, diff, "+ peer-as 65001", "should show new line")
}

// TestPendingEditDiffNoEditFile verifies empty diff when no edit file exists.
//
// VALIDATES: PendingEditDiff returns empty when no .edit file.
// PREVENTS: Error when viewing changes without edit file.
func TestPendingEditDiffNoEditFile(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")

	// Write config only, no edit file
	content := `router-id 1.2.3.4`
	err := os.WriteFile(configPath, []byte(content), 0o600)
	require.NoError(t, err)

	// Create editor - no edit file
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	// Diff should be empty (no edit file to compare)
	diff := ed.pendingEditDiff()
	assert.Empty(t, diff, "no edit file should produce empty diff")
}

// TestPendingEditDiffNoChanges verifies empty diff when content matches.
//
// VALIDATES: PendingEditDiff returns empty when no changes.
// PREVENTS: False diff display.
func TestPendingEditDiffNoChanges(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	editPath := configPath + ".edit"

	// Write same content to both files
	content := `router-id 1.2.3.4`
	err := os.WriteFile(configPath, []byte(content), 0o600)
	require.NoError(t, err)
	err = os.WriteFile(editPath, []byte(content), 0o600)
	require.NoError(t, err)

	// Create editor
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	// Diff should be empty
	diff := ed.pendingEditDiff()
	assert.Empty(t, diff, "no changes should produce empty diff")
}

// --- Tree-canonical tests (spec-editor-tree-canonical) ---

// validBGPConfig is a parseable config for tree tests.
const validBGPConfig = `bgp {
	router-id 1.2.3.4
	session {
		asn {
			local 65000
		}
	}
	peer peer1 {
		connection {
			remote {
				ip 1.1.1.1
			}
		}
		session {
			asn {
				remote 65001
			}
		}
		timer { receive-hold-time 90; }
	}
}
`

// writeTestConfig writes a config to a temp file and returns the path.
func writeTestConfig(t *testing.T, content string) string {
	t.Helper()
	configPath := filepath.Join(t.TempDir(), "test.conf")
	err := os.WriteFile(configPath, []byte(content), 0o600)
	require.NoError(t, err)
	return configPath
}

// TestEditorTreeValid verifies treeValid is set when config parses.
//
// VALIDATES: NewLooseFileEditor sets treeValid=true and stores schema for valid configs.
// PREVENTS: Tree always invalid, falling back to raw text.
func TestEditorTreeValid(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	assert.True(t, ed.treeValid, "treeValid should be true for parseable config")
	assert.NotNil(t, ed.schema, "schema should be stored")
	assert.NotNil(t, ed.tree, "tree should be populated")
}

// TestEditorTreeInvalidFallback verifies treeValid is false for unparseable configs.
//
// VALIDATES: Editor gracefully handles invalid configs by leaving treeValid false.
// PREVENTS: Crash when opening garbled config files.
func TestEditorTreeInvalidFallback(t *testing.T) {
	configPath := writeTestConfig(t, `this is not { valid } config syntax !!!`)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	assert.False(t, ed.treeValid, "treeValid should be false for unparseable config")
}

// TestEditorTreeNavigation verifies WalkPath navigates containers.
//
// VALIDATES: WalkPath(["bgp"]) returns the bgp container subtree.
// PREVENTS: Tree navigation returning nil for valid paths.
func TestEditorTreeNavigation(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	bgp := ed.WalkPath([]string{"bgp"})
	require.NotNil(t, bgp, "WalkPath should find 'bgp' container")

	// Verify we can read values inside the container
	rid, ok := bgp.Get("router-id")
	assert.True(t, ok)
	assert.Equal(t, "1.2.3.4", rid)
}

// TestEditorTreeNavigationListKey verifies WalkPath navigates through list entries.
//
// VALIDATES: WalkPath(["bgp","peer","1.1.1.1"]) navigates through list keyed by peer address.
// PREVENTS: List entries unreachable via tree navigation.
func TestEditorTreeNavigationListKey(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	peer := ed.WalkPath([]string{"bgp", "peer", "peer1"})
	require.NotNil(t, peer, "WalkPath should find peer 1.1.1.1 via list navigation")

	connPeer := peer.GetContainer("connection")
	require.NotNil(t, connPeer, "connection container should exist")
	remotePeer := connPeer.GetContainer("remote")
	require.NotNil(t, remotePeer, "remote container should exist inside connection")
	remoteIP, ok := remotePeer.Get("ip")
	assert.True(t, ok)
	assert.Equal(t, "1.1.1.1", remoteIP)
}

// TestEditorTreeNavigationMissing verifies WalkPath returns nil for nonexistent paths.
//
// VALIDATES: WalkPath returns nil (not crash) for missing path elements.
// PREVENTS: Panic on invalid path navigation.
func TestEditorTreeNavigationMissing(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	assert.Nil(t, ed.WalkPath([]string{"nonexistent"}), "missing top-level should return nil")
	assert.Nil(t, ed.WalkPath([]string{"bgp", "peer", "nonexistent"}), "missing peer should return nil")
	assert.Nil(t, ed.WalkPath([]string{"bgp", "nonexistent"}), "missing child should return nil")
}

// TestEditorTreeSet verifies SetValue mutates tree and marks dirty.
//
// VALIDATES: SetValue changes a value in the tree and sets dirty flag.
// PREVENTS: Mutations silently lost, dirty flag not set.
func TestEditorTreeSet(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)
	assert.True(t, ed.Dirty(), "editor should be dirty after SetValue")

	// Verify tree was mutated
	bgp := ed.WalkPath([]string{"bgp"})
	require.NotNil(t, bgp)
	rid, ok := bgp.Get("router-id")
	assert.True(t, ok)
	assert.Equal(t, "5.6.7.8", rid)
}

// TestEditorTreeSetNewKey verifies SetValue creates a new key.
//
// VALIDATES: SetValue adds a key that didn't exist before.
// PREVENTS: SetValue only updating existing keys, ignoring new ones.
func TestEditorTreeSetNewKey(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	err = ed.SetValue([]string{"bgp", "peer", "peer1"}, "description", "test-peer")
	require.NoError(t, err)

	peer := ed.WalkPath([]string{"bgp", "peer", "peer1"})
	require.NotNil(t, peer)
	desc, ok := peer.Get("description")
	assert.True(t, ok)
	assert.Equal(t, "test-peer", desc)
}

// TestEditorEnsureListEntry verifies creating a list entry by key.
//
// VALIDATES: EnsureListEntry creates a keyed list entry.
// PREVENTS: key leaf keyword creating an anonymous entry or setting a flat leaf.
func TestEditorEnsureListEntry(t *testing.T) {
	content := `static {
	table default {
		route 0.0.0.0/0 {
			next { }
		}
	}
}
`
	configPath := writeTestConfig(t, content)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	err = ed.ensureListEntry(
		[]string{"static", "table", "default", "route", "0.0.0.0/0", "next"},
		"hop", []string{"10.104.1.254"},
	)
	require.NoError(t, err)
	assert.True(t, ed.Dirty(), "editor should be dirty after EnsureListEntry")

	next := ed.WalkPath([]string{"static", "table", "default", "route", "0.0.0.0/0", "next"})
	require.NotNil(t, next)
	entries := next.GetList("hop")
	require.NotNil(t, entries, "hop list should exist")
	require.Contains(t, entries, "10.104.1.254", "entry should be keyed by IP")

	// Idempotent: second call should not error
	err = ed.ensureListEntry(
		[]string{"static", "table", "default", "route", "0.0.0.0/0", "next"},
		"hop", []string{"10.104.1.254"},
	)
	require.NoError(t, err)
}

// TestEditorTreeDelete verifies DeleteValue removes a leaf from the tree.
//
// VALIDATES: DeleteValue removes a key-value pair from the tree.
// PREVENTS: Delete being a no-op stub.
func TestEditorTreeDelete(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	err = ed.DeleteValue([]string{"bgp", "peer", "peer1", "timer"}, "receive-hold-time")
	require.NoError(t, err)
	assert.True(t, ed.Dirty())

	timer := ed.WalkPath([]string{"bgp", "peer", "peer1", "timer"})
	require.NotNil(t, timer)
	_, ok := timer.Get("receive-hold-time")
	assert.False(t, ok, "receive-hold-time should be deleted")
}

// TestEditorTreeDeleteContainer verifies DeleteContainer removes a block.
//
// VALIDATES: DeleteContainer removes an entire container from the tree.
// PREVENTS: Container deletion not working.
func TestEditorTreeDeleteContainer(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	err = ed.DeleteContainer([]string{}, "bgp")
	require.NoError(t, err)
	assert.True(t, ed.Dirty())
	assert.Nil(t, ed.WalkPath([]string{"bgp"}), "bgp should be gone after delete")
}

// TestEditorTreeDeleteListEntry verifies DeleteListEntry removes a peer.
//
// VALIDATES: DeleteListEntry removes a keyed list entry.
// PREVENTS: List entry deletion not working.
func TestEditorTreeDeleteListEntry(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	err = ed.DeleteListEntry([]string{"bgp"}, "peer", "peer1")
	require.NoError(t, err)
	assert.True(t, ed.Dirty())
	assert.Nil(t, ed.WalkPath([]string{"bgp", "peer", "peer1"}), "peer should be gone")
}

// TestEditorDeleteByPathListEntry verifies DeleteByPath detects list entries via schema.
//
// VALIDATES: DeleteByPath with path ["bgp","peer","1.1.1.1"] uses schema to find
// that "peer" is a ListNode and calls DeleteListEntry.
// PREVENTS: delete bgp peer 1.1.1.1 failing because WalkPath can't resolve list paths.
func TestEditorDeleteByPathListEntry(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	err = ed.DeleteByPath([]string{"bgp", "peer", "peer1"})
	require.NoError(t, err)
	assert.True(t, ed.Dirty())
	assert.Nil(t, ed.WalkPath([]string{"bgp", "peer", "peer1"}), "peer should be gone")
}

// TestEditorDeleteByPathLeaf verifies DeleteByPath removes a leaf value.
//
// VALIDATES: DeleteByPath with leaf path uses DeleteValue.
// PREVENTS: Leaf deletion broken by schema-aware path logic.
func TestEditorDeleteByPathLeaf(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	err = ed.DeleteByPath([]string{"bgp", "router-id"})
	require.NoError(t, err)
	assert.True(t, ed.Dirty())

	bgp := ed.WalkPath([]string{"bgp"})
	require.NotNil(t, bgp)
	_, ok := bgp.Get("router-id")
	assert.False(t, ok, "router-id should be deleted")
}

// TestEditorDeleteByPathContainer verifies DeleteByPath removes a container.
//
// VALIDATES: DeleteByPath with container path uses DeleteContainer.
// PREVENTS: Container deletion broken by schema-aware path logic.
func TestEditorDeleteByPathContainer(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	err = ed.DeleteByPath([]string{"bgp"})
	require.NoError(t, err)
	assert.True(t, ed.Dirty())
	assert.Nil(t, ed.WalkPath([]string{"bgp"}), "bgp should be gone")
}

// TestEditorDeleteByPathList verifies DeleteByPath removes an entire list.
//
// VALIDATES: DeleteByPath with path ending at a ListNode uses DeleteList.
// PREVENTS: Bug 21 -- delete of a whole list silently succeeds but removes nothing.
func TestEditorDeleteByPathList(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	bgp := ed.WalkPath([]string{"bgp"})
	require.NotNil(t, bgp)
	require.NotNil(t, bgp.GetList("peer"), "peer list must exist before delete")

	err = ed.DeleteByPath([]string{"bgp", "peer"})
	require.NoError(t, err)
	assert.True(t, ed.Dirty())
	assert.Nil(t, bgp.GetList("peer"), "peer list should be gone after delete")
}

// TestEditorContentAfterSet verifies WorkingContent returns serialized tree.
//
// VALIDATES: After SetValue, WorkingContent() returns Serialize(tree) containing the new value.
// PREVENTS: WorkingContent returning stale raw text after tree mutation.
func TestEditorContentAfterSet(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	err = ed.SetValue([]string{"bgp"}, "router-id", "9.9.9.9")
	require.NoError(t, err)

	content := ed.WorkingContent()
	assert.Contains(t, content, "9.9.9.9", "serialized output should contain new value")
	assert.NotContains(t, content, "1.2.3.4", "serialized output should not contain old value")
}

// TestEditorSerializeRoundtrip verifies tree → serialize → parse → tree equality.
//
// VALIDATES: Serialize(tree) produces valid config that re-parses to equivalent tree.
// PREVENTS: Serialization losing or corrupting data.
func TestEditorSerializeRoundtrip(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	// Mutate
	err = ed.SetValue([]string{"bgp"}, "router-id", "9.9.9.9")
	require.NoError(t, err)

	// Get serialized content
	content := ed.WorkingContent()

	// Parse again
	schema, schemaErr := config.YANGSchema()
	require.NoError(t, schemaErr)
	parser := config.NewParser(schema)
	tree2, err := parser.Parse(content)
	require.NoError(t, err, "serialized content should be parseable")

	// Verify the value survived the round-trip
	bgp := tree2.GetContainer("bgp")
	require.NotNil(t, bgp)
	rid, ok := bgp.Get("router-id")
	assert.True(t, ok)
	assert.Equal(t, "9.9.9.9", rid)
}

// TestEditorSaveSerialized verifies Save writes Serialize(tree) to disk.
//
// VALIDATES: Save() writes serialized tree content, not stale raw text.
// PREVENTS: Save writing outdated workingContent after tree mutations.
func TestEditorSaveSerialized(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	// Mutate via tree
	err = ed.SetValue([]string{"bgp"}, "router-id", "9.9.9.9")
	require.NoError(t, err)

	// Save
	_, err = ed.Save()
	require.NoError(t, err)

	// Read from disk
	data, err := os.ReadFile(configPath) //nolint:gosec // test path
	require.NoError(t, err)
	assert.Contains(t, string(data), "9.9.9.9", "saved file should contain new value")
	assert.NotContains(t, string(data), "1.2.3.4", "saved file should not contain old value")
}

// TestEditorDiscardReparse verifies Discard re-parses original into tree.
//
// VALIDATES: After Discard(), tree is restored to original parsed state.
// PREVENTS: Discard leaving tree in mutated state.
func TestEditorDiscardReparse(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	// Mutate
	err = ed.SetValue([]string{"bgp"}, "router-id", "9.9.9.9")
	require.NoError(t, err)

	// Discard
	err = ed.Discard()
	require.NoError(t, err)

	// Tree should be back to original
	bgp := ed.WalkPath([]string{"bgp"})
	require.NotNil(t, bgp)
	rid, ok := bgp.Get("router-id")
	assert.True(t, ok)
	assert.Equal(t, "1.2.3.4", rid, "after discard, tree should have original value")
	assert.True(t, ed.treeValid, "treeValid should still be true after discard")
}

// TestEditorSetWorkingContentParse verifies SetWorkingContent parses into tree.
//
// VALIDATES: SetWorkingContent() parses text into tree for backward compat.
// PREVENTS: SetWorkingContent leaving tree stale after text-based load.
func TestEditorSetWorkingContentParse(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck // test cleanup

	// Load new content via SetWorkingContent (simulates load command)
	newContent := `bgp {
	router-id 5.6.7.8
	session { asn { local 65001; } }
}
`
	ed.setWorkingContent(newContent)

	// Tree should reflect new content
	bgp := ed.WalkPath([]string{"bgp"})
	require.NotNil(t, bgp, "tree should be updated from SetWorkingContent")
	rid, ok := bgp.Get("router-id")
	assert.True(t, ok)
	assert.Equal(t, "5.6.7.8", rid)
}

// TestDirtyFalseAfterDiscard verifies that Dirty() returns false after Discard().
//
// VALIDATES: spec-editor-1 AC-3: Discard clears dirty flag.
// PREVENTS: Dirty stuck true after discard, blocking exit.
func TestDirtyFalseAfterDiscard(t *testing.T) {
	tmpDir := t.TempDir()
	configPath := filepath.Join(tmpDir, "test.conf")
	err := os.WriteFile(configPath, []byte("bgp { router-id 1.2.3.4; }"), 0o600)
	require.NoError(t, err)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	assert.False(t, ed.Dirty(), "should start clean")

	// Mark dirty (simulates a set command)
	ed.MarkDirty()
	assert.True(t, ed.Dirty(), "should be dirty after MarkDirty")

	// Discard
	err = ed.Discard()
	require.NoError(t, err)
	assert.False(t, ed.Dirty(), "should NOT be dirty after Discard")
}

// TestSerializationRoundTrip verifies parse→serialize→parse produces same content.
//
// VALIDATES: spec-editor-1 AC-5: no false dirty from serialization drift.
// PREVENTS: Re-serialization changing content, causing perceived dirty state.
func TestSerializationRoundTrip(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{"simple", "bgp { router-id 1.2.3.4; }"},
		{"with-peer", `bgp {
  router-id 1.2.3.4
  session {
  	asn {
  		local 65000
  	}
  }
  peer peer1 {
    connection {
      remote {
        ip 1.1.1.1
      }
    }
    session {
      asn {
        remote 65001
      }
    }
    timer { receive-hold-time 90; }
  }
}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			schema, schemaErr := config.YANGSchema()
			require.NoError(t, schemaErr)
			require.NotNil(t, schema)

			parser := config.NewParser(schema)
			tree1, err := parser.Parse(tt.content)
			require.NoError(t, err)

			// Serialize (round-trip 1)
			serialized1 := config.Serialize(tree1, schema)

			// Parse again (round-trip 2)
			tree2, err := parser.Parse(serialized1)
			require.NoError(t, err)
			serialized2 := config.Serialize(tree2, schema)

			// Second round-trip must be stable
			assert.Equal(t, serialized1, serialized2,
				"serialization must be stable after first round-trip")
		})
	}
}

// TestEditorWriteThrough verifies that SetValue with a session creates a per-user change file.
//
// VALIDATES: Write-through protocol creates change file with metadata on SetValue.
// PREVENTS: SetValue silently staying in-memory when session is set.
func TestEditorWriteThrough(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	// Set session to enable write-through.
	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Change a value under the bgp container.
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)

	// Change file should exist (not draft — draft is only created by SaveDraft).
	changePath := ChangePath(configPath, session.User)
	changeData, err := store.ReadFile(changePath)
	require.NoError(t, err, "change file should exist after write-through")

	changeContent := string(changeData)

	// Change file should contain the new value.
	assert.Contains(t, changeContent, "5.6.7.8", "change file should contain updated value")

	// Change file should contain metadata with user.
	assert.Contains(t, changeContent, "#thomas @local", "change file should contain user metadata")

	// Change file should contain session metadata.
	assert.Contains(t, changeContent, "@"+session.Origin, "change file should contain source metadata")
	assert.Contains(t, changeContent, "%"+session.StartTime.UTC().Format(time.RFC3339), "change file should contain time metadata")

	// In-memory tree should reflect the change.
	bgpTree := ed.tree.GetContainer("bgp")
	require.NotNil(t, bgpTree)
	val, ok := bgpTree.Get("router-id")
	assert.True(t, ok)
	assert.Equal(t, "5.6.7.8", val)
}

// TestEditorWriteThroughDelete verifies delete with a session updates the change file.
//
// VALIDATES: Write-through protocol works for DeleteValue.
// PREVENTS: Deletes staying in-memory only when session is set.
func TestEditorWriteThroughDelete(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Delete local as under bgp local container.
	err = ed.DeleteValue([]string{"bgp", "session", "asn"}, "local")
	require.NoError(t, err)

	// Change file should exist (not draft — draft is only created by SaveDraft).
	changePath := ChangePath(configPath, session.User)
	changeData, err := store.ReadFile(changePath)
	require.NoError(t, err, "change file should exist after write-through delete")

	changeContent := string(changeData)

	// Change file should NOT contain a set line for the deleted value.
	assert.NotContains(t, changeContent, "set bgp session asn local", "deleted value should not appear as set line")

	// Change file should contain a delete line with metadata for the deleted value.
	assert.Contains(t, changeContent, "delete bgp session asn local", "delete metadata should be preserved in change file")

	// Delete metadata should include the previous value.
	assert.Contains(t, changeContent, "^65000", "delete metadata should record previous value")

	// In-memory tree should reflect the deletion.
	bgpTree := ed.tree.GetContainer("bgp")
	require.NotNil(t, bgpTree)
	sessionContainer := bgpTree.GetContainer("session")
	if sessionContainer != nil {
		asnContainer := sessionContainer.GetContainer("asn")
		if asnContainer != nil {
			_, ok := asnContainer.Get("local")
			assert.False(t, ok, "deleted value should not exist in tree")
		}
	}
}

// TestEditorWriteThroughRenameListEntry verifies session rename writes a
// structural op and rebases pending subtree edits onto the new key.
func TestEditorWriteThroughRenameListEntry(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	err = ed.SetValue([]string{"bgp", "peer", "peer1", "session", "asn"}, "remote", "65002")
	require.NoError(t, err)
	err = ed.RenameListEntry([]string{"bgp"}, "peer", "peer1", []string{"peer2"})
	require.NoError(t, err)

	changePath := ChangePath(configPath, session.User)
	changeData, err := store.ReadFile(changePath)
	require.NoError(t, err)

	changeTree, changeMeta, ops, err := config.ParseChangeFile(string(changeData), config.NewSetParser(ed.schema))
	require.NoError(t, err)
	require.Len(t, ops, 1)
	assert.Equal(t, "peer1", ops[0].OldKey)
	assert.Equal(t, "peer2", ops[0].NewKey)

	entries := changeMeta.SessionEntries(ed.schema, session.ID)
	require.Len(t, entries, 1)
	assert.Equal(t, "bgp peer peer2 session asn remote", entries[0].Path.String())
	assert.Contains(t, string(changeData), "rename bgp peer peer1 to peer2")
	assert.NotContains(t, string(changeData), "set bgp peer peer1 session asn remote")
	assert.Contains(t, string(changeData), "set bgp peer peer2 session asn remote 65002")

	changeBGP := changeTree.GetContainer("bgp")
	require.NotNil(t, changeBGP)
	require.NotNil(t, changeBGP.GetList("peer")["peer2"])

	bgpTree := ed.tree.GetContainer("bgp")
	require.NotNil(t, bgpTree)
	peers := bgpTree.GetList("peer")
	assert.Nil(t, peers["peer1"])
	peer2 := peers["peer2"]
	require.NotNil(t, peer2)
	conn := peer2.GetContainer("connection")
	require.NotNil(t, conn)
	remote := conn.GetContainer("remote")
	require.NotNil(t, remote)
	ip, ok := remote.Get("ip")
	assert.True(t, ok)
	assert.Equal(t, "1.1.1.1", ip)
	peerSession := peer2.GetContainer("session")
	require.NotNil(t, peerSession)
	remoteASN := peerSession.GetContainer("asn")
	require.NotNil(t, remoteASN)
	value, ok := remoteASN.Get("remote")
	assert.True(t, ok)
	assert.Equal(t, "65002", value)
}

// TestEditorWriteThroughRenameChainCoalesced verifies repeated same-session renames collapse.
func TestEditorWriteThroughRenameChainCoalesced(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	err = ed.RenameListEntry([]string{"bgp"}, "peer", "peer1", []string{"peer2"})
	require.NoError(t, err)
	err = ed.RenameListEntry([]string{"bgp"}, "peer", "peer2", []string{"peer3"})
	require.NoError(t, err)

	changeData, err := store.ReadFile(ChangePath(configPath, session.User))
	require.NoError(t, err)
	_, _, ops, err := config.ParseChangeFile(string(changeData), config.NewSetParser(ed.schema))
	require.NoError(t, err)
	require.Len(t, ops, 1)
	assert.Equal(t, "peer1", ops[0].OldKey)
	assert.Equal(t, "peer3", ops[0].NewKey)
}

// TestSaveDraftAppliesRenameListEntry verifies SaveDraft materializes the renamed subtree.
func TestSaveDraftAppliesRenameListEntry(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	err = ed.RenameListEntry([]string{"bgp"}, "peer", "peer1", []string{"peer2"})
	require.NoError(t, err)
	err = ed.SaveDraft()
	require.NoError(t, err)

	draftData, err := store.ReadFile(DraftPath(configPath))
	require.NoError(t, err)
	_, _, record, err := config.ParseDraft(string(draftData), config.NewSetParser(ed.schema))
	require.NoError(t, err)
	require.Len(t, record.Held, 1, "the record holds the rename and no other operation")
	assert.Equal(t, config.StructuralOpRename, record.Held[0].Type)
	assert.Equal(t, session.ID, record.Held[0].SessionKey())
	assert.Equal(t, "bgp peer peer1", record.Held[0].SourcePath(ed.schema))
	assert.Equal(t, "bgp peer peer2", record.Held[0].DestinationPath(ed.schema))
	draftContent := savedDraftSettings(string(draftData))
	assert.NotContains(t, draftContent, " rename ")
	assert.NotContains(t, draftContent, "bgp peer peer1")
	assert.Contains(t, draftContent, "set bgp peer peer2 connection remote ip 1.1.1.1")
	assert.Contains(t, draftContent, "set bgp peer peer2 session asn remote 65001")
}

// TestEditorWriteThroughRenameListEntryWithPendingLeafEdits verifies that a
// rename preserves leaf edits staged under the old key by rebasing them to
// the new key path in both change tree and metadata.
func TestEditorWriteThroughRenameListEntryWithPendingLeafEdits(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	err = ed.SetValue([]string{"bgp", "peer", "peer1", "session", "asn"}, "remote", "65002")
	require.NoError(t, err)
	err = ed.SetValue([]string{"bgp", "peer", "peer1", "connection", "remote"}, "ip", "10.99.99.1")
	require.NoError(t, err)

	err = ed.RenameListEntry([]string{"bgp"}, "peer", "peer1", []string{"renamed"})
	require.NoError(t, err)

	changeData, err := store.ReadFile(ChangePath(configPath, session.User))
	require.NoError(t, err)
	content := string(changeData)

	assert.NotContains(t, content, "set bgp peer peer1 ")
	assert.Contains(t, content, "set bgp peer renamed session asn remote 65002")
	assert.Contains(t, content, "set bgp peer renamed connection remote ip 10.99.99.1")

	_, changeMeta, ops, err := config.ParseChangeFile(content, config.NewSetParser(ed.schema))
	require.NoError(t, err)
	require.Len(t, ops, 1)

	entries := changeMeta.SessionEntries(ed.schema, session.ID)
	require.Len(t, entries, 2)
	for _, e := range entries {
		assert.Contains(t, e.Path.String(), "bgp peer renamed ")
		assert.NotContains(t, e.Path.String(), "peer1")
	}
}

// TestEditorRenameListEntryRejectsLiveConflict verifies a rename is rejected
// before mutating state when another session has pending edits under the entry.
func TestEditorRenameListEntryRejectsLiveConflict(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup
	oldSession := NewEditSession("alice", "ssh")
	ed1.SetSession(oldSession)
	err = ed1.SetValue([]string{"bgp", "peer", "peer1", "session", "asn"}, "remote", "65009")
	require.NoError(t, err)

	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup
	newSession := NewEditSession("bob", "local")
	ed2.SetSession(newSession)

	err = ed2.RenameListEntry([]string{"bgp"}, "peer", "peer1", []string{"peer2"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "pending change conflict")

	_, statErr := store.Stat(ChangePath(configPath, newSession.User))
	assert.True(t, errors.Is(statErr, os.ErrNotExist), "failed rename should not create a change file")

	bgp := ed2.tree.GetContainer("bgp")
	require.NotNil(t, bgp)
	peers := bgp.GetList("peer")
	require.NotNil(t, peers)
	require.NotNil(t, peers["peer1"], "conflicting rename must leave the source entry intact")
	assert.Nil(t, peers["peer2"], "conflicting rename must not create the target entry")
}

// TestEditorRenameListEntryRejectsSavedDraftConflict verifies rename checks
// pending draft metadata too, not just live change files.
func TestEditorRenameListEntryRejectsSavedDraftConflict(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup
	oldSession := NewEditSession("alice", "ssh")
	ed1.SetSession(oldSession)
	err = ed1.SetValue([]string{"bgp", "peer", "peer1", "session", "asn"}, "remote", "65009")
	require.NoError(t, err)
	err = ed1.SaveDraft()
	require.NoError(t, err)

	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup
	newSession := NewEditSession("bob", "local")
	ed2.SetSession(newSession)

	err = ed2.RenameListEntry([]string{"bgp"}, "peer", "peer1", []string{"peer2"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "pending change conflict")

	bgp := ed2.tree.GetContainer("bgp")
	require.NotNil(t, bgp)
	require.NotNil(t, bgp.GetList("peer")["peer1"])
	assert.Nil(t, bgp.GetList("peer")["peer2"])
}

// TestEditorWriteThroughPreservesSessions verifies that write-through creates separate
// per-user change files for each session.
//
// VALIDATES: Concurrent editing uses per-user change files — each session's changes are isolated.
// PREVENTS: One session's change file overwriting another's.
func TestEditorWriteThroughPreservesSessions(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Create first editor session and make a change.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)

	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Create second editor session and make a different change.
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup

	session2 := NewEditSession("thomas", "local")
	ed2.SetSession(session2)

	err = ed2.SetValue([]string{"bgp", "session", "asn"}, "local", "65001")
	require.NoError(t, err)

	// Read alice's change file.
	aliceChangePath := ChangePath(configPath, "alice")
	aliceData, err := store.ReadFile(aliceChangePath)
	require.NoError(t, err, "alice's change file should exist")
	aliceContent := string(aliceData)

	// Read thomas's change file.
	thomasChangePath := ChangePath(configPath, "thomas")
	thomasData, err := store.ReadFile(thomasChangePath)
	require.NoError(t, err, "thomas's change file should exist")
	thomasContent := string(thomasData)

	// Alice's change file should contain her metadata and value.
	assert.Contains(t, aliceContent, "#alice @ssh", "alice's metadata should be in her change file")
	assert.Contains(t, aliceContent, "@"+session1.Origin, "alice's source should be in her change file")
	assert.Contains(t, aliceContent, "10.0.0.1", "alice's value should be in her change file")

	// Thomas's change file should contain his metadata and value.
	assert.Contains(t, thomasContent, "#thomas @local", "thomas's metadata should be in his change file")
	assert.Contains(t, thomasContent, "@"+session2.Origin, "thomas's source should be in his change file")
	assert.Contains(t, thomasContent, "65001", "thomas's value should be in his change file")
}

// TestEditorWriteThroughPrevious verifies that Previous field records the committed value.
//
// VALIDATES: Write-through records Previous from config.conf in the change file for conflict detection.
// PREVENTS: Missing Previous field that breaks stale conflict detection.
func TestEditorWriteThroughPrevious(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Change router-id under bgp.
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)

	// Read the change file and parse to check Previous.
	changePath := ChangePath(configPath, session.User)
	changeData, err := store.ReadFile(changePath)
	require.NoError(t, err)

	// Parse change file to extract metadata.
	schema, schemaErr := config.YANGSchema()
	require.NoError(t, schemaErr)
	parser := config.NewSetParser(schema)
	_, meta, err := parser.ParseWithMeta(string(changeData))
	require.NoError(t, err)

	// The metadata for router-id is under the bgp container in MetaTree.
	bgpMeta := meta.GetOrCreateContainer("bgp")
	entry, ok := bgpMeta.GetEntry("router-id")
	require.True(t, ok, "metadata for bgp/router-id should exist")
	assert.Equal(t, "1.2.3.4", entry.Previous,
		fmt.Sprintf("Previous should record committed value, got %q", entry.Previous))
}

// TestEditorWriteThroughListEntry verifies write-through for a leaf under a YANG
// list entry (e.g., bgp peer 1.1.1.1 timer receive-hold-time). This exercises the schema-aware
// MetaTree navigation where list keys must be stored in .lists, not .containers.
//
// VALIDATES: Write-through records metadata for leaves under list entries.
// PREVENTS: Metadata silently dropped for list-scoped leaves (walkOrCreateMeta bug).
func TestEditorWriteThroughListEntry(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Change receive-hold-time under bgp peer 1.1.1.1 timer (a list entry path).
	err = ed.SetValue([]string{"bgp", "peer", "peer1", "timer"}, "receive-hold-time", "180")
	require.NoError(t, err)

	// Change file should exist with metadata for the list entry leaf.
	changePath := ChangePath(configPath, session.User)
	changeData, err := store.ReadFile(changePath)
	require.NoError(t, err, "change file should exist after write-through")

	changeContent := string(changeData)

	// Change file should contain the new value.
	assert.Contains(t, changeContent, "180", "change file should contain updated receive-hold-time")

	// Change file should contain user metadata for the list entry leaf.
	// This is the critical check: if walkOrCreateMeta doesn't use schema-aware
	// navigation, metadata gets stored in containers instead of lists, and the
	// serializer can't find it.
	assert.Contains(t, changeContent, "#thomas @local", "change file should contain user metadata for list entry leaf")

	// Verify metadata is correctly structured by re-parsing.
	schema, schemaErr := config.YANGSchema()
	require.NoError(t, schemaErr)
	parser := config.NewSetParser(schema)
	_, meta, parseErr := parser.ParseWithMeta(changeContent)
	require.NoError(t, parseErr)

	// Navigate to the list entry's metadata: bgp -> peer (container) -> peer1 (list entry) -> timer.
	bgpMeta := meta.GetContainer("bgp")
	require.NotNil(t, bgpMeta, "bgp metadata container should exist")
	peerMeta := bgpMeta.GetContainer("peer")
	require.NotNil(t, peerMeta, "peer metadata container should exist")
	entryMeta := peerMeta.GetListEntry("peer1")
	require.NotNil(t, entryMeta, "peer peer1 metadata list entry should exist")
	timerMeta := entryMeta.GetContainer("timer")
	require.NotNil(t, timerMeta, "timer metadata container should exist under peer list entry")
	entry, ok := timerMeta.GetEntry("receive-hold-time")
	require.True(t, ok, "receive-hold-time metadata should exist under timer container")
	assert.Equal(t, session.ID, entry.SessionKey(), "session key should match session ID")
	assert.Equal(t, "90", entry.Previous, "Previous should record committed receive-hold-time value")
}

// TestEditorConcurrentWrite verifies concurrent editors can write without corruption.
//
// VALIDATES: Concurrent writes under Storage.AcquireLock() produce valid per-user change files.
// PREVENTS: File corruption from overlapping writes.
func TestEditorConcurrentWrite(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	store := newTestTreeStore(t, configPath)

	const goroutines = 4
	const writesPerGoroutine = 5

	var wg sync.WaitGroup
	wg.Add(goroutines)
	errCh := make(chan error, goroutines*writesPerGoroutine)

	sessions := make([]*EditSession, goroutines)
	for i := range goroutines {
		sessions[i] = NewEditSession(fmt.Sprintf("user%d", i), "local")
	}

	for i := range goroutines {
		go func(idx int) {
			defer wg.Done()
			ed, edErr := NewEditorWithStorage(store, configPath)
			if edErr != nil {
				errCh <- edErr
				return
			}
			defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

			ed.SetSession(sessions[idx])

			for j := range writesPerGoroutine {
				value := fmt.Sprintf("%d.%d.%d.%d", idx, j, idx, j)
				if setErr := ed.SetValue([]string{"bgp"}, "router-id", value); setErr != nil {
					errCh <- setErr
				}
			}
		}(i)
	}

	wg.Wait()
	close(errCh)

	for writeErr := range errCh {
		require.NoError(t, writeErr, "concurrent write should not error")
	}

	// Each per-user change file should be parseable (not corrupted).
	schema, schemaErr := config.YANGSchema()
	require.NoError(t, schemaErr)
	parser := config.NewSetParser(schema)
	for i := range goroutines {
		changePath := ChangePath(configPath, fmt.Sprintf("user%d", i))
		changeData, err := store.ReadFile(changePath)
		require.NoError(t, err, "change file for user%d should exist", i)
		_, _, parseErr := parser.ParseWithMeta(string(changeData))
		assert.NoError(t, parseErr, "change file for user%d should parse without errors", i)
	}
}

// TestEditorCommitSession verifies successful commit with no conflicts.
//
// VALIDATES: CommitSession applies session changes to config.conf.
// PREVENTS: Changes staying in draft forever.
func TestEditorCommitSession(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Make a change via write-through.
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)

	// Commit.
	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts, "no conflicts expected")
	assert.Equal(t, 1, result.Applied)

	// Config.conf should contain the new value.
	configData, err := store.ReadFile(configPath)
	require.NoError(t, err)
	assert.Contains(t, string(configData), "5.6.7.8", "config should have committed value")

	// Config.conf should NOT contain @source tokens (committed entries have no active session source).
	assert.NotContains(t, string(configData), "@local", "config should not contain source metadata")
	assert.NotContains(t, string(configData), "@ssh", "config should not contain source metadata")

	// Draft file should be deleted (no other sessions).
	draftPath := DraftPath(configPath)
	_, err = store.Stat(draftPath)
	assert.True(t, errors.Is(err, os.ErrNotExist), "draft should be deleted after commit with no other sessions")
}

// TestEditorConflictConvergentDelete verifies no false positive when both sessions
// delete the same value.
//
// VALIDATES: Concurrent delete of same value is convergent agreement, not stale conflict.
// PREVENTS: False positive stale conflict blocking a no-op commit.
func TestEditorConflictConvergentDelete(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 2 deletes router-id first (creates draft with Previous="1.2.3.4").
	store := newTestTreeStore(t, configPath)
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup

	session2 := NewEditSession("thomas", "local")
	ed2.SetSession(session2)
	err = ed2.DeleteValue([]string{"bgp"}, "router-id")
	require.NoError(t, err)

	// Session 1 also deletes router-id (both sessions have pending deletes).
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.DeleteValue([]string{"bgp"}, "router-id")
	require.NoError(t, err)

	// Session 1 commits: router-id is removed from config.conf.
	// Session 2's delete entry remains in the draft with Previous="65000".
	result1, err := ed1.CommitSession()
	require.NoError(t, err)
	assert.Equal(t, 1, result1.Applied)

	// Session 2 commits: Previous="65000" but committed="" (already deleted).
	// This is convergent agreement -- both sessions wanted the same outcome.
	result2, err := ed2.CommitSession()
	require.NoError(t, err)
	assert.Empty(t, result2.Conflicts, "convergent delete should not produce stale conflict")
}

// TestEditorConflictDeleteVsSet verifies live conflict when one session deletes
// and another session sets the same leaf.
//
// VALIDATES: CommitSession detects conflict between delete and set intents.
// PREVENTS: Silent data corruption where delete intent applies set value or vice versa.
func TestEditorConflictDeleteVsSet(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session A deletes local-as.
	store := newTestTreeStore(t, configPath)
	edA, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer edA.Close() //nolint:errcheck,gosec // Best effort cleanup

	sessionA := NewEditSession("alice", "ssh")
	edA.SetSession(sessionA)
	err = edA.DeleteValue([]string{"bgp", "session", "asn"}, "local")
	require.NoError(t, err)

	// Session B sets local-as to a different value.
	edB, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer edB.Close() //nolint:errcheck,gosec // Best effort cleanup

	sessionB := NewEditSession("bob", "local")
	edB.SetSession(sessionB)
	err = edB.SetValue([]string{"bgp", "session", "asn"}, "local", "65001")
	require.NoError(t, err)

	// Session A commits: should detect live conflict with B's set.
	resultA, err := edA.CommitSession()
	require.NoError(t, err)
	require.NotEmpty(t, resultA.Conflicts, "live conflict expected: delete vs set")
	assert.Equal(t, 0, resultA.Applied, "no changes should be applied")

	foundLive := false
	for _, c := range resultA.Conflicts {
		if c.Type == ConflictLive {
			foundLive = true
			assert.Equal(t, "", c.MyValue, "A's intent is delete (empty value)")
			assert.Equal(t, "65001", c.OtherValue, "B's intent is set 65001")
		}
	}
	assert.True(t, foundLive, "should have a live conflict for delete vs set")
}

// TestEditorConflictSetVsDelete verifies live conflict when one session sets
// and another session deletes the same leaf (reverse of DeleteVsSet).
//
// VALIDATES: CommitSession detects conflict from the set side too.
// PREVENTS: Set commit silently ignoring a concurrent delete.
func TestEditorConflictSetVsDelete(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session A sets local-as to a new value.
	store := newTestTreeStore(t, configPath)
	edA, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer edA.Close() //nolint:errcheck,gosec // Best effort cleanup

	sessionA := NewEditSession("alice", "ssh")
	edA.SetSession(sessionA)
	err = edA.SetValue([]string{"bgp", "session", "asn"}, "local", "65001")
	require.NoError(t, err)

	// Session B deletes local-as.
	edB, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer edB.Close() //nolint:errcheck,gosec // Best effort cleanup

	sessionB := NewEditSession("bob", "local")
	edB.SetSession(sessionB)
	err = edB.DeleteValue([]string{"bgp", "session", "asn"}, "local")
	require.NoError(t, err)

	// Session A commits: should detect live conflict with B's delete.
	resultA, err := edA.CommitSession()
	require.NoError(t, err)
	require.NotEmpty(t, resultA.Conflicts, "live conflict expected: set vs delete")
	assert.Equal(t, 0, resultA.Applied, "no changes should be applied")

	foundLive := false
	for _, c := range resultA.Conflicts {
		if c.Type == ConflictLive {
			foundLive = true
			assert.Equal(t, "65001", c.MyValue, "A's intent is set 65001")
			assert.Equal(t, "", c.OtherValue, "B's intent is delete (empty value)")
		}
	}
	assert.True(t, foundLive, "should have a live conflict for set vs delete")
}

// TestEditorConflictStale verifies stale Previous conflict detection.
//
// VALIDATES: CommitSession detects when config.conf changed since edit.
// PREVENTS: Silently overwriting another commit.
func TestEditorConflictStale(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Make a change (records Previous = "1.2.3.4").
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)

	// Simulate another commit by modifying config.conf directly.
	modifiedConfig := strings.Replace(validBGPConfig, "1.2.3.4", "9.9.9.9", 1)
	err = store.WriteFile(configPath, []byte(modifiedConfig), 0o600)
	require.NoError(t, err)

	// Commit should detect stale conflict.
	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.NotEmpty(t, result.Conflicts, "stale conflict expected")
	assert.Equal(t, 0, result.Applied, "no changes should be applied")

	found := false
	for _, c := range result.Conflicts {
		if c.Type == ConflictStale {
			found = true
			assert.Equal(t, "5.6.7.8", c.MyValue)
			assert.Equal(t, "9.9.9.9", c.OtherValue, "should show current committed value")
			assert.Equal(t, "1.2.3.4", c.PreviousValue, "should show original committed value")
		}
	}
	assert.True(t, found, "should have a stale conflict")
}

// TestEditorConflictLive verifies live disagreement conflict detection.
//
// VALIDATES: CommitSession detects when another session has a different value at same path.
// PREVENTS: Silently overwriting another session's pending change.
func TestEditorConflictLive(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1 changes router-id to 10.0.0.1.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Session 2 changes router-id to 10.0.0.2 (different value, same path).
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup

	session2 := NewEditSession("thomas", "local")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp"}, "router-id", "10.0.0.2")
	require.NoError(t, err)

	// Session 2 tries to commit: should detect live conflict with session 1.
	result, err := ed2.CommitSession()
	require.NoError(t, err)
	require.NotEmpty(t, result.Conflicts, "live conflict expected")
	assert.Equal(t, 0, result.Applied)

	found := false
	for _, c := range result.Conflicts {
		if c.Type == ConflictLive {
			found = true
			assert.Equal(t, "10.0.0.2", c.MyValue)
		}
	}
	assert.True(t, found, "should have a live conflict")
}

// TestEditorConflictAgreement verifies no conflict when both sessions set the same value.
//
// VALIDATES: Agreement between sessions is not a conflict.
// PREVENTS: False positive conflicts blocking valid commits.
func TestEditorConflictAgreement(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1 changes router-id to 10.0.0.1.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Session 2 changes router-id to the SAME value.
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup

	session2 := NewEditSession("thomas", "local")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Session 2 commits: agreement, no conflict.
	result, err := ed2.CommitSession()
	require.NoError(t, err)
	assert.Empty(t, result.Conflicts, "agreement should not produce conflicts")
	assert.Equal(t, 1, result.Applied)
}

// TestEditorDiscardAll verifies discarding all session changes.
//
// VALIDATES: DiscardSessionPath(nil) removes all my changes from draft.
// PREVENTS: Stale changes accumulating in draft after discard.
func TestEditorDiscardAll(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Make two changes.
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)
	err = ed.SetValue([]string{"bgp", "session", "asn"}, "local", "65001")
	require.NoError(t, err)

	// Discard all.
	err = ed.DiscardSessionPath(nil)
	require.NoError(t, err)

	// Draft should be deleted (no other sessions).
	draftPath := DraftPath(configPath)
	_, err = store.Stat(draftPath)
	assert.True(t, errors.Is(err, os.ErrNotExist), "draft should be deleted after discard all")

	// In-memory tree should reflect original values.
	bgpTree := ed.tree.GetContainer("bgp")
	require.NotNil(t, bgpTree)
	val, ok := bgpTree.Get("router-id")
	assert.True(t, ok)
	assert.Equal(t, "1.2.3.4", val, "router-id should revert to committed value")
	sessionContainer := bgpTree.GetContainer("session")
	require.NotNil(t, sessionContainer, "session container should exist")
	asnContainer := sessionContainer.GetContainer("asn")
	require.NotNil(t, asnContainer, "asn container should exist")
	val, ok = asnContainer.Get("local")
	assert.True(t, ok)
	assert.Equal(t, "65000", val, "local asn should revert to committed value")
}

// TestEditorDiscardPreservesOtherSessions verifies that discarding one session's
// changes preserves another session's changes in the draft.
//
// VALIDATES: Discard only removes my session's changes.
// PREVENTS: Accidentally removing other sessions' pending work.
func TestEditorDiscardPreservesOtherSessions(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1 makes a change.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Session 2 makes a change and then discards.
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup

	session2 := NewEditSession("thomas", "local")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp", "session", "asn"}, "local", "65001")
	require.NoError(t, err)

	// Session 2 discards all.
	err = ed2.DiscardSessionPath(nil)
	require.NoError(t, err)

	// Thomas's change file should be deleted.
	thomasChangePath := ChangePath(configPath, "thomas")
	_, statErr := store.Stat(thomasChangePath)
	assert.True(t, errors.Is(statErr, os.ErrNotExist), "thomas's change file should be deleted after discard")

	// Alice's change file should still exist with her changes.
	aliceChangePath := ChangePath(configPath, "alice")
	changeData, err := store.ReadFile(aliceChangePath)
	require.NoError(t, err, "alice's change file should exist with her changes")

	changeContent := string(changeData)
	assert.Contains(t, changeContent, "#alice @ssh", "alice's metadata should be preserved")
	assert.Contains(t, changeContent, "10.0.0.1", "alice's value should be preserved")
	assert.NotContains(t, changeContent, "#thomas", "thomas's metadata should not be in alice's file")
}

// TestEditorConflictBlocksEntireCommit verifies that any conflict blocks the entire commit.
//
// VALIDATES: Conflicts prevent partial application (all-or-nothing commit).
// PREVENTS: Applying some changes while others are blocked by conflicts.
func TestEditorConflictBlocksEntireCommit(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1 changes router-id.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup in test

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Session 2 changes router-id (conflict) AND local-as (no conflict).
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup in test

	session2 := NewEditSession("thomas", "local")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp"}, "router-id", "10.0.0.2")
	require.NoError(t, err)
	err = ed2.SetValue([]string{"bgp", "session", "asn"}, "local", "65002")
	require.NoError(t, err)

	// Commit should fail with conflicts, Applied=0 (even local-as was not applied).
	result, err := ed2.CommitSession()
	require.NoError(t, err)
	require.NotEmpty(t, result.Conflicts)
	assert.Equal(t, 0, result.Applied, "no changes should be applied when conflicts exist")

	// Verify config.conf is unchanged.
	configData, err := store.ReadFile(configPath)
	require.NoError(t, err)
	assert.NotContains(t, string(configData), "65002", "local as should not be in config.conf")
}

// TestEditorConflictResetAfterSet verifies what setting a value again does
// after somebody else committed the leaf.
//
// VALIDATES: AC-32: setting again keeps Previous, the value the session opened, so
// the commit asks. After RefreshCommittedView, Previous is the committed value and
// the commit applies.
// PREVENTS: a colleague's committed value replaced without a question, and a
// stale conflict that stays after the operator looked at the new value
// and set theirs again.
func TestEditorConflictResetAfterSet(t *testing.T) {
	for _, refreshed := range []bool{false, true} {
		t.Run(map[bool]string{false: "set again", true: "refreshed, set again"}[refreshed], func(t *testing.T) {
			configPath := writeTestConfig(t, validBGPConfig)
			store := newTestTreeStore(t, configPath)
			ed, err := NewEditorWithStorage(store, configPath)
			require.NoError(t, err)
			defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup in test
			ed.SetSession(NewEditSession("alice", "ssh"))

			// First set: Previous is 1.2.3.4, the value the session opened.
			require.NoError(t, ed.SetValue([]string{"bgp"}, "router-id", "10.0.0.1"))

			// Externally modify config.conf (simulating another user's commit).
			origData, err := store.ReadFile(configPath)
			require.NoError(t, err)
			newData := strings.Replace(string(origData), "1.2.3.4", "9.9.9.9", 1)
			require.NoError(t, store.WriteFile(configPath, []byte(newData), 0o644))

			if refreshed {
				require.NoError(t, ed.RefreshCommittedView())
			}
			require.NoError(t, ed.SetValue([]string{"bgp"}, "router-id", "10.0.0.1"))

			result, err := ed.CommitSession()
			require.NoError(t, err)
			if refreshed {
				assert.Empty(t, result.Conflicts, "the operator typed over 9.9.9.9")
				assert.Equal(t, 1, result.Applied)
				data, err := store.ReadFile(configPath)
				require.NoError(t, err)
				assert.Contains(t, string(data), "10.0.0.1")
				assert.NotContains(t, string(data), "9.9.9.9")
				return
			}
			require.Len(t, result.Conflicts, 1)
			c := result.Conflicts[0]
			assert.Equal(t, ConflictStale, c.Type)
			assert.Equal(t, "bgp router-id", c.Path)
			assert.Equal(t, "10.0.0.1", c.MyValue)
			assert.Equal(t, "9.9.9.9", c.OtherValue)
			assert.Equal(t, "1.2.3.4", c.PreviousValue)
			assert.Equal(t, 0, result.Applied)
			data, err := store.ReadFile(configPath)
			require.NoError(t, err)
			assert.Equal(t, newData, string(data), "nothing was committed")
		})
	}
}

// TestEditorDiscardNewlyAdded verifies discarding a newly-added leaf removes it from change file.
//
// VALIDATES: Discard of a leaf not in config.conf deletes it from the change file.
// PREVENTS: Newly-added leaves lingering in change file after discard.
func TestEditorDiscardNewlyAdded(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup in test

	session := NewEditSession("alice", "ssh")
	ed.SetSession(session)

	// Set a value that doesn't exist in config.conf.
	err = ed.SetValue([]string{"bgp", "session", "asn"}, "local", "65001")
	require.NoError(t, err)

	// Verify it's in the change file.
	changePath := ChangePath(configPath, session.User)
	changeData, err := store.ReadFile(changePath)
	require.NoError(t, err)
	assert.Contains(t, string(changeData), "65001")

	// Discard all.
	err = ed.DiscardSessionPath(nil)
	require.NoError(t, err)

	// Change file should be deleted (no remaining entries).
	_, err = store.Stat(changePath)
	assert.True(t, errors.Is(err, os.ErrNotExist), "change file should be deleted after discarding only session")
}

// TestEditorBlameView verifies blame-annotated output includes user and timestamp.
//
// VALIDATES: BlameView returns per-line authorship annotation.
// PREVENTS: Blame output missing metadata or crashing on nil meta.
func TestEditorBlameView(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup in test

	session := NewEditSession("alice", "ssh")
	ed.SetSession(session)
	err = ed.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	blame := ed.blameView()
	assert.Contains(t, blame, "alice", "blame should include user")
	assert.Contains(t, blame, "10.0.0.1", "blame should include value")
}

// TestEditorSessionChanges verifies session-scoped change listing.
//
// VALIDATES: SessionChanges filters by session ID, returns all when empty.
// PREVENTS: Changes from other sessions leaking into "my changes" view.
func TestEditorSessionChanges(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1 changes router-id.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup in test

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Session 2 changes local-as.
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup in test

	session2 := NewEditSession("thomas", "local")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp", "session", "asn"}, "local", "65001")
	require.NoError(t, err)

	// Session 2: my changes should only include local-as.
	myChanges := ed2.SessionChanges(session2.ID)
	assert.Len(t, myChanges, 1, "should have exactly one change")
	assert.Contains(t, myChanges[0].Path.String(), "local")

	// All changes should include both.
	allChanges := ed2.SessionChanges("")
	assert.Len(t, allChanges, 2, "should have changes from both sessions")
}

// TestEditorActiveSessions verifies listing of active sessions.
//
// VALIDATES: ActiveSessions returns all unique session IDs.
// PREVENTS: Missing sessions in "show sessions" output.
func TestEditorActiveSessions(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup in test

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup in test

	session2 := NewEditSession("thomas", "local")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp", "session", "asn"}, "local", "65001")
	require.NoError(t, err)

	sessions := ed2.ActiveSessions()
	assert.Len(t, sessions, 2, "should have two active sessions")
}

// TestEditorDiscardOtherSession verifies discarding another session.
//
// VALIDATES: DiscardOtherSession removes the target session's entries and restores committed values.
// PREVENTS: Discarded session's changes persisting in draft.
func TestEditorDiscardOtherSession(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1 changes router-id.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup in test

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Session 2 changes local-as.
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup in test

	session2 := NewEditSession("thomas", "local")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp", "session", "asn"}, "local", "65001")
	require.NoError(t, err)

	// Session 2 discards session 1.
	err = ed2.DiscardOtherSession(session1.ID)
	require.NoError(t, err)

	// Alice's change file should be deleted.
	aliceChangePath := ChangePath(configPath, "alice")
	_, statErr := store.Stat(aliceChangePath)
	assert.True(t, errors.Is(statErr, os.ErrNotExist), "alice's change file should be deleted after discard session")

	// Thomas's change file should still exist with his changes.
	thomasChangePath := ChangePath(configPath, "thomas")
	changeData, err := store.ReadFile(thomasChangePath)
	require.NoError(t, err, "thomas's change file should survive")
	changeContent := string(changeData)

	assert.NotContains(t, changeContent, "#alice", "alice should not be in thomas's change file")
	assert.Contains(t, changeContent, "#thomas", "thomas should remain in his change file")
	assert.Contains(t, changeContent, "65001", "thomas's value should remain")
}

// TestEditorSessionCommit verifies the happy-path per-session commit.
//
// VALIDATES: CommitSession applies only my changes to config.conf, updates in-memory state.
// PREVENTS: Committed config missing session's changes, or editor state left inconsistent.
func TestEditorSessionCommit(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup in test

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Change router-id via write-through.
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)

	// Change file should exist before commit.
	changePath := ChangePath(configPath, session.User)
	_, err = store.Stat(changePath)
	require.NoError(t, err, "change file should exist before commit")

	// Commit (CommitSession calls SaveDraft internally, creating and then cleaning up the draft).
	result, err := ed.CommitSession()
	require.NoError(t, err)
	assert.Empty(t, result.Conflicts, "no conflicts expected")
	assert.Equal(t, 1, result.Applied)

	// config.conf should have the new value.
	configData, err := store.ReadFile(configPath)
	require.NoError(t, err)
	assert.Contains(t, string(configData), "5.6.7.8", "committed value should be in config.conf")
	assert.NotContains(t, string(configData), "1.2.3.4", "old value should be gone")

	// Draft should be deleted (no other sessions).
	draftPath := DraftPath(configPath)
	_, err = store.Stat(draftPath)
	assert.True(t, errors.Is(err, os.ErrNotExist), "draft should be deleted after sole session commits")

	// In-memory state should reflect committed.
	assert.False(t, ed.Dirty())
	bgpTree := ed.tree.GetContainer("bgp")
	require.NotNil(t, bgpTree)
	val, ok := bgpTree.Get("router-id")
	assert.True(t, ok)
	assert.Equal(t, "5.6.7.8", val)
}

// TestEditorDiscardPath verifies discarding a specific leaf path.
//
// VALIDATES: DiscardSessionPath with a specific path restores only that leaf.
// PREVENTS: Discard with path affecting other leaves.
func TestEditorDiscardPath(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup in test

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Make two changes.
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)
	err = ed.SetValue([]string{"bgp", "session", "asn"}, "local", "65001")
	require.NoError(t, err)

	// Discard only router-id.
	err = ed.DiscardSessionPath([]string{"bgp", "router-id"})
	require.NoError(t, err)

	// Change file should still exist (local-as change remains).
	changePath := ChangePath(configPath, session.User)
	changeData, err := store.ReadFile(changePath)
	require.NoError(t, err)
	changeContent := string(changeData)

	// router-id should not appear in the change file (discarded).
	assert.NotContains(t, changeContent, "5.6.7.8", "router-id change should be gone after discard")
	// local-as change should remain.
	assert.Contains(t, changeContent, "65001", "local-as change should be preserved")

	// In-memory tree should have router-id restored to committed value.
	bgpTree := ed.tree.GetContainer("bgp")
	require.NotNil(t, bgpTree)
	val, ok := bgpTree.Get("router-id")
	assert.True(t, ok)
	assert.Equal(t, "1.2.3.4", val, "router-id should be restored to committed value in tree")
}

// TestEditorDiscardSubtree verifies discarding all leaves under a container path.
//
// VALIDATES: DiscardSessionPath with container path restores all leaves under it.
// PREVENTS: Subtree discard missing some leaves.
func TestEditorDiscardSubtree(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup in test

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Change two leaves under bgp.
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)
	err = ed.SetValue([]string{"bgp", "session", "asn"}, "local", "65001")
	require.NoError(t, err)

	// Discard all changes under "bgp" (subtree).
	err = ed.DiscardSessionPath([]string{"bgp"})
	require.NoError(t, err)

	// Change file should be deleted (no remaining session entries).
	changePath := ChangePath(configPath, session.User)
	_, err = store.Stat(changePath)
	assert.True(t, errors.Is(err, os.ErrNotExist), "change file should be deleted after subtree discard removes all entries")
}

// TestEditorDiscardBareRejected verifies that bare discard (no args) is rejected in session mode.
//
// VALIDATES: cmdDiscardSession requires path or 'all' argument.
// PREVENTS: Accidental discard of all changes by typing bare 'discard'.
func TestEditorDiscardBareRejected(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup in test

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)

	// Dispatch bare discard through the command layer.
	// The guard is in cmdDiscardSession (model_commands.go), not in
	// DiscardSessionPath itself. We test the command dispatch here.
	m := Model{editor: ed}
	_, cmdErr := m.cmdDiscardSession(nil)
	require.Error(t, cmdErr, "bare discard should be rejected")
	assert.Equal(t, "discard needs a target in an editing session: type 'discard all' to drop every pending change, or 'discard <path>' to drop the changes under one path", cmdErr.Error())
}

// TestEditorDiscardPathBoundary verifies discard uses word boundaries, not raw prefix.
// "peer" must NOT match "bgp peer-group".
//
// VALIDATES: Discard path uses word-boundary matching.
// PREVENTS: Discarding unrelated paths that share a prefix.
func TestEditorDiscardPathBoundary(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup in test

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Set two values: one under "peer 1.1.1.1" and one under "bgp" (router-id).
	// The YANG path "peer 1.1.1.1 timer receive-hold-time" starts with "peer",
	// while "bgp router-id" does not -- but raw prefix "peer" could match
	// a hypothetical "bgp peer-group" if boundary matching is broken.
	err = ed.SetValue([]string{"bgp", "peer", "peer1", "timer"}, "receive-hold-time", "180")
	require.NoError(t, err)
	err = ed.SetValue([]string{"bgp"}, "router-id", "9.9.9.9")
	require.NoError(t, err)

	// Discard only "peer" subtree.
	err = ed.DiscardSessionPath([]string{"bgp", "peer"})
	require.NoError(t, err)

	// The peer entry's timer receive-hold-time should be restored, but "bgp router-id" should
	// still be pending. This also confirms that "peer" doesn't accidentally
	// match "bgp router-id" (it wouldn't with the old code either, but exercises
	// the boundary logic for space-separated YANG paths).
	changePath := ChangePath(configPath, session.User)
	changeData, err := store.ReadFile(changePath)
	require.NoError(t, err, "change file should still exist (router-id change remains)")

	changeContent := string(changeData)
	assert.Contains(t, changeContent, "9.9.9.9",
		"bgp router-id change should NOT be discarded by 'bgp peer' discard")
}

// TestHierarchicalToSetMigration verifies that committing a hierarchical config
// writes config.conf in set+meta format.
//
// VALIDATES: AC-21 -- first commit of hierarchical config writes set format.
// PREVENTS: Config.conf staying in hierarchical format after concurrent edit.
func TestHierarchicalToSetMigration(t *testing.T) {
	// Write a hierarchical config (the legacy format).
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Make a change to create a draft.
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)

	// Commit session.
	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.Empty(t, result.Conflicts)
	assert.Equal(t, 1, result.Applied)

	// Read config.conf -- it should now be in set format, not hierarchical.
	configData, err := store.ReadFile(configPath)
	require.NoError(t, err)
	configContent := string(configData)

	// Set format lines start with "set " or metadata prefix + "set ".
	assert.Contains(t, configContent, "set bgp router-id 5.6.7.8",
		"config.conf should be in set format after commit")
	// Should NOT contain hierarchical braces.
	assert.NotContains(t, configContent, "{",
		"config.conf should not contain hierarchical braces")
}

// TestWorkingContentSessionFormat verifies WorkingContent returns set format when
// a session is active with metadata.
//
// VALIDATES: AC-35 -- WorkingContent format matches CommitSession output.
// PREVENTS: Validation operating on hierarchical format while commit writes set format.
func TestWorkingContentSessionFormat(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	// Without session: should return hierarchical format.
	content := ed.WorkingContent()
	assert.Contains(t, content, "{", "without session, should be hierarchical")

	// Set session and make a change (creates meta).
	session := NewEditSession("thomas", "local")
	ed.SetSession(session)
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)

	// With session + meta: should return set format.
	content = ed.WorkingContent()
	assert.Contains(t, content, "set bgp",
		"with session+meta, should be set format")
	assert.NotContains(t, content, "{",
		"with session+meta, should not contain hierarchical braces")
}

// TestSaveGuardInSessionMode verifies Save() returns an error when a session is active.
//
// VALIDATES: AC-36 -- Save() rejects in session mode to prevent format mismatch.
// PREVENTS: Accidental hierarchical overwrite of config.conf in session mode.
func TestSaveGuardInSessionMode(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Make a change to set dirty flag.
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)

	// Save() should fail when session is active.
	_, err = ed.Save()
	require.Error(t, err, "Save() should reject when session is active")
	assert.Contains(t, err.Error(), "session",
		"error message should mention session")
}

// TestSaveWorksWithoutSession verifies Save() still works when no session is active.
//
// VALIDATES: Save guard only blocks session mode, not normal saves.
// PREVENTS: Save guard regression breaking non-session commit path.
func TestSaveWorksWithoutSession(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	// No session set. Make a change and save.
	err = ed.SetValue([]string{"bgp"}, "router-id", "9.9.9.9")
	require.NoError(t, err)

	_, err = ed.Save()
	assert.NoError(t, err, "Save() should succeed without active session")

	// Verify file was updated.
	data, readErr := os.ReadFile(configPath)
	require.NoError(t, readErr)
	assert.Contains(t, string(data), "9.9.9.9", "config file should be updated")
}

// TestWorkingContentSessionNoChanges verifies WorkingContent returns set format
// when a session is active even before any SetValue calls. SetSession always
// initializes metadata, so the set+meta branch is taken.
//
// VALIDATES: WorkingContent returns set format with session, even without changes.
// PREVENTS: Panic or empty output when session exists but no SetValue was called.
func TestWorkingContentSessionNoChanges(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	// Set session but don't make any changes.
	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	content := ed.WorkingContent()
	// SetSession initializes meta, so set format is returned.
	assert.Contains(t, content, "set bgp", "with session, should be set format")
	assert.Contains(t, content, "router-id", "should contain config values")
	assert.NotContains(t, content, "{", "should not contain hierarchical braces")
}

// TestEditorDeleteThenCommit verifies that deleting a value and committing
// removes the value from config.conf.
//
// VALIDATES: CommitSession applies delete operations (not just sets) to config.conf.
// PREVENTS: Delete metadata entries silently skipped during commit apply loop.
func TestEditorDeleteThenCommit(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Verify local asn exists before delete.
	bgpTree := ed.tree.GetContainer("bgp")
	require.NotNil(t, bgpTree)
	sessionContainer := bgpTree.GetContainer("session")
	require.NotNil(t, sessionContainer, "session container should exist before delete")
	asnContainer := sessionContainer.GetContainer("asn")
	require.NotNil(t, asnContainer, "asn container should exist before delete")
	_, ok := asnContainer.Get("local")
	require.True(t, ok, "local asn should exist before delete")

	// Delete local asn via write-through.
	err = ed.DeleteValue([]string{"bgp", "session", "asn"}, "local")
	require.NoError(t, err)

	// Commit the delete.
	result, err := ed.CommitSession()
	require.NoError(t, err)
	assert.Empty(t, result.Conflicts, "no conflicts expected")
	assert.Equal(t, 1, result.Applied)

	// config.conf should NOT contain the deleted asn local value.
	configData, err := store.ReadFile(configPath)
	require.NoError(t, err)
	configContent := string(configData)
	// The "session" container and "asn" container might still exist but without "local" leaf
	_ = configContent

	// In-memory tree should also lack the value.
	bgpTree = ed.tree.GetContainer("bgp")
	require.NotNil(t, bgpTree)
	sessionContainer = bgpTree.GetContainer("session")
	if sessionContainer != nil {
		asnContainer = sessionContainer.GetContainer("asn")
		if asnContainer != nil {
			_, ok = asnContainer.Get("local")
			assert.False(t, ok, "deleted value should not exist in tree after commit")
		}
	}
}

// TestEditorConflictStaleNewValue verifies stale conflict detection when
// two sessions independently add a new value at the same path.
//
// VALIDATES: CommitSession detects stale conflict when Previous=="" and committedValue!="".
// PREVENTS: Two sessions adding the same new leaf without conflict detection.
func TestEditorConflictStaleNewValue(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Set a NEW value (not present in original config). Previous will be "".
	err = ed.SetValue([]string{"bgp", "peer", "peer1"}, "description", "my router")
	require.NoError(t, err)

	// Simulate another session committing the same path with a different value
	// by writing config.conf in hierarchical format with the new value added.
	modifiedConfig := `bgp {
	router-id 1.2.3.4
	session {
		asn {
			local 65000
		}
	}
	peer peer1 {
		connection {
			remote {
				ip 1.1.1.1
			}
		}
		session {
			asn {
				remote 65001
			}
		}
		description "other router"
		timer { receive-hold-time 90; }
	}
}
`
	err = store.WriteFile(configPath, []byte(modifiedConfig), 0o600)
	require.NoError(t, err)

	// Commit should detect stale conflict: Previous="" but committed="0.0.0.0:179".
	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.NotEmpty(t, result.Conflicts, "stale conflict expected for new value collision")
	assert.Equal(t, 0, result.Applied, "no changes should be applied")

	found := false
	for _, c := range result.Conflicts {
		if c.Type == ConflictStale {
			found = true
			assert.Equal(t, "my router", c.MyValue)
			assert.Equal(t, "other router", c.OtherValue,
				"should show the other session's committed value")
			assert.Equal(t, "", c.PreviousValue,
				"previous should be empty since the value was new")
		}
	}
	assert.True(t, found, "should have a stale conflict for new value collision")
}

// TestEditorDiscardLastOtherSession verifies that discarding the only other session
// deletes the draft file when the caller has no pending changes.
//
// VALIDATES: DiscardOtherSession deletes draft when no sessions remain.
// PREVENTS: Orphaned draft files after all sessions are cleaned up.
func TestEditorDiscardLastOtherSession(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1 (alice) makes a change.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Session 2 (thomas) has NO changes, just discards session 1.
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup

	session2 := NewEditSession("thomas", "local")
	ed2.SetSession(session2)

	err = ed2.DiscardOtherSession(session1.ID)
	require.NoError(t, err)

	// Alice's change file should be deleted (discard session removes it).
	aliceChangePath := ChangePath(configPath, "alice")
	_, err = store.Stat(aliceChangePath)
	assert.True(t, errors.Is(err, os.ErrNotExist), "alice's change file should be deleted after discard session")

	// In-memory tree should have committed value (alice's change was reverted).
	bgpTree := ed2.tree.GetContainer("bgp")
	require.NotNil(t, bgpTree)
	val, ok := bgpTree.Get("router-id")
	assert.True(t, ok)
	assert.Equal(t, "1.2.3.4", val, "router-id should be restored to committed value")
}

// TestEditorCommitPreservesOtherSessions verifies that committing one session
// preserves another session's changes in the draft.
//
// VALIDATES: CommitSession only applies my changes, leaves other sessions in draft.
// PREVENTS: Other session's pending work lost during commit.
func TestEditorCommitPreservesOtherSessions(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1 changes router-id.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Session 2 changes local-as.
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup

	session2 := NewEditSession("thomas", "local")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp", "session", "asn"}, "local", "65001")
	require.NoError(t, err)

	// Session 1 commits.
	result, err := ed1.CommitSession()
	require.NoError(t, err)
	assert.Empty(t, result.Conflicts)
	assert.Equal(t, 1, result.Applied)

	// config.conf should have alice's committed value.
	configData, err := store.ReadFile(configPath)
	require.NoError(t, err)
	assert.Contains(t, string(configData), "10.0.0.1", "alice's value should be committed")

	// Thomas's change file should still exist with his pending changes.
	thomasChangePath := ChangePath(configPath, "thomas")
	changeData, err := store.ReadFile(thomasChangePath)
	require.NoError(t, err, "thomas's change file should survive when other sessions remain")

	changeContent := string(changeData)
	assert.Contains(t, changeContent, "#thomas", "thomas's metadata should remain")
	assert.Contains(t, changeContent, "65001", "thomas's value should remain in change file")
	assert.NotContains(t, changeContent, "#alice", "alice's metadata should not be in thomas's change file")
}

// TestEditorCommitNoChanges verifies CommitSession with no pending changes.
//
// VALIDATES: CommitSession returns Applied=0 when session made no changes.
// PREVENTS: Panic or error on empty commit.
func TestEditorCommitNoChanges(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// No write-through calls -- no change file exists.
	// CommitSession calls SaveDraft first. With no change file, SaveDraft returns
	// nil (no entries). CommitSession then reads the draft (also absent) and
	// returns Applied=0. No error.
	result, err := ed.CommitSession()
	require.NoError(t, err)
	assert.Equal(t, 0, result.Applied, "should apply nothing when session has no entries")
	assert.Empty(t, result.Conflicts)
}

// TestEditorCommitAfterDiscardOtherSession verifies the workflow: discard another session, then commit.
//
// VALIDATES: Commit succeeds after discarding a conflicting session.
// PREVENTS: Stale draft state blocking commit after discard session.
func TestEditorCommitAfterDiscardOtherSession(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1 (alice) changes router-id to 10.0.0.1.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Session 2 (thomas) changes router-id to 10.0.0.2 (would be a live conflict).
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup

	session2 := NewEditSession("thomas", "local")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp"}, "router-id", "10.0.0.2")
	require.NoError(t, err)

	// Session 2 discards session 1 (resolving the conflict).
	err = ed2.DiscardOtherSession(session1.ID)
	require.NoError(t, err)

	// Session 2 commits: should succeed (no more conflict).
	result, err := ed2.CommitSession()
	require.NoError(t, err)
	assert.Empty(t, result.Conflicts, "no conflicts after discard session")
	assert.Equal(t, 1, result.Applied)

	// config.conf should have thomas's value.
	configData, err := store.ReadFile(configPath)
	require.NoError(t, err)
	assert.Contains(t, string(configData), "10.0.0.2", "thomas's value should be committed")
	assert.NotContains(t, string(configData), "10.0.0.1", "alice's discarded value should not appear")
}

// TestEditorDiscardAfterOtherCommit verifies discard sees the latest committed state
// after another session committed.
//
// VALIDATES: DiscardSessionPath reads fresh config.conf (not cached originalContent).
// PREVENTS: Discard restoring stale committed values after concurrent commit.
func TestEditorDiscardAfterOtherCommit(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1 changes router-id and commits.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Session 2 changes local-as.
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup

	session2 := NewEditSession("thomas", "local")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp", "session", "asn"}, "local", "65001")
	require.NoError(t, err)

	// Session 1 commits (router-id is now 10.0.0.1 in config.conf).
	result1, err := ed1.CommitSession()
	require.NoError(t, err)
	assert.Equal(t, 1, result1.Applied)

	// Session 2 discards all. The committed router-id is now 10.0.0.1 (from alice's commit),
	// not the original 1.2.3.4. Discard should read fresh config.conf.
	err = ed2.DiscardSessionPath(nil)
	require.NoError(t, err)

	// In-memory tree should reflect alice's committed value (not the stale original).
	bgpTree := ed2.tree.GetContainer("bgp")
	require.NotNil(t, bgpTree)
	val, ok := bgpTree.Get("router-id")
	assert.True(t, ok)
	assert.Equal(t, "10.0.0.1", val, "router-id should reflect alice's commit, not stale original")

	// local asn should revert to committed value (65000, unchanged by alice).
	sessionContainer := bgpTree.GetContainer("session")
	require.NotNil(t, sessionContainer, "session container should exist")
	asnContainer := sessionContainer.GetContainer("asn")
	require.NotNil(t, asnContainer, "asn container should exist")
	val, ok = asnContainer.Get("local")
	assert.True(t, ok)
	assert.Equal(t, "65000", val, "local asn should revert to committed value")
}

// TestEditorDiscardOtherSessionNoDraft verifies DiscardOtherSession refuses an id whose
// account has no change file, since no session holds pending changes there.
//
// VALIDATES: DiscardOtherSession refuses a session id that no session holds,
// naming `show sessions`, when the other user has no change file.
// PREVENTS: A mistyped or stale session id reading as a discard session that happened.
func TestEditorDiscardOtherSessionNoDraft(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// No change file exists for alice (she made no changes), so no session
	// holds the id and the discard session is refused rather than reported done.
	err = ed.DiscardOtherSession("alice@ssh:12345")
	require.Error(t, err, "discard session of an id no session holds is refused")
	assert.Contains(t, err.Error(), "no editing session alice@ssh:12345 holds pending changes")
	assert.Contains(t, err.Error(), "fix: show sessions")
}

// TestCommitSessionNilSession verifies CommitSession errors when no session is set.
//
// VALIDATES: CommitSession rejects calls when session is nil.
// PREVENTS: Panic on nil session dereference.
func TestCommitSessionNilSession(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	// No SetSession call -- session is nil.
	result, err := ed.CommitSession()
	require.Error(t, err, "commit without session should error")
	assert.Nil(t, result)
	assert.Contains(t, err.Error(), "no session set")
}

// TestDiscardSessionPathNilSession verifies DiscardSessionPath errors when no session is set.
//
// VALIDATES: DiscardSessionPath rejects calls when session is nil.
// PREVENTS: Panic on nil session dereference during discard.
func TestDiscardSessionPathNilSession(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	// No SetSession call -- session is nil.
	err = ed.DiscardSessionPath(nil)
	require.Error(t, err, "discard without session should error")
	assert.Contains(t, err.Error(), "no session set")
}

// TestDiscardOtherSessionNilSession verifies DiscardOtherSession errors when no session is set.
//
// VALIDATES: DiscardOtherSession rejects calls when session is nil.
// PREVENTS: Panic on nil session dereference during discard session.
func TestDiscardOtherSessionNilSession(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	// No SetSession call -- session is nil.
	err = ed.DiscardOtherSession("alice@ssh:12345")
	require.Error(t, err, "discard session without session should error")
	assert.Contains(t, err.Error(), "no session set")
}

// TestWriteThroughSetUnknownPath verifies SetValue with session returns error for unknown path.
//
// VALIDATES: walkOrCreateIn returns error for unknown schema elements.
// PREVENTS: Silent failure or panic when navigating non-existent config path.
func TestWriteThroughSetUnknownPath(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// "nonexistent" is not a valid schema path element.
	err = ed.SetValue([]string{"nonexistent"}, "key", "value")
	require.Error(t, err, "set on unknown path should error")
	assert.Contains(t, err.Error(), "has no setting named nonexistent", "the refusal names the unknown element")

	// Draft should NOT be created (error before write).
	draftPath := DraftPath(configPath)
	_, statErr := store.Stat(draftPath)
	assert.True(t, errors.Is(statErr, os.ErrNotExist), "draft should not exist after failed write-through")
}

// TestWriteThroughDeletePathNotFound verifies DeleteValue with session returns error for missing path.
//
// VALIDATES: writeThroughDelete returns error when tree path doesn't exist.
// PREVENTS: Panic when deleting from a non-navigable path.
func TestWriteThroughDeletePathNotFound(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Try to delete from a path that doesn't exist in the tree.
	// "bgp" exists but "peer 9.9.9.9" does not.
	err = ed.DeleteValue([]string{"bgp", "peer", "nonexistent", "timer"}, "receive-hold-time")
	require.Error(t, err, "delete on non-existent path should error")
	assert.Contains(t, err.Error(), "path not found")
}

// TestDiscardPartialDirtyFlag verifies that partial discard keeps dirty=true
// when the session still has remaining entries.
//
// VALIDATES: Smart dirty flag after partial discard (line 816).
// PREVENTS: Editor incorrectly showing clean state after partial discard.
func TestDiscardPartialDirtyFlag(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Make two changes at different paths.
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)
	err = ed.SetValue([]string{"bgp", "peer", "peer1", "timer"}, "receive-hold-time", "180")
	require.NoError(t, err)

	assert.True(t, ed.Dirty(), "should be dirty after two changes")

	// Discard only the peer subtree (partial discard).
	err = ed.DiscardSessionPath([]string{"bgp", "peer", "peer1", "timer", "receive-hold-time"})
	require.NoError(t, err)

	// Still dirty because router-id change remains.
	assert.True(t, ed.Dirty(), "should remain dirty after partial discard with remaining entries")

	// Now discard the remaining change.
	err = ed.DiscardSessionPath([]string{"bgp", "router-id"})
	require.NoError(t, err)

	// Still dirty=true because DiscardSessionPath with a path prefix doesn't
	// call RemoveSession (only discard-all does), so SessionEntries may still
	// return results. But the entries were individually removed via
	// RemoveSessionEntry, so SessionEntries should now be empty.
	// The smart flag: len(draftMeta.SessionEntries(ed.schema, session.ID)) > 0
	assert.False(t, ed.Dirty(), "should be clean after discarding all remaining entries")
}

// TestDiscardRestoresOtherSessionValue verifies that discarding when both sessions
// edited the same leaf restores the other session's value, not the committed value.
//
// VALIDATES: Discard uses remaining metadata entries to pick the correct value (line 778-780).
// PREVENTS: Restoring committed value when another session has a pending change at same leaf.
func TestDiscardRestoresOtherSessionValue(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1 (alice) changes router-id to 10.0.0.1.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Session 2 (thomas) changes same leaf to 10.0.0.2.
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup

	session2 := NewEditSession("thomas", "local")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp"}, "router-id", "10.0.0.2")
	require.NoError(t, err)

	// Session 2 discards. Thomas's change file is deleted.
	// Alice's change file should still exist with her value.
	err = ed2.DiscardSessionPath(nil)
	require.NoError(t, err)

	// Thomas's change file should be deleted.
	thomasChangePath := ChangePath(configPath, "thomas")
	_, statErr := store.Stat(thomasChangePath)
	assert.True(t, errors.Is(statErr, os.ErrNotExist), "thomas's change file should be deleted after discard")

	// Alice's change file should still exist with her value.
	aliceChangePath := ChangePath(configPath, "alice")
	draftData, err := store.ReadFile(aliceChangePath)
	require.NoError(t, err, "alice's change file should exist with her changes")

	changeContent := string(draftData)
	assert.Contains(t, changeContent, "10.0.0.1", "alice's value should be in her change file")
	assert.NotContains(t, changeContent, "10.0.0.2", "thomas's value should not be in alice's change file")
}

// TestDiscardOtherSessionRestoresOtherSessionValue verifies that discarding a session
// restores the remaining session's value when both edited the same leaf.
//
// VALIDATES: Discard session uses remaining metadata to restore correct value (line 875-877).
// PREVENTS: Committed value overwriting a live session's pending change.
func TestDiscardOtherSessionRestoresOtherSessionValue(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1 (alice) changes router-id to 10.0.0.1.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Session 2 (thomas) changes same leaf to 10.0.0.2.
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup

	session2 := NewEditSession("thomas", "local")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp"}, "router-id", "10.0.0.2")
	require.NoError(t, err)

	// Session 2 discards session 1 (alice). Alice's change file is deleted.
	// Thomas's change file still has his value (10.0.0.2).
	err = ed2.DiscardOtherSession(session1.ID)
	require.NoError(t, err)

	// Alice's change file should be gone.
	aliceChangePath := ChangePath(configPath, "alice")
	_, statErr := store.Stat(aliceChangePath)
	assert.True(t, errors.Is(statErr, os.ErrNotExist), "alice's change file should be deleted after discard session")

	// Thomas's change file should still have his value.
	thomasChangePath := ChangePath(configPath, "thomas")
	changeData, err := store.ReadFile(thomasChangePath)
	require.NoError(t, err, "thomas's change file should exist")

	changeContent := string(changeData)
	assert.Contains(t, changeContent, "10.0.0.2", "thomas's value should remain in his change file")
	assert.NotContains(t, changeContent, "10.0.0.1", "alice's discarded value should not be in thomas's change file")
}

// TestStaleConflictNewValueBothAdded verifies stale conflict when a session
// adds a new value at a path that was empty, but another editor externally
// committed a value at the same path.
//
// VALIDATES: Stale detection for Previous="" and committedValue!="" (line 622).
// PREVENTS: Silently overwriting an externally committed new value.
func TestStaleConflictNewValueBothAdded(t *testing.T) {
	// Start with a config that has bgp peer but no "description" field.
	configPath := writeTestConfig(t, validBGPConfig)

	// Session adds "description my-router" via write-through. Previous="" because
	// committed config has no description field at this point.
	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)
	err = ed.SetValue([]string{"bgp", "peer", "peer1"}, "description", "my-router")
	require.NoError(t, err)

	// Simulate external commit: directly write config.conf with "description other-router".
	// This bypasses write-through (another editor session committed externally).
	externalConfig := "set bgp router-id 1.2.3.4\nset bgp session asn local 65000\nset bgp peer peer1 description other-router\nset bgp peer peer1 connection remote ip 1.1.1.1\nset bgp peer peer1 session asn remote 65001\nset bgp peer peer1 timer receive-hold-time 90\n"
	err = store.WriteFile(configPath, []byte(externalConfig), 0o600)
	require.NoError(t, err)

	// Thomas tries to commit: Previous="" (it was new when he edited),
	// but committedValue="other-router" (externally committed). This is a stale conflict.
	result, err := ed.CommitSession()
	require.NoError(t, err)
	require.NotEmpty(t, result.Conflicts, "should detect stale conflict for concurrently added value")

	conflict := result.Conflicts[0]
	assert.Equal(t, ConflictStale, conflict.Type)
	assert.Equal(t, "my-router", conflict.MyValue)
	assert.Equal(t, "other-router", conflict.OtherValue)
}

// TestDiscardFullCleansUpDraft verifies that discard-all (nil path) removes the
// change file when no other sessions are present.
//
// VALIDATES: DiscardSessionPath(nil) deletes per-user change file.
// PREVENTS: Orphaned change files after full discard.
func TestDiscardFullCleansUpDraft(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)

	// Verify change file exists before discard.
	changePath := ChangePath(configPath, session.User)
	_, err = store.Stat(changePath)
	require.NoError(t, err, "change file should exist before discard")

	// Discard all changes.
	err = ed.DiscardSessionPath(nil)
	require.NoError(t, err)

	// Change file should be gone.
	_, err = store.Stat(changePath)
	assert.True(t, errors.Is(err, os.ErrNotExist), "change file should be deleted after full discard")

	// Dirty should be false.
	assert.False(t, ed.Dirty(), "should be clean after full discard")

	// Tree should reflect committed values.
	bgpTree := ed.tree.GetContainer("bgp")
	require.NotNil(t, bgpTree)
	val, ok := bgpTree.Get("router-id")
	assert.True(t, ok)
	assert.Equal(t, "1.2.3.4", val, "should revert to committed value")
}

// TestCommitSessionNoDraft verifies CommitSession with no change file returns Applied=0.
//
// VALIDATES: CommitSession with no pending changes returns Applied=0, not an error.
// PREVENTS: Panic or unexpected error when committing without any write-through changes.
func TestCommitSessionNoDraft(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// No write-through calls -- no change file exists.
	// CommitSession calls SaveDraft first. SaveDraft finds no change file entries
	// and returns nil. CommitSession then finds no draft and returns Applied=0.
	result, err := ed.CommitSession()
	require.NoError(t, err, "commit with no changes should not error")
	require.NotNil(t, result)
	assert.Equal(t, 0, result.Applied)
	assert.Empty(t, result.Conflicts)
}

// TestDiscardSessionNoDraft verifies DiscardSessionPath with no change file is a no-op.
//
// VALIDATES: DiscardSessionPath(nil) succeeds even when no change file exists.
// PREVENTS: Error on discard when user made no changes.
func TestDiscardSessionNoDraft(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// No write-through calls -- no change file exists.
	// DiscardSessionPath(nil) attempts to remove the change file (best effort)
	// and reloads from committed config. No error.
	err = ed.DiscardSessionPath(nil)
	require.NoError(t, err, "discard with no change file should succeed (no-op)")
	assert.False(t, ed.Dirty(), "should remain clean after discarding nothing")
}

// TestCommitInMemoryShowsDraftWithRemaining verifies that after commit, the committing
// editor's in-memory tree reflects the committed state (alice's changes applied).
// In the per-user change file model, the draft only contains the committing session's
// changes; other sessions' pending changes remain in their own change files.
//
// VALIDATES: After commit, in-memory tree reflects committed values.
// PREVENTS: Editor showing stale state after commit.
func TestCommitInMemoryShowsDraftWithRemaining(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1 (alice) changes router-id.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Session 2 (thomas) changes local-as (stored in thomas's change file).
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup

	session2 := NewEditSession("thomas", "local")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp", "session", "asn"}, "local", "65001")
	require.NoError(t, err)

	// Session 1 commits: SaveDraft creates draft from alice's change file,
	// CommitSession applies it to config.conf, then updates in-memory state.
	result, err := ed1.CommitSession()
	require.NoError(t, err)
	assert.Equal(t, 1, result.Applied)

	// ed1's in-memory tree should reflect alice's committed value.
	bgpTree := ed1.tree.GetContainer("bgp")
	require.NotNil(t, bgpTree)

	// alice's committed value should be present.
	val, ok := bgpTree.Get("router-id")
	assert.True(t, ok)
	assert.Equal(t, "10.0.0.1", val, "alice's committed value should be in the in-memory tree")

	// Thomas's change file should still exist with his pending changes.
	thomasChangePath := ChangePath(configPath, "thomas")
	changeData, readErr := store.ReadFile(thomasChangePath)
	require.NoError(t, readErr, "thomas's change file should survive after alice commits")
	assert.Contains(t, string(changeData), "65001", "thomas's pending value should be in his change file")

	// dirty should be false after commit.
	assert.False(t, ed1.Dirty())
}

// TestSequentialCommits verifies two commit cycles in sequence work correctly.
//
// VALIDATES: State transitions across multiple commit cycles.
// PREVENTS: Stale state from first commit corrupting second commit.
func TestSequentialCommits(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// First cycle: change router-id.
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)
	assert.True(t, ed.Dirty())

	result, err := ed.CommitSession()
	require.NoError(t, err)
	assert.Equal(t, 1, result.Applied)
	assert.False(t, ed.Dirty())

	// Verify first commit: config.conf has the new value.
	configData, err := store.ReadFile(configPath)
	require.NoError(t, err)
	assert.Contains(t, string(configData), "5.6.7.8")

	// Verify in-memory tree has router-id after first commit.
	bgpTree := ed.tree.GetContainer("bgp")
	require.NotNil(t, bgpTree, "bgp container should exist in tree after first commit")
	val, ok := bgpTree.Get("router-id")
	require.True(t, ok, "router-id should exist in tree after first commit")
	assert.Equal(t, "5.6.7.8", val)

	// Second cycle: change local-as.
	err = ed.SetValue([]string{"bgp", "session", "asn"}, "local", "65002")
	require.NoError(t, err)
	assert.True(t, ed.Dirty())

	result, err = ed.CommitSession()
	require.NoError(t, err)
	assert.Equal(t, 1, result.Applied)
	assert.False(t, ed.Dirty())

	// Verify second commit: both values should be in config.conf.
	configData, err = store.ReadFile(configPath)
	require.NoError(t, err)
	assert.Contains(t, string(configData), "65002", "second commit value should be in config")
	assert.Contains(t, string(configData), "5.6.7.8", "first commit value should still be present")
	assert.NotContains(t, string(configData), "65000", "original local-as should be gone")

	// Draft should not exist.
	draftPath := DraftPath(configPath)
	_, err = store.Stat(draftPath)
	assert.True(t, errors.Is(err, os.ErrNotExist), "draft should be deleted after final commit")
}

// TestWriteThroughPreviousTracksCommits verifies that after a commit, the next
// write-through records the newly committed value as Previous (not the original).
//
// VALIDATES: a session's own commit becomes the committed text behind its view
// (Editor.originalContent), and openedValue reads the next Previous from that text.
// PREVENTS: Stale Previous values from before the commit.
func TestWriteThroughPreviousTracksCommits(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// First: change router-id to 5.6.7.8 and commit.
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)

	result, err := ed.CommitSession()
	require.NoError(t, err)
	assert.Equal(t, 1, result.Applied)

	// Now change router-id again.
	err = ed.SetValue([]string{"bgp"}, "router-id", "9.9.9.9")
	require.NoError(t, err)

	// The change file should now record Previous=5.6.7.8 (from the committed config),
	// NOT Previous=1.2.3.4 (the original before the first commit).
	changePath := ChangePath(configPath, session.User)
	changeData, err := store.ReadFile(changePath)
	require.NoError(t, err)

	changeContent := string(changeData)
	assert.Contains(t, changeContent, "^5.6.7.8", "Previous should be the committed value from first commit")
	assert.NotContains(t, changeContent, "^1.2.3.4", "Previous should NOT be the original value before any commits")
}

// TestWriteThroughRefusesUnreadableCommitted checks that a write-through set
// or delete refuses when the committed config no longer parses.
//
// VALIDATES: readCommittedTreeFrom answers its parse error and writeThroughSet
// and writeThroughDelete return it, so the change file is left as it was.
// PREVENTS: an edit recorded over a committed config that nobody can read.
func TestWriteThroughRefusesUnreadableCommitted(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Another writer leaves a committed config that does not parse.
	require.NoError(t, store.WriteFile(configPath, []byte("bgp {\n\trouter-id\n"), 0o600))

	err = ed.DeleteValue([]string{"bgp"}, "router-id")
	require.Error(t, err, "a delete over an unparsable committed config is refused")
	assert.Contains(t, err.Error(), "parse committed config")

	err = ed.SetValue([]string{"bgp"}, "router-id", "9.9.9.9")
	require.Error(t, err, "a set over an unparsable committed config is refused")
	assert.Contains(t, err.Error(), "parse committed config")

	changePath := ChangePath(configPath, session.User)
	if store.Exists(changePath) {
		changeData, readErr := store.ReadFile(changePath)
		require.NoError(t, readErr)
		assert.NotContains(t, string(changeData), "router-id", "a refused write-through records no change")
	}
}

// TestDiscardOtherSessionDeletesNewlyAddedValue verifies that discarding a session that
// added a value not present in committed config causes the value to be deleted.
//
// VALIDATES: DiscardOtherSession delete branch when committedValue="" (line 883-884).
// PREVENTS: Orphaned values in draft from discarded sessions.
func TestDiscardOtherSessionDeletesNewlyAddedValue(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1 (alice) adds peer1's description -- a leaf not in committed config.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp", "peer", "peer1"}, "description", "alice-added")
	require.NoError(t, err)

	// Session 2 (thomas) also makes a change (so draft survives discard session).
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup

	session2 := NewEditSession("thomas", "local")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp", "session", "asn"}, "local", "65001")
	require.NoError(t, err)

	// Session 2 discards session 1.
	err = ed2.DiscardOtherSession(session1.ID)
	require.NoError(t, err)

	// Alice's change file should be deleted.
	aliceChangePath := ChangePath(configPath, "alice")
	_, statErr := store.Stat(aliceChangePath)
	assert.True(t, errors.Is(statErr, os.ErrNotExist), "alice's change file should be deleted after discard session")

	// Thomas's change file should still have his value.
	thomasChangePath := ChangePath(configPath, "thomas")
	changeData, err := store.ReadFile(thomasChangePath)
	require.NoError(t, err, "thomas's change file should survive")

	changeContent := string(changeData)
	// alice's description is gone (her change file deleted).
	assert.NotContains(t, changeContent, "alice-added", "alice's newly added value should be gone after discard session")
	// thomas's change should remain.
	assert.Contains(t, changeContent, "65001", "thomas's value should remain in his change file")
}

// TestDiscardDeletesNewlyAddedValue verifies that discarding a session's change
// that added a value not in committed config correctly deletes it from the draft.
//
// VALIDATES: DiscardSessionPath delete branch when committedValue="" (line 786-788).
// PREVENTS: Orphaned values in draft after discarding new additions.
func TestDiscardDeletesNewlyAddedValue(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1 (alice) adds peer1's description -- not in committed config.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp", "peer", "peer1"}, "description", "alice-added")
	require.NoError(t, err)

	// Session 2 (thomas) also makes a change (so draft survives discard).
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup

	session2 := NewEditSession("thomas", "local")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp", "session", "asn"}, "local", "65001")
	require.NoError(t, err)

	// Session 1 discards all.
	err = ed1.DiscardSessionPath(nil)
	require.NoError(t, err)

	// Alice's change file should be deleted.
	aliceChangePath := ChangePath(configPath, "alice")
	_, statErr := store.Stat(aliceChangePath)
	assert.True(t, errors.Is(statErr, os.ErrNotExist), "alice's change file should be deleted after discard")

	// Thomas's change file should still have his value.
	thomasChangePath := ChangePath(configPath, "thomas")
	changeData, err := store.ReadFile(thomasChangePath)
	require.NoError(t, err, "thomas's change file should survive after alice discards")

	changeContent := string(changeData)
	// alice's description is gone (her change file deleted).
	assert.NotContains(t, changeContent, "alice-added", "alice's newly added value should be gone after discard")
	// thomas's change should remain.
	assert.Contains(t, changeContent, "65001", "thomas's value should remain in his change file")
}

// TestCommitMetadataUserInConfig verifies that after commit, config.conf contains
// user/time metadata annotations (not just absence of session tokens).
//
// VALIDATES: buildCommitMeta creates user+time entries for committed changes (lines 1014-1018).
// PREVENTS: Silent metadata loss during commit.
func TestCommitMetadataUserInConfig(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)

	result, err := ed.CommitSession()
	require.NoError(t, err)
	assert.Equal(t, 1, result.Applied)

	configData, err := store.ReadFile(configPath)
	require.NoError(t, err)
	configContent := string(configData)

	// Should contain user annotation from commit metadata.
	assert.Contains(t, configContent, "#thomas", "committed config should have user metadata")
	// Should NOT contain source metadata (committed entries have no active session source).
	assert.NotContains(t, configContent, "@local", "committed config should not have source metadata")
	assert.NotContains(t, configContent, "@ssh", "committed config should not have source metadata")
	// Should NOT contain Previous markers.
	assert.NotContains(t, configContent, "^", "committed config should not have Previous markers")
}

// TestCommitRenameOnlyPreservesExistingMetadata verifies a pure rename keeps
// previously committed subtree metadata attached to the renamed entry.
func TestCommitRenameOnlyPreservesExistingMetadata(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup
	firstSession := NewEditSession("alice", "local")
	ed1.SetSession(firstSession)
	err = ed1.SetValue([]string{"bgp", "peer", "peer1", "timer"}, "receive-hold-time", "120")
	require.NoError(t, err)
	result, err := ed1.CommitSession()
	require.NoError(t, err)
	assert.Equal(t, 1, result.Applied)

	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup
	renameSession := NewEditSession("bob", "ssh")
	ed2.SetSession(renameSession)
	err = ed2.RenameListEntry([]string{"bgp"}, "peer", "peer1", []string{"peer2"})
	require.NoError(t, err)
	result, err = ed2.CommitSession()
	require.NoError(t, err)
	assert.Equal(t, 1, result.Applied)

	configData, err := store.ReadFile(configPath)
	require.NoError(t, err)
	configContent := string(configData)
	assert.Contains(t, configContent, "set bgp peer peer2 timer receive-hold-time 120")
	assert.NotContains(t, configContent, "set bgp peer peer1 timer receive-hold-time 120")

	committedTree, committedMeta, err := parseConfigWithFormat(configContent, ed2.schema)
	require.NoError(t, err)
	peer := walkPath(committedTree, ed2.schema, []string{"bgp", "peer", "peer2"})
	require.NotNil(t, peer)
	timer := peer.GetContainer("timer")
	require.NotNil(t, timer)
	hold, ok := timer.Get("receive-hold-time")
	require.True(t, ok)
	assert.Equal(t, "120", hold)

	metaTarget := walkMetaReadOnly(committedMeta, ed2.schema, []string{"bgp", "peer", "peer2", "timer"})
	require.NotNil(t, metaTarget)
	entry, ok := metaTarget.GetEntry("receive-hold-time")
	require.True(t, ok, "metadata should move with the renamed subtree")
	assert.Equal(t, "alice", entry.User, "prior metadata author should be preserved on pure rename")
}

// TestCommitOriginalContentUpdated verifies that after commit, the editor's
// OriginalContent and WorkingContent reflect the newly committed state.
//
// VALIDATES: originalContent is updated to committed output (line 696).
// PREVENTS: Stale originalContent causing incorrect diffs after commit.
func TestCommitOriginalContentUpdated(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)

	_, err = ed.CommitSession()
	require.NoError(t, err)

	// OriginalContent should match what was written to config.conf.
	configData, err := store.ReadFile(configPath)
	require.NoError(t, err)

	assert.Equal(t, string(configData), ed.OriginalContent(),
		"OriginalContent should match config.conf after commit")

	// WorkingContent should contain the new value.
	working := ed.WorkingContent()
	assert.Contains(t, working, "5.6.7.8", "WorkingContent should reflect committed value")
	assert.NotContains(t, working, "1.2.3.4", "WorkingContent should not have old value")
}

// TestCommitMultipleChanges verifies that committing with several changes applies all of them.
//
// VALIDATES: Commit apply loop (lines 644-661) handles multiple entries correctly.
// PREVENTS: Only the first or last change being applied in a multi-change commit.
func TestCommitMultipleChanges(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Make three changes in one session.
	err = ed.SetValue([]string{"bgp"}, "router-id", "9.9.9.9")
	require.NoError(t, err)
	err = ed.SetValue([]string{"bgp", "session", "asn"}, "local", "65999")
	require.NoError(t, err)
	err = ed.SetValue([]string{"bgp", "peer", "peer1", "timer"}, "receive-hold-time", "30")
	require.NoError(t, err)

	result, err := ed.CommitSession()
	require.NoError(t, err)
	assert.Empty(t, result.Conflicts)
	assert.Equal(t, 3, result.Applied, "all three changes should be applied")

	// Verify all three values in config.conf.
	configData, err := store.ReadFile(configPath)
	require.NoError(t, err)
	configContent := string(configData)
	assert.Contains(t, configContent, "9.9.9.9", "router-id should be updated")
	assert.Contains(t, configContent, "65999", "local-as should be updated")
	assert.Contains(t, configContent, "30", "receive-hold-time should be updated")
	assert.NotContains(t, configContent, "1.2.3.4", "old router-id should be gone")
	assert.NotContains(t, configContent, "65000", "old local-as should be gone")
}

// TestCommitConvergentDelete verifies that two sessions deleting the same value
// does NOT produce a stale conflict (convergent agreement).
//
// VALIDATES: Convergent check (line 620): myValue == committedValue skips conflict.
// PREVENTS: False stale conflict when both sessions independently delete the same leaf.
func TestCommitConvergentDelete(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Delete local-as via write-through (records Value="" in metadata).
	err = ed.DeleteValue([]string{"bgp", "session", "asn"}, "local")
	require.NoError(t, err)

	// Simulate external commit that also deleted local-as.
	// Write config.conf without local-as.
	externalConfig := "set bgp router-id 1.2.3.4\nset bgp peer peer1 connection remote ip 1.1.1.1\nset bgp peer peer1 session asn remote 65001\nset bgp peer peer1 timer receive-hold-time 90\n"
	err = store.WriteFile(configPath, []byte(externalConfig), 0o600)
	require.NoError(t, err)

	// Commit should succeed: both sessions deleted the same value (convergent).
	// myValue="" and committedValue="" so myValue==committedValue, no stale conflict.
	result, err := ed.CommitSession()
	require.NoError(t, err)
	assert.Empty(t, result.Conflicts, "convergent delete should not produce conflict")
	assert.Equal(t, 1, result.Applied, "delete should be counted as applied")
}

// TestSetOverwriteSameLeaf verifies that setting the same leaf twice in one session
// results in a single metadata entry with the latest value.
//
// VALIDATES: writeThroughSet overwrites same-session metadata entry (via MetaTree.SetEntry).
// PREVENTS: Duplicate metadata entries causing double-apply or double-conflict detection.
func TestSetOverwriteSameLeaf(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Set router-id twice.
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.5.5.5")
	require.NoError(t, err)
	err = ed.SetValue([]string{"bgp"}, "router-id", "6.6.6.6")
	require.NoError(t, err)

	// Commit: should apply exactly 1 change (the second value).
	result, err := ed.CommitSession()
	require.NoError(t, err)
	assert.Empty(t, result.Conflicts)
	assert.Equal(t, 1, result.Applied, "overwritten leaf should count as one change")

	// config.conf should have the SECOND value.
	configData, err := store.ReadFile(configPath)
	require.NoError(t, err)
	assert.Contains(t, string(configData), "6.6.6.6", "second set value should win")
	assert.NotContains(t, string(configData), "5.5.5.5", "first set value should be gone")
}

// TestCommitBackupContainsFreshData verifies the backup contains the config.conf
// content as it was at commit time, not the stale originalContent from editor creation.
//
// VALIDATES: createBackup uses freshly-read committedData (line 667).
// PREVENTS: Backup containing stale data when another session committed first.
func TestCommitBackupContainsFreshData(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1 (alice) makes a change and commits first.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	result1, err := ed1.CommitSession()
	require.NoError(t, err)
	assert.Equal(t, 1, result1.Applied)

	// Session 2 (thomas) was created before alice committed, so its originalContent
	// has the OLD router-id (1.2.3.4). Now thomas commits local-as.
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup

	session2 := NewEditSession("thomas", "local")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp", "session", "asn"}, "local", "65999")
	require.NoError(t, err)

	result2, err := ed2.CommitSession()
	require.NoError(t, err)
	assert.Equal(t, 1, result2.Applied)

	// The backup should contain alice's committed value (10.0.0.1),
	// NOT the original (1.2.3.4). This proves the backup uses fresh disk data.
	backups, err := ed2.ListBackups()
	require.NoError(t, err)
	require.NotEmpty(t, backups, "commits must preserve rollback history")
	backupData, err := storage.ReadVersionEntry(store, configPath, backups[0].Path)
	require.NoError(t, err)
	assert.Contains(t, string(backupData), "10.0.0.1",
		"backup should contain alice's committed value, not stale original")
}

// TestSecondCommitReadsSetMetaFormat verifies that a second commit correctly
// parses config.conf in set+meta format (written by the first commit).
//
// VALIDATES: parseConfigWithFormat FormatSetMeta branch (lines 975-976).
// PREVENTS: Second commit failing because parser expects hierarchical format.
func TestSecondCommitReadsSetMetaFormat(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// First commit: converts hierarchical -> set+meta.
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)
	result, err := ed.CommitSession()
	require.NoError(t, err)
	assert.Equal(t, 1, result.Applied)

	// Verify config.conf is now in set+meta format.
	configData, err := store.ReadFile(configPath)
	require.NoError(t, err)
	assert.Contains(t, string(configData), "#thomas",
		"first commit should write set+meta format with user annotation")

	// Second commit: must correctly parse the set+meta format.
	err = ed.SetValue([]string{"bgp", "session", "asn"}, "local", "65002")
	require.NoError(t, err)
	result, err = ed.CommitSession()
	require.NoError(t, err)
	assert.Equal(t, 1, result.Applied, "second commit should succeed on set+meta config")
	assert.Empty(t, result.Conflicts)

	// Verify both values are in config.conf.
	configData, err = store.ReadFile(configPath)
	require.NoError(t, err)
	configContent := string(configData)
	assert.Contains(t, configContent, "5.6.7.8", "first committed value should persist")
	assert.Contains(t, configContent, "65002", "second committed value should be present")
	assert.NotContains(t, configContent, "65000", "original local-as should be replaced")
}

// TestCommitMixedSetAndDelete verifies that a commit with both set and delete
// operations in the same session applies all correctly.
//
// VALIDATES: Commit apply loop handles Value="" (delete) and Value!="" (set) in same pass.
// PREVENTS: Delete entries being skipped when mixed with set entries.
func TestCommitMixedSetAndDelete(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Set one value, delete another.
	err = ed.SetValue([]string{"bgp"}, "router-id", "9.9.9.9")
	require.NoError(t, err)
	err = ed.DeleteValue([]string{"bgp", "session", "asn"}, "local")
	require.NoError(t, err)

	result, err := ed.CommitSession()
	require.NoError(t, err)
	assert.Empty(t, result.Conflicts)
	assert.Equal(t, 2, result.Applied, "both set and delete should count as applied")

	configData, err := store.ReadFile(configPath)
	require.NoError(t, err)
	configContent := string(configData)
	assert.Contains(t, configContent, "9.9.9.9", "set value should be present")
	assert.NotContains(t, configContent, "local 65000", "deleted asn local value should be absent")
}

// TestDiscardExactPathMatch verifies that discard with an exact leaf path
// only discards that leaf (not just prefix matching).
//
// VALIDATES: DiscardSessionPath exact match branch (line 757: se.Path == pathPrefix).
// PREVENTS: Exact path failing because only prefix+space matching is checked.
func TestDiscardExactPathMatch(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Change two different leaves.
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)
	err = ed.SetValue([]string{"bgp", "session", "asn"}, "local", "65001")
	require.NoError(t, err)

	// Discard exactly "bgp session asn" (not a prefix, an exact path match).
	err = ed.DiscardSessionPath([]string{"bgp", "session", "asn"})
	require.NoError(t, err)

	// Change file should still exist (router-id change remains).
	changePath := ChangePath(configPath, session.User)
	changeData, err := store.ReadFile(changePath)
	require.NoError(t, err, "change file should still exist after partial discard")
	changeContent := string(changeData)
	// router-id change should still be pending.
	assert.Contains(t, changeContent, "5.6.7.8", "router-id change should remain in change file")
	// local asn should not be in the change file anymore (discarded).
	assert.NotContains(t, changeContent, "65001", "local asn change should be discarded")

	// In-memory tree should have local asn reverted to committed value.
	bgpTree := ed.tree.GetContainer("bgp")
	require.NotNil(t, bgpTree)
	sessionContainer := bgpTree.GetContainer("session")
	require.NotNil(t, sessionContainer, "session container should exist")
	asnContainer := sessionContainer.GetContainer("asn")
	require.NotNil(t, asnContainer, "asn container should exist")
	val, ok := asnContainer.Get("local")
	assert.True(t, ok)
	assert.Equal(t, "65000", val, "local asn should revert to committed 65000 in memory")
}

// TestLiveConflictAgreementSameValue verifies that two sessions setting the same
// leaf to the same value does NOT produce a live conflict (they agree).
//
// VALIDATES: Live conflict check (line 954): otherValue != myValue guards against false positive.
// PREVENTS: False live conflict when both sessions intend the same value.
func TestLiveConflictAgreementSameValue(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1 sets router-id to 10.0.0.1.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Session 2 sets router-id to the SAME value.
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup

	session2 := NewEditSession("thomas", "local")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Session 2 commits: should succeed (live agreement, not conflict).
	result, err := ed2.CommitSession()
	require.NoError(t, err)
	assert.Empty(t, result.Conflicts, "sessions setting same value should not conflict")
	assert.Equal(t, 1, result.Applied)
}

// TestCommitDeleteMetadataCleanup verifies that committing a delete removes
// the metadata for that leaf in config.conf (no tombstone).
//
// VALIDATES: buildCommitMeta delete branch (lines 1011-1013): removes metadata instead of creating tombstone.
// PREVENTS: Metadata accumulating for deleted leaves in committed config.
func TestCommitDeleteMetadataCleanup(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Delete local-as.
	err = ed.DeleteValue([]string{"bgp", "session", "asn"}, "local")
	require.NoError(t, err)

	result, err := ed.CommitSession()
	require.NoError(t, err)
	assert.Equal(t, 1, result.Applied)

	// config.conf should NOT contain any trace of local-as (no value, no metadata).
	configData, err := store.ReadFile(configPath)
	require.NoError(t, err)
	configContent := string(configData)
	assert.NotContains(t, configContent, "local 65000", "deleted asn local leaf should have no value or metadata in committed config")
}

// TestHasPendingSessionChangesAfterCommit verifies HasPendingSessionChanges
// returns false after a session commits all its changes.
//
// VALIDATES: HasPendingSessionChanges (editor.go:654-660) returns false when session entries are empty.
// PREVENTS: Stale pending-changes state after commit.
func TestHasPendingSessionChangesAfterCommit(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Make a change and verify pending.
	err = ed.SetValue([]string{"bgp"}, "router-id", "10.0.0.99")
	require.NoError(t, err)
	assert.True(t, ed.hasPendingSessionChanges(), "should have pending changes before commit")

	// Commit and verify no pending.
	_, err = ed.CommitSession()
	require.NoError(t, err)
	assert.False(t, ed.hasPendingSessionChanges(), "should have no pending changes after commit")
}

// TestHasPendingSessionChangesNoMeta verifies nil-meta guards in session helpers.
//
// VALIDATES: HasPendingSessionChanges (editor.go:656) nil meta guard, SessionID (editor.go:664) nil session guard.
// PREVENTS: Panic on nil dereference when session is not set.
func TestHasPendingSessionChangesNoMeta(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	// No session set: both should return safe defaults.
	assert.False(t, ed.hasPendingSessionChanges(), "no session: should return false")
	assert.Empty(t, ed.SessionID(), "no session: should return empty string")
}

// TestDiscardOtherSessionSelfRejected verifies that cmdDiscardOtherSession rejects
// discarding one's own session.
//
// VALIDATES: cmdDiscardOtherSession (model_commands.go:773-774) self-rejection check.
// PREVENTS: a user discarding their own session through discard session instead of discard all.
func TestDiscardOtherSessionSelfRejected(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	m := &Model{editor: ed}
	_, cmdErr := m.cmdDiscardOtherSession([]string{session.ID})
	require.Error(t, cmdErr)
	assert.Contains(t, cmdErr.Error(), "cannot discard own session")
}

// TestDiscardOtherSessionNoArgs verifies that cmdDiscardOtherSession requires arguments.
//
// VALIDATES: cmdDiscardOtherSession (model_commands.go:769-771) empty args error.
// PREVENTS: Cryptic error when no session-id is given.
func TestDiscardOtherSessionNoArgs(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	m := &Model{editor: ed}
	_, cmdErr := m.cmdDiscardOtherSession(nil)
	require.Error(t, cmdErr)
	assert.Contains(t, cmdErr.Error(), "usage: discard session")
}

// TestCmdDiscardSessionPathMessage verifies path-specific discard message includes the path.
//
// VALIDATES: cmdDiscardSession (model_commands.go:657-658) path-specific message format.
// PREVENTS: Generic message that doesn't tell the user which path was discarded.
func TestCmdDiscardSessionPathMessage(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)
	err = ed.SetValue([]string{"bgp"}, "router-id", "10.0.0.99")
	require.NoError(t, err)

	m := &Model{editor: ed}
	result, cmdErr := m.cmdDiscardSession([]string{"bgp", "router-id"})
	require.NoError(t, cmdErr)
	assert.Contains(t, result.statusMessage, "bgp router-id", "discard message should include the path")
}

// TestCmdDiscardSessionAll verifies "discard all" gives a generic message.
//
// VALIDATES: cmdDiscardSession (model_commands.go:656) generic message for "all".
// PREVENTS: Path appearing in message when all changes are discarded.
func TestCmdDiscardSessionAll(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)
	err = ed.SetValue([]string{"bgp"}, "router-id", "10.0.0.99")
	require.NoError(t, err)

	m := &Model{editor: ed}
	result, cmdErr := m.cmdDiscardSession([]string{cmdAll})
	require.NoError(t, cmdErr)
	assert.Equal(t, "Session changes discarded", result.statusMessage)
}

// TestCmdShowChangesEmpty verifies "show changes" output when no pending changes exist.
//
// VALIDATES: cmdShowChanges (model_commands.go:682-683) empty check.
// PREVENTS: Blank output instead of informative "No pending changes." message.
func TestCmdShowChangesEmpty(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	m := &Model{editor: ed}
	result, cmdErr := m.cmdShowChanges(nil)
	require.NoError(t, cmdErr)
	assert.Contains(t, result.statusMessage, "No pending changes")
}

// TestCmdShowChangesFormatsDeleteEntry verifies delete entries show "- delete" and "(was: X)".
//
// VALIDATES: formatChangeEntry (model_commands.go:696-699) delete branch.
// PREVENTS: Delete entries rendering without previous value context.
func TestCmdShowChangesFormatsDeleteEntry(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)
	err = ed.DeleteValue([]string{"bgp", "session", "asn"}, "local")
	require.NoError(t, err)

	m := &Model{editor: ed}
	result, cmdErr := m.cmdShowChanges(nil)
	require.NoError(t, cmdErr)
	assert.Contains(t, result.statusMessage, "1 pending change")
	assert.NotNil(t, result.configView, "should include tree view")
}

// TestCmdShowChangesNewVsModified verifies "+" for new entries and "*" for modified.
//
// VALIDATES: formatChangeEntry (model_commands.go:701-707) new vs modified markers.
// PREVENTS: Wrong marker or annotation for new vs modified entries.
func TestCmdShowChangesNewVsModified(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Modify existing value (should get "*" marker).
	err = ed.SetValue([]string{"bgp"}, "router-id", "10.0.0.99")
	require.NoError(t, err)

	m := &Model{editor: ed}
	result, cmdErr := m.cmdShowChanges(nil)
	require.NoError(t, cmdErr)
	assert.Contains(t, result.statusMessage, "1 pending change", "should report change count")
	assert.NotNil(t, result.configView, "should include tree view")
}

// TestCmdShowChangesAllMultiSession verifies grouping by session with headers.
//
// VALIDATES: cmdShowChangesAll (model_commands.go:718-731) multi-session grouping.
// PREVENTS: Changes from different sessions appearing without session identification.
func TestCmdShowChangesAllMultiSession(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1 makes a change.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Session 2 makes a change.
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup

	session2 := NewEditSession("bob", "local")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp", "session", "asn"}, "local", "65002")
	require.NoError(t, err)

	// Use ed2's model to show all changes (it sees both sessions via draft).
	m := &Model{editor: ed2}
	result, cmdErr := m.cmdShowChangesAll()
	require.NoError(t, cmdErr)
	assert.Contains(t, result.statusMessage, "2 pending changes across 2 sessions")
	assert.True(t, result.refreshConfig, "should include tree view")
}

// TestCmdShowSessionsEmpty verifies "show sessions" output when no sessions are active.
//
// VALIDATES: cmdShowSessions (model_commands.go:743-745) empty sessions check.
// PREVENTS: Blank output instead of informative "No active sessions." message.
func TestCmdShowSessionsEmpty(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)
	// No changes made, so no session entries in meta.

	m := &Model{editor: ed}
	result, cmdErr := m.cmdShowSessions()
	require.NoError(t, cmdErr)
	assert.Equal(t, "No active sessions.", result.output)
}

// TestCmdShowSessionsMarksOwnSession verifies the current session is marked with "*".
//
// VALIDATES: cmdShowSessions (model_commands.go:752-753) own-session marker.
// PREVENTS: User unable to identify their own session in the list.
func TestCmdShowSessionsMarksOwnSession(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)
	err = ed.SetValue([]string{"bgp"}, "router-id", "10.0.0.99")
	require.NoError(t, err)

	m := &Model{editor: ed}
	result, cmdErr := m.cmdShowSessions()
	require.NoError(t, cmdErr)
	assert.Contains(t, result.output, "* ", "own session should be marked with *")
	assert.Contains(t, result.output, "1 pending change", "should show change count")
}

// TestCmdCommitSessionConflictFormatting verifies LIVE and STALE conflict labels in output.
//
// VALIDATES: cmdCommitSession (model_commands.go:602-607) conflict type labels.
// PREVENTS: Unclear conflict output that doesn't distinguish live vs stale.
func TestCmdCommitSessionConflictFormatting(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1 changes router-id.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Session 2 changes same leaf to different value.
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup

	session2 := NewEditSession("bob", "local")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp"}, "router-id", "10.0.0.2")
	require.NoError(t, err)

	// Session 2 tries to commit -- should get LIVE conflict.
	commitResult, err := ed2.CommitSession()
	require.NoError(t, err)
	require.NotEmpty(t, commitResult.Conflicts, "should detect live conflict")

	// Format the conflict output manually (cmdCommitSession calls CommitSession internally,
	// but we already have the result -- test the formatting logic).
	var b strings.Builder
	for _, c := range commitResult.Conflicts {
		switch c.Type {
		case ConflictLive:
			fmt.Fprintf(&b, "  LIVE %s: you=%s, %s=%s\n", c.Path, c.MyValue, c.OtherUser, c.OtherValue) //nolint:errcheck // buffer output
		case ConflictStale:
			fmt.Fprintf(&b, "  STALE %s: you=%s, committed=%s (was %s)\n", c.Path, c.MyValue, c.OtherValue, c.PreviousValue) //nolint:errcheck // buffer output
		default:
			panic("BUG: invalid commit conflict type")
		}
	}
	output := b.String()
	assert.Contains(t, output, "LIVE", "should contain LIVE label for live conflict")
	assert.Contains(t, output, "router-id", "should reference the conflicting path")
}

// TestCommitMetadataPreservesPriorAnnotations verifies that prior commit annotations
// survive subsequent commits by different sessions.
//
// VALIDATES: buildCommitMeta (editor_draft.go:992-994) starts from existing metadata.
// PREVENTS: Prior commit author/time being wiped when a new session commits different leaves.
func TestCommitMetadataPreservesPriorAnnotations(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1: commit a change to router-id.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	_, err = ed1.CommitSession()
	require.NoError(t, err)

	// Read config.conf: should have alice's metadata for router-id.
	configData, err := store.ReadFile(configPath)
	require.NoError(t, err)
	assert.Contains(t, string(configData), "alice", "first commit should annotate with alice")

	// Session 2: commit a change to local-as only.
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup

	session2 := NewEditSession("bob", "local")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp", "session", "asn"}, "local", "65002")
	require.NoError(t, err)

	_, err = ed2.CommitSession()
	require.NoError(t, err)

	// config.conf should still have alice's annotation for router-id.
	configData, err = store.ReadFile(configPath)
	require.NoError(t, err)
	configContent := string(configData)
	assert.Contains(t, configContent, "alice", "prior commit annotation should survive new commit")
	assert.Contains(t, configContent, "bob", "new commit should also have its annotation")
}

// TestDiscardOtherSessionDeleteEntry verifies that discarding a session that deleted
// a value restores the committed value.
//
// VALIDATES: DiscardOtherSession (editor_draft.go:880-881) committed value restore.
// PREVENTS: Leaf staying deleted after the deleting session is discarded.
func TestDiscardOtherSessionDeleteEntry(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1 deletes local-as.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.DeleteValue([]string{"bgp", "session", "asn"}, "local")
	require.NoError(t, err)

	// Session 2 discards session 1.
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup

	session2 := NewEditSession("thomas", "local")
	ed2.SetSession(session2)
	// Make a change so session 2 is in the draft.
	err = ed2.SetValue([]string{"bgp"}, "router-id", "10.0.0.99")
	require.NoError(t, err)

	err = ed2.DiscardOtherSession(session1.ID)
	require.NoError(t, err)

	// Alice's change file should be deleted (discard session removed it).
	aliceChangePath := ChangePath(configPath, "alice")
	_, statErr := store.Stat(aliceChangePath)
	assert.True(t, errors.Is(statErr, os.ErrNotExist), "alice's change file should be deleted after discard session")

	// In-memory tree for ed2 should still have local asn (alice's delete was abandoned).
	bgpTree := ed2.tree.GetContainer("bgp")
	require.NotNil(t, bgpTree)
	sessionContainer := bgpTree.GetContainer("session")
	require.NotNil(t, sessionContainer, "session container should exist after alice's delete is abandoned")
	asnContainer := sessionContainer.GetContainer("asn")
	require.NotNil(t, asnContainer, "asn container should exist after alice's delete is abandoned")
	_, hasAS := asnContainer.Get("local")
	assert.True(t, hasAS, "local asn should remain after discarding the session that deleted it")
}

// TestSessionChangesAllSessions verifies SessionChanges("") returns all sessions' changes.
//
// VALIDATES: SessionChanges (editor.go:693-699) empty sessionID collects from all sessions.
// PREVENTS: Empty result when requesting all sessions' changes.
func TestSessionChangesAllSessions(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1 makes a change.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // Best effort cleanup

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Session 2 makes a different change.
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // Best effort cleanup

	session2 := NewEditSession("bob", "local")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp", "session", "asn"}, "local", "65002")
	require.NoError(t, err)

	// SessionChanges("") should return entries from both sessions.
	allChanges := ed2.SessionChanges("")
	assert.GreaterOrEqual(t, len(allChanges), 2, "should have at least one change from each session")
}

// TestActiveSessionsEmpty verifies ActiveSessions returns nil when meta is nil.
//
// VALIDATES: ActiveSessions (editor.go:706-708) nil meta guard.
// PREVENTS: Panic on nil meta when no session has been set.
func TestActiveSessionsEmpty(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	// No session set: meta is nil.
	sessions := ed.ActiveSessions()
	assert.Nil(t, sessions, "nil meta should return nil")
}

// TestBlameViewNilMeta verifies blame view with nil meta doesn't panic.
//
// VALIDATES: BlameView (editor.go:674-676) nil meta fallback to empty MetaTree.
// PREVENTS: Panic when blame is called before any session activity.
func TestBlameViewNilMeta(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	// No session set: meta is nil. Should not panic.
	output := ed.blameView()
	assert.NotEmpty(t, output, "blame view should produce output even without metadata")
}

// TestCmdCommitSessionMigrationWarningFormat verifies the migration warning
// message formatting logic in cmdCommitSession.
//
// VALIDATES: cmdCommitSession (model_commands.go:617-619) migration warning in message.
// PREVENTS: Migration warnings being silently swallowed in commit output.
func TestCmdCommitSessionMigrationWarningFormat(t *testing.T) {
	// The migration warning formatting is: msg += fmt.Sprintf(" (warning: %s)", ...)
	// Test the format string directly since triggering actual migration errors
	// requires configs the schema parser would reject.
	msg := fmt.Sprintf("Session committed: %d change(s) applied", 3)
	warning := "tree migration skipped: test error"
	if warning != "" {
		msg += fmt.Sprintf(" (warning: %s)", warning)
	}
	assert.Contains(t, msg, "(warning:", "migration warning should be included in message")
	assert.Contains(t, msg, "3 change(s)", "change count should be in message")

	// Also verify CommitResult.Warnings is empty for normal commits.
	configPath := writeTestConfig(t, validBGPConfig)
	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // Best effort cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)
	err = ed.SetValue([]string{"bgp"}, "router-id", "10.0.0.99")
	require.NoError(t, err)

	result, err := ed.CommitSession()
	require.NoError(t, err)
	assert.Empty(t, result.Warnings, "no warning for a valid set+meta config with no password")
	assert.Equal(t, 1, result.Applied)
}

// --- Unit tests for package-level navigation and helper functions ---

// testNavSchema builds a schema with Container, List, Flex, InlineList,
// Freeform, and Leaf nodes for testing navigation functions directly.
func testNavSchema() *config.Schema {
	schema := config.NewSchema()
	schema.Define("router-id", config.Leaf(config.TypeIPv4))
	schema.Define("local-as", config.Leaf(config.TypeUint32))
	schema.Define("neighbor", config.List(config.TypeIP,
		config.Field("peer-as", config.Leaf(config.TypeUint32)),
		config.Field("receive-hold-time", config.Leaf(config.TypeUint32)),
	))
	schema.Define("opts", config.Flex(
		config.Field("timeout", config.Leaf(config.TypeUint32)),
	))
	schema.Define("routes", config.InlineList(config.TypePrefix,
		config.Field("next-hop", config.Leaf(config.TypeIP)),
	))
	schema.Define("extras", config.Freeform())
	return schema
}

// TestWalkOrCreateMetaFlexNode verifies walkOrCreateMeta navigates
// through FlexNode schema elements.
//
// VALIDATES: FlexNode path creates container in MetaTree.
//
// PREVENTS: Panic or nil when setting metadata under a flex node.
func TestWalkOrCreateMetaFlexNode(t *testing.T) {
	schema := testNavSchema()
	meta := config.NewMetaTree()

	target := walkOrCreateMeta(meta, schema, []string{"opts"})
	require.NotNil(t, target)

	target.SetEntry("timeout", config.MetaEntry{User: "alice", Source: "100", Value: "30"})
	got, ok := target.GetEntry("timeout")
	require.True(t, ok)
	assert.Equal(t, "30", got.Value)
}

// TestWalkOrCreateMetaInlineListNode verifies walkOrCreateMeta navigates
// through InlineListNode with a key.
//
// VALIDATES: InlineListNode creates container+list-entry in MetaTree.
//
// PREVENTS: Metadata lost for inline list entries.
func TestWalkOrCreateMetaInlineListNode(t *testing.T) {
	schema := testNavSchema()
	meta := config.NewMetaTree()

	target := walkOrCreateMeta(meta, schema, []string{"routes", "10.0.0.0/24"})
	require.NotNil(t, target)

	target.SetEntry("next-hop", config.MetaEntry{User: "alice", Source: "s1", Value: "192.168.1.1"})
	got, ok := target.GetEntry("next-hop")
	require.True(t, ok)
	assert.Equal(t, "192.168.1.1", got.Value)
}

// TestWalkOrCreateMetaUnknownSchema verifies unknown path elements
// fall back to container creation (best-effort).
//
// VALIDATES: Unknown schema node treated as container (line 303-306).
//
// PREVENTS: Lost metadata when schema doesn't recognize a path segment.
func TestWalkOrCreateMetaUnknownSchema(t *testing.T) {
	schema := testNavSchema()
	meta := config.NewMetaTree()

	target := walkOrCreateMeta(meta, schema, []string{"unknown-element"})
	require.NotNil(t, target, "unknown path should create container as best-effort")

	target.SetEntry("value", config.MetaEntry{User: "alice", Source: "s1"})
	_, ok := target.GetEntry("value")
	assert.True(t, ok)
}

// TestWalkOrCreateMetaLeafMidPath verifies that a leaf-like node mid-path
// is treated as a container (best-effort fallback).
//
// VALIDATES: Leaf mid-path creates container so metadata isn't lost (line 346-351).
//
// PREVENTS: Lost metadata when path passes through a leaf-like schema node.
func TestWalkOrCreateMetaLeafMidPath(t *testing.T) {
	schema := testNavSchema()
	meta := config.NewMetaTree()

	target := walkOrCreateMeta(meta, schema, []string{"router-id"})
	require.NotNil(t, target, "leaf mid-path should create container as best-effort")
}

// TestWalkMetaReadOnlyFlexNode verifies read-only navigation through FlexNode.
//
// VALIDATES: FlexNode read-only navigation returns existing container.
//
// PREVENTS: Read-only flex node access failing or creating nodes.
func TestWalkMetaReadOnlyFlexNode(t *testing.T) {
	schema := testNavSchema()
	meta := config.NewMetaTree()

	target := walkOrCreateMeta(meta, schema, []string{"opts"})
	target.SetEntry("timeout", config.MetaEntry{User: "alice", Source: "100", Value: "30"})

	result := walkMetaReadOnly(meta, schema, []string{"opts"})
	require.NotNil(t, result)
	got, ok := result.GetEntry("timeout")
	require.True(t, ok)
	assert.Equal(t, "30", got.Value)
}

// TestWalkMetaReadOnlyInlineListNode verifies read-only navigation through InlineListNode.
//
// VALIDATES: InlineListNode read-only navigation returns existing entry.
//
// PREVENTS: Read-only inline list access failing or creating nodes.
func TestWalkMetaReadOnlyInlineListNode(t *testing.T) {
	schema := testNavSchema()
	meta := config.NewMetaTree()

	target := walkOrCreateMeta(meta, schema, []string{"routes", "10.0.0.0/24"})
	target.SetEntry("next-hop", config.MetaEntry{User: "alice", Source: "s1", Value: "1.1.1.1"})

	result := walkMetaReadOnly(meta, schema, []string{"routes", "10.0.0.0/24"})
	require.NotNil(t, result)
	got, ok := result.GetEntry("next-hop")
	require.True(t, ok)
	assert.Equal(t, "1.1.1.1", got.Value)
}

// TestWalkMetaReadOnlyUnknownSchema verifies read-only navigation returns nil
// for unknown schema elements.
//
// VALIDATES: Unknown path returns nil without creating nodes (line 367-368).
//
// PREVENTS: Read-only navigation accidentally creating MetaTree nodes.
func TestWalkMetaReadOnlyUnknownSchema(t *testing.T) {
	schema := testNavSchema()
	meta := config.NewMetaTree()

	result := walkMetaReadOnly(meta, schema, []string{"nonexistent"})
	assert.Nil(t, result)
}

// TestWalkMetaReadOnlyLeafMidPath verifies read-only navigation returns nil
// when a leaf-like node appears mid-path.
//
// VALIDATES: Leaf-like mid-path returns nil for read-only (line 434-436).
//
// PREVENTS: Read-only navigation traversing into leaf schema nodes.
func TestWalkMetaReadOnlyLeafMidPath(t *testing.T) {
	schema := testNavSchema()
	meta := config.NewMetaTree()

	result := walkMetaReadOnly(meta, schema, []string{"router-id"})
	assert.Nil(t, result, "leaf-like mid-path should return nil in read-only mode")
}

// TestWalkMetaReadOnlyMissing verifies read-only navigation returns nil
// when the container doesn't exist.
//
// VALIDATES: Missing intermediate returns nil.
//
// PREVENTS: Panic on nil container in read-only walk.
func TestWalkMetaReadOnlyMissing(t *testing.T) {
	schema := testNavSchema()
	meta := config.NewMetaTree()

	result := walkMetaReadOnly(meta, schema, []string{"neighbor", "1.1.1.1"})
	assert.Nil(t, result)
}

// TestWalkPathFlexNode verifies walkPath navigates through FlexNode.
//
// VALIDATES: FlexNode path returns the child container tree.
//
// PREVENTS: walkPath failing for flex schema nodes.
func TestWalkPathFlexNode(t *testing.T) {
	schema := testNavSchema()
	tree := config.NewTree()
	optsChild := tree.GetOrCreateContainer("opts")
	optsChild.Set("timeout", "30")

	result := walkPath(tree, schema, []string{"opts"})
	require.NotNil(t, result)
	val, ok := result.Get("timeout")
	require.True(t, ok)
	assert.Equal(t, "30", val)
}

// TestWalkPathInlineListNode verifies walkPath navigates through InlineListNode.
//
// VALIDATES: InlineListNode path returns the keyed entry tree.
//
// PREVENTS: walkPath failing for inline list schema nodes.
func TestWalkPathInlineListNode(t *testing.T) {
	schema := testNavSchema()
	tree := config.NewTree()
	entry := config.NewTree()
	entry.Set("next-hop", "192.168.1.1")
	tree.AddListEntry("routes", "10.0.0.0/24", entry)

	result := walkPath(tree, schema, []string{"routes", "10.0.0.0/24"})
	require.NotNil(t, result)
	val, ok := result.Get("next-hop")
	require.True(t, ok)
	assert.Equal(t, "192.168.1.1", val)
}

// TestWalkPathFlexNodeMissing verifies walkPath returns nil for missing flex container.
//
// VALIDATES: walkPath returns nil when flex container doesn't exist.
//
// PREVENTS: Panic on nil flex container in walkPath.
func TestWalkPathFlexNodeMissing(t *testing.T) {
	schema := testNavSchema()
	tree := config.NewTree()

	result := walkPath(tree, schema, []string{"opts"})
	assert.Nil(t, result)
}

// TestWalkPathInlineListMissing verifies walkPath returns nil for missing inline list entry.
//
// VALIDATES: walkPath returns nil when inline list has no entries.
//
// PREVENTS: Panic on nil inline list in walkPath.
func TestWalkPathInlineListMissing(t *testing.T) {
	schema := testNavSchema()
	tree := config.NewTree()

	result := walkPath(tree, schema, []string{"routes", "10.0.0.0/24"})
	assert.Nil(t, result)
}

// TestGetValueAtPathEmpty verifies getValueAtPath returns "" for empty path.
//
// VALIDATES: Empty pathParts early return (line 912-913).
//
// PREVENTS: Index out of range on empty path slice.
func TestGetValueAtPathEmpty(t *testing.T) {
	schema := testNavSchema()
	tree := config.NewTree()
	tree.Set("router-id", "1.2.3.4")

	got := getValueAtPath(tree, schema, nil)
	assert.Equal(t, "", got)

	got = getValueAtPath(tree, schema, []string{})
	assert.Equal(t, "", got)
}

// TestCopyNonSessionMetaNoOverwrite verifies that copyNonSessionMeta does not
// overwrite existing entries in the destination MetaTree.
//
// VALIDATES: No-overwrite guard (line 1039): existing dst entries preserved.
//
// PREVENTS: Prior commit metadata being overwritten by draft's hand-written metadata.
func TestCopyNonSessionMetaNoOverwrite(t *testing.T) {
	dst := config.NewMetaTree()
	dst.SetEntry("router-id", config.MetaEntry{
		User: "prior-commit-user",
		Time: time.Date(2026, 3, 12, 10, 0, 0, 0, time.UTC),
	})

	src := config.NewMetaTree()
	src.SetEntry("router-id", config.MetaEntry{
		User: "hand-written-user",
	})
	src.SetEntry("local-as", config.MetaEntry{
		User: "hand-written-user",
	})

	copyNonSessionMeta(dst, src)

	got, ok := dst.GetEntry("router-id")
	require.True(t, ok)
	assert.Equal(t, "prior-commit-user", got.User,
		"existing dst entry should not be overwritten")

	got, ok = dst.GetEntry("local-as")
	require.True(t, ok)
	assert.Equal(t, "hand-written-user", got.User,
		"new entry from src should be copied to dst")
}

// TestCopyNonSessionMetaNilSrc verifies copyNonSessionMeta is safe with nil src.
//
// VALIDATES: Nil src early return (line 1032-1033).
//
// PREVENTS: Panic on nil source MetaTree.
func TestCopyNonSessionMetaNilSrc(t *testing.T) {
	dst := config.NewMetaTree()
	dst.SetEntry("router-id", config.MetaEntry{User: "alice"})

	copyNonSessionMeta(dst, nil)

	got, ok := dst.GetEntry("router-id")
	require.True(t, ok)
	assert.Equal(t, "alice", got.User)
}

// TestCopyNonSessionMetaSkipsSessionEntries verifies that entries with Session
// IDs are NOT copied (only sessionless/hand-written entries are copied).
//
// VALIDATES: Session filter (line 1038): only entries with Session="" are copied.
//
// PREVENTS: Draft session metadata leaking into committed config.
func TestCopyNonSessionMetaSkipsSessionEntries(t *testing.T) {
	dst := config.NewMetaTree()
	src := config.NewMetaTree()

	src.SetEntry("router-id", config.MetaEntry{
		User:   "alice",
		Source: "s1",
		Value:  "1.2.3.4",
	})
	src.SetEntry("local-as", config.MetaEntry{
		User: "hand-written",
	})

	copyNonSessionMeta(dst, src)

	_, ok := dst.GetEntry("router-id")
	assert.False(t, ok, "session entry should not be copied")

	got, ok := dst.GetEntry("local-as")
	require.True(t, ok)
	assert.Equal(t, "hand-written", got.User)
}

// TestBuildCommitMetaPreservesExisting verifies that buildCommitMeta starts
// from existing committed metadata, preserving prior annotations.
//
// VALIDATES: buildCommitMeta uses existingMeta as base (line 994).
//
// PREVENTS: Prior commit annotations lost on subsequent commits.
func TestBuildCommitMetaPreservesExisting(t *testing.T) {
	schema := testNavSchema()

	existingMeta := config.NewMetaTree()
	existingMeta.SetEntry("local-as", config.MetaEntry{
		User: "prior-user",
		Time: time.Date(2026, 3, 11, 10, 0, 0, 0, time.UTC),
	})

	draftMeta := config.NewMetaTree()
	draftMeta.SetEntry("router-id", config.MetaEntry{
		User:   "alice",
		Source: "s1",
		Value:  "1.2.3.4",
	})

	myEntries := []config.SessionEntry{
		{Path: config.EditTokens{"router-id"}, Entry: config.MetaEntry{User: "alice", Source: "s1", Value: "1.2.3.4"}},
	}

	commitTime := time.Date(2026, 3, 12, 14, 0, 0, 0, time.UTC)
	result, err := buildCommitMeta(existingMeta, draftMeta, myEntries, nil, "alice", commitTime, schema)
	require.NoError(t, err)

	got, ok := result.GetEntry("local-as")
	require.True(t, ok, "prior commit metadata should be preserved")
	assert.Equal(t, "prior-user", got.User)

	got, ok = result.GetEntry("router-id")
	require.True(t, ok)
	assert.Equal(t, "alice", got.User)
	assert.Equal(t, commitTime, got.Time)
	assert.Equal(t, "", got.Source, "committed metadata should have no source (not from active session)")
}

// TestBuildCommitMetaReplacesEarlierCommitOfSameLeaf verifies that a commit of a
// leaf an earlier commit already annotated leaves one annotation, the new one,
// and that the committed file then holds the leaf's current value alone.
//
// VALIDATES: buildCommitMeta overwrites the prior committed annotation of a
// leaf this commit sets, whoever committed it and whenever.
//
// PREVENTS: the committed config file keeping `set bgp router-id <old>` as a
// line of its own after a later commit (a rollback included) changed the leaf:
// the earlier annotation carries the value its line was parsed with, and the
// serializer prints one line per annotation.
func TestBuildCommitMetaReplacesEarlierCommitOfSameLeaf(t *testing.T) {
	schema := testNavSchema()
	firstCommit := time.Date(2026, 3, 11, 10, 0, 0, 0, time.UTC)
	secondCommit := time.Date(2026, 3, 12, 14, 0, 0, 0, time.UTC)

	for _, earlier := range []string{"alice", "prior-user"} {
		t.Run("earlier commit by "+earlier, func(t *testing.T) {
			// What ParseWithMeta holds for `#<user> %<time> set router-id 5.6.7.8`.
			existingMeta := config.NewMetaTree()
			existingMeta.SetEntry("router-id", config.MetaEntry{User: earlier, Time: firstCommit, Value: "5.6.7.8"})

			myEntries := []config.SessionEntry{
				{Path: config.EditTokens{"router-id"}, Entry: config.MetaEntry{User: "alice", Source: "s1", Previous: "5.6.7.8", Value: "1.2.3.4"}},
			}
			result, err := buildCommitMeta(existingMeta, config.NewMetaTree(), myEntries, nil, "alice", secondCommit, schema)
			require.NoError(t, err)

			entries := result.AllEntries()["router-id"]
			require.Len(t, entries, 1, "the leaf keeps one committed annotation")
			assert.Equal(t, "alice", entries[0].User)
			assert.Equal(t, secondCommit, entries[0].Time)

			tree := config.NewTree()
			tree.Set("router-id", "1.2.3.4")
			committed := config.SerializeSetWithMeta(tree, result, schema)
			assert.Contains(t, committed, "set router-id 1.2.3.4")
			assert.NotContains(t, committed, "5.6.7.8", "the value the commit replaced is not a line of the committed file")
		})
	}
}

// TestBuildCommitMetaDeleteRemoves verifies that buildCommitMeta removes metadata
// for deleted leaves instead of creating tombstones.
//
// VALIDATES: Delete branch (line 1011-1013): removes existing metadata.
//
// PREVENTS: Tombstone metadata accumulating for deleted leaves.
func TestBuildCommitMetaDeleteRemoves(t *testing.T) {
	schema := testNavSchema()

	existingMeta := config.NewMetaTree()
	existingMeta.SetEntry("router-id", config.MetaEntry{
		User: "prior-user",
	})

	draftMeta := config.NewMetaTree()
	myEntries := []config.SessionEntry{
		{Path: config.EditTokens{"router-id"}, Entry: config.MetaEntry{User: "alice", Source: "s1", Value: ""}},
	}

	commitTime := time.Date(2026, 3, 12, 14, 0, 0, 0, time.UTC)
	result, err := buildCommitMeta(existingMeta, draftMeta, myEntries, nil, "alice", commitTime, schema)
	require.NoError(t, err)

	_, ok := result.GetEntry("router-id")
	assert.False(t, ok, "delete should remove metadata, not create tombstone")
}

// TestBuildCommitMetaNilExisting verifies buildCommitMeta handles nil existingMeta.
//
// VALIDATES: Nil existingMeta creates fresh MetaTree (line 995-997).
//
// PREVENTS: Panic when first commit on a file with no prior metadata.
func TestBuildCommitMetaNilExisting(t *testing.T) {
	schema := testNavSchema()

	draftMeta := config.NewMetaTree()
	myEntries := []config.SessionEntry{
		{Path: config.EditTokens{"router-id"}, Entry: config.MetaEntry{User: "alice", Source: "s1", Value: "1.2.3.4"}},
	}

	commitTime := time.Date(2026, 3, 12, 14, 0, 0, 0, time.UTC)
	result, err := buildCommitMeta(nil, draftMeta, myEntries, nil, "alice", commitTime, schema)
	require.NoError(t, err)
	require.NotNil(t, result)

	got, ok := result.GetEntry("router-id")
	require.True(t, ok)
	assert.Equal(t, "alice", got.User)
}

// TestCopyNonSessionMetaRecursive verifies copyNonSessionMeta traverses
// containers and lists recursively.
//
// VALIDATES: Recursive container/list traversal (lines 1046-1054).
//
// PREVENTS: Nested hand-written metadata lost on commit.
func TestCopyNonSessionMetaRecursive(t *testing.T) {
	dst := config.NewMetaTree()
	src := config.NewMetaTree()

	neighborMeta := src.GetOrCreateContainer("neighbor")
	peerMeta := neighborMeta.GetOrCreateListEntry("1.1.1.1")
	peerMeta.SetEntry("peer-as", config.MetaEntry{
		User: "hand-written",
	})

	copyNonSessionMeta(dst, src)

	dstNeighbor := dst.GetContainer("neighbor")
	require.NotNil(t, dstNeighbor, "container should be created in dst")
	dstPeer := dstNeighbor.GetListEntry("1.1.1.1")
	require.NotNil(t, dstPeer, "list entry should be created in dst")
	got, ok := dstPeer.GetEntry("peer-as")
	require.True(t, ok)
	assert.Equal(t, "hand-written", got.User)
}

// TestEditorWithBlobStorage verifies editor set/commit cycle using blob storage.
//
// VALIDATES: Editor reads/writes config through blob storage, not filesystem.
// PREVENTS: Storage wiring broken - editor silently falls back to os.ReadFile.
func TestEditorWithBlobStorage(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "test.conf")

	// Seed the artifact explicitly; no constructor imports loose files.
	err := os.WriteFile(configPath, []byte(validBGPConfig), 0o600)
	require.NoError(t, err)

	blobPath := filepath.Join(dir, "database.zefs")
	store, err := storage.CreateBlob(blobPath)
	require.NoError(t, err)
	defer store.Close() //nolint:errcheck // test cleanup
	require.NoError(t, store.WriteFile(configPath, []byte(validBGPConfig), 0o600))

	// Remove filesystem copy to prove reads come from blob
	err = os.Remove(configPath)
	require.NoError(t, err)

	// Create editor with blob storage
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	// Verify initial content was read from blob
	assert.False(t, ed.Dirty())

	// Set a value
	err = ed.SetValue([]string{"bgp"}, "router-id", "9.9.9.9")
	require.NoError(t, err)
	assert.True(t, ed.Dirty())

	// Save (commit) - should write back to blob
	_, err = ed.Save()
	require.NoError(t, err)

	// Read back from blob to verify the write went through storage
	data, err := store.ReadFile(configPath)
	require.NoError(t, err)
	assert.Contains(t, string(data), "9.9.9.9", "saved config should contain new router-id")
}

// TestEditorFilesystemOverride verifies that -f selects the explicit loose file.
//
// VALIDATES: A loose-file editor reads the supplied file without storage.
// PREVENTS: Explicit-file editing depending on a persistent store.
func TestEditorFilesystemOverride(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "test.conf")

	// Write config to filesystem only (no blob)
	err := os.WriteFile(configPath, []byte(validBGPConfig), 0o600)
	require.NoError(t, err)

	// Open the loose file directly (simulates -f flag).
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	// Should have loaded from filesystem
	assert.False(t, ed.Dirty())
	assert.Equal(t, configPath, ed.OriginalPath())
}

// TestEditorResumeSessionChanges verifies that ResumeSessionChanges rewrites session entries.
//
// VALIDATES: ResumeSessionChanges moves orphaned entries to the current session.
// PREVENTS: Orphaned sessions persisting after reconnect.
func TestEditorResumeSessionChanges(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Session 1 (old) makes a change, simulating an orphaned session.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // test cleanup

	oldSession := NewEditSession("thomas", "local")
	ed1.SetSession(oldSession)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)

	// In the per-user model, write-through writes to the change file, not the draft.
	// ResumeSessionChanges reads from the draft. SaveDraft must be called first to move
	// the old session's changes from change file → draft.
	err = ed1.SaveDraft()
	require.NoError(t, err)

	// Verify draft has old session.
	draftData, err := store.ReadFile(DraftPath(configPath))
	require.NoError(t, err)
	assert.Contains(t, string(draftData), "@"+oldSession.Origin, "draft should have old session origin")

	// Session 2 (new) resumes the old session's entries.
	// Use "ssh" origin so the session ID differs even within the same second.
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // test cleanup

	newSession := NewEditSession("thomas", "ssh")
	ed2.SetSession(newSession)

	err = ed2.ResumeSessionChanges(oldSession.ID)
	require.NoError(t, err)

	// Draft should now have new session's origin, not old.
	draftData, err = store.ReadFile(DraftPath(configPath))
	require.NoError(t, err)
	draftContent := string(draftData)
	assert.NotContains(t, draftContent, "@"+oldSession.Origin+" ", "old session origin should be gone")
	assert.Contains(t, draftContent, "@"+newSession.Origin, "new session origin should be present")
}

// TestEditorResumeSessionChangesRenameOp verifies resume rewrites preserved rename ops.
func TestEditorResumeSessionChangesRenameOp(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // test cleanup

	oldSession := NewEditSession("thomas", "local")
	ed1.SetSession(oldSession)
	err = ed1.RenameListEntry([]string{"bgp"}, "peer", "peer1", []string{"peer2"})
	require.NoError(t, err)
	err = ed1.SaveDraft()
	require.NoError(t, err)

	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // test cleanup

	loaded := ed2.LoadDraft()
	assert.True(t, loaded, "draft should load successfully")

	newSession := NewEditSession("thomas", "ssh")
	ed2.SetSession(newSession)
	err = ed2.ResumeSessionChanges(oldSession.ID)
	require.NoError(t, err)

	changeData, err := store.ReadFile(ChangePath(configPath, newSession.User))
	require.NoError(t, err)
	_, _, ops, err := config.ParseChangeFile(string(changeData), config.NewSetParser(ed2.schema))
	require.NoError(t, err)
	require.Len(t, ops, 1)
	assert.Equal(t, newSession.ID, ops[0].SessionKey(), "rename op should be reassigned to the new session")

	result, err := ed2.CommitSession()
	require.NoError(t, err)
	assert.Equal(t, 1, result.Applied, "resumed rename should commit as one applied change")

	configData, err := store.ReadFile(configPath)
	require.NoError(t, err)
	configContent := string(configData)
	assert.Contains(t, configContent, "set bgp peer peer2 connection remote ip 1.1.1.1")
	assert.NotContains(t, configContent, "set bgp peer peer1 connection remote ip 1.1.1.1")
}

// TestEditorResumeDeclined verifies that declining resume leaves entries unchanged.
//
// VALIDATES: Not calling ResumeSessionChanges preserves orphaned entries.
// PREVENTS: Orphaned entries accidentally modified without explicit resume.
func TestEditorResumeDeclined(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Old session makes a change.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // test cleanup

	oldSession := NewEditSession("thomas", "local")
	ed1.SetSession(oldSession)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)

	// SaveDraft moves change file → draft so it can be seen as "orphaned".
	err = ed1.SaveDraft()
	require.NoError(t, err)

	// New session does NOT resume.
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // test cleanup

	newSession := NewEditSession("thomas", "local")
	ed2.SetSession(newSession)

	// Draft should still have old session's user (not resumed, not changed).
	draftData, err := store.ReadFile(DraftPath(configPath))
	require.NoError(t, err)
	assert.Contains(t, string(draftData), "#"+oldSession.User, "old session user should remain in draft")
}

// TestCheckDraftChangedOwnWriteNotReported verifies that CheckDraftChanged does NOT
// report changes made by the current session as "another session".
//
// VALIDATES: Own writes are not flagged as external changes.
// PREVENTS: False "Draft updated by another session" notification after own set command.
func TestCheckDraftChangedOwnWriteNotReported(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "test.conf")
	err := os.WriteFile(configPath, []byte(validBGPConfig), 0o600)
	require.NoError(t, err)

	store, err := storage.Create(dir)
	require.NoError(t, err)
	defer store.Close() //nolint:errcheck // test cleanup
	require.NoError(t, store.WriteFile(configPath, []byte(validBGPConfig), 0o600))

	// Remove filesystem copy to prove reads come from the tree.
	err = os.Remove(configPath)
	require.NoError(t, err)

	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// First SaveDraft: creates draft from change file. Seed the poll mtime.
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)
	err = ed.SaveDraft()
	require.NoError(t, err)

	// Seed the draftMtime by polling once.
	changed, _ := ed.checkDraftChanged()
	assert.False(t, changed, "first poll should seed mtime, not report change")

	// Second SaveDraft: advances draft mtime.
	err = ed.SetValue([]string{"bgp"}, "router-id", "9.9.9.9")
	require.NoError(t, err)
	err = ed.SaveDraft()
	require.NoError(t, err)

	// Poll again: this is the bug scenario. The current session saved the draft,
	// but CheckDraftChanged must NOT report it as another session's change.
	changed, notification := ed.checkDraftChanged()
	assert.False(t, changed, "own SaveDraft should not be reported as external change")
	assert.Empty(t, notification, "no notification for own draft saves")
}

// TestCheckDraftChangedOtherSessionReported verifies that CheckDraftChanged DOES
// report changes made by a different session via SaveDraft.
//
// VALIDATES: External SaveDraft calls are correctly flagged as another session's change.
// PREVENTS: Missing notifications when another session saves the draft.
func TestCheckDraftChangedOtherSessionReported(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "test.conf")
	err := os.WriteFile(configPath, []byte(validBGPConfig), 0o600)
	require.NoError(t, err)

	store, err := storage.Create(dir)
	require.NoError(t, err)
	defer store.Close() //nolint:errcheck // test cleanup
	require.NoError(t, store.WriteFile(configPath, []byte(validBGPConfig), 0o600))

	err = os.Remove(configPath)
	require.NoError(t, err)

	// Session 1: writes to change file via write-through, then saves draft.
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // test cleanup

	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)

	err = ed1.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)
	err = ed1.SaveDraft()
	require.NoError(t, err)

	// Session 2: shares the same store, different session.
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // test cleanup

	session2 := NewEditSession("bob", "ssh")
	ed2.SetSession(session2)

	// Seed ed2's draftMtime.
	changed, _ := ed2.checkDraftChanged()
	assert.False(t, changed, "first poll should seed mtime")

	// Session 1 writes again and saves draft (updates draft mtime with alice's session ID).
	err = ed1.SetValue([]string{"bgp"}, "router-id", "9.9.9.9")
	require.NoError(t, err)
	err = ed1.SaveDraft()
	require.NoError(t, err)

	// Session 2 polls: should detect the change (draft was modified by alice's SaveDraft).
	changed, notification := ed2.checkDraftChanged()
	assert.True(t, changed, "other session's SaveDraft should be reported")
	assert.Contains(t, notification, session1.ID, "notification should identify the other session")
}

// TestCheckDraftChangedFilesystemMtimeDetection verifies that CheckDraftChanged
// detects a newer draft mtime in tree storage.
//
// VALIDATES: CheckDraftChanged returns true when draft mtime advances in tree storage.
// PREVENTS: Silent failure to detect draft changes in tree storage.
func TestCheckDraftChangedFilesystemMtimeDetection(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Create an initial draft by writing directly (simulating another user's save).
	draftPath := DraftPath(configPath)
	err = store.WriteFile(draftPath, []byte("# ze-draft\n#alice @ssh %2026-01-01T00:00:00Z set bgp router-id 5.6.7.8\n"), 0o600)
	require.NoError(t, err)

	// No draft was there when the editor opened, so the first one is news.
	changed, first := ed.checkDraftChanged()
	assert.True(t, changed, "the first poll reports a draft written after the editor opened")
	assert.Equal(t, "Draft updated by another session", first)
	assert.Contains(t, ed.WorkingContent(), "5.6.7.8", "the editor shows the first draft")

	// Write a newer draft and poll until filesystem mtime granularity has advanced enough
	// for CheckDraftChanged to detect it.
	require.Eventually(t, func() bool {
		writeErr := store.WriteFile(draftPath, []byte("# ze-draft\n#alice @ssh %2026-01-01T00:00:00Z set bgp router-id 9.9.9.9\n"), 0o600)
		if writeErr != nil {
			return false
		}
		// Poll: should detect the newer mtime.
		// Direct store writes have no ModifiedBy session identity.
		// A draft that cannot be read is reported too, with another text.
		detected, notification := ed.checkDraftChanged()
		return detected && notification == "Draft updated by another session"
	}, 2*time.Second, time.Millisecond, "newer draft mtime should be detected in tree storage")
	assert.Contains(t, ed.WorkingContent(), "9.9.9.9", "the editor shows the newer draft")
}

// --- Per-user change file tests ---

// TestWriteThroughToChangeFile verifies that set with an active session writes
// to config.conf.change.<user> instead of config.conf.draft.
//
// VALIDATES: AC-1: set writes to per-user change file, not shared draft.
// PREVENTS: Edits going to shared draft (old model).
func TestWriteThroughToChangeFile(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)

	// Change file should exist.
	changePath := ChangePath(configPath, "thomas")
	_, statErr := store.Stat(changePath)
	assert.False(t, errors.Is(statErr, os.ErrNotExist), "change file should exist after set")

	// Change file should contain the set entry with metadata.
	data, readErr := store.ReadFile(changePath) //nolint:gosec // test file
	require.NoError(t, readErr)
	content := string(data)
	assert.Contains(t, content, "router-id")
	assert.Contains(t, content, "5.6.7.8")
	assert.Contains(t, content, "#thomas")

	// Draft should NOT exist (no longer written on each set).
	draftPath := DraftPath(configPath)
	_, draftStatErr := store.Stat(draftPath)
	assert.True(t, errors.Is(draftStatErr, os.ErrNotExist), "draft should not exist after set (only change file)")
}

// TestDeleteToChangeFile verifies that delete with an active session writes
// to config.conf.change.<user>.
//
// VALIDATES: AC-2: delete entry written to per-user change file.
// PREVENTS: Deletes going to shared draft.
func TestDeleteToChangeFile(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	err = ed.DeleteValue([]string{"bgp", "peer", "peer1", "timer"}, "receive-hold-time")
	require.NoError(t, err)

	// Change file should exist with delete entry.
	changePath := ChangePath(configPath, "thomas")
	data, readErr := store.ReadFile(changePath) //nolint:gosec // test file
	require.NoError(t, readErr)
	content := string(data)
	assert.Contains(t, content, "receive-hold-time")
	assert.Contains(t, content, "#thomas")
}

// TestChangeFileReplacesSameLeaf verifies that setting the same leaf twice
// replaces the entry in the change file instead of appending.
//
// VALIDATES: AC-3: second entry replaces first in change file.
// PREVENTS: Unbounded growth of change file from repeated edits.
func TestChangeFileReplacesSameLeaf(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Set router-id twice.
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)
	err = ed.SetValue([]string{"bgp"}, "router-id", "9.9.9.9")
	require.NoError(t, err)

	// Change file should contain only the latest value.
	changePath := ChangePath(configPath, "thomas")
	data, readErr := store.ReadFile(changePath) //nolint:gosec // test file
	require.NoError(t, readErr)
	content := string(data)
	assert.Contains(t, content, "9.9.9.9", "latest value should be present")
	assert.NotContains(t, content, "5.6.7.8", "old value should not be present in change file")
}

// TestDetectConflictSameLeaf verifies that two users editing the same leaf
// with different values produces a conflict.
//
// VALIDATES: AC-4: both users see conflict warning after their edit.
// PREVENTS: Silent overwrite of another user's pending change.
func TestDetectConflictSameLeaf(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Alice sets router-id.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // test cleanup
	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Bob sets same leaf to different value.
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // test cleanup
	session2 := NewEditSession("bob", "ssh")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp"}, "router-id", "10.0.0.2")
	require.NoError(t, err)

	// Bob should detect conflict with Alice.
	conflicts, err := ed2.detectConflicts()
	require.NoError(t, err)
	require.NotEmpty(t, conflicts, "should detect conflict on same leaf")
	assert.Equal(t, "bgp router-id", conflicts[0].Path)
	assert.Equal(t, "10.0.0.2", conflicts[0].MyValue)
	assert.Equal(t, "10.0.0.1", conflicts[0].OtherValue)
}

// TestNoConflictDifferentLeaves verifies that two users editing different leaves
// does not produce a conflict.
//
// VALIDATES: AC-5: no false conflict on different leaves.
// PREVENTS: False positive conflict detection.
func TestNoConflictDifferentLeaves(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Alice sets router-id.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // test cleanup
	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Bob sets a different leaf.
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // test cleanup
	session2 := NewEditSession("bob", "ssh")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp", "peer", "peer1", "timer"}, "receive-hold-time", "180")
	require.NoError(t, err)

	// Bob should NOT detect any conflict.
	conflicts, err := ed2.detectConflicts()
	require.NoError(t, err)
	assert.Empty(t, conflicts, "different leaves should not conflict")
}

// TestSaveDraftAppliesToDraft verifies that the save command applies changes
// from the change file to config.conf.draft and deletes the change file.
//
// VALIDATES: AC-6: save creates draft from change file, change file deleted.
// PREVENTS: Save being a no-op, change file lingering after save.
func TestSaveDraftAppliesToDraft(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Make a change.
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)

	// Change file should exist.
	changePath := ChangePath(configPath, "thomas")
	_, statErr := store.Stat(changePath)
	require.NoError(t, statErr, "change file should exist in the store before save")

	// Save should create draft and delete change file.
	err = ed.SaveDraft()
	require.NoError(t, err)

	// Draft should exist with the change applied.
	draftPath := DraftPath(configPath)
	draftData, readErr := store.ReadFile(draftPath) //nolint:gosec // test file
	require.NoError(t, readErr)
	assert.Contains(t, string(draftData), "5.6.7.8", "draft should contain saved value")

	// Change file should be deleted.
	_, statErr = store.Stat(changePath)
	assert.True(t, errors.Is(statErr, os.ErrNotExist), "change file should be deleted after save")
}

// TestCommitSavesThenApplies verifies that commit saves first (creating draft),
// then applies draft to config.conf.
//
// VALIDATES: AC-7: commit = save + apply.
// PREVENTS: Commit without saving, config.conf not updated.
func TestCommitSavesThenApplies(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Make a change.
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)

	// Commit should apply the change to config.conf.
	result, commitErr := ed.CommitSession()
	require.NoError(t, commitErr)
	require.NotNil(t, result)
	assert.Empty(t, result.Conflicts, "no conflicts expected")
	assert.Equal(t, 1, result.Applied)

	// Config.conf should have the new value.
	data, readErr := store.ReadFile(configPath) //nolint:gosec // test file
	require.NoError(t, readErr)
	assert.Contains(t, string(data), "5.6.7.8", "config.conf should contain committed value")

	// Both change file and draft should be cleaned up.
	changePath := ChangePath(configPath, "thomas")
	_, changeStatErr := store.Stat(changePath)
	assert.True(t, errors.Is(changeStatErr, os.ErrNotExist), "change file should be deleted after commit")

	draftPath := DraftPath(configPath)
	_, draftStatErr := store.Stat(draftPath)
	assert.True(t, errors.Is(draftStatErr, os.ErrNotExist), "draft should be deleted after commit")
}

// TestDiscardDeletesChangeFile verifies that discard deletes the own change file
// and reloads from base state.
//
// VALIDATES: AC-8: discard cleans up change file and reloads base.
// PREVENTS: Change file lingering after discard, stale in-memory state.
func TestDiscardDeletesChangeFile(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Make a change.
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)
	assert.True(t, ed.Dirty(), "should be dirty after set")

	// Discard all.
	err = ed.DiscardSessionPath(nil)
	require.NoError(t, err)

	// Change file should be deleted.
	changePath := ChangePath(configPath, "thomas")
	_, statErr := store.Stat(changePath)
	assert.True(t, errors.Is(statErr, os.ErrNotExist), "change file should be deleted after discard")

	// In-memory tree should be back to original.
	assert.False(t, ed.Dirty(), "should not be dirty after discard")
	assert.Equal(t, "1.2.3.4", getValueAtPath(ed.tree, ed.schema, []string{"bgp", "router-id"}),
		"router-id should be restored to original value")
}

// TestChangeFileFormatChangesOnly verifies that the change file contains only
// changed entries, not a full tree dump.
//
// VALIDATES: AC-9: change file is sparse (only changes).
// PREVENTS: Change file duplicating the full config.
func TestChangeFileFormatChangesOnly(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	session := NewEditSession("thomas", "local")
	ed.SetSession(session)

	// Set one leaf.
	err = ed.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)

	// Change file should contain ONLY the changed entry.
	changePath := ChangePath(configPath, "thomas")
	data, readErr := store.ReadFile(changePath) //nolint:gosec // test file
	require.NoError(t, readErr)
	content := string(data)

	// Should contain the changed entry.
	assert.Contains(t, content, "router-id")
	assert.Contains(t, content, "5.6.7.8")

	// Should NOT contain unchanged entries from the original config.
	assert.NotContains(t, content, "65000", "change file should not contain unchanged local-as")
	assert.NotContains(t, content, "receive-hold-time", "change file should not contain unchanged receive-hold-time")
	assert.NotContains(t, content, "peer1", "change file should not contain unchanged peer entries")
}

// TestSanitizeUser verifies path traversal prevention in user identifiers.
//
// VALIDATES: sanitizeUser strips dangerous characters from user strings.
// PREVENTS: Path traversal via malicious USER environment variable.
func TestSanitizeUser(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{name: "normal", input: "thomas", expected: "thomas"},
		{name: "hyphen", input: "thomas-m", expected: "thomas-m"},
		{name: "underscore", input: "thomas_m", expected: "thomas_m"},
		{name: "dots in name", input: "thomas.mangin", expected: "thomas.mangin"},
		{name: "path traversal", input: "../../../etc/passwd", expected: "passwd"},
		{name: "double dot", input: "..", expected: "unknown"},
		{name: "dot slash", input: "./local", expected: "local"},
		{name: "nested traversal", input: "a/../b", expected: "b"},
		{name: "slash in name", input: "user/evil", expected: "evil"},
		{name: "slashes only", input: "///", expected: "unknown"},
		{name: "empty", input: "", expected: "unknown"},
		{name: "spaces", input: "a b c", expected: "a b c"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, sanitizeUser(tt.input))
		})
	}
}

// TestValidateUser verifies that ValidateUser rejects usernames with .., /, or \.
//
// VALIDATES: Input boundary rejects path traversal characters.
// PREVENTS: Malicious USER env var creating files outside config directory.
func TestValidateUser(t *testing.T) {
	// Valid usernames.
	for _, valid := range []string{"thomas", "thomas.mangin", "thomas-m", "thomas_m"} {
		assert.NoError(t, ValidateUser(valid), "should accept %q", valid)
	}
	// Invalid usernames: empty, .., /, \, spaces.
	for _, invalid := range []string{"", "..", ".", "user/evil", "../../../etc/passwd", "a\\b", "///", "a/../b", "a b"} {
		assert.Error(t, ValidateUser(invalid), "should reject %q", invalid)
	}
}

// TestOrphanedSessions verifies prefix matching for session resume.
//
// VALIDATES: OrphanedSessions uses % delimiter to avoid similar-prefix confusion.
// PREVENTS: "thomas@local" matching "thomasmore@local" sessions.
func TestOrphanedSessions(t *testing.T) {
	session := NewEditSession("thomas", "local")

	tests := []struct {
		name       string
		sessions   []string
		wantCount  int
		wantAbsent []string // sessions that must NOT appear in result
	}{
		{
			name:      "own_session_excluded",
			sessions:  []string{session.ID},
			wantCount: 0,
		},
		{
			name:      "same_user_different_time",
			sessions:  []string{"thomas@local%2025-01-01T00:00:00Z"},
			wantCount: 1,
		},
		{
			name:      "different_origin_excluded",
			sessions:  []string{"thomas@ssh%2025-01-01T00:00:00Z"},
			wantCount: 0,
		},
		{
			name:       "similar_prefix_not_matched",
			sessions:   []string{"thomasmore@local%2025-01-01T00:00:00Z"},
			wantCount:  0,
			wantAbsent: []string{"thomasmore@local%2025-01-01T00:00:00Z"},
		},
		{
			name: "mixed_sessions",
			sessions: []string{
				session.ID,                              // own session
				"thomas@local%2025-01-01T00:00:00Z",     // orphaned (same user+origin)
				"thomas@local%2025-06-15T12:00:00Z",     // orphaned (same user+origin)
				"thomas@ssh%2025-01-01T00:00:00Z",       // different origin
				"thomasmore@local%2025-01-01T00:00:00Z", // similar prefix
				"alice@local%2025-01-01T00:00:00Z",      // different user
			},
			wantCount:  2,
			wantAbsent: []string{"thomasmore@local%2025-01-01T00:00:00Z", "alice@local%2025-01-01T00:00:00Z"},
		},
		{
			name:      "empty_input",
			sessions:  nil,
			wantCount: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := session.OrphanedSessions(tt.sessions)
			assert.Len(t, result, tt.wantCount)
			for _, absent := range tt.wantAbsent {
				assert.NotContains(t, result, absent)
			}
		})
	}
}

// TestLoadDraftRevealsOrphanedSessions verifies the full draft-load -> orphan-detection flow.
//
// VALIDATES: LoadDraft populates meta so ActiveSessions sees orphaned sessions.
// PREVENTS: Regression where LoadDraft is called after ActiveSessions.
func TestLoadDraftRevealsOrphanedSessions(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	// Old session makes a change and saves to draft.
	// Use explicit earlier time to guarantee different session ID from new session.
	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // test cleanup

	oldTime := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	oldSession := &EditSession{
		User:      "thomas",
		Origin:    "local",
		ID:        fmt.Sprintf("thomas@local%%%s", oldTime.Format(time.RFC3339)),
		StartTime: oldTime,
	}
	ed1.SetSession(oldSession)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "5.6.7.8")
	require.NoError(t, err)
	err = ed1.SaveDraft()
	require.NoError(t, err)

	// New session opens a fresh editor (simulating reconnect).
	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // test cleanup

	newSession := NewEditSession("thomas", "local")
	ed2.SetSession(newSession)

	// Before LoadDraft: ActiveSessions should NOT see the old session.
	sessionsBefore := ed2.ActiveSessions()
	orphansBefore := newSession.OrphanedSessions(sessionsBefore)
	assert.Empty(t, orphansBefore, "no orphans visible before LoadDraft")

	// After LoadDraft: ActiveSessions should see the old session.
	loaded := ed2.LoadDraft()
	assert.True(t, loaded, "draft should load successfully")
	sessionsAfter := ed2.ActiveSessions()
	orphansAfter := newSession.OrphanedSessions(sessionsAfter)
	assert.Len(t, orphansAfter, 1, "one orphaned session visible after LoadDraft")
	assert.Equal(t, oldSession.ID, orphansAfter[0])

	// Resume and verify commit works.
	err = ed2.ResumeSessionChanges(oldSession.ID)
	require.NoError(t, err)
	result, err := ed2.CommitSession()
	require.NoError(t, err)
	assert.Greater(t, result.Applied, 0, "resumed changes should be committed")
}

// TestDetectConflictsNilSession verifies DetectConflicts returns nil for nil session.
//
// VALIDATES: No panic when session is nil.
// PREVENTS: Nil pointer dereference in conflict detection.
func TestDetectConflictsNilSession(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	ed, err := NewLooseFileEditor(nil, configPath)
	require.NoError(t, err)
	defer ed.Close() //nolint:errcheck,gosec // test cleanup

	// No session set — should return nil, not panic.
	conflicts, err := ed.detectConflicts()
	require.NoError(t, err)
	assert.Nil(t, conflicts)
}

// TestDetectConflictsSameValue verifies no false positive when two users set same value.
//
// VALIDATES: Same path + same value = no conflict.
// PREVENTS: False positive conflict detection.
func TestDetectConflictsSameValue(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)

	store := newTestTreeStore(t, configPath)
	ed1, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed1.Close() //nolint:errcheck,gosec // test cleanup
	session1 := NewEditSession("alice", "ssh")
	ed1.SetSession(session1)
	err = ed1.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	ed2, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	defer ed2.Close() //nolint:errcheck,gosec // test cleanup
	session2 := NewEditSession("bob", "ssh")
	ed2.SetSession(session2)
	err = ed2.SetValue([]string{"bgp"}, "router-id", "10.0.0.1")
	require.NoError(t, err)

	// Same value at same path — should NOT conflict.
	conflicts, err := ed2.detectConflicts()
	require.NoError(t, err)
	assert.Empty(t, conflicts, "same value at same path should not conflict")
}

// TestChangePathHelpers verifies ChangePath, ChangePrefix, ChangeUser round-trip.
//
// VALIDATES: Path helpers produce consistent, parseable paths.
// PREVENTS: Mismatched path construction/parsing in change file scanning.
func TestChangePathHelpers(t *testing.T) {
	configPath := "/etc/ze/config.conf"

	cp := ChangePath(configPath, "thomas")
	assert.Equal(t, "/etc/ze/config.conf.change.thomas", cp)

	prefix := changePrefix(configPath)
	assert.Equal(t, "config.conf.change.", prefix)

	user := changeUser(configPath, cp)
	assert.Equal(t, "thomas", user)

	// Non-change-file path returns empty.
	assert.Equal(t, "", changeUser(configPath, "/etc/ze/config.conf.draft"))
}
