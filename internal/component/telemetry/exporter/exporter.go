//go:build ze_telemetry

// Design: docs/architecture/decisions/001-pull-model-metrics.md -- Prometheus HTTP exporter orchestration

package exporter

import (
	"context"
	"io"
	"log/slog"
	"time"

	"github.com/ze-software/ze/internal/component/telemetry/collector"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/vrffollow"
	"github.com/ze-software/ze/internal/core/vrfnet"
)

const codeDoctorServiceNotStarted = "doctor-service-not-started"

// StartOptions supplies scoped listener endpoints and the hub's VRF device
// follower when starting the Prometheus exporter.
type StartOptions struct {
	Endpoints []vrfnet.Endpoint
	Follower  *vrffollow.Follower
}

// Prepared holds a validated Prometheus exporter whose metrics registry is
// ready for plugins before its HTTP listeners are opened.
type Prepared struct {
	reg *metrics.PrometheusRegistry
	cfg telemetryConfig
	srv *server
	log *slog.Logger
}

// Registry returns the prepared PrometheusRegistry.
func (p *Prepared) Registry() *metrics.PrometheusRegistry {
	if p == nil {
		return nil
	}
	return p.reg
}

// Prepare parses and validates telemetry settings from tree, compiles the
// source-access policy, and creates the PrometheusRegistry with runtime
// collectors without binding any HTTP socket yet. Returns (nil, nil) when
// telemetry export is disabled, or an error when the configuration is invalid.
func Prepare(tree map[string]any, log *slog.Logger) (*Prepared, error) {
	cfg := extractTelemetryConfig(tree)
	if !cfg.Enabled {
		return nil, nil //nolint:nilnil // telemetry disabled is an intentional skip
	}
	if err := cfg.BasicAuth.validate(); err != nil {
		return nil, err
	}
	policy, err := buildTelemetrySourceAccess(tree, &cfg)
	if err != nil {
		return nil, err
	}
	cfg.SourceAccess = policy

	reg := metrics.NewPrometheusRegistry()
	// Phase 6: expose Go runtime (go_*) and process (process_*) metrics.
	reg.RegisterRuntimeCollectors()
	return &Prepared{
		reg: reg,
		cfg: cfg,
		srv: &server{},
		log: log,
	}, nil
}

// StartListeners binds every configured Prometheus listener using opts, starts
// Netdata OS collectors and push collectors, and returns a closer that also
// implements Addresses, Reconfigure, and SetSourceAccess.
func (p *Prepared) StartListeners(ctx context.Context, opts StartOptions) (io.Closer, error) {
	cfg := p.cfg
	if len(opts.Endpoints) > 0 {
		cfg.VRFEndpoints = opts.Endpoints
	}
	p.srv.follower = opts.Follower
	if err := p.srv.startWithContext(ctx, p.reg, cfg); err != nil {
		return nil, err
	}

	for _, ep := range p.srv.Addresses() {
		p.log.Info("prometheus metrics enabled", "address", ep.String(), "path", cfg.Path)
	}

	var mgr *collector.Manager
	if cfg.Netdata.Enabled {
		overrides := make(map[string]collector.CollectorOverride, len(cfg.Netdata.Collectors))
		for name, cc := range cfg.Netdata.Collectors {
			overrides[name] = collector.CollectorOverride{
				Enabled:  cc.Enabled,
				Interval: time.Duration(cc.Interval) * time.Second,
			}
		}
		mgr = collector.StartOSCollectors(p.reg, cfg.Netdata.Prefix, time.Duration(cfg.Netdata.Interval)*time.Second, overrides, p.log)
	}

	stopPush := metrics.StartPushCollectors(p.reg, p.log)
	return &exporterCloser{srv: p.srv, mgr: mgr, stopPush: stopPush}, nil
}

// Start parses the telemetry config from tree and, if telemetry is enabled,
// creates a PrometheusRegistry, starts the Prometheus HTTP exporter, registered
// push collectors, and (when enabled) the Netdata OS collectors on it, and
// returns the registry together with a closer that stops them all. It returns
// (nil, nil) when telemetry is disabled or not configured.
func Start(tree map[string]any, log *slog.Logger) (*metrics.PrometheusRegistry, io.Closer) {
	return StartWithOptions(vrffollow.WithWait(context.Background()), tree, StartOptions{}, log)
}

// StartWithOptions is Start with explicit scoped endpoints and a VRF follower.
func StartWithOptions(ctx context.Context, tree map[string]any, opts StartOptions, log *slog.Logger) (*metrics.PrometheusRegistry, io.Closer) {
	prepared, err := Prepare(tree, log)
	if err != nil {
		log.Warn("metrics server failed to start", "code", codeDoctorServiceNotStarted, "error", err)
		return nil, nil
	}
	if prepared == nil {
		return nil, nil
	}
	closer, err := prepared.StartListeners(ctx, opts)
	if err != nil {
		log.Warn("metrics server failed to start", "code", codeDoctorServiceNotStarted, "error", err)
		return nil, nil
	}
	return prepared.reg, closer
}

// exporterCloser stops registered push collectors, the Netdata OS collectors
// (if started), and the HTTP exporter. Returned from Start as an io.Closer so
// call sites can shut the exporter down without referencing the concrete types.
type exporterCloser struct {
	srv      *server
	mgr      *collector.Manager
	stopPush func()
}

// Addresses returns every currently bound Prometheus listener endpoint.
func (c *exporterCloser) Addresses() []vrfnet.Endpoint {
	return c.srv.Addresses()
}

// Reconfigure migrates Prometheus HTTP listeners to endpoints without stopping
// the exporter or losing metric series.
func (c *exporterCloser) Reconfigure(ctx context.Context, endpoints []vrfnet.Endpoint) error {
	return c.srv.Reconfigure(ctx, endpoints)
}

// SetSourceAccess replaces the source-address policy on every bound Prometheus
// listener without rebinding or closing open connections. A nil policy admits
// every source. Safe for concurrent use.
func (c *exporterCloser) SetSourceAccess(p *sourceaccess.Policy) {
	c.srv.SetSourceAccess(p)
}

func (c *exporterCloser) Close() error {
	if c.stopPush != nil {
		c.stopPush()
	}
	if c.mgr != nil {
		c.mgr.Stop()
	}
	return c.srv.close()
}
