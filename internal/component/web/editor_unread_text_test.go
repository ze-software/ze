// Design: docs/architecture/web-interface.md -- Per-User Editor: a saved draft that nobody can read
// Related: editor.go -- resumeAgain
// Related: handler_config_recovery.go -- recoverCorruptChangeFile
// Related: editor_unreadable_draft_test.go -- the editor over such a draft

package web

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/audit"
)

const (
	unreadWebSecret = "synthetic-secret-c04e"
	unreadWebLine   = `set system authentication user carol plaintext-password "` + unreadWebSecret + "\n"
	unreadWebClear  = "discard saved all"
)

// lockCountingStore counts the locks taken. Every resume takes one, and reading
// a file does not.
type lockCountingStore struct {
	storage.Storage
	locks int
}

func (s *lockCountingStore) AcquireLock(path string) (storage.WriteGuard, error) {
	s.locks++
	return s.Storage.AcquireLock(path)
}

// unreadWebEditor saves a router id as alice, breaks the draft, and opens the
// editor of alice again over it. good is the draft before that.
func unreadWebEditor(t *testing.T) (mgr *EditorManager, store *lockCountingStore, alice *sseClient, notices *WindowNotices, good string) {
	t.Helper()
	mgr = newTestEditorManager(t)
	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", "192.0.2.77"))
	require.NoError(t, mgr.SaveDraft("alice"))
	saved, err := mgr.store.ReadFile(cli.DraftPath(mgr.configPath))
	require.NoError(t, err)
	good = string(saved)
	require.NoError(t, mgr.store.WriteFile(cli.DraftPath(mgr.configPath), []byte(good+unreadWebLine), 0o600))
	store = &lockCountingStore{Storage: mgr.store}
	mgr.mu.Lock()
	delete(mgr.sessions, "alice")
	mgr.store = store
	mgr.mu.Unlock()
	_, err = mgr.GetOrCreate("alice")
	require.NoError(t, err)

	broker := NewEventBroker(0)
	t.Cleanup(broker.Close)
	alice = broker.Subscribe("alice")
	require.NotNil(t, alice)
	return mgr, store, alice, NewWindowNotices(mgr, broker), good
}

// TestUnreadableDraftBannerShowsNoText looks at what the browser and the log
// say of a damaged draft, and then of a damaged change file beside a draft that
// was repaired.
//
// VALIDATES: the banner names the line and the command that clears the draft.
// Over the change file it names the recovery page, and not the draft command.
// Neither the banner nor the log holds anything of the damaged line.
// PREVENTS: a password in the notification bar.
func TestUnreadableDraftBannerShowsNoText(t *testing.T) {
	var logged bytes.Buffer
	logger := serverLogger
	serverLogger = slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug}))
	t.Cleanup(func() { serverLogger = logger })
	mgr, store, alice, notices, good := unreadWebEditor(t)

	notices.push()
	events := drainEvents(alice)
	require.Len(t, events, 1)
	assert.Contains(t, events[0], "fix: "+unreadWebClear)
	assert.Contains(t, events[0], cli.DraftPath(mgr.configPath)+" cannot be read")
	assert.Contains(t, events[0], "line ")
	assert.NotContains(t, events[0], unreadWebSecret)

	require.NoError(t, store.WriteFile(cli.ChangePath(mgr.configPath, "alice"), []byte(unreadWebLine), 0o600))
	require.NoError(t, store.WriteFile(cli.DraftPath(mgr.configPath), []byte(good), 0o600))
	notices.push()
	events = drainEvents(alice)
	require.Len(t, events, 1)
	assert.Contains(t, events[0], configRecoveryPath)
	assert.NotContains(t, events[0], unreadWebClear)
	assert.NotContains(t, events[0], unreadWebSecret)
	assert.NotContains(t, logged.String(), unreadWebSecret)
}

// TestUnreadableDraftIsParsedOnce asks for pages and passes of the notices over
// one damaged draft, then replaces it by another damaged one, and then by the
// one that was saved.
//
// VALIDATES: no resume runs while the draft is the same text. Each other text is
// tried once at the next pass, however soon it came, and the good one is taken.
// PREVENTS: a parse of the whole configuration at each request of each user.
func TestUnreadableDraftIsParsedOnce(t *testing.T) {
	mgr, store, alice, notices, good := unreadWebEditor(t)
	look := func() {
		for range 3 {
			_, err := mgr.GetOrCreate("alice")
			require.NoError(t, err)
			notices.push()
			requireOneEvent(t, alice, unreadWebClear)
		}
	}
	opened := store.locks
	look()
	assert.Equal(t, opened, store.locks, "the same text")

	require.NoError(t, store.WriteFile(cli.DraftPath(mgr.configPath), []byte("# ze-draft\n"+unreadWebLine), 0o600))
	replaced := store.locks
	look()
	assert.Equal(t, replaced+1, store.locks, "another text is tried once")

	require.NoError(t, store.WriteFile(cli.DraftPath(mgr.configPath), []byte(good), 0o600))
	notices.push()
	assert.Empty(t, drainEvents(alice))
	us, err := mgr.GetOrCreate("alice")
	require.NoError(t, err)
	assert.Contains(t, us.editor.WorkingContent(), "192.0.2.77")
}

// TestRecoveryOverUnreadableDraft damages the change file of alice too, and
// discards it on the recovery page.
//
// VALIDATES: the recovery answers success, leaves the draft as it is and is
// audited once. The editor stays open over the committed configuration, records
// an edit, and says why it lacks the draft.
// PREVENTS: a page that says the editor could not be reopened, when a request
// after it opens the same editor.
func TestRecoveryOverUnreadableDraft(t *testing.T) {
	mgr, store, alice, notices, good := unreadWebEditor(t)
	us, err := mgr.GetOrCreate("alice")
	require.NoError(t, err)
	changePath := cli.ChangePath(mgr.configPath, "alice")
	require.NoError(t, store.WriteFile(changePath, []byte(unreadWebLine), 0o600))
	damaged, err := cli.InspectCorruptChangeFile(store, mgr.configPath, mgr.schema, "alice")
	require.NoError(t, err)

	renderer, err := newHubRenderer()
	require.NoError(t, err)
	recorder, err := audit.NewMemory(100)
	require.NoError(t, err)
	request := authedRequest(t, http.MethodPost, "/config/recover", url.Values{
		"confirm": {"discard"}, "fingerprint": {damaged.Fingerprint()},
	})
	request = request.WithContext(withUsername(request.Context(), "alice"))
	response := httptest.NewRecorder()
	HandleConfigRecovery(mgr, renderer, fakeAuthorizer{allowEdit: true}, recorder)(response, request)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	assert.False(t, store.Exists(changePath))
	draft, err := store.ReadFile(cli.DraftPath(mgr.configPath))
	require.NoError(t, err)
	assert.Equal(t, good+unreadWebLine, string(draft))
	assert.Len(t, recorder.Query(audit.Filter{Action: audit.ActionConfigDiscard}), 1)
	again, err := mgr.GetOrCreate("alice")
	require.NoError(t, err)
	assert.Same(t, us, again)
	assert.Contains(t, us.editor.WorkingContent(), "1.2.3.4")
	require.NoError(t, mgr.SetValue("alice", []string{"system"}, "host", "typed-after"))
	notices.push()
	requireOneEvent(t, alice, unreadWebClear)
}
