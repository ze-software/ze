// Design: docs/architecture/web-interface.md -- Authentication and session management
// Related: auth.go -- AuthMiddlewareWithAudit, LoginHandlerWithAudit

package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/core/authlimit"
)

const (
	limitedClient = "192.0.2.10:4000"
	otherClient   = "192.0.2.11:4000"
	rightPassword = "right"
	wrongPassword = "wrong"
)

// countingAuthenticator accepts one password and counts how often it is asked.
type countingAuthenticator struct{ asked int }

func (c *countingAuthenticator) Authenticate(request authz.AuthRequest) (authz.AuthResult, error) {
	c.asked++
	if request.Password != rightPassword {
		return authz.AuthResult{}, authz.ErrAuthRejected
	}
	return authz.AuthResult{Authenticated: true, Source: "radius"}, nil
}

func basicRequest(t *testing.T, handler http.Handler, remote, password string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	req.RemoteAddr = remote
	if password != "" {
		req.SetBasicAuth("alice", password)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func formLogin(t *testing.T, handler http.Handler, remote, password string) *httptest.ResponseRecorder {
	t.Helper()
	form := url.Values{"username": {"alice"}, "password": {password}, "return_to": {"/show/"}}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.RemoteAddr = remote
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

// TestRefusedWebLoginsAreLimited spends one client's budget through the sign-in
// form and through Basic Auth together.
//
// VALIDATES: past the budget both doors answer 429 without checking the
// password, the form answers with the sign-in page, and a browser with no
// credential, a valid session cookie and another client are served as before.
// PREVENTS: unlimited password guessing over the web interface.
func TestRefusedWebLoginsAreLimited(t *testing.T) {
	store := NewSessionStore(nil)
	backend := &countingAuthenticator{}
	pages := authMiddleware(store, backend, okHandler())
	login := loginHandler(store, backend)

	// Accepted logins first: they must not use up the budget.
	for range 2 * authlimit.DefaultMaxFailures {
		require.Equal(t, http.StatusOK, basicRequest(t, pages, limitedClient, rightPassword).Code)
	}
	signedIn := formLogin(t, login, limitedClient, rightPassword)
	require.Equal(t, http.StatusSeeOther, signedIn.Code)
	require.Len(t, signedIn.Header().Values("Set-Cookie"), 1)

	for i := range authlimit.DefaultMaxFailures {
		if i%2 == 0 {
			require.Equal(t, http.StatusUnauthorized, basicRequest(t, pages, limitedClient, wrongPassword).Code)
			continue
		}
		require.Equal(t, http.StatusSeeOther, formLogin(t, login, limitedClient, wrongPassword).Code)
	}

	asked := backend.asked
	refused := basicRequest(t, pages, limitedClient, rightPassword)
	assert.Equal(t, http.StatusTooManyRequests, refused.Code)
	assert.NotEmpty(t, refused.Header().Get("Retry-After"))
	assert.Equal(t, "no-store", refused.Header().Get("Cache-Control"))
	assert.Contains(t, refused.Body.String(), "too many failed login attempts")

	form := formLogin(t, login, limitedClient, rightPassword)
	assert.Equal(t, http.StatusTooManyRequests, form.Code)
	assert.NotEmpty(t, form.Header().Get("Retry-After"))
	assert.Equal(t, "no-store", form.Header().Get("Cache-Control"))
	assert.Contains(t, form.Header().Get("Content-Type"), "text/html")
	assert.Empty(t, form.Header().Values("Set-Cookie"))
	assert.Contains(t, form.Body.String(), Translate(LocaleEnglish, webLoginLimitedNoticeKey))
	assert.Contains(t, form.Body.String(), `value="/show/"`, "the page keeps where the operator was going")
	assert.Equal(t, asked, backend.asked, "no password is checked past the budget")

	assert.Equal(t, http.StatusSeeOther, basicRequest(t, pages, limitedClient, "").Code,
		"a browser with no credential still gets the sign-in page")
	assert.Equal(t, http.StatusOK, basicRequest(t, pages, otherClient, rightPassword).Code)
	assert.Equal(t, http.StatusSeeOther, formLogin(t, login, otherClient, rightPassword).Code)

	session, err := store.createSession("alice", authz.AuthResult{Source: "radius"})
	require.NoError(t, err)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	req.RemoteAddr = limitedClient
	req.AddCookie(&http.Cookie{Name: store.cookieName(), Value: session.Token})
	rec := httptest.NewRecorder()
	pages.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusOK, rec.Code, "an open session is not limited")
}

// TestLoopbackWebLoginsAreNotLimited refuses many logins from the router itself.
//
// VALIDATES: a loopback client is never limited.
// PREVENTS: a local process keeping the operator out through a tunnel.
func TestLoopbackWebLoginsAreNotLimited(t *testing.T) {
	backend := &countingAuthenticator{}
	pages := authMiddleware(NewSessionStore(nil), backend, okHandler())
	for range 2 * authlimit.DefaultMaxFailures {
		require.Equal(t, http.StatusUnauthorized, basicRequest(t, pages, "127.0.0.1:4000", wrongPassword).Code)
	}
	assert.Equal(t, http.StatusOK, basicRequest(t, pages, "127.0.0.1:4000", rightPassword).Code)
}
