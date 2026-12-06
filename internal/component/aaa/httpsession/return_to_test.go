package httpsession

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSanitizeReturnToAndCurrentURL(t *testing.T) {
	t.Run("sanitize return_to", func(t *testing.T) {
		cases := []struct {
			name string
			raw  string
			want string
		}{
			{"empty", "", "/"},
			{"root", "/", "/"},
			{"rooted path", "/show/bgp/", "/show/bgp/"},
			{"rooted path with query", "/show/bgp/?tab=peers", "/show/bgp/?tab=peers"},
			{"absolute https url", "https://evil.example/show/", "/"},
			{"absolute http url", "http://evil.example/", "/"},
			{"scheme-relative", "//evil.example/show/", "/"},
			{"backslash-escaped", `/\evil.example/show/`, "/"},
			// A browser drops tab, CR and LF while parsing a URL. url.Parse
			// refuses the control byte, so http.Redirect skips path.Clean and
			// emits the value; net/http's header writer turns CR and LF into
			// spaces but keeps the tab, so "/\t/evil.example/" reaches the
			// browser and is read as "//evil.example/". CR, LF and the other
			// control bytes are refused too, so the rule does not rest on
			// what a header writer happens to rewrite.
			{"tab after leading slash", "/\t/evil.example/", "/"},
			{"newline after leading slash", "/\n/evil.example/", "/"},
			{"carriage return after leading slash", "/\r/evil.example/", "/"},
			{"control byte deep in path", "/show/\x01bgp/", "/"},
			{"DEL byte", "/show/\x7fbgp/", "/"},
			// http.Redirect runs path.Clean, which turns each of these into
			// "/\evil.example/", read by a browser as "//evil.example/".
			{"dot then backslash", `/./\evil.example/`, "/"},
			{"dot-dot then backslash", `/a/../\evil.example/`, "/"},
			{"backslash in query", `/show/?q=a\b`, "/"},
			// Percent-encoded forms are emitted encoded, and a browser never
			// decodes them before choosing the authority: they stay paths.
			{"encoded tab kept", "/show/%09x/", "/show/%09x/"},
			{"encoded slash kept", "/%2F/evil.example/", "/%2F/evil.example/"},
			{"encoded backslash kept", "/%5Cevil.example/", "/%5Cevil.example/"},
			{"malformed percent-escape refused", "/%zz/evil.example/", "/"},
			{"query with space and colon kept", "/lg/search?prefix=10.0.0.0/24&q=a b:c", "/lg/search?prefix=10.0.0.0/24&q=a b:c"},
			{"relative no slash", "show/bgp/", "/"},
			{"login path exact", "/login", "/"},
			{"login path with query", "/login?failed=1", "/"},
			{"login subpath", "/login/extra", "/"},
			{"similar prefix kept", "/login-audit/", "/login-audit/"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				assert.Equal(t, tc.want, SanitizeReturnTo(tc.raw, "/", "/login"))
			})
		}
	})

	t.Run("return_to for htmx and regular requests", func(t *testing.T) {
		cases := []struct {
			name       string
			target     string
			htmx       bool
			currentURL string
			fallback   string
			loginPath  string
			want       string
		}{
			{
				name:      "navigation preserves path and query",
				target:    "/show/bgp/?tab=1",
				fallback:  "/",
				loginPath: "/login",
				want:      "/show/bgp/?tab=1",
			},
			{
				name:      "navigation to login falls back",
				target:    "/login?failed=1",
				fallback:  "/",
				loginPath: "/login",
				want:      "/",
			},
			{
				name:       "htmx uses HX-Current-URL path and query, not fragment URI",
				target:     "/fragment/detail?path=bgp",
				htmx:       true,
				currentURL: "https://router.example:8443/show/bgp/?tab=peers#section",
				fallback:   "/",
				loginPath:  "/login",
				want:       "/show/bgp/?tab=peers",
			},
			{
				name:       "htmx other host keeps only path and query",
				target:     "/fragment/detail?path=bgp",
				htmx:       true,
				currentURL: "https://other.example/show/system/",
				fallback:   "/",
				loginPath:  "/login",
				want:       "/show/system/",
			},
			{
				name:       "htmx absent HX-Current-URL falls back",
				target:     "/fragment/detail?path=bgp",
				htmx:       true,
				currentURL: "",
				fallback:   "/",
				loginPath:  "/login",
				want:       "/",
			},
			{
				name:       "htmx URL with no path falls back",
				target:     "/fragment/detail?path=bgp",
				htmx:       true,
				currentURL: "https://router.example",
				fallback:   "/",
				loginPath:  "/login",
				want:       "/",
			},
			{
				name:       "htmx URL with query containing slash but no path falls back",
				target:     "/fragment/detail?path=bgp",
				htmx:       true,
				currentURL: "https://router.example?next=/show/",
				fallback:   "/",
				loginPath:  "/login",
				want:       "/",
			},
			{
				name:       "htmx scheme-relative falls back",
				target:     "/fragment/detail?path=bgp",
				htmx:       true,
				currentURL: "//evil.example/show/",
				fallback:   "/",
				loginPath:  "/login",
				want:       "/",
			},
			{
				name:       "htmx host plus double-slash path falls back",
				target:     "/fragment/detail?path=bgp",
				htmx:       true,
				currentURL: "https://router.example//evil.example/show/",
				fallback:   "/",
				loginPath:  "/login",
				want:       "/",
			},
			{
				// A header field value may carry a horizontal tab (RFC 9110
				// Section 5.5), which a browser drops from the redirect target.
				name:       "htmx tab after leading slash falls back",
				target:     "/fragment/detail?path=bgp",
				htmx:       true,
				currentURL: "https://router.example/\t/evil.example/show/",
				fallback:   "/",
				loginPath:  "/login",
				want:       "/",
			},
			{
				name:       "htmx login page falls back",
				target:     "/fragment/detail?path=bgp",
				htmx:       true,
				currentURL: "https://router.example/login?failed=1",
				fallback:   "/",
				loginPath:  "/login",
				want:       "/",
			},
			{
				name:       "looking glass fallback",
				target:     "/lg/fragment",
				htmx:       true,
				currentURL: "",
				fallback:   "/lg/peers",
				loginPath:  "/lg/login",
				want:       "/lg/peers",
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, tc.target, http.NoBody)
				if tc.htmx {
					req.Header.Set("HX-Request", "true")
				}
				if tc.currentURL != "" {
					req.Header.Set("HX-Current-URL", tc.currentURL)
				}
				assert.Equal(t, tc.want, ReturnToForRequest(req, tc.fallback, tc.loginPath))
			})
		}
	})

	t.Run("login redirect url", func(t *testing.T) {
		assert.Equal(t, "/login?return_to=%2Fshow%2Fbgp%2F", LoginRedirectURL("/login", "/show/bgp/", false))
		assert.Equal(t, "/login?return_to=%2Fshow%2Fbgp%2F&failed=1", LoginRedirectURL("/login", "/show/bgp/", true))
	})
}
