package geodns

import (
	"log/slog"
	"net"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/dnsserver"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/slogutil"
	geodnsyang "github.com/ze-software/ze/internal/plugins/geodns/yang"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const configRootService = "service"

// pluginName is the registry name, which the doctor checks below also name as
// the dependency they read.
const pluginName = "geodns"

const cmdShowGeoDNS = "show geodns"

var loggerPtr atomic.Pointer[slog.Logger]

func init() {
	loggerPtr.Store(slogutil.DiscardLogger())

	reg := registry.Registration{
		Name:                    pluginName,
		Description:             "GeoDNS server: DNS answers selected by client source IP (RFC 1035, RFC 7871 client-subnet)",
		Features:                "yang",
		YANG:                    geodnsyang.ZeGeodnsConf,
		ConfigRoots:             []string{configRootService},
		ConfigReads:             []string{policy.RootName},
		InProcessConfigVerifier: verifyGeoDNSConfig,
		RunEngine:               runGeoDNSPlugin,
	}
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
		setMetricsRegistry(r)
		// The reply write happens inside the shared harness, which owns its own
		// write-failure counter; without this the harness counts against a no-op
		// registry and the failure never reaches the host's metrics endpoint.
		dnsserver.SetMetricsRegistry(r)
	}
	reg.DoctorChecks = []registry.DoctorCheckDef{
		{
			Name:         "geodns-listen-capability",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        722,
			Dependencies: []string{pluginName},
			Platforms:    []string{"any"},
			Codes:        []string{codeDoctorGeoDNSPortUnavailable},
			Check:        checkGeoDNSListenCapability,
		},
		{
			Name:         "geodns-tls-cert",
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        725,
			Dependencies: []string{pluginName},
			Platforms:    []string{"any"},
			Codes: []string{
				diagnostic.CodeDoctorTLSMissing, diagnostic.CodeDoctorTLSExpired,
				diagnostic.CodeDoctorTLSInvalid, diagnostic.CodeDoctorTLSReference,
			},
			Check: checkGeoDNSTLSCert,
		},
	}

	// parseListeners (config.go) returns 127.0.0.1:5300 AND ::1:5300 for an empty
	// listener list, so an enabled geodns with no listener block binds both. The
	// schema defaults one address per entry and cannot say that an empty list
	// binds two, so ze doctor learns the addresses here and the port from the
	// schema. geodns-listen-capability does not close that: it skips any port at
	// or above 1024, so it is silent on the unprivileged default.
	//
	// Registered from the plugin's own package rather than the shared
	// listener_defaults.go, for the same self-containment reason as as112. The
	// name is the schema-path-derived one config.DiscoverListenerServices builds,
	// not a name chosen here.
	config.RegisterListenerWhenListEmpty("service-geodns-listener", loopbackIPv4, loopbackIPv6)

	// DNS binds BOTH transports on every endpoint: dnsserver.Manager.bind
	// (internal/core/dnsserver/manager.go) calls ListenPacket for udp and Listen
	// for tcp, and fails the endpoint if either fails. Without this the
	// zt:listener shape makes ze doctor probe TCP only, which passes while UDP
	// 5300 is held by something else.
	config.RegisterListenerProtocols("service-geodns-listener", config.ProtocolUDP, config.ProtocolTCP)

	if err := config.RegisterServiceBlock(geodnsBlock, "GeoDNS service"); err != nil {
		panic("BUG: geodns: service block registration: " + err.Error())
	}
	if err := config.RegisterServiceBlock(geodnsBlock+"/listener[*]", "GeoDNS listener"); err != nil {
		panic("BUG: geodns: listener block registration: " + err.Error())
	}
	config.RegisterListenerDefaultInstanceOnly("service-geodns-listener",
		"it answers on UDP, and Ze opens its UDP listeners in the main router only")
	if err := config.RegisterScopedTreeValidator("geodns-source", geodnsBlock, validateGeoDNSSources); err != nil {
		panic("BUG: geodns: source validator registration: " + err.Error())
	}

	command.RegisterShape([]string{cmdShowGeoDNS}, command.ShapeDoc)
	command.RegisterAddressFields([]string{cmdShowGeoDNS})
	plugindispatch.RegisterRPCs(plugindispatch.RPCRegistration{
		WireMethod: "ze-geodns:show-geodns",
		Handler:    handleShowGeoDNS,
	})

	if err := registry.Register(reg); err != nil {
		panic("BUG: geodns: registration failed: " + err.Error())
	}
}

// verifyGeoDNSConfig is the offline verifier: it parses and validates the
// committed config without binding or applying anything, so a bad config aborts
// the commit. It is the parse the reload's config verify runs
// (parseGeoDNSSections, through sdk.ConfigTx), so the static check and the
// reload cannot disagree.
func verifyGeoDNSConfig(sections []sdk.ConfigSection) error {
	_, _, err := parseGeoDNSSections(sections)
	return err
}

// runGeoDNSPlugin is the engine entry point. On each committed config it parses
// and validates, computes the SOA serial for the generation, publishes the
// resolver snapshot, and reconciles the UDP+TCP listeners (rebinding only when
// the endpoint set changes; host-data changes are picked up by the handler).
func runGeoDNSPlugin(conn net.Conn) int {
	log := loggerPtr.Load()
	log.Debug("geodns plugin starting")

	p := sdk.NewWithConn("geodns", conn)
	defer func() { _ = p.Close() }()

	mgr := newServerManager(log)

	inst := &geodnsInstaller{mgr: mgr, log: log}
	registerGeoDNSConfigTx(p, sdk.NewConfigTx(defaultConfig(), parseGeoDNSSections, inst.install), inst)

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:  []string{configRootService},
		VerifyBudget: 2,
		ApplyBudget:  5,
	}); err != nil {
		log.Error("geodns plugin failed", "error", err)
		mgr.stopAll()
		return 1
	}

	mgr.stopAll()
	log.Info("geodns plugin stopped")
	return 0
}
