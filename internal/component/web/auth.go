// Design: docs/architecture/web-interface.md -- Authentication and session management
// Related: editor.go -- Per-user editor management

// Package web provides the ze web interface, including session-based
// authentication middleware and security headers for all HTTP responses.
package web

import (
	"bytes"
	"context"
	"net/http"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/aaa/httpsession"
	"github.com/ze-software/ze/internal/component/authz"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/authlimit"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/errorfragment"
	"github.com/ze-software/ze/internal/core/opererr"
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

// ctxKeySession holds the authenticated browser *webSession set only when a
// request authenticated with a session cookie (never Basic Auth or --insecure-web).
var ctxKeySession = &contextKey{"session"}

// ctxKeyLoginCheck holds a function that re-evaluates whether the login that
// admitted the request is still valid.
var ctxKeyLoginCheck = &contextKey{"login-check"}

// LoginValidity reports whether an authenticated request's login can still be
// verified as valid. Zero is Unspecified so an unchecked state cannot read as
// valid.
type LoginValidity uint8

const (
	// LoginValidityUnspecified is the invalid zero value.
	LoginValidityUnspecified LoginValidity = iota
	// LoginValidityValid means the session or local/login-set credentials still hold.
	LoginValidityValid
	// LoginValidityInvalid means the session signed out, expired, or its user or
	// login set changed or was removed.
	LoginValidityInvalid
	// LoginValidityUncheckable means the login has no source that can be asked
	// again (--insecure-web, AccountMiddleware, or remote Basic Auth without a
	// login set).
	LoginValidityUncheckable
)

// WithLoginChecker attaches a live login validity check callback to ctx.
func WithLoginChecker(ctx context.Context, check func() LoginValidity) context.Context {
	return context.WithValue(ctx, ctxKeyLoginCheck, check)
}

// RequestLoginValidity re-evaluates whether the login bound to ctx is still
// valid. Returns LoginValidityUncheckable when no checker is attached.
func RequestLoginValidity(ctx context.Context) LoginValidity {
	if ctx == nil {
		return LoginValidityUncheckable
	}
	check, ok := ctx.Value(ctxKeyLoginCheck).(func() LoginValidity)
	if !ok {
		return LoginValidityUncheckable
	}
	if check == nil {
		return LoginValidityUncheckable
	}
	return check()
}

// RequestLoginStillValid re-evaluates whether the login that authenticated r
// is still valid.
func RequestLoginStillValid(r *http.Request) LoginValidity {
	if r == nil {
		return LoginValidityUncheckable
	}
	return RequestLoginValidity(r.Context())
}

// withUsername returns a derived context carrying the authenticated username.
func withUsername(ctx context.Context, username string) context.Context {
	return context.WithValue(ctx, ctxKeyUsername, username)
}

// withProfiles returns a derived context carrying the authenticated user's
// authz profile names.
func withProfiles(ctx context.Context, profiles []string) context.Context {
	return context.WithValue(ctx, ctxKeyProfiles, profiles)
}

func withSession(ctx context.Context, session *webSession) context.Context {
	return context.WithValue(ctx, ctxKeySession, session)
}

// ContextHasSession reports whether ctx belongs to an authenticated cookie session.
func ContextHasSession(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	session, ok := ctx.Value(ctxKeySession).(*webSession)

	return ok && session != nil
}

// RequestHasSession reports whether r carries an authenticated browser cookie session.
func RequestHasSession(r *http.Request) bool {
	if r == nil {
		return false
	}

	return ContextHasSession(r.Context())
}

func sessionFromRequest(r *http.Request) (*webSession, bool) {
	if r == nil {
		return nil, false
	}
	session, ok := r.Context().Value(ctxKeySession).(*webSession)
	if !ok {
		return nil, false
	}
	if session == nil {
		return nil, false
	}

	return session, true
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

// InsecureMiddleware wraps a handler to inject the fixed "insecure" account
// without authentication and applies addSecurityHeaders (including
// Cache-Control: no-store and X-Ze-Version unless hidden) before calling next.
// Used only with --insecure-web for local testing.
func InsecureMiddleware(next http.Handler) http.Handler {
	wrapped := AccountMiddleware(insecureAccount, next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		addSecurityHeaders(w)
		admitSlowBody(w)
		wrapped.ServeHTTP(w, r)
	})
}

// AccountMiddleware wraps a handler so every request carries account as its
// username, without authentication and without adding Cache-Control: no-store
// or X-Ze-Version. It is for an in-process handler with no login (such as a
// recording, a test, or embedded asset routes that stay cacheable); the hub
// mounts InsecureMiddleware under --insecure-web instead so account-wrapped
// responses still carry the full security headers.
func AccountMiddleware(account string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(withUsername(r.Context(), account)))
	})
}

var logger = slogutil.Logger("web.auth")

const (
	// webSessionCookieName is the HTTP session cookie name used by the web UI.
	webSessionCookieName = "ze-session"

	// webLoginPath is the route serving GET/POST browser sign-in.
	webLoginPath = "/login"

	// webLogoutPath is the route serving POST browser sign-out.
	webLogoutPath = "/logout"

	// webLoginFailedNoticeKey is the i18n key rendered on GET /login?failed=1.
	webLoginFailedNoticeKey = "login.failed"

	// webLoginLimitedNoticeKey is the i18n key rendered when a form login is
	// refused because its client reached the refused-login limit.
	webLoginLimitedNoticeKey = "login.limited"

	// webLoginBusyNoticeKey is the i18n key rendered when a form login is
	// refused because its client has too many logins still being checked.
	webLoginBusyNoticeKey = "login.busy"

	// RFC 7235 Section 2.2: "For historical reasons, a sender MUST only generate the quoted-string syntax."
	// RFC 7617 Section 2: "The authentication parameter 'realm' is REQUIRED ([RFC7235], Section 2.2)."
	webBasicChallenge = `Basic realm="ze web"`
)

// webSession aliases the shared HTTP session type owned by aaa/httpsession.
type webSession = httpsession.Session

// SessionStore manages active web user sessions by delegating to the shared
// aaa/httpsession.Store parameterized for the "web" login service and the
// "ze-session" cookie.
//
// Safe for concurrent use.
type SessionStore struct {
	inner *httpsession.Store
	// loginLimiter limits refused logins, form and Basic Auth together, per
	// client.
	loginLimiter *authlimit.Limiter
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
		inner:        httpsession.NewStore(webSessionCookieName, loginServiceWeb, localUsers),
		loginLimiter: authlimit.NewRemoteOnly(),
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

func (s *SessionStore) loginAllowed(facts httpsession.LoginFacts) bool {
	return s.inner.LoginAllowed(facts)
}

// checkLogin asks authenticator about one login offered to the web interface and
// reports whether it was accepted. A non-nil refusal means the client filled its
// budget and the credential was not checked.
//
// The attempt holds its slot for the check alone, never for the page served
// after it: an event stream would keep the slot for hours.
func (s *SessionStore) checkLogin(r *http.Request, authenticator authz.Authenticator, username, password string) (authz.AuthResult, bool, *authlimit.Refusal) {
	attempt, refusal := s.loginLimiter.Begin(r.Context(), r.RemoteAddr, time.Now())
	if refusal != nil {
		s.loginLimiter.LogRefusal(logger, audit.Web, username, r.RemoteAddr, refusal)
		return authz.AuthResult{}, false, refusal
	}
	defer attempt.Release()
	result, err := authenticator.Authenticate(authz.AuthRequest{
		Username:   username,
		Password:   password,
		RemoteAddr: r.RemoteAddr,
		Service:    loginServiceWeb,
	})
	if err == nil && result.Authenticated {
		return result, true, nil
	}
	if aaa.Refused(result, err) {
		attempt.Fail(time.Now())
	}
	return authz.AuthResult{}, false, nil
}

// authMiddleware returns an http.Handler that wraps next with authentication.
// It checks for a valid session cookie first, then falls back to Basic Auth
// (no session is created for Basic Auth).
//
// The cookie is not a bypass of the user list: store.validateToken re-checks
// the session against the credentials the running configuration declares right
// now, so a cookie issued before a reload that removed its user is refused here
// like any other invalid session.
//
// Refusal answers follow RFC 7235 and the web sign-in flow: a request carrying
// an Authorization header whose credentials are refused receives HTTP 401 with
// WWW-Authenticate: Basic realm="ze web"; a request carrying no Authorization
// header and no valid session cookie is redirected to /login?return_to=... via
// 303 See Other (or HTTP 200 with HX-Redirect for HX-Request: true, reading
// return_to from HX-Current-URL rather than the fragment URL).
//
// A client that reached the refused-login limit receives HTTP 429 to any Basic
// Auth credential, unchecked, until its minute ends or a login still being
// checked makes room. A request with a valid
// cookie or with no credential is never counted or limited.
func authMiddleware(store *SessionStore, authenticator authz.Authenticator, next http.Handler) http.Handler {
	return AuthMiddlewareWithAudit(store, authenticator, next, nil)
}

// AuthMiddlewareWithAudit wraps next with authentication and records failed
// Basic Auth attempts.
func AuthMiddlewareWithAudit(store *SessionStore, authenticator authz.Authenticator, next http.Handler, recorder audit.Recorder) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Check session cookie first.
		if cookie, err := r.Cookie(store.cookieName()); err == nil {
			if session := store.validateToken(cookie.Value); session != nil {
				addSecurityHeaders(w)
				token := session.Token
				ctx := withProfiles(withUsername(r.Context(), session.Username), session.Profiles)
				ctx = withSession(ctx, session)
				ctx = WithLoginChecker(ctx, func() LoginValidity {
					if store.validateToken(token) != nil {
						return LoginValidityValid
					}
					return LoginValidityInvalid
				})
				ctx = plugin.WithCallerAuthorizer(ctx, session.Authorizer)
				admitSlowBody(w)
				next.ServeHTTP(w, r.WithContext(ctx))

				return
			}
		}

		// Fall back to Basic Auth for script and JSON API requests.
		if username, password, ok := httpsession.ParseBasicAuth(r); ok {
			result, accepted, refusal := store.checkLogin(r, authenticator, username, password)
			if refusal != nil {
				addSecurityHeaders(w)
				authlimit.SetRefusalHeaders(w.Header(), refusal.RetryAfter)
				http.Error(w, opererr.New(
					refusal.Problem("login"),
					"this client reached the web interface limit of refused logins, counting the logins still being checked; wait before retrying, and read the refused logins with the command below",
					"ze show audit | limit action auth-fail | limit surface web",
				).Error(), http.StatusTooManyRequests)

				return
			}
			if accepted {
				logger.Debug("basic auth accepted", "username", username)
				admitSlowBody(w)
				addSecurityHeaders(w)
				facts := httpsession.LoginFactsFromResult(username, result)
				ctx := withProfiles(withUsername(r.Context(), username), result.Profiles)
				ctx = WithLoginChecker(ctx, func() LoginValidity {
					if !facts.Checkable() {
						return LoginValidityUncheckable
					}
					if store.loginAllowed(facts) {
						return LoginValidityValid
					}
					return LoginValidityInvalid
				})
				ctx = plugin.WithCallerAuthorizer(ctx, result.Authorizer)
				next.ServeHTTP(w, r.WithContext(ctx))

				return
			}

			logger.Warn("basic auth failed", "username", slogutil.BoundText(username), "remote", r.RemoteAddr)
			recordWebAuthFailure(recorder, username, r.RemoteAddr)
			addSecurityHeaders(w)
			// RFC 7235 Section 3.1: "The server generating a 401 response MUST send a WWW-Authenticate header field (Section 4.1) containing at least one challenge applicable to the target resource."
			w.Header().Set("WWW-Authenticate", webBasicChallenge)
			http.Error(w, opererr.New(
				"authentication required",
				"the request carried invalid or unsupported Authorization credentials for the web interface",
				"ze show system authentication",
			).Error(), http.StatusUnauthorized)

			return
		}

		// Any other Authorization header was a header-authenticated client attempt.
		if r.Header.Get("Authorization") != "" {
			addSecurityHeaders(w)
			// RFC 7235 Section 3.1: "The server generating a 401 response MUST send a WWW-Authenticate header field (Section 4.1) containing at least one challenge applicable to the target resource."
			w.Header().Set("WWW-Authenticate", webBasicChallenge)
			http.Error(w, opererr.New(
				"authentication required",
				"the request carried invalid or unsupported Authorization credentials for the web interface",
				"ze show system authentication",
			).Error(), http.StatusUnauthorized)

			return
		}

		// No Authorization header and no valid session cookie: redirect to /login
		// (or send HX-Redirect for HTMX) rather than 401 so browsers show Ze's form
		// without triggering a native Basic Auth prompt.
		returnTo := httpsession.ReturnToForRequest(r, "/", webLoginPath)
		writeWebLoginRedirect(w, r, returnTo, false)
	})
}

// authServiceWeb names the web interface as the access channel of a login.
// Backends that report the channel read it from AuthRequest.Service: RADIUS
// sends it as NAS-Port-Id, TACACS+ as the port field of its START packet.
const authServiceWeb = "web"

// LoginPageHandler returns an http.HandlerFunc for GET /login. It answers 200
// with the standalone sign-in form, security headers, no Location header, no
// Set-Cookie, and no 401 — whether or not the request carries a valid session
// cookie. return_to is checked by sanitizeReturnTo and written into the hidden
// form field; failed=1 renders one fixed refusal notice.
func LoginPageHandler(renderer *Renderer) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		addSecurityHeaders(w)
		locale := LocaleFromRequest(r)
		data := LoginData{
			ReturnTo: sanitizeReturnTo(r.URL.Query().Get("return_to")),
			Locale:   locale,
		}
		if r.URL.Query().Get("failed") == "1" {
			data.Error = Translate(locale, webLoginFailedNoticeKey)
		}
		if err := renderer.RenderLogin(w, data); err != nil {
			http.Error(w, opererr.New(
				"cannot render the web login page",
				err.Error(),
				"ze show doctor",
			).Error(), http.StatusInternalServerError)
		}
	}
}

// writeWebLoginRedirect sends a browser with no session, or a refused form
// login, to /login?return_to=<sanitized>[&failed=1]. HTMX requests receive HTTP
// 200 with HX-Redirect; ordinary requests receive HTTP 303 See Other.
func writeWebLoginRedirect(w http.ResponseWriter, r *http.Request, returnTo string, failed bool) {
	addSecurityHeaders(w)
	target := httpsession.LoginRedirectURL(webLoginPath, returnTo, failed)
	if r.Header.Get("HX-Request") == htmxRequestTrue {
		w.Header().Set("HX-Redirect", target)
		w.WriteHeader(http.StatusOK)

		return
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

// writeLoginLimited answers a form login over the limit with HTTP 429 and the
// sign-in page, which says to wait. The page carries returnTo, so a sign-in
// after the wait still lands on the page the operator asked for.
func writeLoginLimited(w http.ResponseWriter, r *http.Request, returnTo string, refusal *authlimit.Refusal) {
	locale := LocaleFromRequest(r)
	notice := webLoginLimitedNoticeKey
	if refusal.InFlight {
		notice = webLoginBusyNoticeKey
	}
	addSecurityHeaders(w)
	authlimit.SetRefusalHeaders(w.Header(), refusal.RetryAfter)
	// Rendered before the status is sent, and never under the request's context:
	// a page that does not render is then a defect in Ze and not a client that
	// went away.
	var page bytes.Buffer
	if err := pageLogin(LoginData{
		Error:    Translate(locale, notice),
		ReturnTo: returnTo,
		Locale:   locale,
	}).Render(context.Background(), &page); err != nil {
		logger.Error("cannot render the web login page, so a limited client gets the refusal as plain text; this is a defect in Ze: report it at https://github.com/ze-software/ze/issues",
			"code", diagnostic.CodeDoctorInternalDefect, "remote", r.RemoteAddr, "error", err)
		http.Error(w, opererr.New(
			refusal.Problem("login"),
			"this client reached the limit of refused logins, counting the logins still being checked, so its password was not checked",
			"wait for the time in Retry-After, then sign in again",
		).Error(), http.StatusTooManyRequests)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusTooManyRequests)
	page.WriteTo(w) //nolint:errcheck // the client closed the connection, and nothing is left to answer
}

// loginHandler returns an http.HandlerFunc that processes POST /login requests.
// On successful authentication, it creates a session, sets the ze-session cookie,
// and redirects to the checked return_to target (default "/"). On failure, it
// redirects back to /login?return_to=<sanitized>&failed=1 (or sends HX-Redirect
// for HTMX) with no session cookie.
func loginHandler(store *SessionStore, authenticator authz.Authenticator) http.HandlerFunc {
	return LoginHandlerWithAudit(store, authenticator, nil)
}

// LoginHandlerWithAudit returns a POST /login handler that records failed login
// attempts and redirects refused form logins back to /login with failed=1. A
// client that reached the refused-login limit receives HTTP 429 and the sign-in
// page, and its password is not checked.
func LoginHandlerWithAudit(store *SessionStore, authenticator authz.Authenticator, recorder audit.Recorder) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)

			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 65536)

		username := r.FormValue("username")
		password := r.FormValue("password")
		target := sanitizeReturnTo(r.FormValue("return_to"))

		result, accepted, refusal := store.checkLogin(r, authenticator, username, password)
		if refusal != nil {
			writeLoginLimited(w, r, target, refusal)

			return
		}
		if !accepted {
			logger.Warn("login failed", "username", slogutil.BoundText(username), "remote", r.RemoteAddr)
			recordWebAuthFailure(recorder, username, r.RemoteAddr)
			writeWebLoginRedirect(w, r, target, true)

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

		// HTMX login: respond with redirect header so HTMX replaces the page.
		if r.Header.Get("HX-Request") == htmxRequestTrue {
			w.Header().Set("HX-Redirect", target)
			w.WriteHeader(http.StatusOK)

			return
		}

		http.Redirect(w, r, target, http.StatusSeeOther)
	}
}

// LogoutHandler handles POST /logout: for an authenticated session-cookie request,
// it invalidates that session in store and clears the session cookie before
// redirecting to /login. Basic Auth and insecure requests end nothing.
func LogoutHandler(store *SessionStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)

			return
		}

		addSecurityHeaders(w)
		if session, ok := sessionFromRequest(r); ok && store != nil {
			store.invalidateSession(session)
			http.SetCookie(w, &http.Cookie{
				Name:     store.cookieName(),
				Value:    "",
				Path:     "/",
				MaxAge:   -1,
				Secure:   true,
				HttpOnly: true,
				SameSite: http.SameSiteStrictMode,
			})
		}

		if r.Header.Get("HX-Request") == htmxRequestTrue {
			w.Header().Set("HX-Redirect", webLoginPath)
			w.WriteHeader(http.StatusOK)

			return
		}

		http.Redirect(w, r, webLoginPath, http.StatusSeeOther)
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
		logger.Warn("audit record failed", "code", "doctor-audit-record-failed", "action", audit.ActionAuthFail, "user", slogutil.BoundText(username), "error", err)
	}
}

// sanitizeReturnTo validates the return_to parameter to prevent open redirects
// and login loops. Only values httpsession.IsSameOriginPath accepts (a rooted
// path, not "//", with no backslash or ASCII control byte anywhere) whose path
// is not /login are kept; everything else falls back to "/".
func sanitizeReturnTo(raw string) string {
	return httpsession.SanitizeReturnTo(raw, "/", webLoginPath)
}

// isSameOriginPath reports whether raw is a redirect target a browser resolves
// against the current origin.
func isSameOriginPath(raw string) bool {
	return httpsession.IsSameOriginPath(raw)
}

// addSecurityHeaders sets standard security headers, Cache-Control: no-store,
// and X-Ze-Version (unless hidden) on authenticated responses, on
// account-wrapped responses under --insecure-web, and on /login answers.
//
// The version banner is the one header an operator can turn off. `environment
// { hide-version true; }` keeps the build fingerprint off the wire here and on
// the looking glass together, and it changes no other header.
func addSecurityHeaders(w http.ResponseWriter) {
	setSecurityHeaders(w)
	// RFC 6585 Section 4: "Responses with the 429 status code MUST NOT be stored by a cache."
	w.Header().Set("Cache-Control", "no-store")
	if version.HTTPHeaderHidden() {
		return
	}
	w.Header().Set("X-Ze-Version", version.HTTPHeader())
}

// setSecurityHeaders sets the four headers every response owes the browser,
// authenticated or not. securityHeaders applies them to the whole mux and
// addSecurityHeaders adds Cache-Control: no-store and the version banner
// (unless hidden) on authenticated pages and --insecure-web account-wrapped
// responses.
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

// challenge401ResponseWriter wraps an http.ResponseWriter so that any HTTP 401
// written without a WWW-Authenticate header gains Basic realm="ze web" before
// headers are sent.
type challenge401ResponseWriter struct {
	http.ResponseWriter
	wroteHeader bool
}

func (w *challenge401ResponseWriter) WriteHeader(status int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	if status == http.StatusUnauthorized && w.Header().Get("WWW-Authenticate") == "" {
		// RFC 7235 Section 3.1: "The server generating a 401 response MUST send a WWW-Authenticate header field (Section 4.1) containing at least one challenge applicable to the target resource."
		w.Header().Set("WWW-Authenticate", webBasicChallenge)
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *challenge401ResponseWriter) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(p)
}

func (w *challenge401ResponseWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *challenge401ResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// challenge401 wraps next so no HTTP 401 leaves the web server without a
// WWW-Authenticate challenge.
func challenge401(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(&challenge401ResponseWriter{ResponseWriter: w}, r)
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
	return securityHeaders(challenge401(errorfragment.Middleware(mux)))
}
