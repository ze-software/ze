// Design: docs/architecture/web-interface.md -- Management commit lockout guard web tests
// Related: handler_config_commit.go -- Review & Commit POST handler
// Related: cli_terminal.go -- web terminal commit handler
// Related: handler_config_transfer.go -- config upload handler

package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/confirm"
	"github.com/ze-software/ze/internal/component/config/storage"
	_ "github.com/ze-software/ze/internal/component/policy"
	_ "github.com/ze-software/ze/internal/component/web/yang"
)

const webLockoutGroupConfig = "policy {\n\taddress-group ops {\n\t\tcidr [ 198.51.100.0/24 ];\n\t}\n}\nenvironment {\n\tweb {\n\t\tallow-from [ @ops ];\n\t}\n}\n" + windowCommittedConfig

// VALIDATES: AC-19 -- web commit modal uses the current committing request's
// r.RemoteAddr (ignoring X-Forwarded-For and ignoring who opened the editor
// session), refuses plain direct and group-only self-lockout, and allows a
// commit from a peer admitted by the candidate.
// PREVENTS: spoofed proxy headers or stale editor creator addresses bypassing
// the web management commit lockout guard.
func TestWebCommitModalUsesCurrentRemoteAddrIgnoresForwardedHeader(t *testing.T) {
	mgr, _, _ := newWindowEditorManager(t)
	renderer, err := newHubRenderer()
	require.NoError(t, err)
	handler := HandleConfigCommitWithAuthorizerAndAudit(mgr, renderer, nil, adminWebAuthorizer(), nil)

	// Open and edit session as alice, restricting web allow-from to 192.0.2.1.
	require.NoError(t, mgr.SetValue("alice", []string{"environment", "web"}, "allow-from", "192.0.2.1"))
	before, err := mgr.committedConfig()
	require.NoError(t, err)

	// Commit arrives from 198.51.100.7 with spoofed X-Forwarded-For: 192.0.2.1.
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/config/commit/", http.NoBody)
	req.RemoteAddr = "198.51.100.7:54000"
	req.Header.Set("X-Forwarded-For", "192.0.2.1")
	req.Header.Set("X-Real-IP", "192.0.2.1")
	req.Header.Set("HX-Request", "true")
	req = req.WithContext(withUsername(req.Context(), "alice"))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	body := rec.Body.String()
	assert.Contains(t, body, "198.51.100.7")
	assert.Contains(t, body, "web")
	assert.Contains(t, body, "commit confirmed")
	after, err := mgr.committedConfig()
	require.NoError(t, err)
	assert.Equal(t, string(before), string(after), "refused web commit must not persist changes")

	// When the commit request arrives from 192.0.2.1 (admitted peer), it succeeds
	// even though the editor session was edited earlier by the same user.
	reqOK := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/config/commit/", http.NoBody)
	reqOK.RemoteAddr = "192.0.2.1:54001"
	reqOK.Header.Set("HX-Request", "true")
	reqOK = reqOK.WithContext(withUsername(reqOK.Context(), "alice"))
	recOK := httptest.NewRecorder()
	handler.ServeHTTP(recOK, reqOK)

	assert.Equal(t, http.StatusOK, recOK.Code)
	requireCommitted(t, mgr, "192.0.2.1", "")
}

// VALIDATES: AC-19 -- web terminal refuses plain `commit now` on a group-only
// edit that locks out r.RemoteAddr and accepts `commit confirmed 60` from the
// same peer.
// PREVENTS: web terminal plain commits locking out the operator via address-group
// edits, or confirmed commits being blocked by the guard.
func TestWebTerminalGroupEditRefusesPlainAcceptsConfirmed(t *testing.T) {
	mgrWin, schemaWin, _ := newWindowEditorManagerOverConfig(t, webLockoutGroupConfig)

	require.NoError(t, mgrWin.DeleteByPath("alice", []string{"policy", "address-group", "ops", "cidr"}, "198.51.100.0/24"))
	require.NoError(t, mgrWin.SetValue("alice", []string{"policy", "address-group", "ops"}, "cidr", "192.0.2.0/24"))

	handler := HandleCLITerminalWithDispatchAuthorizerAndAudit(mgrWin, schemaWin, nil, nil, adminWebAuthorizer(), nil)

	// Plain `commit now` from 198.51.100.7 is refused.
	plainResp := postWebTerminal(t, handler, "alice", "198.51.100.7:55000", "commit now")
	assert.Contains(t, plainResp.Output, "198.51.100.7")
	assert.Contains(t, plainResp.Output, "web")
	assert.Contains(t, plainResp.Output, "commit confirmed")
	requireCommitted(t, mgrWin, "198.51.100.0/24", "192.0.2.0/24")

	// `commit confirmed 60` from the same peer is accepted.
	confResp := postWebTerminal(t, handler, "alice", "198.51.100.7:55000", "commit confirmed 60")
	assert.Contains(t, confResp.Output, "Confirm within 60s")
	requireCommitted(t, mgrWin, "192.0.2.0/24", "")
}

// VALIDATES: AC-19 -- web config upload (which has no confirmed commit) refuses
// an uploaded config that locks out r.RemoteAddr with HTTP 400 pointing to a
// confirmed-capable session, while allowing uploads that admit r.RemoteAddr.
// PREVENTS: POST /config/upload bypassing the management commit lockout guard.
func TestWebConfigUploadRefusesOwnSource(t *testing.T) {
	mgr, _ := newPromotingEditorManagerOver(t, windowCommittedConfig)
	handler := HandleConfigUpload(mgr, func(_, _ string) error { return nil }, mgr.configPath, adminWebAuthorizer(), nil)

	unsafeCfg := "environment {\n\tweb {\n\t\tallow-from [ 192.0.2.1 ];\n\t}\n}\n" + windowCommittedConfig
	req := postConfigRequest(t, "/config/upload", url.Values{"config": {unsafeCfg}}, "alice")
	req.RemoteAddr = "198.51.100.7:55100"
	req.Header.Set("X-Forwarded-For", "192.0.2.1")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "198.51.100.7")
	assert.Contains(t, rec.Body.String(), "web")
	assert.Contains(t, rec.Body.String(), "from an SSH or web session")
	requireCommitted(t, mgr, "10.0.0.250", "192.0.2.1")
}

func newWindowEditorManagerOverConfig(t *testing.T, committed string) (*EditorManager, *config.Schema, *confirm.Window) {
	t.Helper()
	mgr, schema := newPromotingEditorManagerOver(t, committed)
	reload := func() error { return storage.PromoteCandidate(mgr.store, mgr.configPath) }
	revert := confirm.StagedReloadRevert(mgr.store, mgr.configPath, reload, func(refusal, cleanup error) error {
		return errors.Join(refusal, cleanup)
	})
	window := confirm.NewWindow(revert, nopRecorder{})
	t.Cleanup(window.Stop)
	mgr.SetConfirmWindow(func() *confirm.Window { return window })
	return mgr, schema, window
}

func postWebTerminal(t *testing.T, handler http.HandlerFunc, user, remoteAddr, cmdText string) terminalResponse {
	t.Helper()
	form := url.Values{
		webCommandField: {cmdText},
		webPathField:    {""},
		"mode":          {terminalModeConfig},
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/cli/terminal", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = remoteAddr
	req = req.WithContext(withUsername(req.Context(), user))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	var resp terminalResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	return resp
}
