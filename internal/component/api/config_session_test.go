package api

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// fakeEditor implements ConfigEditor for testing.
type fakeEditor struct {
	values           map[string]string
	deltaTracked     bool
	saved            bool
	discarded        bool
	candidateCleared bool
	originalContent  string
	stagedContent    string
	committedContent string
	// warnings is what CommitDelta and StageDeltaCandidate hand back, standing in
	// for the advisory lines a real commit produces (a weak password, a skipped
	// migration).
	warnings []string
}

func newFakeEditor() *fakeEditor {
	return &fakeEditor{values: make(map[string]string), originalContent: "# original\n"}
}

func (e *fakeEditor) SetValue(path []string, key, value string) error {
	e.values[strings.Join(path, ".")+"."+key] = value
	return nil
}

func (e *fakeEditor) DeleteByPath(fullPath []string) error {
	delete(e.values, strings.Join(fullPath, "."))
	return nil
}

func (e *fakeEditor) Diff() string {
	if len(e.values) == 0 {
		return ""
	}
	var b strings.Builder
	for k, v := range e.values {
		fmt.Fprintf(&b, "+%s = %s\n", k, v) //nolint:errcheck // buffer output
	}
	return b.String()
}

func (e *fakeEditor) EnableDeltaTracking() {
	e.deltaTracked = true
}

func (e *fakeEditor) CommitDelta(_ sourceaccess.CommitOrigin, validate func(previous, candidate string) error) ([]string, error) {
	if validate != nil {
		if err := validate(e.OriginalContent(), e.WorkingContent()); err != nil {
			return nil, err
		}
	}
	e.saved = true
	return e.warnings, nil
}

func (e *fakeEditor) VerifyDelta(_ sourceaccess.CommitOrigin, validate func(previous, candidate string) error) (previous, candidate string, err error) {
	if validate != nil {
		if err := validate(e.OriginalContent(), e.WorkingContent()); err != nil {
			return "", "", err
		}
	}
	return e.OriginalContent(), e.WorkingContent(), nil
}

func (e *fakeEditor) StageDeltaCandidate(_ time.Time, _ sourceaccess.CommitOrigin, validate func(previous, candidate string) error) (string, string, []string, error) {
	if validate != nil {
		if err := validate(e.OriginalContent(), e.WorkingContent()); err != nil {
			return "", "", nil, err
		}
	}
	e.stagedContent = e.WorkingContent()
	return e.stagedContent, "20260524-100000.000", e.warnings, nil
}

func (e *fakeEditor) ClearCandidate() error {
	e.candidateCleared = true
	return nil
}

func (e *fakeEditor) MarkCommittedContent(content string) error {
	e.committedContent = content
	e.originalContent = content
	return nil
}

func (e *fakeEditor) Discard() error {
	e.discarded = true
	e.values = make(map[string]string)
	return nil
}

func (e *fakeEditor) WorkingContent() string {
	return "# config\n"
}

func (e *fakeEditor) OriginalContent() string {
	return e.originalContent
}

func fakeEditorFactory() ConfigEditorFactory {
	return func() (ConfigEditor, error) {
		return newFakeEditor(), nil
	}
}

type serializingEditor struct {
	active     atomic.Int32
	violations atomic.Int32
}

func (e *serializingEditor) SetValue(_ []string, _, _ string) error {
	if e.active.Add(1) > 1 {
		e.violations.Add(1)
	}
	time.Sleep(10 * time.Millisecond)
	e.active.Add(-1)
	return nil
}

func (e *serializingEditor) EnableDeltaTracking()          {}
func (e *serializingEditor) DeleteByPath(_ []string) error { return nil }
func (e *serializingEditor) Diff() string                  { return "" }
func (e *serializingEditor) CommitDelta(sourceaccess.CommitOrigin, func(string, string) error) ([]string, error) {
	return nil, nil
}
func (e *serializingEditor) VerifyDelta(sourceaccess.CommitOrigin, func(string, string) error) (previous, candidate string, err error) {
	return "", "", nil
}

func (e *serializingEditor) StageDeltaCandidate(time.Time, sourceaccess.CommitOrigin, func(string, string) error) (string, string, []string, error) {
	return "", "20260524-100000.000", nil, nil
}
func (e *serializingEditor) ClearCandidate() error             { return nil }
func (e *serializingEditor) MarkCommittedContent(string) error { return nil }
func (e *serializingEditor) Discard() error                    { return nil }
func (e *serializingEditor) OriginalContent() string           { return "" }
func (e *serializingEditor) WorkingContent() string            { return "" }

// VALIDATES: AC-5 -- ConfigEnter + Set + Commit lifecycle.
// PREVENTS: config session lifecycle broken.
func TestEngineConfigSession(t *testing.T) {
	mgr := NewConfigSessionManager(fakeEditorFactory())

	// Enter session.
	id, err := mgr.Enter("admin")
	require.NoError(t, err)
	assert.NotEmpty(t, id)

	// Set a value.
	err = mgr.Set(&ConfigSetRequest{Username: "admin", SessionID: id, Path: []string{"bgp", "router-id"}, Value: "10.0.0.1"})
	require.NoError(t, err)

	// Diff shows changes.
	diff, err := mgr.Diff(&ConfigDiffRequest{Username: "admin", SessionID: id})
	require.NoError(t, err)
	assert.NotEmpty(t, diff)

	// Commit applies changes.
	err = mgr.Commit(&ConfigCommitRequest{Username: "admin", SessionID: id})
	require.NoError(t, err)

	// Session is gone after commit.
	_, err = mgr.Diff(&ConfigDiffRequest{Username: "admin", SessionID: id})
	assert.Error(t, err)
}

// TestConfigSessionCommitHook verifies API commits apply the saved config to
// runtime before reporting success.
//
// VALIDATES: Commit calls the configured runtime apply hook after saving.
// PREVENTS: REST/gRPC config commit returning success for file-only writes.
func TestConfigSessionCommitHook(t *testing.T) {
	editor := newFakeEditor()
	mgr := NewConfigSessionManager(func() (ConfigEditor, error) { return editor, nil })
	called := false
	mgr.SetCommitHook(func() error {
		called = true
		return nil
	})

	id, err := mgr.Enter("admin")
	require.NoError(t, err)
	require.NoError(t, mgr.Set(&ConfigSetRequest{Username: "admin", SessionID: id, Path: []string{"bgp", "router-id"}, Value: "10.0.0.1"}))

	require.NoError(t, mgr.Commit(&ConfigCommitRequest{Username: "admin", SessionID: id}))
	assert.True(t, called, "commit hook should be called")
	assert.False(t, editor.saved, "transactional API commit should stage candidate instead of saving active")
	assert.Equal(t, "# config\n", editor.stagedContent)
	assert.Equal(t, "# config\n", editor.committedContent)

	_, err = mgr.Diff(&ConfigDiffRequest{Username: "admin", SessionID: id})
	assert.Error(t, err, "session should be removed after successful hook")
}

// TestConfigSessionCommitHookFailureKeepsSession verifies runtime apply errors
// are visible to the client and leave the session available for retry.
//
// VALIDATES: Commit returns hook errors and does not delete the session.
// PREVENTS: Failed runtime apply being hidden behind a successful commit response.
func TestConfigSessionCommitHookFailureKeepsSession(t *testing.T) {
	mgr := NewConfigSessionManager(fakeEditorFactory())
	mgr.SetCommitHook(func() error { return fmt.Errorf("reload failed") })

	id, err := mgr.Enter("admin")
	require.NoError(t, err)
	require.NoError(t, mgr.Set(&ConfigSetRequest{Username: "admin", SessionID: id, Path: []string{"bgp", "router-id"}, Value: "10.0.0.1"}))

	err = mgr.Commit(&ConfigCommitRequest{Username: "admin", SessionID: id})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "runtime reload failed")
	assert.Contains(t, err.Error(), "reload failed")

	_, err = mgr.Diff(&ConfigDiffRequest{Username: "admin", SessionID: id})
	assert.NoError(t, err, "session should remain after failed hook")
}

// TestConfigSessionCommitHookFailureDoesNotRestore verifies runtime reload
// failure leaves active content untouched because only a candidate was staged.
//
// VALIDATES: AC-6 stages a candidate, returns hook errors, and keeps the session open.
// PREVENTS: config file diverging from running state after reload rejects.
func TestConfigSessionCommitHookFailureDoesNotRestore(t *testing.T) {
	editor := newFakeEditor()
	mgr := NewConfigSessionManager(func() (ConfigEditor, error) { return editor, nil })
	calls := 0
	mgr.SetCommitHook(func() error {
		calls++
		return fmt.Errorf("candidate rejected")
	})

	id, err := mgr.Enter("admin")
	require.NoError(t, err)
	require.NoError(t, mgr.Set(&ConfigSetRequest{Username: "admin", SessionID: id, Path: []string{"bgp", "router-id"}, Value: "10.0.0.1"}))

	err = mgr.Commit(&ConfigCommitRequest{Username: "admin", SessionID: id})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "runtime reload failed")
	assert.Contains(t, err.Error(), "candidate rejected")
	assert.Equal(t, 1, calls, "reload called once")
	assert.False(t, editor.saved, "active config should not be saved before runtime commit")
	assert.True(t, editor.candidateCleared, "failed reload should clear staged candidate")
	assert.Empty(t, editor.committedContent, "failed reload must not mark content committed")
	assert.Equal(t, "# config\n", editor.stagedContent)
	assert.Equal(t, "# original\n", editor.OriginalContent())
	assert.Equal(t, "# config\n", editor.WorkingContent(), "candidate should remain available for retry")

	_, err = mgr.Diff(&ConfigDiffRequest{Username: "admin", SessionID: id})
	assert.NoError(t, err, "session should remain after failed hook")
}

// TestConfigSessionValidationHookFailurePreventsSave verifies candidate
// validation runs before writing config to storage.
//
// VALIDATES: API session commit rejects validation errors before Save.
// PREVENTS: plugin verify failures being reported only after file mutation.
func TestConfigSessionValidationHookFailurePreventsSave(t *testing.T) {
	editor := newFakeEditor()
	mgr := NewConfigSessionManager(func() (ConfigEditor, error) { return editor, nil })
	mgr.SetValidationHook(func(previous, content string) error {
		assert.Equal(t, "# original\n", previous)
		assert.Equal(t, "# config\n", content)
		return fmt.Errorf("plugin rejected config")
	})

	id, err := mgr.Enter("admin")
	require.NoError(t, err)
	require.NoError(t, mgr.Set(&ConfigSetRequest{Username: "admin", SessionID: id, Path: []string{"bgp", "router-id"}, Value: "10.0.0.1"}))

	err = mgr.Commit(&ConfigCommitRequest{Username: "admin", SessionID: id})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "commit validation")
	assert.Contains(t, err.Error(), "plugin rejected config")
	assert.False(t, editor.saved, "validation failure must prevent Save")

	_, err = mgr.Diff(&ConfigDiffRequest{Username: "admin", SessionID: id})
	assert.NoError(t, err, "session should remain after validation failure")
}

// VALIDATES: AC-5 -- ConfigDiscard throws away changes.
// PREVENTS: discard leaving stale session state.
func TestEngineConfigDiscard(t *testing.T) {
	mgr := NewConfigSessionManager(fakeEditorFactory())

	id, err := mgr.Enter("admin")
	require.NoError(t, err)

	err = mgr.Set(&ConfigSetRequest{Username: "admin", SessionID: id, Path: []string{"bgp", "router-id"}, Value: "10.0.0.1"})
	require.NoError(t, err)

	err = mgr.Discard(&ConfigDiscardRequest{Username: "admin", SessionID: id})
	require.NoError(t, err)

	// Session is gone after discard.
	_, err = mgr.Diff(&ConfigDiffRequest{Username: "admin", SessionID: id})
	assert.Error(t, err)
}

// VALIDATES: unknown session ID returns error.
// PREVENTS: operations on nonexistent sessions.
func TestConfigSessionNotFound(t *testing.T) {
	mgr := NewConfigSessionManager(fakeEditorFactory())

	err := mgr.Set(&ConfigSetRequest{Username: "admin", SessionID: "nonexistent", Path: []string{"bgp", "router-id"}, Value: "10.0.0.1"})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "not found")
}

// VALIDATES: multiple concurrent sessions are independent.
// PREVENTS: session cross-contamination.
func TestConfigSessionIndependence(t *testing.T) {
	mgr := NewConfigSessionManager(fakeEditorFactory())

	id1, err := mgr.Enter("alice")
	require.NoError(t, err)

	id2, err := mgr.Enter("bob")
	require.NoError(t, err)

	assert.NotEqual(t, id1, id2)

	// Set different values in each (using correct owner).
	require.NoError(t, mgr.Set(&ConfigSetRequest{Username: "alice", SessionID: id1, Path: []string{"bgp", "router-id"}, Value: "1.1.1.1"}))
	require.NoError(t, mgr.Set(&ConfigSetRequest{Username: "bob", SessionID: id2, Path: []string{"bgp", "router-id"}, Value: "2.2.2.2"}))

	// Commit one, other still exists.
	require.NoError(t, mgr.Commit(&ConfigCommitRequest{Username: "alice", SessionID: id1}))

	diff, err := mgr.Diff(&ConfigDiffRequest{Username: "bob", SessionID: id2})
	require.NoError(t, err)
	assert.NotEmpty(t, diff)
}

// TestConfigSessionSerializesConcurrentOperations verifies concurrent REST/gRPC
// requests for the same session do not enter the editor at the same time.
//
// VALIDATES: one session serializes editor mutations.
// PREVENTS: concurrent API requests racing inside a non-thread-safe editor.
func TestConfigSessionSerializesConcurrentOperations(t *testing.T) {
	editor := &serializingEditor{}
	mgr := NewConfigSessionManager(func() (ConfigEditor, error) { return editor, nil })
	id, err := mgr.Enter("admin")
	require.NoError(t, err)

	const workers = 16
	start := make(chan struct{})
	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	for i := range workers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			errCh <- mgr.Set(&ConfigSetRequest{Username: "admin", SessionID: id, Path: []string{"bgp", "router-id"}, Value: fmt.Sprintf("10.0.0.%d", i)})
		}(i)
	}
	close(start)
	wg.Wait()
	close(errCh)

	for err := range errCh {
		require.NoError(t, err)
	}
	assert.Equal(t, int32(0), editor.violations.Load(), "editor operations overlapped")
}

// VALIDATES: session owned by one user cannot be accessed by another.
// PREVENTS: session hijacking.
func TestConfigSessionOwnership(t *testing.T) {
	mgr := NewConfigSessionManager(fakeEditorFactory())

	id, err := mgr.Enter("alice")
	require.NoError(t, err)

	// Bob tries to hijack alice's session.
	err = mgr.Set(&ConfigSetRequest{Username: "bob", SessionID: id, Path: []string{"bgp", "router-id"}, Value: "9.9.9.9"})
	assert.ErrorIs(t, err, ErrSessionForbidden)

	_, err = mgr.Diff(&ConfigDiffRequest{Username: "bob", SessionID: id})
	assert.ErrorIs(t, err, ErrSessionForbidden)

	err = mgr.Commit(&ConfigCommitRequest{Username: "bob", SessionID: id})
	assert.ErrorIs(t, err, ErrSessionForbidden)

	err = mgr.Discard(&ConfigDiscardRequest{Username: "bob", SessionID: id})
	assert.ErrorIs(t, err, ErrSessionForbidden)

	// Alice can still use her session.
	require.NoError(t, mgr.Set(&ConfigSetRequest{Username: "alice", SessionID: id, Path: []string{"bgp", "router-id"}, Value: "1.1.1.1"}))
}

// VALIDATES: path too short returns error.
// PREVENTS: index out of bounds on short paths.
func TestConfigSessionSetShortPath(t *testing.T) {
	mgr := NewConfigSessionManager(fakeEditorFactory())

	id, err := mgr.Enter("admin")
	require.NoError(t, err)

	err = mgr.Set(&ConfigSetRequest{Username: "admin", SessionID: id, Path: []string{"single"}, Value: "value"})
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "path too short")
}

// VALIDATES: factory error propagated from Enter.
// PREVENTS: silent failure on editor creation.
func TestConfigSessionFactoryError(t *testing.T) {
	failFactory := func() (ConfigEditor, error) {
		return nil, fmt.Errorf("cannot open config")
	}
	mgr := NewConfigSessionManager(failFactory)

	_, err := mgr.Enter("admin")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "cannot open config")
}

// VALIDATES: CleanExpired removes stale sessions.
// PREVENTS: session leak on transport disconnect.
func TestConfigSessionCleanExpired(t *testing.T) {
	mgr := NewConfigSessionManager(fakeEditorFactory())
	mgr.timeout = 0 // Expire immediately.

	id, err := mgr.Enter("admin")
	require.NoError(t, err)
	require.NoError(t, mgr.Set(&ConfigSetRequest{Username: "admin", SessionID: id, Path: []string{"bgp", "router-id"}, Value: "10.0.0.1"}))

	cleaned := mgr.CleanExpired()
	assert.Equal(t, 1, cleaned)

	// Session is gone.
	_, err = mgr.Diff(&ConfigDiffRequest{Username: "admin", SessionID: id})
	assert.Error(t, err)
}
