// Design: docs/architecture/web-interface.md -- recovery keeps what the account saved.
// Related: handler_config_recovery.go -- the form, the outcomes and their audit records
package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/core/audit"
)

const savedRecoveryRename = "rename bgp group one to two"

// savedRecoveryManager answers a manager in which testuser saved a group and its
// rename, typed a router id without a save, and has a change file that nobody can
// read.
func savedRecoveryManager(t *testing.T) (mgr *EditorManager, damaged string) {
	t.Helper()
	mgr = newTestEditorManager(t)
	require.NoError(t, mgr.SetValue("testuser", []string{"bgp", "group", "one"}, "description", "kept-by-save"))
	require.NoError(t, mgr.SaveDraft("testuser"))
	_, err := mgr.ConfigCommand("testuser", contract.ConfigCommandRequest{Line: savedRecoveryRename})
	require.NoError(t, err)
	require.NoError(t, mgr.SaveDraft("testuser"))
	require.NoError(t, mgr.SetValue("testuser", []string{"bgp"}, "router-id", "192.0.2.99"))
	path := cli.ChangePath(mgr.configPath, "testuser")
	before, err := mgr.store.ReadFile(path)
	require.NoError(t, err)
	require.Contains(t, string(before), savedRecoveryRename)
	damaged = string(before) + corruptRecoveryContent + "\n"
	require.NoError(t, mgr.store.WriteFile(path, []byte(damaged), 0o600))
	return mgr, damaged
}

// savedRecoveryPost confirms the recovery of damaged, and answers what the
// browser and the audit log got. promised says that the form promised to keep the
// saved changes, which the browser then posts back.
func savedRecoveryPost(t *testing.T, mgr *EditorManager, damaged string, promised bool) (*httptest.ResponseRecorder, string) {
	t.Helper()
	renderer, err := newHubRenderer()
	require.NoError(t, err)
	recorder, err := audit.NewMemory(100)
	require.NoError(t, err)
	form := url.Values{"confirm": {"discard"}, "fingerprint": {recoveryFingerprint(damaged)}}
	if promised {
		form.Set("draft", "readable")
	}
	response := httptest.NewRecorder()
	HandleConfigRecovery(mgr, renderer, fakeAuthorizer{allowEdit: true}, recorder)(response,
		authedRequest(t, http.MethodPost, "/config/recover", form))
	rows := recorder.Query(audit.Filter{Action: audit.ActionConfigDiscard})
	require.Len(t, rows, 1)
	assert.Equal(t, audit.OutcomeSuccess, rows[0].Outcome)
	assert.NotContains(t, rows[0].Detail, "private-unparseable-secret")
	return response, rows[0].Detail
}

// TestConfigRecoveryKeepsSavedRename recovers a change file whose account saved a
// rename.
//
// VALIDATES: AC-19: the rename is in the change file and in the open editor after
// the recovery, the unsaved value is in neither, and the audit record says that
// the file was written again.
// PREVENTS: a saved rename that the recovery drops, and a record of a removal
// that did not happen.
func TestConfigRecoveryKeepsSavedRename(t *testing.T) {
	mgr, damaged := savedRecoveryManager(t)
	us, err := mgr.GetOrCreate("testuser")
	require.NoError(t, err)
	response, detail := savedRecoveryPost(t, mgr, damaged, true)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	assert.Contains(t, detail, "wrote the file again from the saved draft")

	stored, err := mgr.store.ReadFile(cli.ChangePath(mgr.configPath, "testuser"))
	require.NoError(t, err)
	assert.Contains(t, string(stored), savedRecoveryRename)
	assert.NotContains(t, string(stored), "192.0.2.99")
	assert.Contains(t, us.editor.WorkingContent(), "kept-by-save")
	assert.NotContains(t, us.editor.WorkingContent(), "192.0.2.99")
	require.NoError(t, mgr.SetValue("testuser", []string{"bgp"}, "router-id", "192.0.2.100"))
}

// VALIDATES: an editor that cannot be opened after the file was written again
// says that the saved changes were kept.
// PREVENTS: a refusal that calls a rewritten file discarded.
func TestConfigRecoveryRewrittenThenRefreshFails(t *testing.T) {
	mgr, damaged := savedRecoveryManager(t)
	require.NoError(t, mgr.store.WriteFile(mgr.configPath, []byte("bgp {\n"), 0o600))
	response, detail := savedRecoveryPost(t, mgr, damaged, true)
	require.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	assert.Contains(t, detail, "wrote the file again from the saved draft")
	assert.Contains(t, response.Body.String(), "was written again from your saved changes")
	assert.Contains(t, response.Body.String(), "could not be reopened")
	assert.NotContains(t, response.Body.String(), "file was discarded")
}

// TestConfigRecoveryOverUnreadableDraftSaysSo reads the form and the audit record
// with a saved draft that can be read, and with one that cannot.
//
// VALIDATES: the form promises the saved changes only when Ze can read them, and
// the record of a removal over an unreadable draft says that they went too.
// PREVENTS: a page or a record that says saved changes were kept when nobody
// could read them.
func TestConfigRecoveryOverUnreadableDraftSaysSo(t *testing.T) {
	const kept, lost = "Saved draft changes are kept", "The saved draft file cannot be read either"
	mgr, damaged := savedRecoveryManager(t)
	form := func() string {
		response := httptest.NewRecorder()
		recoveryHandlerForTest(t, mgr)(response, authedRequest(t, http.MethodGet, "/config/recover", nil))
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		return response.Body.String()
	}
	readable := form()
	assert.Contains(t, readable, kept)
	assert.NotContains(t, readable, lost)

	draftPath := cli.DraftPath(mgr.configPath)
	draft, err := mgr.store.ReadFile(draftPath)
	require.NoError(t, err)
	unreadable := string(draft) + corruptRecoveryContent + "\n"
	require.NoError(t, mgr.store.WriteFile(draftPath, []byte(unreadable), 0o600))
	page := form()
	assert.Contains(t, page, lost)
	assert.NotContains(t, page, kept)
	assert.NotContains(t, page, `name="draft"`)
	assert.Contains(t, page, "This action discards the entire file: browser, SSH and console changes of this account, and the renames, copies and deletes that were saved with Save draft.")
	assert.Contains(t, page, "Saved draft changes stay in the saved draft file, which is kept as it is.")
	assert.Contains(t, page, "Running configuration and other accounts' change files are kept.")
	assert.Contains(t, page, "I understand that all changes in this unreadable file will be lost, saved renames, copies and deletes included.")
	assert.NotContains(t, page, "I understand that the unsaved changes of this account will be lost")
	assert.NotContains(t, page, "private-unparseable-secret")

	response, detail := savedRecoveryPost(t, mgr, damaged, false)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	assert.Contains(t, detail, "the saved draft file is unreadable too")
	assert.False(t, mgr.store.Exists(cli.ChangePath(mgr.configPath, "testuser")))
	after, err := mgr.store.ReadFile(draftPath)
	require.NoError(t, err)
	assert.Equal(t, unreadable, string(after))
}

// TestConfigRecoveryRefusesAPromiseItCannotKeep opens the form, damages the saved
// draft, and then confirms.
//
// VALIDATES: the confirmation of a form that said "saved draft changes are kept"
// is refused once nobody can read the draft, both files stay as they are, and
// nothing is audited as done.
// PREVENTS: saved renames that go with the damaged file right after the page
// promised to keep them.
func TestConfigRecoveryRefusesAPromiseItCannotKeep(t *testing.T) {
	mgr, damaged := savedRecoveryManager(t)
	opened := httptest.NewRecorder()
	recoveryHandlerForTest(t, mgr)(opened, authedRequest(t, http.MethodGet, "/config/recover", nil))
	require.Contains(t, opened.Body.String(), `name="draft" value="readable"`)
	draftPath := cli.DraftPath(mgr.configPath)
	require.NoError(t, mgr.store.WriteFile(draftPath, []byte(corruptRecoveryContent), 0o600))

	renderer, err := newHubRenderer()
	require.NoError(t, err)
	recorder, err := audit.NewMemory(100)
	require.NoError(t, err)
	response := httptest.NewRecorder()
	HandleConfigRecovery(mgr, renderer, fakeAuthorizer{allowEdit: true}, recorder)(response,
		authedRequest(t, http.MethodPost, "/config/recover", url.Values{
			"confirm": {"discard"}, "fingerprint": {recoveryFingerprint(damaged)}, "draft": {"readable"},
		}))
	assert.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), "became unreadable after you opened recovery")
	assert.NotContains(t, response.Body.String(), "private-unparseable-secret")
	assert.Empty(t, recorder.Query(audit.Filter{Action: audit.ActionConfigDiscard}))
	data, err := mgr.store.ReadFile(cli.ChangePath(mgr.configPath, "testuser"))
	require.NoError(t, err)
	assert.Equal(t, damaged, string(data))
	draft, err := mgr.store.ReadFile(draftPath)
	require.NoError(t, err)
	assert.Equal(t, corruptRecoveryContent, string(draft))
}
