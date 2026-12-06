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
// against the current origin, both as written (an HX-Redirect header) and after
// http.Redirect rewrites it. raw must be a rooted path ("/...") whose second
// byte is neither "/" nor "\", and must carry no ASCII control byte (below
// 0x20, or 0x7f) and no backslash anywhere.
//
// Why that is enough. A browser decides between "another host" and "a path on
// this host" from the first two characters after it has dropped every tab, CR
// and LF and read "\" as "/": "//", "/\", "\/" and "\\" all start an authority.
// With no control byte and no backslash, what the browser reads is raw itself,
// and its second byte is neither "/" nor "\". http.Redirect runs path.Clean
// over the parsed path; Clean returns a rooted path with no "//" in it, so
// only a backslash could make it start "/\", which is why the ban covers the
// whole value and not its second byte alone ("/./\host" cleans to "/\host").
// Percent-encoded forms ("/%2F", "/%5C", "/%09") are checked as the caller
// emits them, and a browser never decodes them before choosing the authority,
// so they stay paths.
//
// A target with a raw backslash in its query is refused too, though a query
// backslash alone could not leave the origin: the cost is a fallback to the
// default page, and one rule over the whole value needs no parse of where the
// path ends.
//
// Every redirect target derived from a request (query parameter, form value,
// Referer, HX-Current-URL) MUST pass this before it reaches http.Redirect or an
// HX-Redirect header. A target that fails is not repairable: fall back to a
// known-safe path.
func IsSameOriginPath(raw string) bool {
	if raw == "" {
		return false
	}
	if raw[0] != '/' {
		return false
	}
	if len(raw) > 1 {
		if raw[1] == '/' {
			return false
		}
		if raw[1] == '\\' {
			return false
		}
	}
	for i := range len(raw) {
		if !isRedirectSafeByte(raw[i]) {
			return false
		}
	}
	return true
}

// isRedirectSafeByte reports whether b may appear in a redirect target without
// a browser reading it differently from the bytes Ze checked: a browser drops
// tab, CR and LF while parsing a URL and reads "\" as "/", and Ze refuses every
// other control byte rather than reason about each one.
func isRedirectSafeByte(b byte) bool {
	if b < 0x20 {
		return false
	}
	if b == 0x7f {
		return false
	}
	return b != '\\'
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
// Only values IsSameOriginPath accepts that also parse as a relative URL with
// no scheme, host, or opaque part are kept; absolute URLs, scheme-relative
// "//host", values carrying a backslash, malformed percent-escape, or ASCII
// control byte anywhere ("/\host", "/\t/host", "/./\host", "/%zz"), empty
// values, and paths matching loginPath (or subpaths under loginPath + "/") fall
// back to fallback so login never redirects off-origin or back to the login
// page.
func SanitizeReturnTo(raw, fallback, loginPath string) string {
	if !IsSameOriginPath(raw) {
		return fallback
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return fallback
	}
	if parsed.Scheme != "" {
		return fallback
	}
	if parsed.Host != "" {
		return fallback
	}
	if parsed.Hostname() != "" {
		return fallback
	}
	if parsed.Opaque != "" {
		return fallback
	}
	pathPart := parsed.Path
	if loginPath != "" && (pathPart == loginPath || strings.HasPrefix(pathPart, loginPath+"/")) {
		return fallback
	}
	return parsed.RequestURI()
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
