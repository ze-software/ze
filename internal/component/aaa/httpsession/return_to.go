// Design: docs/architecture/web-interface.md -- shared return_to and HX-Current-URL sanitization
// Related: store.go -- shared HTTP session store used by web UI and looking glass

package httpsession

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const htmxRequestTrue = "true"

// IsSameOriginPath reports whether raw is a redirect target a browser resolves
// against the current origin. It must be a rooted path ("/..."), and must be
// neither scheme-relative ("//host", which a browser treats as an absolute URL
// to another site) nor backslash-escaped ("/\host", which several browsers
// normalize to "//host").
//
// Every redirect target derived from a request (query parameter, Referer,
// HX-Current-URL) MUST pass this before it reaches http.Redirect or an
// HX-Redirect header. A target that fails is not repairable: fall back to a
// known-safe path.
func IsSameOriginPath(raw string) bool {
	if raw == "" {
		return false
	}
	if raw[0] != '/' {
		return false
	}
	if strings.HasPrefix(raw, "//") {
		return false
	}
	return len(raw) < 2 || raw[1] != '\\'
}

// PathFromCurrentURL extracts the path and query from a client-supplied URL
// header (such as HTMX's HX-Current-URL or Referer). Any "#" fragment is
// dropped, and any "scheme://host" prefix is stripped without trusting or
// comparing the host because the kept part is always resolved against Ze's own
// origin. A full URL carrying no path before its query (for example
// "https://host" or "https://host?a=1") returns "".
func PathFromCurrentURL(raw string) string {
	if raw == "" {
		return ""
	}
	raw, _, _ = strings.Cut(raw, "#")
	if idx := strings.Index(raw, "://"); idx >= 0 {
		rest := raw[idx+3:]
		hostPart, _, _ := strings.Cut(rest, "?")
		slash := strings.IndexByte(hostPart, '/')
		if slash < 0 {
			return ""
		}
		raw = rest[slash:]
	}
	return raw
}

// SanitizeReturnTo validates raw as a same-origin post-login redirect target.
// Only rooted same-origin paths are kept; absolute URLs, scheme-relative
// "//host", backslash forms "/\host", empty values, and paths matching
// loginPath (or subpaths under loginPath + "/") fall back to fallback so login
// never redirects off-origin or back to the login page.
func SanitizeReturnTo(raw, fallback, loginPath string) string {
	if !IsSameOriginPath(raw) {
		return fallback
	}
	pathPart, _, _ := strings.Cut(raw, "?")
	pathPart, _, _ = strings.Cut(pathPart, "#")
	if loginPath != "" && (pathPart == loginPath || strings.HasPrefix(pathPart, loginPath+"/")) {
		return fallback
	}
	return raw
}

// ReturnToForRequest computes the checked post-login return_to target for r.
// For an HTMX request (HX-Request: true), it reads the page address from
// HX-Current-URL rather than the fragment request's own URI, stripping scheme,
// host, and fragment and validating the path; for a regular navigation it uses
// r.URL.RequestURI(). Unusable values fall back to fallback.
func ReturnToForRequest(r *http.Request, fallback, loginPath string) string {
	if r == nil {
		return fallback
	}
	if r.Header.Get("HX-Request") == htmxRequestTrue {
		return SanitizeReturnTo(PathFromCurrentURL(r.Header.Get("HX-Current-URL")), fallback, loginPath)
	}
	return SanitizeReturnTo(r.URL.RequestURI(), fallback, loginPath)
}

// LoginRedirectURL formats loginPath with the percent-encoded return_to query
// parameter and, when failed is true, appends "&failed=1".
func LoginRedirectURL(loginPath, returnTo string, failed bool) string {
	var tb textbuf.Buffer
	tb.Str(loginPath).Str("?return_to=").Str(url.QueryEscape(returnTo))
	if failed {
		tb.Str("&failed=1")
	}
	return tb.String()
}
