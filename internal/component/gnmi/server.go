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
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"

	gpb "github.com/openconfig/gnmi/proto/gnmi"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/api"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	yangloader "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/authlimit"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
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

// checkGNMIListenAddr enforces defense-in-depth on gNMI listeners with the one
// rule the boot guard, `ze config validate` and `ze doctor` apply
// (zeconfig.GNMIExposure): every listener MUST authenticate, and a non-loopback
// one MUST encrypt the transport with TLS, so credentials and configuration never cross
// the network in clear text. Naming one TLS file counts as asking for TLS here:
// loadTLSCredentials then refuses the half pair with its own message, so Serve
// never falls back to clear text.
func checkGNMIListenAddr(cfg Config) error {
	refusals := zeconfig.GNMIExposure([]string{cfg.ListenAddr}, cfg.authenticates(), cfg.tlsNamed()).Refusals()
	if len(refusals) == 0 {
		return nil
	}
	errs := make([]error, 0, len(refusals))
	for _, r := range refusals {
		errs = append(errs, r)
	}
	return errors.Join(errs...)
}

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
	listener               *sourceaccess.Listener
	sourceAccess           atomic.Pointer[sourceaccess.Policy]
	accessCounts           sourceaccess.Counters
	sourceRefused          atomic.Pointer[metrics.CounterVec]
	mu                     sync.Mutex
	stopped                bool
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

// ServerStatus holds gNMI server state for the show command.
type ServerStatus struct {
	plugin.DataMarker
	Enabled       bool   `json:"enabled"`
	ListenAddress string `json:"listen-address"`
	AuthMode      string `json:"auth-mode,omitempty"`
	SecretSet     bool   `json:"secret-set"`
	TLSConfigured bool   `json:"tls-configured"`
	Subscribers   int    `json:"subscribers"`
}

// Status returns the current gNMI server state.
func (s *Server) Status() ServerStatus {
	st := ServerStatus{
		Enabled:       true,
		ListenAddress: s.Address(),
		AuthMode:      s.config.AuthMode,
		SecretSet:     s.config.Secret != "",
		TLSConfigured: s.config.tlsNamed(), // Serve refuses to listen on material it cannot load
	}
	if s.notifier != nil {
		s.notifier.mu.RLock()
		st.Subscribers = len(s.notifier.clients)
		s.notifier.mu.RUnlock()
	}
	return st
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

// SetSourceAccess replaces the source-address policy on the bound gNMI
// listener without rebinding or closing established RPC streams. A nil policy
// admits every source. Safe for concurrent use.
func (s *Server) SetSourceAccess(p *sourceaccess.Policy) {
	policy := normalizeGNMISourceAccess(p)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sourceAccess.Store(policy)
	if s.listener != nil {
		s.listener.SetPolicy(policy)
	}
}

// Serve starts the gNMI gRPC server on the configured address.
func (s *Server) Serve(ctx context.Context) error {
	// Refuse any listener without authentication, loopback included, and a
	// non-loopback one without TLS, before loading credentials or opening any
	// socket.
	if err := checkGNMIListenAddr(s.config); err != nil {
		return err
	}

	// One chain per kind, the panic boundary first: grpc-go runs a chain's
	// first interceptor outermost, and places a plain UnaryInterceptor outside
	// any chain, so a separate option would leave auth unguarded. Both auth
	// interceptors are always installed regardless of auth-mode so every RPC
	// and stream receives a validated callerContext (or fails closed).
	unary := []grpc.UnaryServerInterceptor{s.containUnaryPanic, s.authUnaryInterceptor}
	stream := []grpc.StreamServerInterceptor{s.containStreamPanic, s.authStreamInterceptor}
	opts := []grpc.ServerOption{
		grpc.ChainUnaryInterceptor(unary...),
		grpc.ChainStreamInterceptor(stream...),
	}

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

	s.srv = grpc.NewServer(opts...)
	gpb.RegisterGNMIServer(s.srv, s)

	var lc net.ListenConfig
	raw, err := lc.Listen(ctx, "tcp", s.config.ListenAddr)
	if err != nil {
		return fmt.Errorf("gnmi: listen %s: %w", s.config.ListenAddr, err)
	}
	s.mu.Lock()
	lis := sourceaccess.NewListener(raw, s.currentSourceAccess(), &s.accessCounts)
	s.listener = lis
	s.mu.Unlock()

	logger.Info("gNMI server listening", "addr", lis.Addr().String())

	go func() {
		<-ctx.Done()
		s.Stop()
	}()

	if err := s.srv.Serve(lis); err != nil {
		s.mu.Lock()
		stopped := s.stopped
		s.mu.Unlock()
		if stopped {
			return nil
		}
		return fmt.Errorf("gnmi: serve: %w", err)
	}
	return nil
}

// Stop gracefully stops the gNMI server.
func (s *Server) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return
	}
	s.stopped = true
	if s.srv != nil {
		s.srv.GracefulStop()
	}
}

// Address returns the bound listener address, or empty if not serving.
func (s *Server) Address() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener == nil {
		return ""
	}
	return s.listener.Addr().String()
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
