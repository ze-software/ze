//go:build ze_telemetry

// Package exporter is the compile-out-able Prometheus HTTP exporter for Ze.
//
// It is gated behind the ze_telemetry build tag. The metric COLLECTION API in
// internal/core/metrics (Registry, PrometheusRegistry, the NopRegistry dummy,
// Gauge, Counter) stays always-on; only this HTTP EXPOSURE is optional. The
// hub's register_telemetry.go (//go:build ze_telemetry) wires Start into the
// always-on metrics.StartExporter seam so the standalone hub path and the bgp
// reactor path can serve metrics without importing this package. Start is the
// only exported symbol: every other type/func here is package-internal.
//
// Design: docs/architecture/core-design.md (Prometheus HTTP server).
package exporter

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/core/authlimit"
	"github.com/ze-software/ze/internal/core/health"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/passhash"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/sourceaccess"
)

// loginLog writes the line of a scrape credential refused at the login limit.
var loginLog = slogutil.LoggerWithDesc("telemetry.prometheus", "Prometheus metrics HTTP exporter")

// loginSurface names this server in that line. It is no audit surface: a
// refused scrape credential has no audit record.
const loginSurface = "prometheus"

// endpoint is one parsed "address:port" listen entry for the metrics server.
type endpoint struct {
	Host string
	Port int
}

// joinHostPort returns the endpoint as a Go net.JoinHostPort string.
func (e endpoint) joinHostPort() string {
	return net.JoinHostPort(e.Host, strconv.Itoa(e.Port))
}

// telemetryConfig holds the parsed telemetry.prometheus block.
// Endpoints is guaranteed non-empty when Enabled is true.
// Entries are returned in YANG list key order (sorted alphabetically when
// the configuration tree does not preserve order, e.g. after ToMap()).
type telemetryConfig struct {
	Enabled      bool
	Endpoints    []endpoint
	Path         string
	BasicAuth    basicAuthConfig
	Netdata      netdataConfig
	AllowFrom    []string
	DenyFrom     []string
	SourceAccess *sourceaccess.Policy
}

// basicAuthConfig holds optional HTTP Basic Authentication settings for the
// Prometheus HTTP service.
type basicAuthConfig struct {
	Enabled    bool
	Realm      string
	Username   string
	BcryptHash string // the ze:bcrypt password leaf: bcrypt or SHA-crypt (passhash)
}

// netdataConfig holds Netdata-compatible OS collector settings. These settings
// do not affect Ze-native Prometheus metrics such as ze_bgp_* or ze_bfd_*.
type netdataConfig struct {
	Enabled    bool
	Prefix     string
	Interval   int
	Collectors map[string]collectorConfig
}

// collectorConfig holds per-collector overrides from the YANG list.
type collectorConfig struct {
	Enabled  bool
	Interval int
}

// configEnabled is the value a YANG boolean leaf carries when the switch is
// on. The config tree hands every leaf over as a string, so each gate reads
// this one name rather than repeating the literal.
const configEnabled = "true"

const (
	defaultTelemetryHost  = "127.0.0.1"
	defaultPrometheusPath = "/metrics"
	defaultBasicAuthRealm = "ze prometheus"
	defaultNetdataPrefix  = "netdata"
	defaultNetdataSeconds = 1
)

// server serves Prometheus metrics over HTTP on one or more listeners.
// start binds every entry in the supplied endpoint slice; close closes all of
// them because they are registered with the same *http.Server.
type server struct {
	httpServer   *http.Server
	mu           sync.Mutex
	listeners    []*sourceaccess.Listener
	sourceAccess atomic.Pointer[sourceaccess.Policy]
	accessCounts sourceaccess.Counters
}

func normalizeTelemetrySourceAccess(p *sourceaccess.Policy) *sourceaccess.Policy {
	if p != nil {
		return p
	}
	open, err := sourceaccess.Build("telemetry prometheus", nil, nil, policygroup.Lookup{})
	if err != nil {
		panic("BUG: exporter: default open source access policy failed: " + err.Error())
	}
	return open
}

func (s *server) currentSourceAccess() *sourceaccess.Policy {
	if p := s.sourceAccess.Load(); p != nil {
		return p
	}
	p := normalizeTelemetrySourceAccess(nil)
	s.sourceAccess.Store(p)
	return p
}

// SetSourceAccess replaces the source-address policy on every bound Prometheus
// HTTP listener without rebinding or closing open connections. A nil policy
// admits every source. Safe for concurrent use.
func (s *server) SetSourceAccess(p *sourceaccess.Policy) {
	policy := normalizeTelemetrySourceAccess(p)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sourceAccess.Store(policy)
	for _, ln := range s.listeners {
		ln.SetPolicy(policy)
	}
}

// start binds every endpoint in cfg and begins serving Prometheus metrics
// from the given registry at cfg.Path.
//
// Bind is all-or-nothing: if ANY listener fails to bind, the already-bound
// listeners are closed and start returns the bind error without entering
// the serve loop.
func (s *server) start(registry *metrics.PrometheusRegistry, cfg telemetryConfig) error {
	if len(cfg.Endpoints) == 0 {
		return errors.New("metrics server: at least one endpoint is required")
	}
	if err := cfg.BasicAuth.validate(); err != nil {
		return err
	}
	path := cfg.Path
	if path == "" {
		path = defaultPrometheusPath
	}

	mux := http.NewServeMux()
	mux.Handle(path, registry.Handler())
	if path != "/health" {
		mux.Handle("/health", health.DefaultRegistry.Handler())
	}
	handler := http.Handler(mux)
	if cfg.BasicAuth.Enabled {
		handler = basicAuthMiddleware(cfg.BasicAuth, handler)
	}

	if registry != nil {
		sourceRefused := registry.CounterVec(
			"ze_prometheus_source_refused_total",
			"Prometheus exporter source access refusals, by reason (denied or not-allowed).",
			[]string{"reason"},
		)
		s.accessCounts.Report = func(reason string) {
			sourceRefused.With(reason).Inc()
		}
	}
	s.sourceAccess.Store(normalizeTelemetrySourceAccess(cfg.SourceAccess))

	s.httpServer = &http.Server{
		// Addr is informational; multi-listener serving uses Serve(ln).
		Addr:              cfg.Endpoints[0].joinHostPort(),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	var lc net.ListenConfig
	listeners := make([]*sourceaccess.Listener, 0, len(cfg.Endpoints))
	for _, ep := range cfg.Endpoints {
		raw, err := lc.Listen(context.Background(), "tcp", ep.joinHostPort())
		if err != nil {
			for _, prev := range listeners {
				if closeErr := prev.Close(); closeErr != nil {
					// Best-effort rollback; carry on closing the rest.
					_ = closeErr
				}
			}
			s.httpServer = nil
			return fmt.Errorf("metrics server listen %s: %w", ep.joinHostPort(), err)
		}
		listeners = append(listeners, sourceaccess.NewListener(raw, s.currentSourceAccess(), &s.accessCounts))
	}

	s.mu.Lock()
	policy := s.currentSourceAccess()
	for _, ln := range listeners {
		ln.SetPolicy(policy)
	}
	s.listeners = listeners
	s.mu.Unlock()

	// Lifecycle goroutine per listener. Every listener is registered with
	// the same *http.Server so close() closes all of them.
	var wg sync.WaitGroup
	for _, ln := range listeners {
		wg.Add(1)
		go func(ln net.Listener) {
			defer wg.Done()
			if serveErr := s.httpServer.Serve(ln); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
				// Serve failures on metrics are not fatal; swallow and let
				// the other listeners keep running. close() ultimately
				// stops the server.
				_ = serveErr
			}
		}(ln)
	}

	return nil
}

// close shuts down the HTTP server. Safe to call without start and idempotent
// (http.Server.Close is idempotent in the Go stdlib).
func (s *server) close() error {
	if s.httpServer == nil {
		return nil
	}
	return s.httpServer.Close()
}

func (cfg basicAuthConfig) validate() error {
	if !cfg.Enabled {
		return nil
	}
	if cfg.Username == "" {
		return errors.New("metrics server basic-auth: username is required")
	}
	if cfg.BcryptHash == "" {
		return errors.New("metrics server basic-auth: password is required")
	}
	if err := passhash.Check(cfg.BcryptHash); err != nil {
		return fmt.Errorf("metrics server basic-auth: password must be a bcrypt or SHA-crypt hash: %w", err)
	}
	return nil
}

// basicAuthMiddleware asks for the one configured credential on every request.
//
// A client whose refused credentials and credentials still being checked fill the
// budget is answered HTTP 429, unchecked: the credential is fixed, and each
// check costs a password hash. A request with no credential is challenged and never
// counted, so a health probe that sends none does not use up the limit.
func basicAuthMiddleware(auth basicAuthConfig, next http.Handler) http.Handler {
	limiter := authlimit.NewRemoteOnly()
	realm := auth.Realm
	if realm == "" {
		realm = defaultBasicAuthRealm
	}
	challenge := basicAuthChallenge(realm)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if username, password, ok := r.BasicAuth(); ok {
			accepted, refusal := checkBasicAuth(r.Context(), limiter, auth, r.RemoteAddr, username, password)
			if refusal != nil {
				authlimit.SetRefusalHeaders(w.Header(), refusal.RetryAfter)
				http.Error(w, opererr.New(
					refusal.Problem("login"),
					"this client reached the Prometheus limit of refused logins, counting the logins still being checked, so its credential was not checked",
					"wait for the time in Retry-After, then send the user and password of telemetry prometheus basic-auth",
				).Error(), http.StatusTooManyRequests)
				return
			}
			if accepted {
				next.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("WWW-Authenticate", challenge)
		http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
	})
}

// checkBasicAuth checks one offered credential, or refuses to when its client
// filled the limiter's budget. The attempt holds its slot for the check alone,
// not for the scrape served after it.
func checkBasicAuth(ctx context.Context, limiter *authlimit.Limiter, auth basicAuthConfig, remote, username, password string) (bool, *authlimit.Refusal) {
	attempt, refusal := limiter.Begin(ctx, remote, time.Now())
	if refusal != nil {
		limiter.LogUnauditedRefusal(loginLog, loginSurface, username, remote, refusal)
		return false, refusal
	}
	defer attempt.Release()
	if basicAuthAccepted(auth, username, password) {
		return true, nil
	}
	attempt.Fail(time.Now())
	return false, nil
}

func basicAuthAccepted(auth basicAuthConfig, username, password string) bool {
	usernameOK := subtle.ConstantTimeCompare([]byte(username), []byte(auth.Username)) == 1
	passwordOK := passhash.Verify(auth.BcryptHash, password)
	return usernameOK && passwordOK
}

func basicAuthChallenge(realm string) string {
	escaped := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(realm)
	return `Basic realm="` + escaped + `"`
}

// extractTelemetryConfig extracts Prometheus telemetry settings from a config
// tree. The service must be explicitly enabled via the enabled leaf (default
// false). Every YANG `list server {}` entry is returned as an endpoint in
// alphabetical key order; when the list is empty, one default entry using
// the YANG refine defaults is synthesized so the binder always sees at least
// one endpoint.
func extractTelemetryConfig(tree map[string]any) telemetryConfig {
	var zero telemetryConfig
	if tree == nil {
		return zero
	}
	telemetry, ok := tree["telemetry"].(map[string]any)
	if !ok {
		return zero
	}
	prom, ok := telemetry["prometheus"].(map[string]any)
	if !ok {
		return zero
	}

	// Service must be explicitly enabled (default false).
	enabled, _ := prom["enabled"].(string)
	if enabled != configEnabled {
		return zero
	}

	cfg := telemetryConfig{Enabled: true}

	// Extract path (default: /metrics).
	cfg.Path, _ = prom["path"].(string)
	if cfg.Path == "" {
		cfg.Path = defaultPrometheusPath
	}

	cfg.BasicAuth = extractBasicAuthConfig(prom)
	cfg.Netdata = extractNetdataConfig(prom)
	cfg.AllowFrom = sourceaccess.Members(prom, "allow-from")
	cfg.DenyFrom = sourceaccess.Members(prom, "deny-from")

	// Read every server list entry in alphabetical key order. ToMap() loses
	// the original insertion order, so alphabetical is the best deterministic
	// substitute; users who care about order should name entries accordingly
	// (primary, secondary, ...).
	if serverMap, ok := prom["server"].(map[string]any); ok && len(serverMap) > 0 {
		keys := make([]string, 0, len(serverMap))
		for k := range serverMap {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, key := range keys {
			srv, ok := serverMap[key].(map[string]any)
			if !ok {
				continue
			}
			ep := endpoint{Host: defaultTelemetryHost, Port: 9273}
			if v, ok := srv["ip"].(string); ok && v != "" {
				ep.Host = v
			}
			if portStr, ok := srv["port"].(string); ok {
				if n, err := strconv.Atoi(portStr); err == nil && n >= 1 && n <= 65535 {
					ep.Port = n
				}
			}
			cfg.Endpoints = append(cfg.Endpoints, ep)
		}
	}

	// Synthesize a default entry when no list entries are present.
	if len(cfg.Endpoints) == 0 {
		cfg.Endpoints = []endpoint{{Host: defaultTelemetryHost, Port: 9273}}
	}

	return cfg
}

func buildTelemetrySourceAccess(tree map[string]any, cfg *telemetryConfig) (*sourceaccess.Policy, error) {
	policySection := map[string]any{}
	if raw, ok := tree["policy"].(map[string]any); ok {
		policySection = raw
	}
	return sourceaccess.Build("telemetry prometheus", cfg.AllowFrom, cfg.DenyFrom, policygroup.FromSection(policySection))
}

func extractBasicAuthConfig(prom map[string]any) basicAuthConfig {
	cfg := basicAuthConfig{Realm: defaultBasicAuthRealm}
	authMap, ok := prom["basic-auth"].(map[string]any)
	if !ok {
		return cfg
	}
	if enabled, ok := authMap["enabled"].(string); ok && enabled == configEnabled {
		cfg.Enabled = true
	}
	if realm, ok := authMap["realm"].(string); ok && realm != "" {
		cfg.Realm = realm
	}
	cfg.Username, _ = authMap["username"].(string)
	cfg.BcryptHash, _ = authMap["password"].(string)
	return cfg
}

// extractNetdataConfig reads the netdata container. An absent container runs the
// collectors with the defaults that ze-telemetry-conf.yang declares.
func extractNetdataConfig(prom map[string]any) netdataConfig {
	cfg := defaultNetdataConfig()
	netdata, ok := prom["netdata"].(map[string]any)
	if !ok {
		return cfg
	}
	if enabled, ok := netdata["enabled"].(string); ok && enabled == "false" {
		cfg.Enabled = false
	}
	if prefix, ok := netdata["prefix"].(string); ok && prefix != "" {
		cfg.Prefix = prefix
	}
	cfg.Interval = parseCollectorInterval(netdata["interval"], cfg.Interval)
	if collMap, ok := netdata["collector"].(map[string]any); ok {
		cfg.Collectors = parseCollectorConfigs(collMap)
	}
	return cfg
}

func defaultNetdataConfig() netdataConfig {
	return netdataConfig{
		Enabled:    true,
		Prefix:     defaultNetdataPrefix,
		Interval:   defaultNetdataSeconds,
		Collectors: make(map[string]collectorConfig),
	}
}

func parseCollectorInterval(value any, fallback int) int {
	intervalStr, ok := value.(string)
	if !ok {
		return fallback
	}
	n, err := strconv.Atoi(intervalStr)
	if err != nil || n < 1 || n > 60 {
		return fallback
	}
	return n
}

func parseCollectorConfigs(collMap map[string]any) map[string]collectorConfig {
	collectors := make(map[string]collectorConfig, len(collMap))
	for name, v := range collMap {
		entry, ok := v.(map[string]any)
		if !ok {
			continue
		}
		cc := collectorConfig{Enabled: true}
		if enabled, ok := entry["enabled"].(string); ok && enabled == "false" {
			cc.Enabled = false
		}
		cc.Interval = parseCollectorInterval(entry["interval"], cc.Interval)
		collectors[name] = cc
	}
	return collectors
}
