//go:build ze_telemetry

// Design: docs/architecture/core-design.md -- Prometheus HTTP server Basic authentication
// Related: server.go -- basicAuthMiddleware

package exporter

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/ze-software/ze/internal/core/authlimit"
)

// TestOverlappingScrapesAreLimited sends three budgets of wrong passwords at
// once through the handler. The bcrypt cost makes each check last long enough
// for the requests to overlap.
//
// VALIDATES: the handler checks no more passwords than the budget holds, and
// the requests it refuses write one line that names no audit record.
// PREVENTS: a client that sends many scrapes at once checking one password on
// each, and a client locked out with nothing in the log.
func TestOverlappingScrapesAreLimited(t *testing.T) {
	var out bytes.Buffer
	previous := loginLog
	loginLog = slog.New(slog.NewTextHandler(&out, nil))
	t.Cleanup(func() { loginLog = previous })
	hash, err := bcrypt.GenerateFromPassword([]byte("scrape-pass"), bcrypt.DefaultCost)
	require.NoError(t, err)
	handler := basicAuthMiddleware(basicAuthConfig{
		Enabled: true, Username: "prometheus", BcryptHash: string(hash),
	}, http.NotFoundHandler())

	answers := make(chan int, 3*authlimit.DefaultMaxFailures)
	start := make(chan struct{})
	var scrapes sync.WaitGroup
	for range cap(answers) {
		scrapes.Go(func() {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, defaultPrometheusPath, http.NoBody)
			req.RemoteAddr = "192.0.2.10:4000"
			req.SetBasicAuth("prometheus", "wrong")
			rec := httptest.NewRecorder()
			<-start
			handler.ServeHTTP(rec, req)
			answers <- rec.Code
		})
	}
	close(start)
	scrapes.Wait()
	close(answers)
	codes := map[int]int{}
	for code := range answers {
		codes[code]++
	}
	assert.Equal(t, map[int]int{
		http.StatusUnauthorized:    authlimit.DefaultMaxFailures,
		http.StatusTooManyRequests: 2 * authlimit.DefaultMaxFailures,
	}, codes)
	assert.Equal(t, 1, strings.Count(out.String(), "code="+authlimit.CodeLoginLimited+" surface="+loginSurface))
	assert.NotContains(t, out.String(), "show audit")
}
