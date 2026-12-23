// Related: auth.go -- withAuth (RFC 7235 Section 3.1).

package rest

import (
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/component/api"
)

// RFC requirement: RFC7235-3.1-1 positive -- both REST 401 responses (missing authenticator and refused/missing credential) carry WWW-Authenticate: Bearer realm="ze api" alongside the unchanged JSON error body.
func TestRESTUnauthorizedCarriesBearerChallenge(t *testing.T) {
	t.Run("missing and wrong credentials", func(t *testing.T) {
		srv := authTestServer(t, RESTConfig{Authentication: testAuthentication("valid-secret", nil, nil)})

		for _, tc := range []struct {
			name   string
			header string
		}{
			{"missing authorization", ""},
			{"wrong bearer credential", "Bearer wrong-secret"},
			{"wrong scheme", "Basic dXNlcjpwYXNz"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				headers := map[string]string{"Content-Type": "application/json"}
				if tc.header != "" {
					headers["Authorization"] = tc.header
				}
				resp := doWithHeader(t, srv, http.MethodPost, "/api/v1/execute", execBody, headers)
				assert.Equal(t, http.StatusUnauthorized, resp.Status)
				assert.Equal(t, `Bearer realm="ze api"`, resp.Header.Get("WWW-Authenticate"))
				assert.JSONEq(t, `{"status":"error","error":"unauthorized"}`, resp.Body)
			})
		}

		okResp := doWithHeader(t, srv, http.MethodPost, "/api/v1/execute", execBody, map[string]string{
			"Content-Type":  "application/json",
			"Authorization": "Bearer valid-secret",
		})
		assert.Equal(t, http.StatusOK, okResp.Status)
	})

	t.Run("nil authenticator fails closed with challenge", func(t *testing.T) {
		// The server is built over a credential, then the generation without
		// one is published, as a reload publishes it while listeners move.
		var live atomic.Pointer[api.Authentication]
		accepted := testAuthentication("valid-secret", nil, nil)()
		live.Store(&accepted)
		srv := authTestServer(t, RESTConfig{
			Authentication: func() api.Authentication { return *live.Load() },
		})
		live.Store(&api.Authentication{})
		resp := doWithHeader(t, srv, http.MethodPost, "/api/v1/execute", execBody, map[string]string{
			"Content-Type":  "application/json",
			"Authorization": "Bearer any",
		})
		assert.Equal(t, http.StatusUnauthorized, resp.Status)
		assert.Equal(t, `Bearer realm="ze api"`, resp.Header.Get("WWW-Authenticate"))
		assert.JSONEq(t, `{"status":"error","error":"unauthorized"}`, resp.Body)
	})
}
