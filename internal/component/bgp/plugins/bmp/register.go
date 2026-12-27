package bmp

import (
	bmpyang "github.com/ze-software/ze/internal/component/bgp/plugins/bmp/yang"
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
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
)

func bmpBusSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: events.NamespaceCLI + ":request bgp rib withdraw router"},
		{Message: events.NamespaceCLI + ":" + cmdBGPRIBQueryRoutes},
		{Message: events.NamespaceCLI + ":request bgp rib withdraw protocol"},
		{Message: ribevents.Namespace + ":" + ribevents.EventReplayRequest},
		{Message: bgpevents.Namespace + ":" + bgpevents.SendRaw},
	}
}

func bmpBusReceives() []rpc.MessageReceiveDecl {
	bothDir := func() []rpc.MessageTagDecl {
		return []rpc.MessageTagDecl{{
			Name:   events.TagDirection,
			Values: []string{events.DirectionReceived, events.DirectionSent},
		}}
	}
	sentDir := func() []rpc.MessageTagDecl {
		return []rpc.MessageTagDecl{{
			Name:   events.TagDirection,
			Values: []string{events.DirectionSent},
		}}
	}
	return []rpc.MessageReceiveDecl{
		{Message: bgpevents.Namespace + ":" + bgpevents.EventState},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventUpdate, Tags: bothDir()},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventUpdatePrePolicyOut, Tags: sentDir()},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventOpen, Tags: bothDir()},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventNotification, Tags: bothDir()},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventKeepalive, Tags: bothDir()},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventRefresh, Tags: bothDir()},
	}
}

const bmpPluginName = "bgp-bmp"

func init() {
	command.RegisterProtocolProvider(bmpRIBProvider())
	command.RegisterInstanceCommand(cmdBMPRIBProviderQuery)
	registerBMPProviderAnswer()

	if err := config.RegisterServiceBlock(configPathReceiver, "bmp-collector"); err != nil {
		panic("BUG: bgp-bmp: service block registration: " + err.Error())
	}
	if err := config.RegisterServiceBlock(configPathReceiver+"/server[*]", "bmp-collector listener"); err != nil {
		panic("BUG: bgp-bmp: listener block registration: " + err.Error())
	}
	config.RegisterListenerDefaultInstanceOnly(protocolBMP,
		"the routes it receives go into the RIB of the main router")
	if err := config.RegisterSourceAddress(config.SourceAddressRegistration{
		Name:                    "bgp-bmp-sender-collector-source-address",
		Path:                    "bgp/bmp/sender/collector[*]",
		Service:                 "BMP collector",
		Feature:                 "BMP",
		Effect:                  "collector stays in the configuration and is not contacted; BGP sessions are unaffected",
		SupportsNetworkInstance: true,
		Target:                  func(node *config.Tree, _ string) string { addr, _ := node.Get("address"); return addr },
	}); err != nil {
		panic("BUG: bgp-bmp: source-address registration: " + err.Error())
	}

	reg := registry.Registration{
		Name:        bmpPluginName,
		Description: "BMP receiver and sender (RFC 7854, 8671)",
		RFCs:        []string{"7854", "8671"},
		Features:    "yang",
		YANG:        bmpyang.ZeBMPConf,
		// ConfigRoots decides auto-load. The sender is claimed at `bgp bmp` and
		// the receiver at `environment bmp`, so a bare `bgp` block, an unrelated
		// `environment` block (api-server, log), or `system` alone must not start
		// BMP. ConfigReads delivers `policy` for `@address-group` references on
		// the receiver's source-access lists without auto-loading BMP for policy
		// alone. Once loaded, bmp.go requests `bgp`, `environment`, and `system`
		// through WantsConfig for router identity, receiver settings, and
		// Initiation identity.
		ConfigRoots: []string{configPathSender, configPathReceiver},
		ConfigReads: []string{policy.RootName},
		RunEngine:   runBMPPlugin,
		Commands:    commandDecls(),
		Pipes:       pipeDecls(),
		Sends:       bmpBusSends(),
		Receives:    bmpBusReceives(),
		// The config checks this plugin owns (doctor.go, doctor_receiver.go).
		DoctorChecks: []registry.DoctorCheckDef{
			bmpReceiverDoctorCheck,
			bmpLocRIBIdentityDoctorCheck,
		},
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		// RFC 9069 Loc-RIB monitoring subscribes to the RIB's best-change
		// events on the in-process EventBus (mirrors the redistribute orchestrator).
		ConfigureEventBus: func(eb ze.EventBus) {
			setEventBus(eb)
		},
		// The receiver's panic boundary counts in ze_task_panics_total, and
		// BMP's own error counters register alongside it.
		ConfigureMetrics: func(reg metrics.Registry) {
			bmpPanics().guard.SetMetricsRegistry(reg)
			SetMetricsRegistry(reg)
		},
	}
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.ConfigLogger = func(level string) {
			setLogger(slogutil.PluginLogger(reg.Name, level))
		}
		return cli.RunPlugin(cfg, args)
	}
	requirePluginRegistered(registry.Register(reg))

	// This plugin connects to the collectors the config names, so it owns the
	// readiness check that asks whether any of them can be reached (doctor.go).
	mustRegisterDoctorCheck(bmpDoctorCheck)
	// bmpReceiverDoctorCheck probes the receiver's endpoints, so the generic
	// listener probe leaves them out.
	config.RegisterListenerOwnDoctorCheck(protocolBMP)
}

// requirePluginRegistered stops the program when registration fails. Only a
// defect of this build can have it refused, so a refusal stops the program
// instead of leaving BMP out.
func requirePluginRegistered(err error) {
	if err != nil {
		panic("BUG: bgp-bmp: registration failed: " + err.Error())
	}
}

// mustRegisterDoctorCheck registers a check the plugin registration does not
// declare, bmpDoctorCheck alone, and stops the program on a refusal for the
// same reason.
func mustRegisterDoctorCheck(check diagnostic.DoctorCheck) {
	if err := diagnostic.RegisterDoctorCheck(check); err != nil {
		panic("BUG: bgp-bmp: doctor check " + check.Name + " registration failed: " + err.Error())
	}
}
