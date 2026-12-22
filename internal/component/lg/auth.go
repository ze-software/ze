// Design: docs/architecture/web-interface.md -- looking-glass authentication modes and session management
// Related: server.go -- NewLGServer wraps the routed mux with authMiddleware inside errorfragment.Middleware and securityHeaders
// Related: login.templ -- standalone sign-in page rendered for GET/POST /lg/login in auth-mode user

package lg

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"net/http"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/aaa/httpsession"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/authlimit"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
)

const (
	// bearerAuthPrefix is the Authorization scheme used in auth-mode secret.
	// RFC 7235 Section 2.1 makes auth-scheme case-insensitive; the secret after
	// the trailing space stays case-sensitive.
	bearerAuthPrefix = "Bearer "

	// lgSessionCookieName is the HTTP session cookie issued by POST /lg/login.
	lgSessionCookieName = "ze-lg-session"

	// lgLoginPath, lgLogoutPath, lgDefaultReturnTo, and lgAssetsPrefix define
	// the auth-mode user sign-in routes and default landing page.
	lgLoginPath       = "/lg/login"
	lgLogoutPath      = "/lg/logout"
	lgDefaultReturnTo = "/lg/peers"
	lgAssetsPrefix    = "/lg/assets/"

	// maxLoginFormBytes bounds POST /lg/login form bodies.
	maxLoginFormBytes = 65536

	// lgLoginFailedNotice is the one fixed notice rendered on GET /lg/login?failed=1,
	// identical across wrong password, unknown user, and login-service exclusion.
	lgLoginFailedNotice = "Invalid username or password."

	// lgRateLimitNotice is rendered on a rate-limited POST /lg/login response.
	lgRateLimitNotice = "Too many failed login attempts. Please wait and try again."

	// lgLoginBusyNotice is rendered on the same response when logins still
	// being checked fill the client's budget.
	lgLoginBusyNotice = "Too many login attempts at once. Please wait a second and try again."

	// RFC 7235 Section 2.2: "For historical reasons, a sender MUST only generate the quoted-string syntax."
	lgBearerChallenge = `Bearer realm="looking glass"` //nolint:gosec // G101: an RFC 7235 challenge naming the realm, no credential

	// RFC 7235 Section 2.2: "For historical reasons, a sender MUST only generate the quoted-string syntax."
	// RFC 7617 Section 2: "The authentication parameter 'realm' is REQUIRED ([RFC7235], Section 2.2)."
	lgBasicChallenge = `Basic realm="looking glass"`
)

// lgCallerContextKey stores lgCallerContext in a request context.
type lgCallerContextKey struct{}

// lgCallerContext carries the authenticated looking-glass caller identity and
// session revocation metadata bound by authMiddleware.
type lgCallerContext struct {
	identity       plugin.CallerIdentity
	localAnchored  bool
	userGeneration uint64
	loginSet       string
	isRecovery     bool
	sessionToken   string
}

func withLGCallerContext(ctx context.Context, caller lgCallerContext) context.Context {
	return context.WithValue(ctx, lgCallerContextKey{}, caller)
}

func callerContextFromContext(ctx context.Context) (lgCallerContext, bool) {
	if ctx == nil {
		return lgCallerContext{}, false
	}
	v, ok := ctx.Value(lgCallerContextKey{}).(lgCallerContext)
	return v, ok
}

func callerFromContext(ctx context.Context) plugin.CallerIdentity {
	if caller, ok := callerContextFromContext(ctx); ok {
		return caller.identity
	}
	return plugin.CallerIdentity{
		Surface:  audit.LookingGlass,
		ReadOnly: true,
	}
}

func isAPIPath(p string) bool {
	return p == "/api/looking-glass" || strings.HasPrefix(p, "/api/looking-glass/")
}

func isLGPublicAuthRoute(r *http.Request) bool {
	if strings.HasPrefix(r.URL.Path, lgAssetsPrefix) {
		return true
	}
	if r.URL.Path == lgLoginPath && (r.Method == http.MethodGet || r.Method == http.MethodPost) {
		return true
	}
	if r.URL.Path == lgLogoutPath && r.Method == http.MethodPost {
		return true
	}
	return false
}

// authMiddleware enforces the configured looking-glass auth-mode ("open",
// "secret", or "user") across every route and binds the request's
// plugin.CallerIdentity onto r.Context(). An empty or unrecognized auth-mode
// fails closed with HTTP 401 and a WWW-Authenticate challenge.
func (s *LGServer) authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch s.authMode {
		case zeconfig.LGAuthModeOpen:
			ctx := withLGCallerContext(r.Context(), lgCallerContext{
				identity: s.sharedCaller(r.RemoteAddr),
			})
			next.ServeHTTP(w, r.WithContext(ctx))

		case zeconfig.LGAuthModeSecret:
			s.serveSecretAuth(w, r, next)

		case zeconfig.LGAuthModeUser:
			s.serveUserAuth(w, r, next)

		default:
			// Fail closed on empty or unrecognized AuthMode; never silently open.
			s.writeUnauthorized(w, r, lgBearerChallenge)
		}
	})
}

func (s *LGServer) sharedCaller(remoteAddr string) plugin.CallerIdentity {
	return plugin.CallerIdentity{
		Username:   aaa.ReservedSharedAPIUsername,
		RemoteAddr: remoteAddr,
		Surface:    audit.LookingGlass,
		ReadOnly:   true,
		Authorizer: s.authorizer,
	}
}

func (s *LGServer) rejectSecretAuth(w http.ResponseWriter, r *http.Request) {
	s.recordAuthFailure("", r.RemoteAddr)
	countLGLoginRefused(lgRefusedReasonCredential)
	s.writeUnauthorized(w, r, lgBearerChallenge)
}

// checkSecret checks the shared secret of one request. A non-nil refusal means
// the client filled its budget and the secret was not checked. The attempt holds
// its slot for the check alone, not for the page served after it.
func (s *LGServer) checkSecret(r *http.Request) (bool, *authlimit.Refusal) {
	// The next two requests check no secret, so neither counts against the
	// client: nothing can check one, or the request offers none.
	if !s.secretSet {
		return false, nil
	}
	offered := r.Header.Get("Authorization")
	if offered == "" {
		return false, nil
	}
	attempt, refusal := s.rateLimiter.Begin(r.Context(), r.RemoteAddr, s.now())
	if refusal != nil {
		// The secret names nobody until it is checked, so the line has no username.
		s.rateLimiter.LogRefusal(s.logger, audit.LookingGlass, "", r.RemoteAddr, refusal)
		return false, refusal
	}
	defer attempt.Release()
	if bearerTokenMatches(offered, s.secretHash) {
		return true, nil
	}
	attempt.Fail(s.now())
	return false, nil
}

func (s *LGServer) serveSecretAuth(w http.ResponseWriter, r *http.Request, next http.Handler) {
	accepted, refusal := s.checkSecret(r)
	if refusal != nil {
		s.writeRateLimited(w, r, refusal)
		return
	}
	if !accepted {
		s.rejectSecretAuth(w, r)
		return
	}
	ctx := withLGCallerContext(r.Context(), lgCallerContext{
		identity: s.sharedCaller(r.RemoteAddr),
	})
	next.ServeHTTP(w, r.WithContext(ctx))
}

func (s *LGServer) serveUserAuth(w http.ResponseWriter, r *http.Request, next http.Handler) {
	if isLGPublicAuthRoute(r) {
		next.ServeHTTP(w, r)
		return
	}

	// 1. Valid ze-lg-session cookie.
	if cookie, err := r.Cookie(lgSessionCookieName); err == nil {
		if sess := s.sessions.Validate(cookie.Value); sess != nil {
			ctx := withLGCallerContext(r.Context(), lgCallerContext{
				identity: plugin.CallerIdentity{
					Username:   sess.Username,
					RemoteAddr: r.RemoteAddr,
					Surface:    audit.LookingGlass,
					ReadOnly:   true,
					Authorizer: sess.Authorizer,
				},
				localAnchored:  sess.LocalAnchored,
				userGeneration: sess.UserGeneration,
				loginSet:       sess.LoginSet,
				isRecovery:     sess.IsRecovery,
				sessionToken:   sess.Token,
			})
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}
	}

	// 2. Authorization: Basic credentials (per-request AAA; creates no cookie).
	if username, password, ok := httpsession.ParseBasicAuth(r); ok {
		result, accepted, refusal := s.authenticateUser(r.Context(), username, password, r.RemoteAddr)
		if refusal != nil {
			s.writeRateLimited(w, r, refusal)
			return
		}
		if accepted {
			isRecovery := result.Source == aaa.SourceLocal && slices.Contains(result.Profiles, aaa.ReservedRecoveryProfile)
			ctx := withLGCallerContext(r.Context(), lgCallerContext{
				identity: plugin.CallerIdentity{
					Username:   username,
					RemoteAddr: r.RemoteAddr,
					Surface:    audit.LookingGlass,
					ReadOnly:   true,
					Authorizer: result.Authorizer,
				},
				localAnchored:  result.GrantedByLocalBackend(),
				userGeneration: result.UserGeneration,
				loginSet:       result.LoginSet,
				isRecovery:     isRecovery,
			})
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}
		s.recordAuthFailure(username, r.RemoteAddr)
		countLGLoginRefused(lgRefusedReasonCredential)
		s.writeUnauthorized(w, r, lgBasicChallenge)
		return
	}

	// 3. Any other non-empty Authorization header was a header-authenticated attempt.
	if r.Header.Get("Authorization") != "" {
		s.writeUnauthorized(w, r, lgBasicChallenge)
		return
	}

	// 4. Missing credentials: API paths answer 401; browser /lg/* redirects to /lg/login.
	if isRFC8522Path(r.URL.Path) {
		s.writeUnauthorized(w, r, lgBasicChallenge)
		return
	}
	if isAPIPath(r.URL.Path) {
		s.writeUnauthorized(w, r, lgBasicChallenge)
		return
	}

	returnTo := httpsession.ReturnToForRequest(r, lgDefaultReturnTo, lgLoginPath)
	writeLGLoginRedirect(w, r, returnTo, false)
}

// authenticateUser checks one offered username and password. A non-nil refusal
// means the client filled its budget and the credential was not checked. The
// attempt holds its slot for the check alone, never for the event stream served
// after it.
func (s *LGServer) authenticateUser(ctx context.Context, username, password, remoteAddr string) (aaa.AuthResult, bool, *authlimit.Refusal) {
	// Nothing can check this password, so it does not count against the client.
	if s.authenticate == nil {
		return aaa.AuthResult{}, false, nil
	}
	attempt, refusal := s.rateLimiter.Begin(ctx, remoteAddr, s.now())
	if refusal != nil {
		s.rateLimiter.LogRefusal(s.logger, audit.LookingGlass, username, remoteAddr, refusal)
		return aaa.AuthResult{}, false, refusal
	}
	defer attempt.Release()
	result, err := s.authenticate(ctx, aaa.AuthRequest{
		Username:   username,
		Password:   password,
		RemoteAddr: remoteAddr,
		Service:    loginServiceLG,
	})
	if aaa.Refused(result, err) {
		attempt.Fail(s.now())
	}
	if err != nil {
		return aaa.AuthResult{}, false, nil
	}
	if !result.Authenticated {
		return aaa.AuthResult{}, false, nil
	}
	return result, true, nil
}

// handleUILoginPage serves GET /lg/login in auth-mode user. It always answers
// 200 with the standalone sign-in form, checked hidden return_to, and fixed
// refusal notice when failed=1; it never redirects and never answers 401.
func (s *LGServer) handleUILoginPage(w http.ResponseWriter, r *http.Request) {
	if s.authMode != zeconfig.LGAuthModeUser {
		http.NotFound(w, r)
		return
	}
	returnTo := httpsession.SanitizeReturnTo(r.URL.Query().Get("return_to"), lgDefaultReturnTo, lgLoginPath)
	errMsg := ""
	if r.URL.Query().Get("failed") == "1" {
		errMsg = lgLoginFailedNotice
	}
	s.renderLoginPage(w, http.StatusOK, loginView{
		ReturnTo: returnTo,
		Error:    errMsg,
	})
}

// handleUILoginPost processes POST /lg/login in auth-mode user.
func (s *LGServer) handleUILoginPost(w http.ResponseWriter, r *http.Request) {
	if s.authMode != zeconfig.LGAuthModeUser {
		http.NotFound(w, r)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxLoginFormBytes)
	username := r.FormValue("username")
	password := r.FormValue("password")
	target := httpsession.SanitizeReturnTo(r.FormValue("return_to"), lgDefaultReturnTo, lgLoginPath)

	result, accepted, refusal := s.authenticateUser(r.Context(), username, password, r.RemoteAddr)
	if refusal != nil {
		notice := lgRateLimitNotice
		if refusal.InFlight {
			notice = lgLoginBusyNotice
		}
		countLGLoginRefused(lgRefusedReasonLimit)
		authlimit.SetRefusalHeaders(w.Header(), refusal.RetryAfter)
		s.renderLoginPage(w, http.StatusTooManyRequests, loginView{
			ReturnTo: target,
			Error:    notice,
		})
		return
	}
	if !accepted {
		s.recordAuthFailure(username, r.RemoteAddr)
		countLGLoginRefused(lgRefusedReasonCredential)
		writeLGLoginRedirect(w, r, target, true)
		return
	}

	sess, err := s.sessions.Create(username, result)
	if err != nil {
		s.logger.Error("looking glass session creation failed",
			"code", diagnostic.CodeDoctorInternalDefect,
			"username", username,
			"error", err,
			"fix", "ze show doctor")
		http.Error(w, opererr.New(
			"looking glass session could not be created",
			"the server failed to allocate a new session token",
			"ze show doctor",
		).Error(), http.StatusInternalServerError)
		return
	}

	// Secure follows the listener: plain HTTP is served only where the owner
	// rulings allow it (loopback in credential modes), and a browser drops a
	// Secure cookie set over HTTP.
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: Secure is set whenever the request arrived over TLS
		Name:     lgSessionCookieName,
		Value:    sess.Token,
		Path:     "/",
		MaxAge:   int(httpsession.DefaultTTL.Seconds()),
		Secure:   r.TLS != nil,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})

	if isHTMXRequest(r) {
		w.Header().Set("HX-Redirect", target)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, target, http.StatusSeeOther) //nolint:gosec // G710: target passed httpsession.SanitizeReturnTo, a local path only
}

// handleUILogout invalidates the caller's ze-lg-session cookie and redirects
// to /lg/login.
func (s *LGServer) handleUILogout(w http.ResponseWriter, r *http.Request) {
	if s.authMode != zeconfig.LGAuthModeUser {
		http.NotFound(w, r)
		return
	}
	if cookie, err := r.Cookie(lgSessionCookieName); err == nil {
		if sess := s.sessions.Validate(cookie.Value); sess != nil {
			s.sessions.Invalidate(sess)
		}
	}
	http.SetCookie(w, &http.Cookie{ //nolint:gosec // G124: clears the cookie; Secure follows the listener as at login
		Name:     lgSessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Secure:   r.TLS != nil,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
	if isHTMXRequest(r) {
		w.Header().Set("HX-Redirect", lgLoginPath)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, lgLoginPath, http.StatusSeeOther)
}

func (s *LGServer) renderLoginPage(w http.ResponseWriter, status int, v loginView) {
	var buf bytes.Buffer
	if err := loginPage(v).Render(context.Background(), &buf); err != nil {
		s.logger.Warn("looking glass login page render failed",
			"code", diagnostic.CodeDoctorInternalDefect,
			"error", err,
			"fix", "ze show doctor")
		http.Error(w, opererr.New(
			"looking glass login page failed to render",
			"the server could not render the login form template",
			"ze show doctor",
		).Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if w.Header().Get("Cache-Control") == "" {
		w.Header().Set("Cache-Control", "no-cache")
	}
	w.WriteHeader(status)
	if _, err := w.Write(buf.Bytes()); err != nil {
		s.logger.Warn("looking glass login page write failed",
			"code", diagnostic.CodeDoctorInternalDefect,
			"error", err,
			"fix", "check client connection or ze show doctor")
	}
}

func writeLGLoginRedirect(w http.ResponseWriter, r *http.Request, returnTo string, failed bool) {
	w.Header().Set("Cache-Control", "no-store")
	target := httpsession.LoginRedirectURL(lgLoginPath, returnTo, failed)
	if isHTMXRequest(r) {
		w.Header().Set("HX-Redirect", target)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, target, http.StatusSeeOther) //nolint:gosec // G710: LoginRedirectURL builds the login path around a sanitized local return path
}

func (s *LGServer) writeUnauthorized(w http.ResponseWriter, r *http.Request, challenge string) {
	// RFC 7235 Section 3.1: "The server generating a 401 response MUST send a WWW-Authenticate header field (Section 4.1) containing at least one challenge applicable to the target resource."
	w.Header().Set("WWW-Authenticate", challenge)
	if isRFC8522Path(r.URL.Path) {
		writeRFC8522Error(w, http.StatusUnauthorized, "unauthorized", nil)
		return
	}
	if isAPIPath(r.URL.Path) {
		writeJSONError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	http.Error(w, opererr.New(
		"authentication required",
		"the request carried missing or invalid credentials for the looking glass",
		"ze show system authentication",
	).Error(), http.StatusUnauthorized)
}

func (s *LGServer) writeRateLimited(w http.ResponseWriter, r *http.Request, refusal *authlimit.Refusal) {
	countLGLoginRefused(lgRefusedReasonLimit)
	authlimit.SetRefusalHeaders(w.Header(), refusal.RetryAfter)
	if isRFC8522Path(r.URL.Path) {
		writeRFC8522Error(w, http.StatusTooManyRequests, refusal.Problem("login")+"; retry later", nil)
		return
	}
	if isAPIPath(r.URL.Path) {
		writeJSONError(w, http.StatusTooManyRequests, opererr.New(
			refusal.Problem("login"),
			"this client reached the looking glass limit of refused logins, counting the logins still being checked; wait before retrying, and read the refused logins with the command below",
			"ze show audit | limit action auth-fail | limit surface looking-glass",
		).Error())
		return
	}
	http.Error(w, opererr.New(
		refusal.Problem("login"),
		"this client reached the looking glass limit of refused logins, counting the logins still being checked; wait before retrying, and read the refused logins with the command below",
		"ze show audit | limit action auth-fail | limit surface looking-glass",
	).Error(), http.StatusTooManyRequests)
}

func (s *LGServer) recordAuthFailure(username, remoteAddr string) {
	if s.auditRecorder == nil {
		return
	}
	if err := s.auditRecorder.Record(audit.Entry{
		Actor:      username,
		RemoteAddr: remoteAddr,
		Surface:    audit.LookingGlass,
		Action:     audit.ActionAuthFail,
		Outcome:    audit.OutcomeDenied,
	}); err != nil {
		s.logger.Warn("looking glass audit record failed",
			"code", "doctor-audit-record-failed",
			"action", audit.ActionAuthFail,
			"user", slogutil.BoundText(username),
			"error", err)
	}
}

// callerSessionStillValid reports whether an active /lg/events SSE caller's
// credentials remain valid under auth-mode user. Local users are re-checked
// against live local UserGeneration and aaa.CheckLoginSet; remote users are
// never checked against LocalUsers and are re-checked only against LoginSet.
func (s *LGServer) callerSessionStillValid(ctx context.Context) bool {
	if s.authMode != zeconfig.LGAuthModeUser {
		return true
	}
	callerCtx, ok := callerContextFromContext(ctx)
	if !ok {
		return false
	}
	if callerCtx.sessionToken != "" {
		return s.sessions.Validate(callerCtx.sessionToken) != nil
	}
	if !callerCtx.localAnchored {
		if callerCtx.loginSet == "" {
			return true
		}
		return aaa.CheckLoginSet(callerCtx.identity.Username, callerCtx.loginSet, loginServiceLG) == nil
	}
	if s.localUsers == nil {
		return false
	}
	users, err := s.localUsers()
	// refuse-by-default: guards handleUIEvents -- unreadable local user store fails closed so the SSE stream terminates rather than continuing without revocation checks
	if err != nil {
		s.logger.Warn("looking glass local user lookup failed during stream check",
			"code", diagnostic.CodeDoctorInternalDefect,
			"error", err,
			"fix", "ze show system authentication")
		return false
	}
	for _, u := range users {
		if u.Name != callerCtx.identity.Username {
			continue
		}
		if u.UserGeneration != callerCtx.userGeneration {
			continue
		}
		if callerCtx.isRecovery {
			return true
		}
		if u.LoginSet == "" {
			return true
		}
		return aaa.CheckLoginSet(callerCtx.identity.Username, u.LoginSet, loginServiceLG) == nil
	}
	return false
}

// bearerTokenMatches reports whether an Authorization header value carries the
// expected secret. Fail-closed: a missing header, a wrong scheme, a bare secret
// with no scheme, and the prefix with nothing after it all return false. The
// scheme match is case-insensitive per RFC 7235 Section 2.1; the secret stays
// case-sensitive.
func bearerTokenMatches(header string, want [sha256.Size]byte) bool {
	if len(header) <= len(bearerAuthPrefix) || !strings.EqualFold(header[:len(bearerAuthPrefix)], bearerAuthPrefix) {
		return false
	}
	got := sha256.Sum256([]byte(header[len(bearerAuthPrefix):]))
	return subtle.ConstantTimeCompare(got[:], want[:]) == 1
}
