// Design: docs/architecture/web-interface.md -- Web server infrastructure
// Related: doctor.go -- the doctor check over this listener's TLS material
// Related: auth.go -- securityHeaders, the wrapper this server puts over its mux
// Related: metrics.go -- source access refusal metrics and default policy

// Package web provides the HTTPS web interface for ze.
//
// The server uses self-signed TLS certificates (ECDSA P-384) that are
// generated on first start and stored via a CertStore interface. Callers
// can also supply pre-existing PEM-encoded certificate and key material
// to skip generation entirely.
//
// Route handlers are registered externally via HandleFunc; the web package
// owns transport (TLS, listen, serve) but not application logic.
package web

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	stdlog "log"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/selfcert"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

var (
	errWebServerAtLeastOneListen     = errors.New("web server: at least one listen address is required")
	errWebServerListenAddressMustNot = errors.New("web server: listen address must not be empty")
	errWebServerCertificateAndKeyPem = errors.New("web server: certificate and key PEM data are required")
	errWebServerShutDown             = errors.New("web server: server has been shut down")
	errWebServerNoCertificate        = errors.New("web server: no TLS certificate installed")
)

// serverLogger is the structured logger for the web server subsystem.
// The auth logger is declared separately in auth.go as "web.auth".
var serverLogger = slogutil.Logger("web.server")

// WebConfig holds the configuration for creating a WebServer.
type WebConfig struct {
	// ListenAddrs is the list of default-instance addresses to bind (e.g.,
	// []string{"127.0.0.1:8443"}). Used when Listeners is empty.
	ListenAddrs []string

	// Listeners is the list of network-instance-qualified endpoints to bind.
	// When non-empty, Listeners takes precedence over ListenAddrs. Every entry
	// becomes a separate listener on the same *http.Server; Shutdown closes all
	// of them.
	Listeners []vrfnet.Endpoint

	// Follower tracks VRF devices for listeners in named network instances.
	// Required whenever Listeners or Reconfigure includes a named instance.
	Follower *vrffollow.Follower

	// CertPEM is optional PEM-encoded certificate data for the default instance
	// (or for every listener when InstanceCerts is empty, e.g., a named PKI
	// certificate).
	CertPEM []byte

	// KeyPEM is optional PEM-encoded private key data paired with CertPEM.
	KeyPEM []byte

	// InstanceCerts holds per-instance self-signed certificates keyed by named
	// network instance name. When non-empty, each named-instance listener
	// serves its own certificate while default-instance listeners serve
	// CertPEM/KeyPEM. Leave nil when serving a named PKI certificate on all
	// listeners.
	InstanceCerts map[string]selfcert.PEMPair

	// Logger is the structured logger for the web server.
	// If nil, the package-level web logger is used.
	Logger *slog.Logger

	// SourceAccess is the source-address policy enforced at TCP accept, before
	// TLS handshake. Nil admits every source.
	SourceAccess *sourceaccess.Policy
}

// WebServer is the HTTPS web server.
// Routes are registered via HandleFunc before calling ListenAndServe.
// Callers MUST call Shutdown to release resources when the server is no longer needed.
// ListenAndServe binds every configured endpoint before any serve goroutine
// starts; if ANY bind fails the already-bound listeners are closed and
// ListenAndServe returns the error.
type WebServer struct {
	mux       *http.ServeMux
	tlsConfig *tls.Config
	follower  *vrffollow.Follower
	// openSocket opens a raw socket on a VRF device (or default when empty).
	// Production uses vrfnet.Listen; tests may replace it before serving.
	openSocket webSocketOpener
	// configured holds the endpoints passed in by the caller, in original order.
	configured []vrfnet.Endpoint
	// bound holds the actual bound endpoints once ListenAndServe has bound
	// them. For port 0 this differs from configured. Populated under mu.
	bound []vrfnet.Endpoint
	// listeners maps each bound endpoint (instance + address) to its
	// source-access-wrapped listener. Populated by ListenAndServe, updated by
	// Reconfigure. Protected by mu.
	listeners    map[vrfnet.Endpoint]*sourceaccess.Listener
	sourceAccess atomic.Pointer[sourceaccess.Policy]
	accessCounts sourceaccess.Counters
	mu           sync.RWMutex  // protects bound, configured, listeners, and stopped
	ready        chan struct{} // closed once every listener is bound
	stopped      bool          // set by Shutdown; Reconfigure checks this
	logger       *slog.Logger
	server       *http.Server
	// certs holds the certificate set every handshake reads per connection.
	// Named certificates store a single primary cert with nil byInstance;
	// self-signed multi-instance deployments store one cert per instance.
	// Never nil after NewWebServer returns.
	certs         atomic.Pointer[webCertSet]
	requests      requestOwners
	shutdownOnce  sync.Once
	shutdownError error
	routeClosers  []io.Closer // owned unwrapped route handlers, registered before serving
	routePatterns []string    // every registered pattern, in order, written before serving
}

// NewWebServer creates a new WebServer from the given configuration.
// It requires TLS material (CertPEM/KeyPEM and/or InstanceCerts) and at least
// one configured endpoint in cfg.Listeners or cfg.ListenAddrs.
func NewWebServer(cfg WebConfig) (*WebServer, error) {
	configured, err := resolveWebConfigEndpoints(cfg)
	if err != nil {
		return nil, err
	}

	log := cfg.Logger
	if log == nil {
		log = serverLogger
	}

	certSet, err := buildWebCertSet(cfg.CertPEM, cfg.KeyPEM, cfg.InstanceCerts)
	if err != nil {
		return nil, err
	}

	tlsCfg := &tls.Config{
		MinVersion:       tls.VersionTLS12,
		CurvePreferences: selfcert.DefaultCurvePreferences(),
	}

	mux := http.NewServeMux()

	srv := &WebServer{
		mux:        mux,
		tlsConfig:  tlsCfg,
		follower:   cfg.Follower,
		openSocket: vrfnet.Listen,
		configured: configured,
		listeners:  make(map[vrfnet.Endpoint]*sourceaccess.Listener),
		ready:      make(chan struct{}),
		logger:     log,
		server: &http.Server{
			// Addr is informational; a multi-listener server binds via Serve(ln)
			// and does not use Server.Addr for ListenAndServe.
			Addr:      configured[0].Address(),
			Handler:   serverHandler(mux),
			TLSConfig: tlsCfg,
			// Timeouts prevent slow clients from holding connections indefinitely.
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       120 * time.Second,
			// Suppress TLS handshake errors from browsers rejecting self-signed certs.
			ErrorLog: stdlog.New(io.Discard, "", 0),
		},
	}
	srv.server.Handler = srv.serveRequest(limitStrangerBody(strangerBodyMax, serverHandler(mux)))

	// Move certificate selection behind a per-handshake lookup. crypto/tls
	// consults GetCertificate for every handshake, picking either the named
	// certificate or the accepting listener's network-instance self-signed
	// certificate with no rebind and no dropped connection. Certificates stays
	// empty so the two can never disagree about what is being served.
	srv.certs.Store(certSet)
	tlsCfg.GetCertificate = srv.getCertificate
	srv.accessCounts.Report = countWebSourceRefusal
	srv.sourceAccess.Store(normalizeWebSourceAccess(cfg.SourceAccess))

	return srv, nil
}

// getCertificate is the tls.Config.GetCertificate callback. For a named
// certificate it serves the shared primary certificate on every listener; for
// per-instance self-signed certificates it serves the certificate matching the
// accepting listener's network instance (vrfnet.AddrNetworkInstance).
func (s *WebServer) getCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	set := s.certs.Load()
	if set == nil {
		return nil, errWebServerNoCertificate
	}
	if set.byInstance != nil {
		var inst string
		if hello != nil && hello.Conn != nil {
			inst = vrfnet.AddrNetworkInstance(hello.Conn.LocalAddr())
		}
		if inst != "" {
			if cert, ok := set.byInstance[inst]; ok {
				return cert, nil
			}
			return nil, errWebServerNoCertificate
		}
		if set.primary != nil {
			return set.primary, nil
		}
		return nil, errWebServerNoCertificate
	}
	if set.primary == nil {
		return nil, errWebServerNoCertificate
	}
	return set.primary, nil
}

// UpdateTLSCertificate replaces the certificate served on every subsequent
// handshake across all listeners (used for named certificates or default-only
// self-signed certificates). Bound listeners are untouched, so open connections
// (including SSE streams) survive the rotation.
//
// It is fail-closed on bad material: material that does not parse is refused and
// the previously installed certificate keeps serving.
func (s *WebServer) UpdateTLSCertificate(certPEM, keyPEM []byte) error {
	if len(certPEM) == 0 || len(keyPEM) == 0 {
		return errWebServerCertificateAndKeyPem
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return fmt.Errorf("web server: rotate TLS certificate: %w", err)
	}
	s.certs.Store(&webCertSet{primary: &cert})
	s.logger.Info("web server TLS certificate rotated")
	return nil
}

// UpdateInstanceTLSCertificates replaces the self-signed certificate set served
// per network instance without rebinding sockets. Fail-closed on bad material.
func (s *WebServer) UpdateInstanceTLSCertificates(defaultCertPEM, defaultKeyPEM []byte, byInstance map[string]selfcert.PEMPair) error {
	set, err := buildWebCertSet(defaultCertPEM, defaultKeyPEM, byInstance)
	if err != nil {
		return err
	}
	s.certs.Store(set)
	s.logger.Info("web server per-instance TLS certificates rotated")
	return nil
}

// currentSourceAccess returns the active source-address policy, defaulting to
// an unrestricted policy if none was stored.
func (s *WebServer) currentSourceAccess() *sourceaccess.Policy {
	if p := s.sourceAccess.Load(); p != nil {
		return p
	}
	p := normalizeWebSourceAccess(nil)
	s.sourceAccess.Store(p)
	return p
}

// SetSourceAccess replaces the source-address policy on every bound web
// listener without rebinding or closing established connections. A nil policy
// admits every source. Safe for concurrent use.
func (s *WebServer) SetSourceAccess(p *sourceaccess.Policy) {
	policy := normalizeWebSourceAccess(p)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sourceAccess.Store(policy)
	for _, ln := range s.listeners {
		ln.SetPolicy(policy)
	}
}

// HandleFunc registers a handler function for the given pattern on the server's mux.
// Patterns follow net/http ServeMux conventions (e.g., "GET /api/status").
func (s *WebServer) HandleFunc(pattern string, handler http.HandlerFunc) {
	s.Handle(pattern, handler)
}

// Handle registers a handler for the given pattern on the server's mux. The
// caller MUST register every route before serving.
func (s *WebServer) Handle(pattern string, handler http.Handler) {
	s.mux.Handle(pattern, handler)
	s.routePatterns = append(s.routePatterns, pattern)
}

// RoutePatterns answers every pattern the server registered. ServeMux cannot
// list its own, and a check of the editor's route table needs what the server
// really serves. The caller MUST NOT register a route at the same time.
func (s *WebServer) RoutePatterns() []string {
	return slices.Clone(s.routePatterns)
}

// OwnHandler registers cleanup for a route's unwrapped handler when it owns
// resources. The caller MUST call this once per owned handler before serving,
// before authentication wrappers can hide io.Closer. Shutdown MUST join active
// requests before closing these handlers. Handlers without resources need no
// cleanup implementation.
func (s *WebServer) OwnHandler(handler http.Handler) {
	if closer, ok := handler.(io.Closer); ok {
		s.routeClosers = append(s.routeClosers, closer)
	}
}

// ListenAndServe binds every configured endpoint and starts serving.
// It blocks until the server is shut down or encounters a fatal error.
// The context is used for the initial listener bind; use Shutdown for
// graceful termination of the running server.
//
// Bind is all-or-nothing: if ANY listener fails to bind, the already-bound
// listeners are closed and the bind error is returned without entering the
// serve loop. Partial binding is never accepted.
func (s *WebServer) ListenAndServe(ctx context.Context) error {
	lnSlice := make([]*sourceaccess.Listener, 0, len(s.configured))
	lnMap := make(map[vrfnet.Endpoint]*sourceaccess.Listener, len(s.configured))
	bound := make([]vrfnet.Endpoint, 0, len(s.configured))
	for _, ep := range s.configured {
		raw, err := s.openListener(ctx, ep)
		if err != nil {
			closeAllListeners(lnSlice, s.logger)
			return err
		}
		ln := sourceaccess.NewListener(raw, s.currentSourceAccess(), &s.accessCounts)
		resolvedEp := resolvedEndpoint(ep, ln)
		lnSlice = append(lnSlice, ln)
		lnMap[resolvedEp] = ln
		bound = append(bound, resolvedEp)
	}

	s.mu.Lock()
	policy := s.currentSourceAccess()
	for _, ln := range lnSlice {
		ln.SetPolicy(policy)
	}
	s.bound = bound
	s.listeners = lnMap
	s.mu.Unlock()

	close(s.ready)

	for _, ep := range bound {
		s.logger.Info("web server listening", "address", ep.String())
	}

	return s.serveAll(lnSlice)
}

// serveAll starts a Serve goroutine for each listener and blocks until all exit.
// Returns the first non-shutdown serve error, or nil.
func (s *WebServer) serveAll(lns []*sourceaccess.Listener) error {
	errCh := make(chan error, len(lns))
	var wg sync.WaitGroup
	for _, ln := range lns {
		// Wrap the source-access listener with TLS so refused sources are
		// closed at TCP accept before any TLS handshake begins.
		tlsLn := tls.NewListener(ln, s.tlsConfig)
		wg.Add(1)
		go func(tlsLn net.Listener) {
			defer wg.Done()
			if serveErr := s.server.Serve(tlsLn); serveErr != nil &&
				!errors.Is(serveErr, http.ErrServerClosed) &&
				!isClosedConnError(serveErr) {
				errCh <- serveErr
			}
		}(tlsLn)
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

// Reconfigure migrates the server's listeners to a new set of endpoints.
// New endpoints are bound before old ones are closed, so there is no
// downtime when the old and new sets do not conflict. An empty slice closes
// every open listener while keeping the server alive so a later commit or
// rollback can reopen it. If any new endpoint fails to bind, the error is
// returned and all original listeners remain active (no partial state).
func (s *WebServer) Reconfigure(ctx context.Context, endpoints []vrfnet.Endpoint) error {
	for _, ep := range endpoints {
		if err := ep.Validate(); err != nil {
			return fmt.Errorf("web server reconfigure: %w", err)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.stopped {
		return errWebServerShutDown
	}

	_, toAdd, toRemove := webEndpointDiff(s.bound, endpoints)

	if len(toAdd) == 0 && len(toRemove) == 0 {
		return nil
	}

	// Bind all new endpoints first. On failure, close only newly-bound
	// listeners and return error (original listeners untouched).
	policy := s.currentSourceAccess()
	newLns := make([]*sourceaccess.Listener, 0, len(toAdd))
	newEps := make([]vrfnet.Endpoint, 0, len(toAdd))
	// Maps configured endpoint to its resolved endpoint (differs for port 0).
	resolved := make(map[vrfnet.Endpoint]vrfnet.Endpoint, len(toAdd))
	for _, ep := range toAdd {
		raw, err := s.openListener(ctx, ep)
		if err != nil {
			closeAllListeners(newLns, s.logger)
			return fmt.Errorf("web server reconfigure bind: %w", err)
		}
		ln := sourceaccess.NewListener(raw, policy, &s.accessCounts)
		resolvedEp := resolvedEndpoint(ep, ln)
		newLns = append(newLns, ln)
		newEps = append(newEps, resolvedEp)
		resolved[ep] = resolvedEp
	}

	// Start serving on new listeners.
	for i, ln := range newLns {
		resolvedEp := newEps[i]
		s.listeners[resolvedEp] = ln
		s.logger.Info("web server listener added", "address", resolvedEp.String())
		s.serveOne(ln)
	}

	// Close removed listeners. The Serve goroutine for each exits when its
	// listener is closed (net.ErrClosed).
	for _, ep := range toRemove {
		if ln, ok := s.listeners[ep]; ok {
			s.logger.Info("web server listener removed", "address", ep.String())
			if closeErr := ln.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
				s.logger.Warn("web server close listener", "code", vrffollow.CodeListenUnavailable, "address", ep.String(), "error", closeErr)
			}
			delete(s.listeners, ep)
		}
	}

	// Rebuild bound list in the order of endpoints. For kept endpoints, use
	// the existing resolved form; for added endpoints, use the fresh resolve.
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

// serveOne starts a Serve goroutine for a single listener.
func (s *WebServer) serveOne(ln net.Listener) {
	tlsLn := tls.NewListener(ln, s.tlsConfig)
	go func() {
		if serveErr := s.server.Serve(tlsLn); serveErr != nil &&
			!errors.Is(serveErr, http.ErrServerClosed) &&
			!isClosedConnError(serveErr) {
			s.logger.Error("web server serve error", "error", serveErr)
		}
	}()
}

// isClosedConnError returns true if err is the "use of closed network connection"
// error that net.Listener.Accept returns when the listener is deliberately closed.
func isClosedConnError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "use of closed network connection")
}

// closeAllListeners closes every listener in the slice, logging any errors.
// Used on the bind-failure path to release the partially-acquired set.
func closeAllListeners(listeners []*sourceaccess.Listener, log *slog.Logger) {
	for _, ln := range listeners {
		if closeErr := ln.Close(); closeErr != nil {
			log.Warn("web server: close partial listener", "error", closeErr)
		}
	}
}

// Addresses returns every bound listener, in the order they were
// configured. After ListenAndServe binds, entries reflect the resolved
// ip:port (differing from the configured form when port was 0). Before
// ListenAndServe binds, Addresses returns the configured endpoints.
func (s *WebServer) Addresses() []vrfnet.Endpoint {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if len(s.bound) > 0 {
		return slices.Clone(s.bound)
	}
	return slices.Clone(s.configured)
}

// Address returns the first bound listen address. Retained for callers that
// only care about the primary endpoint; multi-listener callers should use
// Addresses() instead.
func (s *WebServer) Address() string {
	addrs := s.Addresses()
	if len(addrs) == 0 {
		return ""
	}
	return addrs[0].Address()
}

// WaitReady blocks until every listener has bound and the server is ready
// to accept connections, or until ctx is canceled.
func (s *WebServer) WaitReady(ctx context.Context) error {
	select {
	case <-s.ready:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Shutdown seals HTTP admission, grants ctx's network grace, then cancels and
// force-closes remaining requests and joins their handlers. The service MUST
// finish this join before draining history or releasing the borrowed store.
// Expiry of ctx's network allowance permits that forced close; successful close
// and joins complete cleanup. Earlier cancellation and transport failures remain
// errors, including a deadline error not caused by this context's expiration.
// A stuck handler may block this join; the service owner bounds its own wait and
// reports failure. Safe concurrently; later calls join the same shutdown.
func (s *WebServer) Shutdown(ctx context.Context) error {
	s.shutdownOnce.Do(func() {
		s.mu.Lock()
		s.stopped = true
		s.mu.Unlock()
		s.requests.seal()
		s.logger.Info("web server shutting down")
		err := s.server.Shutdown(ctx)
		// Capture the allowance's state before cancellation or Close can block.
		// A transport may return the same sentinel before this context expires.
		graceExpired := false
		if err == context.DeadlineExceeded { //nolint:errorlint // Only the exact native sentinel is grace expiry; a joined transport cause must survive.
			if ctx.Err() == context.DeadlineExceeded {
				graceExpired = true
			}
		}
		s.requests.cancel()
		if err != nil {
			closeError := s.server.Close()
			if graceExpired {
				err = closeError
			} else {
				err = errors.Join(err, closeError)
			}
		}
		s.requests.wait()
		var ownerError error
		for _, closer := range s.routeClosers {
			ownerError = errors.Join(ownerError, closer.Close())
		}
		s.shutdownError = newServerShutdownFailure(err, ownerError)
	})
	return s.shutdownError
}
