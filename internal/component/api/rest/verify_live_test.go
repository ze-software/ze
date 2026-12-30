// Design: docs/architecture/api/architecture.md -- REST verify-only and commit origin tests
// Related: server.go -- handleConfigVerify and handleConfigCommit

package rest

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

//nolint:unparam // helper keeps remoteAddr explicit at each spoofed-header test call site.
func doRESTBodyFrom(t *testing.T, srv *RESTServer, method, path, body, remoteAddr string, headers map[string]string) doResult {
	t.Helper()
	var reader io.Reader = http.NoBody
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequestWithContext(t.Context(), method, path, reader)
	req.RemoteAddr = remoteAddr
	req.Header.Set("Authorization", "Bearer "+writerToken)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(w, req)
	resp := w.Result()
	data, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	require.NoError(t, err)
	return doResult{Status: resp.StatusCode, Header: resp.Header, Body: string(data)}
}

// TestCommitVerifyCallsLiveVerifyOnly verifies POST /api/v1/config/sessions/{id}/verify
// invokes live verify-only, returns structured warnings, and leaves the session open.
//
// VALIDATES: AC-8 -- REST verify endpoint returns valid + warnings without mutating state.
// PREVENTS: REST verify closing the session or dropping plugin warnings.
func TestCommitVerifyCallsLiveVerifyOnly(t *testing.T) {
	ed := &mapLockoutEditor{}
	engine := testEngine()
	openAPI, err := api.OpenAPISchema(listCommandsForTest(t, engine))
	require.NoError(t, err)
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) { return ed, nil })
	sessions.SetVerifyHook(func(origin sourceaccess.CommitOrigin, _, _ string) ([]rpc.VerifyWarning, error) {
		assert.Equal(t, "198.51.100.7", origin.RemoteAddr.String())
		return []rpc.VerifyWarning{
			{
				Code:     "bgp-mgmt-path",
				Severity: rpc.VerifyWarningSeverityRisk,
				Subject:  "peer1",
				Message:  "peer carries mgmt route",
				Fix:      "commit confirmed 120",
			},
		}, nil
	})
	srv, err := NewRESTServer(RESTConfig{
		ListenAddrs:    []string{"127.0.0.1:0"},
		Authentication: testAuthentication(writerToken, nil, nil),
	}, engine, sessions, func() []byte { return openAPI })
	require.NoError(t, err)

	id := enterRESTSession(t, srv, "198.51.100.7:50001")
	res := doRESTBodyFrom(t, srv, http.MethodPost, "/api/v1/config/sessions/"+id+"/verify", "", "198.51.100.7:50001", map[string]string{
		"X-Forwarded-For": "203.0.113.99",
	})
	require.Equal(t, http.StatusOK, res.Status)
	var body struct {
		Valid    bool                `json:"valid"`
		Warnings []rpc.VerifyWarning `json:"warnings"`
	}
	require.NoError(t, json.Unmarshal([]byte(res.Body), &body))
	assert.True(t, body.Valid)
	require.Len(t, body.Warnings, 1)
	assert.Equal(t, "bgp-mgmt-path", body.Warnings[0].Code)
	assert.False(t, ed.committed, "verify must not commit")

	// Session must remain open.
	diffRes := doRESTBodyFrom(t, srv, http.MethodGet, "/api/v1/config/sessions/"+id+"/diff", "", "198.51.100.7:50001", nil)
	require.Equal(t, http.StatusOK, diffRes.Status)
}

// TestSurfaceCommitOriginPlumbing verifies REST commit refuses confirmed=true
// (no rollback window), plumbs force=true, and ignores spoofed client IP headers.
//
// VALIDATES: AC-9 -- REST commit refuses confirmed=true and plumbs Force using socket peer addr only.
// PREVENTS: REST bypassing lockout guards via confirmed=true without rollback, trusting X-Forwarded-For, or dropping Force.
func TestSurfaceCommitOriginPlumbing(t *testing.T) {
	ed := &mapLockoutEditor{}
	engine := testEngine()
	openAPI, err := api.OpenAPISchema(listCommandsForTest(t, engine))
	require.NoError(t, err)
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) { return ed, nil })
	var called bool
	var got sourceaccess.CommitOrigin
	sessions.SetCommitOriginHook(func(origin sourceaccess.CommitOrigin) error {
		called = true
		got = origin
		return nil
	})
	srv, err := NewRESTServer(RESTConfig{
		ListenAddrs:    []string{"127.0.0.1:0"},
		Authentication: testAuthentication(writerToken, nil, nil),
	}, engine, sessions, func() []byte { return openAPI })
	require.NoError(t, err)

	id := enterRESTSession(t, srv, "198.51.100.7:50001")
	refused := doRESTBodyFrom(t, srv, http.MethodPost, "/api/v1/config/sessions/"+id+"/commit", `{"confirmed":true,"force":true}`, "198.51.100.7:50001", map[string]string{
		"X-Forwarded-For": "203.0.113.99",
		"X-Real-IP":       "203.0.113.100",
	})
	require.Equal(t, http.StatusBadRequest, refused.Status)
	assert.Contains(t, refused.Body, "confirmed commit is not supported over REST")
	assert.False(t, called, "refused confirmed commit must not invoke commit hook")

	res := doRESTBodyFrom(t, srv, http.MethodPost, "/api/v1/config/sessions/"+id+"/commit", `{"force":true}`, "198.51.100.7:50001", map[string]string{
		"X-Forwarded-For": "203.0.113.99",
		"X-Real-IP":       "203.0.113.100",
	})
	require.Equal(t, http.StatusOK, res.Status)
	assert.True(t, called)
	assert.Equal(t, sourceaccess.SurfaceREST, got.Surface)
	assert.Equal(t, "198.51.100.7", got.RemoteAddr.String())
	assert.False(t, got.Confirmed)
	assert.False(t, got.SupportsConfirm)
	assert.True(t, got.Force)
}
