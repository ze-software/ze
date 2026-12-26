// Design: docs/architecture/dns/server-harness.md -- the LAN resolver, the harness's recursive consumer
// RFC: standards/rfc/short/rfc1035.md -- DNS message structure and transport

// Package dnsresolver is the LAN DNS resolver: `service dns-resolver`
// answers recursive queries from the prefixes the operator allows, on the
// listeners the operator names, through dnsserver.Recursive.
package dnsresolver

import (
	"context"
	"log/slog"
	"net"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/dnsserver"
	"github.com/ze-software/ze/internal/core/dnssource"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/slogutil"
	resolveryang "github.com/ze-software/ze/internal/plugins/dnsresolver/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// listenerService is the name config.DiscoverListenerServices derives from
// the schema path service/dns-resolver/listener.
const listenerService = "service-dns-resolver-listener"

// pluginName is the registry name, which the doctor checks in doctor.go also
// name as the dependency they read.
const pluginName = "dnsresolver"

var loggerPtr atomic.Pointer[slog.Logger]

// activeResolver is the running plugin's resolver, which the show and clear
// handlers read; nil while the plugin is not running.
var activeResolver atomic.Pointer[resolver]

func dnsResolverSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: dnssource.Namespace + ":" + dnssource.SnapshotRequestEventType},
		{Message: dnssource.Namespace + ":" + dnssource.PublicationEventType},
	}
}

func dnsResolverReceives() []rpc.MessageReceiveDecl {
	return []rpc.MessageReceiveDecl{
		{Message: dnssource.Namespace + ":" + dnssource.SnapshotEventType},
	}
}

func init() {
	loggerPtr.Store(slogutil.DiscardLogger())

	reg := registry.Registration{
		Name:                    pluginName,
		Description:             "LAN DNS resolver: answers recursive queries from allowed prefixes by forwarding to upstream resolvers (RFC 1035, RFC 2181)",
		Features:                "yang",
		YANG:                    resolveryang.ZeDNSResolverConf,
		ConfigRoots:             []string{configRootService},
		ConfigReads:             []string{configRootPolicy},
		InProcessConfigVerifier: verifyResolverConfig,
		Sends:                   dnsResolverSends(),
		Receives:                dnsResolverReceives(),
		RunEngine:               runResolverPlugin,
	}
	reg.DoctorChecks = doctorChecks()
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.GetYANG = reg.YANG.SourceText
		cfg.ConfigLogger = func(level string) {
			loggerPtr.Store(slogutil.PluginLogger(reg.Name, level))
		}
		return cli.RunPlugin(cfg, args)
	}
	reg.ConfigureEngineLogger = func(loggerName string) {
		if l := slogutil.Logger(loggerName); l != nil {
			loggerPtr.Store(l)
		}
	}
	reg.ConfigureMetrics = func(r metrics.Registry) {
		// The reply write happens inside the shared harness, which owns its
		// write-failure counter; without this it counts against a no-op
		// registry.
		dnsserver.SetMetricsRegistry(r)
		setMetricsRegistry(r)
	}

	if err := config.RegisterServiceBlock(resolverBlock, "DNS resolver"); err != nil {
		panic("BUG: dnsresolver: service block registration: " + err.Error())
	}
	if err := config.RegisterServiceBlock(resolverBlock+"/listener[*]", "DNS resolver listener"); err != nil {
		panic("BUG: dnsresolver: listener block registration: " + err.Error())
	}
	config.RegisterListenerDefaultInstanceOnly(listenerService,
		"it answers on UDP and TCP and sends its queries in the main router")
	if err := config.RegisterScopedTreeValidator("dns-resolver-source-access", resolverBlock, validateResolverAccess); err != nil {
		panic("BUG: dnsresolver: source access registration: " + err.Error())
	}

	// dnsserver.Manager binds UDP and TCP on every endpoint, while the
	// zt:listener shape says TCP alone, so ze doctor and the conflict check
	// are told both.
	config.RegisterListenerProtocols(listenerService, config.ProtocolUDP, config.ProtocolTCP)
	// The listeners bind with IP_FREEBIND (newResolverServer, server.go), so a
	// PPP pool gateway the host does not hold yet still binds, and ze doctor
	// must not report it as unavailable.
	config.RegisterListenerFreebind(listenerService)
	// A listener entry that omits its port binds port 53 (parseListener,
	// config.go), which the schema's refine of zt:listener tells ze doctor. An
	// empty listener list binds nothing, so RegisterListenerWhenListEmpty is
	// not called.

	const cmdShowDNSResolver = "show dns resolver"
	command.RegisterShape([]string{cmdShowDNSResolver}, command.ShapeDoc)
	command.RegisterAddressFields([]string{cmdShowDNSResolver})

	plugindispatch.RegisterRPCs(plugindispatch.RPCRegistration{
		WireMethod: "ze-dnsresolver:show-dns-resolver",
		Handler:    handleShowDNSResolver,
	})
	plugindispatch.RegisterRPCs(plugindispatch.RPCRegistration{
		WireMethod: "ze-dnsresolver:clear-dns-resolver-cache",
		Handler:    handleClearDNSResolverCache,
	})

	if err := registry.Register(reg); err != nil {
		panic("BUG: dnsresolver: registration failed: " + err.Error())
	}
}

// verifyResolverConfig is the offline verifier: it parses and validates the
// committed config without binding anything. It is the parse the reload's
// verify runs (parseResolverSections, through sdk.ConfigTx), so the two
// cannot disagree.
func verifyResolverConfig(sections []sdk.ConfigSection) error {
	cfg, present, err := parseResolverSections(sections)
	if err != nil {
		return err
	}
	if present {
		return firstSourceErr(cfg)
	}
	return nil
}

// runResolverPlugin is the engine entry point: it registers the config
// transaction, which binds the listeners each committed config names, and
// serves until the plugin is stopped.
func runResolverPlugin(conn net.Conn) int {
	log := loggerPtr.Load()
	log.Debug("dnsresolver plugin starting")

	p := sdk.NewWithConn("dnsresolver", conn)
	defer func() { _ = p.Close() }()

	res := newResolver(time.Now)
	srv := newResolverServer(log, res)
	inst := &resolverInstaller{srv: srv, res: res, log: log}
	tx := sdk.NewConfigTx(defaultConfig(), parseResolverSections, inst.install)

	initialized := false
	defer func() {
		if !initialized {
			return
		}
		srv.stop()
		activeResolver.CompareAndSwap(res, nil)
		res.stop()
	}()

	registerResolverConfigTx(p, tx, inst)
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		if !initialized {
			initialized = true
			res.start()
			activeResolver.Store(res)
		}
		return inst.configureAtBoot(tx, sections)
	})
	followLearnedResolvers(p, res, log)

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{configRootService},
		Sends:        dnsResolverSends(),
		Receives:     dnsResolverReceives(),
		VerifyBudget: 2,
		ApplyBudget:  5,
	}); err != nil {
		log.Error("dnsresolver plugin failed", "error", err)
		return 1
	}

	log.Info("dnsresolver plugin stopped")
	return 0
}

// learnedSnapshotHandler answers the event handler that applies each
// system-dns snapshot to res. A snapshot it cannot apply is logged at WARN and
// counted in the series rejected answers at that moment, never one captured
// when the handler was built: the engine runs ConfigureMetrics once its
// registry exists, which can be after the plugin started, and a captured
// series would stay the no-op one. The handler answers no error: the SDK delivers a
// batch of events through one handler loop that stops at the first error
// (pkg/plugin/sdk OnEvent and activateBridge), and the engine records that
// error against the process for every later barrier, so an error here would
// lose a newer, valid snapshot queued behind this one.
func learnedSnapshotHandler(res *resolver, rejected func() metrics.Counter, log *slog.Logger) func(event string) error {
	return func(event string) error {
		// refuse-by-default: guards sdk.Plugin.OnEvent -- the SDK's batch loop goes on to the next snapshot only on a nil answer; the rejection is recorded by the WARN line and the counter instead
		if err := res.relearn(event); err != nil {
			rejected().Inc()
			log.Warn("dns-resolver: a system-dns snapshot was not applied; forwarding keeps the previous learned resolvers until the next snapshot, which the next lease change sends",
				"error", err, "metric", dnssource.RejectedMetricName)
			return nil
		}
		return nil
	}
}

// followLearnedResolvers subscribes the plugin to the system-dns snapshot,
// which reaches it as JSON whether it runs in the engine process or its own,
// and asks for the current one once started, so a resolver that starts or
// restarts while leases exist forwards to them before the next change
// (AC-13). Queries wait for that replay (dnssource.Follower.AwaitReplay,
// bounded by dnssource.ReplayWaitMax), so none is answered from the empty list the plugin starts
// with. Each newer snapshot republishes the forward list without
// rebinding a listener.
func followLearnedResolvers(p *sdk.Plugin, res *resolver, log *slog.Logger) {
	res.learned.ExpectReplay()
	p.OnEvent(learnedSnapshotHandler(res, learnedRejectedCounter, log))
	// A plugin the engine removes while the daemon runs withdraws its
	// selection, so show system dns and ze doctor stop reporting it. On
	// daemon stop no bye arrives, and the registry stops with the daemon.
	p.OnBye(func(string) error {
		res.withdraw()
		return nil
	})
	p.OnStarted(func(ctx context.Context) error {
		if _, err := p.EmitEvent(ctx, dnssource.Namespace, dnssource.SnapshotRequestEventType, "", "", ""); err != nil {
			log.Warn("dns-resolver: learned resolvers not requested; they apply at the next lease change", "error", err)
			// No replay answers a request that was never sent: stop holding queries.
			res.learned.Replayed()
		}
		// The selection goes to the registry for show system dns and ze
		// doctor. The emit outlives this callback, so it does not take its
		// cancellation.
		emitCtx := context.WithoutCancel(ctx)
		res.setAnnouncer(func(body string) {
			if _, err := p.EmitEvent(emitCtx, dnssource.Namespace, dnssource.PublicationEventType, "", "", body); err != nil {
				log.Warn("dns-resolver: selection not published; show system dns shows the previous one", "error", err)
			}
		})
		return nil
	})
}
