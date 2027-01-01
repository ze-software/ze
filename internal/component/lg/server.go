// Design: docs/architecture/web-interface.md -- Looking glass HTTP server
// Detail: handler_api.go -- Birdwatcher REST API handlers
// Detail: handler_ui.go -- HTMX web UI handlers
// Detail: handler_graph.go -- AS path topology graph handler
// Detail: render.go -- templ component rendering
// Detail: embed.go -- Embedded assets
// Related: metrics.go -- source access refusal metrics and default policy

// Package lg provides the looking glass HTTP server for Ze.
//
// The looking glass exposes BGP session state and route information via
// an HTMX web UI, a birdwatcher-compatible REST API, and the RFC 8522
// Looking Glass Command Set API. It runs as a separate HTTP server from the
// web UI, on its own port. It is read-only in every mode and enforces the
// explicit authentication mode configured in LGConfig.AuthMode ("open",
// "secret", or "user"), failing closed if AuthMode is empty or unrecognized.
//
// Each listener serves HTTPS or plain HTTP (ListenAddr.TLS), so one looking
// glass serves both at once in open mode; in secret and user modes,
// non-loopback listeners require TLS. When a listener serves HTTPS, the caller
// supplies the PEM material: a self-signed certificate, or a chain from the PKI
// store. UpdateTLSCertificate replaces it, and UpdateListenerTLS switches the
// protocol of a bound listener, both on a running server and without rebinding.
//
// All BGP data is accessed via CommandDispatcher, preserving plugin
// isolation. The LG never imports RIB or peer plugin packages directly.
//
// Caller MUST call Shutdown when the server is no longer needed.
package lg

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	stdlog "log"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/aaa"
	"github.com/ze-software/ze/internal/component/aaa/httpsession"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/audit"
	"github.com/ze-software/ze/internal/core/authlimit"
	"github.com/ze-software/ze/internal/core/errorfragment"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/selfcert"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/version"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

var (
	errLgServerAtLeastOneListen            = errors.New("lg server: at least one listen address is required")
	errLgServerListenAddressMustNot        = errors.New("lg server: listen address must not be empty")
	errLgServerCommandDispatcherIsRequired = errors.New("lg server: command dispatcher is required")
	errLgServerTlsEnabledButCertificate    = errors.New("lg server: TLS enabled but certificate/key PEM data missing")
	errLgServerShutDown                    = errors.New("lg server: server has been shut down")
	errLgServerNoCertificate               = errors.New("lg server: no TLS certificate installed")
	// errLgServerNoRecordedProtocol is Reconfigure's refusal of an address no
	// configuration gave a protocol: only a Ze defect in the caller's order
	// reaches it, because the hub names every address through
	// UpdateListenerTLS before it moves the listeners.
	errLgServerNoRecordedProtocol = errors.New("lg server: no protocol recorded for the listen address; UpdateListenerTLS must name it before Reconfigure binds it")
)

// lgLogger is the structured logger for the looking glass subsystem.
var lgLogger = slogutil.Logger("lg.server")

// maxSSEClients limits concurrent SSE connections to prevent resource exhaustion.
const maxSSEClients = 100

// CommandDispatcher sends a command to the engine and returns the typed
// response. It is an alias for the unified plugin.CommandDispatcher every
// surface shares; the looking glass renders the JSON string at its edge via
// CommandDispatcher.JSON carrying the authenticated request's CallerIdentity.
type CommandDispatcher = plugin.CommandDispatcher

// LGConfig holds the configuration for creating an LG server.
type LGConfig struct {
	// ListenAddrs is the list of addresses to bind, each with the protocol it
	// serves. At least one entry is required. Every entry becomes a separate
	// listener on the same *http.Server; Shutdown closes all of them.
	ListenAddrs []ListenAddr

	// CertPEM is PEM-encoded certificate data, required when an entry of
	// ListenAddrs serves TLS. A chain is the leaf first, then one block per
	// intermediate.
	CertPEM []byte

	// KeyPEM is PEM-encoded private key data, required when an entry of
	// ListenAddrs serves TLS.
	KeyPEM []byte

	// InstanceCerts holds per-instance self-signed PEM pairs keyed by network
	// instance name when no named PKI certificate is configured and at least
	// one TLS listener lives in a named network instance. Nil when a named PKI
	// certificate or default-only self-signed certificate serves every listener.
	InstanceCerts map[string]selfcert.PEMPair

	// Follower delivers kernel VRF device notifications for listeners in a
	// named network instance. Nil refuses named network instances.
	Follower *vrffollow.Follower

	// Dispatch is the command dispatcher for querying the BGP engine. It also
	// answers the name of each AS number a page shows, through the resolve
	// component's `resolve cymru asn-name` command (as_names.go).
	// MUST NOT be nil.
	Dispatch CommandDispatcher

	// AuthMode is the effective looking-glass authentication mode ("open",
	// "secret", or "user"). An empty or unrecognized value fails closed.
	AuthMode string

	// Secret is the shared secret gating every route in auth-mode secret. When
	// set in secret mode, every request must carry `Authorization: Bearer <Secret>`;
	// an empty secret in secret mode fails closed.
	Secret string

	// Authenticate validates a named user's credentials against the live AAA
	// chain in auth-mode user. Nil fails closed.
	Authenticate func(ctx context.Context, req aaa.AuthRequest) (aaa.AuthResult, error)

	// LocalUsers returns the accepted local user credentials right now for
	// session-cookie and SSE UserGeneration revocation in auth-mode user.
	LocalUsers func() ([]aaa.UserCredential, error)

	// Authorizer is the live authorization policy attached to shared-identity
	// callers in open and secret modes.
	Authorizer aaa.Authorizer

	// AuditRecorder records authentication failures under audit.LookingGlass.
	AuditRecorder audit.Recorder

	// RateLimiter limits refused logins per client in secret and user modes.
	// If nil, NewLGServer constructs authlimit.NewDefault().
	RateLimiter *authlimit.Limiter

	// NextHopRanges names ranges of next-hop addresses, keyed by the range
	// with its host bits cleared (zeconfig.ExtractLGNextHopRanges). The route
	// table and the next-hop graph show the name of the most specific range
	// beside a next hop inside it. Nil names nothing. UpdateNextHopRanges
	// replaces the list on a running server.
	NextHopRanges map[netip.Prefix]string

	// Hostname is the router name published by the RFC 8522 Looking Glass API
	// (/.well-known/looking-glass/v1/routers and data.router). Empty falls
	// back to os.Hostname(), then "ze".
	Hostname string

	// RFC8522RateLimitPerMin caps requests per client IP per minute on the
	// RFC 8522 API (/.well-known/looking-glass/). Zero selects
	// defaultRFC8522RateLimitPerMin.
	RFC8522RateLimitPerMin int

	// Logger is the structured logger for the LG server.
	// If nil, the package-level lg logger is used.
	Logger *slog.Logger

	// SourceAccess is the source-address policy enforced at TCP accept, before
	// TLS handshake and HTTP parsing. Nil admits every source.
	SourceAccess *sourceaccess.Policy
}

// ListenAddr is one address the looking glass binds, and the protocol it serves
// there.
type ListenAddr struct {
	// Addr is the ip:port to bind (e.g., "0.0.0.0:8443") in the default
	// network instance when Endpoint is zero.
	Addr string
	// Endpoint is the scoped address to bind when set. Takes precedence over
	// Addr so callers can place a listener in a named network instance.
	Endpoint vrfnet.Endpoint
	// TLS is true for HTTPS and false for plain HTTP.
	TLS bool
}

// transportListener is one bound listener of the looking glass. Its Accept
// answers a TLS connection or the bare one, as serveTLS says at that moment, so
// UpdateListenerTLS switches the protocol of an address without closing its
// socket: a connection already accepted keeps the protocol it was accepted
// with, and the next one takes the new one. http.Server handshakes a *tls.Conn
// it is handed and sets Request.TLS from it, so a handler tells the two apart
// per connection (handler_rfc8522.go).
//
// Safe for concurrent use.
type transportListener struct {
	*sourceaccess.Listener
	// tlsCfg is the server's one TLS configuration. Its certificate is read
	// per handshake (LGServer.getCertificate).
	tlsCfg   *tls.Config
	serveTLS atomic.Bool
}

// Accept waits for the next admitted connection and wraps it in TLS when this
// listener serves HTTPS. Refused sources are closed inside sourceaccess.Listener
// before any TLS wrapper is created. The accept error is returned as the
// listener gave it: http.Server reads its type to tell a closed listener from a
// transient fault.
func (l *transportListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	if !l.serveTLS.Load() {
		return conn, nil
	}
	return tls.Server(conn, l.tlsCfg), nil
}

// LGServer is the looking glass HTTP server.
// Routes are registered internally during construction.
// Caller MUST call Shutdown to release resources when the server is no longer needed.
// ListenAndServe binds every address in LGConfig.ListenAddrs before any
// serve goroutine starts; if ANY bind fails the already-bound listeners are
// closed and ListenAndServe returns the error.
type LGServer struct {
	mux *http.ServeMux
	// configured holds the addresses passed in by the caller, in original
	// order, each with its normalized Endpoint and the protocol it serves.
	configured []ListenAddr
	// bound holds the actual listen endpoints once ListenAndServe has bound
	// them. Populated under mu.
	bound        []vrfnet.Endpoint
	listeners    map[vrfnet.Endpoint]*transportListener // bound endpoint -> listener
	sourceAccess atomic.Pointer[sourceaccess.Policy]
	accessCounts sourceaccess.Counters
	// transport is the protocol a configuration gives an endpoint: true for
	// TLS. Reconfigure reads it when it binds an endpoint and refuses one it
	// holds no entry for, so a listener a reload adds, or a rollback puts
	// back, serves the protocol its entry asks for from its first connection.
	// NewLGServer, UpdateListenerTLS and Reconfigure write it.
	transport  map[vrfnet.Endpoint]bool
	follower   *vrffollow.Follower
	openSocket lgSocketOpener
	mu         sync.RWMutex  // protects configured, bound, listeners, transport, stopped
	ready      chan struct{} // closed once every listener is bound
	readyOnce  sync.Once     // prevents double-close panic on ready channel
	stopped    bool          // set by Shutdown; Reconfigure checks this
	logger     *slog.Logger
	server     *http.Server
	// tlsCfg is the one TLS configuration every TLS-serving listener shares. It
	// is built whether or not a listener serves TLS at start, because a reload
	// can switch one to it.
	tlsCfg *tls.Config
	// certs is the certificate set every handshake reads. tls.Config.GetCertificate
	// reads it per handshake rather than per listener, so UpdateTLSCertificate
	// and UpdateInstanceTLSCertificates rotate served material without touching
	// a bound listener. Nil while no certificate was ever installed, which is
	// the state of a server whose listeners all serve plain HTTP. NewLGServer
	// and UpdateListenerTLS refuse a TLS listener on a server that holds none.
	certs      atomic.Pointer[lgCertSet]
	dispatch   CommandDispatcher
	sseClients atomic.Int32 // concurrent SSE connection counter

	// nextHopRanges is the list of named next-hop ranges every page reads. A
	// reload replaces the pointer whole (UpdateNextHopRanges), so a reader
	// sees the old list or the new one. A nil pointer names nothing: it is
	// the state of a server no list was stored in.
	nextHopRanges atomic.Pointer[nextHopRanges]

	// hostname is the router hostname published by RFC 8522 endpoints. Written
	// once in NewLGServer and immutable thereafter.
	hostname string

	// rfc8522Limiter bounds per-client-IP request rate on the RFC 8522 API.
	rfc8522Limiter *rfc8522RateLimiter

	// Authentication, session, rate-limiting, and audit fields (auth.go).
	authMode      string
	secretSet     bool
	secretHash    [sha256.Size]byte
	authenticate  func(ctx context.Context, req aaa.AuthRequest) (aaa.AuthResult, error)
	localUsers    func() ([]aaa.UserCredential, error)
	authorizer    aaa.Authorizer
	auditRecorder audit.Recorder
	rateLimiter   *authlimit.Limiter
	sessions      *httpsession.Store
	now           func() time.Time

	// SSE push and auth re-verification intervals (defaults 5s and 250ms).
	sseTickInterval      time.Duration
	sseAuthCheckInterval time.Duration
}

// NewLGServer creates a new looking glass HTTP server from the given configuration.
// When an entry of cfg.ListenAddrs serves TLS, CertPEM and KeyPEM must be provided.
// Requires at least one entry in cfg.ListenAddrs.
func NewLGServer(cfg LGConfig) (*LGServer, error) {
	if len(cfg.ListenAddrs) == 0 {
		return nil, errLgServerAtLeastOneListen
	}
	configured := make([]ListenAddr, len(cfg.ListenAddrs))
	transport := make(map[vrfnet.Endpoint]bool, len(cfg.ListenAddrs))
	servesTLS := false
	for i, listen := range cfg.ListenAddrs {
		ep, err := listenAddrEndpoint(listen)
		if err != nil {
			return nil, err
		}
		configured[i] = ListenAddr{Addr: ep.Address(), Endpoint: ep, TLS: listen.TLS}
		transport[ep] = listen.TLS
		if listen.TLS {
			servesTLS = true
		}
	}

	if cfg.Dispatch == nil {
		return nil, errLgServerCommandDispatcherIsRequired
	}

	log := cfg.Logger
	if log == nil {
		log = lgLogger
	}

	var certs *lgCertSet
	if servesTLS {
		var err error
		certs, err = buildLGCertSet(cfg.CertPEM, cfg.KeyPEM, cfg.InstanceCerts)
		if err != nil {
			return nil, err
		}
	}

	ranges, rangesErr := newNextHopRanges(cfg.NextHopRanges)
	if rangesErr != nil {
		return nil, rangesErr
	}

	hostname := strings.TrimSpace(cfg.Hostname)
	if hostname == "" {
		if h, hostErr := os.Hostname(); hostErr == nil && strings.TrimSpace(h) != "" {
			hostname = strings.TrimSpace(h)
		} else {
			hostname = "ze"
		}
	}

	rateLimiter := cfg.RateLimiter
	if rateLimiter == nil {
		rateLimiter = authlimit.NewDefault()
	}

	mux := http.NewServeMux()

	s := &LGServer{
		mux:                  mux,
		configured:           configured,
		listeners:            make(map[vrfnet.Endpoint]*transportListener),
		transport:            transport,
		follower:             cfg.Follower,
		openSocket:           vrfnet.Listen,
		ready:                make(chan struct{}),
		logger:               log,
		dispatch:             cfg.Dispatch,
		hostname:             hostname,
		rfc8522Limiter:       newRFC8522RateLimiter(cfg.RFC8522RateLimitPerMin),
		authMode:             cfg.AuthMode,
		secretSet:            cfg.Secret != "",
		secretHash:           sha256.Sum256([]byte(cfg.Secret)),
		authenticate:         cfg.Authenticate,
		localUsers:           cfg.LocalUsers,
		authorizer:           cfg.Authorizer,
		auditRecorder:        cfg.AuditRecorder,
		rateLimiter:          rateLimiter,
		sessions:             httpsession.NewStore(lgSessionCookieName, loginServiceLG, cfg.LocalUsers),
		now:                  time.Now,
		sseTickInterval:      5 * time.Second,
		sseAuthCheckInterval: 250 * time.Millisecond,
		server: &http.Server{
			// Addr is informational; multi-listener serving uses Serve(ln).
			Addr: configured[0].Addr,
			// Timeouts prevent slow clients from holding connections indefinitely.
			ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout:       30 * time.Second,
			WriteTimeout:      60 * time.Second,
			IdleTimeout:       120 * time.Second,
			// Suppress TLS handshake errors from browsers rejecting self-signed certs.
			ErrorLog: stdlog.New(io.Discard, "", 0),
		},
	}
	network.CloseUnreadOnShutdown(s.server)

	// routeRFC8522 intercepts every raw path under /.well-known/looking-glass
	// ahead of the mux so non-canonical paths answer JSend 400 instead of
	// ServeMux's 307 text/html redirect (RFC 8522 Section 2.3).
	//
	// authMiddleware sits between the headers/errorfragment wrappers and the
	// routed mux, so every route -- including any registered later -- enforces
	// the configured auth-mode ("open", "secret", or "user") and binds the
	// caller's plugin.CallerIdentity onto r.Context().
	//
	// errorfragment.Middleware wraps authMiddleware and the mux, so plain-text
	// http.Error refusals answer an htmx request with markup it can swap into
	// the target rather than a bare status line. It is written ONCE here:
	// handler_golden_test.go captures through this same chain, so the daemon and
	// the capture cannot disagree about it.
	s.server.Handler = securityHeaders(errorfragment.Middleware(s.authMiddleware(s.routeRFC8522(mux))))

	s.nextHopRanges.Store(ranges)
	s.accessCounts.Report = countLGSourceRefusal
	s.sourceAccess.Store(normalizeLGSourceAccess(cfg.SourceAccess))

	// The certificate sits behind a per-handshake lookup, and the configuration
	// holds no fixed Certificates list. crypto/tls serves that list ahead of
	// the callback when the client sends no SNI, so a populated one would let
	// the pointer and the wire disagree. A bound listener therefore serves
	// rotated material on its NEXT handshake, with no rebind and no dropped
	// connection. The configuration exists on an all-HTTP server too, because
	// UpdateListenerTLS can switch a listener to it.
	if certs != nil {
		s.certs.Store(certs)
	}
	s.tlsCfg = &tls.Config{
		MinVersion:       tls.VersionTLS12,
		CurvePreferences: selfcert.DefaultCurvePreferences(),
		GetCertificate:   s.getCertificate,
	}
	s.server.TLSConfig = s.tlsCfg

	// Register route handlers.
	if err := s.registerRoutes(); err != nil {
		return nil, fmt.Errorf("lg server: %w", err)
	}

	return s, nil
}

// ListenerTLS answers, for every bound endpoint, whether it serves TLS now.
// Keys use Endpoint.String (address alone in the default instance, address
// with network instance name in a named instance).
// The hub reads it to learn whether any listener will present a certificate
// once a reloaded configuration is applied (cmd/ze/hub/listener_migrate.go).
// The map is the caller's own. Safe for concurrent use.
func (s *LGServer) ListenerTLS() map[string]bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make(map[string]bool, len(s.listeners))
	for ep, ln := range s.listeners {
		out[ep.String()] = ln.serveTLS.Load()
	}
	return out
}

// UpdateListenerTLS records the protocol each endpoint in tlsByAddr serves,
// true for TLS, and switches every bound listener it names. Keys use
// Endpoint.String (address alone in the default instance, "<addr> in network
// instance <name>" in a named instance). A switched listener keeps its socket:
// its open connections finish on the protocol they started with, and its next
// connection takes the new one. An endpoint that is not bound is recorded
// only, and Reconfigure reads the record when it binds it: a caller that moves
// the listeners MUST name every endpoint of the new set here first, and the
// hub does, so a listener a reload adds serves its entry's protocol from its
// first connection.
//
// The record grows by at most one entry per endpoint named here, and the next
// Reconfigure that moves a listener rebuilds it from the endpoints it keeps
// and the ones it removes.
//
// It refuses, and changes nothing, when an endpoint would serve TLS on a
// server that holds no certificate: every handshake there would fail on a
// listener that answered a moment earlier. Callers MUST install the
// certificate with UpdateTLSCertificate or UpdateInstanceTLSCertificates first.
//
// Safe for concurrent use.
func (s *LGServer) UpdateListenerTLS(tlsByAddr map[string]bool) error {
	parsed := make(map[vrfnet.Endpoint]bool, len(tlsByAddr))
	for key, serveTLS := range tlsByAddr {
		ep, err := parseLGEndpointKey(key)
		if err != nil {
			return fmt.Errorf("lg server listener protocol: %w", err)
		}
		parsed[ep] = serveTLS
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.stopped {
		return errLgServerShutDown
	}
	if s.certs.Load() == nil {
		for _, serveTLS := range parsed {
			if serveTLS {
				return errLgServerNoCertificate
			}
		}
	}

	for ep, serveTLS := range parsed {
		s.transport[ep] = serveTLS
		ln, bound := s.listeners[ep]
		if !bound {
			continue
		}
		if ln.serveTLS.Swap(serveTLS) != serveTLS {
			s.logger.Info("lg server listener protocol changed", "address", ep.String(), "tls", serveTLS)
		}
	}
	return nil
}

// getCertificate is the tls.Config.GetCertificate callback. When per-instance
// self-signed certificates are active, it selects the certificate for the
// network instance that accepted the connection. Otherwise it returns the
// single primary certificate (named PKI certificate or default-only self-signed
// certificate). Safe for concurrent use.
func (s *LGServer) getCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	certs := s.certs.Load()
	if certs == nil {
		// No listener should reach this. A TLS listener is made by
		// NewLGServer or UpdateListenerTLS, which both refuse it on a server
		// with no certificate, or by Reconfigure from a record one of them
		// wrote, or from a listener that served TLS when it was removed. And
		// UpdateTLSCertificate never installs nil. A handshake is a peer's
		// action, so this refuses it rather than panic, and rather than let
		// crypto/tls fall through to an empty Certificates list.
		return nil, errLgServerNoCertificate
	}
	if certs.byInstance != nil {
		var instance string
		if hello != nil && hello.Conn != nil {
			instance = vrfnet.AddrNetworkInstance(hello.Conn.LocalAddr())
		}
		if instance != "" {
			if cert, ok := certs.byInstance[instance]; ok && cert != nil {
				return cert, nil
			}
			return nil, errLgServerNoCertificate
		}
	}
	if certs.primary == nil {
		return nil, errLgServerNoCertificate
	}
	return certs.primary, nil
}

// UpdateTLSCertificate replaces the certificate served on every later
// handshake across all TLS listeners. Bound listeners are untouched, so open
// connections, SSE streams among them, survive the rotation.
//
// It is fail-closed on bad material: material that does not parse is refused
// and the certificate installed before it keeps serving. Installing unparseable
// material, or clearing the certificate, would break every later handshake on a
// listener that worked a moment earlier.
//
// A server whose listeners all serve plain HTTP accepts the certificate too:
// that is how a reload switches one of them to TLS, certificate first, then
// UpdateListenerTLS.
//
// Safe for concurrent use.
func (s *LGServer) UpdateTLSCertificate(certPEM, keyPEM []byte) error {
	set, err := buildLGCertSet(certPEM, keyPEM, nil)
	if err != nil {
		return fmt.Errorf("lg server: rotate TLS certificate: %w", err)
	}

	s.certs.Store(set)
	s.logger.Info("lg server TLS certificate rotated")
	return nil
}

// UpdateInstanceTLSCertificates replaces the TLS certificates served on every
// later handshake when per-instance self-signed certificates are active. Bound
// listeners are untouched, so open connections survive the rotation.
//
// Safe for concurrent use.
func (s *LGServer) UpdateInstanceTLSCertificates(defaultCertPEM, defaultKeyPEM []byte, byInstance map[string]selfcert.PEMPair) error {
	set, err := buildLGCertSet(defaultCertPEM, defaultKeyPEM, byInstance)
	if err != nil {
		return fmt.Errorf("rotate TLS certificates: %w", err)
	}

	s.certs.Store(set)
	s.logger.Info("lg server TLS certificates rotated", "instances", len(byInstance))
	return nil
}

// currentSourceAccess returns the active source-address policy, defaulting to
// an unrestricted policy if none was stored.
func (s *LGServer) currentSourceAccess() *sourceaccess.Policy {
	if p := s.sourceAccess.Load(); p != nil {
		return p
	}
	p := normalizeLGSourceAccess(nil)
	s.sourceAccess.Store(p)
	return p
}

// SetSourceAccess replaces the source-address policy on every bound looking
// glass listener without rebinding or closing established connections. A nil
// policy admits every source. Safe for concurrent use.
func (s *LGServer) SetSourceAccess(p *sourceaccess.Policy) {
	policy := normalizeLGSourceAccess(p)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sourceAccess.Store(policy)
	for _, ln := range s.listeners {
		ln.SetPolicy(policy)
	}
}

// registerRoutes sets up the mux with all LG route handlers.
func (s *LGServer) registerRoutes() error {
	// Embedded asset serving.
	assetsDir, err := fs.Sub(assetsFS, "assets")
	if err != nil {
		return fmt.Errorf("embedded assets sub-fs: %w", err)
	}
	s.mux.Handle("GET /lg/assets/", http.StripPrefix("/lg/assets/", http.FileServer(http.FS(assetsDir))))

	// Browser login/logout routes (active in auth-mode user).
	s.mux.HandleFunc("GET /lg/login", s.handleUILoginPage)
	s.mux.HandleFunc("POST /lg/login", s.handleUILoginPost)
	s.mux.HandleFunc("POST /lg/logout", s.handleUILogout)

	// API handlers (birdwatcher-compatible REST).
	s.mux.HandleFunc("GET /api/looking-glass/status", s.handleAPIStatus)
	s.mux.HandleFunc("GET /api/looking-glass/protocols/bgp", s.handleAPIProtocols)
	s.mux.HandleFunc("GET /api/looking-glass/protocols/short", s.handleAPIProtocolsShort)
	s.mux.HandleFunc("GET /api/looking-glass/routes/protocol/{name}", s.handleAPIRoutesProtocol)
	s.mux.HandleFunc("GET /api/looking-glass/routes/peer/{peer}", s.handleAPIRoutesPeer)
	s.mux.HandleFunc("GET /api/looking-glass/routes/table/{family}", s.handleAPIRoutesTable)
	s.mux.HandleFunc("GET /api/looking-glass/routes/filtered/{name}", s.handleAPIRoutesFiltered)
	s.mux.HandleFunc("GET /api/looking-glass/routes/export/{name}", s.handleAPIRoutesExport)
	s.mux.HandleFunc("GET /api/looking-glass/routes/noexport/{name}", s.handleAPIRoutesNoExport)
	s.mux.HandleFunc("GET /api/looking-glass/routes/count/protocol/{name}", s.handleAPIRoutesCount)
	s.mux.HandleFunc("GET /api/looking-glass/routes/prefix", s.handleAPIRoutesPrefix)
	s.mux.HandleFunc("GET /api/looking-glass/routes/search", s.handleAPIRoutesSearch)

	// BMP-specific API endpoints (separate from BGP looking glass).
	s.mux.HandleFunc("GET /api/looking-glass/protocols/bmp", s.handleAPIBMPProtocols)
	s.mux.HandleFunc("GET /api/looking-glass/routes/bmp/{name}", s.handleAPIBMPRoutes)

	// UI handlers (HTMX web pages with tab layout).
	s.mux.HandleFunc("GET /lg/peers", s.handleUIPeers)
	s.mux.HandleFunc("GET /lg/search", s.handleUISearchForm)
	s.mux.HandleFunc("POST /lg/search", s.handleUISearch)
	// Legacy /lg/lookup redirects to unified search.
	s.mux.HandleFunc("GET /lg/lookup", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/lg/search", http.StatusFound)
	})
	s.mux.HandleFunc("GET /lg/peer/{address}", s.handleUIPeerRoutes)
	s.mux.HandleFunc("GET /lg/peer/{address}/download", s.handleUIPeerDownload)
	s.mux.HandleFunc("GET /lg/route/detail", s.handleUIRouteDetail)
	s.mux.HandleFunc("GET /lg/events", s.handleUIEvents)

	// Graph handler (AS path topology SVG).
	s.mux.HandleFunc("GET /lg/graph", s.handleGraph)

	// Help page.
	s.mux.HandleFunc("GET /lg/help", s.handleUIHelp)

	// Root redirect.
	s.mux.HandleFunc("GET /lg/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/lg/" {
			http.Redirect(w, r, "/lg/peers", http.StatusFound)
			return
		}
		http.NotFound(w, r)
	})

	// Root redirect for bare /lg.
	s.mux.HandleFunc("GET /lg", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/lg/peers", http.StatusFound)
	})

	// Site root redirect.
	s.mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/lg/peers", http.StatusFound)
	})

	// Catch-all for unknown API paths.
	s.mux.HandleFunc("/api/looking-glass/", func(w http.ResponseWriter, _ *http.Request) {
		writeJSONError(w, http.StatusNotFound, "unknown API endpoint")
	})

	// RFC 8522 Section 2: Looking Glass Command Set under /.well-known/looking-glass.
	s.mux.HandleFunc("/.well-known/looking-glass", s.handleRFC8522)
	s.mux.HandleFunc("/.well-known/looking-glass/", s.handleRFC8522)

	return nil
}

// ListenAndServe binds every configured listen address and starts serving.
// It blocks until the server is shut down or encounters a fatal error.
//
// Bind is all-or-nothing: if ANY listener fails to bind, the already-bound
// listeners are closed and the bind error is returned without entering the
// serve loop. Partial binding is never accepted.
func (s *LGServer) ListenAndServe(ctx context.Context) error {
	// Ensure ready channel is closed on any exit path so WaitReady never blocks
	// indefinitely (e.g., when every bind fails).
	defer s.readyOnce.Do(func() { close(s.ready) })

	s.mu.RLock()
	configured := append([]ListenAddr(nil), s.configured...)
	s.mu.RUnlock()

	lnSlice := make([]*transportListener, 0, len(configured))
	lnMap := make(map[vrfnet.Endpoint]*transportListener, len(configured))
	bound := make([]vrfnet.Endpoint, 0, len(configured))
	for _, listen := range configured {
		ln, err := s.openListener(ctx, listen.Endpoint)
		if err != nil {
			closeAllLGListeners(lnSlice, s.logger)
			return err
		}
		resolvedEp := resolvedLGEndpoint(listen.Endpoint, ln)
		served := s.newTransportListener(ln, listen.TLS)
		lnSlice = append(lnSlice, served)
		lnMap[resolvedEp] = served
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

	s.readyOnce.Do(func() { close(s.ready) })

	for i, ep := range bound {
		if configured[i].TLS {
			s.logger.Info("lg server listening (TLS)", "address", ep.String())
		} else {
			s.logger.Info("lg server listening", "address", ep.String())
		}
	}

	return s.serveAll(lnSlice)
}

// newTransportListener wraps a raw TCP listener with source-access enforcement
// ahead of TLS so refused sources are closed before any TLS handshake begins.
func (s *LGServer) newTransportListener(ln net.Listener, serveTLS bool) *transportListener {
	accessLn := sourceaccess.NewListener(ln, s.currentSourceAccess(), &s.accessCounts)
	served := &transportListener{Listener: accessLn, tlsCfg: s.tlsCfg}
	served.serveTLS.Store(serveTLS)
	return served
}

func (s *LGServer) serveAll(lns []*transportListener) error {
	errCh := make(chan error, len(lns))
	var wg sync.WaitGroup
	for _, ln := range lns {
		wg.Add(1)
		go func(serveLn net.Listener) {
			defer wg.Done()
			if serveErr := s.server.Serve(serveLn); serveErr != nil &&
				!errors.Is(serveErr, http.ErrServerClosed) &&
				!isLGClosedConnError(serveErr) {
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

func (s *LGServer) serveOne(ln *transportListener) {
	go func() {
		if serveErr := s.server.Serve(ln); serveErr != nil &&
			!errors.Is(serveErr, http.ErrServerClosed) &&
			!isLGClosedConnError(serveErr) {
			s.logger.Error("lg server serve error", "error", serveErr)
		}
	}()
}

// Reconfigure migrates listeners to a new set of endpoints.
// Bind-before-close: new listeners start serving before old ones are removed.
// An empty slice closes every open listener while keeping the server alive (and
// retaining each closed endpoint's protocol in the rollback map) so a later
// commit or rollback can reopen it.
//
// An endpoint it binds serves, from its first connection, the protocol recorded
// for it: the one UpdateListenerTLS named, or the one it served when an earlier
// call removed it, which is what a rollback puts back. The hub names every
// endpoint of the reloaded configuration through UpdateListenerTLS before this
// call. An endpoint with no record is refused before anything is bound: the
// server does not choose a protocol the configuration never gave it. A
// listener that stays bound keeps its socket and its protocol here.
func (s *LGServer) Reconfigure(ctx context.Context, endpoints []vrfnet.Endpoint) error {
	for _, ep := range endpoints {
		if err := ep.Validate(); err != nil {
			return fmt.Errorf("lg server reconfigure: %w", err)
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.stopped {
		return errLgServerShutDown
	}

	_, toAdd, toRemove := lgEndpointDiff(s.bound, endpoints)
	if len(toAdd) == 0 && len(toRemove) == 0 {
		return nil
	}

	for _, ep := range toAdd {
		if _, recorded := s.transport[ep]; !recorded {
			return fmt.Errorf("lg server reconfigure %s: %w", ep, errLgServerNoRecordedProtocol)
		}
	}

	type openedLGListener struct {
		resolved vrfnet.Endpoint
		ln       *transportListener
	}
	newLns := make([]*transportListener, 0, len(toAdd))
	opened := make([]openedLGListener, 0, len(toAdd))
	resolved := make(map[vrfnet.Endpoint]vrfnet.Endpoint, len(toAdd))
	for _, ep := range toAdd {
		ln, err := s.openListener(ctx, ep)
		if err != nil {
			closeAllLGListeners(newLns, s.logger)
			return err
		}
		served := s.newTransportListener(ln, s.transport[ep])
		resolvedEp := resolvedLGEndpoint(ep, ln)
		newLns = append(newLns, served)
		opened = append(opened, openedLGListener{resolved: resolvedEp, ln: served})
		resolved[ep] = resolvedEp
	}

	for _, entry := range opened {
		s.listeners[entry.resolved] = entry.ln
		s.logger.Info("lg server listener added", "address", entry.resolved.String(), "tls", entry.ln.serveTLS.Load())
		s.serveOne(entry.ln)
	}

	// The record of protocols is bounded: it keeps one entry per endpoint of
	// endpoints, as written and as bound, and one per endpoint this call
	// removes, with the protocol it served when it was closed. The second set
	// is what a rollback reads: the hub undoes a failed reload by calling
	// Reconfigure with the endpoints it had, and a listener put back that way
	// serves what it served before. The next call drops those entries.
	transport := make(map[vrfnet.Endpoint]bool, 2*len(endpoints)+len(toRemove))
	for _, ep := range toRemove {
		if ln, ok := s.listeners[ep]; ok {
			s.logger.Info("lg server listener removed", "address", ep.String())
			transport[ep] = ln.serveTLS.Load()
			if closeErr := ln.Close(); closeErr != nil && !errors.Is(closeErr, net.ErrClosed) {
				s.logger.Warn("lg server close listener", "code", vrffollow.CodeListenUnavailable, "address", ep.String(), "error", closeErr)
			}
			delete(s.listeners, ep)
		}
	}

	bound := make([]vrfnet.Endpoint, 0, len(endpoints))
	configured := make([]ListenAddr, 0, len(endpoints))
	for _, ep := range endpoints {
		boundEp := ep
		if r, ok := resolved[ep]; ok {
			boundEp = r
		}
		ln, ok := s.listeners[boundEp]
		if !ok {
			continue
		}
		serveTLS := ln.serveTLS.Load()
		bound = append(bound, boundEp)
		configured = append(configured, ListenAddr{Addr: ep.Address(), Endpoint: ep, TLS: serveTLS})
		transport[ep] = serveTLS
		transport[boundEp] = serveTLS
	}
	s.bound = bound
	s.configured = configured
	s.transport = transport
	return nil
}

func isLGClosedConnError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "use of closed network connection")
}

// closeAllLGListeners closes every listener in the slice, logging any errors.
func closeAllLGListeners(listeners []*transportListener, log *slog.Logger) {
	for _, ln := range listeners {
		if closeErr := ln.Close(); closeErr != nil {
			log.Warn("lg server: close partial listener", "error", closeErr)
		}
	}
}

// Addresses returns every bound listener, in the order they were
// configured. After ListenAndServe binds, entries reflect the resolved
// ip:port. Before ListenAndServe binds, Addresses returns the configured
// endpoints.
func (s *LGServer) Addresses() []vrfnet.Endpoint {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if len(s.bound) > 0 {
		out := make([]vrfnet.Endpoint, len(s.bound))
		copy(out, s.bound)
		return out
	}
	configured := make([]vrfnet.Endpoint, len(s.configured))
	for i, listen := range s.configured {
		configured[i] = listen.Endpoint
	}
	return configured
}

// Address returns the first bound listen address. Retained for callers that
// only care about the primary endpoint; multi-listener callers should use
// Addresses() instead.
func (s *LGServer) Address() string {
	addrs := s.Addresses()
	if len(addrs) == 0 {
		return ""
	}
	return addrs[0].Address()
}

// WaitReady blocks until the server has bound its listener and is ready
// to accept connections, or until ctx is canceled.
func (s *LGServer) WaitReady(ctx context.Context) error {
	select {
	case <-s.ready:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Shutdown gracefully shuts down the server without interrupting active connections.
// After Shutdown, Reconfigure returns errLgServerShutDown.
func (s *LGServer) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	s.stopped = true
	s.mu.Unlock()
	s.logger.Info("lg server shutting down")
	return s.server.Shutdown(ctx)
}

// queryCtx dispatches a command with the caller's context and authenticated
// plugin.CallerIdentity and returns the JSON answer.
//
// A failed dispatch returns its error and no answer. It used to come back as
// the string {"error": ...}, which parsed, so every handler that branched only
// on a nil parse read the failure as data and answered 200 over it
// (plan/journal/zero-value-as-valid-answer.md, 2026-09-20). Callers MUST
// handle the error; askCtx does that for every page and endpoint.
func (s *LGServer) queryCtx(ctx context.Context, cmd string) (string, error) {
	release, err := beginQuery(ctx)
	if err != nil {
		return "", err
	}
	defer release()
	caller := callerFromContext(ctx)
	result, err := s.dispatch.JSON(ctx, caller, cmd)
	defer result.TransportComplete()
	if err != nil {
		if isPermissionDenied(err) {
			s.logger.Debug("command denied by authorization profile", "command", cmd, "user", caller.Username)
		} else {
			s.logger.Warn("dispatch error", "command", cmd, "error", err)
		}
		return "", err
	}
	return result.Output, nil
}

// isPermissionDenied reports whether err represents an RBAC authorization
// refusal returned by plugin/server.
func isPermissionDenied(err error) bool {
	var denied interface{ PermissionDenied() bool }
	if errors.As(err, &denied) {
		return denied.PermissionDenied()
	}
	return false
}

// The failure classes a looking-glass refusal names. A refusal names the
// command and one of these, and never the dispatcher's own error: that text
// can carry a socket path or another detail of the host. askCtx and queryCtx
// log the full reason for the operator.
const (
	// failureEngineError: the dispatch failed, or the engine answered with its
	// error envelope.
	failureEngineError = "engine error"
	// failureEngineUnavailable: the engine answered nothing at all.
	failureEngineUnavailable = "engine unavailable"
	// failureUnreadableReply: the engine answered, and the answer is not a
	// JSON object.
	failureUnreadableReply = "unreadable reply"
	// failurePermissionDenied: the caller's RBAC authorization profile denied
	// the dispatched command.
	failurePermissionDenied = "permission denied"
)

// engineFailure says why a command produced no answer, and which HTTP status
// that failure owes (docs/architecture/api/birdwatcher-compat.md Section 3.1).
type engineFailure struct {
	// status is http.StatusForbidden on RBAC denial, http.StatusGatewayTimeout
	// on deadline expiry, http.StatusBadGateway when the engine answered with an
	// error, and http.StatusServiceUnavailable when it answered nothing parseable.
	status int
	// command is the command that produced no answer.
	command string
	// class is one of the failure constants above, the only part of the
	// reason a client is shown: engineRefusal words the why from it
	// (failureWhy) and names the fix.
	class string
	// envelope is true when the engine answered done and the answer itself was
	// an {"error": ...} object, which is how bgp-rib refuses a command it
	// cannot parse. The peer-scoped route endpoints answer that one with 404.
	envelope bool
	// refusal is the envelope's own message, set only when envelope is true.
	// It is the engine's verdict on the request, never a transport error.
	refusal string
	// timedOut is true when the caller context deadline expired during dispatch.
	timedOut bool
	// permissionDenied is true when the dispatcher refused the command due to
	// caller RBAC authorization.
	permissionDenied bool
}

// engineLogFix is the fix every engine failure names. askCtx and queryCtx log
// the full reason at WARN under this server's logger, lgLogger, and the looking
// glass shows none of it (the classes above), so the operator reads it in the
// daemon log.
const (
	engineLogFix   = "ze show log recent | limit level warn | limit component lg.server"
	authzPolicyFix = "ze show system authorization"
)

// engineRefusal is the operator error a failed command answers, on every
// surface: the plain-text pages, the JSON API, the banners and the peer
// stream. Its first line is the command and the failure class, the text
// docs/architecture/api/birdwatcher-compat.md Section 3.1 names; the second
// says why there is no answer; the last is the command that shows the full
// reason or policy.
//
// failure MUST NOT be nil: a nil failure is an answer, and has no refusal.
func engineRefusal(failure *engineFailure) *opererr.Error {
	fix := engineLogFix
	if failure.permissionDenied {
		fix = authzPolicyFix
	}
	return opererr.New(failure.command+": "+failure.class, failureWhy(failure.class), fix)
}

// failureWhy says, for a failure class, why the command has no answer to
// show. askCtx is the only producer of an engineFailure, and it sets class to
// one of the constants above, so another value is a Ze defect.
func failureWhy(class string) string {
	switch class {
	case failureEngineError:
		return "the engine failed or refused this command, so there is no answer to show"
	case failureEngineUnavailable:
		return "the engine sent no answer to this command, so there is nothing to show"
	case failureUnreadableReply:
		return "the engine's answer to this command is not a JSON object, so the looking glass cannot read it"
	case failurePermissionDenied:
		return "the authenticated account's authorization profile denies this command"
	default:
		panic("BUG: engineFailure built with an unknown class: " + class)
	}
}

// message returns the text a view shows for the failure: engineRefusal's
// text. It returns the empty string when there is no failure, which is what a
// view's Error field means by no error. A writer that answers a failure it
// holds calls engineRefusal itself.
func (f *engineFailure) message() string {
	if f == nil {
		return ""
	}
	return engineRefusal(f).Error()
}

// askCtx dispatches one command with ctx and returns the parsed JSON answer or
// the failure that stands in place of one. Exactly one of the two is non-nil.
func (s *LGServer) askCtx(ctx context.Context, command string) (map[string]any, *engineFailure) {
	output, err := s.queryCtx(ctx, command)
	if err != nil {
		if isPermissionDenied(err) {
			return nil, &engineFailure{
				status:           http.StatusForbidden,
				command:          command,
				class:            failurePermissionDenied,
				permissionDenied: true,
			}
		}
		isTimeout := errors.Is(err, context.DeadlineExceeded)
		if !isTimeout {
			isTimeout = errors.Is(ctx.Err(), context.DeadlineExceeded)
		}
		if isTimeout {
			return nil, &engineFailure{
				status:   http.StatusGatewayTimeout,
				command:  command,
				class:    failureEngineError,
				timedOut: true,
			}
		}
		return nil, &engineFailure{status: http.StatusBadGateway, command: command, class: failureEngineError}
	}

	if output == "" {
		s.logger.Warn("engine answered nothing", "command", command)
		return nil, &engineFailure{status: http.StatusServiceUnavailable, command: command, class: failureEngineUnavailable}
	}

	ze := parseJSON(output)
	if ze == nil {
		s.logger.Warn("engine reply is not a JSON object", "command", command, "octets", len(output))
		return nil, &engineFailure{status: http.StatusServiceUnavailable, command: command, class: failureUnreadableReply}
	}

	if refusal, refused := ze["error"].(string); refused {
		s.logger.Warn("engine refused command", "command", command, "error", refusal)
		return nil, &engineFailure{
			status: http.StatusBadGateway, command: command, class: failureEngineError,
			envelope: true, refusal: refusal,
		}
	}

	return ze, nil
}

// writeJSONError writes a JSON error response with the given HTTP status code.
// Uses json.Marshal for the message to ensure valid JSON escaping.
func writeJSONError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	msgBytes, _ := json.Marshal(message) //nolint:errcheck // marshal of string cannot fail
	// refuse-by-default: guards registerRoutes -- HTTP status and JSON Content-Type headers are already written; response write fails only when public client disconnects or times out
	if _, err := fmt.Fprintf(w, `{"error":%s}`, msgBytes); err != nil { //nolint:errcheck // output
		lgLogger.Debug("write error response failed", "error", err)
	}
}

// securityHeaders wraps a handler to set standard security headers on all responses.
//
// The version banner is the one header an operator can turn off. `environment
// { hide-version true; }` keeps the build fingerprint off the wire here and on
// the web interface together, and it changes no other header.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if !version.HTTPHeaderHidden() {
			w.Header().Set("X-Ze-Version", version.HTTPHeader())
		}
		next.ServeHTTP(w, r)
	})
}

// writeSVG writes an SVG response with the correct Content-Type.
func writeSVG(w http.ResponseWriter, svg string) {
	w.Header().Set("Content-Type", "image/svg+xml")
	// refuse-by-default: guards handleGraph -- SVG output is already rendered before writeSVG; response write fails only when public client disconnects or times out
	if _, err := fmt.Fprint(w, svg); err != nil {
		lgLogger.Debug("write svg response failed", "error", err)
	}
}
