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
	registerBMPProviderAnswer()

	if err := config.RegisterServiceBlock(configPathReceiver, "bmp-collector"); err != nil {
		panic("BUG: bgp-bmp: service block registration: " + err.Error())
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
	if err := registry.Register(reg); err != nil {
		registry.RecordSetup(reg.Name, registry.SetupFailedHard,
			"plugin registration failed: "+err.Error()+"; "+fixShowPluginList)
		logger().Error("bgp-bmp: registration failed",
			"code", codeDoctorPluginSetupFailed,
			"error", err,
			"fix", fixShowPluginList,
		)
		return
	}

	// This plugin connects to the collectors the config names, so it owns the
	// readiness check that asks whether any of them can be reached (doctor.go).
	if err := diagnostic.RegisterDoctorCheck(bmpDoctorCheck); err != nil {
		registry.RecordSetup(reg.Name, registry.SetupFailedSoft,
			"doctor check registration failed: "+err.Error()+"; "+fixShowPluginList)
		logger().Warn("bgp-bmp: doctor check registration failed",
			"code", codeDoctorPluginSetupFailed,
			"check", bmpDoctorCheck.Name,
			"error", err,
			"fix", fixShowPluginList,
		)
		return
	}

	if err := diagnostic.RegisterDoctorCheck(bmpLocRIBIdentityDoctorCheck); err != nil {
		registry.RecordSetup(reg.Name, registry.SetupFailedSoft,
			"doctor check registration failed: "+err.Error()+"; "+fixShowPluginList)
		logger().Warn("bgp-bmp: doctor check registration failed",
			"code", codeDoctorPluginSetupFailed,
			"check", bmpLocRIBIdentityDoctorCheck.Name,
			"error", err,
			"fix", fixShowPluginList,
		)
		return
	}
}
