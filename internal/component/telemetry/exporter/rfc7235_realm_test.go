//go:build ze_telemetry

// Design: docs/architecture/core-design.md -- RFC 7235 Section 2.2 quoted-string realm generation
// Related: server.go -- basicAuthChallenge, basicAuthMiddleware

package exporter

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

// VALIDATES: the metrics exporter always generates realm using RFC 7235 quoted-string syntax, escaping embedded quotes and backslashes.
// PREVENTS: unquoted token realm values or unescaped quotes/backslashes breaking WWW-Authenticate parsing.
//
// RFC requirement: RFC7235-2.2-1 positive -- basicAuthChallenge and basicAuthMiddleware always format the realm parameter in quoted-string syntax (including token-like realms, spaces, double quotes, and backslashes escaped as \" and \\).
func TestRFC7235BasicChallengeUsesQuotedStringRealm(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("secret"), bcrypt.MinCost)
	require.NoError(t, err)

	cases := []struct {
		name      string
		realm     string
		wantValue string
	}{
		{
			name:      "empty config uses default quoted realm",
			realm:     "",
			wantValue: `Basic realm="ze prometheus"`,
		},
		{
			name:      "token-only realm still uses quoted-string syntax",
			realm:     "metrics",
			wantValue: `Basic realm="metrics"`,
		},
		{
			name:      "realm with spaces uses quoted-string syntax",
			realm:     "ze router metrics",
			wantValue: `Basic realm="ze router metrics"`,
		},
		{
			name:      "realm with double quotes and backslashes escapes both",
			realm:     `ze "edge" \prom`,
			wantValue: `Basic realm="ze \"edge\" \\prom"`,
		},
	}

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.realm != "" {
				assert.Equal(t, tc.wantValue, basicAuthChallenge(tc.realm))
			}

			mw := basicAuthMiddleware(basicAuthConfig{
				Enabled:    true,
				Realm:      tc.realm,
				Username:   "prometheus",
				BcryptHash: string(hash),
			}, okHandler)

			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", http.NoBody)
			rec := httptest.NewRecorder()
			mw.ServeHTTP(rec, req)

			assert.Equal(t, http.StatusUnauthorized, rec.Code)
			got := rec.Header().Get("WWW-Authenticate")
			assert.Equal(t, tc.wantValue, got)
			assert.True(t, strings.HasPrefix(got, `Basic realm="`), "realm must open with double quote")
			assert.True(t, strings.HasSuffix(got, `"`), "realm must close with double quote")
		})
	}
}
