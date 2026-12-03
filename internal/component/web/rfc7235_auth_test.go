// Related: auth.go -- AuthMiddlewareWithAudit, LoginHandlerWithAudit, challenge401 (RFC 7235 Section 3.1).

package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/authz"
)

// RFC requirement: RFC7235-3.1-1 positive -- refused Basic Auth on AuthMiddlewareWithAudit and bare HTTP 401 answers from handlers wrapped by serverHandler both carry WWW-Authenticate: Basic realm="ze web", while unauthenticated browser requests and refused form logins redirect to /login without a 401.
func TestWebRefusalsCarryAChallenge(t *testing.T) {
	users := testUsers(t)
	localUsers := func() ([]authz.UserConfig, error) { return users, nil }
	store := NewSessionStore(localUsers)
	authenticator := &authz.LocalAuthenticator{Users: users}

	mux := http.NewServeMux()
	mux.Handle("GET /show/", AuthMiddlewareWithAudit(store, authenticator, okHandler(), nil))
	mux.HandleFunc("POST /login", LoginHandlerWithAudit(store, authenticator, nil))
	mux.HandleFunc("GET /bare-401", func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	})
	chain := serverHandler(mux)

	t.Run("refused Basic Auth returns 401 with Basic challenge", func(t *testing.T) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/show/", http.NoBody)
		req.SetBasicAuth("alice", "wrongpass")
		rec := httptest.NewRecorder()
		chain.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusUnauthorized, rec.Code)
		assert.Equal(t, `Basic realm="ze web"`, rec.Header().Get("WWW-Authenticate"))
	})

	t.Run("malformed Authorization header returns 401 with Basic challenge", func(t *testing.T) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/show/", http.NoBody)
		req.Header.Set("Authorization", "Bearer not-basic")
		rec := httptest.NewRecorder()
		chain.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusUnauthorized, rec.Code)
		assert.Equal(t, `Basic realm="ze web"`, rec.Header().Get("WWW-Authenticate"))
	})

	t.Run("bare per-handler 401 behind serverHandler gains Basic challenge", func(t *testing.T) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/bare-401", http.NoBody)
		rec := httptest.NewRecorder()
		chain.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusUnauthorized, rec.Code)
		assert.Equal(t, `Basic realm="ze web"`, rec.Header().Get("WWW-Authenticate"))
	})

	t.Run("no credential redirects 303 to /login without WWW-Authenticate", func(t *testing.T) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/show/?tab=peers", http.NoBody)
		rec := httptest.NewRecorder()
		chain.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusSeeOther, rec.Code)
		assert.Equal(t, "/login?return_to=%2Fshow%2F%3Ftab%3Dpeers", rec.Header().Get("Location"))
		assert.Empty(t, rec.Header().Get("WWW-Authenticate"))
	})

	t.Run("htmx no credential answers 200 with HX-Redirect", func(t *testing.T) {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/show/", http.NoBody)
		req.Header.Set("HX-Request", htmxRequestTrue)
		req.Header.Set("HX-Current-URL", "https://router.example/show/bgp/")
		rec := httptest.NewRecorder()
		chain.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "/login?return_to=%2Fshow%2Fbgp%2F", rec.Header().Get("HX-Redirect"))
		assert.Empty(t, rec.Header().Get("WWW-Authenticate"))
	})

	t.Run("refused POST /login redirects 303 with failed=1 and no cookie", func(t *testing.T) {
		form := url.Values{"username": {"alice"}, "password": {"wrongpass"}, "return_to": {"/show/bgp/"}}
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/login", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		chain.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusSeeOther, rec.Code)
		assert.Equal(t, "/login?return_to=%2Fshow%2Fbgp%2F&failed=1", rec.Header().Get("Location"))
		assert.Empty(t, rec.Header().Get("WWW-Authenticate"))
		assert.Empty(t, rec.Result().Cookies()) //nolint:bodyclose // httptest recorder
	})

	t.Run("accepted Basic Auth and session cookie still succeed", func(t *testing.T) {
		basicReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/show/", http.NoBody)
		basicReq.SetBasicAuth("alice", "testpass")
		basicRec := httptest.NewRecorder()
		chain.ServeHTTP(basicRec, basicReq)
		assert.Equal(t, http.StatusOK, basicRec.Code)

		session, err := store.createSession("alice", authz.AuthResult{Authenticated: true, Source: aaa.SourceLocal})
		require.NoError(t, err)
		cookieReq := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/show/", http.NoBody)
		cookieReq.AddCookie(&http.Cookie{Name: webSessionCookieName, Value: session.Token})
		cookieRec := httptest.NewRecorder()
		chain.ServeHTTP(cookieRec, cookieReq)
		assert.Equal(t, http.StatusOK, cookieRec.Code)
	})
}
