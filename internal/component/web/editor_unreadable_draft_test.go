// Design: docs/architecture/web-interface.md -- Per-User Editor: a saved draft that nobody can read
// Related: editor.go -- EditorManager.GetOrCreate, resumeAgain
// Related: window_notices.go -- draftNotice

package web

import (
	"io/fs"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config/storage"
)

// writeCountingStore counts the writes and the removals under its guards.
type writeCountingStore struct {
	storage.Storage
	writes int
}

func (s *writeCountingStore) AcquireLock(path string) (storage.WriteGuard, error) {
	guard, err := s.Storage.AcquireLock(path)
	if err != nil {
		return nil, err
	}
	return &writeCountingGuard{WriteGuard: guard, store: s}, nil
}

type writeCountingGuard struct {
	storage.WriteGuard
	store *writeCountingStore
}

func (g *writeCountingGuard) WriteFile(path string, data []byte, mode fs.FileMode) error {
	g.store.writes++
	return g.WriteGuard.WriteFile(path, data, mode)
}

func (g *writeCountingGuard) Remove(path string) error {
	g.store.writes++
	return g.WriteGuard.Remove(path)
}

// TestWindowNoticesNameReplacedValue leaves two web sessions of alice that set
// the router id to two values, and opens the editor.
//
// VALIDATES: AC-17: the later value stays, and one notice names both values.
// PREVENTS: a value that the browser's own resume replaces without a word.
func TestWindowNoticesNameReplacedValue(t *testing.T) {
	mgr := newTestEditorManager(t)
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for hour, value := range []string{"192.0.2.10", "192.0.2.20"} {
		ed, err := cli.NewIsolatedEditorWithStorage(mgr.store, mgr.configPath)
		require.NoError(t, err)
		ed.SetSession(cli.NewEditSessionAt("alice", "web", start.Add(time.Duration(hour)*time.Hour)))
		require.NoError(t, ed.SetValue([]string{"bgp"}, "router-id", value))
		require.NoError(t, ed.Close())
	}
	broker := NewEventBroker(0)
	t.Cleanup(broker.Close)
	alice := broker.Subscribe("alice")
	require.NotNil(t, alice)
	notices := NewWindowNotices(mgr, broker)

	us, err := mgr.GetOrCreate("alice")
	require.NoError(t, err)
	assert.Contains(t, us.editor.WorkingContent(), "192.0.2.20")
	assert.NotContains(t, us.editor.WorkingContent(), "192.0.2.10")

	notices.push()
	events := drainEvents(alice)
	require.Len(t, events, 1)
	assert.Contains(t, events[0], "192.0.2.10")
	assert.Contains(t, events[0], "192.0.2.20")
	notices.push()
	assert.Empty(t, drainEvents(alice), "it is said once")
}

// TestEditorOverUnreadableDraft opens the editor of alice, who has one saved and
// one unsaved change, while nobody can read the saved draft. It edits, asks for
// a save and a commit, and then the draft is readable again.
//
// VALIDATES: AC-20: the editor opens on the committed configuration with what is
// not saved, and an edit is recorded. Each pass of the notices tells the user,
// with the command that clears the draft. A save and a commit are refused with
// the same command. Once the draft can be read, the saved change comes back
// beside the others, and nothing is said any more.
// PREVENTS: an error page in place of every page of the editor, an edit that is
// lost, and a write to the store at each request while nothing changes.
func TestEditorOverUnreadableDraft(t *testing.T) {
	const command = "fix: discard saved all"
	mgr := newTestEditorManager(t)
	draftPath, changePath := cli.DraftPath(mgr.configPath), cli.ChangePath(mgr.configPath, "alice")
	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "192.0.2.77"))
	require.NoError(t, mgr.SaveDraft("alice"))
	require.NoError(t, mgr.SetValue("alice", []string{"system"}, "host", "typed-before"))
	saved, err := mgr.store.ReadFile(draftPath)
	require.NoError(t, err)
	const unreadable = "set bgp router-id 192.0.2.99\n"
	require.NoError(t, mgr.store.WriteFile(draftPath, []byte(unreadable), 0o600))
	store := &writeCountingStore{Storage: mgr.store}
	mgr.mu.Lock()
	delete(mgr.sessions, "alice")
	mgr.store = store
	mgr.mu.Unlock()
	broker := NewEventBroker(0)
	t.Cleanup(broker.Close)
	alice := broker.Subscribe("alice")
	require.NotNil(t, alice)
	notices := NewWindowNotices(mgr, broker)

	us, err := mgr.GetOrCreate("alice")
	require.NoError(t, err)
	content := us.editor.WorkingContent()
	assert.Contains(t, content, "1.2.3.4", "the committed configuration")
	assert.Contains(t, content, "typed-before")
	assert.NotContains(t, content, "192.0.2.77")
	assert.NotContains(t, content, "192.0.2.99")
	assert.Zero(t, store.writes, "opening writes nothing")

	const typedOver = "65077"
	require.NoError(t, mgr.SetValue("alice", []string{"bgp", "session", "asn"}, "local", typedOver))
	pending, err := store.ReadFile(changePath)
	require.NoError(t, err)
	require.Contains(t, string(pending), typedOver)

	writes := store.writes
	require.NotZero(t, writes, "the edit is a write that is counted")
	for range 3 {
		again, err := mgr.GetOrCreate("alice")
		require.NoError(t, err)
		require.Same(t, us, again)
		notices.push()
		requireOneEvent(t, alice, command)
	}
	assert.Equal(t, writes, store.writes, "a request and a notice pass write nothing")
	assert.Contains(t, us.editor.WorkingContent(), "typed-before")
	assert.Contains(t, us.editor.WorkingContent(), typedOver)

	saveErr := mgr.SaveDraft("alice")
	require.ErrorContains(t, saveErr, command)
	require.ErrorContains(t, saveErr, draftPath+" cannot be read")
	_, err = mgr.CommitNow("alice")
	require.ErrorContains(t, err, command)
	require.ErrorContains(t, err, draftPath+" cannot be read")
	committed, err := mgr.committedConfig()
	require.NoError(t, err)
	assert.Equal(t, validWebConfig, string(committed))
	for path, want := range map[string]string{draftPath: unreadable, changePath: string(pending)} {
		got, err := store.ReadFile(path)
		require.NoError(t, err)
		assert.Equal(t, want, string(got), path)
	}

	require.NoError(t, store.WriteFile(draftPath, saved, 0o600))
	notices.push()
	assert.Empty(t, drainEvents(alice), "there is nothing to say any more")
	us, err = mgr.GetOrCreate("alice")
	require.NoError(t, err)
	for _, value := range []string{"192.0.2.77", "typed-before", typedOver} {
		assert.Contains(t, us.editor.WorkingContent(), value)
	}
	assert.Equal(t, 3, mgr.ChangeCount("alice"))
	require.NoError(t, mgr.SaveDraft("alice"), "a save works again")
}
