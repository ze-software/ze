//go:build ze_telemetry

// Design: docs/architecture/core-design.md -- RFC 7617 Basic authentication server conformance tests
// Related: server.go -- basicAuthMiddleware, basicAuthAccepted, basicAuthChallenge

package exporter

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
)

const rfc7617MetricsPath = "/metrics"

// VALIDATES: the metrics exporter always includes the required realm parameter in every 401 Basic challenge.
// PREVENTS: 401 Basic responses omitting realm when config leaves Realm empty or sets a custom realm.
//
// RFC requirement: RFC7617-2-1 positive -- basicAuthMiddleware always emits the REQUIRED realm parameter in every HTTP 401 Basic WWW-Authenticate challenge, defaulting empty Realm config to "ze prometheus" and preserving configured custom realms.
func TestRFC7617BasicChallengeIncludesRequiredRealm(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("scrape-pass"), bcrypt.MinCost)
	require.NoError(t, err)

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	cases := []struct {
		name      string
		realm     string
		authHdr   string
		wantChall string
	}{
		{
			name:      "empty realm defaults to ze prometheus on missing credentials",
			realm:     "",
			wantChall: `Basic realm="ze prometheus"`,
		},
		{
			name:      "custom realm emitted on missing credentials",
			realm:     "router-metrics",
			wantChall: `Basic realm="router-metrics"`,
		},
		{
			name:      "custom realm emitted on rejected credentials",
			realm:     "router-metrics",
			authHdr:   "Basic " + base64.StdEncoding.EncodeToString([]byte("prometheus:wrong")),
			wantChall: `Basic realm="router-metrics"`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mw := basicAuthMiddleware(basicAuthConfig{
				Enabled:    true,
				Realm:      tc.realm,
				Username:   "prometheus",
				BcryptHash: string(hash),
			}, okHandler)

			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, rfc7617MetricsPath, http.NoBody)
			if tc.authHdr != "" {
				req.Header.Set("Authorization", tc.authHdr)
			}
			rec := httptest.NewRecorder()
			mw.ServeHTTP(rec, req)

			assert.Equal(t, http.StatusUnauthorized, rec.Code)
			assert.Equal(t, tc.wantChall, rec.Header().Get("WWW-Authenticate"))
		})
	}
}

// VALIDATES: basicAuthMiddleware supports case-preserved ASCII and UTF-8 UsernameCasePreserved user-ids (excluding colon) and rejects wrong-case or colon-split user-ids.
// PREVENTS: case-folding usernames, rejecting valid Unicode usernames, or treating text after a colon as part of the user-id.
//
// RFC requirement: RFC7617-2.1-1 positive -- basicAuthMiddleware and basicAuthAccepted accept UTF-8 Basic credentials for user-ids across the RFC 7613 UsernameCasePreserved profile (mixed-case ASCII, digits, punctuation, and non-ASCII UTF-8 letters such as "Alice.Ops-1", "René", "Björn_99", "Δelta", and "user+tag@example").
// RFC requirement: RFC7617-2.1-1 negative -- basicAuthMiddleware rejects user-ids differing in case (enforcing UsernameCasePreserved), non-matching user-ids, and wire credentials placing a colon inside the attempted user-id (since the first colon separates user-id from password).
func TestRFC7617BasicUserIDUsernameCasePreserved(t *testing.T) {
	const pass = "valid-pass"
	hash, err := bcrypt.GenerateFromPassword([]byte(pass), bcrypt.MinCost)
	require.NoError(t, err)

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	validUsers := []string{
		"Alice.Ops-1",
		"René",
		"Björn_99",
		"Δelta",
		"user+tag@example",
	}
	for _, user := range validUsers {
		t.Run("accept/"+user, func(t *testing.T) {
			mw := basicAuthMiddleware(basicAuthConfig{
				Enabled:    true,
				Username:   user,
				BcryptHash: string(hash),
			}, okHandler)

			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, rfc7617MetricsPath, http.NoBody)
			req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(user+":"+pass)))
			rec := httptest.NewRecorder()
			mw.ServeHTTP(rec, req)

			assert.Equal(t, http.StatusOK, rec.Code)
		})
	}

	rejectCases := []struct {
		name       string
		configured string
		wireUser   string
		wirePass   string
	}{
		{
			name:       "ASCII case mismatch rejected",
			configured: "Alice.Ops-1",
			wireUser:   "alice.ops-1",
			wirePass:   pass,
		},
		{
			name:       "Unicode case mismatch rejected",
			configured: "René",
			wireUser:   "rené",
			wirePass:   pass,
		},
		{
			name:       "colon in attempted user-id splits at first colon and fails",
			configured: "alice:ops",
			wireUser:   "alice:ops",
			wirePass:   pass,
		},
		{
			name:       "different username rejected",
			configured: "Alice.Ops-1",
			wireUser:   "Bob.Ops-1",
			wirePass:   pass,
		},
	}
	for _, tc := range rejectCases {
		t.Run("reject/"+tc.name, func(t *testing.T) {
			mw := basicAuthMiddleware(basicAuthConfig{
				Enabled:    true,
				Username:   tc.configured,
				BcryptHash: string(hash),
			}, okHandler)

			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, rfc7617MetricsPath, http.NoBody)
			req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(tc.wireUser+":"+tc.wirePass)))
			rec := httptest.NewRecorder()
			mw.ServeHTTP(rec, req)

			assert.Equal(t, http.StatusUnauthorized, rec.Code)
		})
	}
}

// VALIDATES: basicAuthMiddleware supports RFC 7613 OpaqueString passwords including UTF-8, spaces, symbols, and colons, and rejects non-matching or malformed credentials.
// PREVENTS: rejecting valid UTF-8 or colon-containing passwords, or accepting mismatched/malformed Basic credentials.
//
// RFC requirement: RFC7617-2.1-2 positive -- basicAuthMiddleware and basicAuthAccepted accept RFC 7613 OpaqueString passwords over UTF-8 Basic authentication, including the RFC 7617 Section 2.1 test vector ("test" / "123£" as Basic dGVzdDoxMjPCow==), passwords containing colons, spaces, ASCII symbols, and multi-byte UTF-8 characters.
// RFC requirement: RFC7617-2.1-2 negative -- basicAuthMiddleware rejects passwords differing in Unicode code point, case, or text after a colon, as well as malformed Base64 or non-Basic Authorization headers, with HTTP 401 Unauthorized.
func TestRFC7617BasicPasswordOpaqueString(t *testing.T) {
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	t.Run("RFC 7617 Section 2.1 pound sign vector", func(t *testing.T) {
		hash, err := bcrypt.GenerateFromPassword([]byte("123\u00a3"), bcrypt.MinCost)
		require.NoError(t, err)
		mw := basicAuthMiddleware(basicAuthConfig{
			Enabled:    true,
			Username:   "test",
			BcryptHash: string(hash),
		}, okHandler)

		// Exact wire vector from RFC 7617 Section 2.1: "test:123\u00a3" -> "dGVzdDoxMjPCow==".
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, rfc7617MetricsPath, http.NoBody)
		req.Header.Set("Authorization", "Basic dGVzdDoxMjPCow==")
		rec := httptest.NewRecorder()
		mw.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusOK, rec.Code)

		// Different Unicode symbol is rejected.
		badReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, rfc7617MetricsPath, http.NoBody)
		badReq.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("test:123$")))
		badRec := httptest.NewRecorder()
		mw.ServeHTTP(badRec, badReq)
		assert.Equal(t, http.StatusUnauthorized, badRec.Code)
	})

	validPasswords := []struct {
		name     string
		password string
		wrong    string
	}{
		{
			name:     "colons in password",
			password: "open:sesame:42",
			wrong:    "open:sesame",
		},
		{
			name:     "spaces and ASCII punctuation",
			password: "open sesame !@#$%^&*()-_=+[]{}|;,.<>?/",
			wrong:    "Open sesame !@#$%^&*()-_=+[]{}|;,.<>?/",
		},
		{
			name:     "multi-byte UTF-8",
			password: "pässwörd-日本語-123£",
			wrong:    "pässwörd-日本語-123$",
		},
	}

	for _, tc := range validPasswords {
		t.Run(tc.name, func(t *testing.T) {
			hash, err := bcrypt.GenerateFromPassword([]byte(tc.password), bcrypt.MinCost)
			require.NoError(t, err)
			mw := basicAuthMiddleware(basicAuthConfig{
				Enabled:    true,
				Username:   "prometheus",
				BcryptHash: string(hash),
			}, okHandler)

			goodReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, rfc7617MetricsPath, http.NoBody)
			goodReq.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("prometheus:"+tc.password)))
			goodRec := httptest.NewRecorder()
			mw.ServeHTTP(goodRec, goodReq)
			assert.Equal(t, http.StatusOK, goodRec.Code)

			badReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, rfc7617MetricsPath, http.NoBody)
			badReq.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("prometheus:"+tc.wrong)))
			badRec := httptest.NewRecorder()
			mw.ServeHTTP(badRec, badReq)
			assert.Equal(t, http.StatusUnauthorized, badRec.Code)
		})
	}

	t.Run("malformed and wrong-scheme headers rejected", func(t *testing.T) {
		hash, err := bcrypt.GenerateFromPassword([]byte("123\u00a3"), bcrypt.MinCost)
		require.NoError(t, err)
		mw := basicAuthMiddleware(basicAuthConfig{
			Enabled:    true,
			Username:   "test",
			BcryptHash: string(hash),
		}, okHandler)

		for _, hdr := range []string{
			"Basic !!!not-base64!!!",
			"Bearer dGVzdDoxMjPCow==",
			"Basic " + base64.StdEncoding.EncodeToString([]byte("nocolon")),
		} {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, rfc7617MetricsPath, http.NoBody)
			req.Header.Set("Authorization", hdr)
			rec := httptest.NewRecorder()
			mw.ServeHTTP(rec, req)
			assert.Equal(t, http.StatusUnauthorized, rec.Code, "header %q must be rejected", hdr)
		}
	})
}
