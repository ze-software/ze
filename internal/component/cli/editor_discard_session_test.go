package cli

import (
	"errors"
	"io/fs"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/storage"
)

// discardSessionEditor opens an editor over store as user at origin, the way each
// SSH or web session gets its own editor over the shared config.
func discardSessionEditor(t *testing.T, store storage.Storage, configPath, user, origin string) (*Editor, *EditSession) {
	t.Helper()
	ed, err := NewEditorWithStorage(store, configPath)
	require.NoError(t, err)
	t.Cleanup(func() { ed.Close() }) //nolint:errcheck,gosec // test cleanup
	session := NewEditSession(user, origin)
	ed.SetSession(session)
	return ed, session
}

// TestDiscardOtherSessionKeepsSameAccountSessions proves discard session drops the target
// session's changes only, even when another session of the same account
// shares its change file.
//
// VALIDATES: discard session filters the account's change file by session, as
// session discard does (docs/guide/config-editor.md, "Session discard").
// PREVENTS: discarding one session deleting the whole `<cfg>.change.<user>`
// file, which destroys every pending edit of every session of that user.
func TestDiscardOtherSessionKeepsSameAccountSessions(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	store := newTestTreeStore(t, configPath)

	target, targetSession := discardSessionEditor(t, store, configPath, "alice", "ssh")
	require.NoError(t, target.SetValue([]string{"bgp"}, "router-id", "10.0.0.1"))
	sibling, siblingSession := discardSessionEditor(t, store, configPath, "alice", "local")
	require.NoError(t, sibling.SetValue([]string{"bgp", "session", "asn"}, "local", "65001"))
	require.NotEqual(t, targetSession.ID, siblingSession.ID)

	admin, _ := discardSessionEditor(t, store, configPath, "thomas", "ssh")
	require.NoError(t, admin.DiscardOtherSession(targetSession.ID))

	changeData, err := store.ReadFile(ChangePath(configPath, "alice"))
	require.NoError(t, err, "the account's change file survives: another of its sessions still edits")
	assert.NotContains(t, string(changeData), "10.0.0.1", "the discarded session's change is gone")
	assert.Contains(t, string(changeData), "65001", "the account's other session keeps its change")
	assert.Empty(t, admin.PendingChanges(targetSession.ID))
	assert.NotEmpty(t, admin.PendingChanges(siblingSession.ID))
	assert.NotContains(t, admin.ActiveSessions(), targetSession.ID, "show sessions no longer lists the discarded session")
	assert.Contains(t, admin.ActiveSessions(), siblingSession.ID)
}

// TestDiscardOtherSessionRefusesUnknownSession proves an id no session holds is refused
// with the command that lists the sessions, and changes nothing.
//
// VALIDATES: discard session of an unknown, mistyped or malformed id answers an
// operator error whose fix is `show sessions`, and leaves every change file as it was.
// PREVENTS: a mistyped id reading as a discard session that happened, and a
// mistyped id of a real account deleting that account's change file.
func TestDiscardOtherSessionRefusesUnknownSession(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	store := newTestTreeStore(t, configPath)

	alice, aliceSession := discardSessionEditor(t, store, configPath, "alice", "ssh")
	require.NoError(t, alice.SetValue([]string{"bgp"}, "router-id", "10.0.0.1"))
	changePath := ChangePath(configPath, "alice")
	before, err := store.ReadFile(changePath)
	require.NoError(t, err)

	admin, _ := discardSessionEditor(t, store, configPath, "thomas", "ssh")
	for _, id := range []string{
		"bob@ssh%2026-01-01T00:00:00Z",   // an account with no pending change
		"alice@ssh%1999-01-01T00:00:00Z", // alice's account, a session she does not hold
		"alice",                          // not a session id at all
	} {
		err := admin.DiscardOtherSession(id)
		require.Error(t, err, id)
		assert.Contains(t, err.Error(), "no editing session "+id+" holds pending changes", id)
		assert.Contains(t, err.Error(), "fix: show sessions", id)
		after, readErr := store.ReadFile(changePath)
		require.NoError(t, readErr, "alice's change file is untouched by %s", id)
		assert.Equal(t, string(before), string(after), id)
	}
	assert.NotEmpty(t, admin.PendingChanges(aliceSession.ID), "alice's session still holds its change")
}

// TestDiscardOtherSessionRefusesOwnSession proves the editor refuses its own session id
// and keeps its changes, so every surface (SSH, web) gets the refusal.
//
// VALIDATES: discard session of the caller's own session answers an operator error
// naming `discard all`, and the session's change stays pending.
// PREVENTS: the caller's own change file being deleted by a discard session.
func TestDiscardOtherSessionRefusesOwnSession(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	store := newTestTreeStore(t, configPath)

	ed, session := discardSessionEditor(t, store, configPath, "thomas", "ssh")
	require.NoError(t, ed.SetValue([]string{"bgp"}, "router-id", "10.0.0.1"))

	err := ed.DiscardOtherSession(session.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cannot discard own session")
	assert.Contains(t, err.Error(), "fix: discard all")
	changeData, readErr := store.ReadFile(ChangePath(configPath, "thomas"))
	require.NoError(t, readErr, "the caller's change file survives")
	assert.Contains(t, string(changeData), "10.0.0.1")
	assert.NotEmpty(t, ed.PendingChanges(session.ID))
}

// TestDiscardOtherSessionDropsSavedChanges proves discard session drops a session's saved
// draft ownership too, as that session's own `discard all` does.
//
// VALIDATES: a session that ran `save` holds its changes in the draft, and
// discard session removes them there, so the draft no longer applies them.
// PREVENTS: a discarded session's saved changes staying in the draft and
// reaching the next commit.
func TestDiscardOtherSessionDropsSavedChanges(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	store := newTestTreeStore(t, configPath)

	target, targetSession := discardSessionEditor(t, store, configPath, "alice", "ssh")
	require.NoError(t, target.SetValue([]string{"bgp"}, "router-id", "10.0.0.1"))
	require.NoError(t, target.SaveDraft())
	draft, err := store.ReadFile(DraftPath(configPath))
	require.NoError(t, err, "save wrote the draft")
	require.Contains(t, string(draft), "10.0.0.1")

	admin, _ := discardSessionEditor(t, store, configPath, "thomas", "ssh")
	require.NoError(t, admin.DiscardOtherSession(targetSession.ID))

	draft, err = store.ReadFile(DraftPath(configPath))
	if err == nil {
		assert.NotContains(t, string(draft), "10.0.0.1", "the draft no longer holds the saved change")
	} else {
		assert.ErrorIs(t, err, fs.ErrNotExist)
	}
	assert.Empty(t, admin.PendingChanges(targetSession.ID))
}

var errDiscardSessionWriteRefused = errors.New("injected change-file write refusal")

// discardSessionFaultStore refuses writes and removals of one path once armed,
// through the store and through its guards. Confined to one synchronous test.
type discardSessionFaultStore struct {
	storage.Storage
	path  string
	armed bool
}

func (s *discardSessionFaultStore) refuse(path string) bool {
	if !s.armed {
		return false
	}
	return path == s.path
}

func (s *discardSessionFaultStore) Remove(path string) error {
	if s.refuse(path) {
		return errDiscardSessionWriteRefused
	}
	return s.Storage.Remove(path)
}

func (s *discardSessionFaultStore) AcquireLock(path string) (storage.WriteGuard, error) {
	guard, err := s.Storage.AcquireLock(path)
	if err != nil {
		return nil, err
	}
	return discardSessionFaultGuard{WriteGuard: guard, owner: s}, nil
}

type discardSessionFaultGuard struct {
	storage.WriteGuard
	owner *discardSessionFaultStore
}

func (g discardSessionFaultGuard) WriteFile(path string, data []byte, mode fs.FileMode) error {
	if g.owner.refuse(path) {
		return errDiscardSessionWriteRefused
	}
	return g.WriteGuard.WriteFile(path, data, mode)
}

func (g discardSessionFaultGuard) Remove(path string) error {
	if g.owner.refuse(path) {
		return errDiscardSessionWriteRefused
	}
	return g.WriteGuard.Remove(path)
}

// TestDiscardOtherSessionReturnsStoreFailure proves a change file the store cannot
// write fails the discard session instead of reading as done.
//
// VALIDATES: the store's error reaches the caller of DiscardOtherSession.
// PREVENTS: a discard session that changed nothing answering success.
func TestDiscardOtherSessionReturnsStoreFailure(t *testing.T) {
	configPath := writeTestConfig(t, validBGPConfig)
	changePath := ChangePath(configPath, "alice")
	store := &discardSessionFaultStore{Storage: newTestTreeStore(t, configPath), path: changePath}

	target, targetSession := discardSessionEditor(t, store, configPath, "alice", "ssh")
	require.NoError(t, target.SetValue([]string{"bgp"}, "router-id", "10.0.0.1"))
	admin, _ := discardSessionEditor(t, store, configPath, "thomas", "ssh")

	store.armed = true
	err := admin.DiscardOtherSession(targetSession.ID)
	require.Error(t, err)
	assert.ErrorIs(t, err, errDiscardSessionWriteRefused)
	store.armed = false
	assert.NotEmpty(t, admin.PendingChanges(targetSession.ID), "the session's change is still pending")
}
