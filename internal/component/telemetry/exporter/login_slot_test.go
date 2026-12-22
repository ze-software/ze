//go:build ze_telemetry

// Design: docs/architecture/core-design.md -- Prometheus HTTP server Basic authentication
// Related: server.go -- checkBasicAuth

package exporter

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/ze-software/ze/internal/core/authlimit"
)

// TestServedScrapesHoldNoSlot serves more scrapes inside one another than the
// budget holds.
//
// VALIDATES: an accepted credential gives its slot back before its scrape is
// served.
// PREVENTS: a few slow scrapes locking their own client out.
func TestServedScrapesHoldNoSlot(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("scrape-pass"), bcrypt.MinCost)
	require.NoError(t, err)
	var handler http.Handler
	scrape := func() int {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, defaultPrometheusPath, http.NoBody)
		req.RemoteAddr = "192.0.2.10:4000"
		req.SetBasicAuth("prometheus", "scrape-pass")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}
	serving := 0
	handler = basicAuthMiddleware(basicAuthConfig{
		Enabled: true, Username: "prometheus", BcryptHash: string(hash),
	}, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		serving++
		if serving < 2*authlimit.DefaultMaxFailures {
			assert.Equal(t, http.StatusOK, scrape())
		}
		w.WriteHeader(http.StatusOK)
	}))
	assert.Equal(t, http.StatusOK, scrape())
	assert.Equal(t, 2*authlimit.DefaultMaxFailures, serving)
}

// TestScrapeCheckTakesASlot checks a right credential while every slot is held.
//
// VALIDATES: the credential is not checked when the checks in flight fill the
// budget, and it is accepted once one of them ends.
// PREVENTS: overlapping scrapes that each check one guess.
func TestScrapeCheckTakesASlot(t *testing.T) {
	const client = "192.0.2.10:4000"
	hash, err := bcrypt.GenerateFromPassword([]byte("scrape-pass"), bcrypt.MinCost)
	require.NoError(t, err)
	auth := basicAuthConfig{Enabled: true, Username: "prometheus", BcryptHash: string(hash)}
	limiter := authlimit.NewRemoteOnly()
	held := make([]*authlimit.Attempt, 0, authlimit.DefaultMaxFailures)
	for range authlimit.DefaultMaxFailures {
		attempt, refusal := limiter.Begin(t.Context(), client, time.Now())
		require.Nil(t, refusal)
		held = append(held, attempt)
	}
	accepted, refusal := checkBasicAuth(t.Context(), limiter, auth, client, "prometheus", "scrape-pass")
	assert.False(t, accepted)
	require.NotNil(t, refusal)
	assert.True(t, refusal.InFlight)

	held[0].Release()
	accepted, refusal = checkBasicAuth(t.Context(), limiter, auth, client, "prometheus", "scrape-pass")
	assert.True(t, accepted)
	assert.Nil(t, refusal)
}
