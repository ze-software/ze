package rib

import (
	ribyang "github.com/ze-software/ze/internal/component/bgp/plugins/rib/yang"
	"github.com/ze-software/ze/internal/component/bgp/ribinspect"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin/cli"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/mplsfib"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/ze"
)

const (
	pluginName               = "bgp-rib"
	instanceImportAttachment = "bgp-rib instance import"
	// instanceRootBGP is the `bgp` block of a network instance, as a declared
	// root. The engine makes one section for each instance that has one.
	instanceRootBGP = ni.ConfigRoot + "/" + ni.InstanceListKey + "/" + registry.AnyEntry + "/" + configRootBGP
	// instancePlugin owns the list of network instances. It carries the need
	// that loads bgp-rib when only an instance has a `bgp` block.
	instancePlugin = "network-instance"
)

const eventFlowSpecChange = "flowspec-change"

func ribBusSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: events.NamespaceCLI + ":request peer"},
		{Message: events.NamespaceCLI + ":request bgp adj-rib-in eligibility"},
		{Message: ribevents.Namespace + ":" + ribevents.EventBestChange},
		{Message: ribevents.Namespace + ":" + ribevents.EventReplayComplete},
		{Message: bgpevents.Namespace + ":" + redistevents.EventType},
		{Message: ribevents.Namespace + ":" + ribevents.EventValidationChange},
		{Message: ribevents.Namespace + ":" + eventFlowSpecChange},
		{Message: ribevents.Namespace + ":" + ribevents.EventSelectionDeferred},
		{Message: ribevents.Namespace + ":" + ribevents.EventSelectionComplete},
		{Message: ribevents.Namespace + ":" + ribevents.EventFamilySelectionComplete},
		{Message: ribevents.Namespace + ":" + ribevents.EventFlowSpecGate},
		{Message: ribevents.Namespace + ":" + ribevents.EventGateQuery},
		{Message: bgpevents.Namespace + ":" + bgpevents.SendUpdate},
		{Message: bgpevents.Namespace + ":" + bgpevents.SendRefresh},
		{Message: sysribevents.Namespace + ":" + sysribevents.EventRouteInstall},
		{Message: sysribevents.Namespace + ":" + sysribevents.EventRouteMetrics},
		{Message: mplsfib.Namespace + ":" + mplsfib.EventEntry},
		{Message: redistevents.ReplayNamespace + ":" + redistevents.ReplayRequestEventType},
	}
}

func ribBusReceives() []rpc.MessageReceiveDecl {
	return []rpc.MessageReceiveDecl{
		{
			Message: bgpevents.Namespace + ":" + bgpevents.EventUpdate,
			Tags: []rpc.MessageTagDecl{{
				Name:   events.TagDirection,
				Values: []string{events.DirectionReceived, events.DirectionSent},
			}},
		},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventState},
		{
			// Received alone. The RIB answers a peer's request and applies a
			// peer's BoRR and EoRR to the routes that peer announced. Ze's own
			// sent markers are neither: taken for the peer's, they purge those
			// routes each time Ze answers a refresh (RFC 7313 Section 4).
			Message: bgpevents.Namespace + ":" + bgpevents.EventRefresh,
			Tags: []rpc.MessageTagDecl{{
				Name:   events.TagDirection,
				Values: []string{events.DirectionReceived},
			}},
		},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventNegotiated},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventEOR},
		// The one thing that arms the deferral of route selection.
		{Message: bgpevents.Namespace + ":" + bgpevents.EventDeferralBound},
		// Every address of this router, which no elected route may have as its
		// next hop (rib_self_nexthop.go).
		{Message: bgpevents.Namespace + ":" + bgpevents.EventLocalAddresses},
		{Message: ribevents.Namespace + ":" + ribevents.EventValidationChange},
		{Message: ribevents.Namespace + ":" + ribevents.EventValidationGate},
		{Message: ribevents.Namespace + ":" + ribevents.EventGateQuery},
		{Message: ribevents.Namespace + ":" + ribevents.EventReplayRequest},
		{Message: redistevents.ReplayNamespace + ":" + redistevents.ReplayRequestEventType},
		{Message: redistevents.ReplayNamespace + ":" + redistevents.EventType},
		{Message: "connected:" + redistevents.EventType},
		{Message: "static:" + redistevents.EventType},
		{Message: "ospf:" + redistevents.EventType},
		{Message: "isis:" + redistevents.EventType},
		{Message: "kernel:" + redistevents.EventType},
		{Message: mplsfib.Namespace + ":" + mplsfib.EventReplayRequest},
	}
}

func init() {
	registerDoctorCodes()
	registerL3VPNDoctorCodes()
	if err := diagnostic.Register(diagnostic.CodeMeta{
		Code:        codeRemoteMetricFailure,
		Title:       "BGP RIB got no usable answer from the engine",
		Description: "The BGP RIB could not read next-hop reachability from the engine. Affected received paths remain stored but cannot be selected until the engine answers again. A refused next-hop lookup excludes its path and no more. When the engine only answers late, the plugin keeps running with the distances it already has, and one of them can be out of date until the engine answers. When the engine refuses the poll for routing changes, or answers none in time for 60 seconds, or leaves a route install or removal unanswered for 60 seconds, or refuses one three times, or when their connection takes no more data, the plugin reports the error and stops, and the engine withdraws its routes. After a long outage ze show doctor can also report that the plugin failed to apply an event, although it runs. Inspect ze show doctor for the plugin problem. When the plugin has stopped, start it again with " + fixRestartConfiguredPlugin + ".",
		Examples:    []string{remoteMetricFix, "ze show diagnostic doctor-bgp-next-hop-metrics"},
	}); err != nil {
		panic("BUG: bgp rib: next-hop metric diagnostic registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeRemoteMetricFailure}); err != nil {
		panic("BUG: bgp rib: next-hop metric event registration failed: " + err.Error())
	}
	if err := diagnostic.RegisterEventCode(diagnostic.EventCode{Code: codeDoctorBGPSelectedOutput}); err != nil {
		panic("BUG: bgp rib: selected output event registration failed: " + err.Error())
	}

	policy.MustRegisterRouteAttachment(pluginName, instanceImportAttachment,
		[]policy.Field{
			policy.FieldPrefix, policy.FieldFamily, policy.FieldProtocol,
			policy.FieldNextHop, policy.FieldMetric, policy.FieldTag,
			policy.FieldRPKIValidationState,
		},
		[]policy.Field{policy.FieldTag, policy.FieldMetric, policy.FieldDistance},
	)
	// Publish the TABLE_DUMP_V2 snapshot provider through the leaf registry
	// seam. MRT reads it from there, so neither plugin imports the other and
	// the always-on hub no longer names a BGP package (spec-feature-gate-10).
	registry.SetRIBDumpCallback(RIBDumpBridge)

	// `show rib bgp ... | graph` answers the AS topology as data; its text
	// rendering is the box diagram, drawn wherever the pipe chain runs.
	command.MustRegisterTextRenderer(graphAnswerKey, renderGraphText)

	// Hidden internal plumbing commands are reached only through provider
	// forwarding, the reactor or authorized plugin dispatch, never typed by an
	// operator.
	command.RegisterInternalOnlyCommand(cmdShowRIB, operatorShowRIB)
	command.RegisterInternalOnlyCommand(ribinspect.CommandQuerySelected, "show rib bgp | adj-rib-in")
	command.RegisterInternalOnlyCommand(ribevents.QueryRetainedCommand, operatorShowRetained)
	command.RegisterInternalOnlyCommand(ribevents.PurgeRetainedCommand, "request bgp rib purge-stale")
	command.RegisterInternalOnlyCommand(cmdInjectWireRoute, "show rib bmp")

	_ = events.RegisterNamespace(ribevents.Namespace,
		ribevents.EventCache, ribevents.EventRoute, ribevents.EventBestChange,
		ribevents.EventReplayRequest, ribevents.EventReplayComplete,
		ribevents.EventValidationChange, ribevents.EventValidationGate, eventFlowSpecChange,
		ribevents.EventFlowSpecGate, ribevents.EventGateQuery,
		ribevents.EventSelectionDeferred, ribevents.EventSelectionComplete,
		ribevents.EventFamilySelectionComplete,
	)

	reg := registry.Registration{
		Name:                    pluginName,
		Description:             "Route Information Base storage",
		RFCs:                    []string{"4271"},
		Features:                "yang",
		ConfigRoots:             []string{configRootBGP, instanceRootBGP},
		ConfigReads:             []string{configRootRIB, policy.RootName, ni.ConfigRoot},
		Dependencies:            []string{policy.PluginName},
		InProcessConfigVerifier: verifyRIBConfig,
		DoctorChecks:            []registry.DoctorCheckDef{familyConfigDoctorCheck, l3vpnLabelConfigDoctorCheck},
		YANG:                    ribyang.ZeRib,
		RunEngine:               runRIBPlugin,
		Commands:                commandDecls(),
		Dissemination:           disseminationDecls(),
		Sends:                   ribBusSends(),
		Receives:                ribBusReceives(),
		// The connected routes plugin loads with the RIB where the host has an
		// interface backend, so a next hop on a directly connected subnet
		// resolves with no `connected { }` block (register_connected_linux.go).
		OptionalDependencies: ribOptionalDependencies,
		// The Adj-RIB-Out replay on the down-to-up edge IS this peer's initial
		// routing update, and runPeerUpReplay reports when it is out --
		// including when there was nothing to replay (rib_replay.go).
		SignalsSessionReady: true,
		// Live withdrawals and captured lifecycle cleanup MUST follow this
		// session's exact valid-history restore, never overtake it.
		FencesLiveForwards: true,
		ConfigureEngineLogger: func(loggerName string) {
			SetLogger(slogutil.Logger(loggerName))
		},
		ConfigureMetrics: func(reg metrics.Registry) {
			SetMetricsRegistry(reg)
			SetL3VPNMetricsRegistry(reg)
			SetL3VPNPEMetricsRegistry(reg)
		},
		ConfigureEventBus: func(eb ze.EventBus) {
			SetEventBus(eb)
		},
	}
	reg.CLIHandler = func(args []string) int {
		cfg := cli.BaseConfig(&reg)
		cfg.GetYANG = GetYANG
		cfg.ConfigLogger = func(level string) {
			SetLogger(slogutil.PluginLogger(reg.Name, level))
		}
		return cli.RunPlugin(cfg, args)
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: bgp-rib: registration failed: " + err.Error())
	}
	if err := registry.AddConfigNeed(instancePlugin, registry.ConfigNeed{
		Path:      []string{ni.ConfigRoot, ni.InstanceListKey, registry.AnyEntry, configRootBGP},
		Value:     registry.AnyValue,
		Providers: []string{pluginName},
	}); err != nil {
		panic("BUG: bgp-rib: config need of the network instances: " + err.Error())
	}
	if err := registry.AddConfigNeed(instancePlugin, registry.ConfigNeed{
		Path:      []string{ni.ConfigRoot, ni.InstanceListKey, registry.AnyEntry, ni.RouteDistinguisherLeaf},
		Value:     registry.AnyValue,
		Providers: []string{pluginName},
	}); err != nil {
		panic("BUG: bgp-rib: config need of network instance route-distinguisher: " + err.Error())
	}
	if err := registry.AddConfigNeed(instancePlugin, registry.ConfigNeed{
		Path:      []string{ni.ConfigRoot, ni.InstanceListKey, registry.AnyEntry, ni.RouteTargetContainer},
		Value:     registry.AnyValue,
		Providers: []string{pluginName},
	}); err != nil {
		panic("BUG: bgp-rib: config need of network instance route-target: " + err.Error())
	}
}
