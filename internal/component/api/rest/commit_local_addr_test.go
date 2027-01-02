// Design: docs/architecture/config/yang-config-design.md -- Management commit lockout guard

package rest

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// VALIDATES: spec-vrf-3-linux-instances AC-21 -- a REST config commit, and the caller that a
// REST command runs as, carry the address of this router that the request reached.
// PREVENTS: a REST commit that moves that address and cuts the client off.
// MUTATION: drop WithLocalAddr from handleConfigCommit (commit); drop the LocalAddr
// assignment from withAuth (caller).
func TestRESTCommitOriginCarriesLocalAddr(t *testing.T) {
	var got sourceaccess.CommitOrigin
	t.Cleanup(sourceaccess.ReplaceCommitChecksForTest(sourceaccess.CommitCheck{
		Name:  "test-local-addr",
		Judge: func(origin sourceaccess.CommitOrigin, _, _ map[string]any) error { got = origin; return nil },
	}))
	srv := newRESTLockoutServer(t, &mapLockoutEditor{})
	sessionID := enterRESTSession(t, srv, "198.51.100.7:50000")
	ctx := context.WithValue(t.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.IPv4(10, 255, 0, 1), Port: 443})
	newRequest := func(path string) *http.Request {
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, path, http.NoBody)
		req.RemoteAddr = "198.51.100.7:50001"
		req.Header.Set("Authorization", "Bearer "+writerToken)
		return req
	}

	answer := httptest.NewRecorder()
	srv.srv.Handler.ServeHTTP(answer, newRequest(configSessionsPrefix+sessionID+"/commit"))
	require.Equal(t, http.StatusOK, answer.Code, answer.Body.String())
	assert.Empty(t, got.Account)
	assert.Equal(t, netip.MustParseAddr("198.51.100.7"), got.RemoteAddr)
	assert.Equal(t, netip.MustParseAddr("10.255.0.1"), got.LocalAddr)

	var caller api.CallerIdentity
	srv.withAuth(func(_ http.ResponseWriter, r *http.Request) { caller = srv.callerIdentity(r) })(httptest.NewRecorder(), newRequest("/"))
	assert.Equal(t, "10.255.0.1:443", caller.LocalAddr)

	t.Run("authenticated user carries session account and ignores headers", func(t *testing.T) {
		got = sourceaccess.CommitOrigin{}
		engine := testEngine()
		openAPI, err := api.OpenAPISchema(listCommandsForTest(t, engine))
		require.NoError(t, err)
		sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
			return &mapLockoutEditor{}, nil
		})
		userSrv, err := NewRESTServer(RESTConfig{
			ListenAddrs: []string{"127.0.0.1:0"},
			Authentication: testAuthentication("", func(header string) (string, bool) {
				return "alice", header == "Bearer alice-token"
			}, nil),
		}, engine, sessions, func() []byte { return openAPI })
		require.NoError(t, err)

		enterReq := httptest.NewRequestWithContext(ctx, http.MethodPost, "/api/v1/config/sessions", http.NoBody)
		enterReq.RemoteAddr = "198.51.100.7:50002"
		enterReq.Header.Set("Authorization", "Bearer alice-token")
		enterRec := httptest.NewRecorder()
		userSrv.srv.Handler.ServeHTTP(enterRec, enterReq)
		require.Equal(t, http.StatusCreated, enterRec.Code, enterRec.Body.String())
		var enterBody struct {
			SessionID string `json:"session-id"`
		}
		require.NoError(t, json.Unmarshal(enterRec.Body.Bytes(), &enterBody))
		require.NotEmpty(t, enterBody.SessionID)

		commitReq := httptest.NewRequestWithContext(ctx, http.MethodPost, configSessionsPrefix+enterBody.SessionID+"/commit", http.NoBody)
		commitReq.RemoteAddr = "198.51.100.7:50003"
		commitReq.Header.Set("Authorization", "Bearer alice-token")
		commitReq.Header.Set("X-Forwarded-User", "mallory")
		commitRec := httptest.NewRecorder()
		userSrv.srv.Handler.ServeHTTP(commitRec, commitReq)
		require.Equal(t, http.StatusOK, commitRec.Code, commitRec.Body.String())
		assert.Equal(t, "alice", got.Account)
	})
}
