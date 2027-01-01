// Design: docs/architecture/api/architecture.md -- gNMI transport for YANG-modeled config
// Related: auth.go -- authentication, authorization, rate limiting, and stream revocation
// Related: capabilities.go -- Capabilities RPC handler
// Related: get.go -- Get RPC handler
// Related: set.go -- Set RPC handler
// Related: subscribe.go -- Subscribe RPC handler
// Related: path.go -- gNMI path translation
// Related: errors.go -- sentinel errors
// Related: tls.go -- loadTLSCredentials, the TLS material Serve refuses to serve without
// Related: metrics.go -- gNMI Prometheus counters and default source access policy

package gnmi

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"

	gpb "github.com/openconfig/gnmi/proto/gnmi"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/api"
	"github.com/ze-software/ze/internal/component/api/rpcguard"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	yangloader "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/authlimit"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

var (
	logger = slogutil.Logger("gnmi")

	globalMu     sync.Mutex
	globalServer *Server
)

// RegisterGlobal stores a reference to the gNMI server for show command access.
func RegisterGlobal(s *Server) {
	globalMu.Lock()
	globalServer = s
	globalMu.Unlock()
}

// LookupServer returns the registered gNMI server, or nil if not running.
func LookupServer() *Server {
	globalMu.Lock()
	defer globalMu.Unlock()
	return globalServer
}

// Config holds gNMI server configuration.
//
// Every listener MUST configure an authenticating mode (user or secret), on
// loopback too. A non-loopback listener MUST also configure TLS (CertFile and
// KeyFile); a loopback one (127.0.0.0/8, ::1) may omit it. Naming either CertFile
// or KeyFile asks for TLS, and Serve then serves TLS or nothing: it never falls
// back to clear text (tls.go).
type Config struct {
	ListenAddr    string
	Listeners     []vrfnet.Endpoint   // Scoped endpoints; takes precedence over ListenAddr.
	Follower      *vrffollow.Follower // VRF device follower for named network instances. Nil refuses named instances.
	AuthMode      string
	Secret        string
	CertFile      string
	KeyFile       string
	AuditRecorder audit.Recorder
	Authenticator aaa.Authenticator
	LocalUsers    func() ([]aaa.UserCredential, error)
	Authorizer    aaa.Authorizer
	RateLimiter   *authlimit.Limiter
	// SourceAccess is the source-address policy enforced at TCP accept, before
	// TLS handshake, authentication, and rate limiting. Nil admits every source.
	SourceAccess *sourceaccess.Policy
}

// tlsNamed reports whether the config names any TLS material, so the
// listener owes TLS. One named file is enough: a lone key is a broken TLS
// config, never a request for clear text.
func (c *Config) tlsNamed() bool {
	if c.CertFile != "" {
		return true
	}
	return c.KeyFile != ""
}

// authenticates reports whether the server configuration enforces client
// authentication (user mode or secret mode with a non-empty secret). An
// empty or unrecognized mode does not authenticate.
func (c *Config) authenticates() bool {
	switch c.AuthMode {
	case zeconfig.GNMIAuthModeUser:
		return true
	case zeconfig.GNMIAuthModeSecret:
		return c.Secret != ""
	default:
		// Open set: an empty or unrecognized auth-mode does not authenticate.
		return false
	}
}

// checkGNMIListenAddrs enforces defense-in-depth on gNMI listeners with the one
// rule the boot guard, `ze config validate` and `ze doctor` apply
// (zeconfig.GNMIExposure): every listener MUST authenticate, and a non-loopback
// one MUST encrypt the transport with TLS, so credentials and configuration never cross
// the network in clear text. Naming one TLS file counts as asking for TLS here:
// loadTLSCredentials then refuses the half pair with its own message, so Serve
// never falls back to clear text.
func checkGNMIListenAddrs(cfg Config, endpoints []vrfnet.Endpoint) error {
	addrs := make([]string, 0, max(len(endpoints), 1))
	for _, ep := range endpoints {
		addrs = append(addrs, ep.Address())
	}
	if len(addrs) == 0 {
		addrs = append(addrs, cfg.ListenAddr)
	}
	refusals := zeconfig.GNMIExposure(addrs, cfg.authenticates(), cfg.tlsNamed()).Refusals()
	if len(refusals) == 0 {
		return nil
	}
	errs := make([]error, 0, len(refusals))
	for _, r := range refusals {
		errs = append(errs, r)
	}
	return errors.Join(errs...)
}

const (
	listenerStateListening = "listening"
	listenerStateWaiting   = "waiting"
	defaultListenerName    = "default"
)

// Server implements the gNMI gRPC service.
type Server struct {
	gpb.UnimplementedGNMIServer

	config                 Config
	tree                   func() *zeconfig.Tree
	sessions               *api.ConfigSessionManager
	loader                 func() (*yangloader.Resolved, error)
	notifier               *ChangeNotifier
	auditRecorder          audit.Recorder
	rateLimiter            *authlimit.Limiter
	now                    func() time.Time
	streamRevocationPeriod time.Duration
	srv                    *grpc.Server
	configured             []vrfnet.Endpoint
	bound                  []vrfnet.Endpoint
	listeners              map[vrfnet.Endpoint]*sourceaccess.Listener
	follower               *vrffollow.Follower
	openSocket             gnmiSocketOpener
	sourceAccess           atomic.Pointer[sourceaccess.Policy]
	accessCounts           sourceaccess.Counters
	sourceRefused          atomic.Pointer[metrics.CounterVec]
	mu                     sync.Mutex
	started                bool
	stopped                bool
	stopCh                 chan struct{}
	waitingMu              sync.RWMutex
	waiting                map[vrfnet.Endpoint]bool
	metrics                *gnmiMetrics

	modelsOnce sync.Once
	models     []*gpb.ModelData

	schemaOnce sync.Once
	schema     *zeconfig.Schema
	schemaErr  error
}

// configSchema returns the config schema the path translation reads, built
// once from the registered YANG. Safe for concurrent use.
//
// Built once for the server's life, as the model list is (modelsOnce): both
// are correct because the daemon builds its gNMI server after it published
// the modules of its external plugins. NewServer records the server with
// yang.KeepsModuleSet, so a publish after it is refused and neither can
// answer from the set before the publish.
func (s *Server) configSchema() (*zeconfig.Schema, error) {
	s.schemaOnce.Do(func() {
		s.schema, s.schemaErr = zeconfig.YANGSchema()
	})
	return s.schema, s.schemaErr
}

// ListenerStatus holds one gNMI listener row for `show gnmi`.
type ListenerStatus struct {
	Name            string `json:"name"`
	Address         string `json:"address"`
	NetworkInstance string `json:"network-instance"`
	State           string `json:"state"`
}

// ServerStatus holds gNMI server state for the show command.
type ServerStatus struct {
	plugin.DataMarker
	Enabled       bool             `json:"enabled"`
	AuthMode      string           `json:"auth-mode,omitempty"`
	SecretSet     bool             `json:"secret-set"`
	TLSConfigured bool             `json:"tls-configured"`
	Subscribers   int              `json:"subscribers"`
	Listeners     []ListenerStatus `json:"listeners"`
}

// Status returns the current gNMI server state.
func (s *Server) Status() ServerStatus {
	s.mu.Lock()
	started := s.started
	var active []vrfnet.Endpoint
	if started {
		active = slices.Clone(s.bound)
	} else {
		active = slices.Clone(s.configured)
	}
	s.mu.Unlock()

	rows := s.listenerStatusRows(active)
	if !started && len(rows) == 0 && s.config.ListenAddr != "" {
		rows = []ListenerStatus{{
			Name:            defaultListenerName,
			Address:         s.config.ListenAddr,
			NetworkInstance: networkinstance.DefaultName,
			State:           listenerStateListening,
		}}
	}

	st := ServerStatus{
		Enabled:       len(rows) > 0,
		AuthMode:      s.config.AuthMode,
		SecretSet:     s.config.Secret != "",
		TLSConfigured: s.config.tlsNamed(), // Serve refuses to listen on material it cannot load
		Listeners:     rows,
	}
	if s.notifier != nil {
		s.notifier.mu.RLock()
		st.Subscribers = len(s.notifier.clients)
		s.notifier.mu.RUnlock()
	}
	return st
}

type gnmiHostKey struct {
	device string
	host   string
}

func (s *Server) listenerStatusRows(active []vrfnet.Endpoint) []ListenerStatus {
	if len(active) == 0 {
		return nil
	}
	byEndpoint, byHost := s.configuredListenerNames()
	rows := make([]ListenerStatus, 0, len(active))
	for _, ep := range active {
		name := byEndpoint[ep]
		if name == "" {
			if host, _, err := net.SplitHostPort(ep.Address()); err == nil {
				name = byHost[gnmiHostKey{device: ep.Device(), host: host}]
			}
		}
		if name == "" {
			name = defaultListenerName
		}
		inst := ep.Device()
		if inst == "" {
			inst = networkinstance.DefaultName
		}
		state := listenerStateListening
		if s.isWaiting(ep) {
			state = listenerStateWaiting
		}
		rows = append(rows, ListenerStatus{
			Name:            name,
			Address:         ep.Address(),
			NetworkInstance: inst,
			State:           state,
		})
	}
	return rows
}

func (s *Server) configuredListenerNames() (map[vrfnet.Endpoint]string, map[gnmiHostKey]string) {
	if s.tree == nil {
		return nil, nil
	}
	tree := s.tree()
	if tree == nil {
		return nil, nil
	}
	envBlock := tree.GetContainer("environment")
	if envBlock == nil {
		return nil, nil
	}
	gnmiBlock := envBlock.GetContainer("gnmi")
	if gnmiBlock == nil {
		return nil, nil
	}
	entries := gnmiBlock.GetListOrdered("server")
	if len(entries) == 0 {
		return nil, nil
	}
	byEndpoint := make(map[vrfnet.Endpoint]string, len(entries))
	byHost := make(map[gnmiHostKey]string, len(entries))
	for _, entry := range entries {
		host, _ := entry.Value.Get("ip")
		if host == "" {
			host = "0.0.0.0"
		}
		port, _ := entry.Value.Get("port")
		if port == "" {
			port = "9339"
		}
		inst, _ := entry.Value.Get("network-instance")
		ep, err := (zeconfig.ServerEndpoint{Host: host, Port: port, Instance: inst}).Endpoint()
		if err != nil {
			continue
		}
		byEndpoint[ep] = entry.Key
		if port == "0" {
			byHost[gnmiHostKey{device: ep.Device(), host: host}] = entry.Key
		}
	}
	return byEndpoint, byHost
}

// moduleSetKeeperName names, in the refusal of a publish that comes too late
// (yang.PublishExternalModules), what a Server keeps from the module set.
const moduleSetKeeperName = "the gNMI server's config schema and model list"

// NewServer creates a gNMI server.
//
// The server builds its config schema and its model list once, on first use,
// and keeps them. In a process that publishes the modules of external plugins
// (yang.PublishExternalModules), it MUST be called after that publish.
func NewServer(cfg Config, tree func() *zeconfig.Tree, sessions *api.ConfigSessionManager, loader func() (*yangloader.Resolved, error), notifier *ChangeNotifier) *Server {
	yangloader.KeepsModuleSet(moduleSetKeeperName)
	limiter := cfg.RateLimiter
	if limiter == nil {
		limiter = authlimit.NewDefault()
	}
	s := &Server{
		config:                 cfg,
		tree:                   tree,
		sessions:               sessions,
		loader:                 loader,
		notifier:               notifier,
		auditRecorder:          cfg.AuditRecorder,
		rateLimiter:            limiter,
		now:                    time.Now,
		streamRevocationPeriod: defaultStreamRevocationInterval,
		configured:             slices.Clone(cfg.Listeners),
		listeners:              make(map[vrfnet.Endpoint]*sourceaccess.Listener),
		follower:               cfg.Follower,
		openSocket:             vrfnet.Listen,
		stopCh:                 make(chan struct{}),
		waiting:                make(map[vrfnet.Endpoint]bool),
	}
	s.accessCounts.Report = s.countSourceRefusal
	s.sourceAccess.Store(normalizeGNMISourceAccess(cfg.SourceAccess))
	return s
}

// SetMetricsRegistry enables Prometheus instrumentation for gNMI RPCs and
// publishes the RPC panic boundary's ze_task_panics_total{component="gnmi"}.
// Must be called before Serve. Nil registry disables metrics.
func (s *Server) SetMetricsRegistry(reg metrics.Registry) {
	if reg != nil {
		s.metrics = initGNMIMetrics(reg)
		s.sourceRefused.Store(&s.metrics.sourceRefusedTotal)
		rpcGuard.SetMetricsRegistry(reg)
	}
}

func (s *Server) countSourceRefusal(reason string) {
	counter := s.sourceRefused.Load()
	if counter == nil {
		return
	}
	(*counter).With(reason).Inc()
}

func (s *Server) currentSourceAccess() *sourceaccess.Policy {
	if p := s.sourceAccess.Load(); p != nil {
		return p
	}
	p := normalizeGNMISourceAccess(nil)
	s.sourceAccess.Store(p)
	return p
}

// SetSourceAccess replaces the source-address policy on every bound gNMI
// listener without rebinding or closing established RPC streams. A nil policy
// admits every source. Safe for concurrent use.
func (s *Server) SetSourceAccess(p *sourceaccess.Policy) {
	policy := normalizeGNMISourceAccess(p)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sourceAccess.Store(policy)
	for _, ln := range s.listeners {
		ln.SetPolicy(policy)
	}
}

// Serve starts the gNMI gRPC server on every configured listener endpoint.
// Bind is all-or-nothing: if any listener fails to bind, already-bound
// listeners are closed and Serve returns the error. Once started, Serve stays
// alive across Reconfigure calls (including an empty endpoint slice) until Stop
// or ctx cancellation.
func (s *Server) Serve(ctx context.Context) error {
	endpoints, err := resolveGNMIConfigEndpoints(s.config)
	if err != nil {
		// Still run the exposure guard so an unauthenticated config with an
		// empty address reports the authentication refusal consistently.
		if expErr := checkGNMIListenAddrs(s.config, nil); expErr != nil {
			return expErr
		}
		return err
	}

	// Refuse any listener without authentication, loopback included, and a
	// non-loopback one without TLS, before loading credentials or opening any
	// socket.
	if err := checkGNMIListenAddrs(s.config, endpoints); err != nil {
		return err
	}

	// One chain per kind, the panic boundary first: grpc-go runs a chain's
	// first interceptor outermost, and places a plain UnaryInterceptor outside
	// any chain, so a separate option would leave auth unguarded. Both auth
	// interceptors are always installed regardless of auth-mode so every RPC
	// and stream receives a validated callerContext (or fails closed).
	unary := []grpc.UnaryServerInterceptor{s.containUnaryPanic, s.authUnaryInterceptor}
	stream := []grpc.StreamServerInterceptor{s.containStreamPanic, s.authStreamInterceptor}
	opts := append(rpcguard.ServerOptions(),
		grpc.ChainUnaryInterceptor(unary...),
		grpc.ChainStreamInterceptor(stream...),
	)

	// The material loads before anything listens, so a config that names TLS
	// and a file that cannot be read or parsed leaves no socket accepting
	// clear text: Serve returns the operator error and binds nothing.
	if s.config.tlsNamed() {
		creds, err := loadTLSCredentials(s.config.CertFile, s.config.KeyFile)
		if err != nil {
			return err
		}
		opts = append(opts, grpc.Creds(creds))
	}

	grpcSrv := grpc.NewServer(opts...)
	// A call with no login is refused before its message is read.
	grpcSrv.RegisterService(rpcguard.InterceptBeforeDecode(&gpb.GNMI_ServiceDesc), s)

	lnSlice := make([]*sourceaccess.Listener, 0, len(endpoints))
	lnMap := make(map[vrfnet.Endpoint]*sourceaccess.Listener, len(endpoints))
	bound := make([]vrfnet.Endpoint, 0, len(endpoints))
	for _, ep := range endpoints {
		raw, openErr := s.openListener(ctx, ep)
		if openErr != nil {
			for _, prev := range lnSlice {
				if closeErr := prev.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
					logger.Warn("gNMI: close partial listener", "code", vrffollow.CodeListenUnavailable, "error", closeErr)
				}
			}
			return openErr
		}
		ln := sourceaccess.NewListener(raw, s.currentSourceAccess(), &s.accessCounts)
		resolvedEp := resolvedGNMIEndpoint(ep, raw)
		lnSlice = append(lnSlice, ln)
		lnMap[resolvedEp] = ln
		bound = append(bound, resolvedEp)
	}

	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		for _, ln := range lnSlice {
			if closeErr := ln.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
				logger.Warn("gNMI: close listener after stop", "code", vrffollow.CodeListenUnavailable, "error", closeErr)
			}
		}
		return nil
	}
	policy := s.currentSourceAccess()
	for _, ln := range lnMap {
		ln.SetPolicy(policy)
	}
	s.srv = grpcSrv
	s.listeners = lnMap
	s.bound = bound
	s.configured = slices.Clone(endpoints)
	s.started = true
	s.mu.Unlock()

	for _, ep := range bound {
		logger.Info("gNMI server listening", "addr", ep.String())
	}

	errCh := make(chan error, len(lnSlice))
	for _, ln := range lnSlice {
		go s.serveListener(grpcSrv, ln, errCh)
	}

	go s.watchStopContext(ctx)

	select {
	case <-s.stopCh:
		return nil
	case serveErr := <-errCh:
		s.mu.Lock()
		stopped := s.stopped
		s.mu.Unlock()
		if stopped {
			return nil
		}
		return fmt.Errorf("gnmi: serve: %w", serveErr)
	}
}

func (s *Server) watchStopContext(ctx context.Context) {
	select {
	case <-ctx.Done():
		s.Stop()
	case <-s.stopCh:
	}
}

func (s *Server) serveListener(srv *grpc.Server, ln net.Listener, errCh chan<- error) {
	serveErr := srv.Serve(ln)
	if isExpectedGNMIServeExit(serveErr) {
		return
	}
	if errCh != nil {
		select {
		case errCh <- serveErr:
		default:
		}
		return
	}
	logger.Warn("gNMI serve error", "code", vrffollow.CodeListenUnavailable, "error", serveErr)
}

func isExpectedGNMIServeExit(err error) bool {
	if err == nil {
		return true
	}
	if errors.Is(err, grpc.ErrServerStopped) {
		return true
	}
	if errors.Is(err, net.ErrClosed) {
		return true
	}
	return strings.Contains(err.Error(), "use of closed network connection")
}

// Reconfigure migrates listeners to a new set of endpoints.
// Bind-before-close: new listeners start serving before old ones are closed.
// An empty slice closes every open listener while keeping the gRPC server alive
// so a later commit or confirmed-commit rollback can reopen listeners (AC-24).
func (s *Server) Reconfigure(ctx context.Context, endpoints []vrfnet.Endpoint) error {
	for _, ep := range endpoints {
		if err := ep.Validate(); err != nil {
			return fmt.Errorf("gnmi reconfigure: %w", err)
		}
	}
	if len(endpoints) > 0 {
		if err := checkGNMIListenAddrs(s.config, endpoints); err != nil {
			return err
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.stopped {
		return errors.New("gNMI server has been shut down")
	}
	if s.srv == nil {
		return errors.New("gNMI server has not started")
	}

	_, toAdd, toRemove := gnmiEndpointDiff(s.bound, endpoints)
	if len(toAdd) == 0 && len(toRemove) == 0 {
		return nil
	}

	type openedGNMIListener struct {
		resolved vrfnet.Endpoint
		ln       *sourceaccess.Listener
	}
	policy := s.currentSourceAccess()
	opened := make([]openedGNMIListener, 0, len(toAdd))
	resolved := make(map[vrfnet.Endpoint]vrfnet.Endpoint, len(toAdd))
	for _, ep := range toAdd {
		raw, err := s.openListener(ctx, ep)
		if err != nil {
			for _, prev := range opened {
				if closeErr := prev.ln.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
					logger.Warn("gNMI: close partial listener", "code", vrffollow.CodeListenUnavailable, "error", closeErr)
				}
			}
			return err
		}
		ln := sourceaccess.NewListener(raw, policy, &s.accessCounts)
		resolvedEp := resolvedGNMIEndpoint(ep, raw)
		opened = append(opened, openedGNMIListener{resolved: resolvedEp, ln: ln})
		resolved[ep] = resolvedEp
	}

	for _, entry := range opened {
		s.listeners[entry.resolved] = entry.ln
		logger.Info("gNMI listener added", "addr", entry.resolved.String())
		go s.serveListener(s.srv, entry.ln, nil)
	}

	for _, ep := range toRemove {
		if ln, ok := s.listeners[ep]; ok {
			logger.Info("gNMI listener removed", "addr", ep.String())
			if closeErr := ln.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
				logger.Warn("gNMI close listener", "code", vrffollow.CodeListenUnavailable, "addr", ep.String(), "error", closeErr)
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
	s.configured = slices.Clone(endpoints)
	return nil
}

// Stop gracefully stops the gNMI server and closes every listener.
func (s *Server) Stop() {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.stopped = true
	srv := s.srv
	listeners := make([]*sourceaccess.Listener, 0, len(s.listeners))
	for _, ln := range s.listeners {
		listeners = append(listeners, ln)
	}
	s.listeners = make(map[vrfnet.Endpoint]*sourceaccess.Listener)
	s.bound = nil
	close(s.stopCh)
	s.mu.Unlock()

	if srv != nil {
		rpcguard.StopServer(srv, rpcguard.StopGrace)
	}
	for _, ln := range listeners {
		if closeErr := ln.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
			logger.Warn("gNMI close listener", "code", vrffollow.CodeListenUnavailable, "error", closeErr)
		}
	}
}

// Addresses returns every currently bound listener endpoint in configured order.
func (s *Server) Addresses() []vrfnet.Endpoint {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.bound) == 0 {
		return nil
	}
	return slices.Clone(s.bound)
}

// Address returns the first bound listener address, or empty if not serving.
func (s *Server) Address() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.bound) == 0 {
		return ""
	}
	return s.bound[0].Address()
}

func (s *Server) recordError(rpc string, code codes.Code) {
	if s.metrics != nil {
		s.metrics.errorsTotal.With(rpc, code.String()).Inc()
	}
}

func (s *Server) recordAudit(entry audit.Entry) {
	if s.auditRecorder == nil {
		return
	}
	if err := s.auditRecorder.Record(entry); err != nil {
		logger.Warn("gNMI audit record failed", "code", "doctor-audit-record-failed", "action", entry.Action, "actor", entry.Actor, "error", err)
	}
}
