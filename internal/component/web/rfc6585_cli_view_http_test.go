// Related: auth.go -- addSecurityHeaders, InsecureMiddleware, AuthMiddlewareWithAudit (RFC 6585 Section 4).
// Related: cli_view.go -- CLIViewTransport.Action HTTP 429 queue-full refusal.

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
	"github.com/ze-software/ze/internal/component/cli"
	"github.com/ze-software/ze/internal/component/plugin"
)

// RFC requirement: RFC6585-4-1 positive -- POST /cli/view/action returning HTTP 429 when the monitor control queue is full carries Cache-Control: no-store through serverHandler under both AuthMiddlewareWithAudit and InsecureMiddleware, for both plain and HX-Request: true requests.
func TestWebCLIViewQueueFullAnswerIsNoStore(t *testing.T) {
	const origin = "https://ze.test"

	modes := []struct {
		name     string
		username string
		wrap     func(t *testing.T, next http.Handler) (http.Handler, *http.Cookie)
	}{
		{
			name:     "authenticated",
			username: "alice",
			wrap: func(t *testing.T, next http.Handler) (http.Handler, *http.Cookie) {
				t.Helper()
				store := NewSessionStore(nil)
				session, err := store.createSession("alice", authz.AuthResult{Authenticated: true, Source: "test"})
				require.NoError(t, err)
				return AuthMiddlewareWithAudit(store, &authz.LocalAuthenticator{}, next, nil),
					&http.Cookie{Name: webSessionCookieName, Value: session.Token}
			},
		},
		{
			name:     "insecure-web",
			username: insecureAccount,
			wrap: func(t *testing.T, next http.Handler) (http.Handler, *http.Cookie) {
				t.Helper()
				return InsecureMiddleware(next), nil
			},
		},
	}

	for _, mode := range modes {
		t.Run(mode.name, func(t *testing.T) {
			views := NewCLIViewTransport(cliViewTestAdmission, cliViewTestBinding)
			handle, viewReq, err := views.add(t.Context(), plugin.CallerIdentity{Username: mode.username})
			require.NoError(t, err)
			t.Cleanup(viewReq.cancel)
			viewReq.controls = []cli.BrowserViewControl{{ID: "next", Label: "Next"}, {ID: "stop", Label: "Stop"}}
			for range cli.BrowserViewActionQueueMax {
				viewReq.actions <- cli.BrowserViewAction{ID: "next"}
			}

			mux := http.NewServeMux()
			wrappedAction, cookie := mode.wrap(t, RequireSameOrigin(http.HandlerFunc(views.Action)))
			mux.Handle("POST /cli/view/action", wrappedAction)
			chain := serverHandler(mux)

			for _, tc := range []struct {
				name string
				htmx bool
			}{
				{name: "plain", htmx: false},
				{name: "htmx", htmx: true},
			} {
				t.Run(tc.name, func(t *testing.T) {
					form := url.Values{"handle": {handle}, "action": {"next"}}
					req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, origin+"/cli/view/action", strings.NewReader(form.Encode()))
					req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
					req.Header.Set("Origin", origin)
					if tc.htmx {
						req.Header.Set("HX-Request", htmxRequestTrue)
					}
					if cookie != nil {
						req.AddCookie(cookie)
					}

					rec := httptest.NewRecorder()
					chain.ServeHTTP(rec, req)

					require.Equal(t, http.StatusTooManyRequests, rec.Code, rec.Body.String())
					assert.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
					assert.Contains(t, rec.Body.String(), "The monitor is still processing earlier controls.")
				})
			}
		})
	}
}
