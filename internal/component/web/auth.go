// Design: docs/architecture/web-interface.md -- Authentication and session management
// Related: editor.go -- Per-user editor management

// Package web provides the ze web interface, including session-based
// authentication middleware and security headers for all HTTP responses.
package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/ze-software/ze/internal/component/aaa/httpsession"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/errorfragment"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/version"
)

// contextKey is an unexported type used for context keys in this package,
// preventing collisions with keys defined in other packages.
type contextKey struct{ name string }

// ctxKeyUsername is the context key used to store the authenticated username.
// Set by the authentication middleware, read by GetUsernameFromRequest.
var ctxKeyUsername = &contextKey{"username"}

// ctxKeyProfiles is the context key used to store the authenticated user's
// authz profile names. Set by the authentication middleware, read by getProfilesFromRequest.
var ctxKeyProfiles = &contextKey{"profiles"}

// withUsername returns a derived context carrying the authenticated username.
func withUsername(ctx context.Context, username string) context.Context {
	return context.WithValue(ctx, ctxKeyUsername, username)
}

// withProfiles returns a derived context carrying the authenticated user's
// authz profile names.
func withProfiles(ctx context.Context, profiles []string) context.Context {
	return context.WithValue(ctx, ctxKeyProfiles, profiles)
}

// GetUsernameFromRequest extracts the authenticated username from the request
// context. Returns an empty string if the context does not carry a username
// (e.g., the request was not processed by the authentication middleware).
func GetUsernameFromRequest(r *http.Request) string {
	if v, ok := r.Context().Value(ctxKeyUsername).(string); ok {
		return v
	}

	return ""
}

// getProfilesFromRequest extracts the authenticated user's authz profile names
// from the request context. Returns nil if the context does not carry profiles.
func getProfilesFromRequest(r *http.Request) []string {
	if v, ok := r.Context().Value(ctxKeyProfiles).([]string); ok {
		return v
	}

	return nil
}

// insecureAccount is the account name every request carries under
// --insecure-web.
const insecureAccount = "insecure"

// InsecureMiddleware wraps a handler to inject a default username without
// authentication. Used only with --insecure-web for local testing.
func InsecureMiddleware(next http.Handler) http.Handler {
	return AccountMiddleware(insecureAccount, next)
}

// AccountMiddleware wraps a handler so every request carries account as its
// username, without authentication. It is for a handler served in process
// with no login at all, such as a recording of the pages or a test; the hub
// never mounts it, and InsecureMiddleware is the same wrap under a fixed name.
func AccountMiddleware(account string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(withUsername(r.Context(), account)))
	})
}

var logger = slogutil.Logger("web.auth")

// webSessionCookieName is the HTTP session cookie name used by the web UI.
const webSessionCookieName = "ze-session"

// webSession aliases the shared HTTP session type owned by aaa/httpsession.
type webSession = httpsession.Session

// SessionStore manages active web user sessions by delegating to the shared
// aaa/httpsession.Store parameterized for the "web" login service and the
// "ze-session" cookie.
//
// Safe for concurrent use.
type SessionStore struct {
	inner *httpsession.Store
}

// AuthConfig holds configuration for authentication middleware.
type AuthConfig struct {
	Users         []authz.UserConfig
	LoginRenderer func(w http.ResponseWriter, r *http.Request)
}

// NewSessionStore returns an initialized SessionStore ready for use.
//
// localUsers returns the credentials the running configuration declares right
// now, read per call (the hub passes liveAcceptedLocalUsers). Sessions granted
// by the local backend are re-checked against it on every request, so a user an
// operator removes or rotates loses open browser tabs immediately rather than
// keeping rights for the rest of the 24h session TTL.
//
// A nil localUsers leaves the store unable to answer whether a user is still
// declared, so it REFUSES every session the local backend granted rather than
// serving one it cannot check. Only a caller with no local backend at all may
// pass it.
func NewSessionStore(localUsers func() ([]authz.UserConfig, error)) *SessionStore {
	return &SessionStore{
		inner: httpsession.NewStore(webSessionCookieName, loginServiceWeb, localUsers),
	}
}

func (s *SessionStore) cookieName() string {
	return s.inner.CookieName()
}

func (s *SessionStore) createSession(username string, result authz.AuthResult) (*webSession, error) {
	return s.inner.Create(username, result)
}

func (s *SessionStore) validateToken(token string) *webSession {
	return s.inner.Validate(token)
}

func (s *SessionStore) invalidateSession(session *webSession) {
	s.inner.Invalidate(session)
}

// authMiddleware returns an http.Handler that wraps next with authentication.
// It checks for a valid session cookie first, then falls back to Basic Auth
// for JSON API requests (no session is created for Basic Auth). Unauthenticated
// requests receive a 401 response rendered by loginRenderer.
//
// The cookie is not a bypass of the user list: store.validateToken re-checks
// the session against the credentials the running configuration declares right
// now, so a cookie issued before a reload that removed its user is refused here
// like any other bad credential.
//
// HTMX requests (HX-Request header) with expired sessions receive a 401 with
// a login overlay instead of a full page, enabling in-place session recovery.
func authMiddleware(store *SessionStore, authenticator authz.Authenticator, loginRenderer func(w http.ResponseWriter, r *http.Request), next http.Handler) http.Handler {
	return AuthMiddlewareWithAudit(store, authenticator, loginRenderer, next, nil)
}

// AuthMiddlewareWithAudit wraps next with authentication and records failed Basic Auth attempts.
func AuthMiddlewareWithAudit(store *SessionStore, authenticator authz.Authenticator, loginRenderer func(w http.ResponseWriter, r *http.Request), next http.Handler, recorder audit.Recorder) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Check session cookie first.
		if cookie, err := r.Cookie(store.cookieName()); err == nil {
			if session := store.validateToken(cookie.Value); session != nil {
				addSecurityHeaders(w)
				ctx := withProfiles(withUsername(r.Context(), session.Username), session.Profiles)
				ctx = plugin.WithCallerAuthorizer(ctx, session.Authorizer)
				next.ServeHTTP(w, r.WithContext(ctx))

				return
			}
		}

		// Fall back to Basic Auth for JSON API requests.
		if username, password, ok := httpsession.ParseBasicAuth(r); ok {
			if result, err := authenticator.Authenticate(authz.AuthRequest{
				Username:   username,
				Password:   password,
				RemoteAddr: r.RemoteAddr,
				Service:    loginServiceWeb,
			}); err == nil && result.Authenticated {
				logger.Debug("basic auth accepted", "username", username)
				addSecurityHeaders(w)
				ctx := withProfiles(withUsername(r.Context(), username), result.Profiles)
				ctx = plugin.WithCallerAuthorizer(ctx, result.Authorizer)
				next.ServeHTTP(w, r.WithContext(ctx))

				return
			}

			logger.Warn("basic auth failed", "username", username, "remote", r.RemoteAddr)
			recordWebAuthFailure(recorder, username, r.RemoteAddr)
		}

		// Unauthenticated: return 401 without WWW-Authenticate header.
		addSecurityHeaders(w)
		w.WriteHeader(http.StatusUnauthorized)
		loginRenderer(w, r)
	})
}

// authServiceWeb names the web interface as the access channel of a login.
// Backends that report the channel read it from AuthRequest.Service: RADIUS
// sends it as NAS-Port-Id, TACACS+ as the port field of its START packet.
const authServiceWeb = "web"

// loginHandler returns an http.HandlerFunc that processes POST login requests.
// On successful authentication, it creates a session, sets the ze-session cookie,
// and redirects to "/". On failure, it returns 401 with the login page.
func loginHandler(store *SessionStore, authenticator authz.Authenticator, loginRenderer func(w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
	return LoginHandlerWithAudit(store, authenticator, loginRenderer, nil)
}

// LoginHandlerWithAudit returns a login handler that records failed login attempts.
func LoginHandlerWithAudit(store *SessionStore, authenticator authz.Authenticator, loginRenderer func(w http.ResponseWriter, r *http.Request), recorder audit.Recorder) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)

			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 65536)

		username := r.FormValue("username")
		password := r.FormValue("password")

		result, err := authenticator.Authenticate(authz.AuthRequest{
			Username:   username,
			Password:   password,
			RemoteAddr: r.RemoteAddr,
			Service:    loginServiceWeb,
		})
		if err != nil || !result.Authenticated {
			logger.Warn("login failed", "username", username, "remote", r.RemoteAddr)
			recordWebAuthFailure(recorder, username, r.RemoteAddr)
			addSecurityHeaders(w)
			w.WriteHeader(http.StatusUnauthorized)
			loginRenderer(w, r)

			return
		}

		session, err := store.createSession(username, result)
		if err != nil {
			logger.Error("failed to create session", "username", username, "error", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)

			return
		}

		http.SetCookie(w, &http.Cookie{
			Name:     store.cookieName(),
			Value:    session.Token,
			Path:     "/",
			MaxAge:   int(httpsession.DefaultTTL.Seconds()),
			Secure:   true,
			HttpOnly: true,
			SameSite: http.SameSiteStrictMode,
		})

		logger.Info("login successful", "username", username, "remote", r.RemoteAddr)

		target := sanitizeReturnTo(r.FormValue("return_to"))

		// HTMX login: respond with redirect header so HTMX replaces the page.
		if r.Header.Get("HX-Request") == htmxRequestTrue {
			w.Header().Set("HX-Redirect", target)
			w.WriteHeader(http.StatusOK)

			return
		}

		http.Redirect(w, r, target, http.StatusSeeOther)
	}
}

func recordWebAuthFailure(recorder audit.Recorder, username, remoteAddr string) {
	if recorder == nil {
		return
	}
	if err := recorder.Record(audit.Entry{
		Actor:      username,
		RemoteAddr: remoteAddr,
		Surface:    audit.Web,
		Action:     audit.ActionAuthFail,
		Outcome:    audit.OutcomeDenied,
	}); err != nil {
		logger.Warn("audit record failed", "code", "doctor-audit-record-failed", "action", audit.ActionAuthFail, "user", username, "error", err)
	}
}

// sanitizeReturnTo validates the return_to parameter to prevent open redirects.
// Only same-origin paths starting with "/" are accepted; everything else
// falls back to "/".
func sanitizeReturnTo(raw string) string {
	if !isSameOriginPath(raw) {
		return "/"
	}
	return raw
}

// isSameOriginPath reports whether raw is a redirect target a browser resolves
// against the current origin. It must be a rooted path ("/..."), and must be
// neither scheme-relative ("//host", which a browser treats as an absolute URL
// to another site) nor backslash-escaped ("/\host", which several browsers
// normalize to "//host").
//
// Every redirect target derived from a request (query parameter, Referer,
// HX-Current-URL) MUST pass this before it reaches http.Redirect or an
// HX-Redirect header. A target that fails is not repairable: fall back to a
// known-safe path.
func isSameOriginPath(raw string) bool {
	if raw == "" || raw[0] != '/' || strings.HasPrefix(raw, "//") {
		return false
	}
	return len(raw) < 2 || raw[1] != '\\'
}

// addSecurityHeaders sets standard security headers on authenticated responses.
//
// The version banner is the one header an operator can turn off. `environment
// { hide-version true; }` keeps the build fingerprint off the wire here and on
// the looking glass together, and it changes no other header.
func addSecurityHeaders(w http.ResponseWriter) {
	setSecurityHeaders(w)
	w.Header().Set("Cache-Control", "no-store")
	if version.HTTPHeaderHidden() {
		return
	}
	w.Header().Set("X-Ze-Version", version.HTTPHeader())
}

// setSecurityHeaders sets the four headers every response owes the browser,
// authenticated or not. securityHeaders applies them to the whole mux and
// addSecurityHeaders adds the ones that belong to an authenticated page:
// Cache-Control always, and the version banner unless the operator hid it.
func setSecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'")
	w.Header().Set("Strict-Transport-Security", "max-age=63072000; includeSubDomains")
}

// securityHeaders wraps next so every response carries the security headers,
// whatever route served it.
//
// The headers used to be set per handler, inside the authentication
// middleware. Five responses never reach that middleware. They are the redirect
// at "/", "GET /favicon.ico", a hit and a miss under "/assets/", and the login
// redirect that hands out the session cookie. The root document is among them.
// The policy that constrains every sibling page did not constrain it.
//
// Cache-Control and the version header stay with addSecurityHeaders. A static
// asset is cacheable, and no-store over it would refetch the stylesheet and the
// scripts on every page load.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setSecurityHeaders(w)
		next.ServeHTTP(w, r)
	})
}

// serverHandler wraps a mux with every middleware a response passes through,
// whatever route served it.
//
// It exists so the daemon and the golden capture cannot disagree about that
// chain. Both wrap their own mux, and a middleware added to one of them alone
// is a middleware the other's tests never see (server.go, handler_golden_test.go).
//
// It is unexported because every caller is in this package: the daemon builds
// its server here (server.go) and the captures live beside it. An exported name
// with no cross-package caller is what `./le repo check` refuses.
func serverHandler(mux http.Handler) http.Handler {
	return securityHeaders(errorfragment.Middleware(mux))
}
