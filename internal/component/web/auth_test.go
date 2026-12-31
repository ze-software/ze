package web

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/loginservice"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/env"
)

// testUsers returns a slice of UserConfig with a known bcrypt hash for "testpass".
func testUsers(t *testing.T) []authz.UserConfig {
	t.Helper()

	hash, err := bcrypt.GenerateFromPassword([]byte("testpass"), bcrypt.DefaultCost)
	require.NoError(t, err)

	return []authz.UserConfig{
		{Name: "alice", Hash: string(hash)},
	}
}

// okHandler is a simple handler that returns 200 "ok" for wrapping with authMiddleware.
func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok")) //nolint:errcheck // test helper
	})
}

type recordingAuthenticator struct {
	request authz.AuthRequest
	result  authz.AuthResult
	err     error
}

func (r *recordingAuthenticator) Authenticate(request authz.AuthRequest) (authz.AuthResult, error) {
	r.request = request
	return r.result, r.err
}

// TestSessionCookieValidation verifies that authMiddleware passes requests with
// a valid session cookie and redirects requests with an invalid or missing
// cookie to /login with no WWW-Authenticate header.
// VALIDATES: AC-2, AC-3, AC-23 (missing/invalid session redirects to /login)
// PREVENTS: unauthenticated access to protected routes.
func TestSessionCookieValidation(t *testing.T) {
	store := NewSessionStore(nil)
	users := testUsers(t)

	session, err := store.createSession("alice", authz.AuthResult{})
	require.NoError(t, err)

	handler := authMiddleware(store, &authz.LocalAuthenticator{Users: users}, okHandler())

	tests := []struct {
		name       string
		cookie     string
		wantStatus int
	}{
		{
			name:       "valid session cookie",
			cookie:     session.Token,
			wantStatus: http.StatusOK,
		},
		{
			name:       "invalid session cookie",
			cookie:     "bad-token-value",
			wantStatus: http.StatusSeeOther,
		},
		{
			name:       "missing session cookie",
			cookie:     "",
			wantStatus: http.StatusSeeOther,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
			if tt.cookie != "" {
				req.AddCookie(&http.Cookie{Name: "ze-session", Value: tt.cookie})
			}

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			assert.Equal(t, tt.wantStatus, rec.Code)

			if tt.wantStatus == http.StatusSeeOther {
				assert.Equal(t, "/login?return_to=%2F", rec.Header().Get("Location"))
				assert.Empty(t, rec.Header().Get("WWW-Authenticate"),
					"303 redirect must not include WWW-Authenticate header")
			}
		})
	}
}

// TestSessionCreation verifies that createSession produces a valid 64-hex-char
// token and that the session is stored and retrievable.
// VALIDATES: AC-3 (session created on login)
// PREVENTS: weak or predictable session tokens.
func TestSessionCreation(t *testing.T) {
	store := NewSessionStore(nil)

	session, err := store.createSession("alice", authz.AuthResult{})
	require.NoError(t, err)
	require.NotNil(t, session)

	// Token must be 64 hex characters (32 bytes hex-encoded).
	assert.Len(t, session.Token, 64, "token must be 64 hex characters")
	assert.Regexp(t, `^[0-9a-f]{64}$`, session.Token, "token must be lowercase hex")

	// Session must be stored and retrievable by token.
	found := store.validateToken(session.Token)
	require.NotNil(t, found, "session must be retrievable by token")
	assert.Equal(t, "alice", found.Username)

	// Username must be set correctly.
	assert.Equal(t, "alice", session.Username)
	assert.False(t, session.CreatedAt.IsZero(), "CreatedAt must be set")
}

// TestSessionInvalidation verifies that creating a new session for the same user
// invalidates the previous session token.
// VALIDATES: AC-10 (new login invalidates previous)
// PREVENTS: stale sessions remaining valid after re-login.
func TestSessionInvalidation(t *testing.T) {
	store := NewSessionStore(nil)

	// Create first session.
	first, err := store.createSession("alice", authz.AuthResult{})
	require.NoError(t, err)
	firstToken := first.Token

	// Verify first session is valid.
	require.NotNil(t, store.validateToken(firstToken), "first session must be valid initially")

	// Create second session for the same user.
	second, err := store.createSession("alice", authz.AuthResult{})
	require.NoError(t, err)

	// First token must now be invalid.
	assert.Nil(t, store.validateToken(firstToken),
		"previous session token must be invalidated after new session creation")

	// Second token must be valid.
	assert.NotNil(t, store.validateToken(second.Token),
		"new session token must be valid")

	// Tokens must be different.
	assert.NotEqual(t, firstToken, second.Token,
		"new session must have a different token")
}

// TestBasicAuthForJSONAPI verifies that authMiddleware accepts Basic Auth for
// API requests when no session cookie is present.
// VALIDATES: AC-12 (JSON API with Basic Auth)
// PREVENTS: API clients being forced to use cookie-based sessions.
func TestBasicAuthForJSONAPI(t *testing.T) {
	store := NewSessionStore(nil)
	users := testUsers(t)
	handler := authMiddleware(store, &authz.LocalAuthenticator{Users: users}, okHandler())

	tests := []struct {
		name       string
		username   string
		password   string
		wantStatus int
	}{
		{
			name:       "valid basic auth credentials",
			username:   "alice",
			password:   "testpass",
			wantStatus: http.StatusOK,
		},
		{
			name:       "invalid basic auth password",
			username:   "alice",
			password:   "wrongpass",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "unknown basic auth user",
			username:   "unknown",
			password:   "testpass",
			wantStatus: http.StatusUnauthorized,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/status", http.NoBody)
			req.Header.Set("Accept", "application/json")
			req.Header.Set("Authorization", "Basic "+
				base64.StdEncoding.EncodeToString([]byte(tt.username+":"+tt.password)))

			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			assert.Equal(t, tt.wantStatus, rec.Code)
			if tt.wantStatus == http.StatusUnauthorized {
				assert.Equal(t, webBasicChallenge, rec.Header().Get("WWW-Authenticate"))
			}
		})
	}
}

// VALIDATES: web auth passes HTTP remote address into the shared authenticator request.
// PREVENTS: AAA backends seeing empty rem_addr for browser/API logins.
func TestAuthMiddlewarePassesRemoteAddrToAuthenticator(t *testing.T) {
	store := NewSessionStore(nil)
	authenticator := &recordingAuthenticator{
		result: authz.AuthResult{Authenticated: true, Source: "test"},
	}

	handler := authMiddleware(store, authenticator, okHandler())

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/status", http.NoBody)
	req.RemoteAddr = "198.51.100.10:4444"
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Basic "+
		base64.StdEncoding.EncodeToString([]byte("alice:testpass")))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "alice", authenticator.request.Username)
	assert.Equal(t, "testpass", authenticator.request.Password)
	assert.Equal(t, "198.51.100.10:4444", authenticator.request.RemoteAddr)
}

// VALIDATES: the web Basic-auth path never sets AuthRequest.Local, so the shared
// authenticator always treats web logins as remote (hash-as-token disabled).
// PREVENTS: a loopback reverse-proxy web request accidentally enabling
// hash-as-token.
func TestWebBasicAuthNeverSetsLocal(t *testing.T) {
	store := NewSessionStore(nil)
	authenticator := &recordingAuthenticator{
		result: authz.AuthResult{Authenticated: true, Source: "test"},
	}
	handler := authMiddleware(store, authenticator, okHandler())

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/status", http.NoBody)
	req.RemoteAddr = "127.0.0.1:5555" // even from loopback, web must stay remote
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Basic "+
		base64.StdEncoding.EncodeToString([]byte("alice:testpass")))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	assert.False(t, authenticator.request.Local,
		"web auth must never set Local (hash-as-token must stay disabled for web)")
}

// VALIDATES: AC-1 — presenting a user's stored bcrypt hash as the Basic-auth
// password over web is rejected; the real plaintext still authenticates.
// PREVENTS: a leaked config backup being replayed as a web credential.
func TestWebBasicAuthRejectsHashAsToken(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("testpass"), bcrypt.MinCost)
	require.NoError(t, err)
	users := []authz.UserConfig{{Name: "alice", Hash: string(hash)}}

	store := NewSessionStore(nil)
	handler := authMiddleware(store, &authz.LocalAuthenticator{Users: users}, okHandler())

	basic := func(user, pass string) int {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/status", http.NoBody)
		req.RemoteAddr = "127.0.0.1:5555"
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Authorization", "Basic "+
			base64.StdEncoding.EncodeToString([]byte(user+":"+pass)))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}

	assert.Equal(t, http.StatusUnauthorized, basic("alice", string(hash)),
		"the stored hash must be rejected as a web credential")
	assert.Equal(t, http.StatusOK, basic("alice", "testpass"),
		"the real plaintext password must still authenticate over web")
}

// TestSecurityHeaders verifies that authenticated responses include all required
// security headers.
// VALIDATES: AC-13 (security headers)
// PREVENTS: clickjacking, MIME sniffing, protocol downgrade, caching of sensitive data.
func TestSecurityHeaders(t *testing.T) {
	store := NewSessionStore(nil)
	users := testUsers(t)

	session, err := store.createSession("alice", authz.AuthResult{})
	require.NoError(t, err)

	handler := authMiddleware(store, &authz.LocalAuthenticator{Users: users}, okHandler())

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	req.AddCookie(&http.Cookie{Name: "ze-session", Value: session.Token})

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code, "authenticated request must succeed")

	expectedHeaders := map[string]string{
		"X-Frame-Options":           "DENY",
		"X-Content-Type-Options":    "nosniff",
		"Content-Security-Policy":   "default-src 'self'; script-src 'self'; style-src 'self'",
		"Strict-Transport-Security": "max-age=63072000; includeSubDomains",
		"Cache-Control":             "no-store",
	}

	for header, expected := range expectedHeaders {
		actual := rec.Header().Get(header)
		assert.Equal(t, expected, actual, "header %s must be set correctly", header)
	}

	zeVer := rec.Header().Get("X-Ze-Version")
	assert.NotEmpty(t, zeVer, "X-Ze-Version header must be present")
	assert.Contains(t, zeVer, "ze/", "X-Ze-Version must start with ze/ prefix")
}

// TestLoginHandler verifies that the login endpoint creates sessions for valid
// credentials and redirects invalid ones back to /login with failed=1.
// VALIDATES: AC-3 (session created on login), AC-4, AC-23 (invalid credentials redirected)
// PREVENTS: unauthenticated session creation, missing Set-Cookie on login.
func TestLoginHandler(t *testing.T) {
	users := testUsers(t)
	// The store answers from the same list the authenticator does, as the hub
	// wires it: a session the local backend grants is checked against the local
	// backend's own users on every later request.
	store := NewSessionStore(func() ([]authz.UserConfig, error) { return users, nil })
	handler := loginHandler(store, &authz.LocalAuthenticator{Users: users})

	t.Run("valid credentials set session cookie", func(t *testing.T) {
		form := url.Values{
			"username": {"alice"},
			"password": {"testpass"},
		}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/login", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		// Login redirects to "/" on success.
		assert.Equal(t, http.StatusSeeOther, rec.Code)

		// Response must include a Set-Cookie header with ze-session.
		cookies := rec.Result().Cookies() //nolint:bodyclose // httptest recorder, no body to close
		var sessionCookie *http.Cookie
		for _, c := range cookies {
			if c.Name == "ze-session" {
				sessionCookie = c
				break
			}
		}
		require.NotNil(t, sessionCookie, "response must include ze-session cookie")
		assert.Len(t, sessionCookie.Value, 64, "session token must be 64 hex chars")
		assert.True(t, sessionCookie.HttpOnly, "cookie must be HttpOnly")
		assert.True(t, sessionCookie.Secure, "cookie must be Secure")
		assert.Equal(t, http.SameSiteStrictMode, sessionCookie.SameSite, "cookie must be SameSite=Strict")

		// Token must be valid in the store.
		assert.NotNil(t, store.validateToken(sessionCookie.Value),
			"session token from cookie must be valid in store")
	})

	t.Run("invalid credentials redirect to login with failed=1", func(t *testing.T) {
		form := url.Values{
			"username": {"alice"},
			"password": {"wrongpass"},
		}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/login", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusSeeOther, rec.Code)
		assert.Equal(t, "/login?return_to=%2F&failed=1", rec.Header().Get("Location"))

		// No session cookie should be set on failure.
		cookies := rec.Result().Cookies() //nolint:bodyclose // httptest recorder, no body to close
		for _, c := range cookies {
			assert.NotEqual(t, "ze-session", c.Name,
				"failed login must not set session cookie")
		}
	})

	// PREVENTS: the open redirect of CodeQL go/unvalidated-url-redirection
	// alert 571. return_to=/%09/evil.example passed a same-origin check that
	// read only two bytes; url.Parse refused the tab so http.Redirect emitted
	// it uncleaned, and a browser drops the tab and reads "//evil.example".
	// "/./\host" was cleaned by http.Redirect into "/\host", read the same way.
	t.Run("valid credentials never redirect off-site", func(t *testing.T) {
		cases := []struct {
			name    string
			encoded string
			want    string
		}{
			{"tab after leading slash", "/%09/evil.example", "/"},
			{"newline after leading slash", "/%0A/evil.example", "/"},
			{"carriage return after leading slash", "/%0D/evil.example", "/"},
			{"DEL byte", "/%7F/evil.example", "/"},
			{"dot then backslash", "/./%5Cevil.example", "/"},
			{"dot-dot then backslash", "/show/../%5Cevil.example", "/"},
			{"legitimate path with query kept", "/show/bgp/?tab=peers", "/show/bgp/?tab=peers"},
		}
		for _, tc := range cases {
			for _, htmx := range []bool{false, true} {
				name := tc.name
				if htmx {
					name = "htmx " + tc.name
				}
				t.Run(name, func(t *testing.T) {
					body := "username=alice&password=testpass&return_to=" + tc.encoded
					req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/login", strings.NewReader(body))
					req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
					if htmx {
						req.Header.Set("HX-Request", htmxRequestTrue)
					}
					rec := httptest.NewRecorder()
					handler.ServeHTTP(rec, req)

					if htmx {
						assert.Equal(t, http.StatusOK, rec.Code)
						assert.Equal(t, tc.want, rec.Header().Get("HX-Redirect"))
						return
					}
					assert.Equal(t, http.StatusSeeOther, rec.Code)
					assert.Equal(t, tc.want, rec.Header().Get("Location"))
				})
			}
		}
	})

	t.Run("GET method not allowed", func(t *testing.T) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/login", http.NoBody)

		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusMethodNotAllowed, rec.Code)
	})
}

// VALIDATES: AC-16 -- Web failed login emits an audit record with source IP and attempted user.
// PREVENTS: Browser login failures being visible only in web logs.
func TestLoginHandlerAuthFailureAuditRecord(t *testing.T) {
	store := NewSessionStore(nil)
	users := testUsers(t)
	recorder, err := audit.NewMemory(100)
	require.NoError(t, err)
	handler := LoginHandlerWithAudit(store, &authz.LocalAuthenticator{Users: users}, recorder)
	form := url.Values{"username": {"alice"}, "password": {"wrongpass"}}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = "192.0.2.10:4444"
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusSeeOther, rec.Code)
	assert.Equal(t, "/login?return_to=%2F&failed=1", rec.Header().Get("Location"))
	entries := recorder.Query(audit.Filter{Action: audit.ActionAuthFail})
	require.Len(t, entries, 1)
	assert.Equal(t, "alice", entries[0].Actor)
	assert.Equal(t, "192.0.2.10:4444", entries[0].RemoteAddr)
	assert.Equal(t, audit.Web, entries[0].Surface)
	assert.Equal(t, audit.OutcomeDenied, entries[0].Outcome)
}

// TestInvalidateSessionIsTokenScoped verifies that invalidation removes exactly
// the session it is given, never whichever session the user holds now.
// PREVENTS: a superseded session invalidating its successor. Invalidation used
// to delete s.users[username], so a stale token reaching the expiry or
// revocation branch destroyed the session a later login had created.
func TestInvalidateSessionIsTokenScoped(t *testing.T) {
	store := NewSessionStore(nil)

	first, err := store.createSession("alice", authz.AuthResult{})
	require.NoError(t, err)
	second, err := store.createSession("alice", authz.AuthResult{})
	require.NoError(t, err)
	require.NotNil(t, store.validateToken(second.Token), "the newer session must be valid to start with")

	store.invalidateSession(first)

	assert.NotNil(t, store.validateToken(second.Token),
		"invalidating a superseded session must leave the current one alone")

	store.invalidateSession(second)

	assert.Nil(t, store.validateToken(second.Token),
		"invalidating the current session must remove it")

	// A session for a user the store has never heard of is a no-op, not a panic.
	store.invalidateSession(&webSession{Username: "nonexistent", Token: "deadbeef"})
}

// authenticatedHeaders drives one authenticated request through the web
// authentication middleware and answers the response headers it carried.
func authenticatedHeaders(t *testing.T) http.Header {
	t.Helper()

	store := NewSessionStore(nil)
	session, err := store.createSession("alice", authz.AuthResult{})
	require.NoError(t, err)

	handler := authMiddleware(store, &authz.LocalAuthenticator{Users: testUsers(t)}, okHandler())

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	req.AddCookie(&http.Cookie{Name: "ze-session", Value: session.Token})

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, "authenticated request must succeed")

	return rec.Header()
}

// TestWebVersionHeaderSuppressed verifies that `hide-version true` keeps the
// build banner off an authenticated web response, and that every other security
// header still reaches the browser.
//
// VALIDATES: AC-1 (web omits X-Ze-Version when hidden), AC-4 (the other
// security headers survive suppression), AC-5 (no Server banner replaces it).
// PREVENTS: a hardened box still publishing its exact build, and a guard that
// takes the other headers down with the version.
func TestWebVersionHeaderSuppressed(t *testing.T) {
	t.Setenv("ze.hide-version", "true")
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	headers := authenticatedHeaders(t)

	assert.Empty(t, headers.Get("X-Ze-Version"), "X-Ze-Version must be absent when hide-version is true")
	assert.Empty(t, headers.Get("Server"), "Ze must send no Server banner")

	survivors := map[string]string{
		"X-Frame-Options":           "DENY",
		"X-Content-Type-Options":    "nosniff",
		"Content-Security-Policy":   "default-src 'self'; script-src 'self'; style-src 'self'",
		"Strict-Transport-Security": "max-age=63072000; includeSubDomains",
		"Cache-Control":             "no-store",
	}
	for name, want := range survivors {
		assert.Equal(t, want, headers.Get(name), "header %s must survive version suppression", name)
	}
}

// TestVersionHeaderPresentByDefault verifies that a box which says nothing
// about hide-version keeps today's behavior: the banner is on the response.
//
// VALIDATES: AC-3 (default web response carries X-Ze-Version unchanged),
// AC-5 (no Server banner).
// PREVENTS: the opt-in hardening becoming the default and breaking a client
// that reads the version header.
func TestVersionHeaderPresentByDefault(t *testing.T) {
	t.Setenv("ze.hide-version", "")
	env.ResetCache()
	t.Cleanup(env.ResetCache)

	headers := authenticatedHeaders(t)

	assert.Contains(t, headers.Get("X-Ze-Version"), "ze/", "X-Ze-Version must carry the banner by default")
	assert.Empty(t, headers.Get("Server"), "Ze must send no Server banner")
}

// TestWebLoginsNameTheWebChannel drives both web login paths, the login form
// and Basic auth, into a recording authenticator.
//
// VALIDATES: every web login hands the AAA chain Service "web", which RADIUS
// sends as NAS-Port-Id and TACACS+ as the port field.
// PREVENTS: a web login reported to the AAA server as an SSH login, or as one
// with no channel at all.
func TestWebLoginsNameTheWebChannel(t *testing.T) {
	t.Run("login form", func(t *testing.T) {
		authenticator := &recordingAuthenticator{err: authz.ErrAuthRejected}
		handler := loginHandler(NewSessionStore(nil), authenticator)
		form := url.Values{"username": {"alice"}, "password": {"testpass"}}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/login", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

		handler.ServeHTTP(httptest.NewRecorder(), req)

		assert.Equal(t, "alice", authenticator.request.Username)
		assert.Equal(t, "web", authenticator.request.Service)
	})
	t.Run("basic auth", func(t *testing.T) {
		authenticator := &recordingAuthenticator{
			result: authz.AuthResult{Authenticated: true, Source: "test"},
		}
		handler := authMiddleware(NewSessionStore(nil), authenticator, okHandler())
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/status", http.NoBody)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Authorization", "Basic "+
			base64.StdEncoding.EncodeToString([]byte("alice:testpass")))

		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "web", authenticator.request.Service)
	})
}

// VALIDATES: AC-13 -- removing "web" from a login-service set on reload
// immediately revokes existing web session cookies (redirecting to /login) for
// both local sessions (even when UserGeneration is unchanged) and remote
// sessions carrying a LoginSet (without consulting the local user list), while
// a local recovery session stays valid and a remote session spoofing
// ReservedRecoveryProfile is refused.
// PREVENTS: open web cookies surviving a login-service set edit, or remote web
// sessions being checked against the local user list.
func TestValidateTokenRefusesWithdrawnWebService(t *testing.T) {
	t.Cleanup(func() { aaa.SetAcceptedLoginSets(nil) })

	serveWithCookie := func(handler http.Handler, token string) int {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
		req.AddCookie(&http.Cookie{Name: "ze-session", Value: token})
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec.Code
	}

	t.Run("local session revoked when web removed from login-service set", func(t *testing.T) {
		const setName = "web-set"
		users := []authz.UserConfig{
			{Name: "alice", LoginSet: setName, UserGeneration: 1},
		}
		aaa.SetAcceptedLoginSets(map[string][]string{
			setName: {loginServiceWeb, "ssh"},
		})

		store := NewSessionStore(func() ([]authz.UserConfig, error) { return users, nil })
		session, err := store.createSession("alice", authz.AuthResult{
			Authenticated:  true,
			Source:         aaa.SourceLocal,
			LoginSet:       setName,
			UserGeneration: 1,
		})
		require.NoError(t, err)

		handler := authMiddleware(store, &recordingAuthenticator{err: authz.ErrAuthRejected}, okHandler())
		assert.Equal(t, http.StatusOK, serveWithCookie(handler, session.Token),
			"cookie must be accepted while the login-service set includes web")

		// Reload edits the set definition without modifying the user entry or UserGeneration.
		aaa.SetAcceptedLoginSets(map[string][]string{
			setName: {"ssh"},
		})

		assert.Equal(t, http.StatusSeeOther, serveWithCookie(handler, session.Token),
			"AC-13: cookie must redirect to /login once web is removed from the login-service set")
		assert.Nil(t, store.validateToken(session.Token),
			"revoked session must be deleted from the session store")
	})

	t.Run("remote session revoked without reading local user list", func(t *testing.T) {
		const setName = "remote-web"
		localReads := 0
		store := NewSessionStore(func() ([]authz.UserConfig, error) {
			localReads++
			return nil, errors.New("remote session must not consult local user list")
		})
		aaa.SetAcceptedLoginSets(map[string][]string{
			setName: {loginServiceWeb},
		})

		session, err := store.createSession("tacacs-op", authz.AuthResult{
			Authenticated: true,
			Source:        "tacacs",
			LoginSet:      setName,
		})
		require.NoError(t, err)

		handler := authMiddleware(store, &recordingAuthenticator{err: authz.ErrAuthRejected}, okHandler())
		assert.Equal(t, http.StatusOK, serveWithCookie(handler, session.Token),
			"remote cookie must be accepted while its login-service set includes web")
		assert.Equal(t, 0, localReads, "remote session validation must never read the local user list")

		aaa.SetAcceptedLoginSets(map[string][]string{
			setName: {"ssh"},
		})

		assert.Equal(t, http.StatusSeeOther, serveWithCookie(handler, session.Token),
			"AC-13: remote cookie must redirect to /login once web is removed from its login-service set")
		assert.Equal(t, 0, localReads, "remote session revocation must never read the local user list")
		assert.Nil(t, store.validateToken(session.Token),
			"revoked remote session must be deleted from the session store")
	})

	t.Run("local recovery session stays valid while remote spoof is refused", func(t *testing.T) {
		const emptySet = "empty-set"
		users := []authz.UserConfig{
			{
				Name:           "admin",
				Profiles:       []string{aaa.ReservedRecoveryProfile},
				LoginSet:       emptySet,
				UserGeneration: 1,
			},
		}
		aaa.SetAcceptedLoginSets(map[string][]string{
			emptySet: {},
		})

		store := NewSessionStore(func() ([]authz.UserConfig, error) { return users, nil })
		recoverySession, err := store.createSession("admin", authz.AuthResult{
			Authenticated:  true,
			Source:         aaa.SourceLocal,
			Profiles:       []string{aaa.ReservedRecoveryProfile},
			LoginSet:       emptySet,
			UserGeneration: 1,
		})
		require.NoError(t, err)

		remoteSpoof, err := store.createSession("remote-spoof", authz.AuthResult{
			Authenticated: true,
			Source:        "tacacs",
			Profiles:      []string{aaa.ReservedRecoveryProfile},
			LoginSet:      emptySet,
		})
		require.NoError(t, err)

		handler := authMiddleware(store, &recordingAuthenticator{err: authz.ErrAuthRejected}, okHandler())
		assert.Equal(t, http.StatusOK, serveWithCookie(handler, recoverySession.Token),
			"OD-2: local recovery session must remain valid even when login sets exclude web")
		assert.Equal(t, http.StatusSeeOther, serveWithCookie(handler, remoteSpoof.Token),
			"remote session carrying ReservedRecoveryProfile must not bypass the login-service check")
	})
}

// VALIDATES: AC-18 -- the registered web login-service name matches the exact
// wire value ("web") sent in AuthRequest.Service to TACACS+ port and RADIUS
// NAS-Port-Id.
// PREVENTS: a registry rename drifting away from the TACACS+/RADIUS wire value.
func TestRegisteredNamesMatchWireValues(t *testing.T) {
	assert.Equal(t, "web", loginServiceWeb)
	assert.Equal(t, authServiceWeb, loginServiceWeb)
	assert.True(t, loginservice.Registered(loginServiceWeb), "web must be registered in loginservice at init")
	assert.True(t, slices.Contains(loginservice.Names(), "web"), "loginservice.Names must include web")
}

// TestWebLoginPageNeedsNoSessionAndChecksReturnTo verifies GET /login behavior
// (AC-26) and HTMX HX-Current-URL return_to handling in AuthMiddlewareWithAudit.
func TestWebLoginPageNeedsNoSessionAndChecksReturnTo(t *testing.T) {
	renderer, err := newHubRenderer()
	require.NoError(t, err)
	users := testUsers(t)
	localUsers := func() ([]authz.UserConfig, error) { return users, nil }
	store := NewSessionStore(localUsers)
	session, err := store.createSession("alice", authz.AuthResult{Authenticated: true, Source: aaa.SourceLocal})
	require.NoError(t, err)

	loginPage := serverHandler(LoginPageHandler(renderer))

	t.Run("GET /login answers 200 with no redirect or cookie, with or without valid session", func(t *testing.T) {
		for _, withCookie := range []bool{false, true} {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/login?return_to=%2Fshow%2Fbgp%2F", http.NoBody)
			if withCookie {
				req.AddCookie(&http.Cookie{Name: webSessionCookieName, Value: session.Token})
			}
			rec := httptest.NewRecorder()
			loginPage.ServeHTTP(rec, req)

			assert.Equal(t, http.StatusOK, rec.Code)
			assert.Empty(t, rec.Header().Get("Location"))
			assert.Empty(t, rec.Header().Get("Set-Cookie"))
			assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
			assert.Contains(t, rec.Body.String(), `action="/login"`)
			assert.Contains(t, rec.Body.String(), `name="return_to" value="/show/bgp/"`)
			assert.NotContains(t, rec.Body.String(), `class="login-error"`)
		}
	})

	t.Run("GET /login checks return_to query parameter", func(t *testing.T) {
		cases := []struct {
			name   string
			raw    string
			wantTo string
		}{
			{"same-origin path kept", "/show/bgp/?tab=1", "/show/bgp/?tab=1"},
			{"absolute url becomes root", "https://evil.example/show/", "/"},
			{"scheme-relative becomes root", "//evil.example/show/", "/"},
			{"backslash form becomes root", `/\evil.example/show/`, "/"},
			{"empty becomes root", "", "/"},
			{"login path becomes root", "/login", "/"},
			{"login with query becomes root", "/login?failed=1", "/"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				target := "/login"
				if tc.raw != "" {
					target = "/login?return_to=" + url.QueryEscape(tc.raw)
				}
				req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)
				rec := httptest.NewRecorder()
				loginPage.ServeHTTP(rec, req)

				assert.Equal(t, http.StatusOK, rec.Code)
				assert.Contains(t, rec.Body.String(), `name="return_to" value="`+tc.wantTo+`"`)
			})
		}
	})

	t.Run("GET /login?failed=1 renders the fixed refusal notice", func(t *testing.T) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/login?return_to=%2Fshow%2F&failed=1", http.NoBody)
		rec := httptest.NewRecorder()
		loginPage.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), `<div class="login-error">Invalid username or password.</div>`)
	})

	t.Run("htmx middleware reads return_to from HX-Current-URL", func(t *testing.T) {
		mw := AuthMiddlewareWithAudit(store, &authz.LocalAuthenticator{Users: users}, okHandler(), nil)
		cases := []struct {
			name       string
			currentURL string
			wantHeader string
		}{
			{"page url path and query kept", "https://router.example/show/bgp/?view=table#top", "/login?return_to=%2Fshow%2Fbgp%2F%3Fview%3Dtable"},
			{"other host keeps only path", "https://other.example/show/system/", "/login?return_to=%2Fshow%2Fsystem%2F"},
			{"absent header gives root", "", "/login?return_to=%2F"},
			{"host with no path gives root", "https://router.example", "/login?return_to=%2F"},
			{"scheme-relative gives root", "//evil.example/show/", "/login?return_to=%2F"},
			{"login page gives root", "https://router.example/login?failed=1", "/login?return_to=%2F"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/fragment/detail?path=bgp", http.NoBody)
				req.Header.Set("HX-Request", htmxRequestTrue)
				if tc.currentURL != "" {
					req.Header.Set("HX-Current-URL", tc.currentURL)
				}
				rec := httptest.NewRecorder()
				mw.ServeHTTP(rec, req)

				assert.Equal(t, http.StatusOK, rec.Code)
				assert.Equal(t, tc.wantHeader, rec.Header().Get("HX-Redirect"))
			})
		}
	})
}

// TestSignOutEndsSession verifies POST /logout invalidates the caller's session
// in SessionStore, clears the session cookie, and redirects to /login (with
// HX-Redirect for HTMX), while rejecting non-POST and ignoring Basic Auth.
func TestSignOutEndsSession(t *testing.T) {
	users := testUsers(t)
	store := NewSessionStore(func() ([]authz.UserConfig, error) { return users, nil })
	auth := &authz.LocalAuthenticator{Users: users}

	renderer, err := newHubRenderer()
	require.NoError(t, err)
	schema, err := config.YANGSchema()
	require.NoError(t, err)

	authWrap := func(h http.Handler) http.Handler {
		return AuthMiddlewareWithAudit(store, auth, h, nil)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /login", LoginHandlerWithAudit(store, auth, nil))
	mux.Handle("POST /logout", authWrap(RequireSameOrigin(LogoutHandler(store))))
	mux.Handle("/", authWrap(HandleFragment(renderer, schema, config.NewTree(), nil, false, nil)))

	form := url.Values{"username": {"alice"}, "password": {"testpass"}, "return_to": {"/show/"}}
	loginReq := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/login", strings.NewReader(form.Encode()))
	loginReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	loginRec := httptest.NewRecorder()
	mux.ServeHTTP(loginRec, loginReq)
	require.Equal(t, http.StatusSeeOther, loginRec.Code)

	cookies := loginRec.Result().Cookies()
	require.Len(t, cookies, 1)
	sessionCookie := cookies[0]

	// Authenticated request with session cookie succeeds and draws Sign out.
	getReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/show/", http.NoBody)
	getReq.AddCookie(sessionCookie)
	getRec := httptest.NewRecorder()
	mux.ServeHTTP(getRec, getReq)
	require.Equal(t, http.StatusOK, getRec.Code)
	assert.Contains(t, getRec.Body.String(), `action="/logout"`)
	assert.Contains(t, getRec.Body.String(), `Sign out`)

	// Non-POST on LogoutHandler directly returns 405 Method Not Allowed.
	getLogoutReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/logout", http.NoBody)
	getLogoutRec := httptest.NewRecorder()
	LogoutHandler(store).ServeHTTP(getLogoutRec, getLogoutReq)
	assert.Equal(t, http.StatusMethodNotAllowed, getLogoutRec.Code)

	// Basic Auth POST /logout ends nothing and clears no cookie.
	basicReq := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/logout", http.NoBody)
	basicReq.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("alice:testpass")))
	basicReq.Header.Set("Origin", "https://example.com")
	basicReq.Host = "example.com"
	basicRec := httptest.NewRecorder()
	mux.ServeHTTP(basicRec, basicReq)
	require.Equal(t, http.StatusSeeOther, basicRec.Code)
	assert.Equal(t, "/login", basicRec.Header().Get("Location"))
	assert.Empty(t, basicRec.Result().Cookies())
	assert.NotNil(t, store.validateToken(sessionCookie.Value), "Basic Auth logout must not invalidate cookie sessions")

	// Session-cookie POST /logout ends the session and clears the cookie.
	logoutReq := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/logout", http.NoBody)
	logoutReq.AddCookie(sessionCookie)
	logoutReq.Header.Set("Origin", "https://example.com")
	logoutReq.Host = "example.com"
	logoutRec := httptest.NewRecorder()
	mux.ServeHTTP(logoutRec, logoutReq)
	require.Equal(t, http.StatusSeeOther, logoutRec.Code)
	assert.Equal(t, "/login", logoutRec.Header().Get("Location"))
	cleared := logoutRec.Result().Cookies()
	require.Len(t, cleared, 1)
	assert.Equal(t, sessionCookie.Name, cleared[0].Name)
	assert.Less(t, cleared[0].MaxAge, 0)
	assert.Nil(t, store.validateToken(sessionCookie.Value), "session must be invalidated after POST /logout")

	// Old cookie no longer opens a page.
	afterReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/show/", http.NoBody)
	afterReq.AddCookie(sessionCookie)
	afterRec := httptest.NewRecorder()
	mux.ServeHTTP(afterRec, afterReq)
	assert.Equal(t, http.StatusSeeOther, afterRec.Code)
	assert.Contains(t, afterRec.Header().Get("Location"), "/login")

	// HTMX POST /logout returns 200 with HX-Redirect: /login.
	session2, err := store.createSession("alice", authz.AuthResult{})
	require.NoError(t, err)
	htmxReq := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/logout", http.NoBody)
	htmxReq.AddCookie(&http.Cookie{Name: store.cookieName(), Value: session2.Token})
	htmxReq.Header.Set("Origin", "https://example.com")
	htmxReq.Host = "example.com"
	htmxReq.Header.Set("HX-Request", htmxRequestTrue)
	htmxRec := httptest.NewRecorder()
	mux.ServeHTTP(htmxRec, htmxReq)
	require.Equal(t, http.StatusOK, htmxRec.Code)
	assert.Equal(t, "/login", htmxRec.Header().Get("HX-Redirect"))
	assert.Nil(t, store.validateToken(session2.Token))
}

// TestSignOutHiddenWhenInsecure verifies the Sign out entry is absent across
// shells under --insecure-web and under Basic Auth, and shown only for a valid
// cookie session.
func TestSignOutHiddenWhenInsecure(t *testing.T) {
	renderer, err := newHubRenderer()
	require.NoError(t, err)
	schema, err := config.YANGSchema()
	require.NoError(t, err)

	registerProbeService(t, PortalService{Key: "signout-probe", Title: "Probe", Path: "/probe/"})

	insecureShells := []struct {
		name    string
		handler http.Handler
		path    string
	}{
		{"YANG editor", InsecureMiddleware(HandleFragment(renderer, schema, config.NewTree(), nil, true, nil)), "/show/"},
		{"Workbench", InsecureMiddleware(HandleWorkbench(renderer, schema, config.NewTree(), nil, true)), "/show/"},
		{"Admin", InsecureMiddleware(HandleAdminView(renderer, StaticCommandTree(testCommandTree()))), "/admin/peer/"},
		{"CLI", InsecureMiddleware(HandleCLIPageHTTP(renderer, true, nil)), "/cli"},
		{"Portal", InsecureMiddleware(HandlePortal(renderer, UIModeFinder)), "/portal/signout-probe"},
	}
	for _, sh := range insecureShells {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, sh.path, http.NoBody)
		rec := httptest.NewRecorder()
		sh.handler.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code, sh.name)
		assert.NotContains(t, rec.Body.String(), `action="/logout"`, sh.name)
		assert.NotContains(t, rec.Body.String(), `Sign out`, sh.name)
	}

	store := NewSessionStore(nil)
	users := testUsers(t)
	auth := &authz.LocalAuthenticator{Users: users}
	protected := authMiddleware(store, auth, HandleFragment(renderer, schema, config.NewTree(), nil, false, nil))

	basicReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/show/", http.NoBody)
	basicReq.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("alice:testpass")))
	basicRec := httptest.NewRecorder()
	protected.ServeHTTP(basicRec, basicReq)
	require.Equal(t, http.StatusOK, basicRec.Code)
	assert.NotContains(t, basicRec.Body.String(), `action="/logout"`)
	assert.NotContains(t, basicRec.Body.String(), `Sign out`)

	session, err := store.createSession("alice", authz.AuthResult{})
	require.NoError(t, err)
	cookieReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/show/", http.NoBody)
	cookieReq.AddCookie(&http.Cookie{Name: store.cookieName(), Value: session.Token})
	cookieRec := httptest.NewRecorder()
	protected.ServeHTTP(cookieRec, cookieReq)
	require.Equal(t, http.StatusOK, cookieRec.Code)
	assert.Contains(t, cookieRec.Body.String(), `action="/logout"`)
	assert.Contains(t, cookieRec.Body.String(), `Sign out`)
}

// TestRequestLoginStillValid verifies RequestLoginStillValid across cookie
// sessions (sign-out, local user removal/rotation), Basic Auth (local user,
// remote with login-set, remote without login-set), and uncheckable paths.
func TestRequestLoginStillValid(t *testing.T) {
	require.True(t, loginservice.Registered(loginServiceWeb))

	localUser := aaa.UserCredential{
		Name:           "alice",
		UserGeneration: 11,
		LoginSet:       "web-only",
	}
	liveLocal := []aaa.UserCredential{localUser}
	store := NewSessionStore(func() ([]authz.UserConfig, error) {
		return slices.Clone(liveLocal), nil
	})
	aaa.SetAcceptedLoginSets(map[string][]string{"web-only": {loginServiceWeb}})
	t.Cleanup(func() { aaa.SetAcceptedLoginSets(nil) })

	var capturedValidity func() LoginValidity
	capture := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			capturedValidity = func() LoginValidity { return RequestLoginStillValid(r) }
			next.ServeHTTP(w, r)
		})
	}

	// 1. Cookie session: valid -> invalidated on sign-out, valid -> invalidated on local removal/rotation.
	session, err := store.createSession("alice", authz.AuthResult{
		Authenticated:  true,
		Source:         aaa.SourceLocal,
		UserGeneration: 11,
		LoginSet:       "web-only",
	})
	require.NoError(t, err)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	req.AddCookie(&http.Cookie{Name: store.cookieName(), Value: session.Token})
	rec := httptest.NewRecorder()
	authMiddleware(store, &recordingAuthenticator{}, capture(okHandler())).ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, LoginValidityValid, capturedValidity())

	store.invalidateSession(session)
	assert.Equal(t, LoginValidityInvalid, capturedValidity())

	session2, err := store.createSession("alice", authz.AuthResult{
		Authenticated:  true,
		Source:         aaa.SourceLocal,
		UserGeneration: 11,
		LoginSet:       "web-only",
	})
	require.NoError(t, err)
	req2 := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	req2.AddCookie(&http.Cookie{Name: store.cookieName(), Value: session2.Token})
	rec2 := httptest.NewRecorder()
	authMiddleware(store, &recordingAuthenticator{}, capture(okHandler())).ServeHTTP(rec2, req2)
	require.Equal(t, http.StatusOK, rec2.Code)
	assert.Equal(t, LoginValidityValid, capturedValidity())

	liveLocal = []aaa.UserCredential{{Name: "alice", UserGeneration: 12, LoginSet: "web-only"}}
	assert.Equal(t, LoginValidityInvalid, capturedValidity(), "generation rotation must invalidate cookie check")

	// Reset local user generation back to 11.
	liveLocal = []aaa.UserCredential{localUser}

	// 2. Basic Auth local user: valid -> removed/rotated -> invalid.
	localAuth := &recordingAuthenticator{result: aaa.AuthResult{
		Authenticated:  true,
		Source:         aaa.SourceLocal,
		UserGeneration: 11,
		LoginSet:       "web-only",
	}}
	basicReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	basicReq.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("alice:pass")))
	basicRec := httptest.NewRecorder()
	authMiddleware(store, localAuth, capture(okHandler())).ServeHTTP(basicRec, basicReq)
	require.Equal(t, http.StatusOK, basicRec.Code)
	assert.Equal(t, LoginValidityValid, capturedValidity())

	liveLocal = nil
	assert.Equal(t, LoginValidityInvalid, capturedValidity(), "local user removal must invalidate Basic Auth login")
	liveLocal = []aaa.UserCredential{localUser}

	// 3. Basic Auth remote user with login set: valid -> login set changed -> invalid.
	remoteWithSet := &recordingAuthenticator{result: aaa.AuthResult{
		Authenticated: true,
		Source:        "tacacs",
		LoginSet:      "web-only",
	}}
	remoteReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	remoteReq.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("bob:pass")))
	remoteRec := httptest.NewRecorder()
	authMiddleware(store, remoteWithSet, capture(okHandler())).ServeHTTP(remoteRec, remoteReq)
	require.Equal(t, http.StatusOK, remoteRec.Code)
	assert.Equal(t, LoginValidityValid, capturedValidity())

	aaa.SetAcceptedLoginSets(map[string][]string{"web-only": {"ssh"}})
	assert.Equal(t, LoginValidityInvalid, capturedValidity(), "login-set removal must invalidate remote Basic Auth with login set")

	// 4. Basic Auth remote user with no login set -> uncheckable.
	remoteNoSet := &recordingAuthenticator{result: aaa.AuthResult{
		Authenticated: true,
		Source:        "tacacs",
	}}
	remoteNoSetReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	remoteNoSetReq.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("bob:pass")))
	remoteNoSetRec := httptest.NewRecorder()
	authMiddleware(store, remoteNoSet, capture(okHandler())).ServeHTTP(remoteNoSetRec, remoteNoSetReq)
	require.Equal(t, http.StatusOK, remoteNoSetRec.Code)
	assert.Equal(t, LoginValidityUncheckable, capturedValidity())

	// 5. InsecureMiddleware / AccountMiddleware -> uncheckable.
	insecureReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	insecureRec := httptest.NewRecorder()
	InsecureMiddleware(capture(okHandler())).ServeHTTP(insecureRec, insecureReq)
	require.Equal(t, http.StatusOK, insecureRec.Code)
	assert.Equal(t, LoginValidityUncheckable, capturedValidity())

	acctReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	acctRec := httptest.NewRecorder()
	AccountMiddleware("operator", capture(okHandler())).ServeHTTP(acctRec, acctReq)
	require.Equal(t, http.StatusOK, acctRec.Code)
	assert.Equal(t, LoginValidityUncheckable, capturedValidity())
	assert.Equal(t, LoginValidityUncheckable, RequestLoginStillValid(nil))
}
