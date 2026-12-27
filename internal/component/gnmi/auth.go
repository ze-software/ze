// Design: docs/architecture/api/architecture.md -- gNMI authentication, authorization, and stream revocation
// Related: server.go -- Serve installs authUnaryInterceptor and authStreamInterceptor
// Related: set.go -- Set enforces api.AuthorizeConfigWrite and records the real actor
// Related: get.go -- Get authorizes api.CommandShowConfigRunning
// Related: subscribe.go -- Subscribe authorizes reads and revokes stale local STREAM callers

package gnmi

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"math"
	"slices"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/api"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/authlimit"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// gnmiSecretAuthWhy and gnmiSecretAuthFix explain shared-secret refusals in
	// auth-mode secret.
	//nolint:gosec // G101: refusal text that names the secret, no credential
	gnmiSecretAuthWhy = "this gNMI server accepts only requests that carry its shared secret"
	//nolint:gosec // G101: the fix text names the metadata key, no credential
	gnmiSecretAuthFix = "send gRPC metadata 'authorization: Bearer <secret>' with the secret set by environment gnmi secret on the router"

	// gnmiUserAuthProblem, gnmiUserAuthWhy, and gnmiUserAuthFix form the one
	// uniform Unauthenticated message for auth-mode user across missing
	// metadata, unknown username, wrong password, and login-service exclusion
	// so no client can enumerate accounts or policies.
	gnmiUserAuthProblem = "authentication failed: invalid or missing gNMI user credentials"
	gnmiUserAuthWhy     = "this gNMI server requires a valid username and password allowed for the gnmi login service"
	gnmiUserAuthFix     = "send gRPC metadata 'username' and 'password' for an authorized account (for example, gnmic --username <user> --password <password>)"

	// bearerSchemePrefix is the RFC 6750 wire authorization scheme prefix
	// checked case-insensitively in auth-mode secret.
	bearerSchemePrefix = "Bearer "

	// defaultStreamRevocationInterval bounds how quickly an idle STREAM
	// subscription detects a removed or rotated local user when a reload did
	// not emit a config-change notification (for example, SIGHUP).
	defaultStreamRevocationInterval = 200 * time.Millisecond
)

type callerContextKey struct{}

// callerContext carries the authenticated caller identity and session-lifetime
// metadata bound to one gNMI RPC or stream context by checkAuth.
type callerContext struct {
	Caller         plugin.CallerIdentity
	AuthSource     string
	UserGeneration uint64
	LoginSet       string
	IsRecovery     bool
}

// authenticatedStream wraps a grpc.ServerStream so Context returns the
// authenticated context carrying callerContext while retaining cancellation
// and all underlying stream operations.
type authenticatedStream struct {
	grpc.ServerStream
	ctx context.Context
}

// Context returns the authenticated stream context.
func (a *authenticatedStream) Context() context.Context {
	return a.ctx
}

func withCallerContext(ctx context.Context, cc callerContext) context.Context {
	return context.WithValue(ctx, callerContextKey{}, cc)
}

func callerFromContext(ctx context.Context) (callerContext, bool) {
	cc, ok := ctx.Value(callerContextKey{}).(callerContext)
	return cc, ok
}

func peerRemoteAddr(ctx context.Context) string {
	var addr string
	if p, ok := peer.FromContext(ctx); ok {
		if p.Addr != nil {
			addr = p.Addr.String()
		}
	}
	return addr
}

// peerLocalAddr returns the address of this router that the RPC's connection reached, or
// empty when ctx carries none.
func peerLocalAddr(ctx context.Context) string {
	if p, ok := peer.FromContext(ctx); ok {
		if p.LocalAddr != nil {
			return p.LocalAddr.String()
		}
	}
	return ""
}

// peerNetworkInstance returns the network instance of the listener that accepted
// the RPC's connection, or empty for the default instance.
func peerNetworkInstance(ctx context.Context) string {
	if p, ok := peer.FromContext(ctx); ok {
		if p.LocalAddr != nil {
			return sourceaccess.AddrNetworkInstance(p.LocalAddr)
		}
	}
	return ""
}

// authUnaryInterceptor authenticates every unary RPC and attaches the resolved
// callerContext to the handler context.
func (s *Server) authUnaryInterceptor(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	authCtx, err := s.checkAuth(ctx)
	if err != nil {
		return nil, err
	}
	return handler(authCtx, req)
}

// authStreamInterceptor authenticates every streaming RPC and wraps the stream
// so stream.Context() exposes the resolved callerContext.
func (s *Server) authStreamInterceptor(srv any, ss grpc.ServerStream, _ *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
	authCtx, err := s.checkAuth(ss.Context())
	if err != nil {
		return err
	}
	return handler(srv, &authenticatedStream{ServerStream: ss, ctx: authCtx})
}

// checkAuth authenticates an incoming gNMI request according to s.config.AuthMode
// and returns a derived context carrying the resolved callerContext. Empty or
// unrecognized modes fail closed with codes.Unauthenticated.
func (s *Server) checkAuth(ctx context.Context) (context.Context, error) {
	remoteAddr := peerRemoteAddr(ctx)
	switch s.config.AuthMode {
	case zeconfig.GNMIAuthModeUser:
		return s.checkUserAuth(ctx, remoteAddr)
	case zeconfig.GNMIAuthModeSecret:
		return s.checkSecretAuth(ctx, remoteAddr)
	default:
		// Open set: empty or unrecognized auth-mode fails closed.
		s.recordAuthFailure(ctx, "")
		s.recordLoginRefused(loginRefusedReasonCredential)
		return nil, status.Error(codes.Unauthenticated, opererr.New(
			"gNMI authentication mode is not configured",
			"this gNMI server refuses requests when auth-mode is empty or unrecognized",
			"set environment gnmi auth-mode user|secret, commit"+thenRestart(),
		).Error())
	}
}

func (s *Server) checkUserAuth(ctx context.Context, remoteAddr string) (context.Context, error) {
	// The next two requests check no password, so neither counts against the
	// client: nothing can check one, or the request offers none.
	if s.config.Authenticator == nil {
		s.recordAuthFailure(ctx, "")
		s.recordLoginRefused(loginRefusedReasonCredential)
		return nil, gnmiUserAuthRefusal()
	}
	user, pass, ok := extractUserMetadata(ctx)
	if !ok {
		s.recordAuthFailure(ctx, user)
		s.recordLoginRefused(loginRefusedReasonCredential)
		return nil, gnmiUserAuthRefusal()
	}

	attempt, refusal := s.rateLimiter.Begin(ctx, remoteAddr, s.currentTime())
	if refusal != nil {
		s.rateLimiter.LogRefusal(logger, audit.GNMI, user, remoteAddr, refusal)
		s.recordLoginRefused(loginRefusedReasonLimit)
		return nil, gnmiRateLimitRefusal(refusal)
	}
	defer attempt.Release()

	res, err := s.config.Authenticator.Authenticate(aaa.AuthRequest{
		Username:   user,
		Password:   pass,
		RemoteAddr: remoteAddr,
		Service:    loginServiceGNMI,
	})
	if aaa.Refused(res, err) {
		attempt.Fail(s.currentTime())
	}
	if err != nil {
		s.recordAuthFailure(ctx, user)
		s.recordLoginRefused(loginRefusedReasonCredential)
		return nil, gnmiUserAuthRefusal()
	}
	if !res.Authenticated {
		s.recordAuthFailure(ctx, user)
		s.recordLoginRefused(loginRefusedReasonCredential)
		return nil, gnmiUserAuthRefusal()
	}

	isRecovery := false
	if res.Source == aaa.SourceLocal {
		isRecovery = slices.Contains(res.Profiles, aaa.ReservedRecoveryProfile)
	}
	cc := callerContext{
		Caller: plugin.CallerIdentity{
			Username:   user,
			RemoteAddr: remoteAddr,
			Surface:    audit.GNMI,
			ReadOnly:   false,
			Authorizer: res.Authorizer,
		},
		AuthSource:     res.Source,
		UserGeneration: res.UserGeneration,
		LoginSet:       res.LoginSet,
		IsRecovery:     isRecovery,
	}
	return withCallerContext(ctx, cc), nil
}

func (s *Server) checkSecretAuth(ctx context.Context, remoteAddr string) (context.Context, error) {
	// The next three requests check no secret, so none counts against the
	// client: nothing can check one, or the request offers none.
	if s.config.Secret == "" {
		s.recordAuthFailure(ctx, "")
		s.recordLoginRefused(loginRefusedReasonCredential)
		return nil, gnmiSecretAuthRefusal("missing secret: this gNMI server has no configured secret")
	}
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		s.recordAuthFailure(ctx, "")
		s.recordLoginRefused(loginRefusedReasonCredential)
		return nil, gnmiSecretAuthRefusal("missing metadata: the gNMI request carries no gRPC metadata")
	}
	vals := md.Get("authorization")
	if len(vals) == 0 {
		s.recordAuthFailure(ctx, "")
		s.recordLoginRefused(loginRefusedReasonCredential)
		return nil, gnmiSecretAuthRefusal("missing authorization: the gNMI request carries no authorization metadata")
	}

	attempt, refusal := s.rateLimiter.Begin(ctx, remoteAddr, s.currentTime())
	if refusal != nil {
		// The secret names nobody until it is checked, so the line has no username.
		s.rateLimiter.LogRefusal(logger, audit.GNMI, "", remoteAddr, refusal)
		s.recordLoginRefused(loginRefusedReasonLimit)
		return nil, gnmiRateLimitRefusal(refusal)
	}
	defer attempt.Release()
	if len(vals) != 1 {
		attempt.Fail(s.currentTime())
		s.recordAuthFailure(ctx, "")
		s.recordLoginRefused(loginRefusedReasonCredential)
		return nil, gnmiSecretAuthRefusal("invalid authorization format: expected 'Bearer <secret>'")
	}
	if len(vals[0]) <= len(bearerSchemePrefix) {
		attempt.Fail(s.currentTime())
		s.recordAuthFailure(ctx, "")
		s.recordLoginRefused(loginRefusedReasonCredential)
		return nil, gnmiSecretAuthRefusal("invalid authorization format: expected 'Bearer <secret>'")
	}
	if !strings.EqualFold(vals[0][:len(bearerSchemePrefix)], bearerSchemePrefix) {
		attempt.Fail(s.currentTime())
		s.recordAuthFailure(ctx, "")
		s.recordLoginRefused(loginRefusedReasonCredential)
		return nil, gnmiSecretAuthRefusal("invalid authorization format: expected 'Bearer <secret>'")
	}

	got := sha256.Sum256([]byte(vals[0][len(bearerSchemePrefix):]))
	want := sha256.Sum256([]byte(s.config.Secret))
	if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
		attempt.Fail(s.currentTime())
		s.recordAuthFailure(ctx, "")
		s.recordLoginRefused(loginRefusedReasonCredential)
		return nil, gnmiSecretAuthRefusal("invalid secret: the bearer secret does not match this server's secret")
	}

	cc := callerContext{
		Caller: plugin.CallerIdentity{
			Username:   aaa.ReservedSharedAPIUsername,
			RemoteAddr: remoteAddr,
			Surface:    audit.GNMI,
			ReadOnly:   false,
			Authorizer: s.config.Authorizer,
		},
	}
	return withCallerContext(ctx, cc), nil
}

// extractUserMetadata reads single non-empty lowercase username and password
// values from incoming gRPC metadata. Returns the extracted username even when
// password is missing so audit logging can name the attempted actor without
// ever recording password bytes.
func extractUserMetadata(ctx context.Context) (username, password string, ok bool) {
	md, hasMD := metadata.FromIncomingContext(ctx)
	if !hasMD {
		return "", "", false
	}
	users := md.Get("username")
	if len(users) != 1 {
		return "", "", false
	}
	if users[0] == "" {
		return "", "", false
	}
	passwords := md.Get("password")
	if len(passwords) != 1 {
		return users[0], "", false
	}
	if passwords[0] == "" {
		return users[0], "", false
	}
	return users[0], passwords[0], true
}

// authorizeConfigRead verifies that ctx carries an authenticated caller allowed
// to read running configuration (api.CommandShowConfigRunning, read-only).
func (s *Server) authorizeConfigRead(ctx context.Context, rpc string) (callerContext, error) {
	cc, ok := callerFromContext(ctx)
	if !ok {
		s.recordError(rpc, codes.Unauthenticated)
		return callerContext{}, status.Error(codes.Unauthenticated, opererr.New(
			"unauthenticated gNMI "+rpc+" request",
			"no authenticated caller identity was attached to this request",
			"authenticate with gNMI user credentials or shared secret before sending "+rpc,
		).Error())
	}
	if cc.Caller.Authorizer != nil {
		if !cc.Caller.Authorizer.Authorize(cc.Caller.Username, cc.Caller.RemoteAddr, api.CommandShowConfigRunning, true) {
			s.recordError(rpc, codes.PermissionDenied)
			return callerContext{}, status.Error(codes.PermissionDenied, opererr.New(
				"gNMI caller is not authorized to read running configuration",
				"the caller's authorization profile denies "+api.CommandShowConfigRunning,
				"grant "+api.CommandShowConfigRunning+" in system authorization profile, or authenticate as an authorized user",
			).Error())
		}
	}
	return cc, nil
}

// streamCallerAllowed re-verifies whether an open STREAM subscription caller
// remains authenticated. Local users fail closed if LocalUsers is nil, fails,
// removes the user, changes UserGeneration, or excludes gnmi in LoginSet
// (unless local recovery). Remote users never consult LocalUsers and are
// checked only against aaa.CheckLoginSet when carrying a LoginSet.
func (s *Server) streamCallerAllowed(cc callerContext) bool {
	if cc.AuthSource != aaa.SourceLocal {
		if cc.LoginSet == "" {
			return true
		}
		// refuse-by-default: guards handleSubscribeStream -- false ends the open stream when login-service excludes gnmi.
		if err := aaa.CheckLoginSet(cc.Caller.Username, cc.LoginSet, loginServiceGNMI); err != nil {
			logger.Info("gNMI stream revoked: login service no longer permits access",
				"username", cc.Caller.Username, "login_set", cc.LoginSet)
			return false
		}
		return true
	}

	if s.config.LocalUsers == nil {
		logger.Warn("gNMI stream revoked: no live local user source",
			"code", diagnostic.CodeDoctorInternalDefect,
			"username", cc.Caller.Username,
			"fix", "ze show doctor")
		return false
	}
	users, err := s.config.LocalUsers()
	// refuse-by-default: guards handleSubscribeStream -- false ends the open stream when the live local user list cannot be read.
	if err != nil {
		logger.Warn("gNMI stream revoked: cannot read live local user list",
			"code", diagnostic.CodeDoctorInternalDefect,
			"username", cc.Caller.Username,
			"error", err,
			"fix", "ze show doctor")
		return false
	}

	for _, u := range users {
		if u.Name != cc.Caller.Username {
			continue
		}
		if u.UserGeneration != cc.UserGeneration {
			continue
		}
		if cc.IsRecovery {
			return true
		}
		if u.LoginSet == "" {
			return true
		}
		// refuse-by-default: guards handleSubscribeStream -- false ends the open stream when login-service excludes gnmi.
		if checkErr := aaa.CheckLoginSet(cc.Caller.Username, u.LoginSet, loginServiceGNMI); checkErr != nil {
			logger.Info("gNMI stream revoked: login service no longer permits access",
				"username", cc.Caller.Username, "login_set", u.LoginSet)
			return false
		}
		return true
	}
	logger.Info("gNMI stream revoked: local user removed or credentials changed",
		"username", cc.Caller.Username)
	return false
}

func (s *Server) streamNeedsRevocationCheck(cc callerContext) bool {
	if cc.AuthSource == aaa.SourceLocal {
		return true
	}
	return cc.LoginSet != ""
}

func (s *Server) currentTime() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

func (s *Server) recordLoginRefused(reason string) {
	if s.metrics != nil {
		s.metrics.loginRefusedTotal.With(reason).Inc()
	}
}

// recordAuthFailure writes an auth-fail audit entry under audit.GNMI. Actor is
// the attempted username in user mode and empty for opaque secrets; password or
// secret bytes are never written into the audit log.
func (s *Server) recordAuthFailure(ctx context.Context, actor string) {
	entry := audit.Entry{
		Actor:      actor,
		RemoteAddr: peerRemoteAddr(ctx),
		Surface:    audit.GNMI,
		Action:     audit.ActionAuthFail,
		Outcome:    audit.OutcomeDenied,
	}
	s.recordAudit(entry)
}

func gnmiSecretAuthRefusal(problem string) error {
	return status.Error(codes.Unauthenticated, opererr.New(problem, gnmiSecretAuthWhy, gnmiSecretAuthFix).Error())
}

func gnmiUserAuthRefusal() error {
	return status.Error(codes.Unauthenticated, opererr.New(gnmiUserAuthProblem, gnmiUserAuthWhy, gnmiUserAuthFix).Error())
}

func gnmiRateLimitRefusal(refusal *authlimit.Refusal) error {
	waitSeconds := max(int64(math.Ceil(refusal.RetryAfter.Seconds())), 1)
	var fix textbuf.Buffer
	fix.Str("wait ").Int(waitSeconds).Str("s before retrying gNMI authentication with valid credentials")
	return status.Error(codes.ResourceExhausted, opererr.New(
		refusal.Problem("gNMI login"),
		"this client reached the limit of refused logins, counting the logins still being checked, so its credential was not checked",
		fix.String(),
	).Error())
}
