package adj_rib_in

import (
	"github.com/ze-software/ze/internal/component/bgp/plugins/adj_rib_in/yang"
	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/component/bgp/ribinspect"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/metrics"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	adjRIBInPluginName = "bgp-adj-rib-in"
	// instancePrePolicyConfigRoot is the `bgp pre-policy-rib` block of a
	// network instance, as a declared root.
	instancePrePolicyConfigRoot = ni.ConfigRoot + "/" + ni.InstanceListKey + "/" + registry.AnyEntry + "/" + prePolicyConfigRoot
	// instanceRootBGP is the `bgp` block of a network instance, as a read root.
	// Its removal ends the receive store of the instance.
	instanceRootBGP = ni.ConfigRoot + "/" + ni.InstanceListKey + "/" + registry.AnyEntry + "/bgp"
	// instancePlugin owns the list of network instances. It carries the need
	// that loads bgp-adj-rib-in when only an instance configures pre-policy-rib.
	instancePlugin = "network-instance"
)

func adjRIBInBusSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: events.NamespaceCLI + ":request peer"},
		{Message: events.NamespaceCLI + ":request bgp rib flowspec-gate"},
		{Message: events.NamespaceCLI + ":" + ribinspect.CommandQuerySelected},
		{Message: ribevents.Namespace + ":" + ribevents.EventValidationChange},
		{Message: ribevents.Namespace + ":" + ribevents.EventValidationGate},
		{Message: ribevents.Namespace + ":" + ribevents.EventGateQuery},
		{Message: bgpevents.Namespace + ":" + bgpevents.SendUpdate},
	}
}

func adjRIBInBusReceives() []rpc.MessageReceiveDecl {
	recvDir := func() []rpc.MessageTagDecl {
		return []rpc.MessageTagDecl{{
			Name:   events.TagDirection,
			Values: []string{events.DirectionReceived},
		}}
	}
	return []rpc.MessageReceiveDecl{
		{Message: bgpevents.Namespace + ":" + bgpevents.EventUpdate, Tags: recvDir()},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventUpdateFiltered, Tags: recvDir()},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventState},
		{Message: ribevents.Namespace + ":" + ribevents.EventFlowSpecGate},
		{Message: ribevents.Namespace + ":" + ribevents.EventGateQuery},
		{Message: retention.Namespace + ":" + retention.EventType},
		{Message: retention.Namespace + ":" + retention.CleanupEventType},
	}
}

func init() {
	command.RegisterInternalOnlyCommand(cmdAdjRIBInQueryRoutes, "show rib bgp | adj-rib-in")
	command.RegisterInternalOnlyCommand(cmdAdjRIBInQueryPrePolicy, "show rib bgp | pre-policy")
	command.RegisterInternalOnlyCommand(cmdAdjRIBInQueryStatus, "show rib bgp | adj-rib-in | status")

	reg := registry.Registration{
		Name:        adjRIBInPluginName,
		Description: "Adj-RIB-In storage (replay of received routes)",
		YANG:        yang.ZeBGPAdjRibInConf,
		ConfigRoots: []string{prePolicyConfigRoot, instancePrePolicyConfigRoot},
		// Each `bgp` block names the peers that the metrics have (metricPeers).
		ConfigReads:             []string{policy.RootName, protocolNameBGP, instanceRootBGP},
		InProcessConfigVerifier: verifyPrePolicyConfig,
		RFCs:                    []string{"4271"},
		RunEngine:               runAdjRIBInPlugin,
		Commands:                commandDecls(),
		Sends:                   adjRIBInBusSends(),
		Receives:                adjRIBInBusReceives(),
		// The peer-up replay of stored routes is part of the establishing peer's
		// initial routing update, and signalSessionReady reports on every peer-up
		// (rib.go) -- including when bgp-rs holds the replay role and this plugin
		// sends nothing, which is finished the instant the event arrives.
		SignalsSessionReady: true,
		ConfigureEngineLogger: func(loggerName string) {
			setLogger(slogutil.Logger(loggerName))
		},
		ConfigureMetrics: func(reg metrics.Registry) {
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
	requireRegistered(registry.Register(reg))
	if err := registry.AddConfigNeed(instancePlugin, registry.ConfigNeed{
		Path:      []string{ni.ConfigRoot, ni.InstanceListKey, registry.AnyEntry, protocolNameBGP, prePolicyConfigKey},
		Value:     registry.AnyValue,
		Providers: []string{adjRIBInPluginName},
	}); err != nil {
		panic("BUG: bgp-adj-rib-in: config need of the network instances: " + err.Error())
	}
}

// requireRegistered stops the program when registration fails. Only a defect of
// this build can have it refused, so a refusal stops the program instead of
// leaving the plugin out.
func requireRegistered(err error) {
	if err != nil {
		panic("BUG: bgp-adj-rib-in: registration failed: " + err.Error())
	}
}
