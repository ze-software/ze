package web

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// testConfigStore creates one owner and explicitly seeds the fixture's config.
// Editors borrow this handle; the test closes it after every borrower finishes.
func testConfigStore(t *testing.T, configPath string) storage.Storage {
	t.Helper()
	content, err := os.ReadFile(configPath)
	require.NoError(t, err)
	store, err := storage.Create(filepath.Dir(configPath))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	require.NoError(t, store.WriteFile(filepath.Base(configPath), content, 0o600))
	return store
}

func testEmptyStore(t *testing.T) storage.Storage {
	t.Helper()
	store, err := storage.Create(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	return store
}

func testEditorFactory() contract.EditorFactory {
	return func(storeAny any, configPath string) (contract.Editor, error) {
		store, ok := storeAny.(storage.Storage)
		if !ok {
			return nil, fmt.Errorf("expected storage.Storage, got %T", storeAny)
		}
		ed, err := cli.NewIsolatedEditorWithStorage(store, configPath)
		if err != nil {
			return nil, err
		}
		return &testEditorAdapter{ed: ed}, nil
	}
}

func testEditSessionFactory() contract.EditSessionFactory {
	return func(username, origin string) contract.EditSession {
		s := cli.NewEditSession(username, origin)
		return contract.EditSession{
			User:   s.User,
			Origin: s.Origin,
			ID:     s.ID,
		}
	}
}

// testEditorFactoryCommitErr is like testEditorFactory but the produced editor
// fails CommitSession with commitErr, exercising the web commit error path (F3).
func testEditorFactoryCommitErr(commitErr error) contract.EditorFactory {
	return func(storeAny any, configPath string) (contract.Editor, error) {
		store, ok := storeAny.(storage.Storage)
		if !ok {
			return nil, fmt.Errorf("expected storage.Storage, got %T", storeAny)
		}
		ed, err := cli.NewIsolatedEditorWithStorage(store, configPath)
		if err != nil {
			return nil, err
		}
		return &testEditorAdapter{ed: ed, commitErr: commitErr}, nil
	}
}

// testEditorAdapter adapts *cli.Editor to contract.Editor for tests.
type testEditorAdapter struct {
	ed        *cli.Editor
	commitErr error // when set, CommitSession returns it (commit error-path tests)
}

func (a *testEditorAdapter) ExecuteConfigCommand(request contract.ConfigCommandRequest) (contract.ConfigCommandResult, error) {
	return a.ed.ExecuteConfigCommand(request)
}

func (a *testEditorAdapter) SetSession(s contract.EditSession) {
	a.ed.SetSession(cli.NewEditSession(s.User, s.Origin))
}
func (a *testEditorAdapter) ResumeSession() error { return a.ed.ResumeSession() }

func (a *testEditorAdapter) PendingDiscardChanges(username, origin string) ([]contract.PendingChange, error) {
	return a.ed.PendingDiscardChanges(username, origin)
}

func (a *testEditorAdapter) SessionID() string               { return a.ed.SessionID() }
func (a *testEditorAdapter) CreateEntry(path []string) error { return a.ed.CreateEntry(path) }
func (a *testEditorAdapter) SetValue(path []string, key, value string) error {
	return a.ed.SetValue(path, key, value)
}
func (a *testEditorAdapter) DeleteValue(path []string, key string) error {
	return a.ed.DeleteValue(path, key)
}
func (a *testEditorAdapter) DeleteByPath(fullPath []string) error {
	return a.ed.DeleteByPath(fullPath)
}
func (a *testEditorAdapter) ApplyEdits(edits []contract.Edit) error { return a.ed.ApplyEdits(edits) }
func (a *testEditorAdapter) RenameListEntry(parentPath []string, listName, oldKey string, dst []string) error {
	return a.ed.RenameListEntry(parentPath, listName, oldKey, dst)
}
func (a *testEditorAdapter) CommitSession() (*contract.CommitResult, error) {
	if a.commitErr != nil {
		return nil, a.commitErr
	}
	return a.ed.CommitSession()
}
func (a *testEditorAdapter) CommitSessionCandidate(stamp time.Time) (*contract.CommitResult, string, error) {
	return a.ed.CommitSessionCandidate(stamp)
}
func (a *testEditorAdapter) CommitSessionForce() (*contract.CommitResult, error) {
	if a.commitErr != nil {
		return nil, a.commitErr
	}
	return a.ed.CommitSessionForce()
}
func (a *testEditorAdapter) CommitSessionCandidateForce(stamp time.Time) (*contract.CommitResult, string, error) {
	return a.ed.CommitSessionCandidateForce(stamp)
}
func (a *testEditorAdapter) MarkCommittedContent(content string) error {
	return a.ed.MarkCommittedContent(content)
}
func (a *testEditorAdapter) SettleFailedCommit(cause error) (string, error) {
	return a.ed.SettleFailedCommit(cause)
}
func (a *testEditorAdapter) UnfinishedCommitNotice() string {
	return a.ed.UnfinishedCommitNotice()
}
func (a *testEditorAdapter) VerifySession() error        { return a.ed.VerifySession() }
func (a *testEditorAdapter) RefreshCommittedView() error { return a.ed.RefreshCommittedView() }
func (a *testEditorAdapter) PendingDiscardNotice() (string, int64) {
	return a.ed.PendingDiscardNotice()
}
func (a *testEditorAdapter) AckDiscardNotice(through int64) error {
	return a.ed.AckDiscardNotice(through)
}
func (a *testEditorAdapter) OriginalContent() string { return a.ed.OriginalContent() }
func (a *testEditorAdapter) WorkingContent() string  { return a.ed.WorkingContent() }
func (a *testEditorAdapter) CommitCandidate(force bool) (string, error) {
	return a.ed.CommitCandidate(force)
}
func (a *testEditorAdapter) CopyListEntry(parentPath []string, listName, srcKey string, dst []string) error {
	return a.ed.CopyListEntry(parentPath, listName, srcKey, dst)
}
func (a *testEditorAdapter) ApplyActivation(fullPath []string, activate bool) (string, error) {
	return a.ed.ApplyActivation(fullPath, activate)
}
func (a *testEditorAdapter) Discard() error { return a.ed.Discard() }
func (a *testEditorAdapter) DiscardSessionPath(path []string) error {
	return a.ed.DiscardSessionPath(path)
}
func (a *testEditorAdapter) DiscardOtherSession(sessionID string) error {
	return a.ed.DiscardOtherSession(sessionID)
}
func (a *testEditorAdapter) DiscardPending(request contract.DiscardRequest) (string, error) {
	return a.ed.DiscardPending(request)
}
func (a *testEditorAdapter) Diff() string { return a.ed.Diff() }
func (a *testEditorAdapter) PendingReview(path []string) (string, error) {
	return a.ed.PendingReview(path)
}
func (a *testEditorAdapter) SaveDraft() error { return a.ed.SaveDraft() }
func (a *testEditorAdapter) SetPreCommitValidate(fn func(candidate string) error) {
	a.ed.SetPreCommitValidate(fn)
}
func (a *testEditorAdapter) ListBackups() ([]contract.BackupInfo, error) {
	backups, err := a.ed.ListBackups()
	if err != nil {
		return nil, err
	}
	result := make([]contract.BackupInfo, len(backups))
	for i, b := range backups {
		result[i] = contract.BackupInfo{Path: b.Path, Timestamp: b.Timestamp.Format("2006-01-02 15:04:05")}
	}
	return result, nil
}
func (a *testEditorAdapter) Rollback(backupPath string) error   { return a.ed.Rollback(backupPath) }
func (a *testEditorAdapter) Tree() any                          { return a.ed.Tree() }
func (a *testEditorAdapter) ContentAtPath(path []string) string { return a.ed.ContentAtPath(path) }
func (a *testEditorAdapter) DisplayContentAtPath(path []string) string {
	return a.ed.DisplayContentAtPath(path)
}
func (a *testEditorAdapter) OriginalContentAtPath(path []string) string {
	return a.ed.OriginalContentAtPath(path)
}
func (a *testEditorAdapter) Dirty() bool              { return a.ed.Dirty() }
func (a *testEditorAdapter) ActiveSessions() []string { return a.ed.ActiveSessions() }
func (a *testEditorAdapter) SessionChanges(sessionID string) []contract.SessionChange {
	entries := a.ed.SessionChanges(sessionID)
	changes := make([]contract.SessionChange, len(entries))
	for i, e := range entries {
		changes[i] = contract.SessionChange{Path: e.Path.String(), Previous: e.Entry.Previous, Value: e.Entry.Value}
	}
	return changes
}
func (a *testEditorAdapter) PendingChanges(sessionID string) []contract.PendingChange {
	entries := a.ed.PendingChanges(sessionID)
	changes := make([]contract.PendingChange, len(entries))
	for i, entry := range entries {
		changes[i] = contract.PendingChange{
			User:     entry.User,
			Kind:     contract.PendingChangeKind(entry.Kind),
			Path:     entry.Path,
			Previous: entry.Previous,
			Value:    entry.Value,
			OldPath:  entry.OldPath,
			NewPath:  entry.NewPath,
		}
	}
	return changes
}
