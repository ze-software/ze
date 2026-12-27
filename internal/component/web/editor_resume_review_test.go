// Design: docs/architecture/web-interface.md -- Per-User Editor: review and count open the editor they read.
// Related: editor.go -- EditorManager.Diff, GetOrCreate
// Related: handler_config_commit.go -- HandleConfigChanges

package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
)

// resumeReviewValue is the pending router-id the resume review tests stage.
const resumeReviewValue = "192.0.2.77"

// stageResumeReview gives alice one pending browser change, then drops her
// cached editor, as a daemon restart or an idle eviction does: the durable
// change file survives and no editor is open.
func stageResumeReview(t *testing.T) *EditorManager {
	t.Helper()
	mgr := newTestEditorManager(t)
	require.NoError(t, mgr.SetValue("alice", []string{"bgp"}, "router-id", resumeReviewValue))
	require.True(t, mgr.store.Exists(cli.ChangePath(mgr.configPath, "alice")), "the pending change is stored")
	mgr.mu.Lock()
	delete(mgr.sessions, "alice")
	mgr.mu.Unlock()
	return mgr
}

// configChangesFor answers GET /config/changes for alice.
func configChangesFor(t *testing.T, mgr *EditorManager) *httptest.ResponseRecorder {
	t.Helper()
	renderer, err := newHubRenderer()
	require.NoError(t, err)
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/config/changes", http.NoBody)
	request = request.WithContext(context.WithValue(request.Context(), ctxKeyUsername, "alice"))
	response := httptest.NewRecorder()
	HandleConfigChanges(mgr, renderer, nil).ServeHTTP(response, request)
	return response
}

// TestDiffResumesPendingChangesWithoutAnOpenEditor verifies the review reads
// the account's stored intent when no editor is cached.
//
// VALIDATES: after a restart or an eviction, the review lists the pending
// change the next commit applies.
// PREVENTS: "Review changes (0)" over stored changes: Diff answered an empty
// review for an account with no cached editor, while commit opened the editor,
// resumed the stored changes and applied what the review had not shown.
func TestDiffResumesPendingChangesWithoutAnOpenEditor(t *testing.T) {
	mgr := stageResumeReview(t)

	diff, err := mgr.Diff("alice")
	require.NoError(t, err)
	assert.Contains(t, diff, "bgp router-id "+resumeReviewValue)
	assert.Equal(t, 1, mgr.ChangeCount("alice"), "the review modal's count follows the review")
}

// TestConfigChangesCountsPendingChangesWithoutAnOpenEditor verifies the commit
// bar route counts the account's stored intent when no editor is cached.
//
// VALIDATES: GET /config/changes, which every page load fetches, shows the
// resumed pending count.
// PREVENTS: an empty, hidden commit bar on a page held open across a restart,
// whose account still holds pending changes.
func TestConfigChangesCountsPendingChangesWithoutAnOpenEditor(t *testing.T) {
	mgr := stageResumeReview(t)

	response := configChangesFor(t, mgr)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), ">1 pending change<")
}

// TestReviewAndCountRefuseAnUnreadableChangeFile verifies neither reader
// answers "nothing pending" for stored intent it cannot read.
//
// VALIDATES: with no cached editor and an unreadable change file, the review
// and the commit bar route refuse and name the recovery form.
// PREVENTS: an unreadable change file read as an empty review or a zero count.
func TestReviewAndCountRefuseAnUnreadableChangeFile(t *testing.T) {
	mgr := newTestEditorManager(t)
	path := cli.ChangePath(mgr.configPath, "alice")
	require.NoError(t, mgr.store.WriteFile(path, []byte(corruptRecoveryContent), 0o600))

	diff, err := mgr.Diff("alice")
	require.Error(t, err)
	assert.Empty(t, diff)
	assert.Contains(t, err.Error(), "/config/recover")

	response := configChangesFor(t, mgr)
	require.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), "/config/recover")
	assert.NotContains(t, response.Body.String(), "commit-review-btn")
}
