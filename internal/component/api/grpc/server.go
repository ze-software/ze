// Design: docs/architecture/api/architecture.md -- gRPC API transport
// Related: metrics.go -- source access refusal metrics and default policy
//
// Package grpc provides a gRPC server that exposes the shared API engine
// via protobuf services. All logic lives in the engine; this package is a
// thin adapter handling protobuf marshaling, auth interceptors, and streaming.
package grpc

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/reflection"
	"google.golang.org/grpc/stats"
	"google.golang.org/grpc/status"

	zepb "github.com/ze-software/ze/api/proto"
	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/authlimit"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selfcert"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

var logger = slogutil.LoggerWithDesc("api.grpc", "gRPC management API server")

type transportCompletionKey struct{}

type transportCompletion struct {
	mu     sync.Mutex
	result *api.ExecResult
}

type transportCompletionStatsHandler struct{}

func (transportCompletionStatsHandler) TagRPC(ctx context.Context, _ *stats.RPCTagInfo) context.Context {
	return context.WithValue(ctx, transportCompletionKey{}, &transportCompletion{})
}

func (transportCompletionStatsHandler) HandleRPC(ctx context.Context, rpcStats stats.RPCStats) {
	// grpc-go can end an accepted call before it writes a payload. Both
	// terminal paths release the same response, including failed writes.
	switch rpcStats.(type) {
	case *stats.OutPayload, *stats.End:
	default:
		// Other stats report progress rather than response completion.
		return
	}
	completion, ok := ctx.Value(transportCompletionKey{}).(*transportCompletion)
	if !ok {
		return
	}
	completion.mu.Lock()
	result := completion.result
	completion.result = nil
	completion.mu.Unlock()
	if result != nil {
		result.TransportComplete()
	}
}

func (transportCompletionStatsHandler) TagConn(ctx context.Context, _ *stats.ConnTagInfo) context.Context {
	return ctx
}

func (transportCompletionStatsHandler) HandleConn(context.Context, stats.ConnStats) {}

func completeAfterGRPCResponse(ctx context.Context, result *api.ExecResult) {
	completion, ok := ctx.Value(transportCompletionKey{}).(*transportCompletion)
	if ok {
		completion.mu.Lock()
		completion.result = result
		completion.mu.Unlock()
	}
}

// GRPCConfig holds gRPC server configuration.
// Listeners or ListenAddrs must contain at least one entry; every entry
// becomes a separate listener on the same *grpc.Server. Stop closes all of
// them.
type GRPCConfig struct {
	ListenAddrs    []string                   // e.g. []string{"0.0.0.0:50051", "127.0.0.1:51051"}
	Listeners      []vrfnet.Endpoint          // Scoped endpoints; takes precedence over ListenAddrs.
	Follower       *vrffollow.Follower        // VRF device follower for named network instances. Nil refuses named instances.
	Authentication api.AuthenticationProvider // Live accepted request-authentication generation.
	TLSCert        string
	TLSKey         string
	AuditRecorder  audit.Recorder
	// SourceAccess is the source-address policy enforced at TCP accept, before
	// TLS handshake and gRPC framing. Nil admits every source.
	SourceAccess *sourceaccess.Policy
}

// GRPCServer is the gRPC API server.
// Caller MUST call Stop when done.
// Serve binds every address in GRPCConfig.ListenAddrs before starting any
// serve goroutine; if ANY bind fails the already-bound listeners are closed
// and Serve returns the error.
type GRPCServer struct {
	engine         *api.APIEngine
	sessions       *api.ConfigSessionManager
	authentication api.AuthenticationProvider
	auditRecorder  audit.Recorder
	loginLimiter   *authlimit.Limiter // limits refused credentials per remote client
	// requestCtx ends active RPCs before GracefulStop joins their handlers.
	// Each interceptor preserves its caller context and links it to this lifetime.
	requestCtx    context.Context
	requestCancel context.CancelFunc
	// tlsConfigured records that the server was built with a certificate and
	// key, so its listeners are encrypted. Reconfigure needs it: a reload moving
	// a listener off loopback must apply the same TLS requirement the
	// constructor applies, and the credentials themselves are sealed inside
	// srv's transport options where nothing can read them back.
	tlsConfigured bool
	srv           *grpc.Server
	// configured holds the endpoints passed in by the caller, in original order.
	configured []vrfnet.Endpoint
	// bound holds the actual listen endpoints once Serve has bound them.
	bound        []vrfnet.Endpoint
	listeners    map[vrfnet.Endpoint]*sourceaccess.Listener // bound endpoint -> listener
	follower     *vrffollow.Follower
	openSocket   grpcSocketOpener
	sourceAccess atomic.Pointer[sourceaccess.Policy]
	accessCounts sourceaccess.Counters
	mu           sync.RWMutex
	stopped      bool // set by Stop; Reconfigure checks this
}

// NewGRPCServer creates a gRPC API server with auth interceptor and reflection.
// Requires at least one entry in cfg.Listeners or cfg.ListenAddrs, and a
// credential to check: gRPC serves nobody who did not log in, on loopback too.
func NewGRPCServer(cfg GRPCConfig, engine *api.APIEngine, sessions *api.ConfigSessionManager) (*GRPCServer, error) {
	if engine == nil {
		return nil, errors.New("engine is required")
	}
	endpoints, err := resolveGRPCConfigEndpoints(cfg)
	if err != nil {
		return nil, err
	}

	hasTLS := cfg.TLSCert != "" && cfg.TLSKey != ""
	hasPartialTLS := (cfg.TLSCert != "") != (cfg.TLSKey != "")
	if hasPartialTLS {
		return nil, errors.New("both TLSCert and TLSKey must be set together")
	}

	if err := api.RequireCredential("gRPC API", cfg.Authentication); err != nil {
		return nil, err
	}
	for _, ep := range endpoints {
		if err := checkGRPCListenAddr(ep.Address(), hasTLS); err != nil {
			return nil, err
		}
	}

	s := &GRPCServer{
		engine:         engine,
		sessions:       sessions,
		authentication: cfg.Authentication,
		auditRecorder:  cfg.AuditRecorder,
		loginLimiter:   authlimit.NewRemoteOnly(),
		tlsConfigured:  hasTLS,
		configured:     endpoints,
		listeners:      make(map[vrfnet.Endpoint]*sourceaccess.Listener),
		follower:       cfg.Follower,
		openSocket:     vrfnet.Listen,
	}
	s.accessCounts.Report = countGRPCSourceRefusal
	s.sourceAccess.Store(normalizeGRPCSourceAccess(cfg.SourceAccess))

	// headerOctetsMax bounds the metadata of one call, which a client sends
	// before its credential is checked. grpc-go accepts 16 MB when nothing is
	// set. Ze reads one key, "authorization", which holds a username and a
	// password or a token. The other headers of a call (path, content type, user
	// agent, timeout) take a few hundred octets, so 16 KiB leaves room for a
	// long token and for what a proxy adds.
	const headerOctetsMax = 16 << 10
	opts := []grpc.ServerOption{
		grpc.MaxHeaderListSize(headerOctetsMax),
		grpc.ChainUnaryInterceptor(s.authUnaryInterceptor),
		grpc.ChainStreamInterceptor(s.authStreamInterceptor),
		grpc.StatsHandler(transportCompletionStatsHandler{}),
	}

	// Load TLS credentials if both cert and key are configured.
	if hasTLS {
		cert, err := tls.LoadX509KeyPair(cfg.TLSCert, cfg.TLSKey)
		if err != nil {
			return nil, fmt.Errorf("load TLS cert/key: %w", err)
		}
		creds := credentials.NewTLS(&tls.Config{
			Certificates:     []tls.Certificate{cert},
			MinVersion:       tls.VersionTLS12,
			CurvePreferences: selfcert.DefaultCurvePreferences(),
		})
		opts = append(opts, grpc.Creds(creds))
	}

	s.requestCtx, s.requestCancel = context.WithCancel(context.Background())
	s.srv = grpc.NewServer(opts...)
	zepb.RegisterZeServiceServer(s.srv, &zeServiceImpl{engine: engine})
	zepb.RegisterZeConfigServiceServer(s.srv, &zeConfigServiceImpl{engine: engine, sessions: sessions, auditRecorder: cfg.AuditRecorder})
	reflection.Register(s.srv)

	return s, nil
}

// Serve binds every configured listen address and starts serving. Blocks
// until the server is stopped or an unrecoverable serve error occurs on
// any listener. Bind is all-or-nothing: any bind failure rolls back the
// already-bound listeners and returns the error without entering the
// serve loop.
func (s *GRPCServer) Serve(ctx context.Context) error {
	listeners, err := s.listen(ctx)
	if err != nil {
		return err
	}
	return s.serve(listeners)
}

// Start binds every configured address before returning, then serves in a
// background goroutine. Bind errors are returned synchronously so daemon
// startup can fail closed when an explicit API listener is unavailable.
func (s *GRPCServer) Start(ctx context.Context) (<-chan error, error) {
	listeners, err := s.listen(ctx)
	if err != nil {
		return nil, err
	}
	errCh := make(chan error, 1)
	go func() {
		defer close(errCh)
		if serveErr := s.serve(listeners); serveErr != nil {
			errCh <- serveErr
		}
	}()
	return errCh, nil
}

// currentSourceAccess returns the active source-address policy, defaulting to
// an unrestricted policy if none was stored.
func (s *GRPCServer) currentSourceAccess() *sourceaccess.Policy {
	if p := s.sourceAccess.Load(); p != nil {
		return p
	}
	p := normalizeGRPCSourceAccess(nil)
	s.sourceAccess.Store(p)
	return p
}

// SetSourceAccess replaces the source-address policy on every bound gRPC
// listener without rebinding or closing established connections. A nil policy
// admits every source. Safe for concurrent use.
func (s *GRPCServer) SetSourceAccess(p *sourceaccess.Policy) {
	policy := normalizeGRPCSourceAccess(p)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sourceAccess.Store(policy)
	for _, ln := range s.listeners {
		ln.SetPolicy(policy)
	}
}

func (s *GRPCServer) listen(ctx context.Context) ([]net.Listener, error) {
	lnSlice := make([]net.Listener, 0, len(s.configured))
	lnMap := make(map[vrfnet.Endpoint]*sourceaccess.Listener, len(s.configured))
	bound := make([]vrfnet.Endpoint, 0, len(s.configured))
	for _, ep := range s.configured {
		raw, err := s.openListener(ctx, ep)
		if err != nil {
			for _, prev := range lnSlice {
				if closeErr := prev.Close(); closeErr != nil {
					logger.Warn("gRPC API: close partial listener", "error", closeErr)
				}
			}
			return nil, err
		}
		ln := sourceaccess.NewListener(raw, s.currentSourceAccess(), &s.accessCounts)
		resolvedEp := resolvedGRPCEndpoint(ep, raw)
		lnSlice = append(lnSlice, ln)
		lnMap[resolvedEp] = ln
		bound = append(bound, resolvedEp)
	}

	s.mu.Lock()
	policy := s.currentSourceAccess()
	for _, ln := range lnMap {
		ln.SetPolicy(policy)
	}
	s.bound = bound
	s.listeners = lnMap
	s.mu.Unlock()

	for _, ep := range bound {
		logger.Info("gRPC API server listening", "addr", ep.String())
	}
	return lnSlice, nil
}

func (s *GRPCServer) serve(listeners []net.Listener) error {
	errCh := make(chan error, len(listeners))
	var wg sync.WaitGroup
	for _, ln := range listeners {
		wg.Add(1)
		go func(ln net.Listener) {
			defer wg.Done()
			if serveErr := s.srv.Serve(ln); serveErr != nil &&
				!errors.Is(serveErr, grpc.ErrServerStopped) &&
				!isGRPCClosedConnError(serveErr) {
				errCh <- serveErr
			}
		}(ln)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			return err
		}
	}
	return nil
}

// Stop cancels active RPC contexts, then gracefully joins their handlers and
// closes every bound listener. The caller MUST retain borrowed resources until
// Stop returns; a monitor stream must not wait for its client to stop first.
func (s *GRPCServer) Stop() {
	s.mu.Lock()
	s.stopped = true
	s.mu.Unlock()
	s.requestCancel()
	s.srv.GracefulStop()
}

// Reconfigure migrates listeners to a new set of endpoints.
// Bind-before-close: new listeners start serving before old ones are removed.
// An empty slice closes every open listener while keeping the server alive so
// a later commit or rollback can reopen it.
func (s *GRPCServer) Reconfigure(ctx context.Context, endpoints []vrfnet.Endpoint) error {
	for _, ep := range endpoints {
		if err := ep.Validate(); err != nil {
			return fmt.Errorf("gRPC reconfigure: %w", err)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.stopped {
		return errors.New("gRPC server has been shut down")
	}

	// The constructor's rule, re-applied to the endpoints this reload asks for.
	for _, ep := range endpoints {
		if err := checkGRPCListenAddr(ep.Address(), s.tlsConfigured); err != nil {
			return err
		}
	}

	_, toAdd, toRemove := grpcEndpointDiff(s.bound, endpoints)
	if len(toAdd) == 0 && len(toRemove) == 0 {
		return nil
	}

	type openedGRPCListener struct {
		resolved vrfnet.Endpoint
		ln       *sourceaccess.Listener
	}
	policy := s.currentSourceAccess()
	newLns := make([]*sourceaccess.Listener, 0, len(toAdd))
	opened := make([]openedGRPCListener, 0, len(toAdd))
	resolved := make(map[vrfnet.Endpoint]vrfnet.Endpoint, len(toAdd))
	for _, ep := range toAdd {
		raw, err := s.openListener(ctx, ep)
		if err != nil {
			for _, prev := range newLns {
				if closeErr := prev.Close(); closeErr != nil {
					logger.Warn("gRPC API: close partial listener", "error", closeErr)
				}
			}
			return err
		}
		ln := sourceaccess.NewListener(raw, policy, &s.accessCounts)
		resolvedEp := resolvedGRPCEndpoint(ep, raw)
		newLns = append(newLns, ln)
		opened = append(opened, openedGRPCListener{resolved: resolvedEp, ln: ln})
		resolved[ep] = resolvedEp
	}

	for _, entry := range opened {
		s.listeners[entry.resolved] = entry.ln
		logger.Info("gRPC API listener added", "addr", entry.resolved.String())
		go func(ln net.Listener) {
			if serveErr := s.srv.Serve(ln); serveErr != nil &&
				!errors.Is(serveErr, grpc.ErrServerStopped) &&
				!isGRPCClosedConnError(serveErr) {
				logger.Error("gRPC API serve error", "error", serveErr)
			}
		}(entry.ln)
	}

	for _, ep := range toRemove {
		if ln, ok := s.listeners[ep]; ok {
			logger.Info("gRPC API listener removed", "addr", ep.String())
			if closeErr := ln.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
				logger.Warn("gRPC API close listener", "code", vrffollow.CodeListenUnavailable, "addr", ep.String(), "error", closeErr)
			}
			delete(s.listeners, ep)
		}
	}

	bound := make([]vrfnet.Endpoint, 0, len(endpoints))
	for _, ep := range endpoints {
		if r, ok := resolved[ep]; ok {
			bound = append(bound, r)
		} else if _, ok := s.listeners[ep]; ok {
			bound = append(bound, ep)
		}
	}
	s.bound = bound
	s.configured = append([]vrfnet.Endpoint(nil), endpoints...)
	return nil
}

func isGRPCClosedConnError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "use of closed network connection")
}

// Addresses returns every bound listener in configured order.
// Before Serve binds, Addresses returns the configured endpoints.
func (s *GRPCServer) Addresses() []vrfnet.Endpoint {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if len(s.bound) > 0 {
		out := make([]vrfnet.Endpoint, len(s.bound))
		copy(out, s.bound)
		return out
	}
	out := make([]vrfnet.Endpoint, len(s.configured))
	copy(out, s.configured)
	return out
}

// Address returns the first bound listen address. Retained for callers that
// only want the primary endpoint.
func (s *GRPCServer) Address() string {
	addrs := s.Addresses()
	if len(addrs) == 0 {
		return ""
	}
	return addrs[0].Address()
}

// --- Auth interceptors ---

type callerKeyType struct{}

var callerKey = callerKeyType{}

func callerIdentityFromContext(ctx context.Context) api.CallerIdentity {
	if caller, ok := ctx.Value(callerKey).(api.CallerIdentity); ok {
		return caller
	}
	return api.UnauthenticatedCaller("", audit.GRPC)
}

func usernameFromContext(ctx context.Context) string {
	return callerIdentityFromContext(ctx).Username
}

// wrappedStream overrides ServerStream.Context to inject the authenticated
// identity and its accepted policy generation.
type wrappedStream struct {
	grpc.ServerStream
	ctx context.Context
}

func (w *wrappedStream) Context() context.Context { return w.ctx }

// requestContext keeps caller cancellation, metadata and deadlines while also
// ending the operation when Stop begins. The caller MUST release its link when
// its handler returns; no completed RPC remains registered with the lifetime.
func (s *GRPCServer) requestContext(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(parent)
	stop := context.AfterFunc(s.requestCtx, cancel)
	return ctx, func() { stop(); cancel() }
}

func (s *GRPCServer) authUnaryInterceptor(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	ctx, release := s.requestContext(ctx)
	defer release()
	caller, err := s.checkAuth(ctx)
	if err != nil {
		return nil, err
	}
	return handler(context.WithValue(ctx, callerKey, caller), req)
}

func (s *GRPCServer) authStreamInterceptor(srv any, ss grpc.ServerStream, _ *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
	ctx, release := s.requestContext(ss.Context())
	defer release()
	caller, err := s.checkAuth(ctx)
	if err != nil {
		return err
	}
	wrapped := &wrappedStream{
		ServerStream: ss,
		ctx:          context.WithValue(ctx, callerKey, caller),
	}
	return handler(srv, wrapped)
}

// checkGRPCListenAddr refuses a non-loopback listener without TLS: every RPC
// carries a credential, and it would cross the network in cleartext.
//
// Authentication is not judged here, because no server exists without it
// (NewGRPCServer, api.RequireCredential) and every generation gates every RPC.
// Reload publishes fail-closed staging before moving a listener, so no
// candidate credential is usable on either the old or new address.
func checkGRPCListenAddr(addr string, tlsConfigured bool) error {
	if api.IsLoopbackAddr(addr) {
		return nil
	}
	if !tlsConfigured {
		return fmt.Errorf("non-loopback gRPC listen address %q with authentication requires TLS (set tls-cert and tls-key)", addr)
	}
	return nil
}

// Authenticated reports that every RPC is gated. No generation admits a caller
// who did not log in: one with no authenticator refuses every RPC.
func (s *GRPCServer) Authenticated() bool {
	return s.authentication != nil
}

// checkAuth obtains one immutable generation for the whole RPC. The returned
// caller carries that generation's authorizer through dispatch.
func (s *GRPCServer) checkAuth(ctx context.Context) (api.CallerIdentity, error) {
	authentication := s.authentication()
	remoteAddr := ""
	if p, ok := peer.FromContext(ctx); ok && p.Addr != nil {
		remoteAddr = p.Addr.String()
	}

	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		s.recordAuthFailure(ctx, "")
		return api.CallerIdentity{}, status.Error(codes.Unauthenticated, "missing metadata")
	}
	tokens := md.Get("authorization")
	if len(tokens) == 0 {
		s.recordAuthFailure(ctx, "")
		return api.CallerIdentity{}, status.Error(codes.Unauthenticated, "missing authorization")
	}
	if authentication.Authenticate == nil {
		s.recordAuthFailure(ctx, attemptedBearerUser(tokens[0]))
		return api.CallerIdentity{}, status.Error(codes.Unauthenticated, "authentication unavailable")
	}

	attempt, refusal := s.loginLimiter.Begin(ctx, remoteAddr, time.Now())
	if refusal != nil {
		s.loginLimiter.LogRefusal(logger, audit.GRPC, attemptedBearerUser(tokens[0]), remoteAddr, refusal)
		return api.CallerIdentity{}, grpcRateLimitRefusal(refusal)
	}
	defer attempt.Release()
	// Authenticate reads the accepted configuration alone (buildAPIAuthentication
	// in cmd/ze/hub), so a false answer is always a refused credential.
	authenticated, ok := authentication.Authenticate(tokens[0], loginServiceGRPC)
	if !ok {
		attempt.Fail(time.Now())
		s.recordAuthFailure(ctx, attemptedBearerUser(tokens[0]))
		return api.CallerIdentity{}, status.Error(codes.Unauthenticated, "invalid credentials")
	}
	authenticated.RemoteAddr = remoteAddr
	authenticated.LocalAddr = grpcLocalAddr(ctx)
	authenticated.NetworkInstance = grpcNetworkInstance(ctx)
	authenticated.Surface = audit.GRPC
	return authenticated, nil
}

// grpcRateLimitRefusal answers a call whose client filled its budget of refused
// logins and logins still being checked. The credential the call carries was not
// checked.
func grpcRateLimitRefusal(refusal *authlimit.Refusal) error {
	waitSeconds := max(int64(math.Ceil(refusal.RetryAfter.Seconds())), 1)
	var fix textbuf.Buffer
	fix.Str("wait ").Int(waitSeconds).Str("s, then call again with a valid credential")
	return status.Error(codes.ResourceExhausted, opererr.New(
		refusal.Problem("gRPC API login"),
		"this client reached the limit of refused logins, counting the logins still being checked, so its credential was not checked",
		fix.String(),
	).Error())
}

func (s *GRPCServer) recordAuthFailure(ctx context.Context, actor string) {
	if s.auditRecorder == nil {
		return
	}
	entry := audit.Entry{
		Actor:   actor,
		Surface: audit.GRPC,
		Action:  audit.ActionAuthFail,
		Outcome: audit.OutcomeDenied,
	}
	if p, ok := peer.FromContext(ctx); ok && p.Addr != nil {
		entry.RemoteAddr = p.Addr.String()
	}
	if err := s.auditRecorder.Record(entry); err != nil {
		logger.Warn("gRPC audit record failed", "code", "doctor-audit-record-failed", "action", entry.Action, "actor", slogutil.BoundText(entry.Actor), "error", err)
	}
}

// attemptedBearerUser answers the username a failed call offered in its
// `Bearer <username>:<secret>` authorization metadata, for the actor of the
// auth-fail audit row. It answers "" when the token offers no username (no
// Bearer scheme, or no `:` separator, as in the shared-token form): the empty
// actor, omitted from the row's JSON, records that no user was named, as for
// a call with no metadata at all. It cannot be mistaken for an account,
// because the API authenticator (buildAPIAuthentication in cmd/ze/hub)
// refuses an empty username.
func attemptedBearerUser(header string) string {
	raw, ok := strings.CutPrefix(header, "Bearer ")
	// refuse-by-default: guards GRPCServer.recordAuthFailure -- an empty actor is the audit row's "no username offered", omitted from its JSON
	if !ok {
		return ""
	}
	username, _, ok := strings.Cut(raw, ":")
	// refuse-by-default: guards GRPCServer.recordAuthFailure -- an empty actor is the audit row's "no username offered", omitted from its JSON
	if !ok {
		return ""
	}
	return username
}

// --- ZeService implementation ---

type zeServiceImpl struct {
	zepb.UnimplementedZeServiceServer
	engine *api.APIEngine
}

func (s *zeServiceImpl) Execute(ctx context.Context, req *zepb.CommandRequest) (*zepb.CommandResponse, error) {
	if req.GetCommand() == "" {
		return nil, status.Error(codes.InvalidArgument, "command is required")
	}
	domainReq, buildErr := fromProtoExecuteRequest(req, callerIdentityFromContext(ctx))
	if buildErr != nil {
		return nil, status.Error(codes.InvalidArgument, buildErr.Error())
	}
	result, err := s.engine.Execute(ctx, domainReq)
	if errors.Is(err, api.ErrUnauthorized) {
		return nil, status.Error(codes.PermissionDenied, result.Error)
	}
	response := execResultToProto(result)
	completeAfterGRPCResponse(ctx, result)
	return response, nil
}

func (s *zeServiceImpl) Stream(req *zepb.CommandRequest, stream zepb.ZeService_StreamServer) error {
	if req.GetCommand() == "" {
		return status.Error(codes.InvalidArgument, "command is required")
	}
	domainReq, buildErr := fromProtoStreamRequest(req, callerIdentityFromContext(stream.Context()))
	if buildErr != nil {
		return status.Error(codes.InvalidArgument, buildErr.Error())
	}
	ch, cancel, err := s.engine.Stream(stream.Context(), domainReq)
	if errors.Is(err, api.ErrUnauthorized) {
		return status.Error(codes.PermissionDenied, "unauthorized")
	}
	if err != nil {
		return status.Error(codes.Internal, err.Error())
	}
	defer cancel()

	for {
		select {
		case event, ok := <-ch:
			if !ok {
				return nil
			}
			resp := &zepb.CommandResponse{
				Status: api.StatusDone,
				Data:   []byte(event),
			}
			if sendErr := stream.Send(resp); sendErr != nil {
				return sendErr
			}
		case <-stream.Context().Done():
			return stream.Context().Err()
		}
	}
}

const sessionEndClientClosed = "client-closed"

var errSessionStreamClosed = errors.New("session stream closed")

type sessionStreamWriter struct {
	stream   zepb.ZeService_SessionServer
	openedCh chan struct{}
	done     <-chan struct{}

	openOnce sync.Once
	sendMu   sync.Mutex
	opened   bool
	exited   bool
}

func newSessionStreamWriter(stream zepb.ZeService_SessionServer, done <-chan struct{}) *sessionStreamWriter {
	return &sessionStreamWriter{
		stream:   stream,
		openedCh: make(chan struct{}),
		done:     done,
	}
}

func (w *sessionStreamWriter) sendOpened(msg *zepb.SessionOpened) error {
	w.sendMu.Lock()
	defer w.sendMu.Unlock()
	if w.exited {
		w.closeOpened()
		return errSessionStreamClosed
	}
	err := w.stream.Send(&zepb.SessionServerMessage{
		Payload: &zepb.SessionServerMessage_Opened{Opened: msg},
	})
	if err == nil {
		w.opened = true
	}
	w.closeOpened()
	return err
}

func (w *sessionStreamWriter) abortOpen() {
	w.closeOpened()
}

func (w *sessionStreamWriter) closeOpened() {
	w.openOnce.Do(func() {
		close(w.openedCh)
	})
}

func (w *sessionStreamWriter) sendOutput(streamName string, data []byte) error {
	select {
	case <-w.openedCh:
	case <-w.done:
		return errSessionStreamClosed
	}
	w.sendMu.Lock()
	defer w.sendMu.Unlock()
	if !w.opened {
		return errSessionStreamClosed
	}
	if w.exited {
		return errSessionStreamClosed
	}
	return w.stream.Send(&zepb.SessionServerMessage{
		Payload: &zepb.SessionServerMessage_Output{
			Output: &zepb.SessionOutput{
				Stream: streamName,
				Data:   data,
			},
		},
	})
}

func (w *sessionStreamWriter) sendExit(exit api.SessionExit) error {
	w.sendMu.Lock()
	defer w.sendMu.Unlock()
	w.exited = true
	w.closeOpened()
	return w.stream.Send(&zepb.SessionServerMessage{
		Payload: &zepb.SessionServerMessage_Exit{
			Exit: sessionExitToProto(exit),
		},
	})
}

func (s *zeServiceImpl) Session(stream zepb.ZeService_SessionServer) error {
	first, err := stream.Recv()
	if err != nil {
		if errors.Is(err, io.EOF) {
			return status.Error(codes.InvalidArgument, opererr.New(
				"first session message must be open",
				"a bidirectional session stream cannot carry input, resize, signal or close before opening a command",
				"send a SessionClientMessage with payload open first",
			).Error())
		}
		return err
	}
	openReq, err := fromProtoSessionOpen(first)
	if err != nil {
		return status.Error(codes.InvalidArgument, err.Error())
	}

	sessionCtx, cancelSession := context.WithCancel(stream.Context())
	defer cancelSession()
	writer := newSessionStreamWriter(stream, sessionCtx.Done())

	caller := callerIdentityFromContext(stream.Context())
	handle, err := s.engine.OpenSession(sessionCtx, caller, openReq, writer.sendOutput)
	if err != nil {
		writer.abortOpen()
		return sessionOpenError(err)
	}

	limits := handle.Limits()
	opened := &zepb.SessionOpened{
		SessionId:              handle.ID(),
		IdleTimeoutSeconds:     durationSecondsInt32(limits.IdleTimeout),
		AbsoluteTimeoutSeconds: durationSecondsInt32(limits.AbsoluteTimeout),
	}
	if sendErr := writer.sendOpened(opened); sendErr != nil {
		if closeErr := handle.Close(sessionEndClientClosed); closeErr != nil {
			logger.Warn("gRPC session close after failed open send failed",
				"code", "doctor-internal-defect",
				"session", handle.ID(),
				"error", closeErr)
		}
		_ = handle.Wait()
		return sendErr
	}

	sessionDone := make(chan struct{})
	go s.sessionRecvLoop(stream, handle, sessionDone)

	exit := handle.Wait()
	close(sessionDone)
	if sendErr := writer.sendExit(exit); sendErr != nil {
		return sendErr
	}
	return nil
}

func (s *zeServiceImpl) sessionRecvLoop(stream zepb.ZeService_SessionServer, handle api.SessionHandle, sessionDone <-chan struct{}) {
	for {
		msg, err := stream.Recv()
		if err != nil {
			if sessionAlreadyDone(sessionDone) {
				return
			}
			if closeErr := handle.Close(sessionEndClientClosed); closeErr != nil {
				logger.Warn("gRPC session close on client stream end failed",
					"code", "doctor-internal-defect",
					"session", handle.ID(),
					"error", closeErr)
			}
			return
		}
		if stop := handleSessionClientMessage(handle, msg, sessionDone); stop {
			return
		}
	}
}

func handleSessionClientMessage(handle api.SessionHandle, msg *zepb.SessionClientMessage, sessionDone <-chan struct{}) bool {
	switch payload := msg.GetPayload().(type) {
	case *zepb.SessionClientMessage_Input:
		if payload.Input == nil {
			return false
		}
		if len(payload.Input.GetData()) > 0 {
			if err := handle.WriteInput(payload.Input.GetData()); err != nil {
				warnSessionControlError(handle.ID(), "input", err, sessionDone)
			}
		}
		if payload.Input.GetEof() {
			if err := handle.CloseInput(); err != nil {
				warnSessionControlError(handle.ID(), "input-eof", err, sessionDone)
			}
		}
	case *zepb.SessionClientMessage_Resize:
		if payload.Resize == nil {
			return false
		}
		if err := handle.Resize(int(payload.Resize.GetCols()), int(payload.Resize.GetRows())); err != nil {
			warnSessionControlError(handle.ID(), "resize", err, sessionDone)
		}
	case *zepb.SessionClientMessage_Signal:
		if payload.Signal == nil {
			return false
		}
		if err := handle.Signal(payload.Signal.GetSignal()); err != nil {
			warnSessionControlError(handle.ID(), "signal", err, sessionDone)
		}
	case *zepb.SessionClientMessage_Close:
		reason := sessionEndClientClosed
		if payload.Close != nil {
			if requested := payload.Close.GetReason(); requested != "" {
				reason = requested
			}
		}
		if err := handle.Close(reason); err != nil {
			warnSessionControlError(handle.ID(), "close", err, sessionDone)
		}
		return true
	case *zepb.SessionClientMessage_Open:
		// A second open frame is invalid; close the session.
		if err := handle.Close(sessionEndClientClosed); err != nil {
			warnSessionControlError(handle.ID(), "duplicate-open", err, sessionDone)
		}
		return true
	default:
		// The protobuf oneof is open across generated versions; ignore empty/unknown payloads.
	}
	return false
}

func warnSessionControlError(sessionID, op string, err error, sessionDone <-chan struct{}) {
	if sessionAlreadyDone(sessionDone) {
		return
	}
	logger.Warn("gRPC session control operation failed",
		"code", "doctor-internal-defect",
		"session", sessionID,
		"operation", op,
		"error", err)
}

func sessionAlreadyDone(sessionDone <-chan struct{}) bool {
	select {
	case <-sessionDone:
		return true
	default:
		return false
	}
}

func fromProtoSessionOpen(msg *zepb.SessionClientMessage) (api.SessionOpenRequest, error) {
	openPayload, ok := msg.GetPayload().(*zepb.SessionClientMessage_Open)
	if !ok {
		return api.SessionOpenRequest{}, errors.New("first session message must be open")
	}
	if openPayload.Open == nil {
		return api.SessionOpenRequest{}, errors.New("session open request is required")
	}
	if openPayload.Open.GetCommand() == "" {
		return api.SessionOpenRequest{}, errors.New("command is required")
	}
	if err := api.ValidateParams(openPayload.Open.GetParams()); err != nil {
		return api.SessionOpenRequest{}, err
	}
	var term *api.SessionTerminal
	if pbTerm := openPayload.Open.GetTerminal(); pbTerm != nil {
		term = &api.SessionTerminal{
			Term: pbTerm.GetTerm(),
			Cols: int(pbTerm.GetCols()),
			Rows: int(pbTerm.GetRows()),
		}
	}
	return api.SessionOpenRequest{
		Command:  openPayload.Open.GetCommand(),
		Params:   openPayload.Open.GetParams(),
		Terminal: term,
	}, nil
}

func sessionOpenError(err error) error {
	if errors.Is(err, api.ErrUnauthorized) {
		return status.Error(codes.PermissionDenied, err.Error())
	}
	if errors.Is(err, api.ErrSessionsUnsupported) {
		return status.Error(codes.Unimplemented, err.Error())
	}
	if errors.Is(err, api.ErrNotFound) {
		return status.Error(codes.NotFound, err.Error())
	}
	if _, ok := status.FromError(err); ok {
		return err
	}
	return status.Error(codes.Internal, err.Error())
}

func sessionExitToProto(exit api.SessionExit) *zepb.SessionExit {
	pb := &zepb.SessionExit{
		Signal: exit.Signal,
		Reason: exit.Reason,
	}
	if exit.HasExitStatus {
		if exit.ExitStatus >= math.MinInt32 {
			if exit.ExitStatus <= math.MaxInt32 {
				val := int32(exit.ExitStatus)
				pb.ExitStatus = &val
			}
		}
	}
	if exit.Err != nil {
		pb.Error = exit.Err.Error()
	}
	return pb
}

func durationSecondsInt32(d time.Duration) int32 {
	if d <= 0 {
		return 0
	}
	sec := int64(d / time.Second)
	if sec > math.MaxInt32 {
		return math.MaxInt32
	}
	return int32(sec)
}

func (s *zeServiceImpl) ListCommands(_ context.Context, req *zepb.ListCommandsRequest) (*zepb.ListCommandsResponse, error) {
	cmds, err := s.engine.ListCommands(fromProtoListCommandsRequest(req))
	if err != nil {
		return nil, status.Error(codes.Internal, "command metadata unavailable: "+err.Error())
	}
	resp := &zepb.ListCommandsResponse{
		Commands: make([]*zepb.CommandInfo, len(cmds)),
	}
	for i, cmd := range cmds {
		resp.Commands[i] = commandMetaToProto(cmd)
	}
	return resp, nil
}

func (s *zeServiceImpl) DescribeCommand(_ context.Context, req *zepb.DescribeCommandRequest) (*zepb.CommandDescription, error) {
	cmd, err := s.engine.DescribeCommand(fromProtoDescribeCommandRequest(req))
	if errors.Is(err, api.ErrNotFound) {
		return nil, status.Error(codes.NotFound, s.commandNotFound(req.GetPath()).Error())
	}
	if err != nil {
		return nil, status.Error(codes.Internal, "command metadata unavailable: "+err.Error())
	}
	return &zepb.CommandDescription{Info: commandMetaToProto(cmd)}, nil
}

// The ZeService calls a describe refusal names, as grpcurl takes them: the
// full method name without its leading slash.
var (
	describeCommandMethod = strings.TrimPrefix(zepb.ZeService_DescribeCommand_FullMethodName, "/")
	listCommandsMethod    = strings.TrimPrefix(zepb.ZeService_ListCommands_FullMethodName, "/")
)

// commandNotFound is the NotFound answer of DescribeCommand for a path no
// registered command has, built by api.APIEngine.CommandNotFound in gRPC
// terms. The fix is the ListCommands call with its JSON request: filtered on
// the first word asked when a command starts with it, the full list
// otherwise.
func (s *zeServiceImpl) commandNotFound(path string) *opererr.Error {
	return s.engine.CommandNotFound(path,
		describeCommandMethod+" describes one command this router registers, its path being the command's words separated by spaces",
		listCommandsMethod+" {}",
		listCommandsByPrefix)
}

// listCommandsByPrefix is the ListCommands call, with its JSON request, that
// lists the commands starting with word.
func listCommandsByPrefix(word string) string {
	request, err := json.Marshal(struct {
		Prefix string `json:"prefix"`
	}{Prefix: word})
	if err != nil {
		// Unreachable, as a struct of one string always encodes; the full
		// list is still a call that answers.
		return listCommandsMethod + " {}"
	}
	return listCommandsMethod + " " + string(request)
}

func (s *zeServiceImpl) Complete(_ context.Context, _ *zepb.CompleteRequest) (*zepb.CompleteResponse, error) {
	return nil, status.Error(codes.Unimplemented, "completion not yet implemented")
}

// --- ZeConfigService implementation ---

type zeConfigServiceImpl struct {
	zepb.UnimplementedZeConfigServiceServer
	engine        *api.APIEngine
	sessions      *api.ConfigSessionManager
	auditRecorder audit.Recorder
}

func (s *zeConfigServiceImpl) requireWriteAccess(ctx context.Context, command string) error {
	if err := api.AuthorizeConfigWrite(callerIdentityFromContext(ctx), command); err != nil {
		return status.Error(codes.PermissionDenied, opererr.New(
			err.Error(),
			"the authenticated API account is not permitted to modify configuration",
			"ze show system authorization",
		).Error())
	}
	return nil
}

func (s *zeConfigServiceImpl) GetRunningConfig(ctx context.Context, _ *zepb.Empty) (*zepb.ConfigResponse, error) {
	result, err := s.engine.Execute(ctx, &api.ExecuteRequest{
		Caller:  callerIdentityFromContext(ctx),
		Command: api.CommandShowConfigRunning,
	})
	if errors.Is(err, api.ErrUnauthorized) {
		return nil, status.Error(codes.PermissionDenied, result.Error)
	}
	if err != nil {
		return nil, status.Error(codes.Internal, opererr.New(
			err.Error(),
			"the daemon could not create a configuration editing session",
			"ze show config running",
		).Error())
	}
	// A refusal (no running configuration yet) carries no Data, and marshaling
	// it would answer the config "null" with an OK status.
	if result.Status == api.StatusError {
		return nil, status.Error(codes.Unavailable, opererr.New(
			result.Error,
			"the daemon refused the running configuration request",
			"ze show config running",
		).Error())
	}
	b, jsonErr := json.Marshal(result.Data)
	if jsonErr != nil {
		return nil, status.Error(codes.Internal, opererr.New(
			jsonErr.Error(),
			"the daemon could not encode the running configuration as JSON",
			"ze show config running",
		).Error())
	}
	completeAfterGRPCResponse(ctx, result)
	// `show config running` answers the daemon's applied tree as one JSON
	// object (config/cli handleShowConfigRunning), and that object is the
	// config this RPC returns.
	return &zepb.ConfigResponse{Config: string(b)}, nil
}

func (s *zeConfigServiceImpl) EnterSession(ctx context.Context, _ *zepb.Empty) (*zepb.SessionResponse, error) {
	if s.sessions == nil {
		return nil, status.Error(codes.Unavailable, "config sessions not available")
	}
	if err := s.requireWriteAccess(ctx, plugin.ConfigAuthEdit); err != nil {
		return nil, err
	}
	id, err := s.sessions.Enter(usernameFromContext(ctx))
	if err != nil {
		return nil, status.Error(codes.Internal, opererr.New(
			err.Error(),
			"the daemon could not create a configuration editing session",
			"ze show config running",
		).Error())
	}
	return &zepb.SessionResponse{SessionId: id}, nil
}

func (s *zeConfigServiceImpl) SetConfig(ctx context.Context, req *zepb.ConfigSetRequest) (*zepb.ConfigSetResponse, error) {
	if s.sessions == nil {
		return nil, status.Error(codes.Unavailable, "config sessions not available")
	}
	if err := s.requireWriteAccess(ctx, plugin.ConfigAuthSet); err != nil {
		return nil, err
	}
	if err := validateGRPCConfigPath(req.GetPath()); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if err := s.sessions.SetSegments(usernameFromContext(ctx), req.GetSessionId(), req.GetPath(), req.GetValue()); err != nil {
		return nil, sessionStatusError(err)
	}
	return &zepb.ConfigSetResponse{Success: true}, nil
}

func (s *zeConfigServiceImpl) DeleteConfig(ctx context.Context, req *zepb.ConfigDeleteRequest) (*zepb.ConfigDeleteResponse, error) {
	if s.sessions == nil {
		return nil, status.Error(codes.Unavailable, "config sessions not available")
	}
	if err := s.requireWriteAccess(ctx, plugin.ConfigAuthDelete); err != nil {
		return nil, err
	}
	if err := validateGRPCConfigPath(req.GetPath()); err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	if err := s.sessions.DeleteSegments(usernameFromContext(ctx), req.GetSessionId(), req.GetPath()); err != nil {
		return nil, sessionStatusError(err)
	}
	return &zepb.ConfigDeleteResponse{Success: true}, nil
}

// validateGRPCConfigPath refuses empty words and a single dotted word sent by
// an older client whose proto3 string decodes as a one-element repeated field.
func validateGRPCConfigPath(path []string) *opererr.Error {
	if slices.Contains(path, "") {
		return opererr.New(
			"path contains an empty word",
			"a path is a list of words naming each level and list key, so no word may be empty",
			"remove the empty word from the path list",
		)
	}
	if len(path) == 1 && strings.Contains(path[0], ".") {
		parts := strings.Split(path[0], ".")
		var tb textbuf.Buffer
		for i, part := range parts {
			if i > 0 {
				tb.Byte(' ')
			}
			tb.Str("path: ").Str(strconv.Quote(part))
		}
		return opererr.New(
			"path "+strconv.Quote(path[0])+" is one text",
			"a path is a list of words, because a key such as 192.0.2.53 holds dots",
			tb.String(),
		)
	}
	return nil
}

func (s *zeConfigServiceImpl) DiffSession(ctx context.Context, req *zepb.SessionRequest) (*zepb.DiffResponse, error) {
	if s.sessions == nil {
		return nil, status.Error(codes.Unavailable, "config sessions not available")
	}
	diff, err := s.sessions.Diff(fromProtoSessionRequest(req, usernameFromContext(ctx)))
	if err != nil {
		return nil, sessionStatusError(err)
	}
	return &zepb.DiffResponse{Diff: diff}, nil
}

func (s *zeConfigServiceImpl) VerifySession(ctx context.Context, req *zepb.SessionRequest) (*zepb.VerifyResponse, error) {
	if s.sessions == nil {
		return nil, status.Error(codes.Unavailable, opererr.New(
			"config sessions not available",
			"the daemon has no config session manager configured",
			"start the daemon with configuration storage enabled, or check 'show doctor'",
		).Error())
	}
	if err := s.requireWriteAccess(ctx, plugin.ConfigAuthCommit); err != nil {
		return nil, err
	}
	caller := callerIdentityFromContext(ctx)
	remoteAddr := grpcPeerAddr(ctx, caller.RemoteAddr)
	verifyReq := fromProtoVerifyRequest(req, caller.Username)
	verifyReq.Origin = sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceGRPC, remoteAddr, false, false).
		WithLocalAddr(grpcLocalAddr(ctx)).
		WithNetworkInstance(grpcNetworkInstance(ctx))
	res, err := s.sessions.Verify(verifyReq)
	if err != nil {
		return nil, sessionStatusError(err)
	}
	return verifyResultToProto(res), nil
}

func (s *zeConfigServiceImpl) CommitSession(ctx context.Context, req *zepb.CommitRequest) (*zepb.CommitResponse, error) {
	if s.sessions == nil {
		return nil, status.Error(codes.Unavailable, "config sessions not available")
	}
	if err := s.requireWriteAccess(ctx, plugin.ConfigAuthCommit); err != nil {
		return nil, err
	}
	if req.GetConfirmed() {
		return nil, status.Error(codes.InvalidArgument, opererr.New(
			"confirmed commit is not supported over gRPC",
			"gRPC config sessions do not open an automatic rollback window; setting confirmed=true without rollback could lock out management access",
			"run 'commit confirmed <seconds>' over SSH or the web editor, or set force=true for non-lockout risk warnings",
		).Error())
	}
	caller := callerIdentityFromContext(ctx)
	remoteAddr := grpcPeerAddr(ctx, caller.RemoteAddr)
	detail, _ := s.sessions.Diff(fromProtoSessionRequest(&zepb.SessionRequest{SessionId: req.GetSessionId()}, caller.Username))
	commitReq := fromProtoCommitRequest(req, caller.Username)
	commitReq.Origin = sourceaccess.RemoteCommitOrigin(sourceaccess.SurfaceGRPC, remoteAddr, false, false).
		WithLocalAddr(grpcLocalAddr(ctx)).
		WithNetworkInstance(grpcNetworkInstance(ctx)).
		WithForce(req.GetForce())
	if err := s.sessions.Commit(commitReq); err != nil {
		return nil, sessionStatusError(err)
	}
	s.recordAudit(audit.Entry{
		Actor:      caller.Username,
		RemoteAddr: caller.RemoteAddr,
		Surface:    audit.GRPC,
		Action:     audit.ActionConfigCommit,
		Detail:     detail,
		Outcome:    audit.OutcomeSuccess,
	})
	return &zepb.CommitResponse{Success: true}, nil
}

func (s *zeConfigServiceImpl) DiscardSession(ctx context.Context, req *zepb.SessionRequest) (*zepb.DiscardResponse, error) {
	if s.sessions == nil {
		return nil, status.Error(codes.Unavailable, opererr.New(
			"config sessions not available",
			"the daemon has no config session manager configured",
			"start the daemon with configuration storage enabled, or check 'show doctor'",
		).Error())
	}
	if err := s.requireWriteAccess(ctx, plugin.ConfigAuthDiscard); err != nil {
		return nil, err
	}
	caller := callerIdentityFromContext(ctx)
	detail, _ := s.sessions.Diff(fromProtoSessionRequest(req, caller.Username))
	if err := s.sessions.Discard(fromProtoDiscardRequest(req, caller.Username)); err != nil {
		return nil, sessionStatusError(err)
	}
	s.recordAudit(audit.Entry{
		Actor:      caller.Username,
		RemoteAddr: caller.RemoteAddr,
		Surface:    audit.GRPC,
		Action:     audit.ActionConfigDiscard,
		Detail:     detail,
		Outcome:    audit.OutcomeSuccess,
	})
	return &zepb.DiscardResponse{Success: true}, nil
}

func (s *zeConfigServiceImpl) recordAudit(entry audit.Entry) {
	if s.auditRecorder == nil {
		return
	}
	if err := s.auditRecorder.Record(entry); err != nil {
		logger.Warn("gRPC audit record failed", "code", "doctor-audit-record-failed", "action", entry.Action, "actor", slogutil.BoundText(entry.Actor), "error", err)
	}
}

// grpcPeerAddr returns the committing RPC's live peer address from gRPC
// transport context, falling back to fallback when ctx carries no peer.
func grpcPeerAddr(ctx context.Context, fallback string) string {
	if p, ok := peer.FromContext(ctx); ok {
		if p.Addr != nil {
			return p.Addr.String()
		}
	}
	return fallback
}

// grpcLocalAddr returns the address of this router that the RPC's connection reached, or
// empty when ctx carries none.
func grpcLocalAddr(ctx context.Context) string {
	if p, ok := peer.FromContext(ctx); ok {
		if p.LocalAddr != nil {
			return p.LocalAddr.String()
		}
	}
	return ""
}

// grpcNetworkInstance returns the named network instance of the listener that
// accepted the RPC's connection, or empty for the default instance.
func grpcNetworkInstance(ctx context.Context) string {
	if p, ok := peer.FromContext(ctx); ok {
		if p.LocalAddr != nil {
			return sourceaccess.AddrNetworkInstance(p.LocalAddr)
		}
	}
	return ""
}

// refusalWithOwnFix answers text as an operator error when its last line is
// already a fix. A config validation refusal lists each failure indented under
// its heading, with the failure's own fix as an indented "  fix: set ..."
// line, so the final fix line loses its indentation and becomes the refusal's
// fix; every other byte, the earlier failures and their fixes included, is
// kept. Text whose last line is not a fix answers false.
func refusalWithOwnFix(text string) (*opererr.Error, bool) {
	cut := strings.LastIndexByte(text, '\n')
	if cut < 0 {
		return nil, false
	}
	last := strings.TrimLeft(text[cut+1:], " \t")
	if !strings.HasPrefix(last, "fix: ") {
		return nil, false
	}
	// A text FromRendered refuses (no explanation between heading and fix)
	// is no complete refusal, so it is wrapped like any other error.
	refusal, incomplete := opererr.FromRendered(text[:cut+1] + last)
	return refusal, incomplete == nil
}

// sessionStatusError maps config session errors to gRPC status codes.
// ConfigConflictError becomes Aborted, ErrSessionForbidden becomes
// PermissionDenied, and other errors become InvalidArgument.
func sessionStatusError(err error) error {
	if conflictErr, ok := errors.AsType[*api.ConfigConflictError](err); ok {
		return status.Error(codes.Aborted, opererr.New(
			conflictErr.Problem(),
			"the committed configuration changed since this gRPC session started, so applying the session delta would overwrite another commit",
			"call DiscardSession, read GetRunningConfig, open a new session with EnterSession, and reapply your change",
		).Error())
	}
	code := codes.InvalidArgument
	if errors.Is(err, api.ErrSessionForbidden) {
		code = codes.PermissionDenied
	}
	// A refusal that already ends with its own fix (a config validation
	// refusal naming the set command that corrects the value) keeps that fix as
	// its last line: wrapping it again would append a second, generic fix after
	// the one that corrects it.
	if refusal, carriesFix := refusalWithOwnFix(err.Error()); carriesFix {
		return status.Error(code, refusal.Error())
	}
	if code == codes.PermissionDenied {
		return status.Error(codes.PermissionDenied, opererr.New(
			err.Error(),
			"the caller does not own or cannot access this configuration session",
			"ze show sessions",
		).Error())
	}
	return status.Error(codes.InvalidArgument, opererr.New(
		err.Error(),
		"the configuration session request could not be completed",
		"ze show sessions",
	).Error())
}
