// Design: docs/architecture/api/architecture.md -- Management commit lockout guard REST tests
// Related: server.go -- handleConfigCommit

package rest

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/api"
	_ "github.com/ze-software/ze/internal/component/api/rest/yang"
	_ "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// mapLockoutEditor implements api.ConfigEditor and config.LockoutMapProvider
// so REST tests can exercise real lockout evaluation on direct and group-only
// edits without filesystem fixtures.
type mapLockoutEditor struct {
	previous  map[string]any
	candidate map[string]any
	committed bool
}

func (e *mapLockoutEditor) EnableDeltaTracking()                    {}
func (e *mapLockoutEditor) SetValue([]string, string, string) error { return nil }
func (e *mapLockoutEditor) DeleteByPath([]string) error             { return nil }
func (e *mapLockoutEditor) Diff() string                            { return "+change\n" }
func (e *mapLockoutEditor) CommitDelta(origin sourceaccess.CommitOrigin, validate func(previous, candidate string) error) ([]string, error) {
	if validate != nil {
		if err := validate(e.OriginalContent(), e.WorkingContent()); err != nil {
			return nil, err
		}
	}
	if err := sourceaccess.CheckCommitLockout(origin, e.previous, e.candidate); err != nil {
		return nil, err
	}
	e.committed = true
	return nil, nil
}
func (e *mapLockoutEditor) VerifyDelta(origin sourceaccess.CommitOrigin, validate func(previous, candidate string) error) (previous, candidate string, err error) {
	if validate != nil {
		if err := validate(e.OriginalContent(), e.WorkingContent()); err != nil {
			return "", "", err
		}
	}
	if err := sourceaccess.CheckCommitLockout(origin, e.previous, e.candidate); err != nil {
		return "", "", err
	}
	return e.OriginalContent(), e.WorkingContent(), nil
}

func (e *mapLockoutEditor) StageDeltaCandidate(_ time.Time, origin sourceaccess.CommitOrigin, validate func(previous, candidate string) error) (string, string, []string, error) {
	if validate != nil {
		if err := validate(e.OriginalContent(), e.WorkingContent()); err != nil {
			return "", "", nil, err
		}
	}
	if err := sourceaccess.CheckCommitLockout(origin, e.previous, e.candidate); err != nil {
		return "", "", nil, err
	}
	e.committed = true
	return "", "v1", nil, nil
}
func (e *mapLockoutEditor) ClearCandidate() error             { return nil }
func (e *mapLockoutEditor) MarkCommittedContent(string) error { return nil }
func (e *mapLockoutEditor) Discard() error                    { return nil }
func (e *mapLockoutEditor) OriginalContent() string           { return "" }
func (e *mapLockoutEditor) WorkingContent() string            { return "" }
func (e *mapLockoutEditor) LockoutConfigMaps() (map[string]any, map[string]any, error) {
	return e.previous, e.candidate, nil
}

func newRESTLockoutServer(t *testing.T, ed *mapLockoutEditor) *RESTServer {
	t.Helper()
	engine := testEngine()
	openAPI, err := api.OpenAPISchema(listCommandsForTest(t, engine))
	require.NoError(t, err)
	sessions := api.NewConfigSessionManager(func() (api.ConfigEditor, error) {
		return ed, nil
	})
	srv, err := NewRESTServer(RESTConfig{
		ListenAddrs:    []string{"127.0.0.1:0"},
		Authentication: testAuthentication(writerToken, nil, nil),
	}, engine, sessions, func() []byte { return openAPI })
	require.NoError(t, err)
	return srv
}

func doRESTFrom(t *testing.T, srv *RESTServer, path, remoteAddr string, headers map[string]string) doResult {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, http.NoBody)
	req.RemoteAddr = remoteAddr
	req.Header.Set("Authorization", "Bearer "+writerToken)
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

func enterRESTSession(t *testing.T, srv *RESTServer, remoteAddr string) string {
	t.Helper()
	res := doRESTFrom(t, srv, "/api/v1/config/sessions", remoteAddr, nil)
	require.Equal(t, http.StatusCreated, res.Status)
	var body struct {
		SessionID string `json:"session-id"`
	}
	require.NoError(t, json.Unmarshal([]byte(res.Body), &body))
	require.NotEmpty(t, body.SessionID)
	return body.SessionID
}

// VALIDATES: AC-19 -- REST config commit uses the current committing request's
// r.RemoteAddr (ignoring X-Forwarded-For and ignoring the session creator IP),
// refuses direct and group-only self-lockout pointing to a confirmed-capable
// session, and refuses missing identity on REST access edits while allowing
// unrelated edits.
// PREVENTS: REST config sessions locking out the committing peer or accepting
// spoofed forwarded headers.
func TestRESTConfigCommitLockoutGuard(t *testing.T) {
	t.Run("ignores creator IP and X-Forwarded-For, uses committing r.RemoteAddr", func(t *testing.T) {
		ed := &mapLockoutEditor{
			candidate: map[string]any{
				"environment": map[string]any{
					"api-server": map[string]any{
						"rest": map[string]any{
							"allow-from": []any{"192.0.2.1"},
						},
					},
				},
			},
		}
		srv := newRESTLockoutServer(t, ed)
		// Session created from admitted address 192.0.2.1...
		sessionID := enterRESTSession(t, srv, "192.0.2.1:50000")

		// ...but committed from excluded peer 198.51.100.7 with spoofed X-Forwarded-For.
		res := doRESTFrom(t, srv, "/api/v1/config/sessions/"+sessionID+"/commit", "198.51.100.7:50001", map[string]string{
			"X-Forwarded-For": "192.0.2.1",
		})
		assert.Equal(t, http.StatusBadRequest, res.Status)
		assert.Contains(t, res.Body, "198.51.100.7")
		assert.Contains(t, res.Body, "rest")
		assert.Contains(t, res.Body, "from an SSH or web session")
		assert.False(t, ed.committed, "refused REST commit must not save")

		// Committing the same session from admitted peer 192.0.2.1 succeeds.
		okRes := doRESTFrom(t, srv, "/api/v1/config/sessions/"+sessionID+"/commit", "192.0.2.1:50002", nil)
		assert.Equal(t, http.StatusOK, okRes.Status)
		assert.True(t, ed.committed)
	})

	t.Run("group-only edit locking out REST peer refuses", func(t *testing.T) {
		ed := &mapLockoutEditor{
			previous: map[string]any{
				"policy": map[string]any{
					"address-group": map[string]any{
						"ops": map[string]any{"cidr": []any{"198.51.100.0/24"}},
					},
				},
				"environment": map[string]any{
					"api-server": map[string]any{
						"rest": map[string]any{"allow-from": []any{"@ops"}},
					},
				},
			},
			candidate: map[string]any{
				"policy": map[string]any{
					"address-group": map[string]any{
						"ops": map[string]any{"cidr": []any{"192.0.2.0/24"}},
					},
				},
				"environment": map[string]any{
					"api-server": map[string]any{
						"rest": map[string]any{"allow-from": []any{"@ops"}},
					},
				},
			},
		}
		srv := newRESTLockoutServer(t, ed)
		sessionID := enterRESTSession(t, srv, "198.51.100.7:50010")
		res := doRESTFrom(t, srv, "/api/v1/config/sessions/"+sessionID+"/commit", "198.51.100.7:50011", nil)
		assert.Equal(t, http.StatusBadRequest, res.Status)
		assert.Contains(t, res.Body, "198.51.100.7")
		assert.Contains(t, res.Body, "rest")
		assert.False(t, ed.committed)
	})

	t.Run("missing remote identity refuses REST access edit and allows unrelated edit", func(t *testing.T) {
		unsafeEd := &mapLockoutEditor{
			candidate: map[string]any{
				"environment": map[string]any{
					"api-server": map[string]any{
						"rest": map[string]any{"allow-from": []any{"192.0.2.1"}},
					},
				},
			},
		}
		srv := newRESTLockoutServer(t, unsafeEd)
		sessionID := enterRESTSession(t, srv, "")
		res := doRESTFrom(t, srv, "/api/v1/config/sessions/"+sessionID+"/commit", "", nil)
		assert.Equal(t, http.StatusBadRequest, res.Status)
		assert.True(t, strings.Contains(res.Body, "rest"))
		assert.False(t, unsafeEd.committed)

		safeEd := &mapLockoutEditor{
			candidate: map[string]any{
				"bgp": map[string]any{"router-id": "10.0.0.1"},
			},
		}
		srvSafe := newRESTLockoutServer(t, safeEd)
		safeID := enterRESTSession(t, srvSafe, "")
		okRes := doRESTFrom(t, srvSafe, "/api/v1/config/sessions/"+safeID+"/commit", "", nil)
		assert.Equal(t, http.StatusOK, okRes.Status)
		assert.True(t, safeEd.committed)
	})
}
