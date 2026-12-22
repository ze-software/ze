//go:build ze_telemetry

// Design: docs/architecture/core-design.md -- Prometheus HTTP server Basic authentication
// Related: server.go -- basicAuthMiddleware

package exporter

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/ze-software/ze/internal/core/authlimit"
)

// TestRefusedScrapesAreLimited spends one client's budget on the metrics server.
//
// VALIDATES: past the budget a credential is answered 429 unchecked, while a
// probe with no credential, another client and a loopback client are answered
// as before; accepted credentials and missing ones use up no budget.
// PREVENTS: unlimited guessing of the one metrics password.
func TestRefusedScrapesAreLimited(t *testing.T) {
	const right, wrong = "scrape-pass", "wrong"
	hash, err := bcrypt.GenerateFromPassword([]byte(right), bcrypt.MinCost)
	require.NoError(t, err)
	handler := basicAuthMiddleware(basicAuthConfig{
		Enabled: true, Username: "prometheus", BcryptHash: string(hash),
	}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	scrape := func(remote, password string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, defaultPrometheusPath, http.NoBody)
		req.RemoteAddr = remote
		if password != "" {
			req.SetBasicAuth("prometheus", password)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	const client, other, local = "192.0.2.10:4000", "192.0.2.11:4000", "127.0.0.1:4000"

	for range 2 * authlimit.DefaultMaxFailures {
		require.Equal(t, http.StatusOK, scrape(client, right).Code)
		require.Equal(t, http.StatusUnauthorized, scrape(client, "").Code)
		require.Equal(t, http.StatusUnauthorized, scrape(local, wrong).Code)
	}
	for range authlimit.DefaultMaxFailures {
		require.Equal(t, http.StatusUnauthorized, scrape(client, wrong).Code)
	}

	refused := scrape(client, right)
	assert.Equal(t, http.StatusTooManyRequests, refused.Code)
	assert.NotEmpty(t, refused.Header().Get("Retry-After"))
	assert.Equal(t, "no-store", refused.Header().Get("Cache-Control"))
	assert.Contains(t, refused.Body.String(), "too many failed login attempts")

	assert.Equal(t, http.StatusUnauthorized, scrape(client, "").Code, "a probe with no credential is challenged")
	assert.Equal(t, http.StatusOK, scrape(other, right).Code)
	assert.Equal(t, http.StatusOK, scrape(local, right).Code)
}
