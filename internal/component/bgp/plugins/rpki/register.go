package rpki

import (
	rpkiyang "github.com/ze-software/ze/internal/component/bgp/plugins/rpki/yang"
	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/metrics"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	rpkiPluginName = "bgp-rpki"
	// instanceRootBGP is the `bgp` block of a network instance, as a declared
	// root. The engine makes one section for each instance that has one.
	instanceRootBGP = ni.ConfigRoot + "/" + ni.InstanceListKey + "/" + registry.AnyEntry + "/" + configRootBGP
	// instancePlugin owns the list of network instances. It carries the need
	// that loads bgp-rpki when only an instance has a `bgp` block.
	instancePlugin = "network-instance"
)

func rpkiBusSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: events.NamespaceCLI + ":request bgp adj-rib-in disable-validation"},
		{Message: events.NamespaceCLI + ":request bgp adj-rib-in enable-validation"},
		{Message: events.NamespaceCLI + ":request bgp adj-rib-in batch-validate"},
		// The source-progress projection alone: awaitDeliveredStored reads it.
		{Message: events.NamespaceCLI + ":" + ribevents.ReplayRoutesCommand},
		{
			Message: bgpevents.Namespace + ":" + bgpevents.EventRPKI,
			Tags: []rpc.MessageTagDecl{{
				Name:   events.TagDirection,
				Values: []string{events.DirectionReceived},
			}},
		},
	}
}

func rpkiBusReceives() []rpc.MessageReceiveDecl {
	return []rpc.MessageReceiveDecl{
		{
			Message: bgpevents.Namespace + ":" + bgpevents.EventUpdate,
			Tags: []rpc.MessageTagDecl{{
				Name:   events.TagDirection,
				Values: []string{events.DirectionReceived},
			}},
		},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventState},
		{Message: retention.Namespace + ":" + retention.EventType},
		{Message: retention.Namespace + ":" + retention.CleanupEventType},
	}
}

func init() {
	reg := registry.Registration{
		Name:        rpkiPluginName,
		Description: "RPKI origin validation via RTR protocol",
		RFCs:        []string{"6811", "8210"},
		Features:    "yang",
		YANG:        rpkiyang.ZeRPKI,
		ConfigRoots: []string{configRootBGP, instanceRootBGP},
		// RTR over TLS names certificates from the pki store and per-peer
		// blackhole agreements resolve address groups under policy, so the
		// plugin reads both; a config with only pki or policy does not need it.
		ConfigReads:             []string{configRootPKI, policy.RootName},
		Dependencies:            []string{configRootBGP, "bgp-adj-rib-in"},
		RunEngine:               runRPKIPlugin,
		InProcessConfigVerifier: validateRPKISections,
		FatalOnConfigError:      true,
		Commands:                commandDecls(),
		Pipes:                   pipeDecls(),
		Sends:                   rpkiBusSends(),
		Receives:                rpkiBusReceives(),
		DoctorChecks: []registry.DoctorCheckDef{{
			Name:         rpkiConfigDoctorName,
			Phase:        rpc.DoctorPhasePostConfig,
			Order:        2205,
			Dependencies: []string{"config-tree"},
			Platforms:    []string{"any"},
			Codes: []string{
				codeDoctorRPKIPeerConfigUnapplied,
				codeDoctorRPKIASPAAsTrans,
			},
			Check: checkRPKIPeerConfig,
		}},
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		ConfigureMetrics: func(reg metrics.Registry) {
			SetMetricsRegistry(reg)
		},
		ConfigureEventBus: func(eb ze.EventBus) {
			setEventBus(eb)
		},
	}
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.GetYANG = func() string { return rpkiyang.ZeRPKI.SourceText() }
		cfg.ConfigLogger = func(level string) {
			setLogger(slogutil.PluginLogger(reg.Name, level))
		}
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: bgp-rpki: registration failed: " + err.Error())
	}
	if err := registry.AddConfigNeed(instancePlugin, registry.ConfigNeed{
		Path:      []string{ni.ConfigRoot, ni.InstanceListKey, registry.AnyEntry, configRootBGP},
		Value:     registry.AnyValue,
		Providers: []string{rpkiPluginName},
	}); err != nil {
		panic("BUG: bgp-rpki: config need of the network instances: " + err.Error())
	}
	// The daemon serves show bgp rpki through a builtin proxy whether or not
	// this plugin has run (register_commands.go), so its answer shape is
	// declared here too, from the same commandDecls() Stage 1 sends: the
	// Stage 1 restatement is equal and changes nothing, and the plugin stopping
	// leaves it in place.
	if err := command.RegisterDeclaredShapes(commandDecls()); err != nil {
		panic("BUG: bgp-rpki: answer shapes: " + err.Error())
	}
	if err := command.RegisterDeclaredCommandDeclarations(commandDecls()); err != nil {
		panic("BUG: bgp-rpki: command declarations: " + err.Error())
	}

	// This plugin connects to the caches the config names, so it owns the
	// readiness check that asks whether any of them can be reached (doctor.go).
	if err := diagnostic.RegisterDoctorCheck(rpkiDoctorCheck); err != nil {
		panic("BUG: bgp-rpki: doctor check registration failed: " + err.Error())
	}
	if err := config.RegisterServiceBlock("bgp/rpki/cache-server[*]", "RPKI cache server"); err != nil {
		panic("BUG: bgp-rpki: service block registration: " + err.Error())
	}
	if err := config.RegisterSourceAddress(config.SourceAddressRegistration{
		Name:                    "bgp-rpki-cache-server-source-address",
		Path:                    "bgp/rpki/cache-server[*]",
		Service:                 "RPKI cache server",
		Feature:                 "RPKI",
		Effect:                  "cache server stays in the configuration and is not contacted; origin validation stays on",
		SupportsNetworkInstance: true,
		Target:                  func(_ *config.Tree, key string) string { return key },
	}); err != nil {
		panic("BUG: bgp-rpki: source-address registration: " + err.Error())
	}
}
