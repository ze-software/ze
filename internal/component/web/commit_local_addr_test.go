// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard

package web

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// VALIDATES: spec-vrf-3-linux-instances AC-21 -- the commit dialog, the web terminal, the
// upload of a config and a command of the terminal each carry the address of this router
// that their request reached.
// PREVENTS: a web commit that moves that address and cuts the session.
// MUTATION: pass "" for localAddr in HandleConfigCommitWithAuthorizerAndAudit (dialog) or in
// executeTerminalConfigMode (terminal); drop WithLocalAddr from HandleConfigUpload (upload)
// or from executeTerminalOperationalResult (command).
func TestWebCommitOriginCarriesLocalAddr(t *testing.T) {
	const remote = "198.51.100.7:54000"
	local := netip.MustParseAddr("10.255.0.1")
	reached := func(ctx context.Context) context.Context {
		return context.WithValue(ctx, http.LocalAddrContextKey, &net.TCPAddr{IP: net.IPv4(10, 255, 0, 1), Port: 443})
	}
	var got sourceaccess.CommitOrigin
	t.Cleanup(sourceaccess.ReplaceCommitChecksForTest(sourceaccess.CommitCheck{
		Name:  "test-local-addr",
		Judge: func(origin sourceaccess.CommitOrigin, _, _ map[string]any) error { got = origin; return nil },
	}))

	t.Run("dialog", func(t *testing.T) {
		got = sourceaccess.CommitOrigin{}
		mgr, _, _ := newWindowEditorManager(t)
		renderer, err := newHubRenderer()
		require.NoError(t, err)
		require.NoError(t, mgr.SetValue("alice", []string{"environment", "web"}, "allow-from", "198.51.100.7"))
		req := httptest.NewRequestWithContext(reached(t.Context()), http.MethodPost, "/config/commit/", http.NoBody)
		req.RemoteAddr = remote
		req.Header.Set("X-Forwarded-User", "mallory")
		req = req.WithContext(withUsername(req.Context(), "alice"))
		HandleConfigCommitWithAuthorizerAndAudit(mgr, renderer, nil, adminWebAuthorizer(), nil).ServeHTTP(httptest.NewRecorder(), req)
		assert.Equal(t, local, got.LocalAddr)
		assert.Equal(t, "alice", got.Account)
	})
	t.Run("terminal", func(t *testing.T) {
		got = sourceaccess.CommitOrigin{}
		mgr, schema, _ := newWindowEditorManager(t)
		require.NoError(t, mgr.SetValue("alice", []string{"environment", "web"}, "allow-from", "198.51.100.7"))
		form := url.Values{webCommandField: {"commit now"}, webPathField: {""}, "mode": {terminalModeConfig}}
		req := httptest.NewRequestWithContext(reached(t.Context()), http.MethodPost, "/cli/terminal", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Forwarded-User", "mallory")
		req.RemoteAddr = remote
		req = req.WithContext(withUsername(req.Context(), "alice"))
		HandleCLITerminalWithDispatchAuthorizerAndAudit(mgr, schema, nil, nil, adminWebAuthorizer(), nil).ServeHTTP(httptest.NewRecorder(), req)
		assert.Equal(t, local, got.LocalAddr)
		assert.Equal(t, "alice", got.Account)
	})
	t.Run("upload", func(t *testing.T) {
		got = sourceaccess.CommitOrigin{}
		mgr, _ := newPromotingEditorManagerOver(t, windowCommittedConfig)
		var uploadCtx context.Context
		mgr.SetConfigSource(func() ([]byte, error) {
			return os.ReadFile(mgr.configPath)
		}, func(ctx context.Context, _, _ []byte) error {
			uploadCtx = ctx
			return nil
		})
		req := postConfigRequest(t, "/config/upload", url.Values{"config": {windowCommittedConfig}}, "alice")
		req.RemoteAddr = remote
		req.Header.Set("X-Forwarded-User", "mallory")
		req = req.WithContext(reached(req.Context()))
		HandleConfigUpload(mgr, func(_, _ string) error { return nil }, mgr.configPath, adminWebAuthorizer(), nil).ServeHTTP(httptest.NewRecorder(), req)
		assert.Equal(t, local, got.LocalAddr)
		assert.Equal(t, "alice", got.Account)
		require.NotNil(t, uploadCtx)
		uploadOrigin, ok := sourceaccess.CommitOriginFromContext(uploadCtx)
		require.True(t, ok)
		assert.Equal(t, "alice", uploadOrigin.Account)
		assert.Equal(t, local, uploadOrigin.LocalAddr)
	})
	t.Run("command", func(t *testing.T) {
		var carried sourceaccess.CommitOrigin
		dispatch := func(ctx context.Context, _ plugin.CallerIdentity, _ string) (*plugin.Response, error) {
			carried, _ = sourceaccess.CommitOriginFromContext(ctx)
			return plugin.NewResponse(plugin.StatusDone, plugin.Map{"accepted": true}), nil
		}
		_, _, _, _, err := executeTerminalOperationalResult(reached(t.Context()), dispatch, nil, "alice", remote, "show version", "json")
		require.NoError(t, err)
		assert.Equal(t, local, carried.LocalAddr)
		assert.Equal(t, "alice", carried.Account)
	})
}
